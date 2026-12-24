package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	itnEmailRe   = regexp.MustCompile(`(?i)\b([a-z0-9][a-z0-9._-]{0,30})\s+at\s+([a-z0-9-]+)\s+dot\s+(com|org|net|io|dev|ai|co|edu|gov|in)\b`)
	itnTimeRe    = regexp.MustCompile(`(?i)\b(one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|1[0-2]|[1-9])(?:\s+(thirty|fifteen|forty[- ]five|oh\s+[a-z]+|[0-5][0-9]))?\s+(a\.?m\.?|p\.?m\.?)\b`)
	itnDecimalRe = regexp.MustCompile(`(?i)\b(zero|one|two|three|four|five|six|seven|eight|nine|\d+)\s+point\s+((?:zero|oh|one|two|three|four|five|six|seven|eight|nine|\d)(?:\s+(?:zero|oh|one|two|three|four|five|six|seven|eight|nine|\d)){0,5})\b`)
	itnFlagRe    = regexp.MustCompile(`(?i)\bdash\s+dash\s+([a-z][a-z0-9]{1,20}(?:\s+[a-z][a-z0-9]{1,15})?)\b`)
	itnPathRe    = regexp.MustCompile(`(?i)\bslash\s+([a-z0-9._-]+(?:\s+slash\s+[a-z0-9._-]+)+)\b`)
)

var itnSmallNums = map[string]int{
	"zero": 0, "oh": 0, "one": 1, "two": 2, "three": 3, "four": 4,
	"five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
	"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14,
	"fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19,
}

var itnTens = map[string]int{
	"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50,
	"sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90,
}

var itnScales = map[string]int{
	"hundred":  100,
	"thousand": 1000,
	"million":  1000000,
}

var itnCurrencySuffix = map[string]string{
	"dollar": "$", "dollars": "$",
	"rupee": "₹", "rupees": "₹",
	"euro": "€", "euros": "€",
	"pound": "£", "pounds": "£",
}

// ApplyDeterministicITN performs fast (<0.5ms) rule-based Inverse Text Normalization:
// emails, decimals, times, currencies, percentages, compound numbers, and (in dev mode)
// spoken CLI flags and slash paths — with zero LLM calls.
func ApplyDeterministicITN(text string, appCategory string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}

	// 1. Spoken emails: "karthik at gmail dot com" -> "karthik@gmail.com"
	text = itnEmailRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := itnEmailRe.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		return strings.ToLower(sub[1] + "@" + sub[2] + "." + sub[3])
	})

	// 2. Spoken times: "three thirty pm" -> "3:30 PM", "ten am" -> "10 AM"
	text = itnTimeRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := itnTimeRe.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		hr, ok := parseSimpleNumWord(sub[1])
		if !ok || hr < 1 || hr > 12 {
			return m
		}
		ampm := strings.ToUpper(strings.ReplaceAll(sub[3], ".", ""))
		minRaw := strings.TrimSpace(strings.ToLower(sub[2]))
		if minRaw == "" {
			return fmt.Sprintf("%d %s", hr, ampm)
		}
		minVal, okMin := parseMinuteWord(minRaw)
		if !okMin || minVal < 0 || minVal > 59 {
			return m
		}
		return fmt.Sprintf("%d:%02d %s", hr, minVal, ampm)
	})

	// 3. Spoken decimals: "three point one four" -> "3.14"
	text = itnDecimalRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := itnDecimalRe.FindStringSubmatch(m)
		if len(sub) != 3 {
			return m
		}
		whole, ok := parseSimpleNumWord(sub[1])
		if !ok {
			return m
		}
		var frac strings.Builder
		for _, tok := range strings.Fields(strings.ToLower(sub[2])) {
			d, okD := parseSimpleNumWord(tok)
			if !okD || d < 0 || d > 9 {
				return m
			}
			frac.WriteByte(byte('0' + d))
		}
		if frac.Len() == 0 {
			return m
		}
		return fmt.Sprintf("%d.%s", whole, frac.String())
	})

	// 4. Dev-mode CLI flags & slash paths
	if appCategory == "dev" {
		text = itnFlagRe.ReplaceAllStringFunc(text, func(m string) string {
			sub := itnFlagRe.FindStringSubmatch(m)
			if len(sub) != 2 {
				return m
			}
			flag := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(sub[1])), " ", "-")
			return "--" + flag
		})
		text = itnPathRe.ReplaceAllStringFunc(text, func(m string) string {
			sub := itnPathRe.FindStringSubmatch(m)
			if len(sub) != 2 {
				return m
			}
			parts := regexp.MustCompile(`(?i)\s+slash\s+`).Split(sub[1], -1)
			return "/" + strings.Join(parts, "/")
		})
	}

	// 5. Compound numbers, currencies ("fifty dollars" -> "$50"), and percentages ("twenty percent" -> "20%")
	text = normalizeSpokenNumbersAndUnits(text)
	return text
}

func parseSimpleNumWord(s string) (int, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	if n, ok := itnSmallNums[s]; ok {
		return n, true
	}
	if n, ok := itnTens[s]; ok {
		return n, true
	}
	return 0, false
}

func parseMinuteWord(s string) (int, bool) {
	if s == "thirty" {
		return 30, true
	}
	if s == "fifteen" {
		return 15, true
	}
	if s == "forty five" || s == "forty-five" {
		return 45, true
	}
	if strings.HasPrefix(s, "oh ") {
		return parseSimpleNumWord(strings.TrimPrefix(s, "oh "))
	}
	return parseSimpleNumWord(s)
}

func normalizeSpokenNumbersAndUnits(text string) string {
	lines := strings.Split(text, "\n")
	for li, line := range lines {
		tokens := strings.Fields(line)
		if len(tokens) == 0 {
			continue
		}
		out := make([]string, 0, len(tokens))
		for i := 0; i < len(tokens); {
			val, consumed, hasPunct, trailPunct, leadPunct := parseNumberSpan(tokens, i)
			if consumed == 0 {
				out = append(out, tokens[i])
				i++
				continue
			}

			// Check if immediately followed by currency or "percent"
			if !hasPunct && i+consumed < len(tokens) {
				nextPre, nextCore, nextSuf := splitPunctuation(tokens[i+consumed])
				nextLow := strings.ToLower(nextCore)
				if nextPre == "" {
					if sym, isCurr := itnCurrencySuffix[nextLow]; isCurr {
						out = append(out, fmt.Sprintf("%s%s%d%s", leadPunct, sym, val, nextSuf))
						i += consumed + 1
						continue
					}
					if nextLow == "percent" {
						out = append(out, fmt.Sprintf("%s%d%%%s", leadPunct, val, nextSuf))
						i += consumed + 1
						continue
					}
				}
			}

			// Convert multi-word spoken numbers (e.g. "twenty five" -> "25", "two hundred" -> "200")
			// Leave single small prose numbers ("one", "two") alone unless paired with a unit above.
			if consumed >= 2 {
				out = append(out, fmt.Sprintf("%s%d%s", leadPunct, val, trailPunct))
				i += consumed
				continue
			}

			out = append(out, tokens[i])
			i++
		}
		lines[li] = strings.Join(out, " ")
	}
	return strings.Join(lines, "\n")
}

func parseNumberSpan(tokens []string, start int) (val int, consumed int, hasPunct bool, trailPunct string, leadPunct string) {
	current := 0
	total := 0
	count := 0
	for i := start; i < len(tokens); i++ {
		pre, core, suf := splitPunctuation(tokens[i])
		if i > start && pre != "" {
			break
		}
		low := strings.ToLower(core)
		if low == "and" && count > 0 && i+1 < len(tokens) {
			// Allow "two hundred and fifty"
			_, nextCore, _ := splitPunctuation(tokens[i+1])
			nextLow := strings.ToLower(nextCore)
			_, isS := itnSmallNums[nextLow]
			_, isT := itnTens[nextLow]
			if isS || isT {
				count++
				continue
			}
			break
		}
		if n, ok := itnSmallNums[low]; ok {
			if i == start {
				leadPunct = pre
			}
			current += n
			count++
		} else if n, ok := itnTens[low]; ok {
			if i == start {
				leadPunct = pre
			}
			current += n
			count++
		} else if scale, ok := itnScales[low]; ok && count > 0 {
			if current == 0 {
				current = 1
			}
			if scale == 100 {
				current *= 100
			} else {
				total += current * scale
				current = 0
			}
			count++
		} else if n, err := strconv.Atoi(core); err == nil && count == 0 {
			leadPunct = pre
			current = n
			count = 1
		} else {
			break
		}
		if suf != "" {
			hasPunct = true
			trailPunct = suf
			break
		}
	}
	if count == 0 {
		return 0, 0, false, "", ""
	}
	return total + current, count, hasPunct, trailPunct, leadPunct
}
