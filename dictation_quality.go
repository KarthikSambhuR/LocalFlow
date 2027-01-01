package main

import (
	"math"
	"regexp"
	"strings"
)

// Cut near a pause in the final five seconds. Keep a short final word
// together with its neighbours instead of leaving a tiny trailing chunk.
func speechChunkLength(samples []float32, limit int) int {
	if len(samples) <= limit {
		return len(samples)
	}
	end := min(limit, len(samples)-16000)
	best, energy := end, math.Inf(1)
	for i := end; i >= limit-5*16000; i -= 800 {
		sum := 0.0
		for _, v := range samples[i-1200 : i+1200] {
			sum += float64(v) * float64(v)
		}
		if sum < energy {
			best, energy = i, sum
		}
	}
	return best
}

// Keep the most headroom possible without hard clipping a boosted waveform.
func dictationGain(samples []float32, cfg Config) []float32 {
	if !cfg.InputBoostEnabled || cfg.InputBoostGain <= 1 {
		return samples
	}
	gain := float32(cfg.InputBoostGain)
	for _, x := range samples {
		if peak := float32(math.Abs(float64(x))); peak*gain > 1 {
			gain = 1 / peak
		}
	}
	out := make([]float32, len(samples))
	for i, x := range samples {
		out[i] = x * gain
	}
	return out
}

var titleTerm = regexp.MustCompile("[A-Za-z][A-Za-z0-9_-]{2,39}(?:[.][A-Za-z0-9]{1,8})?")
var distinctiveTerm = regexp.MustCompile("[a-z][A-Z]|[A-Z]{2}|[0-9._-]")

// Pass only plausible distinctive identifiers from the active window title across all app categories.
func appTerms(ctx AppContextInfo) []string {
	if ctx.WindowTitle == "" {
		return nil
	}
	limit := 8
	if ctx.Category == "dev" {
		limit = 12
	}
	var words []string
	seen := make(map[string]struct{}, limit)
	for _, w := range titleTerm.FindAllString(ctx.WindowTitle, 32) {
		if distinctiveTerm.MatchString(w) {
			low := strings.ToLower(w)
			if _, dup := seen[low]; !dup {
				seen[low] = struct{}{}
				words = append(words, w)
			}
		}
		if len(words) == limit {
			break
		}
	}
	return words
}

func recognitionWords(cfg Config, ctx AppContextInfo, personal []string) []string {
	var terms []string
	if cfg.AppContextEnabled {
		terms = appTerms(ctx)
	}
	if !cfg.PhoneticDictEnabled {
		personal = nil
	}
	return MergeDictionaryWords(personal, terms)
}

// Index transcript windows once. Only suggest a domain term when its spelling
// is present or its pronunciation is close to an uncommon spoken word.
func domainMatches(text string, ctx AppContextInfo) []string {
	tokens := strings.Fields(text)
	exact := map[string]bool{}
	sounds := map[string][]string{}
	for i, token := range tokens {
		n := normalizeAlphaNum(token)
		if len(n) >= 5 && len(n) <= 48 && !isCommonEnglishWord(n) {
			key := phoneticKey(n)
			if key != "" {
				sounds[key] = append(sounds[key], n)
			}
		}
		for j := i; j < min(len(tokens), i+3); j++ {
			if j > i {
				n += normalizeAlphaNum(tokens[j])
			}
			if len(n) >= 3 {
				exact[n] = true
			}
		}
	}
	var matched, near []string
	seen := make(map[string]struct{}, 16)
	checkTerm := func(original, n, pk string, isDist bool) bool {
		if len(n) < 3 || len(n) > 48 {
			return false
		}
		if _, dup := seen[n]; dup {
			return false
		}
		seen[n] = struct{}{}
		if exact[n] {
			if !isCommonEnglishWord(n) || isDist {
				matched = append(matched, original)
			}
		} else if len(n) >= 5 && len(near) < 5 {
			for _, spoken := range sounds[pk] {
				if weightedEditDistanceBounded(n, spoken, 1.5) <= 1.5 {
					near = append(near, original)
					break
				}
			}
		}
		return len(matched) >= 10
	}
	for _, term := range appTerms(ctx) {
		n := normalizeAlphaNum(term)
		if checkTerm(term, n, phoneticKey(n), distinctiveTerm.MatchString(term)) {
			break
		}
	}
	if len(matched) < 10 {
		for _, t := range domainIndexedTerms(ctx.Category) {
			if checkTerm(t.original, t.norm, t.pk, t.distinctive) {
				break
			}
		}
	}
	return append(matched, near...)
}

func refinementContext(cfg Config, ctx AppContextInfo, raw string, personal []string) ([]string, string) {
	var words []string
	if cfg.PhoneticDictEnabled {
		words = relevantSpellings(raw, personal, 12)
	}
	if !cfg.AppContextEnabled {
		return words, ""
	}
	hint := promptHintForCategory(ctx.Category, "current window", isBrowserProcess(ctx.ProcessName))
	terms := domainMatches(raw, ctx)
	if len(terms) > 0 {
		hint += "\nPossible domain spellings: " + strings.Join(terms, ", ") + ". Use only for matching speech. Personal spellings take priority."
	}
	return words, hint
}

var protectedDetail = regexp.MustCompile("https?://[^[:space:]]+|[[:alnum:]_.+-]+@[[:alnum:].-]+|[0-9]+(?:[.:/-][0-9]+)*|--[A-Za-z][A-Za-z0-9-]*")

func countMalayalamRunes(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x0D00 && r <= 0x0D7F {
			n++
		}
	}
	return n
}

func countNonLatinLetters(s string) int {
	n := 0
	for _, r := range s {
		if r > 0x024F && ((r >= 0x0D00 && r <= 0x0D7F) || (r >= 0x0900 && r <= 0x0D7F) || (r >= 0x0600 && r <= 0x06FF) || isCJKRune(r) || (r >= 0x0400 && r <= 0x04FF)) {
			n++
		}
	}
	return n
}

func faithfulRefinement(raw, edited string) bool {
	return faithfulRefinementWithOptions(raw, edited, nil, false)
}

func faithfulRefinementWithConfidence(raw, edited string, cp *ConfidenceProfile) bool {
	return faithfulRefinementWithOptions(raw, edited, cp, false)
}

func faithfulRefinementWithOptions(raw, edited string, cp *ConfidenceProfile, allowScriptChange bool) bool {
	if strings.TrimSpace(edited) == "" {
		return false
	}
	a, b := strings.Fields(raw), strings.Fields(edited)
	if len(b) > 2*len(a)+6 || (len(a) >= 10 && len(b)*2 < len(a)) {
		return false
	}
	details := func(s string) string {
		parts := protectedDetail.FindAllString(s, -1)
		for i, p := range parts {
			parts[i] = strings.TrimRight(p, ".,!?;:)")
		}
		return strings.Join(parts, " ")
	}
	if details(raw) != details(edited) {
		return false
	}
	// Script-preservation guardrail: prevent LLM from translating Malayalam/Hindi/Indic/non-Latin speech into English
	if !allowScriptChange {
		rawML := countMalayalamRunes(raw)
		if rawML >= 4 {
			editedML := countMalayalamRunes(edited)
			if float64(editedML) < 0.65*float64(rawML) {
				return false
			}
		}
		rawNonLat := countNonLatinLetters(raw)
		if rawNonLat >= 4 {
			editedNonLat := countNonLatinLetters(edited)
			if float64(editedNonLat) < 0.65*float64(rawNonLat) {
				return false
			}
		}
	}
	// High-confidence acoustic anchor guardrail: ensure LLM does not hallucinate over
	// clearly spoken high-confidence content words (>= 0.92, len >= 5).
	if anchors := cp.HighConfidenceAnchors(raw); len(anchors) >= 3 {
		editedNorms := make([]string, 0, len(b))
		editedSet := make(map[string]struct{}, len(b))
		for _, w := range b {
			nw := normalizeAlphaNum(w)
			if nw != "" {
				editedNorms = append(editedNorms, nw)
				editedSet[nw] = struct{}{}
			}
		}
		kept := 0
		for _, anc := range anchors {
			if _, ok := editedSet[anc]; ok {
				kept++
				continue
			}
			// Allow minor inflection/spelling refinement within 40% weighted edit distance
			maxD := float64(len([]rune(anc))) * 0.42
			if maxD < 2.0 {
				maxD = 2.0
			}
			for _, ew := range editedNorms {
				if weightedEditDistanceBounded(anc, ew, maxD) <= maxD {
					kept++
					break
				}
			}
		}
		if float64(kept)/float64(len(anchors)) < 0.70 {
			return false
		}
	}
	return true
}
