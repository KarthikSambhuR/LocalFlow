package main

import "testing"

func TestClassifyHardwareTier(t *testing.T) {
	tests := []struct {
		name       string
		cores      int
		ramGB      int
		gpu        string
		isDiscrete bool
		wantTier   string
		wantMode   string
	}{
		{"high_discrete_16gb", 8, 16, "NVIDIA GeForce RTX 4060", true, "high", "quality"},
		{"high_discrete_32gb", 16, 32, "AMD Radeon RX 7800 XT", true, "high", "quality"},
		{"balanced_integrated_16gb", 8, 16, "Intel Iris Xe Graphics", false, "balanced", "balanced"},
		{"balanced_discrete_8gb", 6, 8, "NVIDIA GeForce GTX 1650", true, "balanced", "balanced"},
		{"light_low_ram", 8, 4, "Intel UHD Graphics", false, "light", "fast"},
		{"light_low_cores", 4, 8, "Intel UHD Graphics", false, "light", "fast"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotTier, gotMode := classifyHardwareTier(tc.cores, tc.ramGB, tc.gpu, tc.isDiscrete)
			if gotTier != tc.wantTier || gotMode != tc.wantMode {
				t.Errorf("classifyHardwareTier(%d, %d, %q, %v) = (%q, %q), want (%q, %q)",
					tc.cores, tc.ramGB, tc.gpu, tc.isDiscrete, gotTier, gotMode, tc.wantTier, tc.wantMode)
			}
		})
	}
}

func TestDetectHardwareProfileValid(t *testing.T) {
	p := DetectHardwareProfile(Config{})
	if p.CPUCores <= 0 {
		t.Errorf("expected positive CPUCores, got %d", p.CPUCores)
	}
	if p.RAMGB <= 0 {
		t.Errorf("expected positive RAMGB, got %d", p.RAMGB)
	}
	if p.Tier != "high" && p.Tier != "balanced" && p.Tier != "light" {
		t.Errorf("unexpected tier %q", p.Tier)
	}
	if p.RecommendedMode != "quality" && p.RecommendedMode != "balanced" && p.RecommendedMode != "fast" {
		t.Errorf("unexpected recommended mode %q", p.RecommendedMode)
	}
	if p.Summary == "" {
		t.Errorf("expected non-empty hardware summary")
	}
}

func TestIntegratedGPUAndMediumDefault(t *testing.T) {
	if got := normalizeLLMRefinementMode(""); got != "medium" {
		t.Errorf("expected default refinement mode 'medium', got %q", got)
	}
	gpus := []string{"NVIDIA GeForce RTX 4050 Laptop GPU", "Intel(R) Iris(R) Xe Graphics", "Microsoft Basic Render Driver"}
	if got := findIntegratedGPU(gpus); got != "Intel(R) Iris(R) Xe Graphics" {
		t.Errorf("expected Intel Iris Xe iGPU, got %q", got)
	}
	softOnly := []string{"Microsoft Basic Render Driver"}
	if got := findIntegratedGPU(softOnly); got != "" {
		t.Errorf("expected empty iGPU for software-only list, got %q", got)
	}
}
