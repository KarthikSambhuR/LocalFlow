package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	ort "github.com/yalue/onnxruntime_go"
)

const (
	punctModelID     = "horizon-punct-small"
	punctModelDir    = "punctuation"
	punctModelHFBase = "https://huggingface.co/Horizon-Labs/multilingual-punctuation-truecase-small/resolve/main/"
)

// PunctModelFile describes a file belonging to the L2 ONNX punctuation + truecasing engine.
type PunctModelFile struct {
	Filename string
	URL      string
	ApproxMB int64
}

// PunctModelFiles returns the files required for Horizon-Labs/multilingual-punctuation-truecase-small (INT8 ONNX).
func PunctModelFiles() []PunctModelFile {
	return []PunctModelFile{
		{
			Filename: "model_quantized.onnx",
			URL:      punctModelHFBase + "onnx/model_quantized.onnx?download=true",
			ApproxMB: 268,
		},
		{
			Filename: "tokenizer.json",
			URL:      punctModelHFBase + "tokenizer.json?download=true",
			ApproxMB: 34,
		},
	}
}

// IsPunctModelID returns true if id or filename refers to the L2 ONNX punctuation model.
func IsPunctModelID(id string) bool {
	m := strings.ToLower(strings.TrimSpace(id))
	return m == punctModelID || m == punctModelDir || m == "multilingual-punctuation-truecase-small"
}

// IsPunctModelDownloaded checks whether both model_quantized.onnx and tokenizer.json are present.
func IsPunctModelDownloaded(modelsDir string) bool {
	dir := filepath.Join(modelsDir, punctModelDir)
	return fileExists(filepath.Join(dir, "model_quantized.onnx")) &&
		fileExists(filepath.Join(dir, "tokenizer.json"))
}

// ResolvePunctModelDir resolves the directory containing the L2 punctuation ONNX model.
func ResolvePunctModelDir(cfg Config) string {
	dataDir := getDataDir(cfg)
	targetDir := filepath.Join(dataDir, "models", punctModelDir)
	if IsPunctModelDownloaded(filepath.Join(dataDir, "models")) {
		return targetDir
	}
	legacyDir := filepath.Join("models", punctModelDir)
	if IsPunctModelDownloaded("models") {
		return legacyDir
	}
	return targetDir
}

// ── Exact 18-class label map from Horizon-Labs/multilingual-punctuation-truecase-small ──

var punctID2Label = [18]string{
	0:  "0|lower",
	1:  "0|Cap",
	2:  "0|UPPER",
	3:  ".|lower",
	4:  ".|Cap",
	5:  ".|UPPER",
	6:  ",|lower",
	7:  ",|Cap",
	8:  ",|UPPER",
	9:  "?|lower",
	10: "?|Cap",
	11: "?|UPPER",
	12: "-|lower",
	13: "-|Cap",
	14: "-|UPPER",
	15: ":|lower",
	16: ":|Cap",
	17: ":|UPPER",
}

// ── Pure-Go HuggingFace BPE + Metaspace Tokenizer (Gemma-2 / mmBERT-small) ──

type bpePair struct {
	a, b string
}

type punctTokenizer struct {
	vocab      map[string]int64
	merges     map[bpePair]int
	byteTokens [256]int64
	unkID      int64
	clsID      int64 // <bos> = 2
	sepID      int64 // <eos> = 1
}

type hfTokenizerJSON struct {
	Model struct {
		Vocab  map[string]int64  `json:"vocab"`
		Merges []json.RawMessage `json:"merges"`
	} `json:"model"`
}

func loadPunctTokenizer(path string) (*punctTokenizer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read tokenizer.json: %w", err)
	}
	var raw hfTokenizerJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse tokenizer.json: %w", err)
	}
	if len(raw.Model.Vocab) == 0 {
		return nil, fmt.Errorf("tokenizer.json has empty vocab")
	}

	merges := make(map[bpePair]int, len(raw.Model.Merges))
	for rank, rm := range raw.Model.Merges {
		// Support both ["a", "b"] (tokenizers >= 0.20) and "a b" (legacy)
		var pair []string
		if err := json.Unmarshal(rm, &pair); err == nil && len(pair) == 2 {
			merges[bpePair{pair[0], pair[1]}] = rank
			continue
		}
		var line string
		if err := json.Unmarshal(rm, &line); err == nil {
			if idx := strings.IndexByte(line, ' '); idx > 0 && idx+1 < len(line) {
				merges[bpePair{line[:idx], line[idx+1:]}] = rank
			}
		}
	}

	tok := &punctTokenizer{
		vocab:  raw.Model.Vocab,
		merges: merges,
		unkID:  3,
		clsID:  2,
		sepID:  1,
	}
	if id, ok := tok.vocab["<unk>"]; ok {
		tok.unkID = id
	}
	if id, ok := tok.vocab["<bos>"]; ok {
		tok.clsID = id
	}
	if id, ok := tok.vocab["<eos>"]; ok {
		tok.sepID = id
	}
	for b := 0; b < 256; b++ {
		key := fmt.Sprintf("<0x%02X>", b)
		if id, ok := tok.vocab[key]; ok {
			tok.byteTokens[b] = id
		} else {
			tok.byteTokens[b] = tok.unkID
		}
	}
	return tok, nil
}

type tokSpan struct {
	id       int64
	startOff int // byte offset in preprocessed text
	endOff   int // byte offset in preprocessed text
}

const metaspace = "\u2581" // '▁'

// encodeWithOffsets implements Metaspace(prepend_scheme="always", split=true) + BPE + byte_fallback,
// returning token IDs and their exact UTF-8 byte offsets in text (matching HF return_offsets_mapping=True).
func (t *punctTokenizer) encodeWithOffsets(text string) []tokSpan {
	if text == "" {
		return nil
	}
	// Split on ASCII space (text is already normalized to single ASCII spaces)
	var out []tokSpan
	pos := 0
	for pos < len(text) {
		wordStart := pos
		spaceIdx := strings.IndexByte(text[pos:], ' ')
		wordEnd := len(text)
		if spaceIdx >= 0 {
			wordEnd = pos + spaceIdx
		}
		if wordEnd > wordStart {
			word := text[wordStart:wordEnd]
			// Build initial BPE symbols for "▁" + word, tracking byte lengths in `word`
			type sym struct {
				text     string
				startOff int
				endOff   int
			}
			syms := make([]sym, 0, len(word)+1)
			// Leading metaspace corresponds to the preceding space (or empty prefix at word 0)
			metaStart := wordStart
			if wordStart > 0 {
				metaStart = wordStart - 1
			}
			syms = append(syms, sym{text: metaspace, startOff: metaStart, endOff: wordStart})
			for i := 0; i < len(word); {
				r, sz := utf8.DecodeRuneInString(word[i:])
				ch := word[i : i+sz]
				if _, ok := t.vocab[ch]; ok {
					syms = append(syms, sym{text: ch, startOff: wordStart + i, endOff: wordStart + i + sz})
				} else {
					// Byte fallback for characters not in base vocab
					for bIdx := 0; bIdx < sz; bIdx++ {
						b := word[i+bIdx]
						syms = append(syms, sym{
							text:     fmt.Sprintf("<0x%02X>", b),
							startOff: wordStart + i + bIdx,
							endOff:   wordStart + i + bIdx + 1,
						})
					}
				}
				_ = r
				i += sz
			}

			// Iteratively merge lowest-rank adjacent BPE pair
			for len(syms) > 1 {
				bestRank := int(^uint(0) >> 1) // max int
				bestIdx := -1
				for i := 0; i+1 < len(syms); i++ {
					if rank, ok := t.merges[bpePair{syms[i].text, syms[i+1].text}]; ok && rank < bestRank {
						bestRank = rank
						bestIdx = i
					}
				}
				if bestIdx < 0 {
					break
				}
				merged := sym{
					text:     syms[bestIdx].text + syms[bestIdx+1].text,
					startOff: syms[bestIdx].startOff,
					endOff:   syms[bestIdx+1].endOff,
				}
				syms[bestIdx] = merged
				copy(syms[bestIdx+1:], syms[bestIdx+2:])
				syms = syms[:len(syms)-1]
			}

			for _, s := range syms {
				id, ok := t.vocab[s.text]
				if !ok {
					// Fallback to byte tokens if an unmerged symbol somehow isn't in vocab
					for bIdx := 0; bIdx < len(s.text); bIdx++ {
						out = append(out, tokSpan{
							id:       t.byteTokens[s.text[bIdx]],
							startOff: s.startOff,
							endOff:   s.endOff,
						})
					}
					continue
				}
				out = append(out, tokSpan{id: id, startOff: s.startOff, endOff: s.endOff})
			}
		}
		if spaceIdx < 0 {
			break
		}
		pos = wordEnd + 1
	}
	return out
}

// ── ONNX Runtime Session Management for L2 Punctuation + Truecasing ─────────

var (
	punctMu        sync.Mutex
	punctSession   *ort.DynamicAdvancedSession
	punctTok       *punctTokenizer
	punctLoadedDir string
	punctInNames   []string
	punctOutNames  []string
)

// FreePunctModelSession releases the loaded ONNX punctuation session and tokenizer.
func FreePunctModelSession() {
	punctMu.Lock()
	defer punctMu.Unlock()
	if punctSession != nil {
		punctSession.Destroy()
		punctSession = nil
	}
	punctTok = nil
	punctLoadedDir = ""
	punctInNames = nil
	punctOutNames = nil
}

func ensurePunctSessionLocked(dir string) error {
	if punctSession != nil && punctTok != nil && punctLoadedDir == dir {
		return nil
	}
	if err := InitONNXEnvironment(); err != nil {
		return err
	}
	modelPath := filepath.Join(dir, "model_quantized.onnx")
	tokPath := filepath.Join(dir, "tokenizer.json")
	if !fileExists(modelPath) || !fileExists(tokPath) {
		return fmt.Errorf("punctuation model files missing in %s", dir)
	}

	if punctSession != nil {
		punctSession.Destroy()
		punctSession = nil
	}

	tok, err := loadPunctTokenizer(tokPath)
	if err != nil {
		return err
	}

	ins, outs, err := ort.GetInputOutputInfo(modelPath)
	if err != nil {
		return fmt.Errorf("failed to inspect punctuation ONNX IO: %w", err)
	}
	inNames := make([]string, len(ins))
	for i, info := range ins {
		inNames[i] = info.Name
	}
	outNames := make([]string, len(outs))
	for i, info := range outs {
		outNames[i] = info.Name
	}

	opts, err := ort.NewSessionOptions()
	if err != nil {
		return err
	}
	defer opts.Destroy()
	applyDefaultORTOptions(opts)

	sess, err := ort.NewDynamicAdvancedSession(modelPath, inNames, outNames, opts)
	if err != nil {
		return fmt.Errorf("failed to load punctuation ONNX session: %w", err)
	}

	punctSession = sess
	punctTok = tok
	punctLoadedDir = dir
	punctInNames = inNames
	punctOutNames = outNames
	fmt.Printf("[PunctONNX] Loaded Horizon-Labs multilingual-punctuation-truecase-small from %s\n", dir)
	return nil
}

// ── Exact truecase.py preprocessing & postprocessing ────────────────────────

var (
	punctStripMarksRe = regexp.MustCompile(`[.,;:!?。，、；：！？؟،¿¡…।॥۔።፣፧]`)
	punctWhitespaceRe = regexp.MustCompile(`\s+`)
)

func stripMarksPreserveNumbers(t string) string {
	return punctStripMarksRe.ReplaceAllStringFunc(t, func(m string) string {
		return ""
	})
}

// stripMarksSmart removes punctuation marks except '.', ',', ':' strictly between two ASCII digits (3.14, 1,000, 10:30).
func stripMarksSmart(t string) string {
	var sb strings.Builder
	sb.Grow(len(t))
	for i := 0; i < len(t); {
		r, sz := utf8.DecodeRuneInString(t[i:])
		if punctStripMarksRe.MatchString(t[i : i+sz]) {
			if (r == '.' || r == ',' || r == ':') && i > 0 && i+sz < len(t) {
				prevR, _ := utf8.DecodeLastRuneInString(t[:i])
				nextR, _ := utf8.DecodeRuneInString(t[i+sz:])
				if unicode.IsDigit(prevR) && unicode.IsDigit(nextR) {
					sb.WriteRune(r)
					i += sz
					continue
				}
			}
			i += sz
			continue
		}
		sb.WriteRune(r)
		i += sz
	}
	return sb.String()
}

func lowerKeepLen(t string) string {
	var sb strings.Builder
	sb.Grow(len(t))
	for _, r := range t {
		lr := unicode.ToLower(r)
		if utf8.RuneLen(lr) == utf8.RuneLen(r) {
			sb.WriteRune(lr)
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func applyTruecaseWord(word, caseTag string) string {
	switch caseTag {
	case "UPPER":
		up := strings.ToUpper(word)
		if utf8.RuneCountInString(up) == utf8.RuneCountInString(word) {
			return up
		}
		return word
	case "Cap":
		runes := []rune(word)
		for i, ch := range runes {
			if unicode.ToLower(ch) != unicode.ToUpper(ch) {
				runes[i] = unicode.ToUpper(ch)
				return string(runes)
			}
		}
		return word
	default:
		return word
	}
}

func markForScript(lab string, prevChar rune) string {
	if isCJKRune(prevChar) {
		switch lab {
		case ".":
			return "。"
		case ",":
			return "，"
		case "?":
			return "？"
		case ":":
			return "："
		case "-":
			return "——"
		}
	}
	if isDevanagariOrBengali(prevChar) && lab == "." {
		return "।"
	}
	if isArabicScript(prevChar) {
		if lab == "," {
			return "،"
		}
		if lab == "?" {
			return "؟"
		}
	}
	if isGreekScript(prevChar) && lab == "?" {
		return ";"
	}
	if isEthiopicScript(prevChar) {
		if lab == "." {
			return "።"
		}
		if lab == "," {
			return "፣"
		}
	}
	if lab == "-" {
		return " -"
	}
	return lab
}

// RestorePunctuationAndCase (L2) runs Horizon-Labs/multilingual-punctuation-truecase-small (INT8 ONNX)
// on CPU (~15-40 ms) across 88 languages including Malayalam and English.
// Returns (restoredText, true) on success, or (originalText, false) if the model is not installed/enabled.
func RestorePunctuationAndCase(text string, cfg Config) (string, bool) {
	if !cfg.PunctModelEnabled {
		return text, false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return text, false
	}

	dir := ResolvePunctModelDir(cfg)
	if !fileExists(filepath.Join(dir, "model_quantized.onnx")) || !fileExists(filepath.Join(dir, "tokenizer.json")) {
		return text, false
	}

	punctMu.Lock()
	defer punctMu.Unlock()

	if err := ensurePunctSessionLocked(dir); err != nil {
		fmt.Printf("[PunctONNX] Load error: %v\n", err)
		return text, false
	}

	// Preserve paragraph/line breaks by running each non-empty line independently
	lines := strings.Split(trimmed, "\n")
	changed := false
	for li, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		restored, err := restoreSingleLineLocked(line)
		if err != nil {
			fmt.Printf("[PunctONNX] Inference error: %v\n", err)
			return text, false
		}
		lines[li] = restored
		changed = true
	}
	if !changed {
		return text, false
	}
	return strings.Join(lines, "\n"), true
}

func restoreSingleLineLocked(rawLine string) (string, error) {
	clean := lowerKeepLen(strings.TrimSpace(punctWhitespaceRe.ReplaceAllString(stripMarksSmart(rawLine), " ")))
	if clean == "" {
		return rawLine, nil
	}

	spans := punctTok.encodeWithOffsets(clean)
	if len(spans) == 0 {
		return rawLine, nil
	}

	const chunkTokens = 400
	const overlapTokens = 50
	const numClasses = 18

	labs := make(map[int]string, len(spans))
	for start := 0; start < len(spans); {
		end := start + chunkTokens
		if end > len(spans) {
			end = len(spans)
		}
		chunkLen := end - start
		seqLen := chunkLen + 2

		inputIDs := make([]int64, seqLen)
		attnMask := make([]int64, seqLen)
		inputIDs[0] = punctTok.clsID
		attnMask[0] = 1
		for k := 0; k < chunkLen; k++ {
			inputIDs[k+1] = spans[start+k].id
			attnMask[k+1] = 1
		}
		inputIDs[seqLen-1] = punctTok.sepID
		attnMask[seqLen-1] = 1

		idTensor, err := ort.NewTensor(ort.NewShape(1, int64(seqLen)), inputIDs)
		if err != nil {
			return "", err
		}
		maskTensor, err := ort.NewTensor(ort.NewShape(1, int64(seqLen)), attnMask)
		if err != nil {
			idTensor.Destroy()
			return "", err
		}

		inVals := make([]ort.Value, len(punctInNames))
		for idx, name := range punctInNames {
			if strings.Contains(name, "mask") {
				inVals[idx] = maskTensor
			} else {
				inVals[idx] = idTensor
			}
		}
		outVals := make([]ort.Value, len(punctOutNames))
		runErr := punctSession.Run(inVals, outVals)
		idTensor.Destroy()
		maskTensor.Destroy()
		if runErr != nil {
			return "", runErr
		}
		logitsT, ok := outVals[0].(*ort.Tensor[float32])
		if !ok {
			for _, v := range outVals {
				if v != nil {
					v.Destroy()
				}
			}
			return "", fmt.Errorf("unexpected logits tensor type")
		}
		logits := logitsT.GetData()
		for _, v := range outVals {
			if v != nil {
				v.Destroy()
			}
		}

		keepTo := end
		if end < len(spans) {
			keepTo = end - overlapTokens
		}
		for k := start; k < keepTo; k++ {
			sp := spans[k]
			if sp.endOff <= sp.startOff {
				continue
			}
			tokPos := (k - start) + 1 // +1 for <bos>
			base := tokPos * numClasses
			if base+numClasses > len(logits) {
				continue
			}
			bestC := 0
			bestV := logits[base]
			for c := 1; c < numClasses; c++ {
				if logits[base+c] > bestV {
					bestV = logits[base+c]
					bestC = c
				}
			}
			labs[sp.endOff] = punctID2Label[bestC]
		}

		if end == len(spans) {
			break
		}
		start = keepTo
	}

	// Reconstruct punctuated + truecased string (exact truecase.py algorithm)
	ends := make([]int, 0, len(labs))
	for e := range labs {
		ends = append(ends, e)
	}
	sort.Ints(ends)

	var sb strings.Builder
	sb.Grow(len(clean) + 16)
	prev := 0
	for _, e := range ends {
		if e <= 0 || e > len(clean) {
			continue
		}
		prevR, _ := utf8.DecodeLastRuneInString(clean[:e])
		if !(e == len(clean) || clean[e] == ' ' || isCJKRune(prevR)) {
			continue
		}
		lab := labs[e]
		mark, caseTag := lab, "lower"
		if parts := strings.SplitN(lab, "|", 2); len(parts) == 2 {
			mark, caseTag = parts[0], parts[1]
		}
		s := prev
		if spIdx := strings.LastIndexByte(clean[:e], ' '); spIdx >= 0 && spIdx+1 > s {
			s = spIdx + 1
		}
		sb.WriteString(clean[prev:s])
		sb.WriteString(applyTruecaseWord(clean[s:e], caseTag))
		if mark != "0" {
			sb.WriteString(markForScript(mark, prevR))
		}
		prev = e
	}
	if prev < len(clean) {
		sb.WriteString(clean[prev:])
	}
	return sb.String(), nil
}

// downloadRawFileWithProgress downloads a non-gzipped model file atomically with progress callbacks.
func downloadRawFileWithProgress(url, destPath string, onProgress func(written, total int64)) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, url)
	}
	tmpPath := destPath + ".tmp"
	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	var reader io.Reader = resp.Body
	if onProgress != nil {
		reader = &countingReader{
			r:          resp.Body,
			total:      resp.ContentLength,
			onProgress: onProgress,
		}
	}
	_, copyErr := io.Copy(out, reader)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
