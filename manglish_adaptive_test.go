package main

import (
	"strings"
	"testing"
)

func TestAdaptiveManglishLayers(t *testing.T) {
	// User's personal Manglish examples (casual single-k, single-vowel, trailing-u dropped)
	cfg := Config{
		ManglishExample1: "Hello sughavano, enth cheyyunnu.",
		ManglishExample2: "Enik nale varan pattilla.",
		ManglishExample3: "Ni nale collegil varunundo? Namak orumich pokam.",
		ManglishExample4: "Njan ah karyam avalod paranju, pakshe avalk manasilayilla.",
		ManglishExample5: "Njan ippo thane ayakum.",
	}

	style := InferManglishStyle(cfg)
	if !style.DropTrailingU || style.DoubleLongA || !style.SingleFinalK || !style.ColloquialShort || !style.RelaxGeminates || !style.SplitCompounds {
		t.Fatalf("unexpected inferred Style DNA: %+v", style)
	}

	// Layer 1 + Layer 2: real glued Malayalam + English loanwords + trailing-u compounds
	input := "ഓക്കെ ഇപ്പോൾ ഞാനിത് മലയാളത്തിൽ പറയുന്നതുകൊണ്ട് ശ്രദ്ധിച്ചു കേൾക്കണം. ഇത് working ആണ്, എനിക്കിഷ്ടമുള്ള രീതിയിലല്ല വരുന്നത്. കാരണം എനിക്കറിയില്ല ഇങ്ങനെയൊന്നും ചെയ്യുകയില്ല. റെഡി."
	got, origins := ConvertToNaturalManglishWithOrigins(input, cfg)
	t.Logf("Adaptive Manglish output:\n%s", got)

	low := strings.ToLower(got)
	mustContain := []string{
		"okay",          // English loanword restored (not "Ookke")
		"ippo",          // Colloquial short form (not "ippol")
		"njan ith",      // Sandhi split (not "njaanith")
		"kond",          // Sandhi split + trailing-u dropped (not "parayunnathukondu")
		"reethiyil alla", // Sandhi split (not "reethiyilalla")
		"varunnath",      // Trailing-u dropped (not "varunnathu")
		"karanam",        // Single vowel (not "kaaranam")
		"enik",           // Single final k (not "enikk")
		"ingane onnum",   // Sandhi split (not "inganeyonnum")
		"cheyilla",       // Colloquial short form (not "cheyyukayilla")
		"ready",          // English loanword restored (not "rady")
	}
	for _, want := range mustContain {
		if !strings.Contains(low, want) {
			t.Errorf("expected output %q to contain %q", got, want)
		}
	}
	if strings.Contains(low, "ookke") || strings.Contains(low, "rady") || strings.Contains(low, "njaanith") {
		t.Errorf("output still contains raw textbook artifacts: %q", got)
	}
	if len(origins) == 0 {
		t.Errorf("expected non-empty Malayalam origins map for Layer 3 guardrail")
	}
}

func TestGuardManglishLLMOutput(t *testing.T) {
	origins := map[string]bool{
		"machane": true,
		"njan":    true,
		"innale":  true,
		"paranju": true,
		"enitt":   true,
	}

	// 1. Veto English hallucination ("Machane" -> "Machine")
	pre := "Machane njan innale paranju."
	hallucinated := "Machine njan innale paranju."
	got := GuardManglishLLMOutput(pre, hallucinated, origins)
	if !strings.HasPrefix(got, "Machane") {
		t.Errorf("expected guardrail to veto Machine->Machane, got %q", got)
	}

	// 2. Allow valid English ASR repair ("saying does" -> "saying this")
	pre2 := "Enitt njan saying does in Manglish."
	fixed := "Enitt njan am saying this in Manglish."
	got2 := GuardManglishLLMOutput(pre2, fixed, origins)
	if got2 != fixed {
		t.Errorf("expected guardrail to allow English ASR repair, got %q", got2)
	}

	// 3. Reject full English translation of Manglish
	pre3 := "Machane njan innale paranju enitt vannu."
	translated := "Buddy I told you yesterday and came."
	got3 := GuardManglishLLMOutput(pre3, translated, origins)
	if got3 != pre3 {
		t.Errorf("expected guardrail to reject full translation, got %q", got3)
	}
}
