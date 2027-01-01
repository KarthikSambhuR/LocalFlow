package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Confidence thresholds calibrated against TinyASR (Zipformer2 RNN-T/TDT) and Whisper token probabilities.
const (
	confLockedThreshold    float32 = 0.88 // High-confidence acoustic anchor: protect from fuzzy/phonetic drift
	confAnchorThreshold    float32 = 0.92 // Very high-confidence anchor: guard against LLM hallucinated rewrites
	confUncertainThreshold float32 = 0.58 // Low-confidence span: prioritize phonetic/learning/LLM rescue
	confRescueMeanThresh   float32 = 0.62 // Utterance-level mean confidence threshold for wider-beam rescue
	confRescueLowRatio     float64 = 0.40 // Fraction of uncertain words that triggers wider-beam rescue
)

type confEntry struct {
	norm string
	raw  string
	conf float32
}

// ConfidenceProfile carries per-word calibrated acoustic confidence from the ASR decoder
// through post-processing, phonetic dictionary matching, self-learning, LLM prompting,
// LLM faithfulness verification, and confidence-triggered second-pass rescue.
type ConfidenceProfile struct {
	HasConfidence bool
	MeanConf      float32
	MinConf       float32
	LowConfCount  int
	WordCount     int
	entries       []confEntry
	byNormMin     map[string]float32
	byNormMax     map[string]float32
}

// BuildConfidenceProfile constructs a ConfidenceProfile from ASR TimedWords.
// Returns a valid (empty/HasConfidence=false) profile if the backend did not emit confidences.
func BuildConfidenceProfile(words []TimedWord) *ConfidenceProfile {
	cp := &ConfidenceProfile{
		MinConf:   1.0,
		byNormMin: make(map[string]float32, len(words)),
		byNormMax: make(map[string]float32, len(words)),
	}
	if len(words) == 0 {
		return cp
	}
	var sum float64
	for _, w := range words {
		if w.Confidence <= 0 {
			continue
		}
		c := w.Confidence
		if c > 1.0 {
			c = 1.0
		}
		norm := normalizeAlphaNum(w.Text)
		if norm == "" {
			continue
		}
		cp.HasConfidence = true
		cp.WordCount++
		sum += float64(c)
		if c < cp.MinConf {
			cp.MinConf = c
		}
		if c < confUncertainThreshold {
			cp.LowConfCount++
		}
		cp.entries = append(cp.entries, confEntry{norm: norm, raw: strings.TrimSpace(w.Text), conf: c})
		if prev, ok := cp.byNormMin[norm]; !ok || c < prev {
			cp.byNormMin[norm] = c
		}
		if prev, ok := cp.byNormMax[norm]; !ok || c > prev {
			cp.byNormMax[norm] = c
		}
	}
	if cp.WordCount > 0 {
		cp.MeanConf = float32(sum / float64(cp.WordCount))
	} else {
		cp.MinConf = 0
	}
	return cp
}

// IsLocked returns true when a word's acoustic confidence is high enough to lock
// against fuzzy/phonetic substitutions.
func (cp *ConfidenceProfile) IsLocked(conf float32) bool {
	return cp != nil && cp.HasConfidence && conf >= confLockedThreshold
}

// IsUncertain returns true when a word's acoustic confidence is low enough to
// warrant expanded fuzzy/phonetic rescue or LLM attention.
func (cp *ConfidenceProfile) IsUncertain(conf float32) bool {
	return cp != nil && cp.HasConfidence && conf > 0 && conf < confUncertainThreshold
}

// TokenConfidenceAt returns the calibrated acoustic confidence for tokens[idx],
// using position-aligned lookup with bounded tolerance for post-processing shifts.
// Returns 0 if confidence is unavailable.
func (cp *ConfidenceProfile) TokenConfidenceAt(tokens []string, idx int) float32 {
	if cp == nil || !cp.HasConfidence || idx < 0 || idx >= len(tokens) {
		return 0
	}
	norm := normalizeAlphaNum(tokens[idx])
	if norm == "" {
		return 0
	}
	// Map proportional position in tokens -> cp.entries and search within ±6 slots
	nTok := len(tokens)
	nEnt := len(cp.entries)
	approx := 0
	if nTok > 1 && nEnt > 1 {
		approx = (idx * (nEnt - 1)) / (nTok - 1)
	}
	lo := approx - 6
	if lo < 0 {
		lo = 0
	}
	hi := approx + 6
	if hi >= nEnt {
		hi = nEnt - 1
	}
	bestDist := 999
	var bestConf float32
	for j := lo; j <= hi; j++ {
		if cp.entries[j].norm == norm {
			d := j - approx
			if d < 0 {
				d = -d
			}
			if d < bestDist {
				bestDist = d
				bestConf = cp.entries[j].conf
			}
		}
	}
	if bestConf > 0 {
		return bestConf
	}
	if c, ok := cp.byNormMin[norm]; ok {
		return c
	}
	return 0
}

// SpanConfidence returns the minimum known acoustic confidence across tokens[start:end].
// Returns 0 if no token in the span has known confidence.
func (cp *ConfidenceProfile) SpanConfidence(tokens []string, start, end int) float32 {
	if cp == nil || !cp.HasConfidence || start < 0 || end > len(tokens) || start >= end {
		return 0
	}
	var minC float32
	for i := start; i < end; i++ {
		c := cp.TokenConfidenceAt(tokens, i)
		if c > 0 && (minC == 0 || c < minC) {
			minC = c
		}
	}
	return minC
}

// NeedsSecondPassRescue returns true when the utterance's acoustic confidence profile
// indicates a hard/noisy/mumbled clip that warrants a wider-beam rescue decode.
func (cp *ConfidenceProfile) NeedsSecondPassRescue(audioDurationSec float64) bool {
	if cp == nil || !cp.HasConfidence || cp.WordCount < 2 || audioDurationSec < 1.0 {
		return false
	}
	if cp.MeanConf < confRescueMeanThresh {
		return true
	}
	return float64(cp.LowConfCount)/float64(cp.WordCount) >= confRescueLowRatio
}

// BuildLLMConfidenceHint formats a compact, surgical prompt annotation listing only
// low-confidence words so the LLM focuses corrections on genuinely uncertain speech
// while leaving high-confidence words untouched. Returns "" when all words are clear.
func (cp *ConfidenceProfile) BuildLLMConfidenceHint(text string) string {
	if cp == nil || !cp.HasConfidence || cp.LowConfCount == 0 {
		return ""
	}
	tokens := strings.Fields(text)
	seen := make(map[string]struct{}, 10)
	var uncertain []string
	for i, tok := range tokens {
		c := cp.TokenConfidenceAt(tokens, i)
		if c > 0 && c < confUncertainThreshold {
			_, core, _ := splitPunctuation(tok)
			if core == "" {
				continue
			}
			low := strings.ToLower(core)
			if _, dup := seen[low]; dup {
				continue
			}
			seen[low] = struct{}{}
			uncertain = append(uncertain, fmt.Sprintf("%q (%.2f)", core, c))
			if len(uncertain) >= 10 {
				break
			}
		}
	}
	if len(uncertain) == 0 {
		return ""
	}
	return "\nAcoustic uncertainty (focus spelling/word corrections on these low-confidence words; preserve all other high-confidence words verbatim): " + strings.Join(uncertain, ", ") + "."
}

// HighConfidenceAnchors returns normalized content words with very high acoustic confidence
// (>= 0.92, length >= 5) that downstream LLM refinement must not hallucinate away.
func (cp *ConfidenceProfile) HighConfidenceAnchors(text string) []string {
	if cp == nil || !cp.HasConfidence {
		return nil
	}
	tokens := strings.Fields(text)
	seen := make(map[string]struct{}, 16)
	var anchors []string
	for i, tok := range tokens {
		c := cp.TokenConfidenceAt(tokens, i)
		if c < confAnchorThreshold {
			continue
		}
		norm := normalizeAlphaNum(tok)
		if utf8.RuneCountInString(norm) < 5 {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		anchors = append(anchors, norm)
	}
	return anchors
}
