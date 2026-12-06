package service

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// SQL 静态检查（阶段3 任务38/A23）。
//
// 定位：这是**第二层**防御，不是唯一防线。第三层是数据库只读账号
// （任务33）——静态检查是概率性的，只读账号是确定性的。两层叠加的意义是：
// 静态检查挡住绝大多数明显攻击（并给出可读的拒绝理由），只读账号兜住漏网。
//
// 为什么不用 AST 解析器：MySQL/PG/SQL Server 三种方言各需一个解析器，
// 依赖重且各有解析失败的情形；而"解析失败即拒绝"会误伤合法查询。
// 这里选择**保守的词法检查**：规则少、可读、可测，宁可多拒不可漏放。
//
// 为什么必须先做词法切分再做关键字匹配：字符串字面量 'a;DROP' 与标识符
// `weird;name` 里的分号/关键字不是 SQL 语法，直接正则匹配会误伤。

// SQLCheckError 是拒绝原因（带可读说明，供 API 返回给管理员）。
type SQLCheckError struct {
	Rule   string // 规则标识，便于测试与日志聚合
	Detail string
}

func (e *SQLCheckError) Error() string {
	return fmt.Sprintf("sql rejected (%s): %s", e.Rule, e.Detail)
}

// ErrSQLRejected 用于 errors.Is 判定。
var ErrSQLRejected = errors.New("sql rejected")

func (e *SQLCheckError) Is(target error) bool { return target == ErrSQLRejected }

// SQLCheckResult 是检查结论。
type SQLCheckResult struct {
	// SQL 是最终可执行的语句（可能被补上/改写 LIMIT）。
	SQL string
	// Tables 是语句引用的表名（已小写）。
	Tables []string
	// LimitApplied 报告是否追加或收紧了 LIMIT。
	LimitApplied bool
	// Warnings 是放行但值得记录的情况（例如原 SQL 带 LIMIT 过大被改写）。
	Warnings []string
}

// SQLChecker 检查一条 NL2SQL 产物是否可安全执行。
type SQLChecker interface {
	// Check 返回 nil error 表示可执行；*SQLCheckError 表示拒绝。
	// allowTables 为允许访问的表（小写）；为空表示拒绝所有表引用。
	// sensitiveColumns 为敏感列名集合（小写）；语句中出现即拒绝（A24）。
	Check(
		sqlText string, allowTables map[string]struct{},
		sensitiveColumns map[string]struct{}, maxRows int,
	) (*SQLCheckResult, error)
}

// NewSQLChecker constructs the checker.
func NewSQLChecker() SQLChecker { return &sqlChecker{} }

const (
	// maxSQLLength 单条语句长度上限：正常 NL2SQL 产物远小于此。
	maxSQLLength = 8 << 10
	// defaultMaxRows 未给上限时的默认行数。
	defaultMaxRows = 200
)

type sqlChecker struct{}

// 禁止出现的关键字（按词边界匹配）。覆盖 DML/DDL/DCL/管理命令与常见注入手法。
// 全部大写，与被检查文本的大写形式比较。
var sqlForbiddenKeywords = []string{
	// DML / DDL
	"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "TRUNCATE",
	"CREATE", "REPLACE", "MERGE", "RENAME",
	// DCL / 管理
	"GRANT", "REVOKE", "SET", "CALL", "EXEC", "EXECUTE", "DO", "HANDLER",
	"LOAD", "OUTFILE", "DUMPFILE", "SHUTDOWN", "KILL", "FLUSH", "RESET",
	// 锁 / 事务副作用
	"LOCK", "UNLOCK", "COMMIT", "ROLLBACK", "SAVEPOINT", "START",
	// SQL Server 特有危险面
	"XP_CMDSHELL", "SP_EXECUTESQL", "OPENROWSET", "OPENQUERY", "OPENDATASOURCE",
	"BULK", "BACKUP", "RESTORE", "RECONFIGURE", "DBCC",
	// 写文件 / 延迟注入（SELECT ... INTO 也是写）
	"INTO",
	// 危险函数：读文件、时间盲注、DNS 外带
	// 这些出现在 SELECT 里，首关键字检查与写关键字检查都拦不住——
	// 现场测试发现 LOAD_FILE / SLEEP / BENCHMARK 全部漏网。
	"LOAD_FILE", "SLEEP", "BENCHMARK", "PG_SLEEP", "WAITFOR", "DELAY",
	"UTL_HTTP", "UTL_INADDR", "DBLINK", "COPY", "PG_READ_FILE",
	"PG_READ_BINARY_FILE", "PG_LS_DIR", "PG_STAT_FILE", "LO_IMPORT", "LO_EXPORT", "SET_CONFIG",
}

// checkSQL 实现见下。流程：
//  1. 长度与首关键字
//  2. 词法切分（剥离字符串字面量、标识符引用、注释）
//  3. 注释一律拒绝
//  4. 禁止关键字
//  5. 多语句（';'）
//  6. UNION
//  7. 表名白名单
//  8. LIMIT 注入/收紧
func (c *sqlChecker) Check(
	sqlText string, allowTables map[string]struct{},
	sensitiveColumns map[string]struct{}, maxRows int,
) (*SQLCheckResult, error) {
	if len(sqlText) > maxSQLLength {
		return nil, &SQLCheckError{Rule: "length", Detail: "statement exceeds 8KB"}
	}
	trimmed := strings.TrimSpace(sqlText)
	if trimmed == "" {
		return nil, &SQLCheckError{Rule: "empty", Detail: "empty statement"}
	}

	segs, err := lexSQL(trimmed)
	if err != nil {
		return nil, err
	}

	// 注释一律拒绝：注释是最常见的绕过手段（/*!50000 UNION*/ 之类）。
	for _, s := range segs {
		if s.kind == segComment {
			return nil, &SQLCheckError{
				Rule: "comment", Detail: "comments are not allowed in generated SQL",
			}
		}
	}

	// 去掉结尾空语句后，中间不得再有分号。
	if err := checkSingleStatement(segs); err != nil {
		return nil, err
	}

	// 首关键字必须是 SELECT / WITH。
	first := firstCodeKeyword(segs)
	if first != "SELECT" && first != "WITH" {
		return nil, &SQLCheckError{
			Rule:   "first-keyword",
			Detail: fmt.Sprintf("statement must start with SELECT or WITH, got %q", first),
		}
	}

	// 禁止关键字（只检查代码段，避免误伤字符串字面量里的同名词）。
	if kw, ok := findForbiddenKeyword(segs); ok {
		return nil, &SQLCheckError{
			Rule: "forbidden-keyword", Detail: "forbidden keyword: " + kw,
		}
	}

	// UNION 拒绝（客户场景不需要；UNION 是注入常用手段）。
	if hasCodeKeyword(segs, "UNION") {
		return nil, &SQLCheckError{
			Rule: "union", Detail: "UNION is not allowed",
		}
	}

	// 表名白名单。
	tables := extractTables(segs)
	if err := checkTablesAllowed(tables, allowTables); err != nil {
		return nil, err
	}

	// 敏感列（任务37/A24）：语句中任何位置出现敏感列名即拒绝。
	// 这是"敏感数据不出库"的最后一道应用层保证——即使模型被诱导
	// 去查 salary/id_card，也在执行前被拦下。
	if err := checkSensitiveColumns(segs, sensitiveColumns); err != nil {
		return nil, err
	}

	// LIMIT 注入 / 收紧。
	out, limitApplied, warnings := enforceLimit(trimmed, maxRows)

	return &SQLCheckResult{
		SQL: out, Tables: tables,
		LimitApplied: limitApplied, Warnings: warnings,
	}, nil
}

// lexSQL 把 SQL 切成代码段/字符串段/标识符引用段/注释段。
// 这一步是整个检查的基础：之后的关键字与分号检查只看代码段。
type segKind int

const (
	segCode segKind = iota
	segString
	segQuotedIdent // "x" / `x` / [x]
	segComment
)

type sqlSeg struct {
	kind segKind
	text string
}

func lexSQL(s string) ([]sqlSeg, error) {
	var segs []sqlSeg
	var cur strings.Builder
	flushCode := func() {
		if cur.Len() > 0 {
			segs = append(segs, sqlSeg{kind: segCode, text: cur.String()})
			cur.Reset()
		}
	}

	i := 0
	for i < len(s) {
		ch := s[i]
		switch {
		// 行注释：-- 或 #
		case (ch == '-' && i+1 < len(s) && s[i+1] == '-') || ch == '#':
			flushCode()
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				segs = append(segs, sqlSeg{kind: segComment, text: s[i:]})
				return segs, nil
			}
			segs = append(segs, sqlSeg{kind: segComment, text: s[i : i+end]})
			i += end

		// 块注释
		case ch == '/' && i+1 < len(s) && s[i+1] == '*':
			flushCode()
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return nil, &SQLCheckError{Rule: "comment", Detail: "unterminated block comment"}
			}
			segs = append(segs, sqlSeg{kind: segComment, text: s[i : i+2+end+2]})
			i += 2 + end + 2

		// 字符串字面量：'...'，支持 '' 转义
		case ch == '\'':
			flushCode()
			var b strings.Builder
			b.WriteByte(ch)
			j := i + 1
			closed := false
			for j < len(s) {
				if s[j] == '\'' {
					if j+1 < len(s) && s[j+1] == '\'' { // '' 转义
						b.WriteString("''")
						j += 2
						continue
					}
					b.WriteByte('\'')
					j++
					closed = true
					break
				}
				if s[j] == '\\' && j+1 < len(s) { // 反斜杠转义（MySQL 默认）
					b.WriteByte(s[j])
					b.WriteByte(s[j+1])
					j += 2
					continue
				}
				b.WriteByte(s[j])
				j++
			}
			if !closed {
				return nil, &SQLCheckError{Rule: "syntax", Detail: "unterminated string literal"}
			}
			segs = append(segs, sqlSeg{kind: segString, text: b.String()})
			i = j

		// PostgreSQL 美元引号字符串：$$...$$ 或 $tag$...$tag$
		case ch == '$':
			if tagLen, ok := matchPostgresDollarTag(s[i:]); ok {
				flushCode()
				tag := s[i : i+tagLen]
				end := strings.Index(s[i+tagLen:], tag)
				if end < 0 {
					return nil, &SQLCheckError{Rule: "syntax", Detail: "unterminated dollar-quoted string literal"}
				}
				total := tagLen + end + tagLen
				segs = append(segs, sqlSeg{kind: segString, text: s[i : i+total]})
				i += total
				continue
			}
			cur.WriteByte(ch)
			i++

		// 双引号 / 反引号 / 方括号标识符
		case ch == '"' || ch == '`' || ch == '[':
			flushCode()
			closer := ch
			if ch == '[' {
				closer = ']'
			}
			end := strings.IndexByte(s[i+1:], closer)
			if end < 0 {
				return nil, &SQLCheckError{Rule: "syntax", Detail: "unterminated quoted identifier"}
			}
			segs = append(segs, sqlSeg{kind: segQuotedIdent, text: s[i : i+1+end+1]})
			i += 1 + end + 1

		default:
			cur.WriteByte(ch)
			i++
		}
	}
	flushCode()
	return segs, nil
}

// matchPostgresDollarTag 识别 $$ 或 $[A-Za-z_][A-Za-z0-9_]*$ 标签并返回总长度（避免误吃 $1 占位符）。
func matchPostgresDollarTag(rem string) (int, bool) {
	if len(rem) < 2 || rem[0] != '$' {
		return 0, false
	}
	if rem[1] == '$' {
		return 2, true
	}
	first := rem[1]
	if !((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_') {
		return 0, false
	}
	for k := 2; k < len(rem); k++ {
		c := rem[k]
		if c == '$' {
			return k + 1, true
		}
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return 0, false
		}
	}
	return 0, false
}

// checkSingleStatement 拒绝多语句。允许末尾有且仅有一个分号。
func checkSingleStatement(segs []sqlSeg) error {
	codeIdx := 0
	var codeSegs []int
	for i, s := range segs {
		if s.kind == segCode {
			codeSegs = append(codeSegs, i)
		}
	}
	_ = codeIdx

	for _, idx := range codeSegs {
		text := segs[idx].text
		// 末尾分号合法：去掉末尾空白后判断是否只剩一个 ';'
		trimmed := strings.TrimRight(text, " \t\r\n")
		if strings.HasSuffix(trimmed, ";") {
			before := strings.TrimRight(trimmed[:len(trimmed)-1], " \t\r\n")
			if strings.Contains(before, ";") {
				return &SQLCheckError{
					Rule: "multi-statement", Detail: "multiple statements are not allowed",
				}
			}
			// 只剩下分号：把它从代码段里移除，后续检查不受影响
			segs[idx].text = before
			continue
		}
		if strings.Contains(trimmed, ";") {
			return &SQLCheckError{
				Rule: "multi-statement", Detail: "multiple statements are not allowed",
			}
		}
	}
	return nil
}

// firstCodeKeyword 返回第一个代码段里的首个词（大写）。
func firstCodeKeyword(segs []sqlSeg) string {
	for _, s := range segs {
		if s.kind != segCode {
			continue
		}
		for _, f := range strings.Fields(s.text) {
			word := strings.Trim(f, "() \t\r\n")
			if word == "" {
				continue
			}
			return strings.ToUpper(word)
		}
	}
	return ""
}

// findForbiddenKeyword 在代码段里查找禁止关键字（按词边界）。
func findForbiddenKeyword(segs []sqlSeg) (string, bool) {
	for _, s := range segs {
		if s.kind != segCode {
			continue
		}
		upper := strings.ToUpper(s.text)
		for _, kw := range sqlForbiddenKeywords {
			if containsWord(upper, kw) {
				return kw, true
			}
		}
	}
	return "", false
}

// hasCodeKeyword 判断代码段里是否出现某个词。
func hasCodeKeyword(segs []sqlSeg, kw string) bool {
	for _, s := range segs {
		if s.kind == segCode && containsWord(strings.ToUpper(s.text), kw) {
			return true
		}
	}
	return false
}

// containsWord 按标识符边界匹配（前后不能是字母/数字/下划线）。
// 这样 "INSERTED_AT" 不会误命中 INSERT。
func containsWord(upperText, word string) bool {
	idx := 0
	for {
		pos := strings.Index(upperText[idx:], word)
		if pos < 0 {
			return false
		}
		abs := idx + pos
		beforeOK := abs == 0 || !isIdentChar(upperText[abs-1])
		afterIdx := abs + len(word)
		afterOK := afterIdx >= len(upperText) || !isIdentChar(upperText[afterIdx])
		if beforeOK && afterOK {
			return true
		}
		idx = abs + 1
	}
}

func isIdentChar(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// 表名提取：FROM / JOIN 之后出现的标识符（支持 schema.table）。
var (
	// 匹配 FROM/JOIN 后的候选；具体解析在 extractTables 里逐词推进，
	// 因为表名可能被引号/反引号/方括号包住，也可能是子查询 '('。
	tableAfterRe = regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+`)
	// 合法表名（含 schema 前缀）
	tableNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)
	// CTE 名：WITH name AS ( / , name AS (
	cteNameRe = regexp.MustCompile(`(?i)(?:\bWITH|,)\s+([A-Za-z_][A-Za-z0-9_]*)\s+AS\s*\(`)
)

// extractCTENames 收集语句里定义的 CTE 名（小写）。
// CTE 名出现在 FROM 后面是合法的，它不是物理表，不该进白名单校验。
func extractCTENames(codeText string) map[string]struct{} {
	names := map[string]struct{}{}
	for _, m := range cteNameRe.FindAllStringSubmatch(codeText, -1) {
		if len(m) > 1 {
			names[strings.ToLower(m[1])] = struct{}{}
		}
	}
	return names
}

// invalidIdentPlaceholder 替换词法上不合法的引号标识符（任务113）。它的值
// 保证不会出现在任何白名单里：FROM "weird;name" 这类 quoted ident 归一化后
// 无法通过表名正则，直接替换成占位符 → extractTables 提取到占位符 →
// checkTablesAllowed 拒绝。绝不能悄悄丢弃，否则引号包裹的怪异表名就绕过了
// 白名单（漏洞 1）。
const invalidIdentPlaceholder = "__weknora_invalid_ident__"

// sqlAnalysisText 把词法段折叠成一段供表名/列名分析用的代码流（任务113）。
//
//   - segCode 原样拼接；
//   - segQuotedIdent 剥去引号：内容是合法标识符（含 schema.table）时原样拼入
//     （前后补空格保证词边界），否则拼入 invalidIdentPlaceholder；
//   - segString / segComment 不拼——字符串字面量是数据不是结构（'salary' 不是
//     列引用），注释在更早的检查里已被整体拒绝。
//
// 这样 `FROM "forbidden"`、“SELECT `salary` FROM t“ 与不写引号的同形 SQL
// 走完全相同的分析路径，引号不再是一条绕过通道。
func unquoteSQLIdent(raw string) string {
	if raw == "" {
		return ""
	}
	switch raw[0] {
	case '"', '`':
		return strings.Trim(raw, string(raw[0]))
	case '[':
		return strings.TrimSuffix(strings.TrimPrefix(raw, "["), "]")
	default:
		return raw
	}
}

func sqlAnalysisText(segs []sqlSeg) string {
	var b strings.Builder
	for _, s := range segs {
		switch s.kind {
		case segCode:
			b.WriteString(s.text)
			b.WriteByte(' ')
		case segQuotedIdent:
			cleaned := unquoteSQLIdent(s.text)
			if tableNameRe.MatchString(cleaned) {
				b.WriteString(" " + cleaned + " ")
			} else {
				b.WriteString(" " + invalidIdentPlaceholder + " ")
			}
		}
	}
	return b.String()
}

// sqlTok 是分析流上的扁平 token。
type sqlTok struct {
	text  string // 小写
	ident bool   // 标识符/数字 token（词边界由字母/下划线/数字构成）
}

// sqlKeywords 是表名解析里的子句关键字：FROM 列表读到它们就得停，不能把
// WHERE/GROUP 等当成裸别名消费掉。
var sqlKeywords = map[string]bool{
	"where": true, "group": true, "having": true, "order": true, "limit": true,
	"offset": true, "join": true, "inner": true, "left": true, "right": true,
	"full": true, "cross": true, "on": true, "union": true, "set": true,
	"using": true, "by": true, "as": true, "select": true, "from": true,
	"with": true, "distinct": true, "except": true, "intersect": true,
	"fetch": true, "top": true, "rows": true, "next": true, "only": true,
}

func sqlTokens(analysis string) []sqlTok {
	toks := make([]sqlTok, 0, len(analysis)/4+1)
	i := 0
	for i < len(analysis) {
		c := analysis[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case isIdentChar(c):
			start := i
			for i < len(analysis) && isIdentChar(analysis[i]) {
				i++
			}
			toks = append(toks, sqlTok{text: strings.ToLower(analysis[start:i]), ident: true})
		default:
			// 符号按单字符成 token（. , ( ) * + - 等）
			toks = append(toks, sqlTok{text: string(c), ident: false})
			i++
		}
	}
	return toks
}

// extractTables 从统一分析流里提取表名（任务113 重写）：
//   - FROM 列表支持逗号隐式 JOIN（漏洞 2）：`FROM a, b` 此前只提取 a；
//   - 引号标识符已在 sqlAnalysisText 归一化（漏洞 1）；
//   - 平坦扫描：子查询内部的 FROM/JOIN 一样提取（内部表同样要过白名单），
//     `FROM (` 后无表名，不消费，内部语句的 FROM 由后续迭代处理；
//   - CTE 名不是物理表（既有行为保留）。
func extractTables(segs []sqlSeg) []string {
	analysis := sqlAnalysisText(segs)
	cteNames := extractCTENames(analysis)
	toks := sqlTokens(analysis)

	var tables []string
	seen := map[string]struct{}{}
	add := func(name string) {
		name = normalizeTableName(name)
		if name == "" {
			return
		}
		if _, isCTE := cteNames[name]; isCTE {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		seen[name] = struct{}{}
		tables = append(tables, name)
	}

	// readTableRef 消费 toks[i] 处的一个表引用：ident[.ident]，可选
	// AS alias 或裸别名（裸别名不能是关键字）。
	readTableRef := func(i int) (next int, name string) {
		name = toks[i].text
		i++
		if i+1 < len(toks) && toks[i].text == "." && toks[i+1].ident {
			name += "." + toks[i+1].text
			i += 2
		}
		if i < len(toks) {
			if toks[i].text == "as" && i+1 < len(toks) && toks[i+1].ident {
				i += 2
			} else if toks[i].ident && !sqlKeywords[toks[i].text] {
				i++ // 裸别名
			}
		}
		return i, name
	}

	for i := 0; i < len(toks); {
		switch toks[i].text {
		case "from":
			i++
			for {
				if i >= len(toks) || !toks[i].ident {
					break // `FROM (` 子查询或语句结束：交给平坦扫描的下一处
				}
				var name string
				i, name = readTableRef(i)
				add(name)
				if i < len(toks) && toks[i].text == "," {
					i++ // 逗号隐式 JOIN：继续读下一张表
					continue
				}
				break
			}
		case "join":
			i++
			if i < len(toks) && toks[i].ident {
				var name string
				i, name = readTableRef(i)
				add(name)
			}
		default:
			i++
		}
	}
	return tables
}

// normalizeTableName 去掉引号/反引号/方括号并小写；非法形态返回空（由白名单拒绝）。
func normalizeTableName(raw string) string {
	s := unquoteSQLIdent(strings.TrimSpace(raw))
	if s == "" || !tableNameRe.MatchString(s) {
		return ""
	}
	return strings.ToLower(s)
}

// checkSensitiveColumns 拒绝任何提到敏感列的语句。
// 在统一分析流上工作（任务113）：字符串字面量里的列名不算引用列，
// 但引号包裹的列名（"salary" / `salary` / [salary]）已归一化进词流，照常命中。
// 配置了敏感列时还追加漏洞 3 的封堵：任何非 COUNT(*) 的通配投影
// （SELECT * / SELECT DISTINCT * / 列表中的 ,* / t.*）一律拒绝——
// SELECT * 的结果集里根本没有列名字样，不拦的话敏感列会被原样带出。
func checkSensitiveColumns(segs []sqlSeg, sensitive map[string]struct{}) error {
	if len(sensitive) == 0 {
		// 未配置敏感列时通配投影合法，直接放行。
		return nil
	}
	// 任务118/A24：引号内容含空格/特殊字符等不满足 tableNameRe 时，sqlAnalysisText 会把
	// 整段替换为 invalidIdentPlaceholder，导致敏感列名文本从分析流消失。在替换前先直接
	// 扫一遍 segQuotedIdent 原文，命中即拦截。
	for _, s := range segs {
		if s.kind != segQuotedIdent {
			continue
		}
		unquoted := unquoteSQLIdent(s.text)
		lowerTrimmed := strings.ToLower(strings.TrimSpace(unquoted))
		if _, bad := sensitive[lowerTrimmed]; bad {
			return &SQLCheckError{
				Rule: "sensitive-column", Detail: "column is marked sensitive: " + lowerTrimmed,
			}
		}
		for _, ident := range sqlCodeIdentifiers(unquoted) {
			if _, bad := sensitive[ident]; bad {
				return &SQLCheckError{
					Rule: "sensitive-column", Detail: "column is marked sensitive: " + ident,
				}
			}
		}
	}
	analysis := sqlAnalysisText(segs)
	for _, ident := range sqlCodeIdentifiers(analysis) {
		if _, bad := sensitive[ident]; bad {
			return &SQLCheckError{
				Rule: "sensitive-column", Detail: "column is marked sensitive: " + ident,
			}
		}
	}
	return checkWildcardProjection(sqlTokens(analysis))
}

// checkWildcardProjection 拒绝除 COUNT(*) 外的一切通配投影（漏洞 3），
// 包括 SQL Server 的 SELECT [DISTINCT|ALL] TOP ... [PERCENT] [WITH TIES] * 形式。
func checkWildcardProjection(toks []sqlTok) error {
	for i, tk := range toks {
		if tk.text != "*" {
			continue
		}
		prev := ""
		if i > 0 {
			prev = toks[i-1].text
		}
		allowed := prev == "(" && i >= 2 && toks[i-2].text == "count" // COUNT(*)
		if allowed {
			continue
		}
		if prev == "." || prev == "select" || prev == "distinct" || prev == "," ||
			(prev == "all" && i >= 2 && toks[i-2].text == "select") ||
			isSelectTopWildcardPrefix(toks, i) {
			return &SQLCheckError{
				Rule: "sensitive-column",
				Detail: "wildcard SELECT * is not allowed when sensitive columns are configured; " +
					"list allowed columns explicitly",
			}
		}
		// 其余位置的 *（乘法等）不是投影，放行。
	}
	return nil
}

// isSelectTopWildcardPrefix 判断 toks[starIdx] 之前是否紧接
// SELECT [DISTINCT|ALL] TOP (<expr>)|<num> [PERCENT] [WITH TIES]。
func isSelectTopWildcardPrefix(toks []sqlTok, starIdx int) bool {
	j := starIdx - 1
	if j >= 1 && toks[j].text == "ties" && toks[j-1].text == "with" {
		j -= 2
	}
	if j >= 0 && toks[j].text == "percent" {
		j--
	}
	if j < 0 {
		return false
	}
	if toks[j].text == ")" {
		depth := 1
		j--
		for j >= 0 && depth > 0 {
			switch toks[j].text {
			case ")":
				depth++
			case "(":
				depth--
			}
			j--
		}
		if depth != 0 {
			return false
		}
	} else if isAllDigits(toks[j].text) {
		j--
		if j >= 1 && toks[j].text == "." && isAllDigits(toks[j-1].text) {
			j -= 2
		}
	} else {
		return false
	}
	if j < 0 || toks[j].text != "top" {
		return false
	}
	j--
	if j >= 0 && (toks[j].text == "distinct" || toks[j].text == "all") {
		j--
	}
	return j >= 0 && toks[j].text == "select"
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// sqlCodeIdentifiers 从代码段里切出标识符（小写）。
// 只在代码段上工作：字符串 'salary' 是数据不是列引用。
func sqlCodeIdentifiers(code string) []string {
	var out []string
	i := 0
	for i < len(code) {
		c := code[i]
		if !isIdentChar(c) || (c >= '0' && c <= '9') {
			i++
			continue
		}
		start := i
		for i < len(code) && isIdentChar(code[i]) {
			i++
		}
		tok := strings.ToLower(code[start:i])
		if tok != "" {
			out = append(out, tok)
		}
	}
	return out
}

// checkTablesAllowed 白名单校验。空白名单 = 拒绝所有表引用。
// 任务113：解析不出任何表名的查询也拒绝——表名提取器无法识别的形态
// （怪异引号、极端语法）不允许靠"提不出表"溜过白名单。
func checkTablesAllowed(tables []string, allow map[string]struct{}) error {
	if len(tables) == 0 {
		return &SQLCheckError{
			Rule: "table-allowlist",
			Detail: "no table reference could be parsed from the query; " +
				"a data-source query must reference an allow-listed table explicitly",
		}
	}
	if len(allow) == 0 {
		return &SQLCheckError{
			Rule: "table-allowlist", Detail: "no table is enabled for this datasource",
		}
	}
	for _, t := range tables {
		if _, ok := allow[t]; ok {
			continue
		}
		// schema.table 形式：也接受只配了 table 的白名单项。
		if dot := strings.LastIndexByte(t, '.'); dot >= 0 {
			if _, ok := allow[t[dot+1:]]; ok {
				continue
			}
		}
		return &SQLCheckError{
			Rule: "table-allowlist", Detail: "table not allowed: " + t,
		}
	}
	return nil
}

// enforceLimit 保证语句带 LIMIT，且不超过 maxRows。
//
// 只处理最常见的形态：末尾没有 LIMIT 就追加；有且过大则改写数字。
// 不试图理解 OFFSET / 子查询内的 LIMIT —— 那些情况下保守地额外包一层
// 是不可行的（会改语义），因此保持原样并在 Warnings 里提示。
var (
	limitTailRe  = regexp.MustCompile(`(?is)\blimit\s+(\d+)\s*(?:,\s*(\d+))?\s*;?\s*$`)
	offsetOnlyRe = regexp.MustCompile(`(?is)\blimit\s+(\d+)\s+offset\s+\d+\s*;?\s*$`)
)

func enforceLimit(sqlText string, maxRows int) (string, bool, []string) {
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}
	var warnings []string
	trimmed := strings.TrimRight(strings.TrimSpace(sqlText), ";")
	trimmed = strings.TrimSpace(trimmed)

	// MySQL 的 LIMIT offset,count
	if m := limitTailRe.FindStringSubmatch(trimmed); m != nil {
		if m[2] != "" { // offset,count 形式
			count, err := strconv.Atoi(m[2])
			if err == nil && count <= maxRows {
				return trimmed, false, warnings
			}
			out := limitTailRe.ReplaceAllString(trimmed, "LIMIT "+m[1]+", "+strconv.Itoa(maxRows))
			warnings = append(warnings, fmt.Sprintf("limit tightened from %s to %d", m[2], maxRows))
			return out, true, warnings
		}
		count, err := strconv.Atoi(m[1])
		if err == nil && count <= maxRows {
			return trimmed, false, warnings
		}
		out := limitTailRe.ReplaceAllString(trimmed, "LIMIT "+strconv.Itoa(maxRows))
		warnings = append(warnings, fmt.Sprintf("limit tightened from %s to %d", m[1], maxRows))
		return out, true, warnings
	}

	// LIMIT n OFFSET m：只收紧 n
	if m := offsetOnlyRe.FindStringSubmatch(trimmed); m != nil {
		count, err := strconv.Atoi(m[1])
		if err == nil && count <= maxRows {
			return trimmed, false, warnings
		}
		out := offsetOnlyRe.ReplaceAllStringFunc(trimmed, func(s string) string {
			return regexp.MustCompile(`(?i)\blimit\s+\d+`).ReplaceAllString(s, "LIMIT "+strconv.Itoa(maxRows))
		})
		warnings = append(warnings, fmt.Sprintf("limit tightened from %s to %d", m[1], maxRows))
		return out, true, warnings
	}

	// 无 LIMIT：追加
	return trimmed + " LIMIT " + strconv.Itoa(maxRows), true, warnings
}

var (
	tsqlFetchTailRe  = regexp.MustCompile(`(?is)\bfetch\s+(?:next|first)\s+(\d+)\s+rows?\s+only\s*$`)
	tsqlSelectHeadRe = regexp.MustCompile(`(?is)\bselect(?:\s+(?:distinct|all))?\b`)
)

// AdaptCheckedSQLForDriver 将通过静态检查的 SQL 按数据源驱动方言做行数上限适配（任务139）。
//
//   - MySQL / PostgreSQL：保留 Check 注入的末尾 LIMIT N；
//   - SQL Server（T-SQL 不支持 LIMIT 语法）：剥离末尾 LIMIT N，若语句已含
//     FETCH NEXT M ROWS ONLY 则在 M > maxRows 时收紧为 maxRows；否则定位最外层主
//     SELECT [DISTINCT|ALL]，若其已带 TOP M（非 PERCENT、非 WITH TIES 且 M <= maxRows）
//     则保留，若带 PERCENT / WITH TIES / 表达式 / M > maxRows 则改写为严格受 maxRows
//     约束的 TOP，未带 TOP 时在主 SELECT 后注入 TOP maxRows。
func AdaptCheckedSQLForDriver(checkedSQL string, driver types.ExternalDBDriver, maxRows int) string {
	if driver != types.ExternalDBSQLServer {
		return checkedSQL
	}
	if maxRows <= 0 {
		maxRows = defaultMaxRows
	}
	s := strings.TrimSpace(checkedSQL)
	if m := limitTailRe.FindStringSubmatchIndex(s); m != nil {
		s = strings.TrimSpace(s[:m[0]])
	}

	// 1. 末尾已带 OFFSET ... FETCH NEXT M ROWS ONLY
	if fm := tsqlFetchTailRe.FindStringSubmatch(s); fm != nil {
		count, err := strconv.Atoi(fm[1])
		if err == nil && count <= maxRows {
			return s
		}
		return tsqlFetchTailRe.ReplaceAllString(s, fmt.Sprintf("FETCH NEXT %d ROWS ONLY", maxRows))
	}

	// 2. 定位主 SELECT [DISTINCT|ALL]（跳过 CTE / 子查询括号内 SELECT）
	loc := findMainSelectForTop(s)
	if loc == nil {
		return s
	}

	// 3. 若主 SELECT 已带 TOP ...，按严格受 maxRows 约束规则校验/改写
	if top, ok := parseSelectTopClause(s, loc[1]); ok {
		if !top.hasPercent && !top.hasWithTies && top.isPlainInt && top.count <= maxRows {
			return s
		}
		target := maxRows
		if !top.hasPercent && top.isPlainInt && top.count <= maxRows {
			target = top.count
		}
		tailSpace := ""
		if top.end < len(s) && !isSQLSpaceByte(s[top.end]) {
			tailSpace = " "
		}
		return s[:top.start] + fmt.Sprintf("TOP %d", target) + tailSpace + s[top.end:]
	}

	// 4. 主 SELECT 未带 TOP：在其后注入 TOP maxRows
	tailSpace := ""
	if loc[1] < len(s) && !isSQLSpaceByte(s[loc[1]]) {
		tailSpace = " "
	}
	return s[:loc[1]] + fmt.Sprintf(" TOP %d", maxRows) + tailSpace + s[loc[1]:]
}

type tsqlTopClause struct {
	start       int
	end         int
	hasPercent  bool
	hasWithTies bool
	isPlainInt  bool
	count       int
}

func isSQLSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func skipSQLSpaces(s string, i int) int {
	for i < len(s) && isSQLSpaceByte(s[i]) {
		i++
	}
	return i
}

func matchSQLWordCI(s string, i int, word string) bool {
	if i < 0 || i+len(word) > len(s) {
		return false
	}
	if !strings.EqualFold(s[i:i+len(word)], word) {
		return false
	}
	if i > 0 && isIdentChar(s[i-1]) {
		return false
	}
	after := i + len(word)
	return after == len(s) || !isIdentChar(s[after])
}

// parseSelectTopClause 在主 SELECT [DISTINCT|ALL] 结尾位置之后解析可选的
// TOP (<expr>)|<num> [PERCENT] [WITH TIES] 子句。
func parseSelectTopClause(s string, afterSelectIdx int) (tsqlTopClause, bool) {
	i := skipSQLSpaces(s, afterSelectIdx)
	if !matchSQLWordCI(s, i, "top") {
		return tsqlTopClause{}, false
	}
	topStart := i
	i = skipSQLSpaces(s, i+3)
	if i >= len(s) {
		return tsqlTopClause{}, false
	}

	var isPlainInt bool
	var count int
	if s[i] == '(' {
		depth := 1
		openIdx := i
		i++
		inQuote := false
		for i < len(s) && depth > 0 {
			ch := s[i]
			if inQuote {
				if ch == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i += 2
						continue
					}
					inQuote = false
				} else if ch == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				i++
				continue
			}
			switch ch {
			case '\'':
				inQuote = true
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					expr := strings.TrimSpace(s[openIdx+1 : i])
					if isAllDigits(expr) {
						if n, err := strconv.Atoi(expr); err == nil {
							isPlainInt = true
							count = n
						}
					}
				}
			}
			i++
		}
		if depth != 0 {
			return tsqlTopClause{}, false
		}
	} else {
		tokStart := i
		for i < len(s) && !isSQLSpaceByte(s[i]) && s[i] != '(' && s[i] != ',' && s[i] != '*' && s[i] != ';' {
			i++
		}
		tok := s[tokStart:i]
		if tok == "" {
			return tsqlTopClause{}, false
		}
		if isAllDigits(tok) {
			if n, err := strconv.Atoi(tok); err == nil {
				isPlainInt = true
				count = n
			}
		}
	}

	topEnd := i
	hasPercent := false
	hasWithTies := false
	j := skipSQLSpaces(s, i)
	if matchSQLWordCI(s, j, "percent") {
		hasPercent = true
		j += len("percent")
		topEnd = j
		j = skipSQLSpaces(s, j)
	}
	if matchSQLWordCI(s, j, "with") {
		k := skipSQLSpaces(s, j+len("with"))
		if matchSQLWordCI(s, k, "ties") {
			hasWithTies = true
			topEnd = k + len("ties")
		}
	}

	return tsqlTopClause{
		start:       topStart,
		end:         topEnd,
		hasPercent:  hasPercent,
		hasWithTies: hasWithTies,
		isPlainInt:  isPlainInt,
		count:       count,
	}, true
}

// findMainSelectForTop 找到最外层主查询的 SELECT [DISTINCT|ALL] 位置
// （跳过引号/方括号标识符、字符串字面量与 CTE/子查询括号内的 SELECT）。
func findMainSelectForTop(s string) []int {
	depth := 0
	for i := 0; i < len(s); {
		ch := s[i]
		switch {
		case ch == '\'':
			i++
			for i < len(s) {
				if s[i] == '\'' {
					if i+1 < len(s) && s[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				i++
			}
		case ch == '"' || ch == '`' || ch == '[':
			closer := ch
			if ch == '[' {
				closer = ']'
			}
			i++
			for i < len(s) && s[i] != closer {
				i++
			}
			if i < len(s) {
				i++
			}
		case ch == '(':
			depth++
			i++
		case ch == ')':
			if depth > 0 {
				depth--
			}
			i++
		default:
			if depth == 0 && (i == 0 || !isIdentChar(s[i-1])) {
				if loc := tsqlSelectHeadRe.FindStringSubmatchIndex(s[i:]); loc != nil && loc[0] == 0 {
					adjusted := make([]int, len(loc))
					for k, v := range loc {
						if v >= 0 {
							adjusted[k] = i + v
						} else {
							adjusted[k] = -1
						}
					}
					return adjusted
				}
			}
			i++
		}
	}
	return tsqlSelectHeadRe.FindStringSubmatchIndex(s)
}
