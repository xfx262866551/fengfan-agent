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
	// Size 是 WxH（例如 1024x1024）或档位（1K/2K/3K/4K，大小写均可）；
	// 空则用服务端默认。
	Size string `json:"size"`
	// Ratio 是宽高比（1:1 / 3:4 / 4:3 / 16:9 / 9:16 / 2:3 / 3:2 / 21:9）。
	// 仅档位尺寸下有区别：同一档位按比例出不同像素（实测 1K/16:9 → 1312x736）。
	// 任务77/A68①。
	Ratio string `json:"ratio,omitempty"`
	// Model 可选，覆盖服务端默认图像模型。
	Model string `json:"model"`
	// ReferenceImages 图生图/多图合成的输入图（URL 或 data URI）。
	// 为空时是纯文生图。任务77。
	ReferenceImages []string `json:"reference_images,omitempty"`
}

// maxReferenceImages 是单次图生图允许的输入图数量（多图合成上限取保守值）。
const maxReferenceImages = 4

// maxReferenceImageChars 是单张输入图（URL/data URI）的长度上限：
// 4K PNG 的 base64 约 10-27M 字符，这里按 8MB 二进制（约 10.7M base64 字符）截住。
const maxReferenceImageChars = 10_700_000

// validImageRatio 是图像 API 接受的宽高比集合（交付单实测 + 官方文档）。
var validImageRatio = map[string]bool{
	"1:1": true, "3:4": true, "4:3": true,
	"16:9": true, "9:16": true,
	"2:3": true, "3:2": true, "21:9": true,
}

// imageSizeTiers 是档位式尺寸（agnes-image 2.x 的 1K-4K）。
var imageSizeTiers = map[string]bool{
	"1K": true, "2K": true, "3K": true, "4K": true,
}

// IsImageSizeTier reports whether size is a tier (1K/2K/3K/4K, case-insensitive).
func IsImageSizeTier(size string) bool {
	return imageSizeTiers[strings.ToUpper(size)]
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
		return fmt.Errorf("size must look like 1024x1024 (each side 256-2048) or a tier (1K/2K/3K/4K)")
	}
	in.Ratio = strings.TrimSpace(in.Ratio)
	if in.Ratio != "" && !validImageRatio[in.Ratio] {
		return fmt.Errorf("ratio must be one of 1:1, 3:4, 4:3, 16:9, 9:16, 2:3, 3:2, 21:9")
	}
	if len(in.ReferenceImages) > maxReferenceImages {
		return fmt.Errorf("at most %d reference images are allowed", maxReferenceImages)
	}
	for i, ref := range in.ReferenceImages {
		if strings.TrimSpace(ref) == "" {
			return fmt.Errorf("reference_images[%d] is empty", i)
		}
		if len(ref) > maxReferenceImageChars {
			return fmt.Errorf("reference_images[%d] is too large (max ~8MB per image)", i)
		}
	}
	return nil
}

// validImageSize accepts WxH with both sides in [256, 2048], or a tier
// (1K/2K/3K/4K) that the provider resolves with ratio.
func validImageSize(size string) bool {
	if imageSizeTiers[strings.ToUpper(size)] {
		return true
	}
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
	Ratio       string `json:"ratio,omitempty"`
	// ReferenceCount 是本次图生图使用的输入图数量（0 = 纯文生图）。
	ReferenceCount int    `json:"reference_count,omitempty"`
	RevisedPrompt  string `json:"revised_prompt,omitempty"`
	// 任务148（辅通道）：实际命中的出图通道。走 ImageGen 池时是成员 models.id，
	// 走环境变量单通道时为空——池标识永远不会出现在这里。
	ResolvedModelID   string `json:"resolved_model_id,omitempty"`
	ResolvedModelName string `json:"resolved_model_name,omitempty"`
}
