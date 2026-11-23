package metering

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/models/vlm"
	"github.com/Tencent/WeKnora/internal/types"
)

// VLM 包装一个 VLM，把每次看图理解上报为 vlm_vision。
//
// 计费口径：图片理解按张计费，unit_count 记图片张数；prompt 长度按估算
// token 记输入侧，以便同一渠道的「看图 vs 纯文本」成本可区分。
type VLM struct {
	vlm.VLM
	emitter *Emitter
}

// WrapVLM 给 vlm 套上计量。emitter 为 nil 时原样返回。
func WrapVLM(v vlm.VLM, emitter *Emitter) vlm.VLM {
	if v == nil || emitter == nil {
		return v
	}
	return &VLM{VLM: v, emitter: emitter}
}

func (w *VLM) Predict(ctx context.Context, imgBytes [][]byte, prompt string) (string, error) {
	return w.PredictWithOptions(ctx, imgBytes, prompt, nil)
}

func (w *VLM) PredictWithOptions(
	ctx context.Context, imgBytes [][]byte, prompt string, opts *vlm.PredictOptions,
) (string, error) {
	started := time.Now()
	out, err := w.VLM.PredictWithOptions(ctx, imgBytes, prompt, opts)
	usage := approxTokens([]string{prompt})
	if types.SceneFromContext(ctx) == "" {
		ctx = types.WithUsageScene(ctx, types.SceneVLMVision)
	}
	w.emitter.Emit(ctx, time.Since(started), usage, int64(len(imgBytes)), err)
	return out, err
}
