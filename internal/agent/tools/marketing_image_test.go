package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// fakeImageGenerator 记录入参，返回固定结果——验证参数传递与结果渲染。
type fakeImageGenerator struct {
	gotInput types.MarketingImageInput
	res      *types.MarketingImageResult
	err      error
	calls    int
}

func (f *fakeImageGenerator) GenerateImage(
	_ context.Context, in types.MarketingImageInput,
) (*types.MarketingImageResult, error) {
	f.calls++
	f.gotInput = in
	if f.err != nil {
		return nil, f.err
	}
	return f.res, nil
}

func (f *fakeImageGenerator) ImageConfigured() bool { return true }

const fakePNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func newTestMarketingTool(gen MarketingImageGenerator) *MarketingImageTool {
	if gen == nil {
		return &MarketingImageTool{BaseTool: marketingImageTool}
	}
	return NewMarketingImageTool(gen)
}

func marketingToolArgs(t *testing.T, in MarketingImageToolInput) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A68①：对话里说「生成一张产品图」→ 真的调了出图服务并返回可渲染结果。
func TestMarketingImageToolGenerates(t *testing.T) {
	gen := &fakeImageGenerator{res: &types.MarketingImageResult{
		ImageBase64: fakePNGBase64, MediaType: "image/png", Model: "agnes-image-2.5-flash",
		Size: "1K", Ratio: "3:4",
	}}
	tool := newTestMarketingTool(gen)
	res, err := tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{
		Prompt: "a blue product poster", Size: "1K", Ratio: "3:4",
	}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !res.Success {
		t.Fatalf("not success: %s", res.Error)
	}
	if gen.gotInput.Prompt != "a blue product poster" || gen.gotInput.Ratio != "3:4" {
		t.Fatalf("input not passed: %+v", gen.gotInput)
	}
	if len(gen.gotInput.ReferenceImages) != 0 {
		t.Fatalf("text-to-image must not carry reference: %v", gen.gotInput.ReferenceImages)
	}
	dataURI, _ := res.Data["image_data_uri"].(string)
	if !strings.HasPrefix(dataURI, "data:image/png;base64,") {
		t.Fatalf("image_data_uri missing: %v", res.Data["image_data_uri"])
	}
	if res.Data["display_type"] != "marketing_image" {
		t.Fatalf("display_type = %v", res.Data["display_type"])
	}
	if len(res.Images) != 1 || !strings.HasPrefix(res.Images[0], "data:image/png;base64,") {
		t.Fatalf("Images must carry the generated image for vision self-check")
	}
	if !strings.Contains(res.Output, "reference_image=\"last\"") {
		t.Fatalf("output must teach the model the modify flow:\n%s", res.Output)
	}
}

// 验收⑤（任务76）：「改成蓝色」→ reference_image="last" 走图生图。
func TestMarketingImageToolLastReference(t *testing.T) {
	gen := &fakeImageGenerator{res: &types.MarketingImageResult{
		ImageBase64: fakePNGBase64, MediaType: "image/png", Model: "m", Size: "1K",
	}}
	tool := newTestMarketingTool(gen)

	// 没有上一张时给可操作的错误，而不是神秘失败。
	res, err := tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{
		Prompt: "make it blue", ReferenceImage: "last",
	}))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Success {
		t.Fatal("reference_image=last without a previous image must fail")
	}
	if !strings.Contains(res.Error, "no previous image") {
		t.Fatalf("error should explain: %s", res.Error)
	}

	// 先文生图，再图生图：第二次调用必须把第一次的 data URI 传下去。
	if res, err = tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{
		Prompt: "a blue product poster",
	})); err != nil || !res.Success {
		t.Fatalf("first call: %v / %v", err, res)
	}
	firstURI, _ := res.Data["image_data_uri"].(string)
	if res, err = tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{
		Prompt: "make it blue", ReferenceImage: "LAST", // 大小写不敏感
	})); err != nil || !res.Success {
		t.Fatalf("second call: %v / %v", err, res)
	}
	if len(gen.gotInput.ReferenceImages) != 1 || gen.gotInput.ReferenceImages[0] != firstURI {
		t.Fatalf("reference_image=last must forward the previous image, got %v", gen.gotInput.ReferenceImages)
	}
	if gen.gotInput.ReferenceImages[0] != firstURI {
		t.Fatal("reference must be the first generated image")
	}
	if res.Data["reference_count"] != 1 {
		t.Fatalf("reference_count = %v", res.Data["reference_count"])
	}
	if !strings.Contains(res.Output, "image-to-image") {
		t.Fatalf("output should say image-to-image:\n%s", res.Output)
	}
}

// 会话隔离：A 会话的「上一张」不能泄漏给 B 会话。
func TestMarketingImageToolSessionIsolation(t *testing.T) {
	gen := &fakeImageGenerator{res: &types.MarketingImageResult{
		ImageBase64: fakePNGBase64, MediaType: "image/png", Model: "m", Size: "1K",
	}}
	tool := newTestMarketingTool(gen)
	ctxA := WithToolExecContext(context.Background(), &ToolExecContext{SessionID: "sess-a"})
	ctxB := WithToolExecContext(context.Background(), &ToolExecContext{SessionID: "sess-b"})

	if _, err := tool.Execute(ctxA, marketingToolArgs(t, MarketingImageToolInput{Prompt: "x"})); err != nil {
		t.Fatal(err)
	}
	res, _ := tool.Execute(ctxB, marketingToolArgs(t, MarketingImageToolInput{Prompt: "y", ReferenceImage: "last"}))
	if res == nil || res.Success {
		t.Fatal("session B must not see session A's last image")
	}
	// nil meta（无执行上下文）也不 panic。
	if _, err := tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{Prompt: "z"})); err != nil {
		t.Fatal(err)
	}
}

// A68④（任务77 范畴）：未配置时明确报错；上游失败原样透传给模型。
func TestMarketingImageToolErrors(t *testing.T) {
	tool := newTestMarketingTool(nil)
	res, err := tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{Prompt: "x"}))
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if res.Success || !strings.Contains(res.Error, "not configured") {
		t.Fatalf("want not-configured error, got %+v", res)
	}

	gen := &fakeImageGenerator{err: errors.New("image endpoint returned HTTP 429: rate limited")}
	tool = newTestMarketingTool(gen)
	res, err = tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{Prompt: "x"}))
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if res.Success || !strings.Contains(res.Error, "429") {
		t.Fatalf("upstream error should pass through: %+v", res)
	}

	tool = newTestMarketingTool(&fakeImageGenerator{})
	res, err = tool.Execute(context.Background(), marketingToolArgs(t, MarketingImageToolInput{Prompt: " "}))
	if err != nil || res.Success || !strings.Contains(res.Error, "prompt is required") {
		t.Fatalf("empty prompt must be rejected: %v / %+v", err, res)
	}
}

// registerTools 每回合重新注册工具：「上一张」缓存必须跨实例（跨回合）共享，
// 否则画布「继续改」和下一回合的改图（reference_image="last"）都会落空。
func TestMarketingImageToolSharedLastCacheAcrossInstances(t *testing.T) {
	gen := &fakeImageGenerator{res: &types.MarketingImageResult{
		ImageBase64: fakePNGBase64, MediaType: "image/png", Model: "m", Size: "1K",
	}}
	shared := NewLastImageCache()
	ctx := WithToolExecContext(context.Background(), &ToolExecContext{SessionID: "sess-shared"})

	// 回合 1：自己的实例出图。
	turn1 := NewMarketingImageTool(gen).WithLastCache(shared)
	res, err := turn1.Execute(ctx, marketingToolArgs(t, MarketingImageToolInput{Prompt: "poster"}))
	if err != nil || !res.Success {
		t.Fatalf("turn1: %v / %v", err, res)
	}
	firstURI, _ := res.Data["image_data_uri"].(string)

	// 回合 2：registerTools 新建了另一个实例——「last」仍须命中回合 1 的图。
	turn2 := NewMarketingImageTool(gen).WithLastCache(shared)
	res, err = turn2.Execute(ctx, marketingToolArgs(t, MarketingImageToolInput{
		Prompt: "make it orange", ReferenceImage: "last",
	}))
	if err != nil || !res.Success {
		t.Fatalf("turn2: %v / %v", err, res)
	}
	if len(gen.gotInput.ReferenceImages) != 1 || gen.gotInput.ReferenceImages[0] != firstURI {
		t.Fatalf("shared cache must carry last image across instances, got %v", gen.gotInput.ReferenceImages)
	}
}

// WithLastCache(nil) 保持默认缓存，不 panic。
func TestMarketingImageToolWithLastCacheNilKeepsDefault(t *testing.T) {
	gen := &fakeImageGenerator{res: &types.MarketingImageResult{
		ImageBase64: fakePNGBase64, MediaType: "image/png", Model: "m", Size: "1K",
	}}
	tool := NewMarketingImageTool(gen).WithLastCache(nil)
	ctx := WithToolExecContext(context.Background(), &ToolExecContext{SessionID: "sess-nil"})
	res, err := tool.Execute(ctx, marketingToolArgs(t, MarketingImageToolInput{Prompt: "a"}))
	if err != nil || !res.Success {
		t.Fatalf("first: %v / %v", err, res)
	}
	if res, err = tool.Execute(ctx, marketingToolArgs(t, MarketingImageToolInput{Prompt: "b", ReferenceImage: "last"})); err != nil || !res.Success {
		t.Fatalf("second: %v / %v", err, res)
	}
}
