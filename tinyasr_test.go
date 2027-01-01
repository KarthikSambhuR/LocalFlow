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

func TestTinyASRCodeMixInitAndLoanwordPolicy(t *testing.T) {
	if err := initTinyASRDLL(); err != nil {
		t.Fatalf("initTinyASRDLL failed: %v", err)
	}
	if !initTinyASRCodeMix() {
		t.Fatalf("expected initTinyASRCodeMix() to succeed with embedded M1 head and M2 lexicon")
	}
	setTinyASRCodeMixEnabled(true)
	if r := getTinyASRCodeMixLastRoute(); r != -1 {
		t.Errorf("expected initial last_route -1 after enabling, got %d", r)
	}
	setTinyASRCodeMixEnabled(false)

	// Verify Method 5 loanword policy preserves punctuation and timestamps
	words := []TimedWord{
		{Text: "ഒരു", Start: 0.0, End: 0.3},
		{Text: "വീഡിയോ", Start: 0.3, End: 0.8},
		{Text: "ചെയ്തു.", Start: 0.8, End: 1.2},
	}
	gotText, gotWords := applyTinyASRLoanwordPolicy("ഒരു വീഡിയോ ചെയ്തു.", words)
	if gotText != "ഒരു video ചെയ്തു." {
		t.Errorf("loanword policy text = %q, want %q", gotText, "ഒരു video ചെയ്തു.")
	}
	if len(gotWords) != 3 || gotWords[1].Text != "video" {
		t.Errorf("loanword policy words = %+v", gotWords)
	}
}

func TestTinyASRCodeMixLiveE2E(t *testing.T) {
	mixWav := os.Getenv("TINYASR_CODEMIX_WAV")
	dataDir := os.Getenv("TINYASR_CODEMIX_DATA")
	if mixWav == "" || dataDir == "" {
		t.Skip("set TINYASR_CODEMIX_WAV and TINYASR_CODEMIX_DATA to run live M1+M2 code-mix E2E")
	}
	samples, err := readPCM16WAVToFloat32(mixWav)
	if err != nil {
		t.Fatalf("read wav: %v", err)
	}
	cfg := Config{
		DataFolder:      dataDir,
		ActiveModel:     "tinyasr",
		TinyASRLanguage: "ml",
		ManglishEnabled: true,
	}
	text, lang, words, err := TranscribeTinyASRWithTimestamps(samples, cfg, nil)
	if err != nil {
		t.Fatalf("TranscribeTinyASRWithTimestamps failed: %v", err)
	}
	defer FreeTinyASRSessions()
	cp := BuildConfidenceProfile(words)
	t.Logf("lang=%q words=%d meanConf=%.3f minConf=%.3f text=%q", lang, len(words), cp.MeanConf, cp.MinConf, text)
	if text == "" {
		t.Fatal("empty transcript")
	}
	if !cp.HasConfidence || cp.MeanConf <= 0 || cp.MeanConf > 1.0 {
		t.Errorf("expected calibrated word confidence in (0, 1], got has=%v mean=%.3f", cp.HasConfidence, cp.MeanConf)
	}
}

func TestEffectiveTinyASRSpokenLanguages(t *testing.T) {
	// Empty defaults to ["en", "ml"]
	got := effectiveTinyASRSpokenLanguages(Config{})
	if len(got) != 2 || got[0] != "en" || got[1] != "ml" {
		t.Fatalf("default spoken languages = %v, want [en ml]", got)
	}
	// Normalizes, deduplicates, and ignores "auto"
	got = effectiveTinyASRSpokenLanguages(Config{
		TinyASRSpokenLanguages: []string{"auto", "en", "ML", "en", "zh-CN"},
	})
	if len(got) != 3 || got[0] != "en" || got[1] != "ml" || got[2] != "zh-Hans" {
		t.Fatalf("normalized spoken languages = %v, want [en ml zh-Hans]", got)
	}

	// Verify multi-pack detection & TinyASRFilesForLanguages includes all selected packs
	if hasMultipleNonEnglishPacks([]string{"en", "ml"}) {
		t.Errorf("en+ml should be single non-English pack")
	}
	if !hasMultipleNonEnglishPacks([]string{"en", "ml", "hi"}) {
		t.Errorf("en+ml+hi should trigger multi-pack clause routing")
	}
	files := TinyASRFilesForLanguages([]string{"en", "ml", "hi", "es"})
	// 3 runtime files + 4 distinct packs (en-ru-uk, ta-te-kn-ml, hi-mr-ur, en-es-it-pt) = 7
	if len(files) != 7 {
		t.Fatalf("expected 7 files for [en ml hi es], got %d: %+v", len(files), files)
	}
}

func TestSplitSpeechClauses(t *testing.T) {
	// 2.0s speech + 0.5s silence + 2.0s speech = 4.5s -> should split into 2 clauses
	sr := 16000
	buf := make([]float32, sr*9/2)
	for i := 0; i < sr*2; i++ {
		buf[i] = float32(0.2 * math.Sin(2*math.Pi*300*float64(i)/float64(sr)))
	}
	for i := sr * 5 / 2; i < len(buf); i++ {
		buf[i] = float32(0.2 * math.Sin(2*math.Pi*300*float64(i)/float64(sr)))
	}
	clauses := splitSpeechClauses(buf, sr)
	if len(clauses) != 2 {
		t.Fatalf("expected 2 speech clauses, got %d: %+v", len(clauses), clauses)
	}
}
