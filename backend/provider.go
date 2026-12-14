package main

// Arsitektur provider AI: interface kecil supaya provider asli
// (OpenAI-compatible dsb.) bisa dicolok lewat env AI_PROVIDER nanti.
// Default "mock": jawaban demo yang jujur menyebut mode demo.

import (
	"context"
	"fmt"
	"math"
	"strings"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type aiProvider interface {
	Complete(ctx context.Context, model string, messages []chatMessage) (content string, promptTokens, completionTokens int, err error)
}

// approxTokens: perkiraan deterministik. Ambil yang terbesar dari
// ~1.3 token/kata dan ~1 token/4 rune — teks tanpa spasi (CJK,
// kode, base64) tidak boleh lolos hampir gratis dari kuota.
func approxTokens(text string) int {
	words := len(strings.Fields(text))
	byWords := int(math.Ceil(float64(words) * 1.3))
	byRunes := int(math.Ceil(float64(len([]rune(text))) / 4))
	if byRunes > byWords {
		return byRunes
	}
	if byWords == 0 {
		return 1
	}
	return byWords
}

type mockProvider struct{}

func (mockProvider) Complete(_ context.Context, model string, messages []chatMessage) (string, int, int, error) {
	promptTokens := 0
	lastUser := ""
	for _, m := range messages {
		promptTokens += approxTokens(m.Content)
		if m.Role == "user" {
			lastUser = m.Content
		}
	}
	summary := strings.Join(strings.Fields(lastUser), " ")
	if len([]rune(summary)) > 200 {
		summary = string([]rune(summary)[:200]) + "…"
	}
	content := fmt.Sprintf(
		"[mode demo] Halo! Ini jawaban demo dari model %s (provider mock, bukan AI asli). "+
			"Kamu tadi bilang: \"%s\". Di versi produksi, jawaban ini diganti provider AI sungguhan.",
		model, summary)
	return content, promptTokens, approxTokens(content), nil
}

func newProvider(name string) aiProvider {
	// Hanya mock yang tersedia; nama lain jatuh ke mock supaya demo
	// tidak diam-diam mengklaim memakai provider asli.
	_ = name
	return mockProvider{}
}
