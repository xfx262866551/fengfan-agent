package i18n

// catalog_service_office3.go – i18n catalog for Batch E Part 3:
// types/sandbox_network_policy.go validation messages,
// types/qa_request.go, utils/security.go SSRF messages.

func init() {
	RegisterExact(map[string]string{
		// ── types/sandbox_network_policy.go – parseTarget errors ────────
		"不能为空":               "must not be empty",
		"不能包含空格":             "must not contain spaces",
		"暂不支持 IPv6":          "IPv6 is not currently supported",
		"暂不支持 IPv6 CIDR":     "IPv6 CIDR is not currently supported",
		"不能带端口":              "must not include a port",
		"此处不支持通配域名":          "wildcard domains are not supported here",
		"不是合法 IPv4 地址":       "not a valid IPv4 address",
		"不是合法域名":             "not a valid domain name",
		"不能包含换行或 NUL":        "must not contain newlines or NUL characters",
		"不是合法 HTTP header 名": "not a valid HTTP header name",

		// ── types/sandbox_network_policy.go – top-level messages ───────
		"通配符只能是单层前缀，例如 *.example.com":       "Wildcards must be a single-level prefix, e.g. *.example.com",
		"每条 Cube HTTP 规则都需要 name，用于审计与模板合并": "Every Cube HTTP rule requires a name for auditing and template merging",
		"e2b host 规则的 host 不能为空":            "e2b host rule host must not be empty",

		// ── types/qa_request.go ─────────────────────────────────────────
		"请根据我上传的内容回答。": "Please answer based on what I uploaded.",
	})

	// ── types/sandbox_network_policy.go – fmt patterns (docker) ────
	RegisterPattern(
		`^docker 后端只能整体开关出网，无法按 IP、域名或 HTTP 规则放行；请清空放行/拒绝列表，或改用 cube / e2b 后端\)$`,
		"Docker backend can only toggle egress globally and cannot allow by IP, domain, or HTTP rule; please clear the allow/deny lists, or switch to cube / e2b backend)",
	)
	RegisterPattern(
		`^allow_out 中 "(.+?)" 与 "(.+?)" 是同一个目标，请只保留一条$`,
		`allow_out entries "$1" and "$2" are the same target; please keep only one`,
	)
	RegisterPattern(
		`^deny_out 不支持域名（"(.+?)"）：拒绝判定只按目的 IP 匹配。如需只放行少数域名，请启用「默认拒绝」并把它们写进 allow_out$`,
		`deny_out does not support domains ("$1"): deny rules match by destination IP only. To allow only a few domains, enable default-deny and add them to allow_out`,
	)
	RegisterPattern(
		`^deny_out 中 "(.+?)" 与 "(.+?)" 是同一个目标，请只保留一条$`,
		`deny_out entries "$1" and "$2" are the same target; please keep only one`,
	)
	RegisterPattern(
		`^allow_out 里有域名时必须同时兜底拒绝其余流量：启用「默认拒绝」，或在 deny_out 中加入 0\.0\.0\.0/0。否则未经 DNS 学习的目的 IP 仍会默认放行，白名单形同虚设$`,
		"When allow_out contains domains, all other traffic must be denied by default: enable default-deny or add 0.0.0.0/0 to deny_out. Otherwise, destination IPs not learned via DNS will still be allowed, rendering the whitelist ineffective",
	)

	// ── types/sandbox_network_policy.go – cube HTTP rule patterns ───
	RegisterPattern(`^cube HTTP 规则 name "(.+?)" 重复$`, `Cube HTTP rule name "$1" is duplicated`)
	RegisterPattern(
		`^cube HTTP 规则 "(.+?)" 必须填 host 或 sni：网络层只从这两个字段提取放行目标，只写 method / path 的规则永远到不了 CubeEgress$`,
		`Cube HTTP rule "$1" must specify host or sni: the network layer only extracts egress targets from these two fields; rules with only method/path will never reach CubeEgress`,
	)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的 host "(.+?)": (.+)$`, `Cube HTTP rule "$1" host "$2": $3`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的 sni "(.+?)": (.+)$`, `Cube HTTP rule "$1" sni "$2": $3`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的 sni 只能是域名，不能是 IP$`, `Cube HTTP rule "$1" sni must be a domain name, not an IP`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的 scheme 只能是 http 或 https$`, `Cube HTTP rule "$1" scheme must be http or https`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的 audit 只能是 none、metadata 或 full$`, `Cube HTTP rule "$1" audit must be none, metadata, or full`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的 method "(.+?)" 不是标准 HTTP 方法$`, `Cube HTTP rule "$1" method "$2" is not a standard HTTP method`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的注入 header 名不能为空$`, `Cube HTTP rule "$1" injected header name must not be empty`)
	RegisterPattern(`^规则 "(.+?)" 的注入 header 名 "(.+?)": (.+)$`, `Rule "$1" injected header name "$2": $3`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 的注入 header 名 "(.+?)" 重复$`, `Cube HTTP rule "$1" injected header name "$2" is duplicated`)
	RegisterPattern(`^规则 "(.+?)" 的注入 header "(.+?)" 的值: (.+)$`, `Rule "$1" injected header "$2" value: $3`)
	RegisterPattern(`^规则 "(.+?)" 的注入 header "(.+?)" 的 format: (.+)$`, `Rule "$1" injected header "$2" format: $3`)
	RegisterPattern(`^cube HTTP 规则 "(.+?)" 是拒绝规则，注入 header 不会生效$`, `Cube HTTP rule "$1" is a deny rule; injected headers will have no effect`)

	// ── types/sandbox_network_policy.go – e2b host rule patterns ────
	RegisterPattern(`^e2b 每个沙箱最多 (\d+) 个 host 规则域名$`, "e2b allows at most $1 host-rule domains per sandbox")
	RegisterPattern(`^e2b host 规则的 host "(.+?)" 超过 (\d+) 字符$`, `e2b host rule host "$1" exceeds $2 characters`)
	RegisterPattern(`^e2b host 规则的 host "(.+?)": (.+)$`, `e2b host rule host "$1": $2`)
	RegisterPattern(`^e2b host 规则的 host "(.+?)" 只能是域名$`, `e2b host rule host "$1" must be a domain name`)
	RegisterPattern(`^e2b host 规则 "(.+?)" 重复：每个域名只能有一条规则$`, `e2b host rule "$1" is duplicated: each domain may have only one rule`)
	RegisterPattern(
		`^e2b host 规则的 host "(.+?)" 必须同时出现在 allow_out 中：规则本身只做 header 注入，不授权出网$`,
		`e2b host rule host "$1" must also appear in allow_out: the rule only injects headers and does not authorize egress`,
	)
	RegisterPattern(`^e2b host 规则 "(.+?)" 最多 (\d+) 个 header$`, `e2b host rule "$1" allows at most $2 headers`)
	RegisterPattern(`^e2b host 规则 "(.+?)" 的 header 名不能为空$`, `e2b host rule "$1" header name must not be empty`)
	RegisterPattern(`^host 规则 "(.+?)" 的 header 名 "(.+?)": (.+)$`, `Host rule "$1" header name "$2": $3`)
	RegisterPattern(`^e2b host 规则 "(.+?)" 的 header 名超过 (\d+) 字符$`, `e2b host rule "$1" header name exceeds $2 characters`)
	RegisterPattern(`^host 规则 "(.+?)" 的 header "(.+?)" 的值: (.+)$`, `Host rule "$1" header "$2" value: $3`)
	RegisterPattern(`^e2b host 规则 "(.+?)" 的 header 值超过 (\d+) 字符$`, `e2b host rule "$1" header value exceeds $2 characters`)

	// ── utils/security.go – SSRF error messages ────────────────────
	RegisterPattern(
		`^(.+?) 未通过安全校验：服务端开启了「仅允许白名单出站」（SSRF_DNS_WHITELIST_ONLY），(.+?) 不在白名单内，因此在解析域名之前就被拒绝。如该地址确实可信，请联系运维把它加入 SSRF_WHITELIST_EXTRA（支持精确域名 / \*\.example\.com 通配 / IP / CIDR），示例：SSRF_WHITELIST_EXTRA=(.+?),\*\.example\.com,10\.0\.0\.0/8$`,
		"$1 failed security validation: the server has enabled whitelist-only outbound (SSRF_DNS_WHITELIST_ONLY) and $2 is not on the whitelist, so it was rejected before DNS resolution. If this address is trusted, ask your administrator to add it to SSRF_WHITELIST_EXTRA (supports exact domain / *.example.com wildcard / IP / CIDR). Example: SSRF_WHITELIST_EXTRA=$3,*.example.com,10.0.0.0/8",
	)
	RegisterPattern(
		`^(.+?) 未通过安全校验：(.+?)。如该地址确实可信，请联系运维在服务端环境变量 SSRF_WHITELIST_EXTRA 中加入该主机（支持精确域名 / \*\.example\.com 通配 / IP / CIDR），示例：SSRF_WHITELIST_EXTRA=(.+?),\*\.example\.com,10\.0\.0\.0/8$`,
		"$1 failed security validation: $2. If this address is trusted, ask your administrator to add the host to the SSRF_WHITELIST_EXTRA environment variable (supports exact domain / *.example.com wildcard / IP / CIDR). Example: SSRF_WHITELIST_EXTRA=$3,*.example.com,10.0.0.0/8",
	)
}
