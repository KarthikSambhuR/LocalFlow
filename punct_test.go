package main

import (
	"math"
	"strings"
	"testing"
)

func TestL1ScriptSpacingGuard(t *testing.T) {
	// 1. Malayalam legacy ZWJ chillu normalization -> atomic Unicode chillu
	legacyML := "അവ\u0d28\u0d4d\u200d വ\u0d28\u0d4d\u0d28\u0d41 , അ\u0d35\u0d33\u0d4d\u200d പോയി ."
	gotML := ApplyScriptSpacingGuard(legacyML)
	wantML := "അവൻ വന്നു, അവൾ പോയി."
	if gotML != wantML {
		t.Fatalf("L1 Malayalam chillu/spacing = %q, want %q", gotML, wantML)
	}

	// 2. CJK spurious space removal + fullwidth punctuation spacing
	gotCJK := ApplyScriptSpacingGuard("你 好 世 界 ， 这 是 LocalFlow 。")
	wantCJK := "你好世界，这是 LocalFlow。"
	if gotCJK != wantCJK {
		t.Fatalf("L1 CJK spacing = %q, want %q", gotCJK, wantCJK)
	}

	// 3. Preserve decimals & filenames while fixing missing space after sentence period
	gotEN := ApplyScriptSpacingGuard("Version 1.7.3 is live.Next sentence,right here!Check foo.bar now.")
	wantEN := "Version 1.7.3 is live. Next sentence, right here! Check foo.bar now."
	if gotEN != wantEN {
		t.Fatalf("L1 English spacing = %q, want %q", gotEN, wantEN)
	}
}

func TestL2PunctTokenizerAndMarks(t *testing.T) {
	// 1. Verify stripMarksSmart preserves decimals/times/thousands while stripping punctuation
	got := stripMarksSmart("Hello, world! Pi is 3.14, time is 10:30, and 1,000 items.")
	want := "Hello world Pi is 3.14 time is 10:30 and 1,000 items"
	if got != want {
		t.Fatalf("stripMarksSmart = %q, want %q", got, want)
	}

	// 2. Verify script-aware mark mapping
	if m := markForScript(".", 'क'); m != "।" {
		t.Fatalf("Devanagari period = %q, want ।", m)
	}
	if m := markForScript("?", 'م'); m != "؟" {
		t.Fatalf("Arabic question = %q, want ؟", m)
	}
	if m := markForScript(".", '好'); m != "。" {
		t.Fatalf("CJK period = %q, want 。", m)
	}
	if m := markForScript(".", 'അ'); m != "." {
		t.Fatalf("Malayalam period = %q, want .", m)
	}

	// 3. Verify applyTruecaseWord
	if w := applyTruecaseWord("localflow", "Cap"); w != "Localflow" {
		t.Fatalf("Cap = %q", w)
	}
	if w := applyTruecaseWord("api", "UPPER"); w != "API" {
		t.Fatalf("UPPER = %q", w)
	}
}

func TestL3ProsodicPitchAndFallback(t *testing.T) {
	const sr = 16000
	// Generate a 0.25s rising chirp (150 Hz -> 220 Hz) to test YIN pitch estimator & rising tilt
	n := sr / 4
	chirp := make([]float32, n)
	phase := 0.0
	for i := 0; i < n; i++ {
		frac := float64(i) / float64(n)
		freq := 150.0 + 70.0*frac
		phase += 2.0 * math.Pi * freq / float64(sr)
		chirp[i] = float32(0.5 * math.Sin(phase))
	}

	f0Early := estimatePitchHz(chirp[:720], sr)
	if f0Early < 140 || f0Early > 165 {
		t.Fatalf("YIN early F0 = %.1f Hz, want ~150 Hz", f0Early)
	}
	tilt, ok := measureFinalPitchTilt(chirp, sr, 0.0, 0.25)
	if !ok || tilt < 0.20 {
		t.Fatalf("measureFinalPitchTilt = (%.3f, %v), want positive rising tilt >= 0.20", tilt, ok)
	}

	// Test L3 Fusion mode: upgrades '.' -> '?' when final word has rising F0
	audio := make([]float32, sr*2)
	copy(audio[sr:sr+n], chirp) // second word ("going.") sits at [1.0s, 1.25s]
	words := []TimedWord{
		{Text: "You're", Start: 0.2, End: 0.5},
		{Text: "going.", Start: 1.0, End: 1.25},
	}
	fused := ApplyProsodicPunctuation("You're going.", words, audio, sr)
	if fused != "You're going?" {
		t.Fatalf("L3 fusion = %q, want %q", fused, "You're going?")
	}

	// Test L3 Universal Fallback mode (unpunctuated text): inserts comma on medium pause, period on long pause
	rawWords := []TimedWord{
		{Text: "hello", Start: 0.0, End: 0.2},
		{Text: "friends", Start: 0.25, End: 0.5},
		{Text: "how", Start: 0.9, End: 1.1},   // 0.40s pause -> comma after "friends"
		{Text: "are", Start: 1.15, End: 1.3},
		{Text: "you", Start: 1.35, End: 1.6},
		{Text: "today", Start: 2.4, End: 2.7}, // 0.80s pause -> period after "you"
	}
	fallback := ApplyProsodicPunctuation("hello friends how are you today", rawWords, nil, sr)
	if !strings.Contains(fallback, "friends,") || !strings.Contains(fallback, "you.") || !strings.HasSuffix(fallback, "today.") {
		t.Fatalf("L3 universal fallback = %q", fallback)
	}
}
