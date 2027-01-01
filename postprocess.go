package main

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	fillerRe         = regexp.MustCompile(`(?i)(?:^|\s)(?:uh+|um+|erm+)[,.]?(?:\s|$)`)
	scratchThatRe    = regexp.MustCompile(`(?i)(?:^|[.!?]\s+|,\s*)[^.!?\n]*?\b(?:scratch that|actually no|wait no)[,.]?\s*`)
	newParagraphRe   = regexp.MustCompile(`(?i)\s*\bnew paragraph\b[.,]?\s*`)
	newLineRe        = regexp.MustCompile(`(?i)\s*\bnew line\b[.,]?\s*`)
	bulletPointRe    = regexp.MustCompile(`(?i)\s*\bbullet point\b[.,]?\s*`)
	camelCaseCmdRe   = regexp.MustCompile(`(?i)\bcamel case[ \t]+([a-z]+(?:[ \t]+[a-z]+){1,4})\b`)
	snakeCaseCmdRe   = regexp.MustCompile(`(?i)\bsnake case[ \t]+([a-z]+(?:[ \t]+[a-z]+){1,4})\b`)
	multiSpaceLineRe = regexp.MustCompile(`[ \t]{2,}`)
	spaceBeforePncRe = regexp.MustCompile(`\s+([,.!?;:])`)
	ellipsisLowerRe  = regexp.MustCompile(`(?:\.{2,}|…)+([ \t]+)(\p{Ll})`)
	ellipsisOtherRe      = regexp.MustCompile(`(?:\.{2,}|…)+`)
	dupPunctRe           = regexp.MustCompile(`([,.!?])[,.]+`)
	manglishHyphenSufRe  = regexp.MustCompile(`([A-Za-z0-9]+)[ \t]+-[ \t]+([\x{0D00}-\x{0D7F}]+)`)
	manglishSpacedDashRe = regexp.MustCompile(`([A-Za-z0-9]+)-[ \t]+([\x{0D00}-\x{0D7F}]+)`)
)

// ApplyNonLLMPostProcess runs a fast (<1ms) deterministic accuracy & polish pipeline
// that works completely without an LLM:
//  1. Spoken self-corrections ("scratch that")
//  2. Standalone filler removal ("uh", "um", "erm")
//  3. Immediate 1-word & 2-word stutter deduplication ("I I think" -> "I think")
//  4. Spoken formatting commands ("new line", "new paragraph", "bullet point", "camel case", "snake case")
//  5. Deterministic Inverse Text Normalization (numbers, currencies, times, emails, CLI flags)
//  6. Context-aware homophone & compound tech-term disambiguation
//  7. Sentence-start capitalization
func ApplyNonLLMPostProcess(text string, appCategory string) string {
	text = ApplyScriptSpacingGuard(text)
	if text == "" {
		return ""
	}

	// 1. Spoken self-correction ("meet at 3, scratch that, 4 pm" -> "4 pm" / preserves earlier sentences)
	if strings.Contains(strings.ToLower(text), "scratch that") ||
		strings.Contains(strings.ToLower(text), "actually no") ||
		strings.Contains(strings.ToLower(text), "wait no") {
		text = scratchThatRe.ReplaceAllStringFunc(text, func(m string) string {
			// Preserve sentence boundary if the match started after ". " / "! " / "? "
			trimmed := strings.TrimLeft(m, " ")
			if len(trimmed) > 0 && (trimmed[0] == '.' || trimmed[0] == '!' || trimmed[0] == '?') {
				return string(trimmed[0]) + " "
			}
			return " "
		})
	}

	// 2. Standalone filler words ("um", "uh", "erm")
	for i := 0; i < 3; i++ {
		next := fillerRe.ReplaceAllString(text, " ")
		if next == text {
			break
		}
		text = next
	}

	// 3. Spoken formatting commands
	text = newParagraphRe.ReplaceAllString(text, "\n\n")
	text = newLineRe.ReplaceAllString(text, "\n")
	text = bulletPointRe.ReplaceAllString(text, "\n- ")
	text = camelCaseCmdRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := camelCaseCmdRe.FindStringSubmatch(m)
		if len(sub) != 2 {
			return m
		}
		words := strings.Fields(strings.ToLower(sub[1]))
		if len(words) == 0 {
			return m
		}
		var sb strings.Builder
		sb.WriteString(words[0])
		for _, w := range words[1:] {
			sb.WriteString(capitalizeFirst(w))
		}
		return sb.String()
	})
	text = snakeCaseCmdRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := snakeCaseCmdRe.FindStringSubmatch(m)
		if len(sub) != 2 {
			return m
		}
		return strings.Join(strings.Fields(strings.ToLower(sub[1])), "_")
	})

	// 4. Stutter deduplication (1-word and 2-word immediate repeats)
	text = removeImmediateStutters(text)

	// 5. Deterministic ITN
	text = ApplyDeterministicITN(text, appCategory)

	// 6. Lightweight context-aware homophone & compound tech disambiguator
	text = disambiguateHomophones(text, appCategory)

	// 7. Clean excessive dots/ellipses (e.g. TinyASR "..." pause tokens), stray trailing quotes (e.g. ".'"), Manglish suffix hyphens, L1 script spacing, and sentence-start capitalization
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = cleanExcessiveDots(line)
		line = stripStrayTrailingQuotes(line)
		line = manglishHyphenSufRe.ReplaceAllString(line, "$1-$2")
		line = manglishSpacedDashRe.ReplaceAllString(line, "$1-$2")
		line = ApplyScriptSpacingGuard(line)
		lines[i] = capitalizeSentenceStarts(strings.TrimSpace(line))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// stripStrayTrailingQuotes removes unmatched trailing apostrophes/single quotes
// (such as TinyASR's occasional "പറയുന്നത്.'" or "done.'") while preserving balanced
// quoted phrases and mid-word contractions like "don't".
func stripStrayTrailingQuotes(s string) string {
	s = strings.TrimSpace(s)
	for len(s) > 0 {
		last := s[len(s)-1]
		isTrailingSingle := last == '\'' || strings.HasSuffix(s, "\u2019") || strings.HasSuffix(s, "\u2018")
		if !isTrailingSingle {
			break
		}
		// Trim the trailing quote candidate
		trimmed := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, "\u2019"), "\u2018"), "'")
		// Count standalone opening quotes (start of string or preceded by whitespace/open-paren)
		openQuotes := 0
		prevSpace := true
		for _, r := range trimmed {
			if (r == '\'' || r == '\u2018') && prevSpace {
				openQuotes++
			}
			prevSpace = unicode.IsSpace(r) || r == '(' || r == '[' || r == '"'
		}
		if openQuotes > 0 {
			// There is a matching opening quote on this line; keep the closing quote
			break
		}
		s = strings.TrimSpace(trimmed)
	}
	return s
}

// cleanExcessiveDots collapses spammy ellipses ("...", "..", "…") emitted by ASR models
// like TinyASR into clean punctuation ("," before a lowercase continuation, "." otherwise)
// and removes duplicate adjacent punctuation like ",." or "?.".
func cleanExcessiveDots(s string) string {
	if !strings.Contains(s, "..") && !strings.Contains(s, "…") {
		return dupPunctRe.ReplaceAllString(s, "$1")
	}
	// Mid-sentence pause followed by a lowercase word -> comma
	s = ellipsisLowerRe.ReplaceAllString(s, ",$1$2")
	// Remaining ellipses -> single period
	s = ellipsisOtherRe.ReplaceAllString(s, ".")
	// Collapse any leftover double punctuation (e.g. ",." -> ",", "?." -> "?")
	s = dupPunctRe.ReplaceAllString(s, "$1")
	return s
}

func removeImmediateStutters(text string) string {
	lines := strings.Split(text, "\n")
	for li, line := range lines {
		tokens := strings.Fields(line)
		if len(tokens) < 2 {
			continue
		}
		out := make([]string, 0, len(tokens))
		for i := 0; i < len(tokens); i++ {
			// Check 2-word stutter: "we should we should"
			if i+3 < len(tokens) {
				a0, a1 := normalizeAlphaNum(tokens[i]), normalizeAlphaNum(tokens[i+1])
				b0, b1 := normalizeAlphaNum(tokens[i+2]), normalizeAlphaNum(tokens[i+3])
				if a0 != "" && a1 != "" && a0 == b0 && a1 == b1 && !strings.HasSuffix(tokens[i+1], ".") {
					i++ // skip first copy's 2nd word on next iteration; emit 2nd copy
					continue
				}
			}
			// Check 1-word stutter: "I I think", "the the model"
			if len(out) > 0 {
				prevNorm := normalizeAlphaNum(out[len(out)-1])
				currNorm := normalizeAlphaNum(tokens[i])
				// Preserve intentional numeric repeats or "had had" / "that that"
				if prevNorm != "" && prevNorm == currNorm &&
					prevNorm != "had" && prevNorm != "that" &&
					!strings.HasSuffix(out[len(out)-1], ".") && !strings.HasSuffix(out[len(out)-1], "?") && !strings.HasSuffix(out[len(out)-1], "!") {
					// Keep trailing punctuation if the duplicate carried it
					_, _, suf := splitPunctuation(tokens[i])
					if suf != "" && !strings.HasSuffix(out[len(out)-1], suf) {
						out[len(out)-1] += suf
					}
					continue
				}
			}
			out = append(out, tokens[i])
		}
		lines[li] = strings.Join(out, " ")
	}
	return strings.Join(lines, "\n")
}

type phraseReplace struct {
	re   *regexp.Regexp
	repl string
	dev  bool
}

var homophoneRules = []phraseReplace{
	// High-confidence compound tech terms frequently split by ASR
	{re: regexp.MustCompile(`(?i)\bpie\s+torch\b`), repl: "PyTorch"},
	{re: regexp.MustCompile(`(?i)\btype\s+script\b`), repl: "TypeScript"},
	{re: regexp.MustCompile(`(?i)\bjava\s+script\b`), repl: "JavaScript"},
	{re: regexp.MustCompile(`(?i)\bpost\s+gres(?:ql)?\b`), repl: "PostgreSQL"},
	{re: regexp.MustCompile(`(?i)\bgit\s+hub\b`), repl: "GitHub"},
	{re: regexp.MustCompile(`(?i)\bgit\s+lab\b`), repl: "GitLab"},
	{re: regexp.MustCompile(`(?i)\bopen\s+ai\b`), repl: "OpenAI"},
	{re: regexp.MustCompile(`(?i)\bchat\s+gpt\b`), repl: "ChatGPT"},
	{re: regexp.MustCompile(`(?i)\bweb\s+socket\b`), repl: "WebSocket"},
	{re: regexp.MustCompile(`(?i)\bweb\s+view\s*2\b`), repl: "WebView2"},
	{re: regexp.MustCompile(`(?i)\bdirect\s+ml\b`), repl: "DirectML"},
	{re: regexp.MustCompile(`(?i)\bsequel\s+(query|queries|database|table|tables|server|lite|injection|join)\b`), repl: "SQL $1"},
	{re: regexp.MustCompile(`(?i)\bsequel\b`), repl: "SQL", dev: true},
	// High-confidence English bigram grammar disambiguators
	{re: regexp.MustCompile(`\byour\s+(welcome|right|wrong|going|doing|looking|working)\b`), repl: "you're $1"},
	{re: regexp.MustCompile(`\bYour\s+(welcome|right|wrong|going|doing|looking|working)\b`), repl: "You're $1"},
	{re: regexp.MustCompile(`\bits\s+(a|an|the|not|been|going|really|very|already|working)\b`), repl: "it's $1"},
	{re: regexp.MustCompile(`\bIts\s+(a|an|the|not|been|going|really|very|already|working)\b`), repl: "It's $1"},
	{re: regexp.MustCompile(`\btheir\s+(is|are|was|were)\b`), repl: "there $1"},
	{re: regexp.MustCompile(`\bTheir\s+(is|are|was|were)\b`), repl: "There $1"},
}

// Contextual "eye" -> "I" disambiguator: fixes homophone collapse in small multilingual
// ASR packs (e.g. "eye think", "eye guess", "eye speaking") while protecting anatomical
// noun phrases ("my eye", "the eye", "an eye", "left/right eye").
var (
	eyePronounRe = regexp.MustCompile(`(?i)\b(my|the|an|one|left|right|each|every|his|her|your|our|their|good|bad|blind|naked|third|evil|red|dry|sore|pink|black|blue|brown|green|glass|bulls?|bird'?s?)\s+eye\b|\beye\s+(am|was|have|had|will|would|can|could|should|shall|might|must|do|did|don't|didn't|won't|can't|couldn't|wouldn't|shouldn't|think|thought|guess|mean|meant|know|knew|want|wanted|need|needed|like|liked|love|loved|just|also|still|only|really|actually|literally|probably|always|never|usually|often|sometimes|speaking|saying|trying|going|doing|working|using|getting|making|taking|looking|seeing|feeling|talking|typing|testing|running|building|checking|said|told|got|felt|saw|heard|found|made|took|gave|went|came|tried|used|noticed|believe|hope|remember|wonder|prefer|agree|suppose|assume|expect)\b`)
)

func disambiguateHomophones(text string, appCategory string) string {
	isDev := appCategory == "dev"
	for _, r := range homophoneRules {
		if r.dev && !isDev {
			continue
		}
		text = r.re.ReplaceAllString(text, r.repl)
	}
	if strings.Contains(strings.ToLower(text), "eye") {
		text = eyePronounRe.ReplaceAllStringFunc(text, func(m string) string {
			sub := eyePronounRe.FindStringSubmatch(m)
			// If group 1 matched (determiner/adjective before "eye"), preserve anatomical "eye"
			if len(sub) >= 3 && sub[1] != "" {
				return m
			}
			if len(sub) >= 3 && sub[2] != "" {
				return "I " + sub[2]
			}
			return m
		})
	}
	return text
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func capitalizeSentenceStarts(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	capNext := true
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if capNext && unicode.IsLetter(r) {
			// Preserve explicit code identifiers (camelCase like getUserId, snake_case like max_retry_count)
			isCodeToken := false
			for j := i + 1; j < len(runes) && !unicode.IsSpace(runes[j]); j++ {
				if unicode.IsUpper(runes[j]) || runes[j] == '_' {
					isCodeToken = true
					break
				}
			}
			if !isCodeToken {
				runes[i] = unicode.ToUpper(r)
			}
			capNext = false
			continue
		}
		if r == '.' || r == '!' || r == '?' {
			// Only capitalize after sentence punctuation followed by whitespace (avoid foo.bar)
			if i+1 < len(runes) && unicode.IsSpace(runes[i+1]) {
				capNext = true
			}
		} else if r == '\n' {
			capNext = true
		} else if !unicode.IsSpace(r) && r != '-' && r != '"' && r != '\'' && r != '(' {
			capNext = false
		}
	}
	return string(runes)
}
