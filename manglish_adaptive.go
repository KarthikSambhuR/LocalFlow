package main

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// englishLoanwordMLMap restores common English words that Malayalam ASR emits in
// Malayalam script so they are NEVER mangled into phonetic Manglish ("Ookke", "rady").
var englishLoanwordMLMap = map[string]string{
	"ഓക്കെ":      "okay",
	"ഓക്കേ":      "okay",
	"ഓകെ":        "okay",
	"റെഡി":       "ready",
	"റഡി":        "ready",
	"റിപ്പോർട്ട്": "report",
	"സോറി":       "sorry",
	"താങ്ക്സ്":    "thanks",
	"താങ്ക്യൂ":    "thank you",
	"പ്ലീസ്":     "please",
	"ഹലോ":        "hello",
	"ഹായ്":       "hi",
	"ഫയൽ":        "file",
	"ആപ്പ്":      "app",
	"മീറ്റിംഗ്":   "meeting",
	"മീറ്റിങ്":   "meeting",
	"പ്രോജക്റ്റ്": "project",
	"പ്രോജക്ട്":  "project",
	"മെസ്സേജ്":   "message",
	"പ്രോബ്ലം":   "problem",
	"ടൈപ്പ്":     "type",
	"സെലക്ട്":    "select",
	"സെലക്റ്റ്":  "select",
	"റഫ്":        "rough",
	"ടെസ്റ്റ്":    "test",
	"വർക്ക്":     "work",
	"പ്രോപ്പർ":   "proper",
	"കമ്പയർ":     "compare",
	"പ്രിഫറൻസ്":  "preference",
	"സ്പെല്ലിംഗ്": "spelling",
	"സ്പെല്ലിങ്": "spelling",
	"ഇംഗ്ലീഷ്":   "English",
	"മംഗ്ലീഷ്":   "Manglish",
	"വാട്സാപ്പ്": "WhatsApp",
	"വാട്സ്ആപ്പ്": "WhatsApp",
	"കമ്പ്യൂട്ടർ": "computer",
	"ലാപ്ടോപ്പ്": "laptop",
	"ഫോൺ":        "phone",
	"ഇമെയിൽ":     "email",
	"ലിങ്ക്":     "link",
	"അപ്ഡേറ്റ്":   "update",
	"ഡൗൺലോഡ്":    "download",
	"അപ്ലോഡ്":    "upload",
	"സെറ്റിംഗ്സ്": "settings",
	"മോഡൽ":       "model",
	"കോളേജ്":     "college",
	"ഓഫീസ്":      "office",
	"സ്കൂൾ":      "school",
	"ടൈം":        "time",
	"വീഡിയോ":     "video",
	"ഓഡിയോ":      "audio",
	"ഫോട്ടോ":      "photo",
	"കോൾ":        "call",
	"ചാറ്റ്":     "chat",
	"ഗ്രൂപ്പ്":   "group",
	"സെർവർ":      "server",
	"ഡേറ്റാബേസ്": "database",
	"ബഗ്":        "bug",
	"കോഡ്":       "code",
	"ഫീച്ചർ":     "feature",
	"ഡിസൈൻ":      "design",
	"സിസ്റ്റം":   "system",
	"പ്രോംപ്റ്റ്": "prompt",
}

// exactCompoundSplits breaks high-frequency Malayalam sandhi compounds that ASR
// glues together into natural chat word boundaries BEFORE transliteration.
var exactCompoundSplits = map[string][]string{
	"ഞാനിത്":           {"ഞാൻ", "ഇത്"},
	"ഞാനിപ്പോൾ":        {"ഞാൻ", "ഇപ്പോൾ"},
	"ഞാനിപ്പോ":         {"ഞാൻ", "ഇപ്പോ"},
	"എനിക്കിത്":        {"എനിക്ക്", "ഇത്"},
	"എനിക്കറിയില്ല":     {"എനിക്ക്", "അറിയില്ല"},
	"എനിക്കറിയാം":      {"എനിക്ക്", "അറിയാം"},
	"എനിക്കിഷ്ടമുള്ള":  {"എനിക്ക്", "ഇഷ്ടമുള്ള"},
	"എനിക്കിഷ്ടമാണ്":   {"എനിക്ക്", "ഇഷ്ടമാണ്"},
	"എനിക്കിഷ്ടപ്പെട്ടു": {"എനിക്ക്", "ഇഷ്ടപ്പെട്ടു"},
	"രീതിയിലല്ല":       {"രീതിയിൽ", "അല്ല"},
	"ഇങ്ങനെയൊന്നും":    {"ഇങ്ങനെ", "ഒന്നും"},
	"അങ്ങനെയൊന്നും":    {"അങ്ങനെ", "ഒന്നും"},
	"ആയിട്ടുള്ളൊരു":     {"ആയിട്ടുള്ള", "ഒരു"},
	"പറയാനുള്ളൂ":       {"പറയാൻ", "ഉള്ളൂ"},
	"പറയാനുള്ളു":       {"പറയാൻ", "ഉള്ളു"},
	"ചെയ്യാനുള്ളൂ":     {"ചെയ്യാൻ", "ഉള്ളൂ"},
	"കുഴപ്പമൊന്നുമില്ല": {"കുഴപ്പമില്ല"},
	"കുഴപ്പമൊന്നും":    {"കുഴപ്പം", "ഒന്നും"},
	"എന്തൊക്കെയാണു":    {"എന്തൊക്കെയാണ്"},
}

// splitMalayalamCompound splits sandhi-glued Malayalam compounds into natural chat
// tokens before transliteration so outputs read like "njan ith" / "parayunnath kond"
// instead of 16-letter glued strings like "njaanith" / "parayunnathukondu".
func splitMalayalamCompound(word string) []string {
	w := malayalamChilluReplacer.Replace(norm.NFC.String(word))
	if parts, ok := exactCompoundSplits[w]; ok {
		return parts
	}

	// General morphological suffix splits (safe, high-precision boundaries)
	// 1. "<stem>തുകൊണ്ട്" / "<stem>ത്കൊണ്ട്" -> "<stem>ത്" + "കൊണ്ട്"
	for _, sfx := range []string{"തുകൊണ്ട്", "ത്കൊണ്ട്", "തുകൊണ്ടു", "ത്കൊണ്ടു"} {
		if strings.HasSuffix(w, sfx) && len([]rune(w)) > len([]rune(sfx))+2 {
			stem := strings.TrimSuffix(w, sfx) + "ത്"
			return []string{stem, "കൊണ്ട്"}
		}
	}

	// 2. "<stem>യിലല്ല" / "<stem>ിലല്ല" -> "<stem>യിൽ"/"<stem>ിൽ" + "അല്ല"
	if strings.HasSuffix(w, "യിലല്ല") && len([]rune(w)) > 8 {
		return []string{strings.TrimSuffix(w, "യിലല്ല") + "യിൽ", "അല്ല"}
	}
	if strings.HasSuffix(w, "ിലല്ല") && len([]rune(w)) > 7 {
		return []string{strings.TrimSuffix(w, "ിലല്ല") + "ിൽ", "അല്ല"}
	}

	// 3. "<stem>ുള്ളൊരു" -> "<stem>ുള്ള" + "ഒരു"
	if strings.HasSuffix(w, "ുള്ളൊരു") && len([]rune(w)) > 9 {
		return []string{strings.TrimSuffix(w, "ുള്ളൊരു") + "ുള്ള", "ഒരു"}
	}

	// 4. "<stem>യൊന്നും" -> "<stem>" + "ഒന്നും"
	if strings.HasSuffix(w, "യൊന്നും") && len([]rune(w)) > 9 {
		return []string{strings.TrimSuffix(w, "യൊന്നും"), "ഒന്നും"}
	}

	// 5. Prefix "എനിക്കി" + rest (e.g. എനിക്കിഷ്ടം -> എനിക്ക് + ഇഷ്ടം)
	if strings.HasPrefix(w, "എനിക്കി") && len([]rune(w)) > 8 {
		rest := "ഇ" + strings.TrimPrefix(w, "എനിക്കി")
		return []string{"എനിക്ക്", rest}
	}

	// 6. Prefix "ഞാനി" + rest (e.g. ഞാനിവിടെ -> ഞാൻ + ഇവിടെ)
	if strings.HasPrefix(w, "ഞാനി") && len([]rune(w)) > 5 {
		rest := "ഇ" + strings.TrimPrefix(w, "ഞാനി")
		return []string{"ഞാൻ", rest}
	}

	return []string{w}
}

// colloquialManglishFixes maps overly formal or textbook transliterations to natural
// everyday Kerala chat Manglish when ColloquialShort is active.
var colloquialManglishFixes = map[string]string{
	"ippol":        "ippo",
	"eppam":        "ippo",
	"appol":        "appo",
	"eppol":        "eppo",
	"annittu":      "enitt",
	"ennittu":      "enitt",
	"ennitt":       "enitt",
	"cheyyukayilla": "cheyilla",
	"cheyyilla":    "cheyilla",
	"ariyilla":     "ariyilla",
	"parayanulloo": "parayanollu",
	"parayanullu":  "parayanollu",
	"maathram":     "mathram",
	"maathrame":    "mathrame",
	"kaaranam":     "karanam",
	"saadhanam":    "sadhanam",
	"njaan":        "njan",
	"ellaa":        "ella",
	"pookk":        "pokk",
	"ookke":        "okay",
	"rady":         "ready",
}

// applyAdaptiveStyleDNA applies the user's inferred 6-dimension Manglish Style DNA
// to any transliterated Manglish word (including unseen words from the neural decoder).
func applyAdaptiveStyleDNA(w string, style ManglishStyle) string {
	if w == "" {
		return w
	}
	low := strings.ToLower(w)

	// 1. Colloquial chat normalizations (e.g. ippol -> ippo, annittu -> enitt, cheyyukayilla -> cheyilla)
	if style.ColloquialShort {
		if repl, ok := colloquialManglishFixes[low]; ok {
			w = repl
			low = repl
		}
	}

	// 1b. Restore Manglish/English stem spellings even with attached Malayalam suffixes
	//     ("mangleeshil" -> "Manglishil", "engleeshilottakkumbam" -> "Englishilottakkumbam")
	if strings.HasPrefix(low, "mangleesh") {
		w = "Manglish" + w[len("mangleesh"):]
		low = strings.ToLower(w)
	} else if strings.HasPrefix(low, "engleesh") {
		w = "English" + w[len("engleesh"):]
		low = strings.ToLower(w)
	}

	// 2. Collapse textbook doubled vowels (aa -> a, oo -> o) when user prefers single vowels
	if !style.DoubleLongA && len(w) >= 4 {
		// Preserve intentional standalone "aa" or "aan" / "koode" / "koodi" / "nool" / "pookkal"
		if low != "aa" && low != "aan" && !strings.Contains(low, "kood") && !strings.Contains(low, "school") {
			w = strings.ReplaceAll(w, "aa", "a")
		}
		if strings.HasSuffix(w, "oo") && len(w) >= 5 {
			w = w[:len(w)-1]
		}
		if strings.Contains(w, "ookk") {
			w = strings.ReplaceAll(w, "ookk", "okk")
		}
	}

	// 3. Generalized trailing -u drop (samvruthokaram ്):
	//    parayunnathu -> parayunnath, kondu -> kond, nokkiyittu -> nokkiyitt, cheyyumennu -> cheyyumenn
	if style.DropTrailingU && len(w) >= 4 && strings.HasSuffix(w, "u") {
		switch {
		case strings.HasSuffix(w, "nathu"), strings.HasSuffix(w, "yathu"), strings.HasSuffix(w, "athu"), strings.HasSuffix(w, "ithu"):
			w = w[:len(w)-1]
		case strings.HasSuffix(w, "kondu"), strings.HasSuffix(w, "undu"), strings.HasSuffix(w, "ondu"):
			w = w[:len(w)-1]
		case strings.HasSuffix(w, "yittu"), strings.HasSuffix(w, "nittu"), strings.HasSuffix(w, "kittu"), strings.HasSuffix(w, "ttu") && len(w) >= 6:
			w = w[:len(w)-1]
		case strings.HasSuffix(w, "mennu"), strings.HasSuffix(w, "thennu"), strings.HasSuffix(w, "ennu"):
			w = w[:len(w)-1]
		case strings.HasSuffix(w, "ichu") && len(w) >= 7:
			// e.g. shradhichu -> shradhich / sredich
			w = w[:len(w)-1]
		}
	}

	// 4. Single final k (enikk -> enik, namukk -> namuk, avalkk -> avalk)
	if style.SingleFinalK && strings.HasSuffix(w, "kk") && len(w) >= 4 {
		w = w[:len(w)-1]
	}

	// 5. Relax medial geminates when user's examples show casual single consonants
	if style.RelaxGeminates {
		switch w {
		case "thanne":
			w = "thane"
		case "ayakkum":
			w = "ayakum"
		case "shradhich", "shradhichu":
			w = "sredich"
		}
	}

	return w
}

// GuardManglishLLMOutput protects Malayalam-origin Manglish tokens from LLM English
// hallucinations (e.g. "Machane" -> "Machine", "njan" -> "I") while allowing the LLM
// to fix English ASR mistakes ("rough fighter" -> "rough ayitt", "saying does" -> "saying this"),
// remove stutters, and improve punctuation.
func GuardManglishLLMOutput(preLLM, postLLM string, malayalamOrigin map[string]bool) string {
	if strings.TrimSpace(postLLM) == "" || len(malayalamOrigin) == 0 {
		return postLLM
	}

	preToks := strings.Fields(preLLM)
	postToks := strings.Fields(postLLM)
	if len(preToks) == 0 || len(postToks) == 0 {
		return postLLM
	}

	// Safety 1: If the LLM dropped more than 35% of the transcript, reject rewrite completely.
	if len(postToks)*100 < len(preToks)*65 {
		return preLLM
	}

	// Safety 2: Check whether the LLM translated or hallucinated a protected Manglish word
	// into a known English lookalike when token counts align closely.
	normTok := func(s string) string {
		_, core, _ := splitOuterPunct(s)
		return strings.ToLower(core)
	}

	// Common English hallucination / broken-suffix traps for Manglish tokens
	hallucinationTraps := map[string]bool{
		"machine": true, "machines": true, "orange": true, "satan": true,
		"malayalamil": true,
		"i": true, "you": true, "he": true, "she": true, "they": true,
		"because": true, "yesterday": true, "tomorrow": true, "today": true,
	}

	// Count how many protected Manglish tokens survived (exact or close edit distance <= 2)
	survived := 0
	totalProtected := 0
	for _, pt := range preToks {
		k := normTok(pt)
		if !malayalamOrigin[k] {
			continue
		}
		totalProtected++
		found := false
		for _, qt := range postToks {
			qk := normTok(qt)
			if qk == k || (len(k) >= 4 && len(qk) >= 4 && manglishEditDist(k, qk) <= 2 && !hallucinationTraps[qk]) {
				found = true
				break
			}
		}
		if found {
			survived++
		}
	}

	// If the LLM translated away >30% of the Manglish words, fall back to preLLM cleanly.
	if totalProtected >= 3 && survived*100 < totalProtected*70 {
		return preLLM
	}

	// Token-level veto for 1:1 hallucination swaps (e.g. Machane -> Machine)
	if len(preToks) == len(postToks) {
		for i := range postToks {
			pk := normTok(preToks[i])
			qk := normTok(postToks[i])
			if malayalamOrigin[pk] && pk != qk && hallucinationTraps[qk] {
				preP, _, sufP := splitOuterPunct(postToks[i])
				_, origCore, _ := splitOuterPunct(preToks[i])
				postToks[i] = preP + origCore + sufP
			}
		}
		return strings.Join(postToks, " ")
	}

	return postLLM
}

func manglishEditDist(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if unicode.ToLower(ra[i-1]) == unicode.ToLower(rb[j-1]) {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
