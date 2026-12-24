package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

// IndicTranscribeFileSpec describes a file belonging to an Indic-Transcribe ONNX model package.
type IndicTranscribeFileSpec struct {
	Filename string
	URL      string
	ApproxMB int64
	Optional bool
}

type indicVocab struct {
	idToPiece  map[int]string
	pieceToID  map[string]int
	size       int
	bosID      int
	eosID      int
	padID      int
	specialIDs map[int]bool
}

var (
	indicMutex       sync.Mutex
	indicEncoder     *ort.DynamicAdvancedSession
	indicCrossKV     *ort.DynamicAdvancedSession
	indicDecoder     *ort.DynamicAdvancedSession
	indicEncIns      []ort.InputOutputInfo
	indicEncOuts     []ort.InputOutputInfo
	indicCrossIns    []ort.InputOutputInfo
	indicCrossOuts   []ort.InputOutputInfo
	indicDecIns      []ort.InputOutputInfo
	indicDecOuts     []ort.InputOutputInfo
	indicVocabData   *indicVocab
	indicMelFB       [][]float64
	indicSparseMelFB []sparseMelRow
	indicHannWin     []float64
	indicCachedDir   string
	indicCachedEng   string
	indicCachedGPU   string
	indicCachedModel string
)

// IsIndicTranscribeActive reports whether modelName refers to any Indic-Transcribe Core or Flex ONNX variant.
func IsIndicTranscribeActive(modelName string) bool {
	return IsIndicTranscribeCore(modelName) || IsIndicTranscribeFlex(modelName)
}

// IsIndicTranscribeCore reports whether modelName is an Indic-Transcribe Core variant.
func IsIndicTranscribeCore(modelName string) bool {
	return modelName == "indic-transcribe-core-q4" ||
		modelName == "indic-transcribe-core-int8"
}

// IsIndicTranscribeFlex reports whether modelName is an Indic-Transcribe Flex variant.
func IsIndicTranscribeFlex(modelName string) bool {
	return modelName == "indic-transcribe-flex-int8" ||
		modelName == "indic-transcribe-flex-fp32"
}

// IndicTranscribeModelFiles returns the directory name and HuggingFace file list for an Indic-Transcribe variant.
func IndicTranscribeModelFiles(id string) (string, []IndicTranscribeFileSpec) {
	switch id {
	case "indic-transcribe-core-q4":
		base := "https://huggingface.co/kazuto098/indic-transcribe-core-int4-onnx/resolve/main/"
		return id, []IndicTranscribeFileSpec{
			{Filename: "encoder.onnx", URL: base + "onnx/encoder.onnx?download=true", ApproxMB: 5},
			{Filename: "encoder.onnx.data", URL: base + "onnx/encoder.onnx.data?download=true", ApproxMB: 450},
			{Filename: "cross_kv.onnx", URL: base + "onnx/cross_kv.onnx?download=true", ApproxMB: 2},
			{Filename: "cross_kv.onnx.data", URL: base + "onnx/cross_kv.onnx.data?download=true", ApproxMB: 50},
			{Filename: "decoder.onnx", URL: base + "onnx/decoder.onnx?download=true", ApproxMB: 5},
			{Filename: "decoder.onnx.data", URL: base + "onnx/decoder.onnx.data?download=true", ApproxMB: 300},
			{Filename: "vocab.json", URL: base + "tokenizer/vocab.json?download=true", ApproxMB: 1},
		}
	case "indic-transcribe-core-int8":
		base := "https://huggingface.co/adidsh/indic-transcribe-core-int8-onnx/resolve/main/"
		return id, []IndicTranscribeFileSpec{
			{Filename: "encoder.onnx", URL: base + "model/encoder.onnx?download=true", ApproxMB: 950},
			{Filename: "decoder.onnx", URL: base + "model/decoder.onnx?download=true", ApproxMB: 500},
			{Filename: "bodhan_vocab.json", URL: base + "model/bodhan_vocab.json?download=true", ApproxMB: 1},
			{Filename: "config.json", URL: base + "config/config.json?download=true", ApproxMB: 1, Optional: true},
		}
	case "indic-transcribe-flex-int8":
		base := "https://huggingface.co/adidsh/indic-transcribe-flex-int8-onnx/resolve/main/"
		return id, []IndicTranscribeFileSpec{
			{Filename: "encoder.onnx", URL: base + "model/encoder.onnx?download=true", ApproxMB: 950},
			{Filename: "decoder.onnx", URL: base + "model/decoder.onnx?download=true", ApproxMB: 500},
			{Filename: "bodhan_vocab.json", URL: base + "model/bodhan_vocab.json?download=true", ApproxMB: 1},
			{Filename: "config.json", URL: base + "config/config.json?download=true", ApproxMB: 1, Optional: true},
		}
	case "indic-transcribe-flex-fp32":
		base := "https://huggingface.co/iniquitous/indic-transcribe-flex-onnx/resolve/main/"
		return id, []IndicTranscribeFileSpec{
			{Filename: "encoder.onnx", URL: base + "encoder.onnx?download=true", ApproxMB: 5},
			{Filename: "encoder.onnx.data", URL: base + "encoder.onnx.data?download=true", ApproxMB: 3100},
			{Filename: "decoder.onnx", URL: base + "decoder.onnx?download=true", ApproxMB: 1600},
			{Filename: "tokens.txt", URL: base + "tokens.txt?download=true", ApproxMB: 1},
		}
	default:
		return "", nil
	}
}

func indicModelRequiredPaths(modelDir string) (encPath, decPath, vocabPath string, ok bool) {
	for _, name := range []string{"encoder.q4c.onnx", "encoder-model.onnx", "encoder.onnx"} {
		p := filepath.Join(modelDir, name)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			encPath = p
			break
		}
	}
	for _, name := range []string{"decoder.q4.onnx", "decoder-model.onnx", "decoder.onnx"} {
		p := filepath.Join(modelDir, name)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			decPath = p
			break
		}
	}
	for _, name := range []string{"vocab.json", "bodhan_vocab.json", "vocab.txt", "tokens.txt"} {
		p := filepath.Join(modelDir, name)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			vocabPath = p
			break
		}
	}
	return encPath, decPath, vocabPath, encPath != "" && decPath != "" && vocabPath != ""
}

// IsIndicTranscribeModelDownloaded checks whether all required files for id exist in modelsDir (or ./models).
func IsIndicTranscribeModelDownloaded(modelsDir, id string) bool {
	dirName, files := IndicTranscribeModelFiles(id)
	if dirName == "" {
		return false
	}
	for _, baseDir := range []string{filepath.Join(modelsDir, dirName), filepath.Join("models", dirName)} {
		allRequiredPresent := true
		for _, f := range files {
			if f.Optional {
				continue
			}
			if st, err := os.Stat(filepath.Join(baseDir, f.Filename)); err != nil || st.Size() == 0 {
				allRequiredPresent = false
				break
			}
		}
		if allRequiredPresent {
			if _, _, _, ok := indicModelRequiredPaths(baseDir); ok {
				return true
			}
		}
	}
	return false
}

// ResolveIndicTranscribeModelDir locates the downloaded Indic-Transcribe model directory.
func ResolveIndicTranscribeModelDir(cfg Config, modelName string) string {
	dataDir := getBaseAppDir()
	if cfg.DataFolder != "" && cfg.DataFolder != "Default" {
		dataDir = cfg.DataFolder
	}
	modelsDir := filepath.Join(dataDir, "models")
	for _, candidate := range []string{filepath.Join(modelsDir, modelName), filepath.Join("models", modelName)} {
		if _, _, _, ok := indicModelRequiredPaths(candidate); ok {
			return candidate
		}
	}
	return filepath.Join(modelsDir, modelName)
}

func loadIndicVocab(path string) (*indicVocab, error) {
	v := &indicVocab{
		idToPiece:  make(map[int]string),
		pieceToID:  make(map[string]int),
		bosID:      -1,
		eosID:      -1,
		padID:      -1,
		specialIDs: make(map[int]bool),
	}

	if strings.HasSuffix(strings.ToLower(path), ".json") {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var mapStrInt map[string]int
		if err := json.Unmarshal(raw, &mapStrInt); err == nil && len(mapStrInt) > 0 {
			for piece, id := range mapStrInt {
				v.idToPiece[id] = piece
				v.pieceToID[piece] = id
				if id+1 > v.size {
					v.size = id + 1
				}
			}
		} else {
			var arr []string
			if err := json.Unmarshal(raw, &arr); err != nil {
				return nil, fmt.Errorf("failed to parse vocab json %s: %w", path, err)
			}
			for id, piece := range arr {
				v.idToPiece[id] = piece
				v.pieceToID[piece] = id
				v.size = len(arr)
			}
		}
	} else {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()

		scanner := bufio.NewScanner(f)
		lineIdx := 0
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				continue
			}
			idx := strings.LastIndex(line, " ")
			if idx > 0 {
				if id, err := strconv.Atoi(strings.TrimSpace(line[idx+1:])); err == nil {
					piece := line[:idx]
					v.idToPiece[id] = piece
					v.pieceToID[piece] = id
					if id+1 > v.size {
						v.size = id + 1
					}
					lineIdx++
					continue
				}
			}
			v.idToPiece[lineIdx] = line
			v.pieceToID[line] = lineIdx
			v.size = lineIdx + 1
			lineIdx++
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
	}

	for id, piece := range v.idToPiece {
		if (strings.HasPrefix(piece, "<|") && strings.HasSuffix(piece, "|>")) ||
			(strings.HasPrefix(piece, "<") && strings.HasSuffix(piece, ">")) {
			v.specialIDs[id] = true
		}
	}

	for _, tok := range []string{"<|startoftranscript|>", "<s>", "<bos>"} {
		if id, ok := v.pieceToID[tok]; ok {
			v.bosID = id
			break
		}
	}
	for _, tok := range []string{"<|endoftext|>", "</s>", "<eos>", "<|endoftranscript|>"} {
		if id, ok := v.pieceToID[tok]; ok {
			v.eosID = id
			break
		}
	}
	for _, tok := range []string{"<pad>", "<|pad|>"} {
		if id, ok := v.pieceToID[tok]; ok {
			v.padID = id
			break
		}
	}
	if v.size != 7152 || v.bosID != 4 || v.eosID != 3 || v.padID != 2 || v.idToPiece[11] != "<|noromanized|>" {
		return nil, fmt.Errorf("unsupported Indic Canary vocabulary in %s", path)
	}
	return v, nil
}

// createSlaneyMelFilterbank generates a 128-band Slaney mel filterbank [128][257] for 16kHz audio, n_fft=512.
func createSlaneyMelFilterbank(nMels, nFFT int, sr float64) [][]float64 {
	hzToMelSlaney := func(hz float64) float64 {
		const fSp = 200.0 / 3.0
		const minLogHz = 1000.0
		const minLogMel = minLogHz / fSp
		logStep := math.Log(6.4) / 27.0
		if hz >= minLogHz {
			return minLogMel + math.Log(hz/minLogHz)/logStep
		}
		return hz / fSp
	}
	melToHzSlaney := func(mel float64) float64 {
		const fSp = 200.0 / 3.0
		const minLogHz = 1000.0
		const minLogMel = minLogHz / fSp
		logStep := math.Log(6.4) / 27.0
		if mel >= minLogMel {
			return minLogHz * math.Exp(logStep*(mel-minLogMel))
		}
		return fSp * mel
	}

	melMin := hzToMelSlaney(0.0)
	melMax := hzToMelSlaney(sr / 2.0)

	melPts := make([]float64, nMels+2)
	for i := 0; i < nMels+2; i++ {
		melPts[i] = melMin + float64(i)*(melMax-melMin)/float64(nMels+1)
	}
	hzPts := make([]float64, nMels+2)
	for i := 0; i < nMels+2; i++ {
		hzPts[i] = melToHzSlaney(melPts[i])
	}

	nBins := 1 + nFFT/2
	fftFreqs := make([]float64, nBins)
	for i := 0; i < nBins; i++ {
		fftFreqs[i] = float64(i) * sr / float64(nFFT)
	}

	fb := make([][]float64, nMels)
	for i := 0; i < nMels; i++ {
		fb[i] = make([]float64, nBins)
		fLeft, fCenter, fRight := hzPts[i], hzPts[i+1], hzPts[i+2]
		enorm := 2.0 / (fRight - fLeft)
		for j := 0; j < nBins; j++ {
			f := fftFreqs[j]
			lower := (f - fLeft) / (fCenter - fLeft)
			upper := (fRight - f) / (fRight - fCenter)
			val := math.Min(lower, upper)
			if val > 0 {
				fb[i][j] = val * enorm
			}
		}
	}
	return fb
}

func loadIndicMelFilterbank(modelDir string) [][]float64 {
	fbPath := filepath.Join(modelDir, "fb_128x257.f32")
	if raw, err := os.ReadFile(fbPath); err == nil && len(raw) == 128*257*4 {
		fb := make([][]float64, 128)
		for i := 0; i < 128; i++ {
			fb[i] = make([]float64, 257)
			for j := 0; j < 257; j++ {
				off := (i*257 + j) * 4
				bits := binary.LittleEndian.Uint32(raw[off : off+4])
				fb[i][j] = float64(math.Float32frombits(bits))
			}
		}
		return fb
	}
	return createSlaneyMelFilterbank(128, 512, 16000.0)
}

func createIndicHannWindow(winLen int) []float64 {
	hann := make([]float64, winLen)
	for i := 0; i < winLen; i++ {
		hann[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(winLen-1)))
	}
	return hann
}

// extractIndicMelFeatures computes 128-band NeMo log-mel features [1, 128, numFrames] for Indic-Transcribe.
func extractIndicMelFeatures(waveform []float32, melFB [][]float64, hann []float64) ([]float32, int) {
	return extractIndicMelFeaturesSparse(waveform, buildSparseMelFB(melFB), hann)
}

func extractIndicMelFeaturesSparse(waveform []float32, sparseFB []sparseMelRow, hann []float64) ([]float32, int) {
	if len(waveform) < 2 {
		return nil, 0
	}
	// Pre-emphasis (0.97)
	pre := make([]float32, len(waveform))
	pre[0] = waveform[0]
	for i := 1; i < len(waveform); i++ {
		pre[i] = waveform[i] - 0.97*waveform[i-1]
	}

	const nFFT = 512
	const winLen = 400
	const hopLen = 160
	const nMels = 128
	const pad = nFFT / 2
	const logGuard = 5.960464477539063e-08 // 2^-24
	const winOffset = (nFFT - winLen) / 2

	padded := reflectPad(pre, pad)
	numFrames := 1 + (len(padded)-nFFT)/hopLen
	if numFrames <= 0 {
		return nil, 0
	}

	initFFT512Tables()
	melSpec := make([]float64, nMels*numFrames)

	processRange := func(tStart, tEnd int) {
		var re, im [512]float64
		var powerSpec [257]float64
		for t := tStart; t < tEnd; t++ {
			re = [512]float64{}
			im = [512]float64{}
			start := t * hopLen
			for i := 0; i < winLen; i++ {
				re[winOffset+i] = float64(padded[start+winOffset+i]) * hann[i]
			}
			fft512PowerInPlace(&re, &im, &powerSpec)

			for m := 0; m < nMels; m++ {
				sr := sparseFB[m]
				var sum float64
				base := sr.start
				for k, w := range sr.weights {
					sum += w * powerSpec[base+k]
				}
				melSpec[m*numFrames+t] = math.Log(sum + logGuard)
			}
		}
	}

	workers := 1
	if numFrames >= 256 {
		workers = runtime.NumCPU()
		if workers > 6 {
			workers = 6
		}
	}
	if workers <= 1 {
		processRange(0, numFrames)
	} else {
		var wg sync.WaitGroup
		chunk := (numFrames + workers - 1) / workers
		for w := 0; w < workers; w++ {
			s := w * chunk
			e := s + chunk
			if s >= numFrames {
				break
			}
			if e > numFrames {
				e = numFrames
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				processRange(a, b)
			}(s, e)
		}
		wg.Wait()
	}

	// Per-feature mean and unbiased std normalization
	flat := make([]float32, nMels*numFrames)
	invFrames := 1.0 / float64(numFrames)
	for m := 0; m < nMels; m++ {
		row := melSpec[m*numFrames : (m+1)*numFrames]
		var mean float64
		for _, v := range row {
			mean += v
		}
		mean *= invFrames

		var varSum float64
		for _, v := range row {
			d := v - mean
			varSum += d * d
		}
		invStd := 1.0
		if numFrames > 1 {
			invStd = 1.0 / (math.Sqrt(varSum/float64(numFrames-1)) + 1e-5)
		}
		outRow := flat[m*numFrames : (m+1)*numFrames]
		for t, v := range row {
			outRow[t] = float32((v - mean) * invStd)
		}
	}
	return flat, numFrames
}

func indicIONames(infos []ort.InputOutputInfo) []string {
	names := make([]string, len(infos))
	for i, inf := range infos {
		names[i] = inf.Name
	}
	return names
}

// LoadIndicTranscribeSessions loads the encoder and decoder ONNX sessions for modelName.
func LoadIndicTranscribeSessions(modelDir, modelName string) error {
	indicMutex.Lock()
	defer indicMutex.Unlock()

	cfg := loadConfig()
	if indicEncoder != nil && indicDecoder != nil &&
		indicCachedDir == modelDir &&
		indicCachedModel == modelName &&
		indicCachedEng == cfg.ProcessingEngine &&
		indicCachedGPU == cfg.SelectedGPU {
		return nil
	}

	freeIndicSessionsLocked()

	if err := InitONNXEnvironment(); err != nil {
		return fmt.Errorf("failed to initialize ONNX Runtime: %w", err)
	}

	encPath, decPath, vocabPath, ok := indicModelRequiredPaths(modelDir)
	if !ok {
		return fmt.Errorf("Indic-Transcribe model files missing in %s", modelDir)
	}

	vocab, err := loadIndicVocab(vocabPath)
	if err != nil {
		return fmt.Errorf("failed to load Indic-Transcribe vocab: %w", err)
	}

	encIns, encOuts, err := ort.GetInputOutputInfo(encPath)
	if err != nil {
		return fmt.Errorf("failed to inspect Indic-Transcribe encoder: %w", err)
	}
	decIns, decOuts, err := ort.GetInputOutputInfo(decPath)
	if err != nil {
		return fmt.Errorf("failed to inspect Indic-Transcribe decoder: %w", err)
	}

	// CPU options with full graph optimization + memory pattern enabled.
	// Used for:
	//  - All INT8 models (DirectML does not natively accelerate DynamicQuantizeLinear/MatMulInteger,
	//    causing 5x-15x CPU<->GPU PCIe ping-pong slowdowns per layer).
	//  - Autoregressive decoder.onnx across all variants (avoids 20-30MB/token past_kv/cross_kv
	//    PCIe round-trips and DirectML dynamic-shape command-list recompilation on every token).
	cpuOpts, err := ort.NewSessionOptions()
	if err != nil {
		return fmt.Errorf("failed to create ONNX CPU session options: %w", err)
	}
	defer cpuOpts.Destroy()
	applyDefaultORTOptions(cpuOpts)
	_ = cpuOpts.SetMemPattern(true)

	encOpts := cpuOpts
	var gpuEncOpts *ort.SessionOptions
	isInt8 := strings.Contains(strings.ToLower(modelName), "int8") || strings.Contains(strings.ToLower(encPath), "int8")
	if cfg.ProcessingEngine == "vulkan" && !isInt8 {
		gpuEncOpts, err = ort.NewSessionOptions()
		if err != nil {
			return fmt.Errorf("failed to create ONNX GPU session options: %w", err)
		}
		defer gpuEncOpts.Destroy()
		applyDefaultORTOptions(gpuEncOpts)
		if err := gpuEncOpts.SetMemPattern(false); err != nil {
			return err
		}
		gpuIndex := resolveDirectMLDeviceIndex(cfg.SelectedGPU)
		if errDML := gpuEncOpts.AppendExecutionProviderDirectML(gpuIndex); errDML != nil {
			fmt.Printf("[IndicTranscribe] Warning: Failed to enable DirectML on DXGI GPU %d (falling back to CPU): %v\n", gpuIndex, errDML)
		} else {
			fmt.Printf("[IndicTranscribe] Enabled hybrid ONNX acceleration: DirectML GPU %d for encoder, CPU for autoregressive decoder\n", gpuIndex)
			encOpts = gpuEncOpts
		}
	} else if isInt8 {
		fmt.Printf("[IndicTranscribe] Using optimized CPU EP (AVX2/VNNI) for INT8 model %s (avoids DirectML INT8 ping-pong)\n", modelName)
	}

	encSess, err := ort.NewDynamicAdvancedSession(encPath, indicIONames(encIns), indicIONames(encOuts), encOpts)
	if err != nil {
		return fmt.Errorf("failed to load Indic-Transcribe encoder: %w", err)
	}

	var crossSess *ort.DynamicAdvancedSession
	var crossIns, crossOuts []ort.InputOutputInfo
	crossPath := filepath.Join(modelDir, "cross_kv.onnx")
	if st, err := os.Stat(crossPath); err == nil && st.Size() > 0 {
		crossIns, crossOuts, err = ort.GetInputOutputInfo(crossPath)
		if err != nil {
			encSess.Destroy()
			return fmt.Errorf("failed to inspect Indic-Transcribe cross_kv: %w", err)
		}
		crossSess, err = ort.NewDynamicAdvancedSession(crossPath, indicIONames(crossIns), indicIONames(crossOuts), encOpts)
		if err != nil {
			encSess.Destroy()
			return fmt.Errorf("failed to load Indic-Transcribe cross_kv: %w", err)
		}
	}

	decSess, err := ort.NewDynamicAdvancedSession(decPath, indicIONames(decIns), indicIONames(decOuts), cpuOpts)
	if err != nil {
		encSess.Destroy()
		if crossSess != nil {
			crossSess.Destroy()
		}
		return fmt.Errorf("failed to load Indic-Transcribe decoder: %w", err)
	}

	indicEncoder = encSess
	indicCrossKV = crossSess
	indicDecoder = decSess
	indicEncIns, indicEncOuts = encIns, encOuts
	indicCrossIns, indicCrossOuts = crossIns, crossOuts
	indicDecIns, indicDecOuts = decIns, decOuts
	indicVocabData = vocab
	indicMelFB = loadIndicMelFilterbank(modelDir)
	indicSparseMelFB = buildSparseMelFB(indicMelFB)
	indicHannWin = createIndicHannWindow(400)
	indicCachedDir = modelDir
	indicCachedModel = modelName
	indicCachedEng = cfg.ProcessingEngine
	indicCachedGPU = cfg.SelectedGPU

	fmt.Printf("Successfully loaded Indic-Transcribe ONNX model (%s) from %s (vocab=%d)\n", modelName, modelDir, vocab.size)
	return nil
}

func freeIndicSessionsLocked() {
	if indicEncoder != nil {
		_ = indicEncoder.Destroy()
		indicEncoder = nil
	}
	if indicCrossKV != nil {
		_ = indicCrossKV.Destroy()
		indicCrossKV = nil
	}
	if indicDecoder != nil {
		_ = indicDecoder.Destroy()
		indicDecoder = nil
	}
	indicVocabData = nil
	indicCachedDir = ""
	indicCachedModel = ""
}

// FreeIndicTranscribeSessions releases Indic-Transcribe ONNX sessions from memory.
func FreeIndicTranscribeSessions() {
	indicMutex.Lock()
	defer indicMutex.Unlock()
	freeIndicSessionsLocked()
}

// Canary predicts a language from the first three tokens. Both source and
// target slots must then contain that same ID, including in code-mixed mode.
func indicPrompt(v *indicVocab, mode, lang string, predict func([]int64) ([]float32, error)) ([]int64, error) {
	prefix := []int64{7, 4, 18}
	lang = strings.ToLower(strings.TrimSpace(lang))
	languages := strings.Fields("as bhb bho bn brx doi en gu hi kn kok ks mai ml mni mr ne or pa sa sat sd ta te ur bgc hne")
	auto := mode == "multilingual" || lang == "" || lang == "auto"
	var scores []float32
	if auto {
		var err error
		scores, err = predict(prefix)
		if err != nil {
			return nil, err
		}
	}
	best := -1
	for _, code := range languages {
		id, ok := v.pieceToID["<|"+code+"|>"]
		if !ok {
			continue
		}
		if !auto && code == lang {
			best = id
			break
		}
		if auto && id < len(scores) && (best < 0 || scores[id] > scores[best]) {
			best = id
		}
	}
	if best < 0 {
		return nil, fmt.Errorf("unsupported Indic language %q or invalid language scores", lang)
	}
	itn := int64(9)
	if mode == "code_mixed" {
		itn = 8
	}
	return append(prefix, int64(best), int64(best), 5, itn, 11, 13, 15), nil
}

func decodeIndicTokens(vocab *indicVocab, ids []int) string {
	var sb strings.Builder
	for _, id := range ids {
		if id < 1152 || vocab.specialIDs[id] {
			continue
		}
		piece, ok := vocab.idToPiece[id]
		if !ok || piece == "" {
			continue
		}
		sb.WriteString(strings.ReplaceAll(piece, "▁", " "))
	}
	return strings.TrimSpace(sb.String())
}

// TranscribeIndicTranscribe transcribes 16kHz mono float32 audio using the loaded Indic-Transcribe ONNX model.
func TranscribeIndicTranscribe(samples []float32, cfg Config) (string, error) {
	indicMutex.Lock()
	defer indicMutex.Unlock()

	if indicEncoder == nil || indicDecoder == nil || indicVocabData == nil {
		return "", fmt.Errorf("Indic-Transcribe model is not loaded")
	}
	if len(samples) < 320 {
		return "", nil
	}

	const maxChunkSamples = 30 * 16000
	const overlapSamples = 16000 // 1.0s overlap for seamless boundary stitching
	combined := ""
	for start := 0; start < len(samples); {
		chunkLen := speechChunkLength(samples[start:], maxChunkSamples)
		end := start + chunkLen
		if end-start < 320 {
			break
		}
		txt, err := transcribeIndicSegmentLocked(samples[start:end], cfg)
		if err != nil {
			return "", err
		}
		if txt != "" {
			combined = stitchTranscriptOverlap(combined, txt)
		}
		if end >= len(samples) {
			break
		}
		if chunkLen > overlapSamples*2 {
			start = end - overlapSamples
		} else {
			start = end
		}
	}
	return strings.TrimSpace(combined), nil
}

func transcribeIndicSegmentLocked(pcm []float32, cfg Config) (string, error) {
	if len(pcm) < 16000 {
		centered := make([]float32, 16000)
		copy(centered[(16000-len(pcm))/2:], pcm)
		pcm = centered
	}
	melFlat, numFrames := extractIndicMelFeaturesSparse(pcm, indicSparseMelFB, indicHannWin)
	if numFrames <= 0 {
		return "", nil
	}

	// Build encoder inputs dynamically by inspected input names
	encInputs := make([]ort.Value, len(indicEncIns))
	defer func() {
		for _, v := range encInputs {
			if v != nil {
				v.Destroy()
			}
		}
	}()

	for i, info := range indicEncIns {
		name := strings.ToLower(info.Name)
		switch {
		case strings.Contains(name, "length") || strings.Contains(name, "len"):
			t, err := ort.NewTensor(ort.NewShape(1), []int64{int64(numFrames)})
			if err != nil {
				return "", err
			}
			encInputs[i] = t
		case name == "x":
			// The sherpa export uses time-major features, unlike the INT8 and Q4 exports.
			frames := make([]float32, len(melFlat))
			for i, x := range melFlat {
				frames[(i%numFrames)*128+i/numFrames] = x
			}
			t, err := ort.NewTensor(ort.NewShape(1, int64(numFrames), 128), frames)
			if err != nil {
				return "", err
			}
			encInputs[i] = t
		default:
			t, err := ort.NewTensor(ort.NewShape(1, 128, int64(numFrames)), melFlat)
			if err != nil {
				return "", err
			}
			encInputs[i] = t
		}
	}

	encOutputs := make([]ort.Value, len(indicEncOuts))
	if err := indicEncoder.Run(encInputs, encOutputs); err != nil {
		return "", fmt.Errorf("Indic-Transcribe encoder failed: %w", err)
	}
	defer func() {
		for _, v := range encOutputs {
			if v != nil {
				v.Destroy()
			}
		}
	}()

	encOutByName := make(map[string]ort.Value, len(indicEncOuts)+len(indicCrossOuts))
	for i, info := range indicEncOuts {
		encOutByName[info.Name] = encOutputs[i]
	}

	var crossOutputs []ort.Value
	if indicCrossKV != nil {
		crossInputs := make([]ort.Value, len(indicCrossIns))
		for i, info := range indicCrossIns {
			if v, ok := encOutByName[info.Name]; ok {
				crossInputs[i] = v
			} else if len(encOutputs) > 0 {
				crossInputs[i] = encOutputs[0]
			}
		}
		crossOutputs = make([]ort.Value, len(indicCrossOuts))
		if err := indicCrossKV.Run(crossInputs, crossOutputs); err != nil {
			return "", fmt.Errorf("Indic-Transcribe cross_kv failed: %w", err)
		}
		defer func() {
			for _, v := range crossOutputs {
				if v != nil {
					v.Destroy()
				}
			}
		}()
		for i, info := range indicCrossOuts {
			encOutByName[info.Name] = crossOutputs[i]
		}
	}

	return decodeIndicGraph(cfg, encOutByName, numFrames)
}

func argmaxFloat32(vals []float32) int {
	if len(vals) == 0 {
		return 0
	}
	bestIdx := 0
	bestVal := vals[0]
	for i := 1; i < len(vals); i++ {
		if vals[i] > bestVal {
			bestVal = vals[i]
			bestIdx = i
		}
	}
	return bestIdx
}
