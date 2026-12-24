package main

import (
	"fmt"
	"math"
	"math/cmplx"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	sp "github.com/tggo/goSentencePiece"
	ort "github.com/yalue/onnxruntime_go"
)

type sparseMelRow struct {
	start   int
	weights []float64
}

func buildSparseMelFB(fb [][]float64) []sparseMelRow {
	rows := make([]sparseMelRow, len(fb))
	for m, row := range fb {
		start := -1
		end := 0
		for b, w := range row {
			if w != 0 {
				if start == -1 {
					start = b
				}
				end = b + 1
			}
		}
		if start != -1 {
			wCopy := make([]float64, end-start)
			copy(wCopy, row[start:end])
			rows[m] = sparseMelRow{start: start, weights: wCopy}
		}
	}
	return rows
}

var (
	fft512Once    sync.Once
	fft512BitRev  [512]int
	fft512Cos     [9][256]float64
	fft512Sin     [9][256]float64
	conformerDSPOnce sync.Once
	conformerMelFB   [][]float64
	conformerSparseFB []sparseMelRow
	conformerHannWin []float64
)

func initFFT512Tables() {
	fft512Once.Do(func() {
		const n = 512
		for i, j := 1, 0; i < n; i++ {
			bit := n >> 1
			for ; j&bit != 0; bit >>= 1 {
				j ^= bit
			}
			j ^= bit
			fft512BitRev[i] = j
		}
		for stage, size := 0, 2; size <= n; stage, size = stage+1, size<<1 {
			half := size >> 1
			step := -2.0 * math.Pi / float64(size)
			for j := 0; j < half; j++ {
				angle := step * float64(j)
				fft512Cos[stage][j] = math.Cos(angle)
				fft512Sin[stage][j] = math.Sin(angle)
			}
		}
	})
}

// fft512PowerInPlace computes the 257-bin power spectrum of a 512-point real input
// in-place using precomputed bit-reversal and twiddle tables with zero heap allocations.
func fft512PowerInPlace(re, im *[512]float64, powerOut *[257]float64) {
	initFFT512Tables()
	for i := 0; i < 512; i++ {
		j := fft512BitRev[i]
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for stage, size := 0, 2; size <= 512; stage, size = stage+1, size<<1 {
		half := size >> 1
		cosT := &fft512Cos[stage]
		sinT := &fft512Sin[stage]
		for i := 0; i < 512; i += size {
			for j := 0; j < half; j++ {
				wr, wi := cosT[j], sinT[j]
				idx1 := i + j
				idx2 := idx1 + half
				tr := wr*re[idx2] - wi*im[idx2]
				ti := wr*im[idx2] + wi*re[idx2]
				re[idx2] = re[idx1] - tr
				im[idx2] = im[idx1] - ti
				re[idx1] += tr
				im[idx1] += ti
			}
		}
	}
	for b := 0; b < 257; b++ {
		r := re[b]
		v := im[b]
		powerOut[b] = r*r + v*v
	}
}

func getConformerDSP() ([][]float64, []sparseMelRow, []float64) {
	conformerDSPOnce.Do(func() {
		conformerMelFB = createMelFilterbank()
		conformerSparseFB = buildSparseMelFB(conformerMelFB)
		conformerHannWin = make([]float64, 400)
		for i := 0; i < 400; i++ {
			conformerHannWin[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/400.0))
		}
	})
	return conformerMelFB, conformerSparseFB, conformerHannWin
}

var (
	conformerSession   *ort.DynamicAdvancedSession
	conformerTokenizer *sp.Tokenizer
	conformerMutex     sync.Mutex
	cachedModelPath    string
	cachedEngine       string
	cachedGPU          string
)

// fft computes the 1D Radix-2 Cooley-Tukey FFT iteratively in-place on a copy.
func fft(x []complex128) []complex128 {
	n := len(x)
	if n <= 1 {
		return x
	}
	y := make([]complex128, n)
	copy(y, x)

	// Bit-reversal permutation
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			y[i], y[j] = y[j], y[i]
		}
	}

	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		angleStep := -2.0 * math.Pi / float64(size)
		wStep := cmplx.Rect(1.0, angleStep)
		for i := 0; i < n; i += size {
			w := complex(1, 0)
			for j := 0; j < half; j++ {
				u := y[i+j]
				t := w * y[i+j+half]
				y[i+j] = u + t
				y[i+j+half] = u - t
				w *= wStep
			}
		}
	}
	return y
}

// resample performs Lanczos-3 windowed-sinc anti-aliased resampling of the input waveform.
func resample(input []float32, fromRate, toRate int) []float32 {
	return resampleSinc(input, fromRate, toRate)
}

// reflectPad pads the input waveform at both ends by pad samples using reflection.
func reflectPad(x []float32, pad int) []float32 {
	n := len(x)
	padded := make([]float32, n+2*pad)
	copy(padded[pad:], x)
	for i := 0; i < pad; i++ {
		padded[pad-1-i] = x[i+1]
		padded[pad+n+i] = x[n-2-i]
	}
	return padded
}

// hzToMelHTK converts Hertz to Mel scale using HTK formula.
func hzToMelHTK(hz float64) float64 {
	return 2595.0 * math.Log10(1.0+hz/700.0)
}

// melToHzHTK converts Mel scale to Hertz using HTK formula.
func melToHzHTK(mel float64) float64 {
	return 700.0 * (math.Pow(10.0, mel/2595.0) - 1.0)
}

// createMelFilterbank generates the 80-channel Mel filterbank matrix of shape [80][257].
func createMelFilterbank() [][]float64 {
	n_mels := 80
	n_fft := 512
	sr := 16000.0
	fmin := 0.0
	fmax := 8000.0

	mel_min := hzToMelHTK(fmin)
	mel_max := hzToMelHTK(fmax)

	mel_points := make([]float64, n_mels+2)
	for i := 0; i < n_mels+2; i++ {
		mel_points[i] = mel_min + float64(i)*(mel_max-mel_min)/float64(n_mels+1)
	}

	hz_points := make([]float64, n_mels+2)
	for i := 0; i < n_mels+2; i++ {
		hz_points[i] = melToHzHTK(mel_points[i])
	}

	fft_freqs := make([]float64, 1+n_fft/2)
	for i := 0; i < len(fft_freqs); i++ {
		fft_freqs[i] = float64(i) * sr / float64(n_fft)
	}

	weights := make([][]float64, n_mels)
	for i := 0; i < n_mels; i++ {
		weights[i] = make([]float64, 1+n_fft/2)
		f_left := hz_points[i]
		f_center := hz_points[i+1]
		f_right := hz_points[i+2]

		fdiff_left := f_center - f_left
		fdiff_right := f_right - f_center

		for j := 0; j < len(fft_freqs); j++ {
			f_bin := fft_freqs[j]
			lower := (f_bin - f_left) / fdiff_left
			upper := (f_right - f_bin) / fdiff_right

			val := math.Min(lower, upper)
			if val < 0 {
				val = 0
			}
			weights[i][j] = val
		}
	}
	return weights
}

// preprocessFeatures takes a raw waveform and produces a flattened float32 mel spectrogram of shape [1, 80, numFrames].
func preprocessFeatures(waveform []float32, melFilterbank [][]float64, hann []float64) ([]float32, int) {
	return preprocessFeaturesSparse(waveform, buildSparseMelFB(melFilterbank), hann)
}

func preprocessFeaturesSparse(waveform []float32, sparseFB []sparseMelRow, hann []float64) ([]float32, int) {
	paddedWaveform := reflectPad(waveform, 256)
	const hopLength = 160
	const nFFT = 512
	const numMels = 80
	numFrames := 0
	if len(paddedWaveform) >= nFFT {
		numFrames = 1 + (len(paddedWaveform)-nFFT)/hopLength
	}
	if numFrames == 0 {
		return nil, 0
	}

	initFFT512Tables()
	melEnergies := make([]float64, numMels*numFrames)

	processRange := func(tStart, tEnd int) {
		var re, im [512]float64
		var powerSpec [257]float64
		for t := tStart; t < tEnd; t++ {
			re = [512]float64{}
			im = [512]float64{}
			startIdx := t * hopLength
			for j := 0; j < 400; j++ {
				re[56+j] = float64(paddedWaveform[startIdx+56+j]) * hann[j]
			}
			fft512PowerInPlace(&re, &im, &powerSpec)

			for c := 0; c < numMels; c++ {
				sr := sparseFB[c]
				var sum float64
				base := sr.start
				for k, w := range sr.weights {
					sum += powerSpec[base+k] * w
				}
				if sum < 1e-10 {
					sum = 1e-10
				}
				melEnergies[c*numFrames+t] = math.Log(sum)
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

	flatMelFeatures := make([]float32, numMels*numFrames)
	invFrames := 1.0 / float64(numFrames)
	for c := 0; c < numMels; c++ {
		row := melEnergies[c*numFrames : (c+1)*numFrames]
		var sum float64
		for _, v := range row {
			sum += v
		}
		mean := sum * invFrames

		var sqDiffSum float64
		for _, v := range row {
			diff := v - mean
			sqDiffSum += diff * diff
		}
		invStd := 1.0 / (math.Sqrt(sqDiffSum*invFrames) + 1e-5)

		outRow := flatMelFeatures[c*numFrames : (c+1)*numFrames]
		for t, v := range row {
			outRow[t] = float32((v - mean) * invStd)
		}
	}

	return flatMelFeatures, numFrames
}

func initOrReuseSessions() error {
	conformerMutex.Lock()
	defer conformerMutex.Unlock()
	return initOrReuseSessionsLocked(loadConfig())
}

// Caller holds conformerMutex through initialization and inference.
func initOrReuseSessionsLocked(cfg Config) error {
	activeModel := cfg.ActiveModel
	if cfg.BilingualRoutingEnabled {
		activeModel = cfg.BilingualConformerModel
	}
	if activeModel == "" || filepath.Ext(activeModel) == ".bin" {
		activeModel = "indicconformer.int8.onnx"
	}

	modelsDir := filepath.Join(getDataDir(cfg), "models")
	modelPath := filepath.Join(modelsDir, activeModel)

	if conformerSession != nil && conformerTokenizer != nil &&
		cachedModelPath == modelPath && cachedEngine == cfg.ProcessingEngine && cachedGPU == cfg.SelectedGPU {
		return nil
	}

	// Clean up old sessions
	if conformerSession != nil {
		conformerSession.Destroy()
		conformerSession = nil
	}
	conformerTokenizer = nil

	if err := InitONNXEnvironment(); err != nil {
		return fmt.Errorf("failed to initialize ONNX Runtime: %w", err)
	}

	fmt.Printf("Initializing new ONNX Conformer session for %s...\n", activeModel)

	// Create session options
	options, err := ort.NewSessionOptions()
	if err != nil {
		return fmt.Errorf("failed to create session options: %w", err)
	}
	defer options.Destroy()
	applyDefaultORTOptions(options)

	// Try to enable DirectML for FP32 GPU acceleration; keep INT8 models on CPU EP
	// because DirectML does not natively accelerate DynamicQuantizeLinear/MatMulInteger
	// and causes severe CPU<->GPU PCIe ping-pong slowdowns.
	gpuIndex := 0
	gpuEnabled := false
	isInt8Conformer := strings.Contains(strings.ToLower(activeModel), "int8")
	if cfg.ProcessingEngine == "vulkan" && !isInt8Conformer {
		gpuIndex = resolveDirectMLDeviceIndex(cfg.SelectedGPU)

		errDML := options.AppendExecutionProviderDirectML(gpuIndex)
		if errDML != nil {
			fmt.Printf("Warning: Failed to enable DirectML on DXGI GPU %d for %s (falling back to CPU): %v\n", gpuIndex, filepath.Base(modelPath), errDML)
		} else {
			fmt.Printf("Successfully enabled ONNX GPU acceleration (DirectML) on DXGI GPU %d for %s\n", gpuIndex, filepath.Base(modelPath))
			gpuEnabled = true
		}
	}

	if !gpuEnabled {
		_ = options.SetMemPattern(true)
		fmt.Printf("Info: Running %s on optimized CPU EP\n", filepath.Base(modelPath))
	}

	session, err := ort.NewDynamicAdvancedSession(
		modelPath,
		[]string{"audio_signal", "length"},
		[]string{"logprobs"},
		options,
	)
	if err != nil {
		return fmt.Errorf("failed to create conformer session: %w", err)
	}

	tokenizerPath := filepath.Join(modelsDir, "tokenizer.model")
	tokenizer, err := sp.NewTokenizer(tokenizerPath)
	if err != nil {
		session.Destroy()
		return fmt.Errorf("failed to load tokenizer: %w", err)
	}

	conformerSession = session
	conformerTokenizer = tokenizer
	cachedModelPath = modelPath
	cachedEngine = cfg.ProcessingEngine
	cachedGPU = cfg.SelectedGPU

	fmt.Println("Successfully initialized and cached ONNX Conformer session.")
	return nil
}

// TranscribeIndicConformer runs the conformer model on the given audio samples.
func TranscribeIndicConformer(samples []float32) (string, error) {
	return transcribeIndicConformerWithConfig(samples, loadConfig())
}

func transcribeIndicConformerWithHotwords(samples []float32, cfg Config, hotwords []string) (string, error) {
	conformerMutex.Lock()
	defer conformerMutex.Unlock()
	return transcribeIndicConformerLocked(samples, cfg, hotwords)
}

func transcribeIndicConformerWithConfig(samples []float32, cfg Config) (string, error) {
	conformerMutex.Lock()
	defer conformerMutex.Unlock()
	return transcribeIndicConformerLocked(samples, cfg, nil)
}

func transcribeIndicConformerLocked(samples []float32, cfg Config, hotwords []string) (string, error) {
	if len(samples) < 257 {
		return "", fmt.Errorf("audio is too short to process")
	}
	if err := initOrReuseSessionsLocked(cfg); err != nil {
		return "", err
	}

	// 1. Preprocess features in Go (using cached sparse Mel filterbank & Hann window)
	_, sparseFB, hann := getConformerDSP()
	flatMelFeatures, numFrames := preprocessFeaturesSparse(samples, sparseFB, hann)
	if numFrames == 0 {
		return "", fmt.Errorf("audio is too short to process")
	}

	// 2. Run ONNX Inference
	audioShape := ort.NewShape(1, 80, int64(numFrames))
	audioTensor, err := ort.NewTensor(audioShape, flatMelFeatures)
	if err != nil {
		return "", fmt.Errorf("failed to create audio tensor: %w", err)
	}
	defer audioTensor.Destroy()

	lenShape := ort.NewShape(1)
	lenTensor, err := ort.NewTensor(lenShape, []int64{int64(numFrames)})
	if err != nil {
		return "", fmt.Errorf("failed to create len tensor: %w", err)
	}
	defer lenTensor.Destroy()

	outputs := []ort.Value{nil}
	if err := conformerSession.Run([]ort.Value{audioTensor, lenTensor}, outputs); err != nil {
		return "", fmt.Errorf("failed to run inference: %w", err)
	}
	defer outputs[0].Destroy()

	logprobsTensor, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return "", fmt.Errorf("ctc_decoder output is not a float32 tensor")
	}

	outShape := logprobsTensor.GetShape()
	tPrime := int(outShape[1])
	vocabSize := int(outShape[2])
	logprobsData := logprobsTensor.GetData()

	var trie *hotwordTrie
	if len(hotwords) > 0 && conformerTokenizer != nil {
		trie = newHotwordTrie()
		inserted := 0
		for _, hw := range hotwords {
			hw = strings.TrimSpace(hw)
			if len(hw) < 3 || len(hw) > 40 {
				continue
			}
			if localIDs, encErr := conformerTokenizer.Encode(hw); encErr == nil && len(localIDs) > 0 {
				globalIDs := make([]int, len(localIDs))
				for i, lid := range localIDs {
					globalIDs[i] = lid + 2560
				}
				trie.insert(globalIDs)
				inserted++
				if inserted >= 128 {
					break
				}
			}
		}
		if inserted == 0 {
			trie = nil
		}
	}

	var decodedIDs []int
	var lastID int = -1
	trieNode := 0

	for tIdx := 0; tIdx < tPrime; tIdx++ {
		bestIdx := 0
		bestVal := float32(-1e30)
		offset := tIdx * vocabSize
		frameLogits := logprobsData[offset : offset+vocabSize]
		for vIdx := 0; vIdx < vocabSize; vIdx++ {
			val := frameLogits[vIdx]
			if val > bestVal {
				bestVal = val
				bestIdx = vIdx
			}
		}
		if trie != nil {
			bestIdx, bestVal = trie.applyBoost(trieNode, frameLogits, vocabSize, bestIdx, bestVal)
		}

		if bestIdx != lastID {
			if bestIdx != 5632 { // Ignore blank token
				localID := bestIdx - 2560
				decodedIDs = append(decodedIDs, localID)
				trieNode = trie.step(trieNode, bestIdx)
			}
			lastID = bestIdx
		}
	}

	decodedText, err := conformerTokenizer.Decode(decodedIDs)
	if err != nil {
		return "", fmt.Errorf("failed to decode tokens: %w", err)
	}

	return decodedText, nil
}

// LoadConformerSessions explicitly initializes the conformer model in memory/GPU.
func LoadConformerSessions() error {
	return initOrReuseSessions()
}

// FreeConformerSessions explicitly destroys the conformer session and releases memory/GPU.
func FreeConformerSessions() {
	conformerMutex.Lock()
	defer conformerMutex.Unlock()

	if conformerSession == nil {
		return
	}

	conformerSession.Destroy()
	conformerSession = nil
	conformerTokenizer = nil
	cachedModelPath = ""
	cachedEngine = ""
	cachedGPU = ""
	fmt.Println("Freed ONNX Conformer session from memory/GPU.")
}
