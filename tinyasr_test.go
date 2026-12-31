package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTinyASRDLLAndLanguageMap(t *testing.T) {
	if err := initTinyASRDLL(); err != nil {
		t.Fatalf("initTinyASRDLL failed: %v", err)
	}
	ver, _, _ := procTinyASRVersion.Call()
	if uint32(ver) < 10 {
		t.Fatalf("unexpected tinyasr_version: got %d, want >= 10", uint32(ver))
	}

	// Verify normalization of all key aliases and variants
	cases := map[string]string{
		"":                 "auto",
		"auto":             "auto",
		"en":               "en",
		"zh":               "zh-Hans",
		"zh-CN":            "zh-Hans",
		"zh-TW":            "zh-Hant",
		"nb":               "no-Bokmål",
		"nn":               "no-Nynorsk",
		"uz":               "uz-Latn",
		"uz-Cyrl":          "uz-Cyrl",
		"ku":               "ku-Kurmanji",
		"ku-Sorani":        "ku-Sorani",
		"sr-Latn":          "sr_latn",
		"ml":               "ml",
		"hi":               "hi",
		"ja":               "ja",
		"ja-Hira":          "ja-Hira",
		"ja-Kana":          "ja-Kana",
		"yue":              "yue",
	}
	for in, want := range cases {
		if got := normalizeTinyASRLang(in); got != want {
			t.Errorf("normalizeTinyASRLang(%q) = %q, want %q", in, got, want)
		}
	}

	// Verify every candidate in tinyASRAllLIDCandidates has a valid pack mapping and display name
	for _, code := range strings.Split(tinyASRAllLIDCandidates, ",") {
		if _, ok := tinyASRLangToPack[code]; !ok {
			t.Errorf("LID candidate %q missing from tinyASRLangToPack", code)
		}
		if name := tinyASRLangDisplayName(code); name == "" {
			t.Errorf("LID candidate %q has empty display name", code)
		}
	}

	// Verify initial automatic download only bundles core runtime + English & Malayalam packs
	core := TinyASRCoreFiles()
	if len(core) != 5 {
		t.Fatalf("expected 5 core files (VAD, LID, TinyPar, EN, ML), got %d", len(core))
	}
	wantCore := map[string]bool{
		"silero_vad.onnx": true,
		"tinylid.bin":     true,
		"tinypar.tpar":    true,
		"en-ru-uk.tzf":    true,
		"ta-te-kn-ml.tzf": true,
	}
	for _, f := range core {
		if !wantCore[f.Filename] {
			t.Errorf("unexpected file in TinyASRCoreFiles(): %s", f.Filename)
		}
	}
}

func readPCM16WAVToFloat32(path string) ([]float32, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Find "data" chunk
	idx := -1
	for i := 12; i+8 <= len(data); i++ {
		if string(data[i:i+4]) == "data" {
			idx = i + 8
			break
		}
	}
	if idx < 0 {
		return nil, os.ErrInvalid
	}
	pcm := data[idx:]
	n := len(pcm) / 2
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		v := int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2]))
		out[i] = float32(v) / float32(math.MaxInt16)
	}
	return out, nil
}

func TestTinyASREndToEnd(t *testing.T) {
	wavPath := os.Getenv("TINYASR_E2E_WAV")
	if wavPath == "" {
		t.Skip("set TINYASR_E2E_WAV to a 16kHz mono PCM16 WAV file to run live TinyASR E2E inference")
	}

	modelDir := filepath.Join(t.TempDir(), "tinyasr")
	if err := os.MkdirAll(modelDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Use cached dir if provided to avoid re-downloading
	if cacheDir := os.Getenv("TINYASR_E2E_DIR"); cacheDir != "" {
		modelDir = cacheDir
		_ = os.MkdirAll(modelDir, 0755)
	}

	for _, f := range TinyASRCoreFiles() {
		dest := filepath.Join(modelDir, f.Filename)
		if !fileExists(dest) {
			t.Logf("Downloading %s...", f.Filename)
			if err := downloadGzippedFile(f.URL, dest, nil); err != nil {
				t.Fatalf("download %s failed: %v", f.Filename, err)
			}
		}
	}

	samples, err := readPCM16WAVToFloat32(wavPath)
	if err != nil {
		t.Fatalf("failed to read wav: %v", err)
	}

	// Point config DataFolder to parent of models/tinyasr
	dataDir := filepath.Dir(filepath.Dir(modelDir))
	cfg := Config{
		DataFolder:      dataDir,
		ActiveModel:     "tinyasr",
		TinyASRLanguage: "auto",
	}

	text, lang, err := TranscribeTinyASR(samples, cfg, []string{"LocalFlow", "Telegram"})
	if err != nil {
		t.Fatalf("TranscribeTinyASR failed: %v", err)
	}
	defer FreeTinyASRSessions()

	t.Logf("Detected language: %q", lang)
	t.Logf("Transcript: %q", text)
	if lang != "en" {
		t.Errorf("expected auto-detected language 'en', got %q", lang)
	}
	low := strings.ToLower(text)
	if !strings.Contains(low, "hello") || !strings.Contains(low, "telegram") {
		t.Errorf("unexpected transcript: %q", text)
	}
}
