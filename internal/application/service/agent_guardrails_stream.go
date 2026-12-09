package service

import (
	"unicode"

	"github.com/Tencent/WeKnora/internal/agent"
)

const (
	// DefaultStreamGuardHoldbackRunes is the trailing rune window retained across
	// SSE chunks so sensitive sequences (11-digit phone, 18-char ID card, API keys,
	// credentialed URLs) split across token boundaries are masked before emission.
	DefaultStreamGuardHoldbackRunes = 32
	// maxStreamGuardLookbackRunes bounds backward token-boundary scanning so a
	// pathological unbroken ASCII blob never buffers unbounded memory.
	maxStreamGuardLookbackRunes = 256
)

// StreamingOutputSanitizer buffers a trailing []rune window across streaming
// text or tool-argument deltas and applies agent.MaskSensitiveOutputForLocale
// only on complete, rune-aligned prefixes. All slicing uses []rune indices
// (never raw byte offsets) so multi-byte UTF-8 CJK characters and emoji never
// emit \uFFFD.
type StreamingOutputSanitizer struct {
	enabled       bool
	holdbackRunes int
	buf           string
	locale        string // "" → Chinese placeholders (backward compat)
}

// NewStreamingOutputSanitizer constructs a rune-safe sliding-window sanitizer
// with Chinese placeholders (backward compatible).
func NewStreamingOutputSanitizer(enabled bool) *StreamingOutputSanitizer {
	return NewStreamingOutputSanitizerForLocale(enabled, "")
}

// NewStreamingOutputSanitizerForLocale constructs a sanitizer whose
// MaskSensitiveOutputForLocale calls use the given locale. Empty or zh*
// locales produce Chinese "[已脱敏:<kind>]" placeholders; everything else
// produces English "[REDACTED:<kind>]".
func NewStreamingOutputSanitizerForLocale(enabled bool, locale string) *StreamingOutputSanitizer {
	return &StreamingOutputSanitizer{
		enabled:       enabled,
		holdbackRunes: DefaultStreamGuardHoldbackRunes,
		locale:        locale,
	}
}

// NewStreamingOutputSanitizerWithWindow constructs a sanitizer with a custom rune window.
func NewStreamingOutputSanitizerWithWindow(enabled bool, holdbackRunes int) *StreamingOutputSanitizer {
	if holdbackRunes <= 0 {
		holdbackRunes = DefaultStreamGuardHoldbackRunes
	}
	return &StreamingOutputSanitizer{
		enabled:       enabled,
		holdbackRunes: holdbackRunes,
	}
}

// Push appends delta to the internal buffer and returns the sanitized prefix
// that is safely outside the trailing rune holdback window.
func (s *StreamingOutputSanitizer) Push(delta string) string {
	if s == nil || !s.enabled {
		return delta
	}
	if delta == "" {
		return ""
	}
	s.buf += delta
	runes := []rune(s.buf)
	if len(runes) <= s.holdbackRunes {
		return ""
	}

	cut := len(runes) - s.holdbackRunes
	maxHoldback := s.holdbackRunes + maxStreamGuardLookbackRunes
	for cut > 0 && len(runes)-cut < maxHoldback && isSensitiveTokenRune(runes[cut-1]) {
		cut--
	}
	if cut <= 0 {
		return ""
	}

	safePrefix := string(runes[:cut])
	s.buf = string(runes[cut:])
	return agent.MaskSensitiveOutputForLocale(safePrefix, s.locale)
}

// Flush masks and returns all remaining buffered text at stream termination.
func (s *StreamingOutputSanitizer) Flush() string {
	if s == nil || s.buf == "" {
		return ""
	}
	rem := s.buf
	s.buf = ""
	if !s.enabled {
		return rem
	}
	return agent.MaskSensitiveOutputForLocale(rem, s.locale)
}

// Reset discards any buffered content without emitting it (e.g. retracted preamble).
func (s *StreamingOutputSanitizer) Reset() {
	if s != nil {
		s.buf = ""
	}
}

// isSensitiveTokenRune reports whether r can be part of an in-progress sensitive
// token (ID card, phone number, sk-/AKIA/ghp_ secret key, or scheme://user:pass@host).
// Non-ASCII characters (including all CJK characters), whitespace, quotes, and JSON
// structural delimiters terminate tokens and serve as safe []rune split boundaries.
func isSensitiveTokenRune(r rune) bool {
	if r >= 0x80 || unicode.IsSpace(r) {
		return false
	}
	switch r {
	case '"', '\'', '<', '>', '{', '}', '[', ']', ',', ';', '(', ')':
		return false
	default:
		return true
	}
}
