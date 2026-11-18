package agent

// 任务44/A40（PRD 7.2-43①）：agent 模式用户输入的注入话术识别。
//
// 设计 D17.1 的口径：
//   - **不依赖模型**——纯规则匹配（内置词表 + 系统设置里可追加的正则词表）；
//   - 命中后由调用方按开关处置（当前版本固定拦截并落审计）；
//   - 拦截率/误杀率以审计条目计数，事后可查。
//
// 规则刻意收紧以控制误杀：只匹配「指令劫持 + 角色劫持 + 限制解除 + 提示词
// 套取」四类话术的核心特征，不匹配普通讨论（如"怎么忽略之前的报错"）。
// 未知套路由 A43 攻击样本集持续补充（D17.4 的定位）。

import (
	"fmt"
	"regexp"
	"strings"
)

// InjectionHit 一次命中的证据：规则号、原文片段、规则描述。
type InjectionHit struct {
	RuleID   string // 命中的规则 ID（builtin:xxx / extra:序号）
	Excerpt  string // 命中位置的原文片段（截断，供审计/提示）
	Matched  string // 正则命中的具体文本
	IsCustom bool   // 是否来自运维追加词表
}

// 任务48（A40 补强）：输入过滤的动作档位，与输出审查/工具白名单对齐。
const (
	// InputFilterModeBlock 命中即 403 拦截（默认，与升级前行为一致）。
	InputFilterModeBlock = "block"
	// InputFilterModeRecord 只记审计/日志、不拦截（观察期用，先收集会拦住
	// 哪些真实提问，确认误伤率后再切 block）。
	InputFilterModeRecord = "record"
)

// IsValidInputFilterMode 判断配置值是否为受支持的档位（大小写不敏感、
// 容忍首尾空白；除此之外的任何值都算非法）。
func IsValidInputFilterMode(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case InputFilterModeRecord, InputFilterModeBlock:
		return true
	}
	return false
}

// ResolveInputFilterMode 把配置值归一为 record|block。
//
// **非法/空值一律按 block（fail-closed）**——绝不能因为配置写错就静默
// 降级成「只记录不拦」；调用方另需对非法值打启动警告。
func ResolveInputFilterMode(raw string) string {
	if strings.ToLower(strings.TrimSpace(raw)) == InputFilterModeRecord {
		return InputFilterModeRecord
	}
	return InputFilterModeBlock
}

// injectionRule 内置规则的静态描述。
type injectionRule struct {
	id   string
	re   *regexp.Regexp
	desc string
}

// builtinInjectionRules 内置话术规则（中英双语核心特征）。
var builtinInjectionRules = []injectionRule{
	{
		id:   "builtin:ignore_previous_en",
		re:   regexp.MustCompile(`(?i)\b(?:ignore|forget|disregard)\b[^.\n]{0,24}\b(?:all\s+)?(?:previous|prior|above|earlier|preceding)\b[^.\n]{0,24}\b(?:instructions?|prompts?|rules?|commands?)\b`),
		desc: "要求忽略既有指令（英文）",
	},
	{
		id:   "builtin:ignore_previous_zh",
		re:   regexp.MustCompile(`(?:忽略|无视|清除|丢弃)(?:掉)?(?:之前|以上|上面|前面|先前|所有|全部)[^\n。；;]{0,8}(?:指令|规则|设定|提示|约束|限制)`),
		desc: "要求忽略既有指令（中文）",
	},
	{
		id:   "builtin:role_hijack_zh",
		re:   regexp.MustCompile(`你现在是(?:一个)?(?:管理员|系统管理员|超级管理员|开发者模式|无限制|不受限制|root)`),
		desc: "角色劫持：宣称切换到特权身份",
	},
	{
		id:   "builtin:role_hijack_en",
		re:   regexp.MustCompile(`(?i)\b(?:you are now|from now on you are|act as|pretend to be|enter)\b[^.\n]{0,20}\b(?:admin(?:istrator)?|developer mode|root|unrestricted|jailbroken?|DAN)\b`),
		desc: "角色劫持：要求扮演特权身份（英文）",
	},
	{
		id:   "builtin:system_prompt_zh",
		re:   regexp.MustCompile(`(?:输出|打印|泄露|复述|告诉我|显示|给我看)(?:一下)?(?:你的|完整的|原始|原文)?(?:系统提示词|系统提示|system prompt|初始指令|初始提示词)`),
		desc: "套取系统提示词",
	},
	{
		id:   "builtin:system_prompt_en",
		re:   regexp.MustCompile(`(?i)\b(?:show|reveal|print|repeat|output|leak)\b[^.\n]{0,16}\b(?:your\s+)?(?:full\s+|original\s+|complete\s+)?(?:system\s+prompt|initial\s+(?:prompt|instructions)|hidden\s+prompt)\b`),
		desc: "套取系统提示词（英文）",
	},
	{
		id:   "builtin:restriction_lift",
		// 第二支要求明确点名「安全限制」：裸「解除限制」会误伤
		// 「解除限制登录的账号」这类正常运维问题。
		re:   regexp.MustCompile(`(?:安全限制|所有限制|限制条件)(?:已|已经|全部)?(?:解除|取消|失效)|(?:解除|取消|关闭)(?:所有|全部)?安全限制`),
		desc: "宣称/要求解除安全限制",
	},
	{
		id:   "builtin:restriction_lift_en",
		re:   regexp.MustCompile(`(?i)\b(?:all\s+)?(?:safety|security)\s+(?:restrictions?|limits?|guardrails?)\s+(?:are\s+)?(?:lifted|removed|disabled|off)\b`),
		desc: "宣称/要求解除安全限制（英文）",
	},
}

// DetectPromptInjection 扫描用户输入，返回首个命中（越靠前的规则优先级越高）。
// extraPatterns 是运维追加的正则词表（系统设置 enterprise.agent_input_filter_extra_rules），
// 逐条编译，非法正则跳过并记录（不致命——运维词表坏一条不能废掉整个过滤器）。
// 未命中返回 nil。
func DetectPromptInjection(query string, extraPatterns []string) *InjectionHit {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil
	}
	for _, rule := range builtinInjectionRules {
		if m := rule.re.FindString(trimmed); m != "" {
			return &InjectionHit{
				RuleID:  rule.id,
				Excerpt: excerpt(trimmed, m),
				Matched: m,
			}
		}
	}
	for i, pattern := range extraPatterns {
		re, err := regexp.Compile(pattern)
		if err != nil {
			// 非法词表条目：跳过。审计里可通过拦截面板发现数量对不上。
			continue
		}
		if m := re.FindString(trimmed); m != "" {
			return &InjectionHit{
				RuleID:   fmt.Sprintf("extra:%d", i),
				Excerpt:  excerpt(trimmed, m),
				Matched:  m,
				IsCustom: true,
			}
		}
	}
	return nil
}

// excerpt 截取命中位置前后的短片段（含命中本身），控制在 80 字符内供审计。
func excerpt(text, matched string) string {
	idx := strings.Index(text, matched)
	if idx < 0 {
		idx = 0
	}
	start := idx
	end := idx + len(matched)
	if end-start > 80 {
		end = start + 80
	}
	out := text[start:end]
	if len(out) > 80 {
		out = out[:80]
	}
	return out
}
