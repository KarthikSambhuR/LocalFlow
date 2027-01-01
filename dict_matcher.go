package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

//go:embed english_words_20k.txt.gz
var englishWordsGZ []byte

var (
	commonEnglishOnce  sync.Once
	commonEnglishWords map[string]struct{}
)

func getCommonEnglishWords() map[string]struct{} {
	commonEnglishOnce.Do(func() {
		m := make(map[string]struct{}, 20000)
		gz, err := gzip.NewReader(bytes.NewReader(englishWordsGZ))
		if err == nil {
			defer gz.Close()
			scanner := bufio.NewScanner(gz)
			for scanner.Scan() {
				w := strings.TrimSpace(scanner.Text())
				if w != "" {
					m[w] = struct{}{}
				}
			}
		}
		commonEnglishWords = m
	})
	return commonEnglishWords
}

// phoneticKey computes a Metaphone-inspired signature that equates common
// Whisper voiced/unvoiced and aspirated consonant swaps (p/b, t/d, k/g, sh/s).
// Single-pass stack-allocated implementation avoiding 15+ intermediate string allocations.
func phoneticKey(word string) string {
	if word == "" {
		return ""
	}
	var alphaBuf [64]byte
	alpha := alphaBuf[:0]
	for i := 0; i < len(word); i++ {
		c := word[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c >= 'a' && c <= 'z' {
			alpha = append(alpha, c)
		}
	}
	if len(alpha) == 0 {
		return ""
	}

	// Apply digraph replacements in a single forward pass.
	var digBuf [64]byte
	dig := digBuf[:0]
	for i := 0; i < len(alpha); i++ {
		c := alpha[i]
		if i+1 < len(alpha) {
			n := alpha[i+1]
			switch c {
			case 'k':
				if n == 'n' {
					dig = append(dig, 'n')
					i++
					continue
				}
				if n == 'h' {
					dig = append(dig, 'g')
					i++
					continue
				}
			case 'g':
				if n == 'n' {
					dig = append(dig, 'n')
					i++
					continue
				}
				if n == 'h' {
					dig = append(dig, 'g')
					i++
					continue
				}
			case 'w':
				if n == 'r' {
					dig = append(dig, 'r')
					i++
					continue
				}
				if n == 'h' {
					dig = append(dig, 'w')
					i++
					continue
				}
			case 'p':
				if n == 'h' {
					dig = append(dig, 'f')
					i++
					continue
				}
			case 'q':
				if n == 'u' {
					dig = append(dig, 'k', 'w')
					i++
					continue
				}
			case 'c':
				if n == 'k' {
					dig = append(dig, 'g')
					i++
					continue
				}
				if n == 'h' {
					dig = append(dig, 'c')
					i++
					continue
				}
			case 'b':
				if n == 'h' {
					dig = append(dig, 'b')
					i++
					continue
				}
			case 'd':
				if n == 'h' {
					dig = append(dig, 'd')
					i++
					continue
				}
			case 't':
				if n == 'h' {
					dig = append(dig, 'd')
					i++
					continue
				}
			case 's':
				if n == 'h' {
					dig = append(dig, 's')
					i++
					continue
				}
			case 'z':
				if n == 'h' {
					dig = append(dig, 's')
					i++
					continue
				}
			}
		}
		dig = append(dig, c)
	}

	var outBuf [64]byte
	out := outBuf[:0]
	var prev byte
	for i := 0; i < len(dig); i++ {
		r := dig[i]
		switch r {
		case 'c':
			if i+1 < len(dig) && (dig[i+1] == 'e' || dig[i+1] == 'i' || dig[i+1] == 'y') {
				r = 's'
			} else {
				r = 'g'
			}
		case 'p':
			r = 'b'
		case 't':
			r = 'd'
		case 'k', 'q':
			r = 'g'
		case 'z':
			r = 's'
		case 'v':
			r = 'w'
		case 'x':
			if prev != 'g' {
				out = append(out, 'g')
			}
			r = 's'
		}

		// Drop non-leading vowels and 'h'
		if i > 0 && (r == 'a' || r == 'e' || r == 'i' || r == 'o' || r == 'u' || r == 'y' || r == 'h') {
			continue
		}
		if r == prev {
			continue
		}
		out = append(out, r)
		prev = r
	}
	return string(out)
}

func isVowel(r rune) bool {
	switch r {
	case 'a', 'e', 'i', 'o', 'u', 'y':
		return true
	}
	return false
}

func consonantGroup(r rune) rune {
	switch r {
	case 'b', 'p':
		return 'b'
	case 'd', 't':
		return 'd'
	case 'g', 'k', 'c', 'q':
		return 'g'
	case 's', 'z':
		return 's'
	case 'f', 'v':
		return 'f'
	case 'v' + 1000, 'w':
		return 'w'
	}
	return r
}

func weightedEditDistance(a, b string) float64 {
	return weightedEditDistanceBounded(a, b, 1e9)
}

// weightedEditDistanceBounded computes weighted edit distance with stack-allocated
// DP rows and early termination if the minimum possible distance exceeds maxDist.
func weightedEditDistanceBounded(a, b string, maxDist float64) float64 {
	var raBuf, rbBuf [64]rune
	ra := appendLowerRunes(raBuf[:0], a)
	rb := appendLowerRunes(rbBuf[:0], b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return float64(lb)
	}
	if lb == 0 {
		return float64(la)
	}
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if float64(diff)*0.35 > maxDist {
		return maxDist + 1.0
	}

	var prevArr, currArr [65]float64
	var prev, curr []float64
	if lb < len(prevArr) {
		prev = prevArr[:lb+1]
		curr = currArr[:lb+1]
	} else {
		prev = make([]float64, lb+1)
		curr = make([]float64, lb+1)
	}
	for j := 0; j <= lb; j++ {
		prev[j] = float64(j)
	}
	for i := 1; i <= la; i++ {
		ai := ra[i-1]
		delCost := 1.0
		if ai == 'h' || isVowel(ai) {
			delCost = 0.35
		}
		curr[0] = prev[0] + delCost
		rowMin := curr[0]
		aiVowel := isVowel(ai)
		aiGroup := consonantGroup(ai)
		for j := 1; j <= lb; j++ {
			bj := rb[j-1]
			insCost := 1.0
			if bj == 'h' || isVowel(bj) {
				insCost = 0.35
			}
			subCost := 1.0
			if ai == bj {
				subCost = 0
			} else if aiVowel && isVowel(bj) {
				subCost = 0.25
			} else if aiGroup == consonantGroup(bj) {
				subCost = 0.25
			}

			m := prev[j] + delCost
			if ins := curr[j-1] + insCost; ins < m {
				m = ins
			}
			if sub := prev[j-1] + subCost; sub < m {
				m = sub
			}
			curr[j] = m
			if m < rowMin {
				rowMin = m
			}
		}
		if rowMin > maxDist {
			return maxDist + 1.0
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func appendLowerRunes(dst []rune, s string) []rune {
	for i := 0; i < len(s); {
		if s[i] < utf8.RuneSelf {
			c := s[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			dst = append(dst, rune(c))
			i++
		} else {
			r, sz := utf8.DecodeRuneInString(s[i:])
			dst = append(dst, unicode.ToLower(r))
			i += sz
		}
	}
	return dst
}

func editDistance(a, b string) int {
	var raBuf, rbBuf [64]rune
	ra := appendLowerRunes(raBuf[:0], a)
	rb := appendLowerRunes(rbBuf[:0], b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	var prevArr, currArr [65]int
	var prev, curr []int
	if lb < len(prevArr) {
		prev = prevArr[:lb+1]
		curr = currArr[:lb+1]
	} else {
		prev = make([]int, lb+1)
		curr = make([]int, lb+1)
	}
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		ai := ra[i-1]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ai == rb[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if ins := curr[j-1] + 1; ins < m {
				m = ins
			}
			if sub := prev[j-1] + cost; sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func editDistanceAtMost1(a, b string) bool {
	if a == b {
		return true
	}
	la, lb := len(a), len(b)
	if la-lb > 1 || lb-la > 1 {
		return false
	}
	// phoneticKey outputs are pure lowercase ASCII bytes
	i, j, edits := 0, 0, 0
	for i < la && j < lb {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if la > lb {
			i++
		} else if lb > la {
			j++
		} else {
			i++
			j++
		}
	}
	if i < la || j < lb {
		edits++
	}
	return edits <= 1
}

func normalizeAlphaNum(s string) string {
	// Fast path for ASCII strings (99%+ of English/tech terms)
	var buf [64]byte
	out := buf[:0]
	ascii := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			ascii = false
			break
		}
		if c >= 'A' && c <= 'Z' {
			out = append(out, c+'a'-'A')
		} else if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			out = append(out, c)
		}
	}
	if ascii {
		return string(out)
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// stripMergedSuffix generates root variants when STT fuses a trailing initial
// like "R" into a name (e.g. "Shambhoor" -> "shambho", "Sambwar" -> "samb", "shampooer" -> "shampoo").
func stripMergedSuffix(norm string) []string {
	out := []string{norm}
	if utf8.RuneCountInString(norm) < 6 {
		return out
	}
	for _, suf := range []string{"war", "art", "er", "or", "ar", "ur"} {
		if strings.HasSuffix(norm, suf) && len(norm)-len(suf) >= 4 {
			out = append(out, norm[:len(norm)-len(suf)])
		}
	}
	return out
}

type spokenVariant struct {
	text    string
	runeLen int
	pk      string
	isRoot  bool
}

func buildSpokenVariants(ns string) []spokenVariant {
	variants := stripMergedSuffix(ns)
	out := make([]spokenVariant, len(variants))
	for i, v := range variants {
		out[i] = spokenVariant{
			text:    v,
			runeLen: utf8.RuneCountInString(v),
			pk:      phoneticKey(v),
			isRoot:  v == ns,
		}
	}
	return out
}

func wordSimilarityFast(ns string, variants []spokenVariant, nc, pkC string, ncLen int, minThreshold float64) float64 {
	if ns == "" || nc == "" {
		return 0
	}
	if ns == nc {
		return 1.5
	}

	bestSim := 0.0
	for _, v := range variants {
		maxLen := v.runeLen
		if ncLen > maxLen {
			maxLen = ncLen
		}
		if maxLen == 0 {
			continue
		}

		// Compute phonetic bonus upfront (cheap O(len) vs O(len^2) DP)
		bonus := 0.0
		if !v.isRoot {
			bonus -= 0.05
		}
		if v.pk != "" && v.pk == pkC {
			bonus += 0.35
		} else if v.pk != "" && pkC != "" && maxLen >= 4 && editDistanceAtMost1(v.pk, pkC) {
			bonus += 0.18
		}

		// Upper bound on sim: 1.0 + bonus - wDist/maxLen >= minThreshold
		// => wDist <= (1.0 + bonus - minThreshold) * maxLen
		target := minThreshold
		if bestSim > target {
			target = bestSim
		}
		maxAllowedDist := (1.0 + bonus - target) * float64(maxLen)
		if maxAllowedDist < 0 {
			continue
		}

		wDist := weightedEditDistanceBounded(v.text, nc, maxAllowedDist)
		if wDist > maxAllowedDist {
			continue
		}
		sim := 1.0 - wDist/float64(maxLen) + bonus
		if sim > bestSim {
			bestSim = sim
		}
	}
	return bestSim
}

func wordSimilarity(spoken, candidate string) float64 {
	ns := normalizeAlphaNum(spoken)
	nc := normalizeAlphaNum(candidate)
	if ns == "" || nc == "" {
		return 0
	}
	if ns == nc {
		return 1.5
	}
	variants := buildSpokenVariants(ns)
	return wordSimilarityFast(ns, variants, nc, phoneticKey(nc), utf8.RuneCountInString(nc), 0)
}

type dictEntry struct {
	original   string
	norm       string
	pk         string
	runeLen    int
	wordCount  int
	isSubEntry bool
}

type dictIndex struct {
	entries      []dictEntry
	exactAll     map[string]dictEntry
	exactPrimary map[string]dictEntry
	maxWords     int
}

var (
	dictIndexMu   sync.RWMutex
	dictIndexHash uint64
	dictIndexLen  int
	dictIndexVal  *dictIndex
)

func hashDictWords(words []string) uint64 {
	h := fnv.New64a()
	for _, w := range words {
		_, _ = h.Write([]byte(w))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

func getDictIndex(dictWords []string) *dictIndex {
	if len(dictWords) == 0 {
		return &dictIndex{maxWords: 2}
	}
	h := hashDictWords(dictWords)
	dictIndexMu.RLock()
	if dictIndexVal != nil && dictIndexLen == len(dictWords) && dictIndexHash == h {
		idx := dictIndexVal
		dictIndexMu.RUnlock()
		return idx
	}
	dictIndexMu.RUnlock()

	entries, maxWords := buildDictEntries(dictWords)
	exactAll := make(map[string]dictEntry, len(entries))
	exactPrimary := make(map[string]dictEntry, len(entries))
	for _, e := range entries {
		if _, exists := exactAll[e.norm]; !exists {
			exactAll[e.norm] = e
		}
		if !e.isSubEntry {
			if _, exists := exactPrimary[e.norm]; !exists {
				exactPrimary[e.norm] = e
			}
		}
	}
	idx := &dictIndex{
		entries:      entries,
		exactAll:     exactAll,
		exactPrimary: exactPrimary,
		maxWords:     maxWords,
	}

	dictIndexMu.Lock()
	dictIndexHash = h
	dictIndexLen = len(dictWords)
	dictIndexVal = idx
	dictIndexMu.Unlock()
	return idx
}

func buildDictEntries(dictWords []string) (entries []dictEntry, maxWords int) {
	seen := make(map[string]struct{}, len(dictWords))
	entries = make([]dictEntry, 0, len(dictWords))
	addEntry := func(word string, isSub bool) {
		w := strings.TrimSpace(word)
		if w == "" {
			return
		}
		norm := normalizeAlphaNum(w)
		if norm == "" {
			return
		}
		if _, ok := seen[norm]; ok {
			return
		}
		seen[norm] = struct{}{}
		wc := len(strings.Fields(w))
		if wc > maxWords && !isSub {
			maxWords = wc
		}
		entries = append(entries, dictEntry{
			original:   w,
			norm:       norm,
			pk:         phoneticKey(norm),
			runeLen:    utf8.RuneCountInString(norm),
			wordCount:  wc,
			isSubEntry: isSub,
		})
	}

	// Add primary entries first so they win over derived sub-words
	for _, w := range dictWords {
		addEntry(w, false)
	}
	// Index individual words (>= 4 chars) inside multi-word dictionary entries
	for _, w := range dictWords {
		parts := strings.Fields(strings.TrimSpace(w))
		if len(parts) <= 1 {
			continue
		}
		for _, p := range parts {
			if utf8.RuneCountInString(normalizeAlphaNum(p)) >= 4 {
				addEntry(p, true)
			}
		}
	}
	if maxWords < 2 {
		maxWords = 2
	} else if maxWords > 4 {
		maxWords = 4
	}
	return entries, maxWords
}

// BuildWhisperInitialPrompt builds a compact, comma-separated bias prompt
// well within Whisper's 224-token ceiling.
func BuildWhisperInitialPrompt(dictWords []string, maxWords int) string {
	if len(dictWords) == 0 || maxWords <= 0 {
		return ""
	}
	var chosen []string
	totalLen := 0
	for _, w := range dictWords {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if len(chosen) >= maxWords || totalLen+len(w)+2 > 380 {
			break
		}
		chosen = append(chosen, w)
		totalLen += len(w) + 2
	}
	return strings.Join(chosen, ", ")
}

// BuildWhisperProsePrompt builds natural-prose conditioning for Whisper's initial_prompt
// using the actual preceding text from UI Automation + compact domain/personal vocabulary.
// Natural prose dramatically outperforms raw comma lists and avoids comma-list hallucinations.
func BuildWhisperProsePrompt(precedingText string, dictWords []string, maxWords int) string {
	var parts []string
	// Only include preceding text from the current unfinished line (no trailing newline)
	// capped at 80 runes so unrelated earlier paragraphs don't hijack Whisper's decoder.
	if precedingText != "" && !strings.HasSuffix(precedingText, "\n") && !strings.HasSuffix(precedingText, "\r") {
		if idx := strings.LastIndexAny(precedingText, "\r\n"); idx >= 0 {
			precedingText = precedingText[idx+1:]
		}
		if pre := strings.TrimSpace(precedingText); pre != "" {
			runes := []rune(pre)
			if len(runes) > 80 {
				pre = string(runes[len(runes)-80:])
				if sp := strings.IndexByte(pre, ' '); sp >= 0 && sp < 20 {
					pre = strings.TrimSpace(pre[sp+1:])
				}
			}
			if pre != "" {
				parts = append(parts, pre)
			}
		}
	}
	if terms := BuildWhisperInitialPrompt(dictWords, maxWords); terms != "" {
		// Natural comma-separated vocabulary hints without "Glossary: ... ." wrapper
		// so Whisper's decoder isn't nudged toward early sentence termination.
		parts = append(parts, terms)
	}
	return strings.Join(parts, " ")
}

var knownHallucinations = map[string]struct{}{
	"thank you":                           {},
	"thank you.":                          {},
	"thank you for watching":              {},
	"thank you for watching.":             {},
	"thanks for watching":                 {},
	"thanks for watching.":                {},
	"thank you very much":                 {},
	"thank you very much.":                {},
	"please subscribe":                    {},
	"like and subscribe":                  {},
	"subtitles by":                        {},
	"amara.org":                           {},
	"you":                                 {},
	"you.":                                {},
	"bye":                                 {},
	"bye.":                                {},
	"mbc":                                 {},
	"silence":                             {},
}

func isKnownHallucinationPhrase(text string) bool {
	low := strings.ToLower(strings.TrimSpace(text))
	if low == "" {
		return true
	}
	if _, ok := knownHallucinations[low]; ok {
		return true
	}
	return strings.Contains(low, "subtitles by") ||
		strings.Contains(low, "amara.org") ||
		strings.Contains(low, "thank you for watching") ||
		strings.Contains(low, "thanks for watching")
}

// SelectRelevantDictionaryWords returns up to maxCandidates dictionary entries
// that best match words or N-word phrases in text, keeping LLM prompts focused.
func SelectRelevantDictionaryWords(text string, dictWords []string, maxCandidates int) []string {
	if len(dictWords) == 0 {
		return nil
	}
	if maxCandidates <= 0 || len(dictWords) <= maxCandidates {
		return dictWords
	}
	return relevantSpellings(text, dictWords, maxCandidates)
}

func relevantSpellings(text string, dictWords []string, maxCandidates int) []string {
	rawTokens := strings.Fields(text)
	if len(rawTokens) == 0 || len(dictWords) == 0 {
		return nil
	}

	type windowPrep struct {
		norm     string
		variants []spokenVariant
	}
	seenWin := make(map[string]struct{}, len(rawTokens)*2)
	windows := make([]windowPrep, 0, len(rawTokens)*2)
	for i := range rawTokens {
		joined := ""
		for span := 0; span < 3 && i+span < len(rawTokens); span++ {
			clean := normalizeAlphaNum(rawTokens[i+span])
			if clean == "" {
				break
			}
			joined += clean
			if _, ok := seenWin[joined]; !ok {
				seenWin[joined] = struct{}{}
				windows = append(windows, windowPrep{
					norm:     joined,
					variants: buildSpokenVariants(joined),
				})
			}
		}
	}

	idx := getDictIndex(dictWords)

	type scored struct {
		word  string
		score float64
		idx   int
	}
	var results []scored
	for i, dw := range dictWords {
		dwTrim := strings.TrimSpace(dw)
		if dwTrim == "" {
			continue
		}
		norm := normalizeAlphaNum(dwTrim)
		if norm == "" {
			continue
		}
		var pk string
		var ncLen int
		if e, ok := idx.exactAll[norm]; ok {
			pk = e.pk
			ncLen = e.runeLen
		} else {
			pk = phoneticKey(norm)
			ncLen = utf8.RuneCountInString(norm)
		}

		best := 0.0
		if _, exact := seenWin[norm]; exact {
			best = 1.5
		} else {
			for _, w := range windows {
				minThresh := 0.70
				if best > minThresh {
					minThresh = best
				}
				if s := wordSimilarityFast(w.norm, w.variants, norm, pk, ncLen, minThresh); s > best {
					best = s
				}
			}
		}
		if best >= 0.70 {
			results = append(results, scored{word: dwTrim, score: best, idx: i})
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		return results[i].idx < results[j].idx
	})

	limit := maxCandidates
	if len(results) < limit {
		limit = len(results)
	}
	selected := make([]string, limit)
	for i := 0; i < limit; i++ {
		selected[i] = results[i].word
	}
	return selected
}

type PhoneticHint struct {
	Spoken    string
	Candidate string
}

// FindPhoneticHints identifies tokens in text that phonetically resemble
// dictionary entries (even if STT snapped them to a real English word).
func FindPhoneticHints(text string, dictWords []string, maxHints int) []PhoneticHint {
	if strings.TrimSpace(text) == "" || len(dictWords) == 0 || maxHints <= 0 {
		return nil
	}
	idx := getDictIndex(dictWords)
	if len(idx.entries) == 0 {
		return nil
	}

	tokens := strings.Fields(text)
	seenSpoken := make(map[string]struct{}, len(tokens))
	var hints []PhoneticHint

	for _, tok := range tokens {
		_, core, _ := splitPunctuation(tok)
		norm := normalizeAlphaNum(core)
		if utf8.RuneCountInString(norm) < 4 {
			continue
		}
		if _, ok := seenSpoken[norm]; ok {
			continue
		}
		// O(1) exact dictionary match check
		if _, exact := idx.exactAll[norm]; exact {
			continue
		}

		variants := buildSpokenVariants(norm)
		bestWord := ""
		bestScore := 0.72
		for _, e := range idx.entries {
			if e.runeLen < 4 {
				continue
			}
			sim := wordSimilarityFast(norm, variants, e.norm, e.pk, e.runeLen, bestScore)
			if sim > bestScore {
				bestScore = sim
				bestWord = e.original
			}
		}
		if bestWord != "" {
			seenSpoken[norm] = struct{}{}
			hints = append(hints, PhoneticHint{Spoken: core, Candidate: bestWord})
			if len(hints) >= maxHints {
				break
			}
		}
	}
	return hints
}

// FormatDictionaryLLMInstruction builds the dictionary section for LLM system
// prompts, combining top relevant words with explicit phonetic mismatch hints.
func FormatDictionaryLLMInstruction(text string, dictWords []string) string {
	if len(dictWords) == 0 {
		return ""
	}
	relevant := relevantSpellings(text, dictWords, 18)
	base := ""
	if len(relevant) > 0 {
		base = "\nPersonal spellings, only for matching speech: " + strings.Join(relevant, ", ") + ". Never insert unrelated terms."
	}
	hints := FindPhoneticHints(text, dictWords, 6)
	if len(hints) > 0 {
		var parts []string
		for _, h := range hints {
			parts = append(parts, fmt.Sprintf("%q -> %q", h.Spoken, h.Candidate))
		}
		base += fmt.Sprintf(" Likely misheard words to consider replacing if they fit the context: %s.", strings.Join(parts, ", "))
	}
	return base
}

func splitPunctuation(token string) (prefix, core, suffix string) {
	start := 0
	for start < len(token) {
		r, sz := utf8.DecodeRuneInString(token[start:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			break
		}
		start += sz
	}
	end := len(token)
	for end > start {
		r, sz := utf8.DecodeLastRuneInString(token[start:end])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			break
		}
		end -= sz
	}
	return token[:start], token[start:end], token[end:]
}

func isCommonEnglishWord(norm string) bool {
	_, ok := getCommonEnglishWords()[norm]
	return ok
}

// ApplyExactDictionaryPolish runs after LLM refinement to preserve exact
// dictionary casing and 2-4 word joined brand names (e.g. "Local flow" -> "LocalFlow").
func ApplyExactDictionaryPolish(text string, dictWords []string) string {
	if len(dictWords) == 0 {
		return text
	}
	idx := getDictIndex(dictWords)
	if len(idx.entries) == 0 {
		return text
	}
	return mapDictionaryLinesIdx(text, idx, polishExactLineIdx)
}

// Keep URLs, code identifiers, flags and numeric tokens out of fuzzy matching.
var dictionaryBarrier = regexp.MustCompile("\\S*(?:[0-9@_/\\\\]|--|[.][[:alnum:]]|[a-z][A-Z])\\S*|[\\t]+| {2,}")

// Never join paragraphs or interpret a phrase across a hard line break.
func mapDictionaryLinesIdx(text string, idx *dictIndex, transform func(string, *dictIndex) string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var result strings.Builder
		last := 0
		for _, bounds := range dictionaryBarrier.FindAllStringIndex(trimmed, -1) {
			part := trimmed[last:bounds[0]]
			core := strings.TrimSpace(part)
			if core != "" {
				part = strings.Replace(part, core, transform(core, idx), 1)
			}
			result.WriteString(part)
			result.WriteString(trimmed[bounds[0]:bounds[1]])
			last = bounds[1]
		}
		part := trimmed[last:]
		if core := strings.TrimSpace(part); core != "" {
			part = strings.Replace(part, core, transform(core, idx), 1)
		}
		result.WriteString(part)
		lines[i] = strings.Replace(line, trimmed, result.String(), 1)
	}
	return strings.Join(lines, "\n")
}

func polishExactLineIdx(text string, idx *dictIndex) string {
	if strings.TrimSpace(text) == "" || len(idx.entries) == 0 {
		return text
	}
	tokens := strings.Fields(text)
	out := make([]string, 0, len(tokens))

	for i := 0; i < len(tokens); i++ {
		matchedSpan := false
		for span := idx.maxWords; span >= 2; span-- {
			if i+span > len(tokens) {
				continue
			}
			pFirst, cFirst, sFirst := splitPunctuation(tokens[i])
			if sFirst != "" || cFirst == "" {
				continue
			}
			joined := normalizeAlphaNum(cFirst)
			validSpan := true
			lastSuffix := ""
			for k := 1; k < span; k++ {
				pk, ck, sk := splitPunctuation(tokens[i+k])
				if pk != "" || ck == "" || (k < span-1 && sk != "") {
					validSpan = false
					break
				}
				joined += normalizeAlphaNum(ck)
				lastSuffix = sk
			}
			if !validSpan {
				continue
			}
			if e, ok := idx.exactPrimary[joined]; ok {
				out = append(out, pFirst+e.original+lastSuffix)
				i += span - 1
				matchedSpan = true
				break
			}
		}
		if matchedSpan {
			continue
		}

		prefix, core, suffix := splitPunctuation(tokens[i])
		if core != "" {
			norm := normalizeAlphaNum(core)
			if e, ok := idx.exactAll[norm]; ok {
				out = append(out, prefix+e.original+suffix)
				continue
			}
		}
		out = append(out, tokens[i])
	}
	return strings.Join(out, " ")
}

// ApplyPhoneticDictionary applies safe, fast phonetic & fuzzy dictionary
// corrections before optional LLM refinement.
func ApplyPhoneticDictionary(text string, dictWords []string) string {
	return ApplyPhoneticDictionaryWithConfidence(text, dictWords, nil)
}

// ApplyPhoneticDictionaryWithConfidence uses calibrated per-word ASR confidence (when available)
// to lock high-confidence words against fuzzy drift while widening phonetic rescue on uncertain words.
func ApplyPhoneticDictionaryWithConfidence(text string, dictWords []string, cp *ConfidenceProfile) string {
	if len(dictWords) == 0 {
		return text
	}
	idx := getDictIndex(dictWords)
	if len(idx.entries) == 0 {
		return text
	}
	if !strings.Contains(text, "\n") {
		return polishPhoneticLineIdxConf(text, idx, cp)
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			lines[i] = polishPhoneticLineIdxConf(line, idx, cp)
		}
	}
	return strings.Join(lines, "\n")
}

func polishPhoneticLineIdx(text string, idx *dictIndex) string {
	return polishPhoneticLineIdxConf(text, idx, nil)
}

func polishPhoneticLineIdxConf(text string, idx *dictIndex, cp *ConfidenceProfile) string {
	if strings.TrimSpace(text) == "" || len(idx.entries) == 0 {
		return text
	}

	tokens := strings.Fields(text)
	out := make([]string, 0, len(tokens))

	for i := 0; i < len(tokens); i++ {
		// 1. Check N-word windows (from maxWords down to 2)
		matchedSpan := false
		for span := idx.maxWords; span >= 2; span-- {
			if i+span > len(tokens) {
				continue
			}
			pFirst, cFirst, sFirst := splitPunctuation(tokens[i])
			if sFirst != "" || cFirst == "" {
				continue
			}
			joined := normalizeAlphaNum(cFirst)
			validSpan := true
			lastSuffix := ""
			for k := 1; k < span; k++ {
				pk, ck, sk := splitPunctuation(tokens[i+k])
				if pk != "" || ck == "" || (k < span-1 && sk != "") {
					validSpan = false
					break
				}
				joined += normalizeAlphaNum(ck)
				lastSuffix = sk
			}
			if !validSpan {
				continue
			}

			// O(1) exact primary match (always enforce casing/spacing)
			if e, ok := idx.exactPrimary[joined]; ok {
				out = append(out, pFirst+e.original+lastSuffix)
				i += span - 1
				matchedSpan = true
				break
			}

			spanConf := cp.SpanConfidence(tokens, i, i+span)
			if cp.IsLocked(spanConf) {
				continue
			}
			uncertainBoost := 0.0
			if cp.IsUncertain(spanConf) {
				uncertainBoost = 0.4
			}

			jLen := utf8.RuneCountInString(joined)
			if jLen >= 6 {
				pkJoined := phoneticKey(joined)
				for _, e := range idx.entries {
					if e.isSubEntry {
						continue
					}
					if e.wordCount >= 2 || span == 2 {
						phoneticHit := pkJoined != "" && pkJoined == e.pk
						maxDist := 1.5 + uncertainBoost
						if phoneticHit {
							maxDist = 2.5 + uncertainBoost
						}
						wDist := weightedEditDistanceBounded(joined, e.norm, maxDist)
						if wDist <= maxDist {
							out = append(out, pFirst+e.original+lastSuffix)
							i += span - 1
							matchedSpan = true
							break
						}
					}
				}
			}
			if matchedSpan {
				break
			}
		}
		if matchedSpan {
			continue
		}

		// 2. Single-token match
		prefix, core, suffix := splitPunctuation(tokens[i])
		if core == "" {
			out = append(out, tokens[i])
			continue
		}

		normCore := normalizeAlphaNum(core)
		// O(1) exact normalized match -> always enforce dictionary casing
		if e, ok := idx.exactAll[normCore]; ok {
			out = append(out, prefix+e.original+suffix)
			continue
		}

		tokConf := cp.TokenConfidenceAt(tokens, i)
		// Lock high-confidence words against fuzzy phonetic overrides
		if cp.IsLocked(tokConf) {
			out = append(out, tokens[i])
			continue
		}

		coreLen := utf8.RuneCountInString(normCore)
		isCommon := isCommonEnglishWord(normCore)
		isUncertain := cp.IsUncertain(tokConf)
		if coreLen <= 3 || (isCommon && !isUncertain) {
			out = append(out, tokens[i])
			continue
		}

		variants := buildSpokenVariants(normCore)
		bestWord := ""
		bestScore := 0.0
		uncertainBoost := 0.0
		if isUncertain && !isCommon {
			uncertainBoost = 0.4
		}

		for _, e := range idx.entries {
			if e.runeLen <= 3 {
				continue
			}
			for _, v := range variants {
				phoneticMatch := v.pk != "" && v.pk == e.pk
				nearPhonetic := !phoneticMatch && v.pk != "" && e.pk != "" && editDistanceAtMost1(v.pk, e.pk)

				maxDist := 0.0
				if isCommon {
					// Uncertain common-word collision: only rescue on exact phonetic key + tight distance
					if phoneticMatch && v.runeLen >= 5 {
						maxDist = 1.4
					} else {
						continue
					}
				} else if phoneticMatch {
					maxDist = 2.2 + uncertainBoost
				} else if nearPhonetic && v.runeLen >= 5 {
					maxDist = 1.8 + uncertainBoost
				} else if v.runeLen >= 5 {
					maxDist = 1.2 + uncertainBoost
				} else {
					continue
				}

				wDist := weightedEditDistanceBounded(v.text, e.norm, maxDist)
				if wDist <= maxDist {
					score := wordSimilarityFast(normCore, variants, e.norm, e.pk, e.runeLen, bestScore)
					if score > bestScore {
						bestScore = score
						bestWord = e.original
					}
				}
			}
		}

		if bestWord != "" {
			out = append(out, prefix+bestWord+suffix)
		} else {
			out = append(out, tokens[i])
		}
	}

	return strings.Join(out, " ")
}
