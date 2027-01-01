package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"sync"
	"syscall"
	"unicode"
	"unsafe"
)

//go:embed assets/tinyasr_codemix_ml.bin
var tinyASRCodeMixMLHead []byte

//go:embed assets/tinyasr_en_lexicon.txt.gz
var tinyASREnLexiconGZ []byte

var (
	tinyASRCodeMixInitOnce sync.Once
	tinyASRCodeMixReady    bool

	procTinyASRCodeMixLoad       *syscall.LazyProc
	procTinyASRCodeMixSetLexicon *syscall.LazyProc
	procTinyASRCodeMixAddWords   *syscall.LazyProc
	procTinyASRCodeMixSetEnabled *syscall.LazyProc
	procTinyASRCodeMixLastRoute  *syscall.LazyProc

	tinyASRAddedWordsMu sync.Mutex
	tinyASRAddedWords   = make(map[string]struct{})
)

// initTinyASRCodeMix resolves the optional M1+M2 code-mixing exports in tinyasr.dll
// and loads the embedded ~309 KB Dual-Gate Head + English Prefix-Trie LM once.
func initTinyASRCodeMix() bool {
	tinyASRCodeMixInitOnce.Do(func() {
		if tinyASRDLL == nil {
			return
		}
		pLoad := tinyASRDLL.NewProc("tinyasr_codemix_load")
		pLex := tinyASRDLL.NewProc("tinyasr_codemix_set_lexicon")
		pAdd := tinyASRDLL.NewProc("tinyasr_codemix_add_words")
		pEn := tinyASRDLL.NewProc("tinyasr_codemix_set_enabled")
		pRoute := tinyASRDLL.NewProc("tinyasr_codemix_last_route")
		if pLoad.Find() != nil || pLex.Find() != nil || pEn.Find() != nil || pRoute.Find() != nil {
			fmt.Println("[TinyASR] CodeMix exports not present in tinyasr.dll; running stock decoder")
			return
		}
		procTinyASRCodeMixLoad = pLoad
		procTinyASRCodeMixSetLexicon = pLex
		if pAdd.Find() == nil {
			procTinyASRCodeMixAddWords = pAdd
		}
		procTinyASRCodeMixSetEnabled = pEn
		procTinyASRCodeMixLastRoute = pRoute

		if len(tinyASRCodeMixMLHead) > 0 {
			ok, _, _ := procTinyASRCodeMixLoad.Call(
				uintptr(unsafe.Pointer(&tinyASRCodeMixMLHead[0])),
				uintptr(len(tinyASRCodeMixMLHead)),
			)
			if int32(ok) != 1 {
				fmt.Println("[TinyASR] Failed to load embedded M1 Dual-Gate head")
				return
			}
		}

		if len(tinyASREnLexiconGZ) > 0 {
			gz, err := gzip.NewReader(bytes.NewReader(tinyASREnLexiconGZ))
			if err == nil {
				lexBytes, readErr := io.ReadAll(gz)
				_ = gz.Close()
				if readErr == nil && len(lexBytes) > 0 {
					// word_bonus=0.30, oov_pen=1.40, prefix_pen=1.20 in milli-units (integer-register safe on Win64)
					procTinyASRCodeMixSetLexicon.Call(
						uintptr(unsafe.Pointer(&lexBytes[0])),
						uintptr(len(lexBytes)),
						uintptr(300),
						uintptr(1400),
						uintptr(1200),
					)
				}
			}
		}

		tinyASRCodeMixReady = true
		fmt.Printf("[TinyASR] Native M1+M2 CodeMix initialized (head=%d KB, trie=active)\n", len(tinyASRCodeMixMLHead)/1024)
	})
	return tinyASRCodeMixReady
}

func setTinyASRCodeMixEnabled(on bool) {
	if !tinyASRCodeMixReady || procTinyASRCodeMixSetEnabled == nil {
		return
	}
	var v uintptr
	if on {
		v = 1
	}
	procTinyASRCodeMixSetEnabled.Call(v)
}

// addTinyASRCodeMixWords incrementally inserts user dictionary, learned hotwords, and
// active-window identifiers into the native M2 English Prefix-Trie so custom jargon gets
// the valid-word bonus instead of an OOV penalty during beam search.
func addTinyASRCodeMixWords(words []string) int {
	if !tinyASRCodeMixReady || procTinyASRCodeMixAddWords == nil || len(words) == 0 {
		return 0
	}
	tinyASRAddedWordsMu.Lock()
	var fresh []string
	for _, raw := range words {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'))
		}) {
			if len(part) < 3 || len(part) > 32 {
				continue
			}
			low := strings.ToLower(part)
			if _, seen := tinyASRAddedWords[low]; seen {
				continue
			}
			tinyASRAddedWords[low] = struct{}{}
			fresh = append(fresh, low)
		}
	}
	tinyASRAddedWordsMu.Unlock()
	if len(fresh) == 0 {
		return 0
	}
	payload := []byte(strings.Join(fresh, "\n") + "\n")
	added, _, _ := procTinyASRCodeMixAddWords.Call(
		uintptr(unsafe.Pointer(&payload[0])),
		uintptr(len(payload)),
	)
	return int(int32(added))
}

// getTinyASRCodeMixLastRoute returns the M1 dual-gate decision for the last Malayalam decode:
// -1 = not run, 0 = pure Malayalam (hard-zeroed), 1 = code-mixed (M1+M2 active), 2 = pure English.
func getTinyASRCodeMixLastRoute() int {
	if !tinyASRCodeMixReady || procTinyASRCodeMixLastRoute == nil {
		return -1
	}
	r, _, _ := procTinyASRCodeMixLastRoute.Call()
	return int(int32(r))
}

// tinyASRMLLoanwordToEN maps common English loanwords that TinyASR's Malayalam pack
// sometimes writes in Malayalam script back to Latin when Manglish mode is enabled (Method 5).
var tinyASRMLLoanwordToEN = map[string]string{
	"സിനിമ":       "cinema",
	"സിനിമയും":    "cinema യും",
	"സിനിമയ്ക്ക്": "cinema യ്ക്ക്",
	"വീഡിയോ":      "video",
	"റിപ്പോർട്ട്": "report",
	"സ്റ്റോക്ക്":   "stock",
	"സ്റ്റോക്കിന്": "stock ന്",
	"സ്റ്റോക്കുകൾ": "stock കൾ",
	"പോയിന്റ്":    "point",
	"പോയിന്റാണ്":  "point ആണ്",
	"ക്ലിയർ":      "clear",
	"മീറ്റിംഗ്":   "meeting",
	"പ്രോജക്ട്":   "project",
	"ലൊക്കേഷൻ":    "location",
	"ഷൂട്ട്":      "shoot",
	"ട്രേഡിങ്":    "trading",
	"ബാങ്ക്":      "bank",
	"കമ്പനി":      "company",
	"മാനേജ്മെന്റ്": "management",
	"കസ്റ്റമേഴ്സ്": "customers",
	"അക്കൗണ്ടിങ്":  "accounting",
}

func applyTinyASRLoanwordWord(tok string) string {
	// Separate trailing punctuation (.,?!-)
	end := len(tok)
	for end > 0 {
		r := rune(tok[end-1])
		if r < 128 && (unicode.IsPunct(r) || r == '-') {
			end--
		} else {
			break
		}
	}
	base := tok[:end]
	punct := tok[end:]
	if repl, ok := tinyASRMLLoanwordToEN[base]; ok {
		// Honor user's self-learned script preference if they explicitly reverted EN -> ML
		ensureLearningCacheLoaded()
		learningCacheMu.RLock()
		cands := learnedByWrongNorm[normalizeAlphaNum(repl)]
		learningCacheMu.RUnlock()
		for _, c := range cands {
			if strings.TrimSpace(c.RightText) == base {
				return tok
			}
		}
		return repl + punct
	}
	return tok
}

func applyTinyASRLoanwordPolicy(text string, words []TimedWord) (string, []TimedWord) {
	if text == "" {
		return text, words
	}
	parts := strings.Fields(text)
	changed := false
	for i, p := range parts {
		if np := applyTinyASRLoanwordWord(p); np != p {
			parts[i] = np
			changed = true
		}
	}
	if !changed {
		return text, words
	}
	newText := strings.Join(parts, " ")
	if len(words) == 0 {
		return newText, words
	}
	newWords := make([]TimedWord, len(words))
	for i, w := range words {
		w.Text = applyTinyASRLoanwordWord(w.Text)
		newWords[i] = w
	}
	return newText, newWords
}
