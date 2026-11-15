package service

import (
	"context"
	"errors"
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
