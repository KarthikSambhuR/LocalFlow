package main

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeSynthAudio(seconds int) []float32 {
	n := seconds * 16000
	buf := make([]float32, n)
	for i := 0; i < n; i++ {
		buf[i] = float32(0.35 * math.Sin(2*math.Pi*440*float64(i)/16000.0))
	}
	return buf
}

func makeSampleDict(n int) []string {
	base := []string{
		"LocalFlow", "Karthik", "Sambhu", "Kubernetes", "PostgreSQL", "TypeScript",
		"WebView2", "ONNXRuntime", "DirectML", "Vulkan", "LlamaServer", "Parakeet",
		"IndicConformer", "FastAPI", "GraphQL", "TailwindCSS", "NextJS", "PyTorch",
		"TensorFlow", "Supabase", "Cloudflare", "Anthropic", "DeepMind", "WhisperCPP",
		"SentencePiece", "SQLite", "Malayalam", "Manglish", "WebSocket", "WASAPI",
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if i < len(base) {
			out = append(out, base[i])
		} else {
			out = append(out, fmt.Sprintf("CustomTerm%dAlpha", i))
		}
	}
	return out
}

const benchTranscript = "Hey Karthik we should deploy Local flow on Kubernetis using Postgress and Type script with Web view 2 and Direct ML for Vulkan acceleration. Also check https://github.com/KarthikSambhuR/LocalFlow and update --flash-attn before running llama server on port 49152 for the Indic conformer and Parakeet benchmarks today."

func BenchmarkSaveMeetingWav_10s(b *testing.B) {
	samples := makeSynthAudio(10)
	tmpDir := b.TempDir()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		path := filepath.Join(tmpDir, fmt.Sprintf("meet_%d.wav", i))
		f, err := os.Create(path)
		if err != nil {
			b.Fatal(err)
		}
		writeWavHeader(f, len(samples), 16000, 1)
		for _, s := range samples {
			v := int16(s * 32767.0)
			_, _ = f.Write([]byte{byte(v), byte(v >> 8)})
		}
		_ = f.Close()
		_ = os.Remove(path)
	}
}

func BenchmarkSaveMeetingWavFunc_10s(b *testing.B) {
	samples := makeSynthAudio(10)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		name, err := saveMeetingWav(fmt.Sprintf("bench_meet_%d", i), samples)
		if err != nil {
			b.Fatal(err)
		}
		if name != "" {
			cfg := loadConfig()
			_ = os.Remove(filepath.Join(getDataDir(cfg), "meetings", name))
		}
	}
}

func BenchmarkEncodeAudioToBase64Wav_25s(b *testing.B) {
	samples := makeSynthAudio(25)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := encodeAudioToBase64Wav(samples); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkApplyPhoneticDictionary(b *testing.B) {
	dict := makeSampleDict(150)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyPhoneticDictionary(benchTranscript, dict)
	}
}

func BenchmarkApplyExactDictionaryPolish(b *testing.B) {
	dict := makeSampleDict(150)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyExactDictionaryPolish(benchTranscript, dict)
	}
}

func BenchmarkFormatDictionaryLLMInstruction(b *testing.B) {
	dict := makeSampleDict(150)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = FormatDictionaryLLMInstruction(benchTranscript, dict)
	}
}

func BenchmarkDomainMatches(b *testing.B) {
	ctx := AppContextInfo{Category: "dev", ProcessName: "code.exe", WindowTitle: "app.go - LocalFlow - Visual Studio Code"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = domainMatches(benchTranscript, ctx)
	}
}

func BenchmarkConformerPreprocess_10s(b *testing.B) {
	samples := makeSynthAudio(10)
	_, sparseFB, hann := getConformerDSP()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = preprocessFeaturesSparse(samples, sparseFB, hann)
	}
}

func BenchmarkExtractIndicMelFeatures_10s(b *testing.B) {
	samples := makeSynthAudio(10)
	sparseFB := buildSparseMelFB(createSlaneyMelFilterbank(128, 512, 16000.0))
	hann := createIndicHannWindow(400)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = extractIndicMelFeaturesSparse(samples, sparseFB, hann)
	}
}

func BenchmarkCleanSoundTags(b *testing.B) {
	s := "[MUSIC] Hello   world (laughter)   this is   a test [BLANK_AUDIO]   with   extra spaces."
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cleanSoundTags(s)
	}
}

func BenchmarkLoadConfig(b *testing.B) {
	_ = loadConfig()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = loadConfig()
	}
}

func BenchmarkSQLiteMeetingDetail(b *testing.B) {
	tmpDir := b.TempDir()
	origDB := db
	origPath := dbPath
	defer func() {
		if db != nil {
			_ = db.Close()
		}
		db = origDB
		dbPath = origPath
	}()

	testDB, err := sql.Open("sqlite", filepath.Join(tmpDir, "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	db = testDB
	db.SetMaxOpenConns(1)
	for _, stmt := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		`CREATE TABLE meetings (id TEXT PRIMARY KEY, title TEXT NOT NULL, created_at DATETIME NOT NULL, duration_seconds INTEGER DEFAULT 0, audio_path TEXT, summary_markdown TEXT, short_summary TEXT, full_transcript TEXT);`,
		`CREATE TABLE meeting_segments (id INTEGER PRIMARY KEY AUTOINCREMENT, meeting_id TEXT NOT NULL, speaker TEXT NOT NULL, start_ms INTEGER DEFAULT 0, end_ms INTEGER DEFAULT 0, text TEXT NOT NULL, language TEXT DEFAULT 'en');`,
		`CREATE INDEX IF NOT EXISTS idx_meeting_segments_meeting_start ON meeting_segments(meeting_id, start_ms ASC);`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			b.Fatal(err)
		}
	}

	tx, _ := db.Begin()
	now := time.Now().UTC()
	for m := 0; m < 50; m++ {
		mid := fmt.Sprintf("meet_%03d", m)
		_, _ = tx.Exec(`INSERT INTO meetings VALUES (?, ?, ?, ?, '', ?, ?, ?)`, mid, "Meeting "+mid, now.Add(-time.Duration(m)*time.Hour).Format(time.RFC3339), 1800, "Summary text...", "Short", "Full transcript...")
		for s := 0; s < 200; s++ {
			_, _ = tx.Exec(`INSERT INTO meeting_segments (meeting_id, speaker, start_ms, end_ms, text, language) VALUES (?, 'You', ?, ?, 'Sample dialogue segment text here.', 'en')`, mid, s*5000, s*5000+4000)
		}
	}
	_ = tx.Commit()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := GetMeetingDetail("meet_025"); err != nil {
			b.Fatal(err)
		}
	}
}
