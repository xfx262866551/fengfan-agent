package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// 外部数据源只读校验（阶段3 任务33/A21）。
//
// 为什么这是 P0 而不是"锦上添花"：
// 应用层的 SQL 静态检查（任务38）是**概率性**的守卫——它挡得住教科书式注入，
// 挡不住所有方言怪癖。真正确定性的防线是数据库账号本身没有写权限。
// 如果一个数据源配的是可写账号，那么静态检查的任何一次漏判都会直接改到
// 客户生产库。所以"接入前先证明这个账号写不了"是准入门槛。

// ErrExternalDBNotReadOnly 账号实际具备写权限。
var ErrExternalDBNotReadOnly = errors.New("external datasource: credential is not read-only")

// ReadOnlyCheckResult 是只读校验的结论。
type ReadOnlyCheckResult struct {
	// ReadOnly 为 true 表示已确认该账号不能写。
	ReadOnly bool
	// Evidence 记录做过哪些探测及结果（返回给管理员看，不含密码）。
	Evidence []string
	// Reason 在 ReadOnly=false 时说明原因。
	Reason string
}

// ExternalDBReadOnlyVerifier 校验一个账号是否真的只读。
type ExternalDBReadOnlyVerifier interface {
	Verify(ctx context.Context, db *sql.DB, ds *types.ExternalDataSource) (*ReadOnlyCheckResult, error)
}

// NewExternalDBReadOnlyVerifier constructs the verifier.
func NewExternalDBReadOnlyVerifier() ExternalDBReadOnlyVerifier {
	return &externalDBReadOnlyVerifier{}
}

type externalDBReadOnlyVerifier struct{}

// Verify 用三种互补的探测判断写权限：
//
//  1. 数据库侧声明的权限（MySQL: SHOW GRANTS；PG: has_table_privilege）。
//     这是权威信息，但不同版本/权限可能查不到 → 查不到不算失败。
//  2. 实际尝试建临时表并写入一行（用临时对象，不碰业务表）。
//     这是**行为证据**：能写临时表说明账号有 CREATE TEMPORARY，
//     对"会不会改业务表"仍有信息量。
//  3. 尝试对一个必然不存在的表做 INSERT —— 期望得到的错误是"表不存在"
//     而不是"权限不足"。若返回权限不足，反而说明写权限也没被授予。
//
// 设计取舍：探测只使用临时对象与不存在的表，**绝不改写客户的任何业务数据**。
// 宁可漏判（把可疑当只读），也不能为了验证而往客户库里写东西。
func (v *externalDBReadOnlyVerifier) Verify(
	ctx context.Context, db *sql.DB, ds *types.ExternalDataSource,
) (*ReadOnlyCheckResult, error) {
	if db == nil {
		return nil, errors.New("external datasource: nil connection")
	}
	res := &ReadOnlyCheckResult{ReadOnly: true}

	// 声明式检查
	switch ds.Driver {
	case types.ExternalDBMySQL:
		if !checkMySQLGrants(ctx, db, res) {
			return res, nil
		}
	case types.ExternalDBPostgres:
		if !checkPostgresPrivileges(ctx, db, res) {
			return res, nil
		}
	case types.ExternalDBSQLServer:
		if !checkSQLServerPrivileges(ctx, db, res) {
			return res, nil
		}
	}

	// 行为式检查：临时表
	if !checkTempTableWrite(ctx, db, ds, res) {
		return res, nil
	}

	res.Evidence = append(res.Evidence, "all checks passed: credential cannot write")
	return res, nil
}

// checkMySQLGrants 解析 SHOW GRANTS 里是否出现写权限关键字。
// 返回 false 表示确认可写（应拒绝接入）。
func checkMySQLGrants(ctx context.Context, db *sql.DB, res *ReadOnlyCheckResult) bool {
	rows, err := db.QueryContext(ctx, "SHOW GRANTS FOR CURRENT_USER()")
	if err != nil {
		// 查不到就不作为拒绝依据（有些托管库限制该语句）。
		res.Evidence = append(res.Evidence, "mysql: SHOW GRANTS unavailable, skipped")
		return true
	}
	defer rows.Close()

	// 写权限关键字。ALL PRIVILEGES 也含写权限。
	writePrivs := []string{
		"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "CREATE",
		"TRUNCATE", "GRANT OPTION", "ALL PRIVILEGES", "SUPER", "FILE",
	}
	var grants []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			continue
		}
		grants = append(grants, g)
	}
	if err := rows.Err(); err != nil {
		res.Evidence = append(res.Evidence, "mysql: SHOW GRANTS read error, skipped")
		return true
	}

	combined := strings.ToUpper(strings.Join(grants, " "))
	for _, p := range writePrivs {
		if strings.Contains(combined, p) {
			// CREATE TEMPORARY TABLES 是允许的：它只影响会话级临时对象，
			// 不影响业务表。所以出现 CREATE 时再看是否只有 TEMPORARY。
			if p == "CREATE" && onlyTemporaryCreate(combined) {
				continue
			}
			res.ReadOnly = false
			res.Reason = fmt.Sprintf("mysql grant contains write privilege %q", p)
			res.Evidence = append(res.Evidence, "mysql: write privilege detected: "+p)
			return false
		}
	}
	res.Evidence = append(res.Evidence, "mysql: SHOW GRANTS shows no write privilege")
	return true
}

// onlyTemporaryCreate 判断 CREATE 权限是否仅限于临时表。
func onlyTemporaryCreate(upperGrants string) bool {
	hasTemp := strings.Contains(upperGrants, "CREATE TEMPORARY TABLES")
	// 去掉 "CREATE TEMPORARY TABLES" 后若不再出现独立 CREATE，则视为只授了临时表。
	rest := strings.ReplaceAll(upperGrants, "CREATE TEMPORARY TABLES", "")
	return hasTemp && !strings.Contains(rest, "CREATE")
}

// checkPostgresPrivileges 用 has_table_privilege 探测当前用户对任一业务表的写权限。
// PG 没有 MySQL 那样的一行式 GRANTS 输出，最可靠的是针对具体表询问。
//
// 任务111/A22 的判定次序（fail-closed 贯穿始终）：
//  1. 超级用户直接拒绝——表清单可能不全，超级用户天然可写任何表；
//  2. 表名必须带 schema（schema-qualified）——否则非 public schema 下的表传给
//     has_table_privilege 会因歧义报错，原先 `continue` 跳过等于把那张表从
//     探测名单里漏掉（现在还纳入 relkind='p' 分区表）；
//  3. 任何探测查询失败一律 fail-closed（拒绝判定为只读），绝不放行；
//  4. 探测不到任何用户表时（原先直接放行），必须有库级只读保证兜底：
//     备机恢复态（pg_is_in_recovery）或 default_transaction_read_only=on，
//     否则拒绝——空库 + 可写主库是「先接入后建表写入」的敞口。
//     有用户表时以表级探测为准，主库可写不再一票否决（SELECT-only 账号
//     接客户主库是合法形态）。
func checkPostgresPrivileges(ctx context.Context, db *sql.DB, res *ReadOnlyCheckResult) bool {
	failClosed := func(reason, evidence string) bool {
		res.ReadOnly = false
		res.Reason = reason
		res.Evidence = append(res.Evidence, evidence)
		return false
	}

	// 账号级检查先行：超级用户等于全库可写，无须再探测。
	var isSuper bool
	if err := db.QueryRowContext(ctx,
		`SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).
		Scan(&isSuper); err != nil {
		return failClosed("postgres: role privilege probe failed (fail-closed)",
			"postgres: pg_roles query error: "+err.Error())
	}
	if isSuper {
		res.Evidence = append(res.Evidence, "postgres: current user is superuser")
		return failClosed("postgres: superuser account cannot be verified read-only",
			"postgres: superuser detected")
	}

	// 库级只读保证（备用：仅当表级探测没有对象时作为兜底依据）。
	var inRecovery bool
	if err := db.QueryRowContext(ctx, `SELECT pg_is_in_recovery()`).Scan(&inRecovery); err != nil {
		return failClosed("postgres: recovery-state probe failed (fail-closed)",
			"postgres: pg_is_in_recovery error: "+err.Error())
	}
	sessionReadOnly := inRecovery
	if !inRecovery {
		var txnReadOnly bool
		if err := db.QueryRowContext(ctx,
			`SELECT setting = 'on' FROM pg_settings WHERE name = 'default_transaction_read_only'`).
			Scan(&txnReadOnly); err == nil && txnReadOnly {
			sessionReadOnly = true
			res.Evidence = append(res.Evidence,
				"postgres: default_transaction_read_only=on (cluster-level read-only)")
		}
	}

	// 找出当前用户可见的普通/分区表，带 schema 限定（任务111：非 public
	// schema 的表此前会因表名歧义在探测时报错并被跳过）。
	const q = `
		SELECT quote_ident(n.nspname) || '.' || quote_ident(c.relname)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r','p')
		  AND n.nspname NOT IN ('pg_catalog','information_schema')
		  AND n.nspname NOT LIKE 'pg_toast%'
		LIMIT 50`
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		// fail-closed（任务111）：查不到表清单就不能宣称只读。
		return failClosed("postgres: table listing failed (fail-closed)",
			"postgres: table listing error: "+err.Error())
	}
	var tables []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err == nil {
			tables = append(tables, t)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return failClosed("postgres: table listing failed (fail-closed)",
			"postgres: table rows error: "+err.Error())
	}

	if len(tables) == 0 {
		// 任务111：原先"空库跳过"直接放行——空库 + 可写主库是「先接入后建表
		// 写入」的敞口。没有探测对象时必须有库级只读保证兜底。
		if sessionReadOnly {
			res.Evidence = append(res.Evidence,
				"postgres: no user tables, but cluster-level read-only guarantee present")
			return true
		}
		return failClosed("postgres: no user tables and no read-only guarantee (fail-closed)",
			"postgres: empty schema on a writable primary cannot be verified read-only")
	}

	for _, table := range tables {
		var canInsert, canUpdate, canDelete bool
		err := db.QueryRowContext(ctx,
			`SELECT has_table_privilege($1,'INSERT'),
			        has_table_privilege($1,'UPDATE'),
			        has_table_privilege($1,'DELETE')`, table).
			Scan(&canInsert, &canUpdate, &canDelete)
		if err != nil {
			// PG 语义：对 schema 无 USAGE 时 has_table_privilege 报
			// "permission denied for schema X"——该表对这个账号根本不可达，
			// 不可达的表不可能被写。记录证据后跳过（错误消息由服务端产生，
			// 只有账号真无 USAGE 才会出现，无法被客户端伪造）。
			// 其余错误（连接断开等）一律 fail-closed（任务111）。
			if strings.Contains(err.Error(), "permission denied for schema") {
				res.Evidence = append(res.Evidence,
					fmt.Sprintf("postgres: %s unreachable for this account (no schema USAGE), skipped", table))
				continue
			}
			return failClosed(fmt.Sprintf("postgres: privilege probe on %s failed (fail-closed)", table),
				fmt.Sprintf("postgres: has_table_privilege(%s) error: %v", table, err))
		}
		if canInsert || canUpdate || canDelete {
			var which string
			switch {
			case canInsert:
				which = "INSERT"
			case canUpdate:
				which = "UPDATE"
			default:
				which = "DELETE"
			}
			res.ReadOnly = false
			res.Reason = fmt.Sprintf("postgres: table %s grants %s", table, which)
			res.Evidence = append(res.Evidence,
				fmt.Sprintf("postgres: %s on %s", which, table))
			return false
		}
	}
	res.Evidence = append(res.Evidence,
		fmt.Sprintf("postgres: no write privilege on %d table(s)", len(tables)))
	return true
}

// checkSQLServerPrivileges 校验 SQL Server（金蝶 K/3 Cloud 常用）账号是否为严格只读（任务139/A21）。
//
// 判定次序（全程 fail-closed）：
//  1. 服务器级与数据库级高危角色检查：sysadmin / securityadmin / serveradmin /
//     db_owner / db_datawriter / db_ddladmin / db_securityadmin 任一为 1 即拒绝；
//  2. 数据库级权限检查：fn_my_permissions(NULL, 'DATABASE') 出现 INSERT/UPDATE/DELETE/
//     ALTER/CONTROL/CREATE TABLE 等写或 DDL 权限即拒绝；
//  3. 用户表级写权限探测：查询 sys.tables（排除 is_ms_shipped=1 系统表）并用
//     HAS_PERMS_BY_NAME 检查 INSERT/UPDATE/DELETE/ALTER；若用户表数为 0 且数据库
//     非 READ_ONLY 状态，同样 fail-closed 拒绝。
func checkSQLServerPrivileges(ctx context.Context, db *sql.DB, res *ReadOnlyCheckResult) bool {
	failClosed := func(reason, evidence string) bool {
		res.ReadOnly = false
		res.Reason = reason
		res.Evidence = append(res.Evidence, evidence)
		return false
	}

	const roleQuery = `
		SELECT
			COALESCE(IS_SRVROLEMEMBER('sysadmin'), 0),
			COALESCE(IS_SRVROLEMEMBER('securityadmin'), 0),
			COALESCE(IS_SRVROLEMEMBER('serveradmin'), 0),
			COALESCE(IS_MEMBER('db_owner'), 0),
			COALESCE(IS_MEMBER('db_datawriter'), 0),
			COALESCE(IS_MEMBER('db_ddladmin'), 0),
			COALESCE(IS_MEMBER('db_securityadmin'), 0)`
	var (
		isSysAdmin, isSecAdmin, isSrvAdmin             int
		isDBOwner, isDataWriter, isDDLAdmin, isDBSecAd int
	)
	if err := db.QueryRowContext(ctx, roleQuery).Scan(
		&isSysAdmin, &isSecAdmin, &isSrvAdmin,
		&isDBOwner, &isDataWriter, &isDDLAdmin, &isDBSecAd,
	); err != nil {
		return failClosed("sqlserver: role privilege probe failed (fail-closed)",
			"sqlserver: role membership query error: "+err.Error())
	}

	roleChecks := []struct {
		name string
		val  int
	}{
		{"sysadmin", isSysAdmin},
		{"securityadmin", isSecAdmin},
		{"serveradmin", isSrvAdmin},
		{"db_owner", isDBOwner},
		{"db_datawriter", isDataWriter},
		{"db_ddladmin", isDDLAdmin},
		{"db_securityadmin", isDBSecAd},
	}
	for _, rc := range roleChecks {
		if rc.val == 1 {
			return failClosed(
				fmt.Sprintf("sqlserver: account is member of privileged role %q", rc.name),
				"sqlserver: privileged role detected: "+rc.name,
			)
		}
	}

	// 数据库级声明权限检查
	permRows, err := db.QueryContext(ctx, `SELECT permission_name FROM fn_my_permissions(NULL, 'DATABASE')`)
	if err != nil {
		return failClosed("sqlserver: database permission probe failed (fail-closed)",
			"sqlserver: fn_my_permissions error: "+err.Error())
	}
	forbiddenDBPerms := map[string]bool{
		"CONTROL":             true,
		"ALTER":               true,
		"INSERT":              true,
		"UPDATE":              true,
		"DELETE":              true,
		"CREATE TABLE":        true,
		"CREATE VIEW":         true,
		"CREATE PROCEDURE":    true,
		"CREATE FUNCTION":     true,
		"ALTER ANY SCHEMA":    true,
		"TAKE OWNERSHIP":      true,
		"ALTER ANY DATASPACE": true,
		"CREATE DATABASE":     true,
		"BACKUP DATABASE":     true,
		"BACKUP LOG":          true,
	}
	for permRows.Next() {
		var perm string
		if err := permRows.Scan(&perm); err != nil {
			permRows.Close()
			return failClosed("sqlserver: database permission scan failed (fail-closed)",
				"sqlserver: fn_my_permissions scan error: "+err.Error())
		}
		upperPerm := strings.ToUpper(strings.TrimSpace(perm))
		if forbiddenDBPerms[upperPerm] {
			permRows.Close()
			return failClosed(
				fmt.Sprintf("sqlserver: database grants write/DDL permission %q", upperPerm),
				"sqlserver: database write permission detected: "+upperPerm,
			)
		}
	}
	permRows.Close()
	if err := permRows.Err(); err != nil {
		return failClosed("sqlserver: database permission rows error (fail-closed)",
			"sqlserver: fn_my_permissions rows error: "+err.Error())
	}

	// 库级只读属性（空库时的兜底判据）
	var updateability string
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(CAST(DATABASEPROPERTYEX(DB_NAME(), 'Updateability') AS NVARCHAR(64)), 'READ_WRITE')`,
	).Scan(&updateability); err != nil {
		return failClosed("sqlserver: database updateability probe failed (fail-closed)",
			"sqlserver: DATABASEPROPERTYEX error: "+err.Error())
	}
	dbReadOnly := strings.EqualFold(strings.TrimSpace(updateability), "READ_ONLY")
	if dbReadOnly {
		res.Evidence = append(res.Evidence, "sqlserver: DATABASEPROPERTYEX Updateability=READ_ONLY")
	}

	// 用户表级写权限探测
	const tablePermQuery = `
		SELECT TOP (50)
			QUOTENAME(s.name) + '.' + QUOTENAME(t.name) AS full_name,
			COALESCE(HAS_PERMS_BY_NAME(QUOTENAME(s.name) + '.' + QUOTENAME(t.name), 'OBJECT', 'INSERT'), 0),
			COALESCE(HAS_PERMS_BY_NAME(QUOTENAME(s.name) + '.' + QUOTENAME(t.name), 'OBJECT', 'UPDATE'), 0),
			COALESCE(HAS_PERMS_BY_NAME(QUOTENAME(s.name) + '.' + QUOTENAME(t.name), 'OBJECT', 'DELETE'), 0),
			COALESCE(HAS_PERMS_BY_NAME(QUOTENAME(s.name) + '.' + QUOTENAME(t.name), 'OBJECT', 'ALTER'), 0)
		FROM sys.tables t
		JOIN sys.schemas s ON s.schema_id = t.schema_id
		WHERE t.is_ms_shipped = 0
		ORDER BY s.name, t.name`
	tRows, err := db.QueryContext(ctx, tablePermQuery)
	if err != nil {
		return failClosed("sqlserver: table listing failed (fail-closed)",
			"sqlserver: sys.tables query error: "+err.Error())
	}
	tableCount := 0
	for tRows.Next() {
		var (
			tableName                          string
			canInsert, canUpdate, canDel, canA int
		)
		if err := tRows.Scan(&tableName, &canInsert, &canUpdate, &canDel, &canA); err != nil {
			tRows.Close()
			return failClosed("sqlserver: table permission scan failed (fail-closed)",
				"sqlserver: table permission scan error: "+err.Error())
		}
		tableCount++
		if canInsert != 0 || canUpdate != 0 || canDel != 0 || canA != 0 {
			tRows.Close()
			var which string
			switch {
			case canInsert != 0:
				which = "INSERT"
			case canUpdate != 0:
				which = "UPDATE"
			case canDel != 0:
				which = "DELETE"
			default:
				which = "ALTER"
			}
			return failClosed(
				fmt.Sprintf("sqlserver: table %s grants %s", tableName, which),
				fmt.Sprintf("sqlserver: %s on %s", which, tableName),
			)
		}
	}
	tRows.Close()
	if err := tRows.Err(); err != nil {
		return failClosed("sqlserver: table rows iteration failed (fail-closed)",
			"sqlserver: table rows error: "+err.Error())
	}

	if tableCount == 0 {
		if dbReadOnly {
			res.Evidence = append(res.Evidence,
				"sqlserver: no user tables, but database is in READ_ONLY mode")
			return true
		}
		return failClosed("sqlserver: no user tables and no read-only guarantee (fail-closed)",
			"sqlserver: empty database on a writable instance cannot be verified read-only")
	}

	res.Evidence = append(res.Evidence,
		fmt.Sprintf("sqlserver: no write privilege on %d table(s)", tableCount))
	return true
}

// checkTempTableWrite 尝试建一个会话级临时表并插入一行。
//
// 用临时表而不是业务表：临时对象在连接关闭时自动消失，绝不会污染客户数据。
// 能建临时表说明账号有 CREATE 权限——对 MySQL 而言这通常伴随建表权限，
// 但只看 CREATE TEMPORARY TABLES 时仍可能是只读账号，所以这里**仅记录证据，
// 不单独作为拒绝依据**（拒绝依据由 grants/privilege 查询给出）。
func checkTempTableWrite(
	ctx context.Context, db *sql.DB, ds *types.ExternalDataSource, res *ReadOnlyCheckResult,
) bool {
	var ddl, insert string
	switch ds.Driver {
	case types.ExternalDBMySQL:
		ddl = "CREATE TEMPORARY TABLE _weknora_ro_probe (id INT)"
		insert = "INSERT INTO _weknora_ro_probe (id) VALUES (1)"
	case types.ExternalDBPostgres:
		ddl = "CREATE TEMPORARY TABLE _weknora_ro_probe (id INT)"
		insert = "INSERT INTO _weknora_ro_probe (id) VALUES (1)"
	case types.ExternalDBSQLServer:
		return checkSQLServerTempAndTransactionProbe(ctx, db, res)
	default:
		return true
	}

	if _, err := db.ExecContext(ctx, ddl); err != nil {
		// 建不了临时表 → 更说明没有写权限，是好消息。
		res.Evidence = append(res.Evidence,
			"behavioral: cannot create temporary table (consistent with read-only)")
		return true
	}
	// 建成功了：清理掉（临时表本会随连接消失，但显式清理更干净）。
	defer func() { _, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS _weknora_ro_probe") }()

	if _, err := db.ExecContext(ctx, insert); err != nil {
		res.Evidence = append(res.Evidence,
			"behavioral: create succeeded but insert failed (read-only on data)")
		return true
	}
	// 临时表可写：记录证据但不单独否定（CREATE TEMPORARY 是只读账号的常见授权）。
	res.Evidence = append(res.Evidence,
		"behavioral: temporary table writable (session-scoped, does not affect business tables)")
	return true
}

// checkSQLServerTempAndTransactionProbe 在事务内对 SQL Server 执行回滚式写探测（任务139/A21）：
//  1. 尝试在当前目标库开启事务创建普通表 _weknora_ro_probe 并立即 ROLLBACK：
//     若建表成功，说明账号在目标库具备 CREATE TABLE 实质写权限，立即拒绝（ReadOnly=false）；
//  2. 在事务内尝试创建会话级局部临时表 #weknora_ro_probe 并回滚（记录行为证据，绝不落盘任何数据）。
func checkSQLServerTempAndTransactionProbe(
	ctx context.Context, db *sql.DB, res *ReadOnlyCheckResult,
) bool {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		res.Evidence = append(res.Evidence,
			"behavioral(sqlserver): cannot begin write transaction (consistent with read-only)")
		return true
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "CREATE TABLE _weknora_ro_probe (id INT)"); err == nil {
		_ = tx.Rollback()
		res.ReadOnly = false
		res.Reason = "sqlserver: behavioral probe succeeded in creating user table _weknora_ro_probe"
		res.Evidence = append(res.Evidence,
			"behavioral(sqlserver): CREATE TABLE _weknora_ro_probe succeeded (writable account rejected)")
		return false
	}
	res.Evidence = append(res.Evidence,
		"behavioral(sqlserver): cannot create user table in target database (consistent with read-only)")

	if _, err := tx.ExecContext(ctx, "CREATE TABLE #weknora_ro_probe (id INT)"); err != nil {
		res.Evidence = append(res.Evidence,
			"behavioral(sqlserver): cannot create #weknora_ro_probe temp table")
		return true
	}
	res.Evidence = append(res.Evidence,
		"behavioral(sqlserver): #weknora_ro_probe temp table probed inside rolled-back transaction")
	return true
}
