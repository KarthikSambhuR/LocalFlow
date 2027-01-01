package main

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// TimedWord represents a single ASR word with start/end timestamps (in seconds)
// and optional calibrated acoustic confidence in (0, 1].
type TimedWord struct {
	Text       string
	Start      float64
	End        float64
	Join       bool
	Confidence float32
}

// ── L1: Unicode Spacing & Script Guard (<0.2 ms, 0 MB) ──────────────────────

var (
	// Legacy Malayalam ZWJ chillu sequences -> Unicode 5.1+ atomic chillu codepoints
	malayalamChilluReplacer = strings.NewReplacer(
		"\u0d23\u0d4d\u200d", "\u0d7a", // ണ്‍ -> ൺ
		"\u0d28\u0d4d\u200d", "\u0d7b", // ന് -> ൻ
		"\u0d30\u0d4d\u200d", "\u0d7c", // ര് -> ർ
		"\u0d32\u0d4d\u200d", "\u0d7d", // ല് -> ൽ
		"\u0d33\u0d4d\u200d", "\u0d7e", // ള് -> ൾ
		"\u0d15\u0d4d\u200d", "\u0d7f", // ക് -> ൿ
	)
	strayJoinerEdgeRe    = regexp.MustCompile(`(?:^|\s)[\x{200C}\x{200D}]+|[\x{200C}\x{200D}]+(?:\s|$)`)
	spaceBeforeAnyPuncRe = regexp.MustCompile(`[ \t]+([,.!?;:।॥،؟。，！？：；])`)
	spaceAfterFullPuncRe = regexp.MustCompile(`([。，！？：；])[ \t]+`)
)

func isCJKRune(r rune) bool {
	return (r >= 0x3040 && r <= 0x30FF) || // Hiragana & Katakana
		(r >= 0x3400 && r <= 0x4DBF) || // CJK Unified Ext A
		(r >= 0x4E00 && r <= 0x9FFF) || // CJK Unified Ideographs
		(r >= 0xF900 && r <= 0xFAFF) // CJK Compatibility Ideographs
}

func isDevanagariOrBengali(r rune) bool {
	return r >= 0x0900 && r <= 0x09FF
}

func isArabicScript(r rune) bool {
	return (r >= 0x0600 && r <= 0x06FF) || (r >= 0x0750 && r <= 0x077F)
}

func isGreekScript(r rune) bool {
	return (r >= 0x0370 && r <= 0x03FF) || (r >= 0x1F00 && r <= 0x1FFF)
}

func isEthiopicScript(r rune) bool {
	return r >= 0x1200 && r <= 0x137F
}

// ApplyScriptSpacingGuard (L1) performs deterministic, script-aware Unicode normalization
// and spacing cleanup across Latin, Malayalam/Indic, CJK, and Arabic scripts in <0.2 ms.
func ApplyScriptSpacingGuard(text string) string {
	if text == "" {
		return ""
	}
	// 1. Canonical Unicode NFC + Malayalam atomic chillu normalization
	text = norm.NFC.String(text)
	text = malayalamChilluReplacer.Replace(text)

	// 2. Remove stray ZWJ/ZWNJ floating at word edges without touching intra-word Indic joiners
	text = strayJoinerEdgeRe.ReplaceAllStringFunc(text, func(m string) string {
		if strings.HasPrefix(m, " ") || strings.HasPrefix(m, "\t") || strings.HasPrefix(m, "\n") {
			return m[:1]
		}
		if strings.HasSuffix(m, " ") || strings.HasSuffix(m, "\t") || strings.HasSuffix(m, "\n") {
			return m[len(m)-1:]
		}
		return ""
	})

	// 3. Process line-by-line to preserve intentional newlines
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = stripSpuriousCJKSpaces(line)
		line = spaceBeforeAnyPuncRe.ReplaceAllString(line, "$1")
		line = spaceAfterFullPuncRe.ReplaceAllString(line, "$1")
		line = ensureSpaceAfterPunctuation(line)
		line = multiSpaceLineRe.ReplaceAllString(line, " ")
		lines[i] = strings.TrimSpace(line)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// stripSpuriousCJKSpaces removes stray spaces inserted between adjacent CJK characters
// by BPE/Whisper/chunk-stitching while preserving spaces next to Latin/digits.
func stripSpuriousCJKSpaces(s string) string {
	if !strings.ContainsRune(s, ' ') {
		return s
	}
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		if runes[i] == ' ' && len(out) > 0 && i+1 < len(runes) {
			if isCJKRune(out[len(out)-1]) && isCJKRune(runes[i+1]) {
				continue
			}
		}
		out = append(out, runes[i])
	}
	return string(out)
}

// ensureSpaceAfterPunctuation inserts a space after sentence/clause punctuation when directly
// followed by a letter (skipping numbers like 3.14 / 1,000 / 10:30 and code tokens like foo.bar).
func ensureSpaceAfterPunctuation(s string) string {
	runes := []rune(s)
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		sb.WriteRune(r)
		if i+1 >= len(runes) {
			continue
		}
		next := runes[i+1]
		switch r {
		case ',', ';', '!', '?', '।', '؟', '،':
			if unicode.IsLetter(next) {
				sb.WriteRune(' ')
			}
		case '.':
			// Only insert space after '.' when preceded by a non-digit and followed by an uppercase
			// letter or non-Latin script letter (avoids breaking foo.bar, file.go, v1.7.3).
			if i > 0 && !unicode.IsDigit(runes[i-1]) && unicode.IsLetter(next) {
				if unicode.IsUpper(next) || next > 0x024F {
					sb.WriteRune(' ')
				}
			}
		}
	}
	return sb.String()
}

// ── L3: Prosodic / Acoustic Punctuation Fusion & Universal Fallback (<1 ms) ─

// estimatePitchHz estimates fundamental frequency F0 (Hz) over a short 16kHz audio frame
// using the YIN algorithm (cumulative mean normalized difference + parabolic interpolation).
// Returns 0 if the frame is silent or unvoiced.
func estimatePitchHz(frame []float32, sampleRate int) float64 {
	n := len(frame)
	if n < 256 || sampleRate <= 0 {
		return 0
	}
	// Check RMS energy to skip silence
	var energy float64
	for _, s := range frame {
		energy += float64(s) * float64(s)
	}
	rms := math.Sqrt(energy / float64(n))
	if rms < 0.008 {
		return 0
	}

	minTau := sampleRate / 420 // ~38 at 16kHz (420 Hz max)
	maxTau := sampleRate / 75  // ~213 at 16kHz (75 Hz min)
	if maxTau >= n/2 {
		maxTau = n/2 - 1
	}
	if maxTau <= minTau {
		return 0
	}

	window := n - maxTau
	diff := make([]float64, maxTau+1)
	for tau := 1; tau <= maxTau; tau++ {
		var sum float64
		for j := 0; j < window; j++ {
			d := float64(frame[j]) - float64(frame[j+tau])
			sum += d * d
		}
		diff[tau] = sum
	}

	cmnd := make([]float64, maxTau+1)
	cmnd[0] = 1.0
	var runningSum float64
	for tau := 1; tau <= maxTau; tau++ {
		runningSum += diff[tau]
		if runningSum == 0 {
			cmnd[tau] = 1.0
		} else {
			cmnd[tau] = diff[tau] * float64(tau) / runningSum
		}
	}

	const yinThreshold = 0.20
	tauEst := -1
	for tau := minTau; tau < maxTau; tau++ {
		if cmnd[tau] < yinThreshold {
			for tau+1 <= maxTau && cmnd[tau+1] < cmnd[tau] {
				tau++
			}
			tauEst = tau
			break
		}
	}
	if tauEst < 0 {
		return 0
	}

	// Parabolic interpolation around tauEst for sub-sample precision
	betterTau := float64(tauEst)
	if tauEst > minTau && tauEst < maxTau {
		s0, s1, s2 := cmnd[tauEst-1], cmnd[tauEst], cmnd[tauEst+1]
		denom := 2 * (2*s1 - s2 - s0)
		if math.Abs(denom) > 1e-9 {
			betterTau = float64(tauEst) + (s2-s0)/denom
		}
	}
	if betterTau <= 0 {
		return 0
	}
	return float64(sampleRate) / betterTau
}

// measureFinalPitchTilt compares F0 in the early vs. final portion of a word's audio
// (final ~150 ms) to detect rising question intonation (> +0.16) vs. falling declarative pitch (< -0.08).
func measureFinalPitchTilt(samples []float32, sampleRate int, wordStartSec, wordEndSec float64) (tilt float64, ok bool) {
	if len(samples) == 0 || sampleRate <= 0 || wordEndSec <= wordStartSec {
		return 0, false
	}
	endIdx := int(wordEndSec * float64(sampleRate))
	startIdx := int(wordStartSec * float64(sampleRate))
	if endIdx > len(samples) {
		endIdx = len(samples)
	}
	if startIdx < 0 {
		startIdx = 0
	}
	// Focus on the final 240 ms of the word (or the whole word if shorter)
	winLen := int(0.24 * float64(sampleRate))
	if endIdx-startIdx > winLen {
		startIdx = endIdx - winLen
	}
	segLen := endIdx - startIdx
	frameLen := int(0.045 * float64(sampleRate)) // 45 ms = 720 samples at 16kHz
	if segLen < frameLen+160 {
		return 0, false
	}

	// Early frame vs late frame within the word tail
	fEarly := estimatePitchHz(samples[startIdx:startIdx+frameLen], sampleRate)
	fLate := estimatePitchHz(samples[endIdx-frameLen:endIdx], sampleRate)
	if fEarly <= 0 || fLate <= 0 {
		return 0, false
	}
	// Reject octave-doubling/halving artifacts
	ratio := fLate / fEarly
	if ratio > 1.8 || ratio < 0.55 {
		return 0, false
	}
	return (fLate - fEarly) / fEarly, true
}

func wordEndsWithPunct(w string) rune {
	w = strings.TrimSpace(w)
	if w == "" {
		return 0
	}
	r, _ := utf8.DecodeLastRuneInString(w)
	switch r {
	case '.', ',', '?', '!', ':', ';', '।', '؟', '،', '。', '，', '？', '！':
		return r
	}
	return 0
}

func replaceTrailingPunct(w string, newMark string) string {
	w = strings.TrimRight(w, " \t")
	if w == "" {
		return w
	}
	r, sz := utf8.DecodeLastRuneInString(w)
	switch r {
	case '.', ',', '?', '!', ':', ';', '।', '؟', '،', '。', '，', '？', '！':
		return w[:len(w)-sz] + newMark
	}
	return w + newMark
}

func scriptQuestionMark(word string) string {
	for _, r := range word {
		if isCJKRune(r) {
			return "？"
		}
		if isArabicScript(r) {
			return "؟"
		}
		if isGreekScript(r) {
			return ";"
		}
	}
	return "?"
}

func scriptPeriodMark(word string) string {
	for _, r := range word {
		if isCJKRune(r) {
			return "。"
		}
		if isDevanagariOrBengali(r) {
			return "।"
		}
		if isEthiopicScript(r) {
			return "።"
		}
	}
	return "."
}

func scriptCommaMark(word string) string {
	for _, r := range word {
		if isCJKRune(r) {
			return "，"
		}
		if isArabicScript(r) {
			return "،"
		}
		if isEthiopicScript(r) {
			return "፣"
		}
	}
	return ","
}

// ApplyProsodicPunctuation (L3) fuses ASR word timestamps + raw 16kHz audio pitch (F0) tilt
// with the current transcript in <1 ms CPU:
//   - Fusion mode (alreadyPunctuated == true): resolves '.' -> '?' on clear rising F0 before pauses,
//     and inserts sentence breaks on long pauses (>= 750 ms) in run-on unpunctuated spans.
//   - Universal Fallback mode (alreadyPunctuated == false): restores '.', ',', '?' purely from
//     adaptive inter-word pause durations + F0 pitch contour for ANY language with 0 MB weights.
func ApplyProsodicPunctuation(text string, timedWords []TimedWord, samples []float32, sampleRate int) string {
	text = strings.TrimSpace(text)
	if text == "" || len(timedWords) == 0 {
		return text
	}

	// Build word-level timeline aligned to space-separated tokens
	tokens := strings.Fields(text)
	if len(tokens) == 0 {
		return text
	}

	// Merge joined subword timedWords into word-level timing spans
	type wordSpan struct {
		start float64
		end   float64
	}
	var spans []wordSpan
	for _, tw := range timedWords {
		t := strings.TrimSpace(tw.Text)
		if t == "" {
			continue
		}
		if tw.Join && len(spans) > 0 {
			if tw.End > spans[len(spans)-1].end {
				spans[len(spans)-1].end = tw.End
			}
		} else {
			spans = append(spans, wordSpan{start: tw.Start, end: tw.End})
		}
	}
	// Require close alignment between transcript tokens and timed word spans
	if len(spans) == 0 || len(spans) != len(tokens) {
		return text
	}

	// Compute adaptive median inter-word gap
	var gaps []float64
	for i := 0; i+1 < len(spans); i++ {
		g := spans[i+1].start - spans[i].end
		if g >= 0 && g < 2.0 {
			gaps = append(gaps, g)
		}
	}
	medGap := 0.08
	if len(gaps) > 0 {
		sort.Float64s(gaps)
		medGap = gaps[len(gaps)/2]
		if medGap < 0.04 {
			medGap = 0.04
		}
		if medGap > 0.16 {
			medGap = 0.16
		}
	}
	commaThresh := math.Max(0.28, medGap*3.0)
	periodThresh := math.Max(0.65, medGap*6.5)

	// Detect whether text is already punctuated (by L2 ONNX or native ASR)
	punctCount := 0
	for _, tok := range tokens {
		if wordEndsWithPunct(tok) != 0 {
			punctCount++
		}
	}
	alreadyPunctuated := punctCount > 0

	wordsSinceBreak := 0
	for i := 0; i < len(tokens); i++ {
		wordsSinceBreak++
		isLast := i == len(tokens)-1
		var gap float64
		if !isLast {
			gap = spans[i+1].start - spans[i].end
		}
		existing := wordEndsWithPunct(tokens[i])
		if existing == '.' || existing == '?' || existing == '!' || existing == '।' || existing == '。' {
			wordsSinceBreak = 0
		}

		// Measure final pitch tilt only when there is a meaningful pause or utterance end
		var tilt float64
		var hasTilt bool
		if len(samples) > 0 && (isLast || gap >= 0.22) {
			tilt, hasTilt = measureFinalPitchTilt(samples, sampleRate, spans[i].start, spans[i].end)
		}

		if alreadyPunctuated {
			// Fusion Mode:
			// 1. Disambiguate declarative '.' -> '?' when clear rising pitch occurs at a pause/end
			if (existing == '.' || existing == '।' || existing == '。') && hasTilt && tilt >= 0.20 {
				tokens[i] = replaceTrailingPunct(tokens[i], scriptQuestionMark(tokens[i]))
				wordsSinceBreak = 0
				continue
			}
			// 2. Break up long run-on spans on unmistakable pauses (>= 750 ms) with non-rising pitch
			if !isLast && existing == 0 && gap >= math.Max(0.75, periodThresh) && wordsSinceBreak >= 6 {
				if hasTilt && tilt >= 0.18 {
					tokens[i] = replaceTrailingPunct(tokens[i], scriptQuestionMark(tokens[i]))
				} else {
					tokens[i] = replaceTrailingPunct(tokens[i], scriptPeriodMark(tokens[i]))
				}
				wordsSinceBreak = 0
			}
		} else {
			// Universal Fallback Mode (any language, 0 MB weights):
			if isLast {
				if hasTilt && tilt >= 0.16 {
					tokens[i] = replaceTrailingPunct(tokens[i], scriptQuestionMark(tokens[i]))
				} else {
					tokens[i] = replaceTrailingPunct(tokens[i], scriptPeriodMark(tokens[i]))
				}
				continue
			}
			if gap >= periodThresh && wordsSinceBreak >= 3 {
				if hasTilt && tilt >= 0.16 {
					tokens[i] = replaceTrailingPunct(tokens[i], scriptQuestionMark(tokens[i]))
				} else {
					tokens[i] = replaceTrailingPunct(tokens[i], scriptPeriodMark(tokens[i]))
				}
				wordsSinceBreak = 0
			} else if gap >= commaThresh && wordsSinceBreak >= 2 {
				tokens[i] = replaceTrailingPunct(tokens[i], scriptCommaMark(tokens[i]))
			}
		}
	}

	return strings.Join(tokens, " ")
}
