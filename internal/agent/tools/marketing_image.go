package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// generate_marketing_image 工具（阶段2a 任务77/A68①）。
//
// 营销出图从「HTTP 端点 + 前端按钮」改成 agent 工具（A67⑤ 的正名）：
// 工具只定义「问什么」，真正调用图像 API 由 MarketingService 完成
// （service 层实现，经 agentService 注入，避免 tools ↔ service 循环依赖——
// 与 query_external_db 的 runner 模式相同）。
//
// 分级：read（不改存储状态；消耗的是出图配额，不做二次确认——交付单风险表
// 「tool 分级为 read」）。图生图的「上一张」按会话缓存在本进程内存里：
// reference_image="last" 引用它，让「改成蓝色」走图生图而不是重新瞎画。

var marketingImageTool = BaseTool{
	name: ToolGenerateMarketingImage,
	description: `Generate a marketing/product image (poster, social post visual, promo art).

Use this whenever the user asks for a picture/image/poster, or asks to modify an
image that was generated earlier in this conversation (say "make it blue",
"change the background") — do NOT tell the user to open another page.

Parameters:
- prompt (required): one English image prompt; describe subject, composition,
  lighting, brand colors. Refine the user's brief yourself.
- size: tier "1K"/"2K"/"3K"/"4K" (preferred; pair with ratio) or exact "WxH"
  like 1024x1024. Omit for the server default.
- ratio: aspect ratio for tier sizes — 1:1 square, 3:4 portrait, 16:9 landscape,
  9:16 story, also 4:3, 2:3, 3:2, 21:9. Meaningless with exact WxH.
- reference_image: only for image-to-image (modify an existing picture).
  Pass "last" to base the edit on the previous image this tool generated in
  this conversation (that is what the canvas's 继续改 flow uses), or an image
  URL / data URI. Omit for plain text-to-image.

The generated image is shown to the user in the conversation and pushed to the
right-side canvas automatically; your reply only needs to describe what was
made. After generating you can see the image yourself (vision models): check
size/brand colors against the request before claiming success.`,
	schema: utils.GenerateSchema[MarketingImageToolInput](),
}

// MarketingImageToolInput 是工具入参。
type MarketingImageToolInput struct {
	// Prompt 是给图像模型的提示词（英文为主，agent 负责把需求提炼成它）。
	Prompt string `json:"prompt" jsonschema:"English image prompt describing subject, composition, lighting and brand colors"`
	// Size 可选：档位（1K/2K/3K/4K）或精确 WxH；留空用服务端默认。
	Size string `json:"size,omitempty" jsonschema:"optional tier (1K/2K/3K/4K) or exact WxH like 1024x1024"`
	// Ratio 可选：档位尺寸下的宽高比（1:1 / 3:4 / 16:9 / 9:16 / 4:3 / 2:3 / 3:2 / 21:9）。
	Ratio string `json:"ratio,omitempty" jsonschema:"optional aspect ratio for tier sizes: 1:1, 3:4, 4:3, 16:9, 9:16, 2:3, 3:2, 21:9"`
	// ReferenceImage 可选：URL、data URI 或 "last"（上一张，走图生图）。
	ReferenceImage string `json:"reference_image,omitempty" jsonschema:"optional for image-to-image: an image URL, a data URI, or \"last\" for the previous image in this session"`
}

// MarketingImageGenerator 由 service 层实现（调图像 API）。
// service.MarketingService 天然满足它。
type MarketingImageGenerator interface {
	GenerateImage(ctx context.Context, in types.MarketingImageInput) (*types.MarketingImageResult, error)
	// ImageConfigured reports whether the image API is configured.
	ImageConfigured() bool
}

// MarketingImageTool 是 generate_marketing_image 的实现。
type MarketingImageTool struct {
	BaseTool
	generator MarketingImageGenerator
	last      *LastImageCache
	persister ToolArtifactPersister
}

// NewMarketingImageTool constructs the tool. generator 为 nil 时不注册
// （见 registerTools）：没配 MARKETING_IMAGE_BASE_URL 的部署看不到这个工具，
// 而不是看到一个调用必失败的工具。
func NewMarketingImageTool(generator MarketingImageGenerator) *MarketingImageTool {
	return &MarketingImageTool{
		BaseTool:  marketingImageTool,
		generator: generator,
		last:      NewLastImageCache(),
	}
}

// WithLastCache 共享「上一张」缓存。registerTools 每次运行都会重新注册工具，
// 若各用独立缓存，reference_image="last" 只在同一回合内有效——画布「继续改」
// 和下一回合的改图都会落空，所以由 service 层持有一份跨回合共享的缓存。
func (t *MarketingImageTool) WithLastCache(c *LastImageCache) *MarketingImageTool {
	if c != nil {
		t.last = c
	}
	return t
}

// WithArtifactPersister 注入图片产物持久化器（任务136/A68④）：
// 生图成功后将图片字节保存到 FileService 并写入 message_artifacts 表；
// 进程重启导致内存 LastImageCache 未命中时，从本会话最近一条图片 artifact 回退读取。
func (t *MarketingImageTool) WithArtifactPersister(p ToolArtifactPersister) *MarketingImageTool {
	if p != nil {
		t.persister = p
	}
	return t
}

// referenceLast 是「上一张」的魔法值：Skill 与画布「继续改」都靠它走图生图。
const referenceLast = "last"

// LastImageCache 记住每个会话最近一次生成的图（data URI），
// 供 reference_image="last" 引用。配置 Redis 时自动同步至共享缓存（TTL 2h，单条 ≤8 MiB），
// 多副本与滚动发布下跨 Pod 仍可命中；无 Redis 时自动退化为有界进程内存缓存。
type LastImageCache struct {
	mu       sync.Mutex
	bySess   map[string]lastImageEntry
	order    []string // FIFO 淘汰，防止长驻进程会话数无界
	maxEntry int
	redis    *redis.Client
}

type lastImageEntry struct {
	dataURI string
	size    string
}

type lastImageRedisPayload struct {
	DataURI string `json:"data_uri"`
	Size    string `json:"size,omitempty"`
}

const (
	lastImageCacheMaxSessions   = 512
	lastImageCacheRedisPrefix   = "weknora:marketing:last_image:item:"
	lastImageCacheRedisTTL      = 2 * time.Hour
	lastImageCacheMaxRedisBytes = 8 * 1024 * 1024

	// lastImageCacheRedisSeenKey counts how many session keys this cache has put
	// into the shared Redis. Without it a per-session TTL was the only bound: every
	// session that ever generated an image parked up to 8 MiB for two hours, so a
	// 200 MB Helm Redis filled after roughly 50–130 sessions and then
	// --maxmemory-policy noeviction rejected every write, taking the Asynq queue,
	// SSE stream manager, distributed locks and rate limiters down with it (B-2).
	//
	// The cap mirrors the in-process bound (lastImageCacheMaxSessions), so the Redis
	// tier never holds more sessions than the memory tier would. Reaching it is not
	// a failure: the in-process cache and the message_artifacts fallback both still
	// serve reference_image="last"; a new session simply waits for an older key to
	// expire before it gets a Redis slot.
	lastImageCacheRedisSeenKey = "weknora:marketing:last_image:sessions"
)

// redisSetIfUnderCap writes key unless the shared session count has reached the
// cap, returning true when it wrote.
//
// The counter carries a TTL longer than the entry TTL, so a quiet deployment
// resets it instead of growing forever. Overcounting (entries expiring
// individually before the counter) only makes the cap more conservative, which is
// the safe direction for a noeviction datastore.
func redisSetIfUnderCap(ctx context.Context, rdb *redis.Client, key string, payload []byte, ttl time.Duration) bool {
	if rdb == nil {
		return false
	}
	// Admission check first: when already at the cap, skip without incrementing, so
	// a full cache does not keep inflating the counter.
	if n, err := rdb.Get(ctx, lastImageCacheRedisSeenKey).Int(); err == nil && n >= lastImageCacheMaxSessions {
		return false
	}
	if err := rdb.Set(ctx, key, payload, ttl).Err(); err != nil {
		return false
	}
	pipe := rdb.Pipeline()
	pipe.Incr(ctx, lastImageCacheRedisSeenKey)
	pipe.Expire(ctx, lastImageCacheRedisSeenKey, lastImageCacheRedisTTL*2)
	_, _ = pipe.Exec(ctx)
	return true
}

// NewLastImageCache 构造跨回合共享的「上一张」缓存（service 层持有）。
func NewLastImageCache() *LastImageCache {
	return &LastImageCache{bySess: make(map[string]lastImageEntry), maxEntry: lastImageCacheMaxSessions}
}

// SetRedisClient attaches an optional Redis client for multi-replica shared caching.
func (c *LastImageCache) SetRedisClient(rdb *redis.Client) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.redis = rdb
	c.mu.Unlock()
}

func (c *LastImageCache) put(sessionID, dataURI, size string) {
	// sessionID 允许为空（无执行上下文的调用共享一个桶）：工具只经引擎调用，
	// 引擎总会带 meta；这里只是不因缺上下文而丢掉「上一张」。
	if c == nil || dataURI == "" {
		return
	}
	c.mu.Lock()
	if _, exists := c.bySess[sessionID]; !exists && len(c.order) >= c.maxEntry {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.bySess, oldest)
	}
	if _, exists := c.bySess[sessionID]; !exists {
		c.order = append(c.order, sessionID)
	}
	c.bySess[sessionID] = lastImageEntry{dataURI: dataURI, size: size}
	rdb := c.redis
	c.mu.Unlock()

	if rdb != nil && sessionID != "" && len(dataURI) <= lastImageCacheMaxRedisBytes {
		if raw, err := json.Marshal(lastImageRedisPayload{DataURI: dataURI, Size: size}); err == nil {
			rctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			redisSetIfUnderCap(rctx, rdb, lastImageCacheRedisPrefix+sessionID, raw, lastImageCacheRedisTTL)
			cancel()
		}
	}
}

func (c *LastImageCache) get(sessionID string) (lastImageEntry, bool) {
	if c == nil {
		return lastImageEntry{}, false
	}
	c.mu.Lock()
	entry, ok := c.bySess[sessionID]
	rdb := c.redis
	c.mu.Unlock()
	if ok {
		return entry, true
	}
	if rdb == nil || sessionID == "" {
		return lastImageEntry{}, false
	}
	rctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	raw, err := rdb.Get(rctx, lastImageCacheRedisPrefix+sessionID).Bytes()
	cancel()
	if err != nil {
		return lastImageEntry{}, false
	}
	var payload lastImageRedisPayload
	if json.Unmarshal(raw, &payload) != nil || payload.DataURI == "" {
		return lastImageEntry{}, false
	}
	fetched := lastImageEntry{dataURI: payload.DataURI, size: payload.Size}
	c.mu.Lock()
	if _, exists := c.bySess[sessionID]; !exists {
		if len(c.order) >= c.maxEntry {
			oldest := c.order[0]
			c.order = c.order[1:]
			delete(c.bySess, oldest)
		}
		c.order = append(c.order, sessionID)
		c.bySess[sessionID] = fetched
	}
	c.mu.Unlock()
	return fetched, true
}

// Put stores the most recent generated image for sessionID.
func (c *LastImageCache) Put(sessionID, dataURI, size string) {
	c.put(sessionID, dataURI, size)
}

// Has reports whether a cached last image currently exists for sessionID.
func (c *LastImageCache) Has(sessionID string) bool {
	_, ok := c.get(sessionID)
	return ok
}

// Delete removes the cached last image for sessionID so deleting an image
// artifact from the library or message drawer cannot leave a stale in-memory
// or Redis copy reachable via reference_image="last".
func (c *LastImageCache) Delete(sessionID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	rdb := c.redis
	if _, exists := c.bySess[sessionID]; exists {
		delete(c.bySess, sessionID)
		for i, id := range c.order {
			if id == sessionID {
				c.order = append(c.order[:i], c.order[i+1:]...)
				break
			}
		}
	}
	c.mu.Unlock()
	if rdb != nil && sessionID != "" {
		rctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		_ = rdb.Del(rctx, lastImageCacheRedisPrefix+sessionID).Err()
		cancel()
	}
}

// Execute 出一张图；结果 Data 里带 image_data_uri（前端卡片 + 画布推送用），
// Images 里放同一张（vision 模型可自检）。
func (t *MarketingImageTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if t.generator == nil {
		return &types.ToolResult{Success: false, Error: "marketing image generation is not configured"}, nil
	}
	var in MarketingImageToolInput
	if err := json.Unmarshal(args, &in); err != nil {
		return &types.ToolResult{Success: false, Error: "invalid arguments: " + err.Error()}, nil
	}
	if strings.TrimSpace(in.Prompt) == "" {
		return &types.ToolResult{Success: false, Error: "prompt is required"}, nil
	}
	meta, _ := ToolExecFromContext(ctx)
	sessionID := ""
	assistantMessageID := ""
	if meta != nil {
		sessionID = meta.SessionID
		assistantMessageID = meta.AssistantMessageID
	}

	svcIn := types.MarketingImageInput{
		Prompt: in.Prompt, Size: in.Size, Ratio: in.Ratio,
	}
	reference := strings.TrimSpace(in.ReferenceImage)
	switch {
	case reference == "":
		// 纯文生图。
	case strings.EqualFold(reference, referenceLast):
		entry, ok := t.last.get(sessionID)
		if !ok && t.persister != nil && sessionID != "" {
			if dataURI, size, loadErr := t.persister.LoadLastSessionImage(ctx, sessionID); loadErr == nil && dataURI != "" {
				t.last.put(sessionID, dataURI, size)
				entry = lastImageEntry{dataURI: dataURI, size: size}
				ok = true
			}
		}
		if !ok {
			return &types.ToolResult{
				Success: false,
				Error: "no previous image in this session to modify; " +
					"generate one first (without reference_image), then retry with reference_image=\"last\"",
			}, nil
		}
		svcIn.ReferenceImages = []string{entry.dataURI}
	default:
		svcIn.ReferenceImages = []string{reference}
	}

	res, err := t.generator.GenerateImage(ctx, svcIn)
	if err != nil {
		// 失败原因（未配置/超时/上游 HTTP 状态）对模型有用，可以调整后重试。
		return &types.ToolResult{Success: false, Error: err.Error()}, nil
	}
	mediaType := res.MediaType
	if mediaType == "" || mediaType == "application/octet-stream" {
		mediaType = "image/png"
	}
	dataURI := "data:" + mediaType + ";base64," + res.ImageBase64
	t.last.put(sessionID, dataURI, res.Size)

	rawBytes := decodeBase64ImageBytes(res.ImageBase64)
	byteLen := len(rawBytes)
	if byteLen == 0 {
		byteLen = len(res.ImageBase64) * 3 / 4
	}

	data := map[string]interface{}{
		"display_type":    "marketing_image",
		"image_data_uri":  dataURI,
		"size":            res.Size,
		"model":           res.Model,
		"media_type":      mediaType,
		"bytes":           byteLen,
		"reference_count": len(svcIn.ReferenceImages),
	}
	if res.Ratio != "" {
		data["ratio"] = res.Ratio
	}
	if res.RevisedPrompt != "" {
		data["revised_prompt"] = res.RevisedPrompt
	}
	if sessionID != "" {
		data["session_id"] = sessionID
	}
	if assistantMessageID != "" {
		data["message_id"] = assistantMessageID
	}

	if t.persister != nil && len(rawBytes) > 0 {
		ext := extFromMediaType(mediaType)
		shortID := strings.Split(uuid.NewString(), "-")[0]
		fileName := fmt.Sprintf("marketing_image_%s_%s%s", time.Now().UTC().Format("20060102_150405"), shortID, ext)
		sourcePath := ToolArtifactSourcePrefix + "generate_marketing_image/" + fileName
		art, persistErr := t.persister.PersistArtifact(ctx, ToolArtifactPersistInput{
			SessionID:          sessionID,
			AssistantMessageID: assistantMessageID,
			FileName:           fileName,
			FileType:           ext,
			SourcePath:         sourcePath,
			Data:               rawBytes,
		})
		if persistErr != nil {
			logger.Warnf(ctx, "[MarketingImageTool] persist image artifact failed: session=%s err=%v", sessionID, persistErr)
		} else if art != nil {
			data["image_url"] = art.URL
			data["artifact_file_name"] = art.FileName
			data["artifact_source_path"] = art.SourcePath
			data["tool_artifact"] = art
		}
	}

	return &types.ToolResult{
		Success: true,
		Output:  formatMarketingImageOutput(res, len(svcIn.ReferenceImages)),
		Data:    data,
		Images:  []string{dataURI},
	}, nil
}

// formatMarketingImageOutput 组装给模型读的结果文本。
// 关键约定：图已经在对话里展示并推入画布，模型不要试图再复述 base64；
// 要改图时用 reference_image="last"。
func formatMarketingImageOutput(res *types.MarketingImageResult, referenceCount int) string {
	var b strings.Builder
	if referenceCount > 0 {
		fmt.Fprintf(&b, "Image generated (image-to-image, %d reference image(s)).\n", referenceCount)
	} else {
		b.WriteString("Image generated (text-to-image).\n")
	}
	fmt.Fprintf(&b, "model: %s\nsize: %s", res.Model, res.Size)
	if res.Ratio != "" {
		fmt.Fprintf(&b, "\nratio: %s", res.Ratio)
	}
	b.WriteString("\nThe image is displayed to the user in this conversation and pushed to the right-side canvas as a new version.")
	b.WriteString("\nIf the user wants it changed (colors, background, text, composition), call this tool again with reference_image=\"last\" — that edits THIS image instead of drawing an unrelated new one.")
	if res.RevisedPrompt != "" {
		fmt.Fprintf(&b, "\nProvider revised prompt: %s", res.RevisedPrompt)
	}
	return b.String()
}

func decodeBase64ImageBytes(raw string) []byte {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if idx := strings.Index(trimmed, ";base64,"); idx >= 0 {
		trimmed = trimmed[idx+len(";base64,"):]
	}
	if b, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
		return b
	}
	if b, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil {
		return b
	}
	return nil
}
