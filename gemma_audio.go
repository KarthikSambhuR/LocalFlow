package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func directSpeechModel(name string) bool {
	return isGemmaAudioSTTModel(name) || IsIndicTranscribeActive(name)
}

func dictationPrompt(cfg Config, conformer bool, words []string, raw string) string {
	mappings, _ := GetTransliterations()
	sarvam := cfg.LLMActiveModel == "sarvam-1-Q4_K_M.gguf"
	convert := conformer && cfg.ManglishEnabled && !sarvam
	onlyMalayalam := conformer && !convert && (sarvam || strings.Contains(strings.ToLower(cfg.LLMActiveModel), "gemma"))
	if isGemmaAudioSTTModel(cfg.ActiveModel) {
		convert = cfg.GemmaAudioManglish && containsMalayalam(raw)
		onlyMalayalam = !convert && strings.EqualFold(cfg.GemmaAudioLanguage, "Malayalam") && containsMalayalam(raw)
	}
	return getSystemPrompt(cfg.LLMRefinementMode, cfg.LLMTone, words, mappings, convert, onlyMalayalam, cfg.ManglishExample1, cfg.ManglishExample2, cfg.ManglishExample3, cfg.ManglishExample4, cfg.ManglishExample5, raw)
}

func (a *App) transcribeAudioWithGemma(samples []float32) (string, error) {
	port := a.waitForLLMServerPort(60 * time.Second)
	if port == 0 {
		return "", fmt.Errorf("Gemma audio server unavailable")
	}
	a.mutex.Lock()
	ctx := a.activeAppCtx
	a.mutex.Unlock()
	words, _ := GetDictionaryWords()
	return gemmaAudio(samples, loadConfig(), port, ctx, words)
}

func gemmaAudio(samples []float32, cfg Config, port int, ctx AppContextInfo, personal []string) (string, error) {
	if port <= 0 {
		return "", fmt.Errorf("no Gemma audio server")
	}
	prompt := buildGemmaAudioChunkPrompt(cfg)
	if cfg.AppContextEnabled && ctx.Category != "" && ctx.Category != "general" {
		prompt += " Vocabulary domain: " + ctx.Category + "."
	}
	if terms := BuildWhisperInitialPrompt(recognitionWords(cfg, ctx, personal), 16); terms != "" {
		prompt += " Spelling references only if heard: " + terms + "."
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port)
	var parts []string
	for len(samples) > 0 {
		n := speechChunkLength(samples, 25*16000)
		part, err := requestGemmaAudio(url, samples[:n], prompt)
		if err != nil {
			return "", fmt.Errorf("Gemma audio segment %d: %w", len(parts)+1, err)
		}
		if part != "" {
			parts = append(parts, part)
		}
		samples = samples[n:]
	}
	return strings.Join(parts, " "), nil
}

func requestGemmaAudio(url string, samples []float32, prompt string) (string, error) {
	peak := float32(0)
	for _, v := range samples {
		peak = max(peak, v, -v)
	}
	if peak < 0.0001 {
		return "", nil
	}
	data, err := encodeAudioToBase64Wav(samples)
	if err != nil {
		return "", err
	}
	req := LLMMultimodalRequest{
		Model: "local-model", Temperature: 0, MaxTokens: 1024,
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
		Messages: []LLMMultimodalMessage{{Role: "user", Content: []LLMContentItem{
			{Type: "text", Text: prompt},
			{Type: "input_audio", InputAudio: &LLMInputAudioContent{Data: data, Format: "wav"}},
		}}},
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	resp, err := gemmaAudioHTTPClient.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("audio request failed: %s", resp.Status)
	}
	var out LLMResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 || out.Choices[0].FinishReason == "length" {
		return "", fmt.Errorf("empty or truncated audio response")
	}
	text := cleanSoundTags(cleanLLMRefinement(out.Choices[0].Message.Content))
	switch strings.ToLower(text) {
	case "[silence]", "(silence)", "[blank_audio]", "(blank audio)":
		return "", nil
	}
	return text, nil
}
