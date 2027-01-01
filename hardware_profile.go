package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// HardwareProfile describes the user's detected PC hardware and LocalFlow's auto-recommended tier.
type HardwareProfile struct {
	CPUCores         int    `json:"cpu_cores"`
	RAMGB            int    `json:"ram_gb"`
	GPUName          string `json:"gpu_name"`
	IntegratedGPU    string `json:"integrated_gpu"`
	IsDiscreteGPU    bool   `json:"is_discrete_gpu"`
	Tier             string `json:"tier"`              // "high" | "balanced" | "light"
	RecommendedMode  string `json:"recommended_mode"`  // "quality" | "balanced" | "fast"
	RecommendedModel string `json:"recommended_model"` // canonical model filename/id
	Summary          string `json:"summary"`           // clean human-readable hardware badge
}

func classifyHardwareTier(cores, ramGB int, gpuName string, isDiscrete bool) (tier, mode string) {
	switch {
	case isDiscrete && ramGB >= 16:
		return "high", "quality"
	case ramGB >= 8 && cores >= 6:
		return "balanced", "balanced"
	default:
		return "light", "fast"
	}
}

// DetectHardwareProfile inspects CPU cores, physical RAM, and GPU devices in <20 ms
// to automatically recommend the best LocalFlow performance mode without user guesswork.
func DetectHardwareProfile(cfg Config) HardwareProfile {
	cores := runtime.NumCPU()
	ramGB := getTotalSystemRAMGB()
	gpus := GetGPUDevicesList()

	integratedGPU := findIntegratedGPU(gpus)
	gpuName := ""
	isDiscrete := false
	for _, g := range gpus {
		if !isIntegratedOrSoftwareGPU(g) {
			gpuName = g
			isDiscrete = true
			break
		}
	}
	if gpuName == "" && integratedGPU != "" {
		gpuName = integratedGPU
	} else if gpuName == "" && len(gpus) > 0 {
		gpuName = gpus[0]
	}

	tier, recMode := classifyHardwareTier(cores, ramGB, gpuName, isDiscrete)

	// Build concise human-readable hardware summary
	var parts []string
	if gpuName != "" {
		shortGPU := strings.TrimSpace(gpuName)
		shortGPU = strings.TrimPrefix(shortGPU, "NVIDIA GeForce ")
		shortGPU = strings.TrimPrefix(shortGPU, "AMD Radeon ")
		parts = append(parts, shortGPU)
	} else {
		parts = append(parts, fmt.Sprintf("%d-core CPU", cores))
	}
	parts = append(parts, fmt.Sprintf("%d GB RAM", ramGB))

	return HardwareProfile{
		CPUCores:         cores,
		RAMGB:            ramGB,
		GPUName:          gpuName,
		IntegratedGPU:    integratedGPU,
		IsDiscreteGPU:    isDiscrete,
		Tier:             tier,
		RecommendedMode:  recMode,
		RecommendedModel: "tinyasr",
		Summary:          strings.Join(parts, " · "),
	}
}

// GetHardwareProfile exposes auto-detected hardware specs and recommended mode to the UI.
func (s *SettingsApp) GetHardwareProfile() HardwareProfile {
	return DetectHardwareProfile(loadConfig())
}

// SetPerformanceMode applies one of the 3 simple consumer presets ("fast", "balanced", "quality"),
// automatically configuring acceleration and AI polish to match the user's hardware.
func (s *SettingsApp) SetPerformanceMode(mode string) Config {
	cfg := loadConfig()
	hw := DetectHardwareProfile(cfg)

	// Helper: prefer Gemma 4 E2B LLM when downloaded
	gemmaModel := "gemma-4-E2B-it-UD-Q4_K_XL.gguf"
	hasGemma := false
	if _, err := os.Stat(filepath.Join(getModelsDirectory(), gemmaModel)); err == nil {
		hasGemma = true
	}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "fast":
		cfg.PerformanceMode = "fast"
		cfg.LLMEnabled = false
		cfg.ProcessingEngine = "cpu"
		cfg.SelectedGPU = "Default"
		cfg.PhoneticDictEnabled = true
		cfg.AppContextEnabled = true
	case "quality":
		cfg.PerformanceMode = "quality"
		cfg.LLMEnabled = true
		if hasGemma {
			cfg.LLMActiveModel = gemmaModel
		}
		if cfg.LLMRefinementMode == "" || cfg.LLMRefinementMode == "minimal" || cfg.LLMRefinementMode == "low" {
			cfg.LLMRefinementMode = "medium"
		}
		if hw.IsDiscreteGPU {
			cfg.ProcessingEngine = "vulkan"
			cfg.SelectedGPU = "Default" // resolveVulkanGPUIndex prefers discrete GPU
		} else if hw.IntegratedGPU != "" {
			cfg.ProcessingEngine = "vulkan"
			cfg.SelectedGPU = hw.IntegratedGPU
		}
		cfg.PhoneticDictEnabled = true
		cfg.AppContextEnabled = true
	default: // "balanced" (Medium performance: run Gemma LLM on Integrated Graphics via Vulkan)
		cfg.PerformanceMode = "balanced"
		cfg.LLMEnabled = true
		if hasGemma {
			cfg.LLMActiveModel = gemmaModel
		}
		if cfg.LLMRefinementMode == "" || cfg.LLMRefinementMode == "minimal" || cfg.LLMRefinementMode == "low" {
			cfg.LLMRefinementMode = "medium"
		}
		cfg.PunctModelEnabled = true
		if hw.IntegratedGPU != "" {
			cfg.ProcessingEngine = "vulkan"
			cfg.SelectedGPU = hw.IntegratedGPU
		} else if hw.IsDiscreteGPU {
			cfg.ProcessingEngine = "vulkan"
			cfg.SelectedGPU = "Default"
		} else {
			cfg.ProcessingEngine = "cpu"
			cfg.SelectedGPU = "Default"
		}
		cfg.PhoneticDictEnabled = true
		cfg.AppContextEnabled = true
	}

	saveConfig(cfg)
	return cfg
}
