package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

/*
#cgo CFLAGS: -I./lib
#cgo LDFLAGS: -L./lib/dll -lwhisper -lggml -lggml-base -lggml-cpu -lggml-vulkan -lstdc++ -lgomp -lpthread -lm
#include "whisper.h"
#include <stdlib.h>
*/
import "C"

var (
	meetingWhisperCtx   *C.struct_whisper_context
	meetingWhisperMutex sync.Mutex
	meetingLoadedModel  string
	meetingLoadedEngine string
	meetingLoadedGPU    string
)

func getMeetingWhisperContext(cfg Config, modelName string) *C.struct_whisper_context {
	meetingWhisperMutex.Lock()
	defer meetingWhisperMutex.Unlock()

	engine := cfg.ProcessingEngine
	if engine != "vulkan" {
		engine = "cpu"
	}

	if meetingWhisperCtx != nil && meetingLoadedModel == modelName && meetingLoadedEngine == engine && meetingLoadedGPU == cfg.SelectedGPU {
		return meetingWhisperCtx
	}

	if meetingWhisperCtx != nil {
		C.whisper_free(meetingWhisperCtx)
		meetingWhisperCtx = nil
		meetingLoadedModel = ""
		meetingLoadedEngine = ""
		meetingLoadedGPU = ""
	}

	dataDir := getDataDir(cfg)
	modelsDir := filepath.Join(dataDir, "models")
	targetPath := filepath.Join(modelsDir, modelName)

	if _, err := os.Stat(targetPath); err != nil {
		// Fall back to any downloaded .bin model
		entries, _ := os.ReadDir(modelsDir)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".bin") {
				targetPath = filepath.Join(modelsDir, e.Name())
				modelName = e.Name()
				break
			}
		}
	}

	if _, err := os.Stat(targetPath); err != nil {
		fmt.Printf("[Meeting STT] No whisper model found at %s or in %s\n", targetPath, modelsDir)
		return nil
	}

	modelPathC := C.CString(targetPath)
	defer C.free(unsafe.Pointer(modelPathC))

	params := C.whisper_context_default_params()
	params.use_gpu = C.bool(engine == "vulkan")
	params.flash_attn = C.bool(true)
	gpuIndex := configureProcessVulkanDevice(engine, cfg.SelectedGPU)
	params.gpu_device = C.int(gpuIndex)

	ctx := C.whisper_init_from_file_with_params(modelPathC, params)
	if ctx == nil {
		// If Vulkan failed, fallback to CPU
		if engine == "vulkan" {
			fmt.Printf("[Meeting STT] Vulkan init failed for %s, falling back to CPU...\n", targetPath)
			params.use_gpu = C.bool(false)
			params.gpu_device = 0
			ctx = C.whisper_init_from_file_with_params(modelPathC, params)
			engine = "cpu"
		}
	}

	if ctx == nil {
		fmt.Printf("[Meeting STT] Failed to initialize whisper context from %s\n", targetPath)
		return nil
	}

	meetingWhisperCtx = ctx
	meetingLoadedModel = modelName
	meetingLoadedEngine = engine
	meetingLoadedGPU = cfg.SelectedGPU
	fmt.Printf("[Meeting STT] Successfully loaded Whisper model: %s (engine: %s, GPU: %s)\n", modelName, engine, cfg.SelectedGPU)
	return meetingWhisperCtx
}

// transcribeMeetingChunk transcribes an audio chunk using either Conformer or Whisper,
// adhering to the user's active model and bilingual routing configuration.
func transcribeMeetingChunk(samples []float32) (string, string) {
	if len(samples) == 0 {
		return "", "en"
	}

	cfg := loadConfig()
	whisperBuf := samples

	if cfg.InputBoostEnabled && cfg.InputBoostGain > 1.0 {
		boosted := make([]float32, len(samples))
		for i, s := range samples {
			s *= cfg.InputBoostGain
			if s > 1.0 {
				s = 1.0
			} else if s < -1.0 {
				s = -1.0
			}
			boosted[i] = s
		}
		whisperBuf = boosted
	}

	meetingModel := cfg.MeetingModel
	if meetingModel == "" {
		meetingModel = cfg.ActiveModel
	}
	if meetingModel == "" {
		meetingModel = "ggml-tiny.en.bin"
	}
	meetingBilingual := cfg.MeetingBilingual

	if IsIndicTranscribeActive(meetingModel) && !meetingBilingual {
		indicDir := ResolveIndicTranscribeModelDir(cfg, meetingModel)
		if err := LoadIndicTranscribeSessions(indicDir, meetingModel); err == nil {
			text, err := TranscribeIndicTranscribe(whisperBuf, cfg)
			if err == nil && text != "" {
				lang := "multi"
				if cfg.IndicTranscribeMode == "single" && cfg.IndicTranscribeLanguage != "" {
					lang = cfg.IndicTranscribeLanguage
				} else if cfg.IndicTranscribeMode == "code_mixed" {
					lang = "mixed"
				}
				return cleanSoundTags(text), lang
			}
		}
	}

	if IsTinyASRActive(meetingModel) && !meetingBilingual {
		text, lang, err := TranscribeTinyASR(whisperBuf, cfg, nil)
		if err == nil && text != "" {
			if lang == "" {
				lang = "auto"
			}
			return cleanSoundTags(text), lang
		}
	}

	if IsNeedleWhistleActive(meetingModel) && !meetingBilingual {
		whistlePath := ResolveWhistleModelPath(cfg)
		if err := LoadNeedleWhistle(whistlePath); err == nil {
			text, err := TranscribeNeedleWhistle(whisperBuf, "")
			if err == nil && text != "" {
				return cleanSoundTags(text), "en"
			}
		}
	}
	useConformer := false
	detectedLang := "en"

	if meetingBilingual {
		detectedLang = detectMeetingChunkLanguage(whisperBuf, cfg)
		useConformer = (detectedLang == "ml")
	} else if strings.Contains(meetingModel, "indicconformer") {
		useConformer = true
		detectedLang = "ml"
	} else if whisperLanguageCode(meetingModel) == "ml" {
		detectedLang = "ml"
		useConformer = false
	} else if strings.HasSuffix(meetingModel, ".en.bin") {
		detectedLang = "en"
		useConformer = false
	} else {
		// Multilingual Whisper model (e.g. ggml-base.bin, ggml-small.bin, etc.)
		detectedLang = "auto"
		useConformer = false
	}

	if useConformer {
		conformerCfg := cfg
		conformerCfg.BilingualRoutingEnabled = false
		conformerCfg.ActiveModel = meetingModel
		if meetingBilingual {
			conformerCfg.ActiveModel = cfg.BilingualConformerModel
		}
		if !strings.Contains(conformerCfg.ActiveModel, "indicconformer") {
			conformerCfg.ActiveModel = "indicconformer.int8.onnx"
		}
		text, err := transcribeIndicConformerWithConfig(whisperBuf, conformerCfg)
		if err == nil && text != "" {
			return cleanSoundTags(text), "ml"
		}
	}

	// Transcribe using meeting-specific Whisper model
	text := transcribeWithWhisper(whisperBuf, detectedLang)
	return cleanSoundTags(text), detectedLang
}

func detectMeetingChunkLanguage(samples []float32, cfg Config) string {
	targetModel := cfg.BilingualWhisperModel
	if targetModel == "" {
		targetModel = "ggml-base.bin"
	}
	// English-only Whisper cannot detect Malayalam, even when bilingual is enabled.
	if !strings.HasSuffix(targetModel, ".bin") || strings.HasSuffix(targetModel, ".en.bin") {
		targetModel = ""
		entries, _ := os.ReadDir(filepath.Join(getDataDir(cfg), "models"))
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".bin") && !strings.HasSuffix(entry.Name(), ".en.bin") {
				targetModel = entry.Name()
				break
			}
		}
		if targetModel == "" {
			fmt.Println("[Meeting STT] Bilingual detection requires a downloaded multilingual Whisper model")
			return "en"
		}
	}
	ctx := getMeetingWhisperContext(cfg, targetModel)
	if ctx == nil {
		return "en"
	}

	meetingWhisperMutex.Lock()
	defer meetingWhisperMutex.Unlock()

	if code := C.whisper_pcm_to_mel(ctx, (*C.float)(unsafe.Pointer(&samples[0])), C.int(len(samples)), C.int(4)); code == 0 {
		langID := C.whisper_lang_auto_detect(ctx, 0, C.int(4), nil)
		if langID >= 0 {
			lang := C.GoString(C.whisper_lang_str(langID))
			if lang == "ml" {
				return "ml"
			}
		}
	}
	return "en"
}

func transcribeWithWhisper(samples []float32, lang string) string {
	cfg := loadConfig()
	modelName := cfg.MeetingModel
	if modelName == "" {
		modelName = cfg.ActiveModel
	}
	if cfg.MeetingBilingual && cfg.BilingualWhisperModel != "" {
		modelName = cfg.BilingualWhisperModel
	}
	return transcribeWhisperWithModel(cfg, modelName, samples, lang)
}

func transcribeWhisperWithModel(cfg Config, modelName string, samples []float32, lang string) string {
	if modelName == "" {
		modelName = "ggml-tiny.en.bin"
	}
	if len(samples) == 0 {
		return ""
	}

	ctx := getMeetingWhisperContext(cfg, modelName)
	if ctx == nil {
		fmt.Println("[Whisper STT] getMeetingWhisperContext returned nil")
		return ""
	}

	meetingWhisperMutex.Lock()
	defer meetingWhisperMutex.Unlock()

	wParams := C.whisper_full_default_params(C.WHISPER_SAMPLING_BEAM_SEARCH)
	wParams.beam_search.beam_size = C.int(3)
	wParams.temperature = C.float(0.0)
	wParams.temperature_inc = C.float(0.2)
	wParams.entropy_thold = C.float(2.4)
	wParams.logprob_thold = C.float(-1.0)
	wParams.n_threads = C.int(optimalInferenceThreads())
	wParams.translate = C.bool(false)
	wParams.no_timestamps = C.bool(false)
	wParams.no_context = C.bool(true)
	wParams.single_segment = C.bool(false)
	wParams.suppress_blank = C.bool(true)
	wParams.suppress_nst = C.bool(true)
	wParams.no_speech_thold = C.float(0.7)
	if len(samples) < 20*16000 {
		ctxFrames := (len(samples)*1500)/(30*16000) + 256
		ctxFrames = ((ctxFrames + 63) / 64) * 64
		if ctxFrames < 512 {
			ctxFrames = 512
		}
		if ctxFrames < 1280 {
			wParams.audio_ctx = C.int(ctxFrames)
		}
	}

	langC := C.CString(lang)
	defer C.free(unsafe.Pointer(langC))
	if strings.HasSuffix(modelName, ".en.bin") {
		wParams.language = nil
	} else {
		wParams.language = langC
	}

	if code := C.whisper_full(ctx, wParams, (*C.float)(unsafe.Pointer(&samples[0])), C.int(len(samples))); code != 0 {
		fmt.Printf("[Meeting STT] whisper_full failed with code: %d\n", int(code))
		return ""
	}

	numSegments := int(C.whisper_full_n_segments(ctx))
	var result strings.Builder
	for i := 0; i < numSegments; i++ {
		result.WriteString(C.GoString(C.whisper_full_get_segment_text(ctx, C.int(i))))
		result.WriteString(" ")
	}

	trimmed := strings.TrimSpace(result.String())
	fmt.Printf("[Meeting STT] Transcribed chunk (%d samples, lang=%s): '%s'\n", len(samples), lang, trimmed)
	return trimmed
}
