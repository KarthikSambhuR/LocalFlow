package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ApplySmartInsertion prepares the final transcript for pasting:
//  1. Deduplicates an accidental repeated joining word at the caret seam
//  2. Preserves the transcript's opening capitalization (matching what the UI shows)
//  3. Never prepends a leading space; instead appends a trailing space so consecutive
//     dictations separate naturally without leaving an empty space at the start.
func ApplySmartInsertion(text string, screen ScreenContext, dictWords []string) string {
	text = strings.TrimLeft(text, " \t")
	if text == "" {
		return ""
	}

	// 1. Seam word deduplication: if preceding text ends with "and " and transcript starts with "and ..."
	if screen.CharsBeforeCaret != "" {
		if pre := strings.TrimSpace(screen.PrecedingText); pre != "" {
			preFields := strings.Fields(pre)
			txtFields := strings.Fields(text)
			if len(preFields) > 0 && len(txtFields) >= 2 {
				lastPre := normalizeAlphaNum(preFields[len(preFields)-1])
				firstTxt := normalizeAlphaNum(txtFields[0])
				if lastPre != "" && lastPre == firstTxt && !strings.HasSuffix(preFields[len(preFields)-1], ".") {
					idx := strings.Index(text, txtFields[0])
					if idx >= 0 {
						text = strings.TrimLeft(text[idx+len(txtFields[0]):], " \t")
					}
				}
			}
		}
	}
	if text == "" {
		return ""
	}

	// 2. Append a single trailing space instead of a leading space (unless already ending in whitespace/newline)
	lastRune, _ := utf8.DecodeLastRuneInString(text)
	if !unicode.IsSpace(lastRune) {
		text += " "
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
