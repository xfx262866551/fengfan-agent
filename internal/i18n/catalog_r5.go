package i18n

// catalog_r5.go – i18n catalog for Round 2 / R5
// (types/utils/models + office/directive/automation/IM-sync services).

func init() {
	RegisterExact(map[string]string{
		// ── automation_datasource.go  format templates ────────────────
		"数据源：%s\n":                "Data source: %s\n",
		"表：%s\n":                   "Tables: %s\n",
		"命中 %d 行":                 "Matched %d rows",
		"（已截断）":                   " (truncated)",
		"，耗时 %dms，SQL 摘要 %s\n":   ", took %dms, SQL digest %s\n",
		"阈值：%s %s %g，实际 %.4g → %s\n": "Threshold: %s %s %g, actual %.4g -> %s\n",
		"行数":                       "row count",
		"未满足":                      "not met",
		"满足":                       "met",
		"列 ":                       "column ",

		// ── automation_push.go ───────────────────────────────────────
		"自动化失败：":  "Automation failed: ",
		"原因：":     "Reason: ",
		"自动化结果：":  "Automation result: ",

		// ── directive_im_notifier.go ─────────────────────────────────
		"上级批示": "Supervisor directive",

		// ── office_ai_seat_reader.go ─────────────────────────────────
		"正在推进共享智能体任务": "Working on shared agent task",

		// ── models/pool/alert.go  static body line ───────────────────
		"该渠道已进入长冷却，自动切备会绕开它；请检查 API Key 或账户余额后手动解除冷却。": "This channel has entered long cooldown and auto-failover will bypass it. Please check the API key or account balance and manually lift the cooldown.",

		// ── types/sandbox_network_policy.go  static errors ───────────
		"docker 后端只能整体开关出网，无法按 IP、域名或 HTTP 规则放行；" +
			"请清空放行/拒绝列表，或改用 cube / e2b 后端": "The Docker backend can only toggle outbound access as a whole and cannot filter by IP, domain, or HTTP rule. " +
			"Clear the allow/deny lists, or switch to the cube / e2b backend.",

		"allow_out 里有域名时必须同时兜底拒绝其余流量：" +
			"启用「默认拒绝」，或在 deny_out 中加入 0.0.0.0/0。" +
			"否则未经 DNS 学习的目的 IP 仍会默认放行，白名单形同虚设": "When allow_out contains domains you must also deny all other traffic: " +
			"enable deny-egress-by-default or add 0.0.0.0/0 to deny_out. " +
			"Otherwise destination IPs not learned via DNS will still be allowed, rendering the allowlist ineffective.",

		"每条 Cube HTTP 规则都需要 name，用于审计与模板合并": "Every Cube HTTP rule requires a name for auditing and template merging.",

		"e2b host 规则的 host 不能为空": "The host field of an e2b host rule cannot be empty.",
	})

	// ── automation_push.go  concat patterns ──────────────────────
	RegisterPattern(`^自动化失败：(.+)$`, "Automation failed: $1")
	RegisterPattern(`^原因：([\s\S]+)$`, "Reason: $1")
	RegisterPattern(`^自动化结果：(.+)$`, "Automation result: $1")

	// ── chat_pipeline/progress.go ────────────────────────────────
	RegisterPattern(`^检索到 (\d+) 条相关内容$`, "Retrieved $1 relevant results")
	RegisterPattern(`^命中 (\d+) 条候选，相关性不足，未用于回答$`,
		"Found $1 candidates but relevance was too low to include in the answer")

	// ── directive_im_notifier.go ─────────────────────────────────
	RegisterPattern(`^上级(.+)：(.+)$`, "Supervisor $1: $2")

	// ── my_todo_aggregator.go ────────────────────────────────────
	RegisterPattern(`^审批节点：(.+)$`, "Approval node: $1")

	// ── office_ai_seat_reader.go ─────────────────────────────────
	RegisterPattern(`^已完成第 (\d+) 步推理执行$`, "Completed reasoning step $1")
	RegisterPattern(`^第 (\d+) 步：(.+)$`, "Step $1: $2")

	// ── models/pool/alert.go  title + body lines ─────────────────
	RegisterPattern(`^模型渠道不可用：(.+)$`, "Model channel unavailable: $1")
	RegisterPattern(`^池：(.+)（(.+)）$`, "Pool: $1 ($2)")
	RegisterPattern(`^渠道：(.+)（(.+)）$`, "Channel: $1 ($2)")
	RegisterPattern(`^上游模型：(.+)$`, "Upstream model: $1")
	RegisterPattern(`^供应商：(.+)$`, "Provider: $1")

	// 存储配额的两条 pattern 已在 errors.go 的 init() 中注册（tmpl 与
	// errors_test.go 的期望值一致）。此处不要再重复注册：patternRules 是
	// 顺序匹配、先命中者胜出，重复注册会让后加的那条永远不生效，
	// 且两条 tmpl 措辞不同会造成"改了一处、测试仍失败"的错觉。

	// ── types/sandbox_network_policy.go  parametric errors ───────

	// allow_out / deny_out
	RegisterPattern(
		`^allow_out 中 "([^"]*)" 与 "([^"]*)" 是同一个目标，请只保留一条$`,
		`"$1" and "$2" in allow_out refer to the same target; keep only one.`)
	RegisterPattern(
		`^deny_out 不支持域名（"([^"]*)"）：拒绝判定只按目的 IP 匹配。如需只放行少数域名，请启用「默认拒绝」并把它们写进 allow_out$`,
		`deny_out does not support domains ("$1"): deny decisions match by destination IP only. To allow only a few domains, enable deny-egress-by-default and add them to allow_out.`)
	RegisterPattern(
		`^deny_out 中 "([^"]*)" 与 "([^"]*)" 是同一个目标，请只保留一条$`,
		`"$1" and "$2" in deny_out refer to the same target; keep only one.`)

	// cube HTTP rules
	RegisterPattern(
		`^cube HTTP 规则 name "([^"]*)" 重复$`,
		`Cube HTTP rule name "$1" is duplicated.`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 必须填 host 或 sni：网络层只从这两个字段提取放行目标，只写 method / path 的规则永远到不了 CubeEgress$`,
		`Cube HTTP rule "$1" must specify host or sni: the network layer derives allow targets from these two fields only; a rule with only method/path will never reach CubeEgress.`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的 host "([^"]*)": (.+)$`,
		`Cube HTTP rule "$1" host "$2": $3`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的 sni "([^"]*)": (.+)$`,
		`Cube HTTP rule "$1" sni "$2": $3`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的 sni 只能是域名，不能是 IP$`,
		`Cube HTTP rule "$1" sni must be a domain name, not an IP address.`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的 scheme 只能是 http 或 https$`,
		`Cube HTTP rule "$1" scheme must be http or https.`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的 audit 只能是 none、metadata 或 full$`,
		`Cube HTTP rule "$1" audit must be none, metadata, or full.`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的 method "([^"]*)" 不是标准 HTTP 方法$`,
		`Cube HTTP rule "$1" method "$2" is not a standard HTTP method.`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的注入 header 名不能为空$`,
		`Cube HTTP rule "$1" inject header name cannot be empty.`)
	RegisterPattern(
		`^规则 "([^"]*)" 的注入 header 名 "([^"]*)": (.+)$`,
		`Rule "$1" inject header name "$2": $3`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 的注入 header 名 "([^"]*)" 重复$`,
		`Cube HTTP rule "$1" inject header name "$2" is duplicated.`)
	RegisterPattern(
		`^规则 "([^"]*)" 的注入 header "([^"]*)" 的值: (.+)$`,
		`Rule "$1" inject header "$2" value: $3`)
	RegisterPattern(
		`^规则 "([^"]*)" 的注入 header "([^"]*)" 的 format: (.+)$`,
		`Rule "$1" inject header "$2" format: $3`)
	RegisterPattern(
		`^cube HTTP 规则 "([^"]*)" 是拒绝规则，注入 header 不会生效$`,
		`Cube HTTP rule "$1" is a deny rule; inject headers have no effect.`)

	// e2b host rules
	RegisterPattern(
		`^e2b 每个沙箱最多 (\d+) 个 host 规则域名$`,
		"Each e2b sandbox allows at most $1 host-rule domains.")
	RegisterPattern(
		`^e2b host 规则的 host "([^"]*)" 超过 (\d+) 字符$`,
		`e2b host rule host "$1" exceeds $2 characters.`)
	RegisterPattern(
		`^e2b host 规则的 host "([^"]*)": (.+)$`,
		`e2b host rule host "$1": $2`)
	RegisterPattern(
		`^e2b host 规则的 host "([^"]*)" 只能是域名$`,
		`e2b host rule host "$1" must be a domain name.`)
	RegisterPattern(
		`^e2b host 规则 "([^"]*)" 重复：每个域名只能有一条规则$`,
		`e2b host rule "$1" is duplicated: each domain may have only one rule.`)
	RegisterPattern(
		`^e2b host 规则的 host "([^"]*)" 必须同时出现在 allow_out 中：规则本身只做 header 注入，不授权出网$`,
		`e2b host rule host "$1" must also appear in allow_out: the rule only injects headers and does not authorize outbound access.`)
	RegisterPattern(
		`^e2b host 规则 "([^"]*)" 最多 (\d+) 个 header$`,
		`e2b host rule "$1" allows at most $2 headers.`)
	RegisterPattern(
		`^e2b host 规则 "([^"]*)" 的 header 名不能为空$`,
		`e2b host rule "$1" header name cannot be empty.`)
	RegisterPattern(
		`^host 规则 "([^"]*)" 的 header 名 "([^"]*)": (.+)$`,
		`Host rule "$1" header name "$2": $3`)
	RegisterPattern(
		`^e2b host 规则 "([^"]*)" 的 header 名超过 (\d+) 字符$`,
		`e2b host rule "$1" header name exceeds $2 characters.`)
	RegisterPattern(
		`^host 规则 "([^"]*)" 的 header "([^"]*)" 的值: (.+)$`,
		`Host rule "$1" header "$2" value: $3`)
	RegisterPattern(
		`^e2b host 规则 "([^"]*)" 的 header 值超过 (\d+) 字符$`,
		`e2b host rule "$1" header value exceeds $2 characters.`)

	// ── utils/security.go  SSRF errors ───────────────────────────
	RegisterPattern(
		`^(.+) 未通过安全校验：服务端开启了「仅允许白名单出站」（SSRF_DNS_WHITELIST_ONLY），`+
			`(.+) 不在白名单内，因此在解析域名之前就被拒绝。如该地址确实可信，请联系运维把它加入 `+
			`SSRF_WHITELIST_EXTRA（支持精确域名 / \*\.example\.com 通配 / IP / CIDR），`+
			`示例：SSRF_WHITELIST_EXTRA=(.+),\*\.example\.com,10\.0\.0\.0/8$`,
		"$1 failed the security check: the server has whitelist-only outbound (SSRF_DNS_WHITELIST_ONLY) enabled and "+
			"$2 is not on the whitelist, so it was rejected before DNS resolution. "+
			"If this address is trusted, ask your administrator to add it to "+
			"SSRF_WHITELIST_EXTRA (exact domain / *.example.com wildcard / IP / CIDR). "+
			"Example: SSRF_WHITELIST_EXTRA=$3,*.example.com,10.0.0.0/8")
	RegisterPattern(
		`^(.+) 未通过安全校验：(.+)。如该地址确实可信，请联系运维在服务端环境变量 `+
			`SSRF_WHITELIST_EXTRA 中加入该主机（支持精确域名 / \*\.example\.com 通配 / IP / CIDR），`+
			`示例：SSRF_WHITELIST_EXTRA=(.+),\*\.example\.com,10\.0\.0\.0/8$`,
		"$1 failed the security check: $2. "+
			"If this address is trusted, ask your administrator to add the host to the "+
			"SSRF_WHITELIST_EXTRA environment variable (exact domain / *.example.com wildcard / IP / CIDR). "+
			"Example: SSRF_WHITELIST_EXTRA=$3,*.example.com,10.0.0.0/8")
}
