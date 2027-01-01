package main

import (
	"regexp"
	"strings"
	"unicode"
)

// AppliedLearnedRule records a rule that fired during ApplyLearnedPersonalization
// so negative feedback (user reverting B -> A) can immediately auto-unlearn it.
type AppliedLearnedRule struct {
	RuleID    int
	WrongText string
	RightText string
}

type editHunk struct {
	Wrong    string
	Right    string
	PrevWord string
	NextWord string
}

var pureNumberOrDateRe = regexp.MustCompile(`^(?:\d+(?:[.,:/-]\d+)*|monday|tuesday|wednesday|thursday|friday|saturday|sunday|january|february|march|april|may|june|july|august|september|october|november|december|today|tomorrow|yesterday)$`)

// LearnFromEdit diffs the text LocalFlow pasted/saved against what the user edited it to,
// detects negative feedback (auto-unlearning reverted rules), records per-app style signals,
// and persists high-precision acoustic/casing/context corrections.
func LearnFromEdit(pasted, edited, appCategory, source string, appliedRules []AppliedLearnedRule) int {
	pastedTrim := strings.TrimSpace(pasted)
	editedTrim := strings.TrimSpace(edited)
	if pastedTrim == "" || editedTrim == "" || pastedTrim == editedTrim {
		// Unchanged text in chat/etc. reinforces keeping current trailing punctuation style.
		if pastedTrim != "" && pastedTrim == editedTrim && appCategory != "" && strings.HasSuffix(pastedTrim, ".") {
			RecordStyleSignal(appCategory, "trailing_period", false)
		}
		return 0
	}

	// 1. Check for negative feedback (auto-unlearn): if user reverted an auto-applied rule B -> A, disable it!
	if len(appliedRules) > 0 {
		editedLow := strings.ToLower(editedTrim)
		for _, ar := range appliedRules {
			wrongLow := strings.ToLower(strings.TrimSpace(ar.WrongText))
			rightLow := strings.ToLower(strings.TrimSpace(ar.RightText))
			if wrongLow != "" && rightLow != "" && wrongLow != rightLow {
				if strings.Contains(editedLow, wrongLow) && !strings.Contains(editedLow, rightLow) {
					_ = DisableLearnedCorrectionByID(ar.RuleID)
				}
			}
		}
	}

	// 2. Detect per-app style preferences:
	// (a) Trailing period stripped in chat/etc.
	if appCategory != "" && strings.HasSuffix(pastedTrim, ".") && !strings.HasSuffix(editedTrim, ".") {
		if strings.TrimSuffix(pastedTrim, ".") == editedTrim {
			RecordStyleSignal(appCategory, "trailing_period", true)
			return 0
		}
	}
	// (b) Opening capital letter lowercased in casual chat ("Hey there" -> "hey there")
	if appCategory == "chat" {
		pRunes := []rune(pastedTrim)
		eRunes := []rune(editedTrim)
		if len(pRunes) >= 2 && len(pRunes) == len(eRunes) &&
			unicode.IsUpper(pRunes[0]) && unicode.ToLower(pRunes[0]) == eRunes[0] &&
			string(pRunes[1:]) == string(eRunes[1:]) {
			RecordStyleSignal(appCategory, "lowercase_opening", true)
			return 0
		}
	}

	// 3. Extract word-level replacement hunks via LCS alignment
	hunks := extractEditHunks(pastedTrim, editedTrim)
	if len(hunks) == 0 {
		return 0
	}

	// Reject wholesale rewrites (>60% of tokens replaced means user rewrote their thought)
	pTokens := strings.Fields(pastedTrim)
	replacedWords := 0
	for _, h := range hunks {
		replacedWords += len(strings.Fields(h.Wrong))
	}
	if len(pTokens) >= 5 && float64(replacedWords)/float64(len(pTokens)) > 0.60 {
		return 0
	}

	learnedCount := 0
	for _, h := range hunks {
		if learnClassifiedHunk(h, appCategory, source) {
			learnedCount++
		}
	}
	return learnedCount
}

func learnClassifiedHunk(h editHunk, appCategory, source string) bool {
	wrong := strings.TrimSpace(h.Wrong)
	right := strings.TrimSpace(h.Right)
	if wrong == "" || right == "" || wrong == right {
		return false
	}
	// Strip outer sentence punctuation from both single-word and multi-word hunks
	// (e.g. "Shambhwar." -> "Sambhu R." cleanly learns "Shambhwar" -> "Sambhu R")
	wPre, wCore, wSuf := splitPunctuation(wrong)
	rPre, rCore, rSuf := splitPunctuation(right)
	if wPre == rPre {
		wrong = strings.TrimPrefix(wrong, wPre)
		right = strings.TrimPrefix(right, rPre)
	}
	if wSuf == rSuf && wSuf != "" {
		wrong = strings.TrimSuffix(wrong, wSuf)
		right = strings.TrimSuffix(right, rSuf)
	} else if len(strings.Fields(wrong)) == 1 && len(strings.Fields(right)) == 1 {
		wrong = wCore
		right = rCore
	}
	wrong = strings.TrimSpace(wrong)
	right = strings.TrimSpace(right)
	if wrong == "" || right == "" || wrong == right {
		return false
	}

	wNorm := normalizeAlphaNum(wrong)
	rNorm := normalizeAlphaNum(right)
	if len(wNorm) < 2 || len(rNorm) < 2 {
		return false
	}

	// Reject pure number/day/month mind-changes ("3" -> "4", "Monday" -> "Tuesday")
	if pureNumberOrDateRe.MatchString(wNorm) && pureNumberOrDateRe.MatchString(rNorm) && wNorm != rNorm {
		return false
	}

	isHistory := source == "history"
	isCasingOrSpacing := wNorm == rNorm
	sim := wordSimilarity(wrong, right)
	wIsCommon := isCommonEnglishWord(wNorm) && len(strings.Fields(wrong)) == 1

	// Classification logic:
	// 1. Casing / compound / spacing fix ("local flow" -> "LocalFlow", "pytorch" -> "PyTorch"):
	//    Always instant-learn globally!
	if isCasingOrSpacing {
		return UpsertLearnedCorrection(wrong, right, "", "", "", source, 0.92, true) == nil
	}

	// 2. High phonetic similarity (>= 0.68) or History UI ground truth:
	if sim >= 0.68 || (isHistory && sim >= 0.42) {
		if wIsCommon {
			// Common English word mishearing (e.g. "shampoo" -> "Sambhu", "sequel" -> "SQL"):
			// Scope by app_category AND/OR bigram context so we never corrupt normal English!
			scopeCat := appCategory
			prevScope := h.PrevWord
			nextScope := h.NextWord
			if prevScope != "" || nextScope != "" {
				// Store bigram-scoped rule (instant if high sim or history)
				_ = UpsertLearnedCorrection(wrong, right, "", prevScope, nextScope, source, 0.85, isHistory || sim >= 0.75)
			}
			if scopeCat != "" {
				return UpsertLearnedCorrection(wrong, right, scopeCat, "", "", source, 0.72, isHistory) == nil
			}
			return prevScope != "" || nextScope != ""
		}
		// Uncommon/non-dictionary word mishearing ("kubernetis" -> "Kubernetes", "sambhoor" -> "Sambhu"):
		// Safe to learn globally immediately!
		return UpsertLearnedCorrection(wrong, right, "", "", "", source, 0.88, true) == nil
	}

	// 3. Moderate phonetic similarity (0.45..0.67) — requires 2 confirmations (unless History)
	if sim >= 0.45 {
		scopeCat := ""
		if wIsCommon {
			scopeCat = appCategory
			if scopeCat == "" && h.PrevWord == "" && h.NextWord == "" {
				return false
			}
		}
		return UpsertLearnedCorrection(wrong, right, scopeCat, h.PrevWord, h.NextWord, source, 0.60, false) == nil
	}

	// 4. Low phonetic similarity (< 0.45): likely a mind-change ("red" -> "blue") -> reject!
	return false
}

// extractEditHunks aligns words of pasted and edited using LCS and returns
// localized replacement hunks (1..3 words -> 1..3 words) with surrounding bigram context.
func extractEditHunks(pasted, edited string) []editHunk {
	a := strings.Fields(pasted)
	b := strings.Fields(edited)
	n, m := len(a), len(b)
	if n == 0 || m == 0 || n > 300 || m > 300 {
		return nil
	}

	// Exact-match LCS table (case-sensitive so casing edits are captured as replacements!)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	type op struct {
		kind byte // '=', '-', '+'
		word string
	}
	var ops []op
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, op{'=', a[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			ops = append(ops, op{'-', a[i]})
			i++
		} else {
			ops = append(ops, op{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, op{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, op{'+', b[j]})
	}

	// Group contiguous non-equal ops into replacement hunks, ignoring pure insertions/deletions.
	var hunks []editHunk
	for idx := 0; idx < len(ops); {
		if ops[idx].kind == '=' {
			idx++
			continue
		}
		prevWord := ""
		if idx > 0 && ops[idx-1].kind == '=' {
			prevWord = normalizeAlphaNum(ops[idx-1].word)
		}
		var delWords, addWords []string
		for idx < len(ops) && ops[idx].kind != '=' {
			if ops[idx].kind == '-' {
				delWords = append(delWords, ops[idx].word)
			} else {
				addWords = append(addWords, ops[idx].word)
			}
			idx++
		}
		nextWord := ""
		if idx < len(ops) && ops[idx].kind == '=' {
			nextWord = normalizeAlphaNum(ops[idx].word)
		}

		// Keep focused 1..3 word replacements only (ignores appended sentences & large deletions)
		if len(delWords) >= 1 && len(delWords) <= 3 && len(addWords) >= 1 && len(addWords) <= 3 {
			hunks = append(hunks, editHunk{
				Wrong:    strings.Join(delWords, " "),
				Right:    strings.Join(addWords, " "),
				PrevWord: prevWord,
				NextWord: nextWord,
			})
		}
	}
	return hunks
}

// ApplyLearnedPersonalization applies auto-enabled learned corrections (<50 us via O(1) map)
// respecting global, app-category, and bigram context scopes, plus learned per-app style rules.
func ApplyLearnedPersonalization(text string, appCategory string) (string, []AppliedLearnedRule) {
	return ApplyLearnedPersonalizationWithConfidence(text, appCategory, nil)
}

// ApplyLearnedPersonalizationWithConfidence uses calibrated per-word ASR confidence to protect
// high-confidence words from fuzzy phonetic-cluster generalization while always applying exact rules.
func ApplyLearnedPersonalizationWithConfidence(text string, appCategory string, cp *ConfidenceProfile) (string, []AppliedLearnedRule) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	ensureLearningCacheLoaded()

	learningCacheMu.RLock()
	byWrong := learnedByWrongNorm
	byPK := learnedByPhoneticKey
	maxWords := learnedMaxWrongWords
	style := learnedStyleCache[appCategory]
	learningCacheMu.RUnlock()

	var applied []AppliedLearnedRule
	if len(byWrong) > 0 || len(byPK) > 0 {
		lines := strings.Split(text, "\n")
		for li, line := range lines {
			tokens := strings.Fields(line)
			if len(tokens) == 0 {
				continue
			}
			out := make([]string, 0, len(tokens))
			for i := 0; i < len(tokens); i++ {
				prevNorm := ""
				if len(out) > 0 {
					prevNorm = normalizeAlphaNum(out[len(out)-1])
				}

				matched := false
				for span := maxWords; span >= 1; span-- {
					if i+span > len(tokens) {
						continue
					}
					pFirst, cFirst, sFirst := splitPunctuation(tokens[i])
					if cFirst == "" || (span > 1 && sFirst != "") {
						continue
					}
					joined := normalizeAlphaNum(cFirst)
					lastSuffix := sFirst
					valid := true
					for k := 1; k < span; k++ {
						pk, ck, sk := splitPunctuation(tokens[i+k])
						if pk != "" || ck == "" || (k < span-1 && sk != "") {
							valid = false
							break
						}
						joined += normalizeAlphaNum(ck)
						lastSuffix = sk
					}
					if !valid || joined == "" {
						continue
					}

					nextNorm := ""
					if i+span < len(tokens) {
						nextNorm = normalizeAlphaNum(tokens[i+span])
					}

					var best *LearnedCorrection
					if cands, ok := byWrong[joined]; ok && len(cands) > 0 {
						best = pickBestLearnedRule(cands, appCategory, prevNorm, nextNorm)
					} else if span == 1 && len(joined) >= 5 && !isCommonEnglishWord(joined) && len(byPK) > 0 && !cp.IsLocked(cp.TokenConfidenceAt(tokens, i)) {
						// Phonetic cluster generalization: skip locked high-confidence words to avoid false drift
						if pk := phoneticKey(joined); len(pk) >= 3 {
							if pkCands, ok := byPK[pk[:3]]; ok && len(pkCands) > 0 {
								best = pickBestPhoneticLearnedRule(joined, pkCands, appCategory, prevNorm, nextNorm)
							}
						}
					}

					if best != nil {
						origSpan := strings.Join(tokens[i:i+span], " ")
						replacement := pFirst + best.RightText + lastSuffix
						if replacement != origSpan {
							applied = append(applied, AppliedLearnedRule{
								RuleID:    best.ID,
								WrongText: origSpan,
								RightText: best.RightText,
							})
						}
						out = append(out, replacement)
						i += span - 1
						matched = true
						break
					}
				}
				if !matched {
					out = append(out, tokens[i])
				}
			}
			lines[li] = strings.Join(out, " ")
		}
		text = strings.Join(lines, "\n")
	}

	// Apply learned per-app style preferences
	if style.StripTrailingPeriod && strings.HasSuffix(text, ".") && !strings.HasSuffix(text, "...") {
		text = strings.TrimSuffix(text, ".")
	}
	if style.LowercaseOpening && appCategory == "chat" {
		text = maybeLowercaseFirstWord(text, nil, nil)
	}

	return text, applied
}

func pickBestPhoneticLearnedRule(spokenNorm string, cands []LearnedCorrection, appCategory, prevNorm, nextNorm string) *LearnedCorrection {
	var best *LearnedCorrection
	bestSim := 0.72
	for i := range cands {
		c := &cands[i]
		if !c.AutoApply {
			continue
		}
		if c.AppCategory != "" && c.AppCategory != appCategory {
			continue
		}
		if c.PrevWord != "" && c.PrevWord != prevNorm {
			continue
		}
		if c.NextWord != "" && c.NextWord != nextNorm {
			continue
		}
		if weightedEditDistanceBounded(spokenNorm, c.WrongNorm, 2.0) <= 2.0 {
			if sim := wordSimilarity(spokenNorm, c.WrongNorm); sim > bestSim {
				bestSim = sim
				best = c
			}
		}
	}
	return best
}

func pickBestLearnedRule(cands []LearnedCorrection, appCategory, prevNorm, nextNorm string) *LearnedCorrection {
	var best *LearnedCorrection
	bestPriority := -1

	for i := range cands {
		c := &cands[i]
		if !c.AutoApply {
			continue
		}
		// Check app-category constraint
		if c.AppCategory != "" && c.AppCategory != appCategory {
			continue
		}
		// Check bigram context constraints
		if c.PrevWord != "" && c.PrevWord != prevNorm {
			continue
		}
		if c.NextWord != "" && c.NextWord != nextNorm {
			continue
		}
		// More specific matches win (bigram + app > bigram > app > global)
		prio := 0
		if c.AppCategory != "" {
			prio += 1
		}
		if c.PrevWord != "" {
			prio += 2
		}
		if c.NextWord != "" {
			prio += 2
		}
		if prio > bestPriority || (prio == bestPriority && (best == nil || c.Confidence > best.Confidence)) {
			bestPriority = prio
			best = c
		}
	}
	return best
}
