package main

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ManglishStyle captures a user's personal 6-dimension Manglish typing DNA inferred
// from their ManglishExample1..5 sentences (and optional self-learning overrides).
type ManglishStyle struct {
	DropTrailingU   bool // true: "enikk", "ath", "kond", "varunnath" | false: "enikku", "athu", "kondu"
	DoubleLongA     bool // true: "naale", "varaan", "kaaryam" | false: "nale", "varan", "karyam"
	SingleFinalK    bool // true: "enik", "namuk" | false: "enikk", "namukk"
	ColloquialShort bool // true: "ippo", "enitt", "cheyilla" | false: "ippol", "ennittu", "cheyyukayilla"
	RelaxGeminates  bool // true: "thane", "ayakum", "sredich" | false: "thanne", "ayakkum"
	SplitCompounds  bool // true: split glued Malayalam sandhi compounds ("njan ith", "reethiyil alla")
}

// DefaultManglishStyle returns the most common casual WhatsApp/chat Manglish accent.
func DefaultManglishStyle() ManglishStyle {
	return ManglishStyle{
		DropTrailingU:   true,
		DoubleLongA:     false,
		SingleFinalK:    false,
		ColloquialShort: true,
		RelaxGeminates:  false,
		SplitCompounds:  true,
	}
}

// InferManglishStyle analyzes the user's ManglishExample1..5 to learn their personal typing DNA.
func InferManglishStyle(cfg Config) ManglishStyle {
	all := strings.ToLower(strings.Join([]string{
		cfg.ManglishExample1,
		cfg.ManglishExample2,
		cfg.ManglishExample3,
		cfg.ManglishExample4,
		cfg.ManglishExample5,
	}, " "))
	if strings.TrimSpace(all) == "" {
		return DefaultManglishStyle()
	}

	words := strings.FieldsFunc(all, func(r rune) bool { return !unicode.IsLetter(r) })
	style := DefaultManglishStyle()

	var dropU, keepU int
	var dblA, sglA int
	var sglK, dblK int
	var casualGem, strictGem int

	for _, w := range words {
		switch w {
		case "enth", "enik", "enikk", "ath", "ith", "und", "ond", "aan", "ann", "inn", "namuk", "namukk", "avalk", "avalkk", "kond", "varunnath", "nokkiyitt":
			dropU++
		case "enthu", "enikku", "athu", "ithu", "undu", "aanu", "innu", "namukku", "avalkku", "kondu", "varunnathu", "nokkiyittu":
			keepU++
		}
		switch w {
		case "naale", "varaan", "kaaryam", "njaan", "cheyyaan", "pokaan", "povaan", "maathram", "aayirunnu", "saadhanam":
			dblA++
		case "nale", "varan", "karyam", "njan", "cheyyan", "pokan", "povan", "mathram", "ayirunnu", "sadhanam":
			sglA++
		}
		switch w {
		case "enik", "namuk", "avalk", "avank":
			sglK++
		case "enikk", "namukk", "avalkk", "avankk":
			dblK++
		}
		switch w {
		case "thane", "ayakum", "sredich", "sughavano", "varunundo", "manasilayilla", "manasilayi":
			casualGem++
		case "thanne", "ayakkum", "shradhichu", "sukhamano", "varunnundo", "manassilayilla":
			strictGem++
		}
	}

	if keepU > dropU {
		style.DropTrailingU = false
	} else if dropU > keepU {
		style.DropTrailingU = true
	}
	if dblA > sglA {
		style.DoubleLongA = true
	} else if sglA > dblA {
		style.DoubleLongA = false
	}
	if sglK > dblK {
		style.SingleFinalK = true
	}
	if casualGem > strictGem {
		style.RelaxGeminates = true
	}
	return style
}

// High-frequency conversational Malayalam -> natural Manglish lexicon.
// Covers pronouns, auxiliaries, verbs, connectors, question words, and everyday chat words
// so common speech never looks like robotic academic ISO transliteration.
var conversationalManglishLexicon = map[string]string{
	// Pronouns & possessives
	"ഞാൻ":     "njan",
	"എന്റെ":    "ente",
	"എനിക്ക്":  "enikk",
	"എന്നെ":    "enne",
	"എന്നോട്":  "ennod",
	"നമ്മൾ":    "nammal",
	"നമ്മുടെ":  "nammude",
	"നമുക്ക്":  "namukk",
	"ഞങ്ങൾ":    "njangal",
	"ഞങ്ങളുടെ": "njangalude",
	"നീ":       "nee",
	"നിന്റെ":   "ninte",
	"നിനക്ക്":  "ninakk",
	"നിന്നെ":   "ninne",
	"നിങ്ങൾ":   "ningal",
	"നിങ്ങളുടെ": "ningalude",
	"നിങ്ങൾക്ക്": "ningalkk",
	"അവൻ":      "avan",
	"അവന്റെ":   "avante",
	"അവന്":     "avanu",
	"അവൾ":      "aval",
	"അവളുടെ":   "avalude",
	"അവൾക്ക്":  "avalkk",
	"അവർ":      "avar",
	"അവരുടെ":   "avarude",
	"അവർക്ക്":  "avarkk",
	"ഇത്":      "ith",
	"അത്":      "ath",
	"ഇതിൽ":     "ithil",
	"അതിൽ":     "athil",
	"ഇതിന്റെ":  "ithinte",
	"അതിന്റെ":  "athinte",
	"ഇതിന്":    "ithinu",
	"അതിന്":    "athinu",
	"ഇവിടെ":    "ivide",
	"അവിടെ":    "avide",
	"എവിടെ":    "evide",
	"ആര്":      "aaru",
	"ആരാണ്":    "aaranu",
	"ആർക്ക്":  "aarkk",

	// Question words & connectors
	"എന്ത്":     "enth",
	"എന്താ":     "entha",
	"എന്താണ്":   "enthanu",
	"എന്തൊക്കെ": "enthokke",
	"എന്തായാലും": "enthayalum",
	"എങ്ങനെ":    "engane",
	"എങ്ങനെയാണ്": "enganeyanu",
	"എപ്പോൾ":    "eppol",
	"എപ്പോഴാ":   "eppozha",
	"ഇപ്പോൾ":    "ippol",
	"ഇപ്പോ":     "ippo",
	"അപ്പോൾ":    "appol",
	"അപ്പോ":     "appo",
	"എന്തുകൊണ്ട്": "enthukond",
	"പക്ഷേ":     "pakshe",
	"പക്ഷെ":     "pakshe",
	"അല്ലെങ്കിൽ": "allengil",
	"അതുകൊണ്ട്": "athukond",
	"എങ്കിൽ":    "engil",
	"എന്നാൽ":    "ennal",
	"എന്ന്":     "enn",
	"എന്നു":     "enn",
	"എന്നാണ്":   "ennanu",
	"എന്നൊരു":   "ennoru",
	"കൂടെ":      "koode",
	"വേണ്ടി":    "vendi",
	"കുറിച്ച്":  "kurich",
	"മാത്രം":    "mathram",
	"പിന്നെ":    "pinne",
	"വീണ്ടും":   "veendum",
	"ഇനി":       "ini",
	"തന്നെ":     "thanne",
	"പോലെ":      "pole",
	"മുമ്പ്":    "mumb",
	"ശേഷം":      "shesham",
	"ഇടയ്ക്ക്":  "idaykk",
	"വെച്ച്":    "vech",
	"കൊണ്ട്":    "kond",

	// Core verbs, auxiliaries & negations
	"ആണ്":       "aanu",
	"ആണോ":       "aano",
	"ആയിരുന്നു": "ayirunnu",
	"ആയി":       "ayi",
	"ആയിരിക്കും": "ayirikkum",
	"ആകും":      "aakum",
	"ആകാം":      "aakam",
	"ഉണ്ട്":     "und",
	"ഉണ്ടോ":     "undo",
	"ഉണ്ടായിരുന്നു": "undayirunnu",
	"ഉണ്ടാകും":  "undakum",
	"ഇല്ല":      "illa",
	"ഇല്ലേ":     "ille",
	"ഇല്ലായിരുന്നു": "illayirunnu",
	"അല്ല":      "alla",
	"അല്ലേ":     "alle",
	"അതെ":       "athe",
	"വേണം":      "venam",
	"വേണോ":      "veno",
	"വേണ്ട":     "venda",
	"മതി":       "mathi",
	"പറ്റും":    "pattum",
	"പറ്റില്ല":  "pattilla",
	"കഴിയും":    "kazhiyum",
	"കഴിയില്ല":  "kazhiyilla",
	"ചെയ്യാൻ":   "cheyyan",
	"ചെയ്യാം":   "cheyyam",
	"ചെയ്യുന്നു": "cheyyunnu",
	"ചെയ്തു":    "cheythu",
	"ചെയ്തിട്ടുണ്ട്": "cheythittund",
	"ചെയ്തിരുന്നു": "cheythirunnu",
	"ചെയ്യണം":   "cheyyanam",
	"ചെയ്യുന്നത്": "cheyyunnath",
	"പറഞ്ഞു":    "paranju",
	"പറയാം":     "parayam",
	"പറയാൻ":     "parayan",
	"പറയുന്നു":  "parayunnu",
	"പറയുന്നത്": "parayunnath",
	"പറഞ്ഞുകൊണ്ടിരിക്കുകയാണ്": "paranjukondirikkukayanu",
	"കഴിഞ്ഞു":   "kazhinju",
	"കഴിഞ്ഞാൽ":  "kazhinjal",
	"പോകാം":     "pokam",
	"പോകാൻ":     "pokan",
	"പോകുന്നു":  "pokunnu",
	"പോയി":      "poyi",
	"പോകണം":     "pokanam",
	"വരാം":      "varam",
	"വരാൻ":      "varan",
	"വരുന്നു":   "varunnu",
	"വന്നു":     "vannu",
	"വരണം":      "varanam",
	"കാണാം":     "kanam",
	"കണ്ടു":     "kandu",
	"നോക്കാം":   "nokkam",
	"നോക്ക്":    "nokk",
	"നോക്കൂ":    "nokku",
	"തരാം":      "tharam",
	"തരുമോ":     "tharumo",
	"അയച്ചു":    "ayachu",
	"അയക്കാം":   "ayakkam",
	"കിട്ടി":    "kitti",
	"കിട്ടും":   "kittum",
	"കിട്ടില്ല":  "kittilla",
	"അറിയാം":    "ariyam",
	"അറിയില്ല":  "ariyilla",
	"മനസ്സിലായി": "manasilayi",
	"മനസ്സിലായില്ല": "manasilayilla",
	"തോന്നുന്നു": "thonnunnu",
	"തോന്നി":    "thonni",

	// Everyday words, time & numbers
	"ഇന്ന്":     "inn",
	"നാളെ":      "nale",
	"ഇന്നലെ":    "innale",
	"രാവിലെ":    "ravile",
	"വൈകിട്ട്":  "vaikitt",
	"രാത്രി":    "rathri",
	"സമയം":      "samayam",
	"ദിവസം":     "divasam",
	"ആഴ്ച":      "azhcha",
	"മാസം":      "masam",
	"വർഷം":      "varsham",
	"ഒരു":       "oru",
	"ഒന്ന്":     "onn",
	"രണ്ട്":     "rand",
	"രണ്ടു":     "rand",
	"മൂന്ന്":    "moonn",
	"നാല്":      "naal",
	"അഞ്ച്":     "anch",
	"പത്ത്":     "path",
	"നല്ല":      "nalla",
	"നല്ലത്":    "nallath",
	"കുഴപ്പമില്ല": "kuzhappamilla",
	"ശരി":       "sheri",
	"ശരിയാണ്":   "sheriyanu",
	"കാര്യം":    "karyam",
	"പേര്":      "peru",
	"വീട്":      "veed",
	"വീട്ടിൽ":  "veetil",
	"സുഖമാണോ":   "sukhamano",
	"സുഖം":      "sukham",
	"മലയാളം":    "malayalam",
	"മലയാളത്തിൽ": "malayalathil",
	"ഹിന്ദി":    "hindi",
	"തമിഴ്":     "tamil",
	"വളരെ":      "valare",
	"കുറച്ച്":   "kurach",
	"ഒരുപാട്":   "orupad",
	"എല്ലാം":    "ellam",
	"ആദ്യം":     "adyam",
	"അവസാനം":    "avasanam",
}

// Malayalam vowel signs & independent vowels (conversational single-vowel preference)
var mlIndepVowels = map[rune]string{
	'അ': "a", 'ആ': "aa", 'ഇ': "i", 'ഈ': "ee", 'ഉ': "u", 'ഊ': "oo",
	'ഋ': "ri", 'എ': "e", 'ഏ': "e", 'ഐ': "ai", 'ഒ': "o", 'ഓ': "o", 'ഔ': "au",
}

var mlVowelSigns = map[rune]string{
	'ാ': "a", 'ി': "i", 'ീ': "ee", 'ു': "u", 'ൂ': "oo",
	'ൃ': "ri", 'െ': "e", 'േ': "e", 'ൈ': "ai", 'ൊ': "o", 'ോ': "o", 'ൗ': "au", 'ൌ': "au",
}

var mlConsonants = map[rune]string{
	'ക': "k", 'ഖ': "kh", 'ഗ': "g", 'ഘ': "gh", 'ങ': "ng",
	'ച': "ch", 'ഛ': "ch", 'ജ': "j", 'ഝ': "jh", 'ഞ': "nj",
	'ട': "t", 'ഠ': "th", 'ഡ': "d", 'ഢ': "dh", 'ണ': "n",
	'ത': "th", 'ഥ': "th", 'ദ': "d", 'ധ': "dh", 'ന': "n",
	'പ': "p", 'ഫ': "f", 'ബ': "b", 'ഭ': "bh", 'മ': "m",
	'യ': "y", 'ര': "r", 'റ': "r", 'ല': "l", 'ള': "l", 'ഴ': "zh",
	'വ': "v", 'ശ': "sh", 'ഷ': "sh", 'സ': "s", 'ഹ': "h",
}

var mlChillus = map[rune]string{
	'ൺ': "n", 'ൻ': "n", 'ർ': "r", 'ൽ': "l", 'ൾ': "l", 'ൿ': "k",
}

// Common natural conjuncts (consonant + virama + consonant)
var mlConjuncts = map[string]string{
	"ന്റ": "nt",
	"ഞ്ച": "nj",
	"ങ്ങ": "ng",
	"ങ്ക": "nk",
	"മ്പ": "mb",
	"ണ്ട": "nd",
	"ന്ത": "nth",
	"ത്ത": "th",
	"ച്ച": "ch",
	"റ്റ": "tt",
	"ക്ക": "kk",
	"പ്പ": "pp",
	"ല്ല": "ll",
	"ന്ന": "nn",
	"മ്മ": "mm",
	"യ്യ": "yy",
	"വ്വ": "vv",
	"സ്സ": "ss",
	"ഷ്ട": "sht",
	"ക്ഷ": "ksh",
	"ജ്ഞ": "gn",
}

// Common detached or hyphenated Malayalam suffixes after an English word (e.g. "meeting-ൽ" -> "meetingil")
var mlAttachedSuffixMap = map[string]string{
	"ൽ":      "il",
	"ിൽ":     "il",
	"യിൽ":    "yil",
	"ന്റെ":   "nte",
	"ിന്റെ":  "inte",
	"യുടെ":   "yude",
	"ന്":     "inu",
	"ിന്":    "inu",
	"ക്ക്":   "kk",
	"യ്ക്ക്": "ykk",
	"കൾ":    "kal",
	"ക്കൾ":   "kkal",
	"ും":     "um",
	"ഉം":     "um",
	"ാണ്":    "anu",
	"ആണ്":    "anu",
	"യിലേക്ക്": "ilekk",
	"ലേക്ക്": "lekk",
	"ൽനിന്ന്": "ilninn",
	"ിൽനിന്ന്": "ilninn",
	"മായി":   "mayi",
	"ൂടെ":    "oode",
	"ിലൂടെ":  "iloode",
}

func isMalayalamRune(r rune) bool {
	return r >= 0x0D00 && r <= 0x0D7F
}

func hasMalayalamScript(s string) bool {
	for _, r := range s {
		if isMalayalamRune(r) {
			return true
		}
	}
	return false
}

func applyStyleToWord(w string, style ManglishStyle) string {
	if style.SingleFinalK && strings.HasSuffix(w, "kk") && len(w) >= 4 {
		w = w[:len(w)-1]
	}
	if !style.DropTrailingU {
		switch w {
		case "enikk", "enik":
			return "enikku"
		case "namukk", "namuk":
			return "namukku"
		case "ath":
			return "athu"
		case "ith":
			return "ithu"
		case "und":
			return "undu"
		case "enth":
			return "enthu"
		case "inn":
			return "innu"
		}
	} else {
		if w == "aanu" {
			return "aan"
		}
	}
	if style.DoubleLongA {
		switch w {
		case "nale":
			return "naale"
		case "varan":
			return "varaan"
		case "karyam":
			return "kaaryam"
		case "cheyyan":
			return "cheyyaan"
		case "pokan":
			return "pokaan"
		case "mathram":
			return "maathram"
		}
	}
	return applyAdaptiveStyleDNA(w, style)
}

// transliterateMalayalamWord converts a single Malayalam-script word into natural conversational Manglish
// using a 5-tier cascade:
//  1. English loanword restoration ("ഓക്കെ" -> "okay", "റെഡി" -> "ready")
//  2. Curated core conversational lexicon (accent-adapted)
//  3. 45k AI4Bharat Aksharantar / Google Dakshina human-typed variant lexicon + personal accent reranker
//  4. Neural BiGRU + Bahdanau Attention Char Seq2Seq (beam=4) + personal accent reranker
//  5. Rule-based phonological fallback + 6-dimension Style DNA normalization
func transliterateMalayalamWord(word string, style ManglishStyle) string {
	word = malayalamChilluReplacer.Replace(norm.NFC.String(word))
	if eng, ok := englishLoanwordMLMap[word]; ok {
		return eng
	}
	if mapped, ok := conversationalManglishLexicon[word]; ok {
		return applyStyleToWord(mapped, style)
	}

	ensureManglishModelsLoaded()

	// Tier 2: 45k human-typed multi-variant lexicon (O(1) lookup + accent reranker)
	if len(manglishHumanLex) > 0 {
		if variants, ok := manglishHumanLex[word]; ok && len(variants) > 0 {
			if best := rankManglishCandidates(variants, nil, style); best != "" {
				return applyStyleToWord(best, style)
			}
		}
	}

	// Tier 3: Neural Char BiGRU + Bahdanau Attention Seq2Seq (beam=4 + accent reranker)
	if manglishSeq2Seq != nil {
		if cands, scores := manglishSeq2Seq.beamDecode(word, 4); len(cands) > 0 {
			if best := rankManglishCandidates(cands, scores, style); best != "" {
				return applyStyleToWord(best, style)
			}
		}
	}

	runes := []rune(word)
	n := len(runes)
	var b strings.Builder
	b.Grow(n * 2)

	for i := 0; i < n; i++ {
		r := runes[i]
		if v, ok := mlIndepVowels[r]; ok {
			b.WriteString(v)
			continue
		}
		if c, ok := mlChillus[r]; ok {
			b.WriteString(c)
			continue
		}
		if r == 'ം' { // anusvara
			b.WriteByte('m')
			continue
		}
		if r == 'ഃ' { // visarga
			b.WriteByte('h')
			continue
		}
		if r == '്' || r == '\u200C' || r == '\u200D' {
			continue
		}
		// Check 3-rune natural conjunct: C1 + '്' + C2
		if i+2 < n && runes[i+1] == '്' {
			key := string(runes[i : i+3])
			if conj, ok := mlConjuncts[key]; ok {
				b.WriteString(conj)
				i += 2
				// Check following vowel sign or virama
				if i+1 < n {
					if vs, ok := mlVowelSigns[runes[i+1]]; ok {
						b.WriteString(vs)
						i++
					} else if runes[i+1] == '്' {
						// Trailing samvruthokaram at end of word
						if i+1 == n-1 && !style.DropTrailingU {
							b.WriteByte('u')
						}
						i++
					} else {
						b.WriteByte('a')
					}
				} else {
					b.WriteByte('a')
				}
				continue
			}
		}

		if cons, ok := mlConsonants[r]; ok {
			// Context-aware medial soft 'k' -> 'g' after 'n' / 'ng' handled via conjuncts;
			// Context-aware 'ത' at start is 'th', medial after vowel is 'th'
			b.WriteString(cons)
			if i+1 < n {
				nxt := runes[i+1]
				if vs, ok := mlVowelSigns[nxt]; ok {
					b.WriteString(vs)
					i++
				} else if nxt == '്' {
					// If virama is the last rune of the word (samvruthokaram)
					if i+1 == n-1 && !style.DropTrailingU {
						b.WriteByte('u')
					}
					i++
				} else {
					// Inherent 'a' vowel
					b.WriteByte('a')
				}
			} else {
				// Word-final consonant without virama carries inherent 'a'
				b.WriteByte('a')
			}
			continue
		}

		if vs, ok := mlVowelSigns[r]; ok {
			b.WriteString(vs)
			continue
		}
		b.WriteRune(r)
	}

	out := b.String()
	// Natural conversational cleanup: collapse awkward triple letters ("ttt" -> "tt", "aaa" -> "aa")
	out = collapseTripleRunes(out)
	return applyStyleToWord(out, style)
}

func collapseTripleRunes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var prev1, prev2 rune
	for _, r := range s {
		if r == prev1 && r == prev2 {
			continue
		}
		b.WriteRune(r)
		prev2 = prev1
		prev1 = r
	}
	return b.String()
}

// splitOuterPunct strips only real leading/trailing punctuation/symbols while preserving
// Indic combining marks (Malayalam vowel signs, virama ്, anusvara ം).
func splitOuterPunct(tok string) (pre, core, suf string) {
	runes := []rune(tok)
	start, end := 0, len(runes)
	for start < end && (unicode.IsPunct(runes[start]) || unicode.IsSymbol(runes[start])) {
		start++
	}
	for end > start && (unicode.IsPunct(runes[end-1]) || unicode.IsSymbol(runes[end-1])) {
		end--
	}
	return string(runes[:start]), string(runes[start:end]), string(runes[end:])
}

// ConvertToNaturalManglish converts Malayalam script in a transcript into natural,
// conversational WhatsApp-style Manglish while preserving English words verbatim,
// splitting glued Malayalam sandhi compounds, restoring English loanwords,
// joining English+Malayalam suffixes cleanly (e.g. "meeting-ൽ" -> "meetingil"),
// and adapting to the user's personal 6-dimension Style DNA from ManglishExample1..5.
func ConvertToNaturalManglish(text string, cfg Config) string {
	out, _ := ConvertToNaturalManglishWithOrigins(text, cfg)
	return out
}

// ConvertToNaturalManglishWithOrigins converts Malayalam script into natural Manglish
// and also returns the lowercase set of Malayalam-origin tokens so post-LLM guardrails
// can protect them from English hallucinations.
func ConvertToNaturalManglishWithOrigins(text string, cfg Config) (string, map[string]bool) {
	origins := make(map[string]bool)
	if text == "" || !hasMalayalamScript(text) {
		return text, origins
	}
	style := InferManglishStyle(cfg)
	lines := strings.Split(text, "\n")
	for li, line := range lines {
		tokens := strings.Fields(line)
		outToks := make([]string, 0, len(tokens)+4)
		for _, tok := range tokens {
			if !hasMalayalamScript(tok) {
				outToks = append(outToks, tok)
				continue
			}
			pre, core, suf := splitOuterPunct(tok)
			if core == "" {
				outToks = append(outToks, tok)
				continue
			}
			// Handle English stem + hyphen/attached Malayalam suffix: "meeting-ൽ" -> "meetingil"
			if dashIdx := strings.IndexByte(core, '-'); dashIdx > 0 && dashIdx < len(core)-1 {
				left := core[:dashIdx]
				right := core[dashIdx+1:]
				if !hasMalayalamScript(left) && hasMalayalamScript(right) {
					normRight := malayalamChilluReplacer.Replace(norm.NFC.String(right))
					var joined string
					if sfx, ok := mlAttachedSuffixMap[normRight]; ok {
						joined = left + sfx
					} else {
						joined = left + transliterateMalayalamWord(right, style)
					}
					origins[strings.ToLower(joined)] = true
					outToks = append(outToks, pre+joined+suf)
					continue
				}
			}
			// Handle directly attached Latin+Malayalam ("customersിന്" -> "customersinu")
			splitAt := -1
			for bi, r := range core {
				if isMalayalamRune(r) {
					splitAt = bi
					break
				}
			}
			if splitAt > 0 {
				left := core[:splitAt]
				right := core[splitAt:]
				normRight := malayalamChilluReplacer.Replace(norm.NFC.String(right))
				var joined string
				if sfx, ok := mlAttachedSuffixMap[normRight]; ok {
					joined = left + sfx
				} else {
					joined = left + transliterateMalayalamWord(right, style)
				}
				origins[strings.ToLower(joined)] = true
				outToks = append(outToks, pre+joined+suf)
				continue
			}

			// Layer 1: Split glued Malayalam sandhi compounds before transliteration
			parts := []string{core}
			if style.SplitCompounds {
				parts = splitMalayalamCompound(core)
			}
			for pi, part := range parts {
				converted := transliterateMalayalamWord(part, style)
				// Only mark true Malayalam-origin words (not restored English loanwords) as protected
				normPart := malayalamChilluReplacer.Replace(norm.NFC.String(part))
				if _, isEngLoan := englishLoanwordMLMap[normPart]; !isEngLoan {
					for _, sub := range strings.Fields(converted) {
						origins[strings.ToLower(sub)] = true
					}
				}
				p := ""
				s := ""
				if pi == 0 {
					p = pre
				}
				if pi == len(parts)-1 {
					s = suf
				}
				outToks = append(outToks, p+converted+s)
			}
		}
		lines[li] = capitalizeSentenceStarts(strings.Join(outToks, " "))
	}
	return strings.Join(lines, "\n"), origins
}
