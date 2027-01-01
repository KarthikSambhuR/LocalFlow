package main

import (
	"strings"
	"testing"
)

func TestDetectPromptScenarioAllCases(t *testing.T) {
	tinyCfg := Config{
		ActiveModel:            "tinyasr",
		TinyASRLanguage:        "auto",
		TinyASRSpokenLanguages: []string{"en", "ml"},
		LLMRefinementMode:      "medium",
		LLMTone:                "auto",
	}

	// S1: Pure English
	if got := detectPromptScenario("Please deploy the new release to production.", tinyCfg, false); got != scenarioPureEnglish {
		t.Errorf("pure English = %v, want scenarioPureEnglish", got)
	}

	// S2: Pure Malayalam (works for TinyASR, not just Conformer!)
	if got := detectPromptScenario("ഞാൻ നാളെ വീട്ടിൽ പോകാം.", tinyCfg, false); got != scenarioPureMalayalam {
		t.Errorf("pure Malayalam = %v, want scenarioPureMalayalam", got)
	}

	// S3: Dual-Script Code-Mixed Malayalam + English
	if got := detectPromptScenario("ഞാൻ ഇന്നലെ database migration complete ചെയ്തു.", tinyCfg, false); got != scenarioCodeMixMLEN {
		t.Errorf("code-mixed ML+EN = %v, want scenarioCodeMixMLEN", got)
	}

	// S4: Multi-Script (EN + ML + HI)
	multiCfg := tinyCfg
	multiCfg.TinyASRSpokenLanguages = []string{"en", "ml", "hi"}
	if got := detectPromptScenario("Okay ഞാൻ ഇപ്പോൾ बोल रहा हूँ.", multiCfg, false); got != scenarioMultiScript {
		t.Errorf("multi-script EN+ML+HI = %v, want scenarioMultiScript", got)
	}

	// S5: Manglish Conversion (raw Malayalam with ManglishEnabled=true on TinyASR)
	manglishCfg := tinyCfg
	manglishCfg.ManglishEnabled = true
	if got := detectPromptScenario("ഞാൻ ഇന്നലെ database migration ചെയ്തു.", manglishCfg, false); got != scenarioConvertToManglish {
		t.Errorf("Manglish convert = %v, want scenarioConvertToManglish", got)
	}

	// S6: Manglish Polish (already Latin Manglish with ManglishEnabled=true)
	if got := detectPromptScenario("Njan innale database migration complete cheythu.", manglishCfg, false); got != scenarioPolishManglish {
		t.Errorf("Manglish polish = %v, want scenarioPolishManglish", got)
	}
}

func TestScenarioPromptsIncludeConfiguredLanguagesAndStrictRules(t *testing.T) {
	cfg := Config{
		ActiveModel:            "tinyasr",
		TinyASRLanguage:        "auto",
		TinyASRSpokenLanguages: []string{"en", "ml"},
		LLMRefinementMode:      "medium",
		LLMTone:                "auto",
		ManglishExample1:       "Hello, sukhamano enth cheyyunnu?",
		ManglishExample2:       "Enikk nale varan pattilla.",
		ManglishExample4:       "Njan aa karyam paranju, pakshe manasilayilla.",
	}

	// Code-mixed ML+EN prompt must mention configured languages and forbid translating/trimming
	mixPrompt := dictationPrompt(cfg, false, nil, "ഞാൻ ഇന്നലെ database migration complete ചെയ്തു.")
	for _, want := range []string{"English, Malayalam", "NEVER translate Malayalam", "NEVER drop, trim", "CRITICAL CODE-MIXING RULES"} {
		if !strings.Contains(mixPrompt, want) {
			t.Errorf("code-mix prompt missing %q", want)
		}
	}

	// Multi-script EN+ML+HI prompt must dynamically name Devanagari and Malayalam
	hiCfg := cfg
	hiCfg.TinyASRSpokenLanguages = []string{"en", "ml", "hi"}
	multiPrompt := dictationPrompt(hiCfg, false, nil, "Okay ഞാൻ ഇപ്പോൾ हिंदी में बात कर रहा हूँ.")
	for _, want := range []string{"English, Malayalam, Hindi", "Devanagari (Hindi/Marathi)", "Malayalam", "NEVER translate"} {
		if !strings.Contains(multiPrompt, want) {
			t.Errorf("multi-script prompt missing %q", want)
		}
	}

	// Manglish polish prompt must protect Manglish words from being treated as English typos
	mCfg := cfg
	mCfg.ManglishEnabled = true
	polishPrompt := dictationPrompt(mCfg, false, nil, "Njan innale database migration complete cheythu.")
	for _, want := range []string{"CRITICAL MANGLISH POLISH RULES", "NEVER treat Manglish words as misspelled English"} {
		if !strings.Contains(polishPrompt, want) {
			t.Errorf("manglish polish prompt missing %q", want)
		}
	}

	// S1-Mini must be skipped on Malayalam/code-mixed/Manglish, allowed on pure English
	s1Cfg := cfg
	s1Cfg.LLMActiveModel = "s1-mini-q4_k_m.gguf"
	if shouldSkipS1Mini("Please ship this update today.", s1Cfg, false) {
		t.Errorf("S1-Mini should NOT be skipped for pure English")
	}
	if !shouldSkipS1Mini("ഞാൻ ഇന്നലെ database migration complete ചെയ്തു.", s1Cfg, false) {
		t.Errorf("S1-Mini MUST be skipped for code-mixed Malayalam+English")
	}

	// Faithful refinement guardrail: rejects Hindi->English translation, allows intentional Manglish conversion
	if faithfulRefinementWithOptions("मैं आज ऑफिस जा रहा हूँ।", "I am going to the office today.", nil, false) {
		t.Errorf("expected guardrail to reject Hindi->English translation")
	}
	if !faithfulRefinementWithOptions("ഞാൻ ഇന്നലെ database migration ചെയ്തു.", "Njan innale database migration cheythu.", nil, true) {
		t.Errorf("expected guardrail to allow intentional Manglish conversion when allowScriptChange=true")
	}
}
