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

// 任务77：标准 OpenAI 兼容通道 payload 组装——图生图带顶层 image、档位带 ratio、精确尺寸不带。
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
		model:   "gpt-image-1",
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
	if gotBody["response_format"] != "b64_json" {
		t.Fatalf("standard channel must keep top-level response_format=b64_json, got %v", gotBody["response_format"])
	}
	if gotBody["n"] != float64(1) {
		t.Fatalf("standard channel must keep n=1, got %v", gotBody["n"])
	}
	if _, ok := gotBody["extra_body"]; ok {
		t.Fatalf("standard channel must not carry extra_body: %v", gotBody)
	}
	if _, ok := gotBody["return_base64"]; ok {
		t.Fatalf("standard channel must not carry return_base64: %v", gotBody)
	}
	img, ok := gotBody["image"].([]any)
	if !ok || len(img) != 1 || img[0] != "data:image/png;base64,AAAA" {
		t.Fatalf("payload.image = %v", gotBody["image"])
	}
	if res.ReferenceCount != 1 || res.Ratio != "3:4" {
		t.Fatalf("result refs=%d ratio=%q", res.ReferenceCount, res.Ratio)
	}

	// 纯文生图：不带 ratio / image，保留顶层 response_format 和 n
	gotBody = nil
	if _, err := s.GenerateImage(context.Background(), types.MarketingImageInput{Prompt: "a poster"}); err != nil {
		t.Fatalf("GenerateImage t2i: %v", err)
	}
	if gotBody["response_format"] != "b64_json" {
		t.Fatalf("standard t2i must keep top-level response_format=b64_json, got %v", gotBody["response_format"])
	}
	if gotBody["n"] != float64(1) {
		t.Fatalf("standard t2i must keep n=1, got %v", gotBody["n"])
	}
	if _, ok := gotBody["image"]; ok {
		t.Fatalf("text-to-image payload must not carry image: %v", gotBody)
	}
	if _, ok := gotBody["ratio"]; ok {
		t.Fatalf("payload must not carry ratio when input has none: %v", gotBody)
	}
}

func TestIsAgnesImageChannel(t *testing.T) {
	cases := []struct {
		name  string
		ch    imageChannel
		model string
		want  bool
	}{
		{
			name:  "agnes baseURL subdomain",
			ch:    imageChannel{baseURL: "https://apihub.agnes-ai.com/v1"},
			model: "custom-alias",
			want:  true,
		},
		{
			name:  "agnes root host uppercase",
			ch:    imageChannel{baseURL: "https://AGNES-AI.COM/v1"},
			model: "custom-alias",
			want:  true,
		},
		{
			name:  "agnes model prefix on proxy host",
			ch:    imageChannel{baseURL: "https://proxy.example.com/v1"},
			model: "agnes-image-2.1-flash",
			want:  true,
		},
		{
			name:  "agnes model prefix case insensitive",
			ch:    imageChannel{baseURL: "https://proxy.example.com/v1"},
			model: "Agnes-Image-2.5-Flash",
			want:  true,
		},
		{
			name:  "standard openai channel",
			ch:    imageChannel{baseURL: "https://api.openai.com/v1"},
			model: "gpt-image-1",
			want:  false,
		},
		{
			name:  "siliconflow channel",
			ch:    imageChannel{baseURL: "https://api.siliconflow.cn/v1"},
			model: "Kwai-Kolors/Kolors",
			want:  false,
		},
		{
			name:  "volcengine ark channel",
			ch:    imageChannel{baseURL: "https://ark.cn-beijing.volces.com/api/v3"},
			model: "doubao-seedream-3-0-t2i-250415",
			want:  false,
		},
		{
			name:  "non-agnes lookalike host",
			ch:    imageChannel{baseURL: "https://not-agnes-ai.com/v1"},
			model: "gpt-image-1",
			want:  false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isAgnesImageChannel(tc.ch, tc.model); got != tc.want {
				t.Fatalf("isAgnesImageChannel(%+v, %q) = %v, want %v", tc.ch, tc.model, got, tc.want)
			}
		})
	}
}

func TestBuildImageGenerationPayloadAgnesText2Image(t *testing.T) {
	ch := imageChannel{baseURL: "https://apihub.agnes-ai.com/v1", model: "agnes-image-2.1-flash"}
	payload := buildImageGenerationPayload(ch, "agnes-image-2.1-flash", "1k", types.MarketingImageInput{
		Prompt: "minimalist corporate poster",
		Ratio:  "16:9",
	})

	if payload["model"] != "agnes-image-2.1-flash" {
		t.Fatalf("model = %v", payload["model"])
	}
	if payload["prompt"] != "minimalist corporate poster" {
		t.Fatalf("prompt = %v", payload["prompt"])
	}
	if payload["size"] != "1K" {
		t.Fatalf("size = %v, want 1K", payload["size"])
	}
	if payload["ratio"] != "16:9" {
		t.Fatalf("ratio = %v, want 16:9", payload["ratio"])
	}
	if payload["return_base64"] != true {
		t.Fatalf("agnes t2i must set return_base64=true, got %v", payload["return_base64"])
	}
	for _, forbidden := range []string{"response_format", "image", "extra_body", "n", "tags"} {
		if _, exists := payload[forbidden]; exists {
			t.Fatalf("agnes t2i must not carry top-level %q: %v", forbidden, payload)
		}
	}
}

func TestBuildImageGenerationPayloadAgnesImage2ImageAndMultiImage(t *testing.T) {
	refs := []string{"https://example.com/ref1.png", "data:image/png;base64,BBBB"}
	ch := imageChannel{baseURL: "https://apihub.agnes-ai.com/v1", model: "agnes-image-2.1-flash"}
	payload := buildImageGenerationPayload(ch, "agnes-image-2.1-flash", "2K", types.MarketingImageInput{
		Prompt:          "combine product with studio backdrop",
		Ratio:           "3:4",
		ReferenceImages: refs,
	})

	if payload["model"] != "agnes-image-2.1-flash" {
		t.Fatalf("model = %v", payload["model"])
	}
	if payload["size"] != "2K" || payload["ratio"] != "3:4" {
		t.Fatalf("unexpected size/ratio: %v", payload)
	}
	for _, forbidden := range []string{"response_format", "image", "return_base64", "n", "tags"} {
		if _, exists := payload[forbidden]; exists {
			t.Fatalf("agnes img2img must not carry top-level %q: %v", forbidden, payload)
		}
	}
	extra, ok := payload["extra_body"].(map[string]any)
	if !ok {
		t.Fatalf("agnes img2img must carry extra_body map, got %T (%v)", payload["extra_body"], payload["extra_body"])
	}
	if extra["response_format"] != "b64_json" {
		t.Fatalf("extra_body.response_format = %v, want b64_json", extra["response_format"])
	}
	gotRefs, ok := extra["image"].([]string)
	if !ok || len(gotRefs) != 2 || gotRefs[0] != refs[0] || gotRefs[1] != refs[1] {
		t.Fatalf("extra_body.image = %#v, want %#v", extra["image"], refs)
	}
}

func TestGenerateImageAgnesHTTPPayloadEndToEnd(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody = nil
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
		model:   "agnes-image-2.1-flash",
		size:    "1024x1024",
	}

	// 文生图
	if _, err := s.GenerateImage(context.Background(), types.MarketingImageInput{
		Prompt: "brand launch banner", Size: "1k", Ratio: "16:9",
	}); err != nil {
		t.Fatalf("agnes t2i failed: %v", err)
	}
	if _, exists := gotBody["response_format"]; exists {
		t.Fatalf("agnes t2i sent forbidden top-level response_format: %v", gotBody)
	}
	if gotBody["return_base64"] != true {
		t.Fatalf("agnes t2i return_base64 = %v, want true", gotBody["return_base64"])
	}
	if _, exists := gotBody["extra_body"]; exists {
		t.Fatalf("agnes t2i should not send extra_body: %v", gotBody)
	}

	// 图生图 / 多图合成
	if _, err := s.GenerateImage(context.Background(), types.MarketingImageInput{
		Prompt:          "remix both references",
		Size:            "1K",
		Ratio:           "3:4",
		ReferenceImages: []string{"data:image/png;base64,AAAA", "data:image/png;base64,BBBB"},
	}); err != nil {
		t.Fatalf("agnes img2img failed: %v", err)
	}
	for _, forbidden := range []string{"response_format", "image", "return_base64", "tags", "n"} {
		if _, exists := gotBody[forbidden]; exists {
			t.Fatalf("agnes img2img sent forbidden top-level %q: %v", forbidden, gotBody)
		}
	}
	extra, ok := gotBody["extra_body"].(map[string]any)
	if !ok {
		t.Fatalf("agnes img2img missing extra_body: %v", gotBody)
	}
	if extra["response_format"] != "b64_json" {
		t.Fatalf("extra_body.response_format = %v, want b64_json", extra["response_format"])
	}
	if imgs, ok := extra["image"].([]any); !ok || len(imgs) != 2 || imgs[0] != "data:image/png;base64,AAAA" || imgs[1] != "data:image/png;base64,BBBB" {
		t.Fatalf("extra_body.image = %v", extra["image"])
	}
}

func TestGenerateImageRatioDefaultTierAndExactSizeConflict(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotBody = nil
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
		model:   "agnes-image-2.1-flash",
		size:    "1024x1024",
	}

	// size="" + ratio="16:9" -> 默认非档位尺寸时自动切 1K，并保留 ratio="16:9"
	res, err := s.GenerateImage(context.Background(), types.MarketingImageInput{
		Prompt: "wide launch hero",
		Ratio:  "16:9",
	})
	if err != nil {
		t.Fatalf("GenerateImage(ratio only): %v", err)
	}
	if gotBody["size"] != "1K" {
		t.Fatalf("expected size=1K when only ratio is supplied, got %v", gotBody["size"])
	}
	if gotBody["ratio"] != "16:9" {
		t.Fatalf("expected ratio=16:9, got %v", gotBody["ratio"])
	}
	if res.Size != "1K" || res.Ratio != "16:9" {
		t.Fatalf("result size=%q ratio=%q, want 1K / 16:9", res.Size, res.Ratio)
	}

	// size="1024x768" + ratio="16:9" -> 精确 WxH 尺寸下省略 ratio，避免参数冲突
	res2, err := s.GenerateImage(context.Background(), types.MarketingImageInput{
		Prompt: "exact pixel banner",
		Size:   "1024x768",
		Ratio:  "16:9",
	})
	if err != nil {
		t.Fatalf("GenerateImage(exact size + ratio): %v", err)
	}
	if gotBody["size"] != "1024x768" {
		t.Fatalf("expected size=1024x768, got %v", gotBody["size"])
	}
	if _, exists := gotBody["ratio"]; exists {
		t.Fatalf("exact WxH size must omit ratio from payload, got %v", gotBody)
	}
	if res2.Size != "1024x768" || res2.Ratio != "" {
		t.Fatalf("result size=%q ratio=%q, want 1024x768 / empty ratio", res2.Size, res2.Ratio)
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
