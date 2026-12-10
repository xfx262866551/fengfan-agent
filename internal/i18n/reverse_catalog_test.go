package i18n

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// TestReverseCatalog covers the en -> zh direction added by
// catalog_en_to_zh.go. The defect it guards: AppError call sites that pass an
// English literal used to leak English to zh-CN users, because the forward
// catalog is keyed by Chinese.
func TestReverseCatalog(t *testing.T) {
	zh := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	en := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	ja := context.WithValue(context.Background(), types.LanguageContextKey, "ja-JP")

	tests := []struct {
		msg  string
		want string // expected zh rendering
	}{
		{"knowledge base not found", "知识库不存在"},
		{"Invalid request parameters", "请求参数无效"},
		{"Workspace ID cannot be empty", "工作空间 ID 不能为空"},
		{"skill not found", "技能不存在"},
		{"Unauthorized", "未授权"},
		{"Internal server error", "服务器内部错误"},
		{"Agent not found", "智能体不存在"},
		{"Session not found", "会话不存在"},
	}

	for _, tc := range tests {
		t.Run(tc.msg, func(t *testing.T) {
			// zh-CN → translated
			if got := Localize(zh, tc.msg); got != tc.want {
				t.Errorf("zh-CN: got %q, want %q", got, tc.want)
			}
			// en-US → unchanged (already English)
			if got := Localize(en, tc.msg); got != tc.msg {
				t.Errorf("en-US: got %q, want unchanged %q", got, tc.msg)
			}
			// ja-JP → not Chinese, no zh->en hit → unchanged
			if got := Localize(ja, tc.msg); got != tc.msg {
				t.Errorf("ja-JP: got %q, want unchanged %q", got, tc.msg)
			}
		})
	}
}

// TestReverseCatalogMissFallsThrough ensures an English message with no
// reverse entry still passes through untouched rather than becoming empty.
func TestReverseCatalogMissFallsThrough(t *testing.T) {
	zh := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	unknown := "some english message with no catalog entry"
	if got := Localize(zh, unknown); got != unknown {
		t.Errorf("got %q, want unchanged %q", got, unknown)
	}
}

// TestForwardCatalogUnaffectedByReverse guards the original zh -> en path.
func TestForwardCatalogUnaffectedByReverse(t *testing.T) {
	en := context.WithValue(context.Background(), types.LanguageContextKey, "en-US")
	if got := Localize(en, "知识库不存在"); got != "Knowledge base not found" {
		t.Errorf("forward zh->en broken: got %q", got)
	}
	// And a Chinese message must NOT be touched in the zh direction.
	zh := context.WithValue(context.Background(), types.LanguageContextKey, "zh-CN")
	if got := Localize(zh, "知识库不存在"); got != "知识库不存在" {
		t.Errorf("zh-CN should keep Chinese unchanged, got %q", got)
	}
}
