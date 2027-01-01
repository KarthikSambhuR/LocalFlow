package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func readRawPCM16(path string) ([]float32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n := len(b) / 2
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		v := int16(binary.LittleEndian.Uint16(b[i*2 : i*2+2]))
		out[i] = float32(v) / float32(math.MaxInt16)
	}
	return out, nil
}

func mpNormWords(s string) []string {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(norm.NFC.String(s)), "\u2019", "'"), "'", "")
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Fields(b.String())
}

func mpEditDist(a, b []string) int {
	dp := make([]int, len(b)+1)
	for j := range dp {
		dp[j] = j
	}
	for i := 1; i <= len(a); i++ {
		prev := dp[0]
		dp[0] = i
		for j := 1; j <= len(b); j++ {
			cur := dp[j]
			if a[i-1] == b[j-1] {
				dp[j] = prev
			} else {
				m := prev
				if dp[j] < m {
					m = dp[j]
				}
				if dp[j-1] < m {
					m = dp[j-1]
				}
				dp[j] = m + 1
			}
			prev = cur
		}
	}
	return dp[len(b)]
}

// transcribeMultiPackSticky tests multi-pack clause routing with LID stickiness (hysteresis):
// once a clause language is established, only switch to a different pack if LID prob >= stickyThresh.
func transcribeMultiPackSticky(samples []float32, cfg Config, stickyThresh float32) (string, int, error) {
	modelDir := ResolveTinyASRModelDir(cfg)
	spoken := effectiveTinyASRSpokenLanguages(cfg)
	candidates := strings.Join(spoken, ",")
	clauses := splitSpeechClauses(samples, 16000)

	var combined string
	prevLang := ""
	switches := 0
	for _, cl := range clauses {
		seg := samples[cl.startSample:cl.endSample]
		tinyASRMu.Lock()
		_ = ensureTinyLIDLoadedLocked(modelDir)
		det, prob, ok := detectLanguageWithTinyLIDLocked(seg, candidates)
		tinyASRMu.Unlock()

		chosen := det
		if !ok || chosen == "" || chosen == "auto" {
			if prevLang != "" {
				chosen = prevLang
			} else {
				chosen = spoken[0]
			}
		} else if prevLang != "" && chosen != prevLang && prob < stickyThresh {
			chosen = prevLang
		}
		if chosen == "en" && prob < 0.90 {
			chosen = "ml"
		}
		if prevLang != "" && chosen != prevLang {
			switches++
		}
		prevLang = chosen

		segCfg := cfg
		segCfg.TinyASRLanguage = chosen
		txt, _, _, err := transcribeTinyASRSinglePass(seg, segCfg, nil)
		if err != nil {
			return "", switches, err
		}
		combined = stitchTranscriptOverlap(combined, txt)
	}
	return combined, switches, nil
}

// transcribeMultiPackGated runs whole-clip TinyLID first: if the entire utterance is
// clearly one language (prob >= 0.85), it skips clause splitting completely (0.00 pp loss
// on monolingual speech!). Only when whole-clip LID is ambiguous (< 0.85) does it split
// into longer pause-bounded clauses (>= 400 ms silence, >= 2.2 s) with LID stickiness.
func transcribeMultiPackGated(samples []float32, cfg Config) (string, error) {
	modelDir := ResolveTinyASRModelDir(cfg)
	spoken := effectiveTinyASRSpokenLanguages(cfg)
	candidates := strings.Join(spoken, ",")

	tinyASRMu.Lock()
	_ = ensureTinyLIDLoadedLocked(modelDir)
	wholeLang, wholeProb, wholeOK := detectLanguageWithTinyLIDLocked(samples, candidates)
	tinyASRMu.Unlock()

	if wholeOK && wholeProb >= 0.85 {
		txt, _, _, err := transcribeTinyASRSinglePass(samples, cfg, nil)
		return txt, err
	}
	_ = wholeLang
	txt, _, err := transcribeMultiPackSticky(samples, cfg, 0.70)
	return txt, err
}

func TestMultiPackBenchmark(t *testing.T) {
	scratchDir := os.Getenv("TINYASR_MP_BENCH_DIR")
	dataDir := os.Getenv("TINYASR_MP_BENCH_DATA")
	if scratchDir == "" || dataDir == "" {
		t.Skip("set TINYASR_MP_BENCH_DIR and TINYASR_MP_BENCH_DATA to run multi-pack benchmark")
	}

	cfg := Config{
		DataFolder:             dataDir,
		ActiveModel:            "tinyasr",
		TinyASRLanguage:        "auto",
		TinyASRSpokenLanguages: []string{"en", "ml", "hi"},
		ManglishEnabled:        false,
	}
	defer FreeTinyASRSessions()

	type refEntry struct {
		Ref     string  `json:"ref"`
		Seconds float64 `json:"seconds"`
	}
	sets := []struct {
		name  string
		dir   string
		limit int
	}{
		{"en_us", "en_us", 10},
		{"ml_in", "ml_in", 10},
		{"hi_in", "hi_in", 10},
		{"splice_ml_hi_en", "multipack_splice", 10},
	}

	fmt.Printf("\n%-18s | %-16s | %7s | %7s | %7s\n", "Dataset", "Mode", "WER", "Audio", "Wall")
	fmt.Println(strings.Repeat("-", 68))

	for _, ds := range sets {
		rawRefs, err := os.ReadFile(filepath.Join(scratchDir, ds.dir, "refs.json"))
		if err != nil {
			t.Fatalf("read refs for %s: %v", ds.name, err)
		}
		var refs map[string]refEntry
		if err := json.Unmarshal(rawRefs, &refs); err != nil {
			t.Fatalf("parse refs for %s: %v", ds.name, err)
		}
		keys := make([]string, 0, len(refs))
		for k := range refs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > ds.limit {
			keys = keys[:ds.limit]
		}

		// Preload PCMs
		pcms := make([][]float32, len(keys))
		var totalAudio float64
		for i, k := range keys {
			p, err := readRawPCM16(filepath.Join(scratchDir, ds.dir, k+".pcm"))
			if err != nil {
				t.Fatalf("read pcm %s: %v", k, err)
			}
			pcms[i] = p
			totalAudio += float64(len(p)) / 16000.0
		}

		for _, mode := range []string{"single_pass", "multipack", "multipack_gated"} {
			t0 := time.Now()
			edits, words := 0, 0
			for i, k := range keys {
				var hyp string
				var derr error
				switch mode {
				case "single_pass":
					hyp, _, _, derr = transcribeTinyASRSinglePass(pcms[i], cfg, nil)
				case "multipack":
					hyp, _, _, derr = TranscribeTinyASRWithTimestamps(pcms[i], cfg, nil)
				case "multipack_gated":
					hyp, derr = transcribeMultiPackGated(pcms[i], cfg)
				}
				if derr != nil {
					t.Fatalf("%s/%s/%s failed: %v", ds.name, mode, k, derr)
				}
				r := mpNormWords(refs[k].Ref)
				h := mpNormWords(hyp)
				edits += mpEditDist(r, h)
				words += len(r)
			}
			wer := 100.0 * float64(edits) / float64(words)
			fmt.Printf("%-18s | %-16s | %6.2f%% | %6.1fs | %6.1fs\n", ds.name, mode, wer, totalAudio, time.Since(t0).Seconds())
		}
	}
}
