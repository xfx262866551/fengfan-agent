package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestParseMarketingPrompt(t *testing.T) {
	cases := []struct {
		name          string
		raw           string
		wantPrompt    string
		wantRationale string
	}{
		{"strict json", `{"prompt":"A clean poster","rationale":"强调留白"}`, "A clean poster", "强调留白"},
		{"fenced json", "```json\n{\"prompt\":\"Neon skyline\",\"rationale\":\"国潮\"}\n```", "Neon skyline", "国潮"},
		{"plain text", "A minimal red poster with a server icon", "A minimal red poster with a server icon", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, r := parseMarketingPrompt(tc.raw)
			if p != tc.wantPrompt || r != tc.wantRationale {
				t.Fatalf("got (%q,%q), want (%q,%q)", p, r, tc.wantPrompt, tc.wantRationale)
			}
		})
	}
}

func TestMarketingImageSizeValidation(t *testing.T) {
	valid := []string{"", "1024x1024", "512x768", "2048x256"}
	for _, size := range valid {
		in := types.MarketingImageInput{Prompt: "x", Size: size}
		if err := in.Validate(); err != nil {
			t.Fatalf("%q should be valid: %v", size, err)
		}
	}
	invalid := []string{"1024", "100x100", "4096x4096", "wide"}
	for _, size := range invalid {
		in := types.MarketingImageInput{Prompt: "x", Size: size}
		if err := in.Validate(); err == nil {
			t.Fatalf("%q should be rejected", size)
		}
	}
}

func TestSniffImageMediaType(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n0000")
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	webp := []byte("RIFF0000WEBP")
	if got := sniffImageMediaType(png); got != "image/png" {
		t.Fatalf("png=%q", got)
	}
	if got := sniffImageMediaType(jpeg); got != "image/jpeg" {
		t.Fatalf("jpeg=%q", got)
	}
	if got := sniffImageMediaType(webp); got != "image/webp" {
		t.Fatalf("webp=%q", got)
	}
	if got := sniffImageMediaType([]byte("hello")); got != "application/octet-stream" {
		t.Fatalf("unknown=%q", got)
	}
}

// 未配置图像端点时必须给出可操作的错误，而不是空指针或空图片。
func TestMarketingImageNotConfigured(t *testing.T) {
	s := &marketingService{}
	_, err := s.GenerateImage(context.Background(), types.MarketingImageInput{Prompt: "a poster"})
	if !errors.Is(err, ErrMarketingUnavailable) {
		t.Fatalf("want ErrMarketingUnavailable, got %v", err)
	}
}

func TestMarketingPromptValidation(t *testing.T) {
	in := types.MarketingPromptInput{Brief: "  "}
	if err := in.Validate(); err == nil {
		t.Fatal("empty brief must be rejected")
	}
	in = types.MarketingPromptInput{Brief: "双十一活动", Channel: "tv"}
	if err := in.Validate(); err == nil {
		t.Fatal("unknown channel must be rejected")
	}
}

// fakeBrandSearcher 记录检索入参，便于断言"只做关键词检索、限 5 条"。
type fakeBrandSearcher struct {
	results []*types.SearchResult
	err     error
	gotKB   string
	gotArgs types.SearchParams
}

func (f *fakeBrandSearcher) HybridSearch(
	_ context.Context, id string, params types.SearchParams,
) ([]*types.SearchResult, error) {
	f.gotKB = id
	f.gotArgs = params
	return f.results, f.err
}

func TestBrandGuidelinesJoinsChunksAndDisablesVector(t *testing.T) {
	fake := &fakeBrandSearcher{results: []*types.SearchResult{
		{Content: "  主色 #0052D9  "},
		{Content: ""},
		{Content: "标题字体：思源黑体"},
	}}
	s := &marketingService{brand: fake}
	got, err := s.brandGuidelines(context.Background(), "kb-brand")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "主色 #0052D9\n---\n标题字体：思源黑体" {
		t.Fatalf("joined text = %q", got)
	}
	if fake.gotKB != "kb-brand" {
		t.Fatalf("kb id = %q", fake.gotKB)
	}
	if !fake.gotArgs.DisableVectorMatch {
		t.Fatal("brand retrieval must be keyword-only so a KB without embeddings still works")
	}
	if fake.gotArgs.MatchCount != brandMatchCount {
		t.Fatalf("match count = %d", fake.gotArgs.MatchCount)
	}
}

func TestBrandGuidelinesCapsAtBudget(t *testing.T) {
	long := strings.Repeat("规", 3000)
	fake := &fakeBrandSearcher{results: []*types.SearchResult{
		{Content: long}, {Content: long},
	}}
	s := &marketingService{brand: fake}
	got, err := s.brandGuidelines(context.Background(), "kb-brand")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	runes := []rune(got)
	// 两段之间还有一个 "\n---\n" 分隔符。
	if len(runes) != brandMaxRunes+len([]rune("\n---\n")) {
		t.Fatalf("runes = %d, want %d + separator", len(runes), brandMaxRunes)
	}
	if !strings.HasSuffix(got, "规") {
		t.Fatal("the cap must cut on a rune boundary, not mid-character")
	}
}

func TestBrandGuidelinesRejectsEmptyOrUnavailableSearch(t *testing.T) {
	cases := []struct {
		name     string
		searcher MarketingBrandSearcher
	}{
		{"nil searcher", nil},
		{"no matches", &fakeBrandSearcher{}},
		{"blank chunks", &fakeBrandSearcher{results: []*types.SearchResult{{Content: "  "}}}},
		{"search error", &fakeBrandSearcher{err: errors.New("index offline")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &marketingService{brand: tc.searcher}
			if _, err := s.brandGuidelines(context.Background(), "kb-brand"); !errors.Is(err, ErrMarketingInvalid) {
				t.Fatalf("want ErrMarketingInvalid, got %v", err)
			}
		})
	}
}

// 品牌库检索失败要在找模型之前报出来：否则用户会收到"没有可用模型"这种误导信息。
func TestEnhancePromptSurfacesBrandSearchFailureFirst(t *testing.T) {
	s := &marketingService{brand: &fakeBrandSearcher{err: errors.New("index offline")}}
	_, err := s.EnhancePrompt(context.Background(), types.MarketingPromptInput{
		Brief: "双十一活动", BrandKBID: "kb-brand",
	})
	if !errors.Is(err, ErrMarketingInvalid) {
		t.Fatalf("want ErrMarketingInvalid, got %v", err)
	}
	if !strings.Contains(err.Error(), "brand knowledge base search failed") {
		t.Fatalf("error should name the brand search: %v", err)
	}
}
