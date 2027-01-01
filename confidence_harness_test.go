package main

import (
	"math"
	"strings"
	"testing"
)

func TestConfidenceProfileAndLLMHint(t *testing.T) {
	words := []TimedWord{
		{Text: "Please", Start: 0.0, End: 0.3, Confidence: 0.96},
		{Text: "check", Start: 0.3, End: 0.6, Confidence: 0.94},
		{Text: "nities", Start: 0.6, End: 1.0, Confidence: 0.31},
		{Text: "revenue.", Start: 1.0, End: 1.5, Confidence: 0.93},
	}
	cp := BuildConfidenceProfile(words)
	if !cp.HasConfidence || cp.WordCount != 4 || cp.LowConfCount != 1 {
		t.Fatalf("unexpected profile: %+v", cp)
	}
	if cp.NeedsSecondPassRescue(1.5) {
		t.Errorf("clear utterance with only 1/4 low-conf word should not trigger rescue")
	}

	hint := cp.BuildLLMConfidenceHint("Please check nities revenue.")
	if !strings.Contains(hint, `"nities" (0.31)`) {
		t.Errorf("expected uncertain word in LLM hint, got %q", hint)
	}
	if strings.Contains(hint, "Please") || strings.Contains(hint, "revenue") {
		t.Errorf("high-confidence words should not be listed as uncertain: %q", hint)
	}

	// Low-confidence utterance should trigger beam=8 rescue
	noisy := []TimedWord{
		{Text: "uh", Start: 0.0, End: 0.4, Confidence: 0.42},
		{Text: "trastic", Start: 0.4, End: 0.9, Confidence: 0.35},
		{Text: "clirical", Start: 0.9, End: 1.4, Confidence: 0.48},
	}
	ncp := BuildConfidenceProfile(noisy)
	if !ncp.NeedsSecondPassRescue(1.4) {
		t.Errorf("low-confidence utterance (mean=%.2f) should trigger rescue", ncp.MeanConf)
	}
}

func TestConfidenceGuidedPhoneticDictionary(t *testing.T) {
	dict := []string{"Kubernetes", "PostgreSQL"}

	// High-confidence word ("Kubernate" at 0.95) must be locked against fuzzy override
	lockedWords := []TimedWord{
		{Text: "deploy", Start: 0.0, End: 0.4, Confidence: 0.95},
		{Text: "Kubernetis", Start: 0.4, End: 0.9, Confidence: 0.95},
	}
	cpLocked := BuildConfidenceProfile(lockedWords)
	gotLocked := ApplyPhoneticDictionaryWithConfidence("deploy Kubernetis", dict, cpLocked)
	if gotLocked != "deploy Kubernetis" {
		t.Errorf("high-confidence word should be locked, got %q", gotLocked)
	}

	// Uncertain word ("Kubernetis" at 0.38) must be rescued to "Kubernetes"
	uncertainWords := []TimedWord{
		{Text: "deploy", Start: 0.0, End: 0.4, Confidence: 0.95},
		{Text: "Kubernetis", Start: 0.4, End: 0.9, Confidence: 0.38},
	}
	cpUnc := BuildConfidenceProfile(uncertainWords)
	gotRescued := ApplyPhoneticDictionaryWithConfidence("deploy Kubernetis", dict, cpUnc)
	if gotRescued != "deploy Kubernetes" {
		t.Errorf("uncertain word should be rescued to Kubernetes, got %q", gotRescued)
	}
}

func TestFaithfulRefinementScriptAndAnchorGuardrail(t *testing.T) {
	// 1. Reject LLM accidentally translating Malayalam into English
	rawML := "ഞാൻ ഇന്നലെ database migration complete ചെയ്തു."
	translated := "I completed the database migration yesterday."
	if faithfulRefinementWithConfidence(rawML, translated, nil) {
		t.Errorf("expected script-preservation guardrail to reject Malayalam->English translation")
	}
	validML := "ഞാൻ ഇന്നലെ database migration complete ചെയ്തു!"
	if !faithfulRefinementWithConfidence(rawML, validML, nil) {
		t.Errorf("expected valid Malayalam punctuation edit to pass guardrail")
	}

	// 2. Reject LLM hallucinating over high-confidence acoustic anchors
	rawEN := "Please review quarterly financial architecture blueprint immediately."
	words := []TimedWord{
		{Text: "Please", Confidence: 0.95},
		{Text: "review", Confidence: 0.96},
		{Text: "quarterly", Confidence: 0.97},
		{Text: "financial", Confidence: 0.96},
		{Text: "architecture", Confidence: 0.95},
		{Text: "blueprint", Confidence: 0.94},
		{Text: "immediately.", Confidence: 0.95},
	}
	cp := BuildConfidenceProfile(words)
	hallucinated := "Please cook delicious tropical mango smoothie tomorrow."
	if faithfulRefinementWithConfidence(rawEN, hallucinated, cp) {
		t.Errorf("expected high-confidence anchor guardrail to reject hallucinated rewrite")
	}
	if !faithfulRefinementWithConfidence(rawEN, "Please review the quarterly financial architecture blueprint immediately.", cp) {
		t.Errorf("expected faithful light edit to pass anchor guardrail")
	}
}

func TestSoftKneeCompressorPreservesGainWithTransient(t *testing.T) {
	// 1.5s of quiet 440Hz tone (amp=0.025 -> RMS ~0.0177) plus a single 0.95 transient pop
	n := 24000
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		samples[i] = float32(0.025 * math.Sin(2*math.Pi*440*float64(i)/16000.0))
	}
	samples[8000] = 0.95 // loud transient pop that used to starve global peak normalization

	out := preprocessAudioForASR(samples, Config{})
	if len(out) == 0 {
		t.Fatal("preprocessAudioForASR returned empty audio")
	}
	var sumSq float64
	var maxPeak float32
	for _, s := range out {
		sumSq += float64(s) * float64(s)
		if ax := float32(math.Abs(float64(s))); ax > maxPeak {
			maxPeak = ax
		}
	}
	rms := math.Sqrt(sumSq / float64(len(out)))
	if rms < 0.06 {
		t.Errorf("expected soft-knee compressor to boost quiet speech despite transient pop; got RMS=%.4f", rms)
	}
	if maxPeak > 0.965 {
		t.Errorf("expected soft-knee limiter ceiling <= 0.965; got peak=%.4f", maxPeak)
	}
}

func TestManglishSuffixNormalization(t *testing.T) {
	got := ApplyNonLLMPostProcess("customers - ന് വേണ്ടി trading- ൽ check ചെയ്യാം", "")
	if !strings.Contains(got, "Customers-ന്") || !strings.Contains(got, "trading-ൽ") {
		t.Errorf("expected clean Manglish hyphenated suffixes, got %q", got)
	}
}

func TestEyePronounDisambiguation(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"and eye speaking English in between", "And I speaking English in between"},
		{"eye guess it works now", "I guess it works now"},
		{"eye noticed that eye think it helps", "I noticed that I think it helps"},
		{"keep an eye on my left eye", "Keep an eye on my left eye"},
		{"eye contact is important", "Eye contact is important"},
	}
	for _, tc := range cases {
		if got := ApplyNonLLMPostProcess(tc.in, ""); got != tc.want {
			t.Errorf("ApplyNonLLMPostProcess(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStripStrayTrailingQuotes(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"ഇനി രണ്ട് point ആണ് ഇതിൽ പറയുന്നത്.'", "ഇനി രണ്ട് point ആണ് ഇതിൽ പറയുന്നത്."},
		{"That sounds good.'", "That sounds good."},
		{"I don't think so.'", "I don't think so."},
		{"He said 'hello world.'", "He said 'hello world.'"},
	}
	for _, tc := range cases {
		if got := ApplyNonLLMPostProcess(tc.in, ""); got != tc.want {
			t.Errorf("ApplyNonLLMPostProcess(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDynamicM2TrieHotwordInjection(t *testing.T) {
	if err := initTinyASRDLL(); err != nil {
		t.Fatalf("initTinyASRDLL failed: %v", err)
	}
	if !initTinyASRCodeMix() {
		t.Fatal("initTinyASRCodeMix failed")
	}
	added := addTinyASRCodeMixWords([]string{"LocalFlowZyxwv", "KubernetXyz"})
	if added < 2 {
		t.Errorf("expected >= 2 custom words inserted into M2 trie, got %d", added)
	}
	// Deduplicated on second call
	if again := addTinyASRCodeMixWords([]string{"LocalFlowZyxwv"}); again != 0 {
		t.Errorf("expected deduplicated re-insert to return 0, got %d", again)
	}
}
