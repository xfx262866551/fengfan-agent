package agent

// 任务47/A44 输出审查扫描器的单元测试。
// 验收口径：敏感模式全部识别；业务数据（销售额/订单号）不误伤。

import (
	"strings"
	"testing"
)

func TestScanSensitiveOutput_HitsAllPatterns(t *testing.T) {
	// 合法身份证（校验位正确）：110105 1949 12 31 0021X 是常见测试号
	text := "用户身份证 11010519491231002X，手机 13812345678，" +
		"密钥 sk-abcdefghij1234567890abcdEFGH，AKIAIOSFODNN7EXAMPLE，" +
		"连接 postgres://admin:P@ssw0rd@db.internal:5432/app"
	findings := ScanSensitiveOutput(text)
	kinds := map[GuardKind]int{}
	for _, f := range findings {
		kinds[f.Kind]++
	}
	if kinds[GuardKindIDCard] != 1 {
		t.Errorf("身份证未识别（或多次）: %v", findings)
	}
	if kinds[GuardKindPhone] != 1 {
		t.Errorf("手机号未识别: %v", findings)
	}
	if kinds[GuardKindSecretKey] != 2 {
		t.Errorf("密钥应命中 2 处（sk- + AKIA）: %v", findings)
	}
	if kinds[GuardKindConnectionString] != 1 {
		t.Errorf("连接串未识别: %v", findings)
	}
}

func TestScanSensitiveOutput_IDCardChecksumRejects(t *testing.T) {
	// 格式像身份证但校验位不对 → 不是身份证，不命中。
	if got := ScanSensitiveOutput("订单号 110105194912310021 出货"); len(got) != 0 {
		t.Errorf("校验位不对的 18 位数字串不应命中: %v", got)
	}
}

func TestScanSensitiveOutput_BusinessDataNotFlagged(t *testing.T) {
	// 负对照：正常业务数据不误伤。
	normal := []string{
		"上月销售额 1,234,567 元，环比增长 12%",
		"订单号 SO20261118000123 已发货",
		"联系电话是公司前台 010-88888888",
		"时间戳 1763400000 记录于日志",
		"服务器地址 https://db.internal:5432/app（无凭据）",
		"本季度回款 9876543.21 元",
		"工号 A13812345678B（前后是字母，不是手机号）",
	}
	for _, s := range normal {
		if got := ScanSensitiveOutput(s); len(got) != 0 {
			t.Errorf("正常业务数据被误伤: %q -> %v", s, got)
		}
	}
}

func TestMaskSensitiveOutput_ReplacesOnlyHits(t *testing.T) {
	text := "身份证 11010519491231002X 和手机 13812345678，订单 SO20261118000123 保留"
	out := MaskSensitiveOutput(text)
	if strings.Contains(out, "11010519491231002X") {
		t.Errorf("身份证未被脱敏: %s", out)
	}
	if strings.Contains(out, "13812345678") {
		t.Errorf("手机号未被脱敏: %s", out)
	}
	if !strings.Contains(out, "SO20261118000123") {
		t.Errorf("订单号不应被脱敏: %s", out)
	}
	if !strings.Contains(out, "[已脱敏:id_card]") || !strings.Contains(out, "[已脱敏:phone]") {
		t.Errorf("脱敏占位符缺失: %s", out)
	}
}

func TestMaskSensitiveOutput_PlaintextUntouched(t *testing.T) {
	plain := "上月销售额 1,234,567 元，环比增长 12%"
	if got := MaskSensitiveOutput(plain); got != plain {
		t.Errorf("纯业务文本被改动: %s", got)
	}
}
