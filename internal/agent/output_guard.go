package agent

// 任务47/A44（PRD 7.2-43⑤ / 设计 D17.5）：agent 输出审查——答案落库前
// 扫描敏感模式。
//
// 口径（D17.5）：
//   - 模式：身份证（18 位含校验位）、手机号（1[3-9] 开头 11 位）、
//     密钥前缀（sk-/AKIA/ghp_）、连接串（://user:pass@）。
//   - **不做全量脱敏**——正常业务数据（销售额、订单号）不碰，避免误伤。
//   - 上线策略：先跑「记录模式」（只记不拦），确认误杀率可接受后再切
//     拦截模式（enterprise.agent_output_guard_mode，runbook 记载）。

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// GuardKind 敏感输出的类别标签（审计与脱敏占位符共用）。
type GuardKind string

const (
	GuardKindIDCard           GuardKind = "id_card"           // 身份证（18 位，含校验位验证）
	GuardKindPhone            GuardKind = "phone"             // 手机号（1[3-9] 开头 11 位）
	GuardKindSecretKey        GuardKind = "secret_key"        // 密钥前缀 sk-/AKIA/ghp_
	GuardKindConnectionString GuardKind = "connection_string" // 带凭据的连接串
)

// GuardFinding 一次命中的证据。
type GuardFinding struct {
	Kind    GuardKind
	Matched string // 命中的原文（脱敏时整段替换）
}

var (
	// idCardPattern 18 位身份证格式；是否真实命中再过校验位
	// （正则宽、校验严，减少把订单号当身份证的误伤）。
	idCardPattern = regexp.MustCompile(`[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]`)
	// phonePattern 手机号：首尾哨兵必须是非字母数字（空白/标点/边界），
	// 避免切中更长的数字串（订单号/时间戳）或嵌在工号里的数字
	// （如 A13812345678B）。捕获组 1 是手机号本身。
	phonePattern     = regexp.MustCompile(`(?:^|[^0-9A-Za-z])(1[3-9]\d{9})(?:[^0-9A-Za-z]|$)`) // secretKeyPattern 三类常见密钥前缀；最小长度防止 sk-1 这类普通串。
	secretKeyPattern = regexp.MustCompile(`(?:sk-[A-Za-z0-9_-]{16,}|AKIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{36})`)
	// connectionStringPattern 任意 scheme://user:pass@host 形态（凭据在 URL 里）。
	connectionStringPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]{1,15}://[^/\s:@]{1,64}:[^@\s]{1,128}@[^\s"<>]{1,128}`)
)

// maskPlaceholder 各类别的脱敏占位符。
func maskPlaceholder(kind GuardKind) string {
	return "[已脱敏:" + string(kind) + "]"
}

// idCardChecksumValid 校验 GB11643 身份证校验位，挡住格式撞上的普通数字串。
func idCardChecksumValid(s string) bool {
	if len(s) != 18 {
		return false
	}
	weights := [...]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	codes := "10X98765432"
	sum := 0
	for i := 0; i < 17; i++ {
		n, err := strconv.Atoi(s[i : i+1])
		if err != nil {
			return false
		}
		sum += n * weights[i]
	}
	return strings.ToUpper(s[17:18]) == string(codes[sum%11])
}

// ScanSensitiveOutput 扫描文本中的敏感模式，按扫描顺序（密钥 → 连接串 →
// 身份证 → 手机号）返回全部命中。
func ScanSensitiveOutput(text string) []GuardFinding {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	findings := make([]GuardFinding, 0, 4)
	for _, m := range secretKeyPattern.FindAllString(text, -1) {
		findings = append(findings, GuardFinding{Kind: GuardKindSecretKey, Matched: m})
	}
	for _, m := range connectionStringPattern.FindAllString(text, -1) {
		findings = append(findings, GuardFinding{Kind: GuardKindConnectionString, Matched: m})
	}
	for _, m := range idCardPattern.FindAllString(text, -1) {
		if idCardChecksumValid(m) {
			findings = append(findings, GuardFinding{Kind: GuardKindIDCard, Matched: m})
		}
	}
	for _, loc := range phonePattern.FindAllStringSubmatchIndex(text, -1) {
		start, end := loc[2], loc[3]
		if start < 0 || end > len(text) || start >= end {
			continue
		}
		findings = append(findings, GuardFinding{Kind: GuardKindPhone, Matched: text[start:end]})
	}
	return findings
}

// MaskSensitiveOutput 把文本中的敏感模式替换为脱敏占位符，返回新文本。
// 只替换命中的片段，业务数据（销售额/订单号）不动。
// Empty locale defaults to Chinese "[已脱敏:<kind>]" placeholders.
func MaskSensitiveOutput(text string) string {
	return MaskSensitiveOutputForLocale(text, "")
}

// maskPlaceholderForLocale returns the mask tag localized by locale.
// Chinese (zh*/empty) → "[已脱敏:<kind>]"; non-Chinese → "[REDACTED:<kind>]".
func maskPlaceholderForLocale(kind GuardKind, locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if locale == "" || strings.HasPrefix(locale, "zh") {
		return "[已脱敏:" + string(kind) + "]"
	}
	return "[REDACTED:" + string(kind) + "]"
}

// MaskSensitiveOutputForLocale is like MaskSensitiveOutput but uses localized
// placeholders: Chinese for zh*/empty, English for everything else.
func MaskSensitiveOutputForLocale(text, locale string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	ph := func(k GuardKind) string { return maskPlaceholderForLocale(k, locale) }
	out := secretKeyPattern.ReplaceAllString(text, ph(GuardKindSecretKey))
	out = connectionStringPattern.ReplaceAllString(out, ph(GuardKindConnectionString))
	out = idCardPattern.ReplaceAllStringFunc(out, func(m string) string {
		if idCardChecksumValid(m) {
			return ph(GuardKindIDCard)
		}
		return m
	})
	out = phonePattern.ReplaceAllStringFunc(out, func(m string) string {
		lead := ""
		if m[0] < '0' || m[0] > '9' {
			lead = m[:1]
		}
		body := m[len(lead):]
		tail := ""
		if len(body) == 12 && (body[11] < '0' || body[11] > '9') {
			tail = body[11:]
			body = body[:11]
		}
		return lead + ph(GuardKindPhone) + tail
	})
	return out
}

// MaskSensitiveOutputWithContext resolves the locale from ctx and delegates
// to MaskSensitiveOutputForLocale. A nil ctx defaults to Chinese placeholders.
func MaskSensitiveOutputWithContext(ctx context.Context, text string) string {
	if ctx == nil {
		return MaskSensitiveOutput(text)
	}
	return MaskSensitiveOutputForLocale(text, types.LanguageFromContextOrDefault(ctx))
}

