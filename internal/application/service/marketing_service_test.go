package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
	valid := []string{"", "1024x1024", "512x768", "2048x256", "1K", "2k", "3K", "4K"}
	for _, size := range valid {
		in := types.MarketingImageInput{Prompt: "x", Size: size}
		if err := in.Validate(); err != nil {
			t.Fatalf("%q should be valid: %v", size, err)
		}
	}
	invalid := []string{"1024", "100x100", "4096x4096", "wide", "5K"}
	for _, size := range invalid {
		in := types.MarketingImageInput{Prompt: "x", Size: size}
		if err := in.Validate(); err == nil {
			t.Fatalf("%q should be rejected", size)
		}
	}
}

// 任务77：档位 + ratio + 图生图输入图的入参校验。
func TestMarketingImageInputTask77Validation(t *testing.T) {
	valid := []types.MarketingImageInput{
		{Prompt: "x", Size: "1K", Ratio: "16:9"},
		{Prompt: "x", Size: "1024x1024"}, // 精确尺寸下不带 ratio 也合法
		{Prompt: "x", ReferenceImages: []string{"https://example.com/a.png"}},
		{Prompt: "x", ReferenceImages: []string{"data:image/png;base64,AAAA"}},
	}
	for i, in := range valid {
		if err := in.Validate(); err != nil {
			t.Fatalf("case %d should be valid: %v", i, err)
		}
	}
	invalid := []types.MarketingImageInput{
		{Prompt: "x", Ratio: "5:4"},                       // 未列入白名单
		{Prompt: "x", ReferenceImages: make([]string, 5)}, // 超过 4 张
		{Prompt: "x", ReferenceImages: []string{"  "}},
	}
	for i, in := range invalid {
		if err := in.Validate(); err == nil {
			t.Fatalf("case %d should be rejected", i)
		}
	}
}

// 任务77：payload 组装——图生图带顶层 image、档位带 ratio、精确尺寸不带。
func TestGenerateImagePayloadCarriesImageAndRatio(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="}},
		})
	}))
	defer server.Close()

	s := &marketingService{
		client:  server.Client(),
		baseURL: server.URL,
		model:   "agnes-image-2.5-flash",
		size:    "1024x1024",
	}
	// 图生图 + 档位 + ratio
	res, err := s.GenerateImage(context.Background(), types.MarketingImageInput{
		Prompt: "make it blue", Size: "1k", Ratio: "3:4",
		ReferenceImages: []string{"data:image/png;base64,AAAA"},
	})
	if err != nil {
		t.Fatalf("GenerateImage: %v", err)
	}
	if gotPath != "/images/generations" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotBody["size"] != "1K" {
		t.Fatalf("tier must be normalized to upper case, got %v", gotBody["size"])
	}
	if gotBody["ratio"] != "3:4" {
		t.Fatalf("ratio missing from payload: %v", gotBody)
	}
	img, ok := gotBody["image"].([]any)
	if !ok || len(img) != 1 || img[0] != "data:image/png;base64,AAAA" {
		t.Fatalf("payload.image = %v", gotBody["image"])
	}
	if res.ReferenceCount != 1 || res.Ratio != "3:4" {
		t.Fatalf("result refs=%d ratio=%q", res.ReferenceCount, res.Ratio)
	}

	// 纯文生图：不带 ratio / image
	gotBody = nil
	if _, err := s.GenerateImage(context.Background(), types.MarketingImageInput{Prompt: "a poster"}); err != nil {
		t.Fatalf("GenerateImage t2i: %v", err)
	}
	if _, ok := gotBody["image"]; ok {
		t.Fatalf("text-to-image payload must not carry image: %v", gotBody)
	}
	if _, ok := gotBody["ratio"]; ok {
		t.Fatalf("payload must not carry ratio when input has none: %v", gotBody)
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

// 任务81/A70③：能力声明——未配置默认仅 text2image（最保守）；
// 大小写/空白容错；未知项忽略。
func TestMarketingCapabilities(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{"", []string{"text2image"}},
		{"text2image,image2image,multi_image", []string{"text2image", "image2image", "multi_image"}},
		{" Text2Image , image2image ,", []string{"text2image", "image2image"}},
		{"text2image,bogus", []string{"text2image"}},
		{"bogus", []string{"text2image"}},
	}
	for _, tc := range cases {
		got := parseMarketingCapabilities(tc.raw)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("parse(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
	s := &marketingService{}
	if !s.HasImageCapability("text2image") {
		t.Fatal("default must include text2image")
	}
	if s.HasImageCapability("image2image") {
		t.Fatal("default must NOT include image2image (A70③)")
	}
	s2 := &marketingService{capabilities: []string{"text2image", "image2image"}}
	if !s2.HasImageCapability(MarketingCapabilityImage2Image) {
		t.Fatal("declared image2image must be reported")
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
