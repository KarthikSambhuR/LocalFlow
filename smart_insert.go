package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ApplySmartInsertion adapts the final transcript to the exact cursor context
// captured via Windows UI Automation:
//  1. Deduplicates an accidental repeated joining word at the caret seam
//  2. Auto-lowercases the opening word when inserting mid-sentence (preserving "I",
//     acronyms, dictionary terms, and screen-harvested proper nouns)
//  3. Auto-prepends a space when the character immediately before the caret needs separation
func ApplySmartInsertion(text string, screen ScreenContext, dictWords []string) string {
	if text == "" || screen.CharsBeforeCaret == "" {
		return text
	}

	// 1. Seam word deduplication: if preceding text ends with "and " and transcript starts with "and ..."
	if pre := strings.TrimSpace(screen.PrecedingText); pre != "" {
		preFields := strings.Fields(pre)
		txtFields := strings.Fields(text)
		if len(preFields) > 0 && len(txtFields) >= 2 {
			lastPre := normalizeAlphaNum(preFields[len(preFields)-1])
			firstTxt := normalizeAlphaNum(txtFields[0])
			if lastPre != "" && lastPre == firstTxt && !strings.HasSuffix(preFields[len(preFields)-1], ".") {
				// Strip the duplicate leading word from text
				idx := strings.Index(text, txtFields[0])
				if idx >= 0 {
					text = strings.TrimLeft(text[idx+len(txtFields[0]):], " \t")
				}
			}
		}
	}
	if text == "" {
		return ""
	}

	before := screen.CharsBeforeCaret
	trimmedBefore := strings.TrimRight(before, " \t")

	// 2. Mid-sentence auto-lowercasing:
	// If there is non-whitespace before the caret and it does NOT end with sentence-ending punctuation
	// ('.', '!', '?', '\n', '\r') or opening brackets, we are inserting mid-sentence.
	if trimmedBefore != "" {
		lastNonSpace, _ := utf8.DecodeLastRuneInString(trimmedBefore)
		isSentenceBoundary := lastNonSpace == '.' || lastNonSpace == '!' || lastNonSpace == '?' ||
			lastNonSpace == '\n' || lastNonSpace == '\r' || lastNonSpace == ':'
		if !isSentenceBoundary && (unicode.IsLetter(lastNonSpace) || unicode.IsDigit(lastNonSpace) || lastNonSpace == ',' || lastNonSpace == ';') {
			text = maybeLowercaseFirstWord(text, screen.ScreenTerms, dictWords)
		}
	}

	// 3. Auto-spacing: prepend a space if the char right before caret is word/closing-punct
	// and the transcript starts with a word/opening-punct (not punctuation like ',' or '.').
	lastChar, _ := utf8.DecodeLastRuneInString(before)
	firstChar, _ := utf8.DecodeRuneInString(text)
	needsSpaceBefore := unicode.IsLetter(lastChar) || unicode.IsDigit(lastChar) ||
		lastChar == '.' || lastChar == ',' || lastChar == '!' || lastChar == '?' ||
		lastChar == ';' || lastChar == ':' || lastChar == ')' || lastChar == ']'
	startsWithPunctOrSpace := unicode.IsSpace(firstChar) ||
		firstChar == '.' || firstChar == ',' || firstChar == '!' || firstChar == '?' ||
		firstChar == ';' || firstChar == ':' || firstChar == ')' || firstChar == ']'

	if needsSpaceBefore && !startsWithPunctOrSpace {
		text = " " + text
	}

	return text
}

func maybeLowercaseFirstWord(text string, screenTerms []string, dictWords []string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return text
	}
	first := fields[0]
	pre, core, _ := splitPunctuation(first)
	if pre != "" || core == "" {
		return text
	}
	runes := []rune(core)
	if !unicode.IsUpper(runes[0]) {
		return text
	}
	// Preserve "I" and contractions like "I'm", "I'll", "I've", "I'd"
	if core == "I" || strings.HasPrefix(core, "I'") {
		return text
	}
	// Preserve acronyms / camelCase (e.g. "API", "SQL", "LocalFlow", "GitHub")
	for _, r := range runes[1:] {
		if unicode.IsUpper(r) {
			return text
		}
	}
	norm := normalizeAlphaNum(core)
	// Preserve personal dictionary words and screen-harvested proper nouns
	for _, dw := range dictWords {
		if normalizeAlphaNum(dw) == norm {
			return text
		}
	}
	for _, st := range screenTerms {
		if normalizeAlphaNum(st) == norm {
			return text
		}
	}
	// Only lowercase if it's a known common English word (preserves unindexed proper names like "Karthik")
	if !isCommonEnglishWord(norm) {
		return text
	}

	runes[0] = unicode.ToLower(runes[0])
	lowerFirst := string(runes)
	return lowerFirst + text[len(core):]
}
