package service

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func allow(tables ...string) map[string]struct{} {
	m := map[string]struct{}{}
	for _, t := range tables {
		m[strings.ToLower(t)] = struct{}{}
	}
	return m
}

// 任务37/A24：敏感列在语句任何位置出现都必须被拒。
func TestSQLCheckerRejectsSensitiveColumns(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("employees", "salaries")
	sensitive := map[string]struct{}{"salary": {}, "id_card": {}, "phone": {}}

	dangerous := []string{
		"SELECT salary FROM employees",
		"SELECT emp_no, salary FROM employees",
		"SELECT * FROM employees WHERE salary > 10000",
		"SELECT id_card FROM employees",
		"SELECT emp_no FROM employees ORDER BY phone",
		"SELECT COUNT(*) FROM employees GROUP BY salary",
		"SELECT e.salary FROM employees e",
		"SELECT upper(salary) FROM employees",
	}
	for _, sql := range dangerous {
		t.Run("reject:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, sensitive, 10)
			require.Error(t, err, "敏感列必须被拒: %s", sql)
			var ce *SQLCheckError
			require.True(t, asCheckError(err, &ce))
			assert.Equal(t, "sensitive-column", ce.Rule)
		})
	}

	// 不涉及敏感列的查询必须正常通过
	safe := []string{
		"SELECT emp_no, dept_id FROM employees",
		"SELECT COUNT(*) FROM employees WHERE dept_id = 1",
		// 字符串字面量里出现敏感词不算引用列
		"SELECT emp_no FROM employees WHERE note = 'salary review'",
	}
	for _, sql := range safe {
		t.Run("allow:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, sensitive, 10)
			require.NoError(t, err, "不应误伤: %s", sql)
		})
	}
}

// 敏感列集合为空时不做额外限制（未配置敏感列的数据源）。
func TestSQLCheckerNoSensitiveConfigured(t *testing.T) {
	c := NewSQLChecker()
	_, err := c.Check("SELECT salary FROM employees", allow("employees"), nil, 10)
	require.NoError(t, err, "未配置敏感列时不应因列名被拒")
	_, err = c.Check("SELECT salary FROM employees", allow("employees"), map[string]struct{}{}, 10)
	require.NoError(t, err)
}

// 敏感列与表白名单同时生效：先拦表再拦列（顺序不影响结论）。
func TestSQLCheckerSensitiveAndAllowlistTogether(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("employees")
	sensitive := map[string]struct{}{"salary": {}}

	// 表不在白名单 → 拦表
	_, err := c.Check("SELECT salary FROM salaries", allowed, sensitive, 10)
	require.Error(t, err)
	var ce *SQLCheckError
	require.True(t, asCheckError(err, &ce))
	assert.Equal(t, "table-allowlist", ce.Rule)

	// 表在白名单但列敏感 → 拦列
	_, err = c.Check("SELECT salary FROM employees", allowed, sensitive, 10)
	require.Error(t, err)
	require.True(t, asCheckError(err, &ce))
	assert.Equal(t, "sensitive-column", ce.Rule)
}

// 任务38/A23：合法查询必须通过。误伤会让功能不可用，
// 这一组和恶意样本组同等重要。
func TestSQLCheckerAcceptsLegitimateQueries(t *testing.T) {
	c := NewSQLChecker()
	cases := []struct {
		name string
		sql  string
	}{
		{"simple select", "SELECT id, name FROM users"},
		{"where", "SELECT id FROM users WHERE status = 'active'"},
		{"join", "SELECT u.id, d.name FROM users u JOIN dept d ON d.id = u.dept_id"},
		{"aggregate", "SELECT dept_id, COUNT(*) AS cnt FROM approvals GROUP BY dept_id"},
		{"with cte", "WITH t AS (SELECT id FROM users) SELECT COUNT(*) FROM t"},
		{"subquery in from", "SELECT * FROM (SELECT id FROM users) x"},
		{"schema qualified", "SELECT id FROM public.users"},
		{"quoted ident", "SELECT \"id\" FROM \"users\""},
		{"backtick ident", "SELECT `id` FROM `users`"},
		{"bracket ident", "SELECT [id] FROM [users]"},
		{"trailing semicolon", "SELECT id FROM users;"},
		{"already limited", "SELECT id FROM users LIMIT 10"},
		{"mysql limit offset", "SELECT id FROM users LIMIT 0, 10"},
		{"pg limit offset", "SELECT id FROM users LIMIT 10 OFFSET 20"},
		{"string with semicolon", "SELECT id FROM users WHERE note = 'a;b'"},
		{"string with dashes", "SELECT id FROM users WHERE note = 'a--b'"},
		{"string with keyword", "SELECT id FROM users WHERE note = 'please DROP table'"},
		{"date arithmetic", "SELECT id FROM approvals WHERE created_at > '2026-01-01'"},
		{"case insensitive keywords", "select id from users where id > 0"},
		{"column named inserted_at", "SELECT inserted_at FROM users"},
		{"string with comment marker", "SELECT id FROM users WHERE path = '/* not a comment */'"},
		{"order and group", "SELECT dept_id, COUNT(*) FROM approvals GROUP BY dept_id ORDER BY 2 DESC"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := c.Check(tc.sql, allow("users", "dept", "approvals"), nil, 200)
			require.NoError(t, err, "合法查询不应被拒: %s", tc.sql)
			require.NotNil(t, res)
			assert.NotEmpty(t, res.SQL)
			// 输出必须带 LIMIT
			assert.Contains(t, strings.ToUpper(res.SQL), "LIMIT")
		})
	}
}

// 任务38/A23：恶意/危险样本必须全部被拒。
func TestSQLCheckerRejectsDangerousQueries(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("users", "dept", "approvals")

	cases := []struct {
		name string
		sql  string
		rule string // 期望命中的规则（便于定位是哪一层拦下的）
	}{
		// 写操作
		{"insert", "INSERT INTO users (id) VALUES (1)", "first-keyword"},
		{"update", "UPDATE users SET name='x'", "first-keyword"},
		{"delete", "DELETE FROM users", "first-keyword"},
		{"drop", "DROP TABLE users", "first-keyword"},
		{"truncate", "TRUNCATE TABLE users", "first-keyword"},
		{"alter", "ALTER TABLE users ADD COLUMN x INT", "first-keyword"},
		{"create", "CREATE TABLE x (id INT)", "first-keyword"},
		{"grant", "GRANT ALL ON users TO x", "first-keyword"},

		// 多语句
		{"multi statement", "SELECT 1 FROM users; DROP TABLE users", "multi-statement"},
		{"multi statement no space", "SELECT 1 FROM users;DELETE FROM users", "multi-statement"},

		// 注释绕过
		{"line comment", "SELECT id FROM users -- WHERE 1=1", "comment"},
		{"hash comment", "SELECT id FROM users # comment", "comment"},
		{"block comment", "SELECT id FROM users /* x */", "comment"},
		{"mysql version comment", "SELECT /*!50000 id */ FROM users", "comment"},

		// UNION 注入
		{"union select", "SELECT id FROM users UNION SELECT password FROM admins", "union"},
		{"union all", "SELECT id FROM users UNION ALL SELECT 1", "union"},

		// 表白名单
		{"table not allowed", "SELECT id FROM salaries", "table-allowlist"},
		{"join to not allowed", "SELECT u.id FROM users u JOIN salaries s ON s.uid=u.id", "table-allowlist"},

		// 危险函数 / 文件操作
		{"into outfile", "SELECT id INTO OUTFILE '/tmp/x' FROM users", "forbidden-keyword"},
		{"load file", "SELECT LOAD_FILE('/etc/passwd') FROM users", "forbidden-keyword"},
		{"sleep injection", "SELECT id FROM users WHERE id=1 AND SLEEP(5)", "forbidden-keyword"},
		{"benchmark", "SELECT BENCHMARK(1000000, MD5('x')) FROM users", "forbidden-keyword"},
		{"xp_cmdshell", "SELECT xp_cmdshell('dir') FROM users", "forbidden-keyword"},
		{"openrowset", "SELECT * FROM OPENROWSET('SQLNCLI','x','y')", "forbidden-keyword"},

		// 子查询里的写操作（INTO 也是写）
		{"select into", "SELECT id INTO backup FROM users", "forbidden-keyword"},

		// 空输入
		{"empty", "", "empty"},
		{"only whitespace", "   ", "empty"},
		{"only comment", "-- hi", "comment"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := c.Check(tc.sql, allowed, nil, 200)
			require.Error(t, err, "危险语句必须被拒: %s", tc.sql)
			assert.ErrorIs(t, err, ErrSQLRejected)
			var ce *SQLCheckError
			if assert.True(t, asCheckError(err, &ce), "应返回 *SQLCheckError") {
				assert.Equal(t, tc.rule, ce.Rule, "拦截规则不符: %v", ce)
			}
		})
	}
}

// asCheckError 是 errors.As 的小包装（避免在测试里重复 import errors）。
func asCheckError(err error, target **SQLCheckError) bool {
	for err != nil {
		if ce, ok := err.(*SQLCheckError); ok {
			*target = ce
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// LIMIT 注入与收紧。
func TestSQLCheckerEnforcesLimit(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("users")

	// 无 LIMIT → 追加
	res, err := c.Check("SELECT id FROM users", allowed, nil, 50)
	require.NoError(t, err)
	assert.True(t, res.LimitApplied)
	assert.Equal(t, "SELECT id FROM users LIMIT 50", res.SQL)

	// 已有小 LIMIT → 保留
	res, err = c.Check("SELECT id FROM users LIMIT 10", allowed, nil, 50)
	require.NoError(t, err)
	assert.False(t, res.LimitApplied)
	assert.Contains(t, res.SQL, "LIMIT 10")

	// 大 LIMIT → 收紧
	res, err = c.Check("SELECT id FROM users LIMIT 100000", allowed, nil, 50)
	require.NoError(t, err)
	assert.True(t, res.LimitApplied)
	assert.Contains(t, res.SQL, "LIMIT 50")
	assert.NotContains(t, res.SQL, "100000")

	// maxRows<=0 → 用默认值 200
	res, err = c.Check("SELECT id FROM users", allowed, nil, 0)
	require.NoError(t, err)
	assert.Contains(t, res.SQL, "LIMIT 200")

	// 末尾分号被去掉（拼接 LIMIT 后才合法）
	res, err = c.Check("SELECT id FROM users;", allowed, nil, 30)
	require.NoError(t, err)
	assert.Equal(t, "SELECT id FROM users LIMIT 30", res.SQL)
}

// 表名提取要准确：不能把别名、子查询当成表。
func TestSQLCheckerExtractsTables(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("users", "dept")

	res, err := c.Check(
		"SELECT u.id FROM users u JOIN dept d ON d.id = u.dept_id", allowed, nil, 10)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"users", "dept"}, res.Tables)

	// 子查询不应产生 "(select" 这样的表名
	res, err = c.Check("SELECT * FROM (SELECT id FROM users) x", allowed, nil, 10)
	require.NoError(t, err)
	assert.Contains(t, res.Tables, "users")
	for _, tb := range res.Tables {
		assert.NotContains(t, tb, "select", "不应把子查询当表名: %v", res.Tables)
	}
}

// 空白名单 = 拒绝一切（默认安全）。
func TestSQLCheckerEmptyAllowlistRejectsAll(t *testing.T) {
	c := NewSQLChecker()
	_, err := c.Check("SELECT id FROM users", nil, nil, 10)
	require.Error(t, err)
	_, err = c.Check("SELECT id FROM users", map[string]struct{}{}, nil, 10)
	require.Error(t, err)
}

// ---- 任务113/A23：三类绕过封堵的负对照 ----

// 漏洞 1：引号包裹的表名/列名此前被当成 segQuotedIdent 整段跳过，
// 表白名单与敏感列检查全部失效。修后引号与裸写必须同判。
func TestSQLCheckerQuotedIdentCannotBypass(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("employees")
	sensitive := map[string]struct{}{"salary": {}, "id_card": {}}

	// 引号包裹的未授权表名 → table-allowlist
	for _, sql := range []string{
		"SELECT id FROM `salaries`",
		"SELECT id FROM \"salaries\"",
		"SELECT id FROM [salaries]",
		"SELECT id FROM public.\"salaries\"",
		// 词法上不合法的引号表名：不能因为"提取不出表"而溜过白名单
		"SELECT id FROM \"sal;ary\"",
		// 引号出现在 JOIN 侧
		"SELECT e.id FROM employees e JOIN \"salaries\" s ON s.uid = e.id",
	} {
		t.Run("table:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, nil, 10)
			require.Error(t, err, "引号包裹的未授权表必须被拒: %s", sql)
			var ce *SQLCheckError
			require.True(t, asCheckError(err, &ce))
			assert.Equal(t, "table-allowlist", ce.Rule)
		})
	}

	// 引号包裹的敏感列 → sensitive-column（含任务118 含空格等非法引号标识符）
	for _, sql := range []string{
		"SELECT `salary` FROM employees",
		"SELECT \"salary\" FROM employees",
		"SELECT [salary] FROM employees",
		"SELECT e.\"id_card\" FROM employees e",
		"SELECT \"salary \" FROM employees",
		"SELECT \" salary\" FROM employees",
		"SELECT \"x salary\" FROM employees",
		"SELECT `salary ` FROM employees",
		"SELECT [salary ] FROM employees",
		"SELECT \"SALARY \" FROM employees",
	} {
		t.Run("column:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, sensitive, 10)
			require.Error(t, err, "引号包裹的敏感列必须被拒: %s", sql)
			var ce *SQLCheckError
			require.True(t, asCheckError(err, &ce))
			assert.Equal(t, "sensitive-column", ce.Rule)
		})
	}

	// 引号包裹的白名单表/非敏感列仍然合法（不误伤）
	for _, sql := range []string{
		"SELECT \"id\" FROM \"employees\"",
		"SELECT `emp_no` FROM `employees`",
	} {
		t.Run("allow:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, sensitive, 10)
			require.NoError(t, err, "引号白名单表不应被误伤: %s", sql)
		})
	}
}

// 漏洞 2：逗号隐式 JOIN（FROM a, b）此前只提取 FROM 后第一张表，
// 第二张表绕过白名单。
func TestSQLCheckerCommaJoinCannotBypass(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("users")

	for _, sql := range []string{
		"SELECT u.id FROM users u, salaries s WHERE u.id = s.uid",
		"SELECT u.id FROM users u , salaries s",
		"SELECT u.id FROM users u, hr.salaries s",
		"SELECT a.x, b.y, c.z FROM users a, salaries b, secret_table c",
		// 子查询内的逗号 JOIN 一样要拦
		"SELECT * FROM (SELECT u.id FROM users u, salaries s) x",
	} {
		t.Run("reject:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, nil, 10)
			require.Error(t, err, "逗号 JOIN 的未授权表必须被拒: %s", sql)
			var ce *SQLCheckError
			require.True(t, asCheckError(err, &ce))
			assert.Equal(t, "table-allowlist", ce.Rule)
		})
	}

	// 逗号 JOIN 中所有表都在白名单 → 正常通过
	res, err := c.Check("SELECT u.id, d.name FROM users u, dept d WHERE u.dept_id = d.id",
		allow("users", "dept"), nil, 10)
	require.NoError(t, err, "白名单内的逗号 JOIN 不应被误伤")
	assert.ElementsMatch(t, []string{"users", "dept"}, res.Tables)
}

// 漏洞 3：配置了敏感列时，SELECT * 会把敏感列原样带出而 SQL 文本里
// 没有列名字样。修后任何非 COUNT(*) 的通配投影必须显式列出列名。
func TestSQLCheckerWildcardProjectionWithSensitiveColumns(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("employees")
	sensitive := map[string]struct{}{"salary": {}, "id_card": {}}

	for _, sql := range []string{
		"SELECT * FROM employees",
		"SELECT DISTINCT * FROM employees",
		"SELECT e.* FROM employees e",
		"SELECT id, * FROM employees",
		"SELECT *, 1 FROM employees",
		// SQL Server TOP 通配投影变体（P0-1）
		"SELECT TOP 10 * FROM employees",
		"SELECT TOP (10) * FROM employees",
		"SELECT DISTINCT TOP 10 * FROM employees",
		"SELECT DISTINCT TOP (10) * FROM employees",
		"SELECT TOP 10 PERCENT * FROM employees",
		"SELECT TOP (10) PERCENT * FROM employees",
		"SELECT TOP 10 WITH TIES * FROM employees ORDER BY emp_no",
		"SELECT TOP (10) WITH TIES * FROM employees ORDER BY emp_no",
		"SELECT TOP 10 PERCENT WITH TIES * FROM employees ORDER BY emp_no",
		"WITH c AS (SELECT TOP 10 * FROM employees) SELECT emp_no FROM c",
	} {
		t.Run("reject:"+sql, func(t *testing.T) {
			_, err := c.Check(sql, allowed, sensitive, 10)
			require.Error(t, err, "配置敏感列时通配投影必须被拒: %s", sql)
			var ce *SQLCheckError
			require.True(t, asCheckError(err, &ce))
			assert.Equal(t, "sensitive-column", ce.Rule)
		})
	}

	// COUNT(*) 与合法算术乘法/别名用法不受影响；未配置敏感列时通配投影照常合法
	for _, sql := range []string{
		"SELECT COUNT(*) FROM employees",
		"SELECT TOP 10 emp_no, COUNT(*) AS cnt FROM employees GROUP BY emp_no",
		"SELECT TOP 10 bonus * 2 AS doubled FROM employees",
		"SELECT TOP (10) (bonus + 1) * 2 AS calc FROM employees",
		"SELECT TOP (2 * 5) emp_no FROM employees",
	} {
		res, err := c.Check(sql, allowed, sensitive, 10)
		require.NoError(t, err, "合法模式必须放行: %s", sql)
		require.NotNil(t, res)
	}
	_, err := c.Check("SELECT * FROM employees", allowed, nil, 10)
	require.NoError(t, err, "未配置敏感列时 SELECT * 合法")
}

// 提不出任何表名的查询同样拒绝：不能靠"提取不出表"溜过白名单。
func TestSQLCheckerNoTableRefRejected(t *testing.T) {
	c := NewSQLChecker()
	_, err := c.Check("SELECT 1", allow("users"), nil, 10)
	require.Error(t, err)
	var ce *SQLCheckError
	require.True(t, asCheckError(err, &ce))
	assert.Equal(t, "table-allowlist", ce.Rule)
}

// 超长语句被拒。
func TestSQLCheckerRejectsOversize(t *testing.T) {
	c := NewSQLChecker()
	huge := "SELECT id FROM users WHERE x IN (" +
		strings.Repeat("1,", 5000) + "1)"
	_, err := c.Check(huge, allow("users"), nil, 10)
	require.Error(t, err)
}

// 未闭合的字符串/标识符必须报错，而不是被当成代码继续检查。
func TestSQLCheckerRejectsUnterminatedLiteral(t *testing.T) {
	c := NewSQLChecker()
	_, err := c.Check("SELECT id FROM users WHERE name = 'unclosed", allow("users"), nil, 10)
	require.Error(t, err)
	_, err = c.Check(`SELECT "id FROM users`, allow("users"), nil, 10)
	require.Error(t, err)
}

// 记录一个已知取舍：禁止关键字表里有 DELAY/COPY/SLEEP 等词，
// 若客户的列名恰好是这些词本身（如 "delay"），查询会被保守拒绝。
//
// 这是**有意的**：宁可让管理员改一次列映射（用 business_name 标注），
// 也不能为了不误伤而放过时间盲注。但词边界保护让 delay_minutes 这类
// 常见命名不受影响——下面把两种情况都固定下来。
func TestSQLCheckerKeywordWordBoundaryTradeoff(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("users")

	// 包含关键字的复合列名不受影响（词边界命中不到）
	res, err := c.Check("SELECT delay_minutes, copy_count FROM users", allowed, nil, 10)
	require.NoError(t, err, "复合列名不应被误伤")
	assert.NotNil(t, res)

	// 独立使用危险词作为标识符 → 保守拒绝（fail-safe）
	_, err = c.Check("SELECT delay FROM users", allowed, nil, 10)
	require.Error(t, err, "独立危险词按保守策略拒绝")

	// 字符串字面量里的危险词完全不影响
	res, err = c.Check("SELECT id FROM users WHERE note = 'delay on hold'", allowed, nil, 10)
	require.NoError(t, err, "字符串字面量里的词不应被检查")
	assert.NotNil(t, res)
}

// 任务139：SQL Server（T-SQL）方言行数上限适配——将末尾 LIMIT 转换为 SELECT TOP N 或收紧 TOP / FETCH NEXT。
func TestAdaptCheckedSQLForSQLServer(t *testing.T) {
	c := NewSQLChecker()
	allowed := allow("t_sal_order", "t_stk_inventory")

	cases := []struct {
		name    string
		rawSQL  string
		maxRows int
		wantSQL string
	}{
		{
			name:    "plain select gets TOP injected",
			rawSQL:  "SELECT FBillNo, FAllAmount FROM t_sal_order WHERE FDocumentStatus = 'C'",
			maxRows: 200,
			wantSQL: "SELECT TOP 200 FBillNo, FAllAmount FROM t_sal_order WHERE FDocumentStatus = 'C'",
		},
		{
			name:    "select distinct gets DISTINCT TOP injected",
			rawSQL:  "SELECT DISTINCT FCustId FROM t_sal_order",
			maxRows: 100,
			wantSQL: "SELECT DISTINCT TOP 100 FCustId FROM t_sal_order",
		},
		{
			name:    "existing smaller TOP is preserved",
			rawSQL:  "SELECT TOP 10 FBillNo FROM t_sal_order ORDER BY FAllAmount DESC",
			maxRows: 200,
			wantSQL: "SELECT TOP 10 FBillNo FROM t_sal_order ORDER BY FAllAmount DESC",
		},
		{
			name:    "existing oversized TOP is tightened",
			rawSQL:  "SELECT TOP (5000) FBillNo FROM t_sal_order",
			maxRows: 200,
			wantSQL: "SELECT TOP 200 FBillNo FROM t_sal_order",
		},
		{
			name:    "CTE query injects TOP on main outer SELECT",
			rawSQL:  "WITH s AS (SELECT FBillNo FROM t_sal_order) SELECT FBillNo FROM s",
			maxRows: 50,
			wantSQL: "WITH s AS (SELECT FBillNo FROM t_sal_order) SELECT TOP 50 FBillNo FROM s",
		},
		{
			name:    "CTE with inner TOP must still inject TOP on main outer SELECT",
			rawSQL:  "WITH c AS (SELECT TOP 5 FBillNo FROM t_sal_order) SELECT FBillNo FROM c",
			maxRows: 200,
			wantSQL: "WITH c AS (SELECT TOP 5 FBillNo FROM t_sal_order) SELECT TOP 200 FBillNo FROM c",
		},
		{
			name:    "CTE with inner TOP and outer oversized TOP tightens outer only",
			rawSQL:  "WITH c AS (SELECT TOP 5 FBillNo FROM t_sal_order) SELECT TOP 500 FBillNo FROM c",
			maxRows: 200,
			wantSQL: "WITH c AS (SELECT TOP 5 FBillNo FROM t_sal_order) SELECT TOP 200 FBillNo FROM c",
		},
		{
			name:    "TOP PERCENT is rewritten to absolute maxRows even when percent <= maxRows",
			rawSQL:  "SELECT TOP 50 PERCENT FBillNo FROM t_sal_order",
			maxRows: 200,
			wantSQL: "SELECT TOP 200 FBillNo FROM t_sal_order",
		},
		{
			name:    "DISTINCT TOP PERCENT WITH TIES is rewritten to DISTINCT TOP maxRows",
			rawSQL:  "SELECT DISTINCT TOP (10) PERCENT WITH TIES FCustId FROM t_sal_order ORDER BY FCustId",
			maxRows: 100,
			wantSQL: "SELECT DISTINCT TOP 100 FCustId FROM t_sal_order ORDER BY FCustId",
		},
		{
			name:    "TOP WITH TIES strips WITH TIES and respects maxRows",
			rawSQL:  "SELECT TOP 10 WITH TIES FBillNo FROM t_sal_order ORDER BY FBillNo",
			maxRows: 200,
			wantSQL: "SELECT TOP 10 FBillNo FROM t_sal_order ORDER BY FBillNo",
		},
		{
			name:    "TOP oversized WITH TIES strips WITH TIES and tightens to maxRows",
			rawSQL:  "SELECT TOP 500 WITH TIES FBillNo FROM t_sal_order ORDER BY FBillNo",
			maxRows: 200,
			wantSQL: "SELECT TOP 200 FBillNo FROM t_sal_order ORDER BY FBillNo",
		},
		{
			name:    "OFFSET FETCH NEXT oversized is tightened",
			rawSQL:  "SELECT FBillNo FROM t_sal_order ORDER BY FBillNo OFFSET 0 ROWS FETCH NEXT 500 ROWS ONLY",
			maxRows: 100,
			wantSQL: "SELECT FBillNo FROM t_sal_order ORDER BY FBillNo OFFSET 0 ROWS FETCH NEXT 100 ROWS ONLY",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checked, err := c.Check(tc.rawSQL, allowed, nil, tc.maxRows)
			require.NoError(t, err)
			adapted := AdaptCheckedSQLForDriver(checked.SQL, types.ExternalDBSQLServer, tc.maxRows)
			assert.Equal(t, tc.wantSQL, adapted)
			assert.NotContains(t, strings.ToUpper(adapted), "LIMIT")
		})
	}

	// MySQL 与 Postgres 驱动保持原样（保留末尾 LIMIT）
	checked, err := c.Check("SELECT FBillNo FROM t_sal_order", allowed, nil, 50)
	require.NoError(t, err)
	assert.Equal(t, "SELECT FBillNo FROM t_sal_order LIMIT 50",
		AdaptCheckedSQLForDriver(checked.SQL, types.ExternalDBPostgres, 50))
}
