package metering

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/types"
)

// ASR 包装一个 ASR，把每次语音转写上报为 asr_voice。
//
// 计费口径：语音按**分钟**计价（见 EstimateCostMicros 的 PerMinute），因此
// unit_count 记秒数——供应商回报了 duration 就用真实值，没回报时按音频字节
// 估算（16kHz 单声道 16bit ≈ 32KB/s，中文语音 MP3 约 16KB/s，取保守的 16KB/s）。
// 宁可略高估一点，也不要让语音成本在报表上凭空消失。
type ASR struct {
	asr.ASR
	emitter *Emitter
}

// WrapASR 给 asr 套上计量。emitter 为 nil 时原样返回。
func WrapASR(a asr.ASR, emitter *Emitter) asr.ASR {
	if a == nil || emitter == nil {
		return a
	}
	return &ASR{ASR: a, emitter: emitter}
}

// asrBytesPerSecond 是未回报时长时的估算码率（字节/秒）。
const asrBytesPerSecond = 16 * 1024

func (w *ASR) Transcribe(
	ctx context.Context, audioBytes []byte, fileName string,
) (*asr.TranscriptionResult, error) {
	started := time.Now()
	res, err := w.ASR.Transcribe(ctx, audioBytes, fileName)
	var seconds int64
	if res != nil && res.Duration > 0 {
		seconds = int64(res.Duration + 0.5)
	} else if len(audioBytes) > 0 {
		seconds = int64(len(audioBytes) / asrBytesPerSecond)
		if seconds == 0 {
			// 极短音频也记 1 秒：ASR 有起步成本，记 0 会让「有人用过语音」
			// 在报表上完全不出现。
			seconds = 1
		}
	}
	if types.SceneFromContext(ctx) == "" {
		ctx = types.WithUsageScene(ctx, types.SceneASRVoice)
	}
	w.emitter.Emit(ctx, time.Since(started), types.TokenUsage{}, seconds, err)
	return res, err
}
