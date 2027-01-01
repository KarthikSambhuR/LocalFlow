package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/atotto/clipboard"
	"github.com/gen2brain/malgo"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// SettingsApp is a lightweight app struct for the settings window.
type SettingsApp struct {
	ctx          context.Context
	InitialRoute string
}

var globalSettingsApp *SettingsApp
var globalSettingsAppMutex sync.Mutex

func GetGlobalSettingsApp() *SettingsApp {
	globalSettingsAppMutex.Lock()
	defer globalSettingsAppMutex.Unlock()
	return globalSettingsApp
}

func NewSettingsApp(route string) *SettingsApp {
	return &SettingsApp{InitialRoute: route}
}

func (s *SettingsApp) startup(ctx context.Context) {
	s.ctx = ctx
	globalSettingsAppMutex.Lock()
	globalSettingsApp = s
	globalSettingsAppMutex.Unlock()

	initDB()
	cfg := loadConfig()
	pruneAudioCache(cfg.AudioRetentionDays)
	pruneRecordings(cfg.TranscriptionRetentionDays)

	// Set Wails context on meeting engine
	GetMeetingEngine().SetContext(ctx)

	// Ensure extension server is running
	StartExtensionWebSocketServer()

	// Restore the window to the size/state it was in when the user last closed it.
	go func() {
		// Give the WebView a moment to fully initialize before issuing window calls.
		time.Sleep(150 * time.Millisecond)
		if cfg.WindowMaximized {
			wailsRuntime.WindowMaximise(s.ctx)
		} else {
			wailsRuntime.WindowSetSize(s.ctx, cfg.WindowWidth, cfg.WindowHeight)
		}
	}()
}

func (s *SettingsApp) SetRetention(audioDays int, transcriptionDays int) {
	cfg := loadConfig()
	cfg.AudioRetentionDays = audioDays
	cfg.TranscriptionRetentionDays = transcriptionDays
	saveConfig(cfg)
}

func (s *SettingsApp) PurgeNow() {
	// 1. Delete all WAV files in the audio cache directory
	entries, err := os.ReadDir(audioCacheDir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && filepath.Ext(entry.Name()) == ".wav" {
				_ = os.Remove(filepath.Join(audioCacheDir, entry.Name()))
			}
		}
	}
	// 2. Clear all rows from recordings table
	if db != nil {
		_, _ = db.Exec("DELETE FROM recordings")
	}
}

func (s *SettingsApp) GetMicrophones() []string {
	mctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return []string{"Default"}
	}
	defer mctx.Free()
	devices, err := mctx.Devices(malgo.Capture)
	if err != nil {
		return []string{"Default"}
	}
	out := []string{"Default"}
	for _, info := range devices {
		out = append(out, info.Name())
	}
	return out
}

func (s *SettingsApp) SetMicrophone(name string) {
	cfg := loadConfig()
	cfg.ActiveMicrophone = name
	saveConfig(cfg)
}

func (s *SettingsApp) GetInitialRoute() string {
	return s.InitialRoute
}

func (s *SettingsApp) GetRecordings() []Recording {
	recs, _ := GetRecordings()
	return recs
}

func (s *SettingsApp) DeleteRecording(id int) error {
	return DeleteRecording(id)
}

func (s *SettingsApp) UpdateRecording(id int, newText string) error {
	return UpdateRecording(id, newText)
}

var (
	settingsONNXOnce sync.Once
	settingsONNXErr  error
)

func ensureSettingsONNX() error {
	settingsONNXOnce.Do(func() {
		settingsONNXErr = InitONNXEnvironment()
	})
	return settingsONNXErr
}

func refineHistoryText(rawText string, cfg Config, forceLLM bool) (string, error) {
	dictWords, _ := GetDictionaryWords()
	if !cfg.PhoneticDictEnabled {
		dictWords = nil
	}
	if isGemmaAudioSTTModel(cfg.ActiveModel) {
		cfg.LLMActiveModel = "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
	}
	if !forceLLM && !cfg.LLMEnabled {
		if cfg.PhoneticDictEnabled && len(dictWords) > 0 {
			return ApplyPhoneticDictionary(rawText, dictWords), nil
		}
		return rawText, nil
	}

	port := getOrStartLLMServer(cfg)
	if port <= 0 {
		if forceLLM {
			return "", fmt.Errorf("no local LLM server available; ensure an LLM model is downloaded in Settings > Models")
		}
		if cfg.PhoneticDictEnabled && len(dictWords) > 0 {
			return ApplyPhoneticDictionary(rawText, dictWords), nil
		}
		return rawText, nil
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", port)
	isConformer := cfg.ActiveModel == "indicconformer.int8.onnx" || cfg.ActiveModel == "indicconformer.fp32.onnx"
	rawText = ApplyPhoneticDictionary(rawText, dictWords)
	words, _ := refinementContext(cfg, AppContextInfo{}, rawText, dictWords)
	prompt := dictationPrompt(cfg, isConformer, words, rawText)
	refined, err := refineTextWithLLM(rawText, url, prompt, cfg.LLMEnableThinking)
	if err != nil {
		if forceLLM {
			return "", err
		}
		return rawText, nil
	}

	if cfg.PhoneticDictEnabled && len(dictWords) > 0 {
		refined = ApplyExactDictionaryPolish(refined, dictWords)
	}
	return refined, nil
}

// RefineRecording re-refines an existing history recording's raw transcript using the active LLM and dictionary.
func (s *SettingsApp) RefineRecording(id int) (Recording, error) {
	rec, err := GetRecordingByID(id)
	if err != nil {
		return Recording{}, err
	}
	source := strings.TrimSpace(rec.RawTranscription)
	if source == "" {
		source = strings.TrimSpace(rec.Transcription)
	}
	if source == "" {
		return Recording{}, fmt.Errorf("no transcript text available to refine")
	}

	start := time.Now()
	cfg := loadConfig()
	refined, err := refineHistoryText(source, cfg, true)
	if err != nil {
		return Recording{}, err
	}
	elapsedUs := time.Since(start).Microseconds()

	if err := UpdateRecordingResult(id, source, refined, elapsedUs); err != nil {
		return Recording{}, err
	}
	return GetRecordingByID(id)
}

// RetranscribeRecording reloads the cached WAV audio for a history entry and transcribes + refines it with the active model.
func (s *SettingsApp) RetranscribeRecording(id int) (Recording, error) {
	rec, err := GetRecordingByID(id)
	if err != nil {
		return Recording{}, err
	}
	samples, err := loadAudioFromCache(rec.Filename)
	if err != nil {
		return Recording{}, err
	}

	cfg := loadConfig()
	samples = dictationGain(samples, cfg)

	start := time.Now()
	var rawText string

	switch {
	case IsParakeetActive(cfg.ActiveModel):
		if err := ensureSettingsONNX(); err != nil {
			return Recording{}, fmt.Errorf("ONNX initialization failed: %w", err)
		}
		dir := ResolveParakeetModelDir(cfg, cfg.ActiveModel)
		if err := LoadParakeetSessions(dir, cfg.ActiveModel); err != nil {
			return Recording{}, err
		}
		text, err := TranscribeParakeet(samples)
		if err != nil {
			return Recording{}, err
		}
		rawText = text

	case IsIndicTranscribeActive(cfg.ActiveModel):
		if err := ensureSettingsONNX(); err != nil {
			return Recording{}, fmt.Errorf("ONNX initialization failed: %w", err)
		}
		dir := ResolveIndicTranscribeModelDir(cfg, cfg.ActiveModel)
		if err := LoadIndicTranscribeSessions(dir, cfg.ActiveModel); err != nil {
			return Recording{}, err
		}
		text, err := TranscribeIndicTranscribe(samples, cfg)
		if err != nil {
			return Recording{}, err
		}
		rawText = text

	case IsTinyASRActive(cfg.ActiveModel):
		text, _, err := TranscribeTinyASR(samples, cfg, nil)
		if err != nil {
			return Recording{}, err
		}
		rawText = text

	case IsNeedleWhistleActive(cfg.ActiveModel):
		if err := ensureSettingsONNX(); err != nil {
			return Recording{}, fmt.Errorf("ONNX initialization failed: %w", err)
		}
		if err := LoadNeedleWhistle(ResolveWhistleModelPath(cfg)); err != nil {
			return Recording{}, err
		}
		text, err := TranscribeNeedleWhistle(samples, "")
		if err != nil {
			return Recording{}, err
		}
		rawText = text

	case cfg.ActiveModel == "indicconformer.int8.onnx" || cfg.ActiveModel == "indicconformer.fp32.onnx":
		if err := ensureSettingsONNX(); err != nil {
			return Recording{}, fmt.Errorf("ONNX initialization failed: %w", err)
		}
		if err := LoadConformerSessions(); err != nil {
			return Recording{}, err
		}
		text, err := TranscribeIndicConformer(samples)
		if err != nil {
			return Recording{}, err
		}
		rawText = text

	case isGemmaAudioSTTModel(cfg.ActiveModel):
		cfg.LLMActiveModel = "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
		words, _ := GetDictionaryWords()
		text, err := gemmaAudio(samples, cfg, getOrStartLLMServer(cfg), AppContextInfo{}, words)
		if err != nil {
			return Recording{}, err
		}
		rawText = text

	default:
		rawText = transcribeWhisperWithModel(cfg, cfg.ActiveModel, samples, "")
	}

	rawText = strings.TrimSpace(cleanSoundTags(rawText))
	if rawText == "" {
		return Recording{}, fmt.Errorf("no speech detected during re-transcription")
	}

	finalText, err := refineHistoryText(rawText, cfg, false)
	if err != nil {
		finalText = rawText
	}
	elapsedUs := time.Since(start).Microseconds()

	if err := UpdateRecordingResult(id, rawText, finalText, elapsedUs); err != nil {
		return Recording{}, err
	}
	return GetRecordingByID(id)
}

func (s *SettingsApp) InstallUpdateAndRestart() error {
	return triggerInstallUpdateAndRestart()
}

func (s *SettingsApp) GetVersion() string {
	return AppVersion
}

func (s *SettingsApp) GetUpdateStatus() UpdateState {
	return readUpdateState()
}

func (s *SettingsApp) GetAnalytics() []Analytics {
	an, _ := GetAnalytics()
	return an
}

func (s *SettingsApp) GetConfig() Config {
	return loadConfig()
}

func (s *SettingsApp) SetInputBoost(enabled bool, gain float32) {
	cfg := loadConfig()
	cfg.InputBoostEnabled = enabled
	cfg.InputBoostGain = gain
	saveConfig(cfg)
}

func (s *SettingsApp) SetAudioDucking(enabled bool) {
	cfg := loadConfig()
	cfg.AudioDuckingEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetSelfLearning(enabled bool) {
	cfg := loadConfig()
	cfg.SelfLearningEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) GetLearnedCorrections() []LearnedCorrection {
	list, _ := GetLearnedCorrections()
	return list
}

func (s *SettingsApp) ToggleLearnedCorrection(id int, enabled bool) error {
	return ToggleLearnedCorrection(id, enabled)
}

func (s *SettingsApp) DeleteLearnedCorrection(id int) error {
	return DeleteLearnedCorrection(id)
}

func (s *SettingsApp) ClearLearnedCorrections() error {
	return ClearLearnedCorrections()
}

func (s *SettingsApp) GetVoiceSnippets() []VoiceSnippet {
	list, _ := GetVoiceSnippets()
	return list
}

func (s *SettingsApp) AddVoiceSnippet(trigger, expansion string) error {
	return AddVoiceSnippet(trigger, expansion)
}

func (s *SettingsApp) ToggleVoiceSnippet(id int, enabled bool) error {
	return ToggleVoiceSnippet(id, enabled)
}

func (s *SettingsApp) DeleteVoiceSnippet(id int) error {
	return DeleteVoiceSnippet(id)
}

func (s *SettingsApp) SetProcessingEngine(engine string) {
	cfg := loadConfig()
	if engine != "vulkan" && engine != "cuda" {
		engine = "cpu"
	}
	cfg.ProcessingEngine = engine
	saveConfig(cfg)
}

func (s *SettingsApp) GetGPUDevices() []string {
	return GetGPUDevicesList()
}

func (s *SettingsApp) SetSelectedGPU(gpuName string) {
	cfg := loadConfig()
	cfg.SelectedGPU = gpuName
	saveConfig(cfg)
}

func (s *SettingsApp) SetKeybinds(key1 uint16, name1 string, key2 uint16, name2 string) {
	cfg := loadConfig()
	cfg.Keybind1Rawcode = key1
	cfg.Keybind1Name = name1
	cfg.Keybind2Rawcode = key2
	cfg.Keybind2Name = name2
	cfg.KeybindCaptureActive = false
	if err := saveConfig(cfg); err != nil {
		fmt.Println("Failed to save keybinds:", err)
		return
	}
	cacheKeyboardShortcutConfig(cfg)
}

func (s *SettingsApp) SetKeybindCaptureActive(active bool) {
	cfg := loadConfig()
	cfg.KeybindCaptureActive = active
	if err := saveConfig(cfg); err != nil {
		fmt.Println("Failed to save keybind capture state:", err)
		return
	}
	cacheKeyboardShortcutConfig(cfg)
}

func (s *SettingsApp) SetStartOnStartup(enabled bool) error {
	cfg := loadConfig()
	if err := setAutoStart(enabled); err != nil {
		return err
	}
	cfg.StartOnStartup = enabled
	return saveConfig(cfg)
}

func (s *SettingsApp) SetStartMinimized(enabled bool) error {
	cfg := loadConfig()
	cfg.StartMinimized = enabled
	return saveConfig(cfg)
}

func (s *SettingsApp) SetLLMEnableThinking(enabled bool) {
	cfg := loadConfig()
	cfg.LLMEnableThinking = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetPillStyle(style string) error {
	cfg := loadConfig()
	cfg.PillStyle = normalizePillStyle(style)
	return saveConfig(cfg)
}

func (s *SettingsApp) GetPlatform() string {
	return runtime.GOOS
}

func (s *SettingsApp) SelectDataFolder() (string, error) {
	return wailsRuntime.OpenDirectoryDialog(s.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select LocalFlow Data Folder",
	})
}

func (s *SettingsApp) SetDataFolder(path string) error {
	cfg := loadConfig()
	if cfg.DataFolder == path {
		return nil
	}

	// Create the new folder if it doesn't exist
	err := os.MkdirAll(path, 0755)
	if err != nil {
		return err
	}

	oldDataDir := getDataDir(cfg)

	oldDbPath := filepath.Join(oldDataDir, "localflow.db")
	newDbPath := filepath.Join(path, "localflow.db")

	// 1. Close current database connection
	closeDB()

	// 2. Copy SQLite database file if it exists at old location
	if _, err := os.Stat(oldDbPath); err == nil {
		dbData, err := os.ReadFile(oldDbPath)
		if err == nil {
			_ = os.WriteFile(newDbPath, dbData, 0644)
		}
	}

	// 3. Copy WAV files from old audio_cache to new audio_cache
	oldAudioDir := filepath.Join(oldDataDir, "audio_cache")
	newAudioDir := filepath.Join(path, "audio_cache")
	_ = os.MkdirAll(newAudioDir, 0755)

	entries, err := os.ReadDir(oldAudioDir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && filepath.Ext(entry.Name()) == ".wav" {
				oldFile := filepath.Join(oldAudioDir, entry.Name())
				newFile := filepath.Join(newAudioDir, entry.Name())
				fileData, err := os.ReadFile(oldFile)
				if err == nil {
					_ = os.WriteFile(newFile, fileData, 0644)
					_ = os.Remove(oldFile)
				}
			}
		}
	}

	// 3.5. Move model files from the previous data folder and legacy project folder.
	newModelsDir := filepath.Join(path, "models")
	_ = os.MkdirAll(newModelsDir, 0755)
	moveModelFiles(filepath.Join(oldDataDir, "models"), newModelsDir)
	if oldDataDir != "." {
		moveModelFiles("models", newModelsDir)
	}

	// Update config
	cfg.DataFolder = path
	saveConfig(cfg)

	// 4. Re-open / initialize database at new path
	return initDB()
}

func getDataDir(cfg Config) string {
	if cfg.DataFolder != "" && cfg.DataFolder != "Default" {
		return cfg.DataFolder
	}
	return getBaseAppDir()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func copyFile(src string, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

func moveModelFiles(srcDir string, dstDir string) {
	if srcDir == dstDir {
		return
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".bin" {
			continue
		}
		src := filepath.Join(srcDir, entry.Name())
		dst := filepath.Join(dstDir, entry.Name())
		if fileExists(dst) {
			_ = os.Remove(src)
			continue
		}
		if err := copyFile(src, dst); err == nil {
			_ = os.Remove(src)
		}
	}
}

type WhisperModelInfo struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Filename         string `json:"filename"`
	URL              string `json:"url"`
	SizeMB           int    `json:"size_mb"`
	SpeedLabel       string `json:"speed_label"`
	SpeedDescription string `json:"speed_description"`
	Description      string `json:"description"`
	Language         string `json:"language"`
	ModelType        string `json:"model_type"` // "whisper" or "llm"
	Parameters       string `json:"parameters,omitempty"`
	IsDisabled       bool   `json:"is_disabled"`
	DisabledReason   string `json:"disabled_reason,omitempty"`
}

var AvailableModels = []WhisperModelInfo{
	{
		ID:               "tiny",
		Name:             "Tiny (English)",
		Filename:         "ggml-tiny.en.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-tiny.en.bin",
		SizeMB:           75,
		SpeedLabel:       "Super fast",
		SpeedDescription: "~10-15x realtime",
		Description:      "Fastest startup and lowest memory usage.",
		Language:         "english",
		ModelType:        "whisper",
	},
	{
		ID:               "base",
		Name:             "Base (English)",
		Filename:         "ggml-base.en.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.en.bin",
		SizeMB:           142,
		SpeedLabel:       "Fast",
		SpeedDescription: "~6-10x realtime",
		Description:      "Good default for quick dictation.",
		Language:         "english",
		ModelType:        "whisper",
	},
	{
		ID:               "small",
		Name:             "Small (English)",
		Filename:         "ggml-small.en.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.en.bin",
		SizeMB:           465,
		SpeedLabel:       "Balanced",
		SpeedDescription: "~2-4x realtime",
		Description:      "Better accuracy with a noticeable speed cost.",
		Language:         "english",
		ModelType:        "whisper",
	},
	{
		ID:               "medium",
		Name:             "Medium (English)",
		Filename:         "ggml-medium.en.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-medium.en.bin",
		SizeMB:           1530,
		SpeedLabel:       "Accurate",
		SpeedDescription: "~1x realtime",
		Description:      "High accuracy with heavier CPU and memory usage.",
		Language:         "english",
		ModelType:        "whisper",
	},
	{
		ID:               "large-turbo",
		Name:             "Large v3 Turbo",
		Filename:         "ggml-large-v3-turbo.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin",
		SizeMB:           1624,
		SpeedLabel:       "High accuracy",
		SpeedDescription: "~1-2x realtime",
		Description:      "Best quality option with optimized inference speed.",
		Language:         "english",
		ModelType:        "whisper",
	},
	{
		ID:               "tiny-multilingual",
		Name:             "Tiny (Multilingual)",
		Filename:         "ggml-tiny.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-tiny.bin",
		SizeMB:           75,
		SpeedLabel:       "Super fast",
		SpeedDescription: "~10-15x realtime",
		Description:      "Multilingual model. Fastest startup and lowest memory usage.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "base-multilingual",
		Name:             "Base (Multilingual)",
		Filename:         "ggml-base.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin",
		SizeMB:           142,
		SpeedLabel:       "Fast",
		SpeedDescription: "~6-10x realtime",
		Description:      "Multilingual model. Balanced speed and accuracy.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "small-multilingual",
		Name:             "Small (Multilingual)",
		Filename:         "ggml-small.bin",
		URL:              "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin",
		SizeMB:           465,
		SpeedLabel:       "Balanced",
		SpeedDescription: "~2-4x realtime",
		Description:      "Multilingual model. Better accuracy with a speed cost.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "adalat-medium-ml-rmft",
		Name:             "Medium R-MFT (Malayalam)",
		Filename:         "ggml-medium-ml-rmft-q5_k.bin",
		URL:              "https://huggingface.co/trysem/whisper-medium-ml-rmft-GGML/resolve/d74f7c977db533801f3580b85177426e77c9c96a/ggml-model-q5_k.bin?download=true",
		SizeMB:           546,
		SpeedLabel:       "Best quality",
		SpeedDescription: "R-MFT Medium · Q5_K quantized",
		Description:      "Adalat Vividh-ASR Medium R-MFT. Best global WER in the Vividh Malayalam benchmark; downloaded as a Whisper.cpp-compatible Q5_K model.",
		Language:         "malayalam",
		ModelType:        "whisper",
	},
	{
		ID:               "adalat-medium-ml-high-lr",
		Name:             "Medium High-LR (Malayalam)",
		Filename:         "ggml-medium-ml-high-lr.bin",
		SizeMB:           1500,
		SpeedLabel:       "High quality",
		SpeedDescription: "769M parameters · conversion needed",
		Description:      "Adalat Vividh-ASR Medium High-LR. The Transformers checkpoint has no compatible Whisper.cpp export in the model collection yet.",
		Language:         "malayalam",
		ModelType:        "whisper",
		IsDisabled:       true,
		DisabledReason:   "No Whisper.cpp-compatible GGML export is available for this variant yet.",
	},
	{
		ID:               "adalat-small-ml-high-lr",
		Name:             "Small High-LR (Malayalam)",
		Filename:         "ggml-small-ml-high-lr.bin",
		SizeMB:           500,
		SpeedLabel:       "Edge balanced",
		SpeedDescription: "244M parameters · conversion needed",
		Description:      "Adalat Vividh-ASR Small High-LR. The Transformers checkpoint has no compatible Whisper.cpp export in the model collection yet.",
		Language:         "malayalam",
		ModelType:        "whisper",
		IsDisabled:       true,
		DisabledReason:   "No Whisper.cpp-compatible GGML export is available for this variant yet.",
	},
	{
		ID:               "adalat-small-ml-rmft",
		Name:             "Small R-MFT (Malayalam)",
		Filename:         "ggml-small-ml-rmft.bin",
		SizeMB:           500,
		SpeedLabel:       "Edge robust",
		SpeedDescription: "244M parameters · conversion needed",
		Description:      "Adalat Vividh-ASR Small R-MFT. The Transformers checkpoint has no compatible Whisper.cpp export in the model collection yet.",
		Language:         "malayalam",
		ModelType:        "whisper",
		IsDisabled:       true,
		DisabledReason:   "No Whisper.cpp-compatible GGML export is available for this variant yet.",
	},
	{
		ID:               "indic-conformer-120m-int8",
		Name:             "Indic Conformer 120M INT8 (Malayalam)",
		Filename:         "indicconformer.int8.onnx",
		URL:              "https://huggingface.co/KarthikSambhuR/indicconformer_stt_ml_hybrid_rnnt_large/resolve/main/model.int8.onnx?download=true",
		SizeMB:           141,
		SpeedLabel:       "Blazing Fast (ONNX)",
		SpeedDescription: "Quantized 8-bit model",
		Description:      "Quantized 8-bit Indic Conformer 120M model for Malayalam. Extremely fast and lightweight.",
		Language:         "malayalam",
		ModelType:        "whisper",
	},
	{
		ID:               "indic-conformer-120m-fp32",
		Name:             "Indic Conformer 120M FP32 (Malayalam)",
		Filename:         "indicconformer.fp32.onnx",
		URL:              "https://huggingface.co/KarthikSambhuR/indicconformer_stt_ml_hybrid_rnnt_large/resolve/main/model.fp32.onnx?download=true",
		SizeMB:           494,
		SpeedLabel:       "Accurate (ONNX)",
		SpeedDescription: "Full precision 32-bit model",
		Description:      "Full precision 32-bit Indic Conformer 120M model for Malayalam. Balanced speed and accuracy.",
		Language:         "malayalam",
		ModelType:        "whisper",
	},
	{
		ID:               "telegram-tinyasr",
		Name:             "Telegram TinyASR (75 Languages)",
		Filename:         "tinyasr",
		URL:              "https://huggingface.co/TelegramMessenger/TinyASR/resolve/main/models/en-ru-uk.tzf.gz?download=true",
		SizeMB:           76,
		SpeedLabel:       "Ultra-Fast (~100 MB RAM)",
		SpeedDescription: "INT4 Zipformer · EN & ML Ready + Auto-DL",
		Description:      "Telegram's ultra-tiny INT4 speech recognition suite (~76 MB core with English, Malayalam, TinyLID auto-detect & Silero VAD). Other languages download automatically on demand when detected (~30–37 MB each).",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "cactus-whistle",
		Name:             "Cactus Whistle (Multilingual)",
		Filename:         "whistle.cact",
		URL:              "https://huggingface.co/Cactus-Compute/whistle/resolve/main/whistle.cact",
		SizeMB:           17,
		SpeedLabel:       "Ultra-compact (17 MB)",
		SpeedDescription: "2-bit quantized edge ASR",
		Description:      "Ultra-compact 16.9 MB ASR model by Cactus Compute powered by Needle. Supports English, German, French, Spanish, Italian, Dutch, and Polish.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "parakeet-tdt-v3",
		Name:             "NVIDIA Parakeet TDT v3 (ONNX)",
		Filename:         "parakeet-tdt-v3",
		URL:              "https://huggingface.co/istupakov/parakeet-tdt-0.6b-v3-onnx/resolve/main/encoder-model.int8.onnx?download=true",
		SizeMB:           640,
		SpeedLabel:       "Blazing Fast (ONNX)",
		SpeedDescription: "High-accuracy 25-language TDT model",
		Description:      "NVIDIA Parakeet TDT 0.6B v3 (INT8 ONNX). Fast transcription with built-in punctuation and capitalization.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "parakeet-redux",
		Name:             "Parakeet Redux (1.58-bit ONNX)",
		Filename:         "parakeet-redux",
		URL:              "https://huggingface.co/eschmidbauer/parakeet-redux-onnx/resolve/main/encoder-model.onnx?download=true",
		SizeMB:           398,
		SpeedLabel:       "Ultra Fast (ONNX)",
		SpeedDescription: "1.58-bit ternary quantized TDT model",
		Description:      "Moondream Parakeet Redux (1.58-bit ternary ONNX export of Parakeet TDT v3). Smaller footprint and faster CPU inference.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "indic-transcribe-core-q4",
		Name:             "Indic-Transcribe Core (INT4 ONNX)",
		Filename:         "indic-transcribe-core-q4",
		URL:              "https://huggingface.co/kazuto098/indic-transcribe-core-int4-onnx/resolve/main/onnx/encoder.onnx?download=true",
		SizeMB:           815,
		SpeedLabel:       "Fast & Compact (INT4 ONNX)",
		SpeedDescription: "4-bit quantized 1.2B Indic ASR",
		Description:      "Bodhan AI Indic-Transcribe Core (4-bit ONNX). Fast, compact native-script transcription across 25 Indian languages + English.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "indic-transcribe-core-int8",
		Name:             "Indic-Transcribe Core (INT8 ONNX)",
		Filename:         "indic-transcribe-core-int8",
		URL:              "https://huggingface.co/adidsh/indic-transcribe-core-int8-onnx/resolve/main/model/encoder.onnx?download=true",
		SizeMB:           1450,
		SpeedLabel:       "Balanced (INT8 ONNX)",
		SpeedDescription: "Accurate 8-bit 1.2B Indic ASR",
		Description:      "Bodhan AI Indic-Transcribe Core (INT8 ONNX). Higher accuracy native-script transcription across 25 Indian languages + English.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "indic-transcribe-flex-int8",
		Name:             "Indic-Transcribe Flex (INT8 ONNX)",
		Filename:         "indic-transcribe-flex-int8",
		URL:              "https://huggingface.co/adidsh/indic-transcribe-flex-int8-onnx/resolve/main/model/encoder.onnx?download=true",
		SizeMB:           1450,
		SpeedLabel:       "Balanced (INT8 ONNX)",
		SpeedDescription: "8-bit quantized 1.2B Flex ASR",
		Description:      "Bodhan AI Indic-Transcribe Flex (INT8 ONNX). Supports 27 Indian languages with native, mixed-script, and Romanized output.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "indic-transcribe-flex-fp32",
		Name:             "Indic-Transcribe Flex (FP32 ONNX)",
		Filename:         "indic-transcribe-flex-fp32",
		URL:              "https://huggingface.co/iniquitous/indic-transcribe-flex-onnx/resolve/main/encoder.onnx?download=true",
		SizeMB:           4700,
		SpeedLabel:       "Accurate (FP32 ONNX)",
		SpeedDescription: "Full precision 1.2B Flex ASR",
		Description:      "Bodhan AI Indic-Transcribe Flex (Full FP32 ONNX). Maximum accuracy across 27 Indian languages with native, mixed-script, and Romanized modes.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
	{
		ID:               "horizon-punct-small",
		Name:             "Horizon Punctuation & Case (88 Languages)",
		Filename:         "punctuation",
		URL:              "https://huggingface.co/Horizon-Labs/multilingual-punctuation-truecase-small/resolve/main/onnx/model_quantized.onnx?download=true",
		SizeMB:           302,
		SpeedLabel:       "Blazing Fast (~25 ms)",
		SpeedDescription: "mmBERT-small INT8 ONNX · 88 Languages",
		Description:      "Zero-hallucination INT8 ONNX punctuation & truecasing encoder covering 88 languages (including Malayalam & English) in ~15–40 ms on CPU without an LLM.",
		Language:         "multilingual",
		ModelType:        "llm",
	},
	{
		ID:               "smollm2-135m",
		Name:             "SmolLM2 135M (Refinement)",
		Filename:         "SmolLM2-135M-Instruct-Q8_0.gguf",
		URL:              "https://huggingface.co/unsloth/SmolLM2-135M-Instruct-GGUF/resolve/main/SmolLM2-135M-Instruct-Q8_0.gguf?download=true",
		SizeMB:           145,
		SpeedLabel:       "Ultra Lightweight",
		SpeedDescription: "Blazing fast inference on any CPU",
		Description:      "An extremely compact model designed for fast formatting, punctuation cleanup, and spelling correction.",
		Language:         "english",
		ModelType:        "llm",
	},
	{
		ID:               "s1-mini",
		Name:             "S1-mini (Superwhisper Normalizer)",
		Filename:         "s1-mini-q4_k_m.gguf",
		URL:              "https://huggingface.co/superwhisper/s1-mini-GGUF/resolve/main/s1-mini-q4_k_m.gguf?download=true",
		SizeMB:           462,
		SpeedLabel:       "Specialized ASR Normalizer",
		SpeedDescription: "94.8% token accuracy text normalizer built specifically for dictation",
		Description:      "A specialized 0.6B model by Superwhisper for cleaning speech-to-text transcripts, resolving self-corrections, removing fillers, and formatting dates/numbers/punctuation.",
		Language:         "english",
		ModelType:        "llm",
	},
	{
		ID:               "qwen3-0.6b",
		Name:             "Qwen 3 0.6B (Refinement)",
		Filename:         "Qwen3-0.6B-UD-Q4_K_XL.gguf",
		URL:              "https://huggingface.co/unsloth/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-UD-Q4_K_XL.gguf?download=true",
		SizeMB:           418,
		SpeedLabel:       "Fast & Lightweight",
		SpeedDescription: "Optimized for grammar and formatting correction",
		Description:      "A small but highly capable model for real-time formatting, grammar, and stutter correction.",
		Language:         "english",
		ModelType:        "llm",
	},
	{
		ID:               "gemma4-e2b",
		Name:             "Gemma 4 E2B (Refinement)",
		Filename:         "gemma-4-E2B-it-UD-Q4_K_XL.gguf",
		URL:              "https://huggingface.co/unsloth/gemma-4-E2B-it-GGUF/resolve/main/gemma-4-E2B-it-UD-Q4_K_XL.gguf?download=true",
		SizeMB:           3246,
		SpeedLabel:       "High Quality",
		SpeedDescription: "Intelligent and expressive refinement",
		Description:      "Gemma 4 E2B model optimized for premium-quality formatting, context preservation, and grammar correction.",
		Language:         "english",
		ModelType:        "llm",
	},
	{
		ID:               "sarvam-1-3b",
		Name:             "Sarvam 1 3B (Refinement)",
		Filename:         "sarvam-1-Q4_K_M.gguf",
		URL:              "https://huggingface.co/bartowski/sarvam-1-GGUF/resolve/main/sarvam-1-Q4_K_M.gguf?download=true",
		SizeMB:           1250,
		SpeedLabel:       "Balanced",
		SpeedDescription: "Bilingual English/Malayalam model",
		Description:      "Sarvam 1 3B model optimized for English and Malayalam text refinement.",
		Language:         "malayalam",
		ModelType:        "llm",
	},
	{
		ID:               "gemma4-e2b-audio",
		Name:             "Gemma 4 E2B (Direct Audio STT)",
		Filename:         "gemma-4-e2b-mmproj-BF16.gguf",
		URL:              "https://huggingface.co/unsloth/gemma-4-E2B-it-GGUF/resolve/main/mmproj-BF16.gguf?download=true",
		SizeMB:           941,
		SpeedLabel:       "Direct Audio (RTF ~0.08)",
		SpeedDescription: "Directly processes audio on GPU",
		Description:      "Gemma 4 E2B audio projector (mmproj) for direct audio-to-text transcription. Requires Gemma 4 E2B (Refinement) GGUF.",
		Language:         "multilingual",
		ModelType:        "whisper",
	},
}

func whisperLanguageCode(filename string) string {
	for _, model := range AvailableModels {
		if model.Filename == filename && model.Language == "malayalam" {
			return "ml"
		}
	}
	return "en"
}

func isAdalatWhisperModel(filename string) bool {
	for _, model := range AvailableModels {
		if model.Filename == filename && strings.HasPrefix(model.ID, "adalat-") {
			return true
		}
	}
	return false
}

type ModelStatus struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Filename         string `json:"filename"`
	SizeMB           int    `json:"size_mb"`
	SpeedLabel       string `json:"speed_label"`
	SpeedDescription string `json:"speed_description"`
	Description      string `json:"description"`
	Parameters       string `json:"parameters,omitempty"`
	IsDownloaded     bool   `json:"is_downloaded"`
	IsActive         bool   `json:"is_active"`
	IsDownloading    bool   `json:"is_downloading"`
	DownloadProgress int    `json:"download_progress"`
	Language         string `json:"language"`
	ModelType        string `json:"model_type"`
	IsDisabled       bool   `json:"is_disabled"`
	DisabledReason   string `json:"disabled_reason,omitempty"`
}

var (
	downloadLock     sync.Mutex
	downloadProgress = make(map[string]int) // modelID -> percent
)

func (s *SettingsApp) GetModelsList() []ModelStatus {
	cfg := loadConfig()
	activeFilename := cfg.ActiveModel
	if activeFilename == "" {
		activeFilename = "whistle.cact"
	}

	modelsDir := s.getModelsDir()
	_ = os.MkdirAll(modelsDir, 0755)

	downloadLock.Lock()
	defer downloadLock.Unlock()

	var out []ModelStatus
	for _, m := range AvailableModels {
		pathInCustom := filepath.Join(modelsDir, m.Filename)
		pathInLocal := filepath.Join("models", m.Filename)

		isDownloaded := false
		if IsTinyASRActive(m.ID) {
			isDownloaded = IsTinyASRModelDownloaded(modelsDir)
		} else if IsPunctModelID(m.ID) {
			isDownloaded = IsPunctModelDownloaded(modelsDir)
		} else if IsParakeetActive(m.ID) {
			isDownloaded = IsParakeetModelDownloaded(modelsDir, m.ID)
		} else if IsIndicTranscribeActive(m.ID) {
			isDownloaded = IsIndicTranscribeModelDownloaded(modelsDir, m.ID)
		} else if m.ID == "indic-conformer-120m-int8" || m.ID == "indic-conformer-120m-fp32" {
			tokenizerPath := filepath.Join(modelsDir, "tokenizer.model")
			modelPathCustom := filepath.Join(modelsDir, m.Filename)
			modelPathLocal := filepath.Join("models", m.Filename)
			_, errT := os.Stat(tokenizerPath)
			_, errM1 := os.Stat(modelPathCustom)
			_, errM2 := os.Stat(modelPathLocal)
			if errT == nil && (errM1 == nil || errM2 == nil) {
				isDownloaded = true
			}
		} else {
			if _, err := os.Stat(pathInCustom); err == nil {
				isDownloaded = true
			} else if _, err := os.Stat(pathInLocal); err == nil {
				isDownloaded = true
			}
		}

		progress, isDownloading := downloadProgress[m.ID]

		isGemmaAudioActive := activeFilename == "gemma-4-e2b-mmproj-BF16.gguf" || activeFilename == "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
		isActive := m.Filename == activeFilename
		if m.ID == "gemma4-e2b-audio" {
			isActive = isGemmaAudioActive
		} else if IsPunctModelID(m.ID) {
			isActive = isDownloaded && cfg.PunctModelEnabled
		} else if m.ModelType == "llm" {
			isActive = m.Filename == cfg.LLMActiveModel
		}

		isDisabled := m.IsDisabled
		isConformerActive := activeFilename == "indicconformer.int8.onnx" || activeFilename == "indicconformer.fp32.onnx"
		if !IsPunctModelID(m.ID) {
			if isConformerActive && m.ModelType == "llm" && m.ID != "gemma4-e2b" && m.ID != "sarvam-1-3b" {
				isDisabled = true
			} else if isGemmaAudioActive && m.ModelType == "llm" && m.ID != "gemma4-e2b" {
				isDisabled = true
			}
		}

		out = append(out, ModelStatus{
			ID:               m.ID,
			Name:             m.Name,
			Filename:         m.Filename,
			SizeMB:           m.SizeMB,
			SpeedLabel:       m.SpeedLabel,
			SpeedDescription: m.SpeedDescription,
			Description:      m.Description,
			Parameters:       m.Parameters,
			IsDownloaded:     isDownloaded,
			IsActive:         isActive,
			IsDownloading:    isDownloading,
			DownloadProgress: progress,
			Language:         m.Language,
			ModelType:        m.ModelType,
			IsDisabled:       isDisabled,
			DisabledReason:   m.DisabledReason,
		})
	}
	return out
}

func (s *SettingsApp) getModelsDir() string {
	cfg := loadConfig()
	return filepath.Join(getDataDir(cfg), "models")
}

func (s *SettingsApp) ensureModelInDataFolder(filename string) error {
	modelsDir := s.getModelsDir()
	targetPath := filepath.Join(modelsDir, filename)
	if IsTinyASRActive(filename) {
		if !IsTinyASRModelDownloaded(modelsDir) {
			return fmt.Errorf("incomplete TinyASR model %s", filename)
		}
		return nil
	}
	if IsPunctModelID(filename) {
		if !IsPunctModelDownloaded(modelsDir) {
			return fmt.Errorf("incomplete punctuation ONNX model %s", filename)
		}
		return nil
	}
	if IsIndicTranscribeActive(filename) {
		if !IsIndicTranscribeModelDownloaded(modelsDir, filename) {
			return fmt.Errorf("incomplete Indic model %s", filename)
		}
		return nil
	}

	if filename == "indicconformer.int8.onnx" || filename == "indicconformer.fp32.onnx" {
		tokenizerTarget := filepath.Join(modelsDir, "tokenizer.model")
		if !fileExists(tokenizerTarget) {
			legacyTokenizer := filepath.Join("models", "tokenizer.model")
			if fileExists(legacyTokenizer) {
				if err := copyFile(legacyTokenizer, tokenizerTarget); err == nil {
					_ = os.Remove(legacyTokenizer)
				}
			}
		}
		if !fileExists(tokenizerTarget) {
			return fmt.Errorf("tokenizer.model is not downloaded")
		}
	}

	if fileExists(targetPath) {
		return nil
	}

	legacyPath := filepath.Join("models", filename)
	if fileExists(legacyPath) {
		if err := copyFile(legacyPath, targetPath); err != nil {
			return err
		}
		_ = os.Remove(legacyPath)
		return nil
	}

	return fmt.Errorf("model file %s is not downloaded", filename)
}

// WriteCounter counts the number of bytes written to it and publishes progress.
type WriteCounter struct {
	Total      uint64
	ContentLen uint64
	StartTime  time.Time
	LastUpdate time.Time
	OnProgress func(percent int, speed float64, eta time.Duration)
}

func (wc *WriteCounter) Write(p []byte) (int, error) {
	n := len(p)
	wc.Total += uint64(n)
	if wc.ContentLen > 0 {
		now := time.Now()
		if now.Sub(wc.LastUpdate) >= 1*time.Second || wc.Total == wc.ContentLen {
			wc.LastUpdate = now
			percent := int((float64(wc.Total) / float64(wc.ContentLen)) * 100)
			if percent > 100 {
				percent = 100
			}

			elapsed := now.Sub(wc.StartTime)
			var speed float64
			var eta time.Duration
			if elapsed > 0 {
				speed = float64(wc.Total) / elapsed.Seconds()
				if speed > 0 {
					remainingBytes := wc.ContentLen - wc.Total
					eta = time.Duration(float64(remainingBytes)/speed) * time.Second
				}
			}

			wc.OnProgress(percent, speed, eta)
		}
	}
	return n, nil
}

func formatBytes(bytes float64) string {
	if bytes >= 1024*1024*1024 {
		return fmt.Sprintf("%.2f GB", bytes/(1024*1024*1024))
	}
	if bytes >= 1024*1024 {
		return fmt.Sprintf("%.2f MB", bytes/(1024*1024))
	}
	if bytes >= 1024 {
		return fmt.Sprintf("%.2f KB", bytes/1024)
	}
	return fmt.Sprintf("%.0f B", bytes)
}

func formatDuration(d time.Duration) string {
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second

	if h > 0 {
		return fmt.Sprintf("%dh %dm %ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

func (s *SettingsApp) DownloadModel(id string) {
	downloadLock.Lock()
	if _, exists := downloadProgress[id]; exists {
		downloadLock.Unlock()
		return
	}
	downloadProgress[id] = 0
	downloadLock.Unlock()

	var targetModel *WhisperModelInfo
	for i := range AvailableModels {
		if AvailableModels[i].ID == id {
			targetModel = &AvailableModels[i]
			break
		}
	}
	if targetModel == nil {
		downloadLock.Lock()
		delete(downloadProgress, id)
		downloadLock.Unlock()
		return
	}
	if targetModel.IsDisabled {
		downloadLock.Lock()
		delete(downloadProgress, id)
		downloadLock.Unlock()
		return
	}

	go func() {
		defer func() {
			downloadLock.Lock()
			delete(downloadProgress, id)
			downloadLock.Unlock()
		}()

		modelsDir := s.getModelsDir()
		_ = os.MkdirAll(modelsDir, 0755)

		if IsPunctModelID(id) {
			files := PunctModelFiles()
			targetDir := filepath.Join(modelsDir, punctModelDir)
			if err := os.MkdirAll(targetDir, 0755); err != nil {
				wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
				return
			}
			var totalApproxBytes int64
			for _, f := range files {
				totalApproxBytes += f.ApproxMB * 1024 * 1024
			}
			var downloadedSoFar int64
			for _, f := range files {
				destPath := filepath.Join(targetDir, f.Filename)
				if st, err := os.Stat(destPath); err == nil && st.Size() > 0 {
					downloadedSoFar += f.ApproxMB * 1024 * 1024
					continue
				}
				startTime := time.Now()
				fileApprox := f.ApproxMB * 1024 * 1024
				err := downloadRawFileWithProgress(f.URL, destPath, func(written, total int64) {
					overall := int(((downloadedSoFar + written) * 100) / totalApproxBytes)
					if overall > 99 {
						overall = 99
					}
					elapsed := time.Since(startTime).Seconds()
					var speed float64
					var eta time.Duration
					if elapsed > 0 {
						speed = float64(written) / elapsed
						if speed > 0 {
							rem := totalApproxBytes - (downloadedSoFar + written)
							if rem < 0 {
								rem = 0
							}
							eta = time.Duration(float64(rem)/speed) * time.Second
						}
					}
					downloadLock.Lock()
					downloadProgress[id] = overall
					downloadLock.Unlock()
					wailsRuntime.EventsEmit(s.ctx, "model-download-progress", id, overall, formatBytes(speed)+"/s", formatDuration(eta))
				})
				if err != nil {
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				downloadedSoFar += fileApprox
			}
			wailsRuntime.EventsEmit(s.ctx, "model-download-done", id)
			return
		}

		if IsTinyASRActive(id) {
			cfgCur := loadConfig()
			files := TinyASRFilesForLanguages(effectiveTinyASRSpokenLanguages(cfgCur))
			targetDir := filepath.Join(modelsDir, "tinyasr")
			if err := os.MkdirAll(targetDir, 0755); err != nil {
				wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
				return
			}
			var totalApproxBytes int64
			for _, f := range files {
				totalApproxBytes += f.ApproxMB * 1024 * 1024
			}
			if totalApproxBytes <= 0 {
				totalApproxBytes = 38 * 1024 * 1024
			}
			var downloadedSoFar int64
			for _, f := range files {
				destPath := filepath.Join(targetDir, f.Filename)
				if st, err := os.Stat(destPath); err == nil && st.Size() > 0 {
					downloadedSoFar += f.ApproxMB * 1024 * 1024
					continue
				}
				startTime := time.Now()
				fileApprox := f.ApproxMB * 1024 * 1024
				err := downloadGzippedFile(f.URL, destPath, func(written, total int64) {
					fileTotal := total
					if fileTotal <= 0 {
						fileTotal = fileApprox
					}
					overall := int(((downloadedSoFar + written) * 100) / totalApproxBytes)
					if overall > 99 {
						overall = 99
					}
					elapsed := time.Since(startTime).Seconds()
					var speed float64
					var eta time.Duration
					if elapsed > 0 {
						speed = float64(written) / elapsed
						if speed > 0 {
							rem := totalApproxBytes - (downloadedSoFar + written)
							if rem < 0 {
								rem = 0
							}
							eta = time.Duration(float64(rem)/speed) * time.Second
						}
					}
					downloadLock.Lock()
					downloadProgress[id] = overall
					downloadLock.Unlock()
					wailsRuntime.EventsEmit(s.ctx, "model-download-progress", id, overall, formatBytes(speed)+"/s", formatDuration(eta))
				})
				if err != nil {
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				downloadedSoFar += fileApprox
			}
			wailsRuntime.EventsEmit(s.ctx, "model-download-done", id)
			return
		}

		if IsIndicTranscribeActive(id) {
			dirName, files := IndicTranscribeModelFiles(id)
			targetDir := filepath.Join(modelsDir, dirName)
			if err := os.MkdirAll(targetDir, 0755); err != nil {
				wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
				return
			}
			var totalApproxBytes int64
			for _, f := range files {
				if !f.Optional {
					totalApproxBytes += f.ApproxMB * 1024 * 1024
				}
			}
			if totalApproxBytes <= 0 {
				totalApproxBytes = 1024 * 1024
			}
			var downloadedSoFar int64
			for _, f := range files {
				destPath := filepath.Join(targetDir, f.Filename)
				if st, err := os.Stat(destPath); err == nil && st.Size() > 0 {
					if !f.Optional {
						downloadedSoFar += st.Size()
					}
					continue
				}
				tmpFile := destPath + ".tmp"
				resp, err := http.Get(f.URL)
				if err != nil {
					if f.Optional {
						continue
					}
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				if resp.StatusCode != http.StatusOK {
					resp.Body.Close()
					if f.Optional {
						continue
					}
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, fmt.Sprintf("HTTP %d downloading %s", resp.StatusCode, f.Filename))
					return
				}
				out, err := os.Create(tmpFile)
				if err != nil {
					resp.Body.Close()
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				fileLen := resp.ContentLength
				if fileLen <= 0 {
					fileLen = f.ApproxMB * 1024 * 1024
				}
				startTime := time.Now()
				counter := &WriteCounter{
					ContentLen: uint64(totalApproxBytes),
					StartTime:  startTime,
					LastUpdate: startTime,
					OnProgress: func(percent int, speed float64, eta time.Duration) {
						overall := int((downloadedSoFar*100)/totalApproxBytes) + (percent*int(fileLen))/int(totalApproxBytes)
						if overall > 99 {
							overall = 99
						}
						downloadLock.Lock()
						downloadProgress[id] = overall
						downloadLock.Unlock()
						wailsRuntime.EventsEmit(s.ctx, "model-download-progress", id, overall, formatBytes(speed)+"/s", formatDuration(eta))
					},
				}
				_, err = io.Copy(out, io.TeeReader(resp.Body, counter))
				out.Close()
				resp.Body.Close()
				if err != nil {
					_ = os.Remove(tmpFile)
					if f.Optional {
						continue
					}
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				if err := os.Rename(tmpFile, destPath); err != nil {
					_ = os.Remove(tmpFile)
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				if !f.Optional {
					downloadedSoFar += fileLen
				}
			}
			wailsRuntime.EventsEmit(s.ctx, "model-download-complete", id)
			return
		}

		if IsParakeetActive(id) {
			dirName, files := ParakeetModelFiles(id)
			targetDir := filepath.Join(modelsDir, dirName)
			if err := os.MkdirAll(targetDir, 0755); err != nil {
				wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
				return
			}
			var totalApproxBytes int64
			for _, f := range files {
				totalApproxBytes += f.ApproxMB * 1024 * 1024
			}
			var downloadedSoFar int64
			for _, f := range files {
				destPath := filepath.Join(targetDir, f.Filename)
				if st, err := os.Stat(destPath); err == nil && st.Size() > 0 {
					downloadedSoFar += st.Size()
					continue
				}
				tmpFile := destPath + ".tmp"
				resp, err := http.Get(f.URL)
				if err != nil {
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				if resp.StatusCode != http.StatusOK {
					resp.Body.Close()
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, fmt.Sprintf("HTTP %d downloading %s", resp.StatusCode, f.Filename))
					return
				}
				out, err := os.Create(tmpFile)
				if err != nil {
					resp.Body.Close()
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				fileLen := resp.ContentLength
				if fileLen <= 0 {
					fileLen = f.ApproxMB * 1024 * 1024
				}
				startTime := time.Now()
				counter := &WriteCounter{
					ContentLen: uint64(totalApproxBytes),
					StartTime:  startTime,
					LastUpdate: startTime,
					OnProgress: func(percent int, speed float64, eta time.Duration) {
						// Compute overall percent across all files
						overall := int((downloadedSoFar*100)/totalApproxBytes) + (percent*int(fileLen))/int(totalApproxBytes)
						if overall > 99 {
							overall = 99
						}
						downloadLock.Lock()
						downloadProgress[id] = overall
						downloadLock.Unlock()
						wailsRuntime.EventsEmit(s.ctx, "model-download-progress", id, overall, formatBytes(speed)+"/s", formatDuration(eta))
					},
				}
				_, err = io.Copy(out, io.TeeReader(resp.Body, counter))
				out.Close()
				resp.Body.Close()
				if err != nil {
					_ = os.Remove(tmpFile)
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				if err := os.Rename(tmpFile, destPath); err != nil {
					_ = os.Remove(tmpFile)
					wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
					return
				}
				downloadedSoFar += fileLen
			}
			wailsRuntime.EventsEmit(s.ctx, "model-download-complete", id)
			return
		}

		if id == "indic-conformer-120m-int8" || id == "indic-conformer-120m-fp32" {
			tokenizerPath := filepath.Join(modelsDir, "tokenizer.model")
			if _, err := os.Stat(tokenizerPath); err != nil {
				fmt.Println("Downloading tokenizer.model...")
				tokenizerURL := "https://huggingface.co/KarthikSambhuR/indicconformer_stt_ml_hybrid_rnnt_large/resolve/main/tokenizer.model?download=true"
				respTok, errTok := http.Get(tokenizerURL)
				if errTok == nil && respTok.StatusCode == http.StatusOK {
					tokTmp := tokenizerPath + ".tmp"
					outTok, errCreate := os.Create(tokTmp)
					if errCreate == nil {
						_, errCopy := io.Copy(outTok, respTok.Body)
						outTok.Close()
						respTok.Body.Close()
						if errCopy == nil {
							_ = os.Rename(tokTmp, tokenizerPath)
							fmt.Println("Successfully downloaded tokenizer.model")
						} else {
							_ = os.Remove(tokTmp)
						}
					} else {
						respTok.Body.Close()
					}
				} else if errTok == nil {
					respTok.Body.Close()
				}
			}
		}

		tmpPath := filepath.Join(modelsDir, targetModel.Filename+".tmp")
		finalPath := filepath.Join(modelsDir, targetModel.Filename)

		resp, err := http.Get(targetModel.URL)
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, fmt.Sprintf("HTTP %d", resp.StatusCode))
			return
		}

		out, err := os.Create(tmpPath)
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
			return
		}
		defer func() {
			out.Close()
			_ = os.Remove(tmpPath)
		}()

		startTime := time.Now()
		counter := &WriteCounter{
			ContentLen: uint64(resp.ContentLength),
			StartTime:  startTime,
			LastUpdate: startTime,
			OnProgress: func(percent int, speed float64, eta time.Duration) {
				downloadLock.Lock()
				downloadProgress[id] = percent
				downloadLock.Unlock()

				speedStr := formatBytes(speed) + "/s"
				etaStr := formatDuration(eta)
				wailsRuntime.EventsEmit(s.ctx, "model-download-progress", id, percent, speedStr, etaStr)
			},
		}

		_, err = io.Copy(out, io.TeeReader(resp.Body, counter))
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
			return
		}

		out.Close()

		err = os.Rename(tmpPath, finalPath)
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, err.Error())
			return
		}

		if strings.HasSuffix(targetModel.Filename, ".zip") {
			err = unzip(finalPath, modelsDir)
			_ = os.Remove(finalPath) // clean up zip
			if err != nil {
				wailsRuntime.EventsEmit(s.ctx, "model-download-error", id, "Failed to unzip: "+err.Error())
				return
			}
		}

		wailsRuntime.EventsEmit(s.ctx, "model-download-done", id)
	}()
}

func (s *SettingsApp) SetActiveModel(id string) error {
	var targetModel *WhisperModelInfo
	for i := range AvailableModels {
		if AvailableModels[i].ID == id {
			targetModel = &AvailableModels[i]
			break
		}
	}
	if targetModel == nil {
		return fmt.Errorf("unknown model ID: %s", id)
	}
	if targetModel.IsDisabled {
		return fmt.Errorf("%s", targetModel.DisabledReason)
	}
	// For the conformer model (.zip), verify the extracted folder exists.
	// For all other models, ensure the binary file is in the data folder.
	if err := s.ensureModelInDataFolder(targetModel.Filename); err != nil {
		return err
	}

	cfg := loadConfig()
	if IsPunctModelID(targetModel.ID) {
		cfg.PunctModelEnabled = !cfg.PunctModelEnabled
		return saveConfig(cfg)
	}
	isConformerActive := targetModel.Filename == "indicconformer.int8.onnx" || targetModel.Filename == "indicconformer.fp32.onnx"
	isGemmaAudioActive := targetModel.ID == "gemma4-e2b-audio"
	if targetModel.ModelType == "llm" {
		isConfigConformerActive := cfg.ActiveModel == "indicconformer.int8.onnx" || cfg.ActiveModel == "indicconformer.fp32.onnx"
		isConfigGemmaAudioActive := cfg.ActiveModel == "gemma-4-e2b-mmproj-BF16.gguf" || cfg.ActiveModel == "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
		if isConfigConformerActive && targetModel.ID != "gemma4-e2b" && targetModel.ID != "sarvam-1-3b" {
			return fmt.Errorf("Only Gemma and Sarvam are selectable with the Malayalam Conformer model")
		}
		if isConfigGemmaAudioActive && targetModel.ID != "gemma4-e2b" {
			return fmt.Errorf("Only Gemma is selectable with the Gemma Direct Audio STT model")
		}
		cfg.LLMActiveModel = targetModel.Filename
	} else if isConformerActive {
		cfg.ActiveModel = targetModel.Filename
		// Automatically switch active LLM to Gemma
		cfg.LLMActiveModel = "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
	} else if isGemmaAudioActive {
		if err := s.ensureModelInDataFolder("gemma-4-E2B-it-UD-Q4_K_XL.gguf"); err != nil {
			return fmt.Errorf("please also download Gemma 4 E2B (Refinement) first — Direct Audio STT requires both the Gemma 4 E2B GGUF model and the mmproj file")
		}
		cfg.ActiveModel = targetModel.Filename
		// Automatically switch active LLM to Gemma
		cfg.LLMActiveModel = "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
	} else {
		cfg.ActiveModel = targetModel.Filename
	}
	return saveConfig(cfg)
}

func (s *SettingsApp) DeleteModel(filename string) error {
	var targetModel *WhisperModelInfo
	for i := range AvailableModels {
		if AvailableModels[i].Filename == filename {
			targetModel = &AvailableModels[i]
			break
		}
	}
	if targetModel == nil {
		return fmt.Errorf("model info not found")
	}

	modelsDir := s.getModelsDir()

	downloadedList := []string{}
	for _, m := range AvailableModels {
		if m.ModelType != targetModel.ModelType {
			continue
		}
		if m.ID == "indic-conformer-ml" {
			downloadedFolder := filepath.Join(modelsDir, "indic-conformer-600m-multilingual")
			if _, err := os.Stat(downloadedFolder); err == nil {
				downloadedList = append(downloadedList, downloadedFolder)
			}
		} else {
			pathInCustom := filepath.Join(modelsDir, m.Filename)
			pathInLocal := filepath.Join("models", m.Filename)

			if _, err := os.Stat(pathInCustom); err == nil {
				downloadedList = append(downloadedList, pathInCustom)
			} else if _, err := os.Stat(pathInLocal); err == nil {
				downloadedList = append(downloadedList, pathInLocal)
			}
		}
	}

	if len(downloadedList) <= 1 {
		return fmt.Errorf("cannot delete the only %s model left on disk; download another model first", targetModel.ModelType)
	}

	var pathToDelete string

	pathInCustom := filepath.Join(modelsDir, filename)
	pathInLocal := filepath.Join("models", filename)

	if _, err := os.Stat(pathInCustom); err == nil {
		pathToDelete = pathInCustom
	} else if _, err := os.Stat(pathInLocal); err == nil {
		pathToDelete = pathInLocal
	} else {
		return fmt.Errorf("model file not found on disk")
	}

	var err error
	if IsTinyASRActive(filename) {
		FreeTinyASRSessions()
		err = os.RemoveAll(pathToDelete)
	} else if IsPunctModelID(filename) {
		FreePunctModelSession()
		err = os.RemoveAll(pathToDelete)
	} else if IsParakeetActive(filename) || IsIndicTranscribeActive(filename) {
		err = os.RemoveAll(pathToDelete)
	} else {
		err = os.Remove(pathToDelete)
	}
	if err != nil {
		return err
	}

	if filename == "indicconformer.int8.onnx" || filename == "indicconformer.fp32.onnx" {
		otherFilename := "indicconformer.fp32.onnx"
		if filename == "indicconformer.fp32.onnx" {
			otherFilename = "indicconformer.int8.onnx"
		}
		pOtherC := filepath.Join(modelsDir, otherFilename)
		pOtherL := filepath.Join("models", otherFilename)
		_, errOtherC := os.Stat(pOtherC)
		_, errOtherL := os.Stat(pOtherL)
		if errOtherC != nil && errOtherL != nil {
			_ = os.Remove(filepath.Join(modelsDir, "tokenizer.model"))
			_ = os.Remove(filepath.Join("models", "tokenizer.model"))
		}
	}

	cfg := loadConfig()
	if targetModel.ModelType == "llm" {
		if cfg.LLMActiveModel == filename {
			for _, m := range AvailableModels {
				if m.ModelType != "llm" || m.Filename == filename {
					continue
				}
				pC := filepath.Join(modelsDir, m.Filename)
				pL := filepath.Join("models", m.Filename)
				if _, err := os.Stat(pC); err == nil {
					cfg.LLMActiveModel = m.Filename
					break
				} else if _, err := os.Stat(pL); err == nil {
					cfg.LLMActiveModel = m.Filename
					break
				}
			}
			_ = saveConfig(cfg)
		}
	} else {
		if cfg.ActiveModel == filename {
			for _, m := range AvailableModels {
				if m.ModelType == "llm" || m.Filename == filename {
					continue
				}
				pC := filepath.Join(modelsDir, m.Filename)
				pL := filepath.Join("models", m.Filename)
				if _, err := os.Stat(pC); err == nil {
					cfg.ActiveModel = m.Filename
					break
				} else if _, err := os.Stat(pL); err == nil {
					cfg.ActiveModel = m.Filename
					break
				}
			}
			_ = saveConfig(cfg)
		}
	}

	return nil
}

func (s *SettingsApp) IsSetupCompleted() bool {
	return GetProfileValue("setup_completed") == "true"
}

func (s *SettingsApp) GetProfileName() string {
	return GetProfileValue("username")
}

func (s *SettingsApp) SetProfileName(name string) {
	_ = SetProfileValue("username", name)
	_ = SetProfileValue("setup_completed", "true")

	// Start the main dictation process (pill overlay) in the background
	selfPath, err := os.Executable()
	if err == nil {
		_ = exec.Command(selfPath, "--pill-only").Start()
	}
}

func (s *SettingsApp) DownloadEssentialAssets() {
	go func() {
		cfg := loadConfig()
		dataDir := getBaseAppDir()
		if cfg.DataFolder != "" && cfg.DataFolder != "Default" {
			dataDir = cfg.DataFolder
		}

		modelsDir := filepath.Join(dataDir, "models")
		_ = os.MkdirAll(modelsDir, 0755)

		// Download Cactus Whistle Model (Urbanist font is already bundled in frontend/public/fonts)
		wailsRuntime.EventsEmit(s.ctx, "setup-progress", 5, "Downloading default Cactus Whistle model (17 MB)...")

		var defaultModel *WhisperModelInfo
		for i := range AvailableModels {
			if AvailableModels[i].ID == "cactus-whistle" {
				defaultModel = &AvailableModels[i]
				break
			}
		}
		if defaultModel == nil {
			wailsRuntime.EventsEmit(s.ctx, "setup-error", "Model info not found")
			return
		}

		tmpModelPath := filepath.Join(modelsDir, defaultModel.Filename+".tmp")
		finalModelPath := filepath.Join(modelsDir, defaultModel.Filename)

		resp, err := http.Get(defaultModel.URL)
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "setup-error", fmt.Sprintf("Failed to download model: %v", err))
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			wailsRuntime.EventsEmit(s.ctx, "setup-error", fmt.Sprintf("Failed to download model: HTTP %d", resp.StatusCode))
			return
		}

		out, err := os.Create(tmpModelPath)
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "setup-error", fmt.Sprintf("Failed to create file: %v", err))
			return
		}
		defer func() {
			out.Close()
			_ = os.Remove(tmpModelPath)
		}()

		startTime := time.Now()
		counter := &WriteCounter{
			ContentLen: uint64(resp.ContentLength),
			StartTime:  startTime,
			LastUpdate: startTime,
			OnProgress: func(percent int, speed float64, eta time.Duration) {
				speedStr := formatBytes(speed) + "/s"
				etaStr := formatDuration(eta)
				wailsRuntime.EventsEmit(s.ctx, "setup-progress", percent, fmt.Sprintf("Downloading Cactus Whistle model... %d%% (%s, ETA: %s)", percent, speedStr, etaStr))
			},
		}

		_, err = io.Copy(out, io.TeeReader(resp.Body, counter))
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "setup-error", fmt.Sprintf("Download stream interrupted: %v", err))
			return
		}
		out.Close()

		err = os.Rename(tmpModelPath, finalModelPath)
		if err != nil {
			wailsRuntime.EventsEmit(s.ctx, "setup-error", fmt.Sprintf("Failed to finalize model file: %v", err))
			return
		}

		// Automatically set the downloaded Cactus Whistle model as the active model in the config
		cfg.ActiveModel = defaultModel.Filename
		_ = saveConfig(cfg)

		wailsRuntime.EventsEmit(s.ctx, "setup-progress", 100, "Downloads complete!")
		wailsRuntime.EventsEmit(s.ctx, "setup-done")
	}()
}

func (s *SettingsApp) AddDictionaryWord(word string) error {
	return AddDictionaryWord(word)
}

func (s *SettingsApp) DeleteDictionaryWord(word string) error {
	return DeleteDictionaryWord(word)
}

func (s *SettingsApp) GetDictionaryWords() []string {
	words, _ := GetDictionaryWords()
	if words == nil {
		return []string{}
	}
	return words
}

func (s *SettingsApp) SetLLMEnabled(enabled bool) {
	cfg := loadConfig()
	cfg.LLMEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetLLMRefinementMode(mode string) error {
	cfg := loadConfig()
	cfg.LLMRefinementMode = normalizeLLMRefinementMode(mode)
	return saveConfig(cfg)
}

func (s *SettingsApp) SetLLMTone(tone string) error {
	cfg := loadConfig()
	cfg.LLMTone = normalizeLLMTone(tone)
	return saveConfig(cfg)
}

func (s *SettingsApp) SetLLMContextSize(size int) error {
	cfg := loadConfig()
	cfg.LLMContextSize = normalizeLLMContextSize(size)
	return saveConfig(cfg)
}

func (s *SettingsApp) SetManglishEnabled(enabled bool) {
	cfg := loadConfig()
	cfg.ManglishEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetPhoneticDictEnabled(enabled bool) {
	cfg := loadConfig()
	cfg.PhoneticDictEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetAppContextEnabled(enabled bool) {
	cfg := loadConfig()
	cfg.AppContextEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetLivePreviewEnabled(enabled bool) {
	cfg := loadConfig()
	cfg.LivePreviewEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetGemmaAudioLanguage(language string) {
	cfg := loadConfig()
	if strings.TrimSpace(language) == "" {
		language = "auto"
	}
	cfg.GemmaAudioLanguage = language
	saveConfig(cfg)
}

func (s *SettingsApp) SetGemmaAudioManglish(enabled bool) {
	cfg := loadConfig()
	cfg.GemmaAudioManglish = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetIndicTranscribeMode(mode string) {
	cfg := loadConfig()
	switch mode {
	case "multilingual", "single", "code_mixed":
		cfg.IndicTranscribeMode = mode
	default:
		cfg.IndicTranscribeMode = "multilingual"
	}
	saveConfig(cfg)
}

func (s *SettingsApp) SetIndicTranscribeLanguage(language string) {
	cfg := loadConfig()
	if strings.TrimSpace(language) == "" {
		language = "hi"
	}
	cfg.IndicTranscribeLanguage = language
	saveConfig(cfg)
}

func (s *SettingsApp) SetTinyASRLanguage(language string) {
	cfg := loadConfig()
	norm := normalizeTinyASRLang(language)
	cfg.TinyASRLanguage = norm
	saveConfig(cfg)
	// Pre-download the selected language pack in the background if needed
	if norm != "auto" {
		modelDir := ResolveTinyASRModelDir(cfg)
		if IsTinyASRModelDownloaded(filepath.Join(getDataDir(cfg), "models")) {
			go func() {
				if _, err := EnsureTinyASRPackDownloaded(modelDir, norm); err != nil {
					fmt.Printf("[TinyASR] Background pack download for %s failed: %v\n", norm, err)
				}
			}()
		}
	}
}

// SetTinyASRSpokenLanguages updates the exact list of languages TinyASR is allowed to detect
// in Auto-Detect mode, preventing misdetection and unwanted pack downloads for unspoken languages.
func (s *SettingsApp) SetTinyASRSpokenLanguages(languages []string) []string {
	cfg := loadConfig()
	cfg.TinyASRSpokenLanguages = languages
	cleaned := effectiveTinyASRSpokenLanguages(cfg)
	cfg.TinyASRSpokenLanguages = cleaned
	cfg.TinyASRSpokenLanguagesConfigured = true
	// Keep TinyASRLanguage in "auto" so spoken-language routing governs detection
	cfg.TinyASRLanguage = "auto"
	// Sync Indic-Transcribe language & code-mixed mode cleanly from the unified spoken-language profile
	indicSupported := map[string]bool{
		"hi": true, "ml": true, "ta": true, "te": true, "kn": true, "bn": true,
		"mr": true, "gu": true, "pa": true, "or": true, "as": true, "ur": true,
	}
	hasEN := false
	firstIndic := ""
	for _, code := range cleaned {
		if code == "en" {
			hasEN = true
		} else if indicSupported[code] && firstIndic == "" {
			firstIndic = code
		}
	}
	if firstIndic != "" {
		cfg.IndicTranscribeLanguage = firstIndic
		if hasEN && cfg.IndicTranscribeMode == "" {
			cfg.IndicTranscribeMode = "mixed"
		}
	}
	saveConfig(cfg)

	// Pre-download all packs (plus core runtime files if missing) for EVERY selected spoken language
	modelDir := ResolveTinyASRModelDir(cfg)
	if IsTinyASRActive(cfg.ActiveModel) || IsTinyASRModelDownloaded(filepath.Join(getDataDir(cfg), "models")) {
		go func(langs []string) {
			// Ensure core runtime files (VAD, LID, TinyPar) exist if user selected TinyASR
			for _, f := range TinyASRFilesForLanguages(langs) {
				dest := filepath.Join(modelDir, f.Filename)
				if fileExists(dest) {
					continue
				}
				if strings.HasSuffix(f.Filename, ".tzf") {
					// Use EnsureTinyASRPackDownloaded so live progress events fire cleanly
					continue
				}
				if err := downloadGzippedFile(f.URL, dest, nil); err != nil {
					fmt.Printf("[TinyASR] Background core file download %s failed: %v\n", f.Filename, err)
				}
			}
			for _, lang := range langs {
				if _, err := EnsureTinyASRPackDownloaded(modelDir, lang); err != nil {
					fmt.Printf("[TinyASR] Background pack download for %s failed: %v\n", lang, err)
				}
			}
		}(append([]string(nil), cleaned...))
	}
	return cleaned
}

func (s *SettingsApp) SetBilingualRoutingEnabled(enabled bool) {
	cfg := loadConfig()
	cfg.BilingualRoutingEnabled = enabled
	saveConfig(cfg)
}

func (s *SettingsApp) SetBilingualWhisperModel(filename string) {
	cfg := loadConfig()
	cfg.BilingualWhisperModel = filename
	saveConfig(cfg)
}

func (s *SettingsApp) SetBilingualConformerModel(filename string) {
	cfg := loadConfig()
	cfg.BilingualConformerModel = filename
	saveConfig(cfg)
}

func (s *SettingsApp) SetManglishExamples(ex1, ex2, ex3, ex4, ex5 string) error {
	cfg := loadConfig()
	cfg.ManglishExample1 = ex1
	cfg.ManglishExample2 = ex2
	cfg.ManglishExample3 = ex3
	cfg.ManglishExample4 = ex4
	cfg.ManglishExample5 = ex5
	return saveConfig(cfg)
}

func (s *SettingsApp) AddTransliteration(malayalam, translit string) error {
	return AddTransliteration(malayalam, translit)
}

func (s *SettingsApp) DeleteTransliteration(malayalam string) error {
	return DeleteTransliteration(malayalam)
}

func (s *SettingsApp) GetTransliterations() ([]WordMapping, error) {
	return GetTransliterations()
}

func unzip(src string, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		fpath := filepath.Join(dest, f.Name)

		// Check for Zip Slip vulnerability
		if !strings.HasPrefix(fpath, filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("%s: illegal file path", fpath)
		}

		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(fpath, os.ModePerm)
			continue
		}

		if err = os.MkdirAll(filepath.Dir(fpath), os.ModePerm); err != nil {
			return err
		}

		outFile, err := os.OpenFile(fpath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return err
		}

		rc, err := f.Open()
		if err != nil {
			outFile.Close()
			return err
		}

		_, err = io.Copy(outFile, rc)

		outFile.Close()
		rc.Close()

		if err != nil {
			return err
		}
	}
	return nil
}

// ── Meeting Mode API ─────────────────────────────────────────────────────────

func (s *SettingsApp) StartMeeting(title string) (string, error) {
	return GetMeetingEngine().StartRecording(title)
}

func (s *SettingsApp) StopMeeting() (string, error) {
	return GetMeetingEngine().StopRecording()
}

func (s *SettingsApp) IsMeetingRecording() bool {
	return GetMeetingEngine().IsRecording()
}

func (s *SettingsApp) GetMeetingsList() ([]Meeting, error) {
	return GetMeetings()
}

func (s *SettingsApp) GetMeeting(id string) (*MeetingDetail, error) {
	return GetMeetingDetail(id)
}

func (s *SettingsApp) DeleteMeetingRecord(id string) error {
	return DeleteMeeting(id)
}

func (s *SettingsApp) RegenerateMeetingSummary(id string) (string, error) {
	detail, err := GetMeetingDetail(id)
	if err != nil {
		return "", err
	}
	if detail.Meeting.FullTranscript == "" {
		return "", fmt.Errorf("no dialogue transcript found for this meeting")
	}

	engine := GetMeetingEngine()
	if engine.ctx != nil {
		wailsRuntime.EventsEmit(engine.ctx, "meeting-summary-generating", id)
	}

	go func() {
		summary, shortSummary, err := generateMeetingSummary(id, detail.Meeting.FullTranscript)
		if err != nil {
			summary = fmt.Sprintf("Summary generation encountered an error: %v\n\nFull dialogue is saved in transcript.", err)
			shortSummary = ""
		}
		_ = UpdateMeetingSummary(id, summary, shortSummary, detail.Meeting.FullTranscript, detail.Meeting.DurationSeconds)
		if engine.ctx != nil {
			wailsRuntime.EventsEmit(engine.ctx, "meeting-summary-completed", map[string]interface{}{
				"id":               id,
				"meeting_id":       id,
				"summary":          summary,
				"summary_markdown": summary,
				"short_summary":    shortSummary,
			})
		}
	}()

	return "Generating summary in background...", nil
}

type DetectedBrowser struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Installed bool   `json:"installed"`
	URL       string `json:"url"`
}

func (s *SettingsApp) GetInstalledBrowsers() []DetectedBrowser {
	var browsers []DetectedBrowser

	localAppData := os.Getenv("LOCALAPPDATA")
	progFiles := os.Getenv("ProgramFiles")
	progFilesX86 := os.Getenv("ProgramFiles(x86)")

	candidates := []struct {
		id    string
		name  string
		paths []string
		url   string
	}{
		{
			id:   "chrome",
			name: "Google Chrome",
			paths: []string{
				filepath.Join(progFiles, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(progFilesX86, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(localAppData, "Google", "Chrome", "Application", "chrome.exe"),
			},
			url: "chrome://extensions",
		},
		{
			id:   "edge",
			name: "Microsoft Edge",
			paths: []string{
				filepath.Join(progFilesX86, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(progFiles, "Microsoft", "Edge", "Application", "msedge.exe"),
			},
			url: "edge://extensions",
		},
		{
			id:   "brave",
			name: "Brave Browser",
			paths: []string{
				filepath.Join(progFiles, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
			},
			url: "brave://extensions",
		},
		{
			id:   "opera",
			name: "Opera",
			paths: []string{
				filepath.Join(localAppData, "Programs", "Opera", "launcher.exe"),
				filepath.Join(progFiles, "Opera", "launcher.exe"),
			},
			url: "opera://extensions",
		},
		{
			id:   "vivaldi",
			name: "Vivaldi",
			paths: []string{
				filepath.Join(localAppData, "Vivaldi", "Application", "vivaldi.exe"),
				filepath.Join(progFiles, "Vivaldi", "Application", "vivaldi.exe"),
			},
			url: "vivaldi://extensions",
		},
	}

	for _, c := range candidates {
		foundPath := ""
		for _, p := range c.paths {
			if _, err := os.Stat(p); err == nil {
				foundPath = p
				break
			}
		}
		if foundPath != "" {
			browsers = append(browsers, DetectedBrowser{
				ID:        c.id,
				Name:      c.name,
				Path:      foundPath,
				Installed: true,
				URL:       c.url,
			})
		}
	}

	return browsers
}

func (s *SettingsApp) GetExtensionPath() string {
	candidates := []string{
		"extension",
		filepath.Join(".", "extension"),
		filepath.Join(getBaseAppDir(), "extension"),
		filepath.Join(filepath.Dir(getBaseAppDir()), "extension"),
	}

	// Add search from current working directory
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "extension"))
		// Check parent dirs
		dir := cwd
		for i := 0; i < 4; i++ {
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			candidates = append(candidates, filepath.Join(parent, "extension"))
			dir = parent
		}
	}

	// Add search from executable directory
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates, filepath.Join(exeDir, "extension"))
		dir := exeDir
		for i := 0; i < 4; i++ {
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			candidates = append(candidates, filepath.Join(parent, "extension"))
			dir = parent
		}
	}

	for _, c := range candidates {
		if abs, err := filepath.Abs(c); err == nil {
			if info, err := os.Stat(abs); err == nil && info.IsDir() {
				// Verify manifest.json exists inside
				if _, err := os.Stat(filepath.Join(abs, "manifest.json")); err == nil {
					return abs
				}
			}
		}
	}

	abs, _ := filepath.Abs("extension")
	return abs
}

func (s *SettingsApp) OpenBrowserExtensionPage(browserPath string, extensionsURL string) error {
	extDir := s.GetExtensionPath()

	// 1. Copy extension path to Windows clipboard so the user can easily paste it into the folder dialog
	_ = clipboard.WriteAll(extDir)

	// 2. Open browser and navigate to its extensions page via SendKeys
	go func() {
		targetURL := extensionsURL
		if targetURL == "" {
			targetURL = "chrome://extensions"
		}
		var psCmd string
		if browserPath != "" {
			psCmd = fmt.Sprintf(`Start-Process -FilePath '%s'; Start-Sleep -Milliseconds 600; $wshell = New-Object -ComObject wscript.shell; $wshell.SendKeys('^l'); Start-Sleep -Milliseconds 120; $wshell.SendKeys('%s{ENTER}')`, browserPath, targetURL)
		} else {
			psCmd = fmt.Sprintf(`Start-Process chrome; Start-Sleep -Milliseconds 600; $wshell = New-Object -ComObject wscript.shell; $wshell.SendKeys('^l'); Start-Sleep -Milliseconds 120; $wshell.SendKeys('%s{ENTER}')`, targetURL)
		}
		_ = exec.Command("powershell", "-NoProfile", "-Command", psCmd).Start()
	}()

	return nil
}

func (s *SettingsApp) IsExtensionConnected() bool {
	globalExtensionServer.mutex.Lock()
	defer globalExtensionServer.mutex.Unlock()
	return globalExtensionServer.activeClient != nil
}

// GetExtensionParticipants allows newly opened settings windows to recover the roster.
func (s *SettingsApp) GetExtensionParticipants() []string {
	globalExtensionServer.mutex.Lock()
	defer globalExtensionServer.mutex.Unlock()
	return append([]string{}, globalExtensionServer.knownParticipants...)
}
