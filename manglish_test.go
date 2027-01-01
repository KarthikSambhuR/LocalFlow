package main

import (
	"strings"
	"testing"
)

func TestConvertToNaturalManglishConversational(t *testing.T) {
	cfg := Config{
		ManglishEnabled:  true,
		ManglishExample1: "Njan innale officeil poyi, enth cheyyunnu?",
		ManglishExample2: "Enikk nale varan pattilla.",
	}
	cases := []struct {
		in   string
		want string
	}{
		{"ഞാൻ ഇന്നലെ database migration complete ചെയ്തു.", "Njan innale database migration complete cheythu."},
		{"ഇനി രണ്ട് point ആണ് ഇതിൽ പറയുന്നത്.", "Ini rand point aan ithil parayunnath."},
		{"എനിക്ക് മനസ്സിലായി, കുഴപ്പമില്ല.", "Enikk manasilayi, kuzhappamilla."},
		{"customers-ന് വേണ്ടി trading-ൽ check ചെയ്യാം.", "Customersinu vendi tradingil check cheyyam."},
	}
	for _, tc := range cases {
		got := ConvertToNaturalManglish(tc.in, cfg)
		if got != tc.want {
			t.Errorf("ConvertToNaturalManglish(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
		}
	}
}

func TestManglishAdaptsToUserTypingAccent(t *testing.T) {
	// Accent A: keeps trailing -u and double aa ("naale", "varaan", "enikku", "athu")
	cfgKeepU := Config{
		ManglishExample1: "Enikku naale varaan pattilla, athu sheriyanu.",
		ManglishExample2: "Namukku kaaryam cheyyaan undu.",
	}
	gotA := ConvertToNaturalManglish("എനിക്ക് നാളെ വരാൻ പറ്റില്ല, അത് ഉണ്ട്.", cfgKeepU)
	if !strings.Contains(gotA, "Enikku") || !strings.Contains(gotA, "naale") || !strings.Contains(gotA, "varaan") || !strings.Contains(gotA, "athu") || !strings.Contains(gotA, "undu") {
		t.Errorf("expected keep-u + double-aa accent, got %q", gotA)
	}

	// Accent B: drops trailing -u and single a + single final k ("enik", "nale", "varan", "ath", "und")
	cfgCasual := Config{
		ManglishExample1: "Enik nale varan pattilla, ath und.",
		ManglishExample2: "Njan karyam cheyyan pokan.",
	}
	gotB := ConvertToNaturalManglish("എനിക്ക് നാളെ വരാൻ പറ്റില്ല, അത് ഉണ്ട്.", cfgCasual)
	if !strings.Contains(gotB, "Enik ") || !strings.Contains(gotB, "nale") || !strings.Contains(gotB, "varan") || !strings.Contains(gotB, "ath ") || !strings.Contains(gotB, "und.") {
		t.Errorf("expected casual drop-u + single-a + single-k accent, got %q", gotB)
	}
}

func TestNeuralManglishScreenshotAndVoicingCases(t *testing.T) {
	cfg := Config{
		ManglishEnabled:  true,
		ManglishExample1: "Njan innale officeil poyi, enth cheyyunnu?",
		ManglishExample2: "Enikk nale varan pattilla.",
	}
	s1 := ConvertToNaturalManglish("മച്ചാനെ എങ്ങനെ പോകുന്ന ജീവിതമൊക്കെ.", cfg)
	t.Logf("Screenshot 1 -> %q", s1)
	low1 := strings.ToLower(s1)
	if !strings.Contains(low1, "machan") || strings.Contains(low1, "vechanu") || strings.Contains(low1, "machine") {
		t.Errorf("screenshot 1 mangled: %q", s1)
	}

	s2 := ConvertToNaturalManglish("മച്ചാനേ എന്നെ കൊണ്ട് വിശേഷം സുഖമല്ലേ.", cfg)
	t.Logf("Screenshot 2 -> %q", s2)
	low2 := strings.ToLower(s2)
	if !strings.Contains(low2, "machan") || strings.Contains(low2, "machine") || !strings.Contains(low2, "sukhamalle") {
		t.Errorf("screenshot 2 mangled: %q", s2)
	}

	// Intervocalic voicing & loanwords handled by Aksharantar/Dakshina + Neural Seq2Seq
	s3 := ConvertToNaturalManglish("അവൻ കമ്പ്യൂട്ടർ പഠിച്ചു മടങ്ങി.", cfg)
	t.Logf("Voicing/loanword -> %q", s3)
	low3 := strings.ToLower(s3)
	if !strings.Contains(low3, "computer") || (!strings.Contains(low3, "padich") && !strings.Contains(low3, "padicch")) || !strings.Contains(low3, "madang") {
		t.Errorf("expected natural voicing/loanwords (computer, padichu/padicchu, madangi), got %q", s3)
	}
}
