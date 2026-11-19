package types

import (
	"fmt"
	"strings"
)

// 营销工具组（阶段2）：提示词增强 + 出图。
//
// 定位：把"一句话需求 + 品牌规范"变成可直接交给图像模型的英文提示词，
// 再调用云图像 API 出图。品牌规范有两种来源：调用方直接给文本，
// 或指定部门知识库由服务端关键词检索后注入（不要求该库配向量模型）。

// 营销用途。
var marketingChannels = map[string]bool{
	"poster": true, // 海报
	"social": true, // 社媒配图
	"promo":  true, // 宣传图
	"other":  true,
}

// ValidMarketingChannel reports whether c is a known marketing channel.
func ValidMarketingChannel(c string) bool {
	return c == "" || marketingChannels[c]
}

// MarketingPromptInput is the brief for prompt enhancement.
type MarketingPromptInput struct {
	// Brief 是一句话需求，例如"双十一服务器采购满减活动"。
	Brief string `json:"brief"`
	// Channel 是用途：poster / social / promo / other。
	Channel string `json:"channel"`
	// Style 可选风格，例如"简洁商务""国潮"。
	Style string `json:"style"`
	// BrandText 是品牌规范原文（色彩、字体、logo 使用、禁用元素）。
	BrandText string `json:"brand_text"`
	// BrandKBID 指定部门知识库：服务端用关键词检索取出品牌规范并注入，
	// 与 BrandText 同时存在时两者合并。
	BrandKBID string `json:"brand_kb_id"`
	// ModelID 可选；为空时用租户第一个可用对话模型。
	ModelID string `json:"model_id"`
}

// Validate checks the brief.
func (in *MarketingPromptInput) Validate() error {
	in.Brief = strings.TrimSpace(in.Brief)
	if in.Brief == "" {
		return fmt.Errorf("brief is required")
	}
	if len([]rune(in.Brief)) > 2000 {
		return fmt.Errorf("brief is too long (max 2000 characters)")
	}
	if len([]rune(in.BrandText)) > 8000 {
		return fmt.Errorf("brand_text is too long (max 8000 characters)")
	}
	if in.Channel == "" {
		in.Channel = "poster"
	}
	if !ValidMarketingChannel(in.Channel) {
		return fmt.Errorf("channel must be poster, social, promo or other")
	}
	return nil
}

// MarketingPromptResult is the enhanced prompt.
type MarketingPromptResult struct {
	// Prompt 是可直接用于图像模型的提示词（英文为主）。
	Prompt string `json:"prompt"`
	// Rationale 是一句话说明改了什么，便于运营判断。
	Rationale string `json:"rationale"`
	// BrandApplied 表示本次是否使用了品牌规范。
	BrandApplied bool   `json:"brand_applied"`
	ModelID      string `json:"model_id"`
}

// MarketingImageInput asks for one image.
type MarketingImageInput struct {
	Prompt string `json:"prompt"`
	// Size 是 WxH，例如 1024x1024；空则用服务端默认。
	Size string `json:"size"`
	// Model 可选，覆盖服务端默认图像模型。
	Model string `json:"model"`
}

// Validate checks the prompt and size shape.
func (in *MarketingImageInput) Validate() error {
	in.Prompt = strings.TrimSpace(in.Prompt)
	if in.Prompt == "" {
		return fmt.Errorf("prompt is required")
	}
	if len([]rune(in.Prompt)) > 4000 {
		return fmt.Errorf("prompt is too long (max 4000 characters)")
	}
	if in.Size != "" && !validImageSize(in.Size) {
		return fmt.Errorf("size must look like 1024x1024 (each side 256-2048)")
	}
	return nil
}

// validImageSize accepts WxH with both sides in [256, 2048].
func validImageSize(size string) bool {
	var w, h int
	if _, err := fmt.Sscanf(size, "%dx%d", &w, &h); err != nil {
		return false
	}
	return w >= 256 && w <= 2048 && h >= 256 && h <= 2048 && strings.HasSuffix(size, fmt.Sprintf("%dx%d", w, h))
}

// MarketingImageResult is one generated image.
type MarketingImageResult struct {
	// ImageBase64 is the raw base64 payload (no data: prefix).
	ImageBase64 string `json:"image_base64"`
	MediaType   string `json:"media_type"`
	Model       string `json:"model"`
	Size        string `json:"size"`
	// RevisedPrompt is the provider's rewritten prompt when it returns one.
	RevisedPrompt string `json:"revised_prompt,omitempty"`
}
