package main

import (
	"math"
	"strings"
	"testing"
)

func TestAudioDSPFrontEnd(t *testing.T) {
	// 1. Pure silence must return nil to prevent ASR hallucinations
	silence := make([]float32, 16000)
	if out := preprocessAudioForASR(silence, Config{}); out != nil {
		t.Fatalf("expected nil for pure silence, got %d samples", len(out))
	}

	// 2. Quiet 440Hz speech + DC offset + 30Hz rumble should be filtered, trimmed, and boosted
	buf := make([]float32, 32000) // 2s: 0.5s silence, 1s speech, 0.5s silence
	for i := range buf {
		// Add DC offset + 30Hz rumble across entire clip
		buf[i] = 0.05 + float32(0.001*math.Sin(2*math.Pi*30*float64(i)/16000.0))
	}
	for i := 8000; i < 24000; i++ {
		buf[i] += float32(0.015 * math.Sin(2*math.Pi*440*float64(i)/16000.0))
	}
	out := preprocessAudioForASR(buf, Config{})
	if len(out) == 0 {
		t.Fatal("expected non-empty processed speech")
	}
	if len(out) >= len(buf) {
		t.Fatalf("expected leading/trailing silence trimmed: got %d vs %d", len(out), len(buf))
	}
	// Verify RMS was boosted toward ~0.10 and no sample exceeds 1.0
	var sumSq float64
	for _, s := range out {
		if math.Abs(float64(s)) > 1.001 {
			t.Fatalf("soft-knee limiter exceeded 1.0: %f", s)
		}
		sumSq += float64(s) * float64(s)
	}
	rms := math.Sqrt(sumSq / float64(len(out)))
	if rms < 0.04 {
		t.Fatalf("expected quiet speech RMS to be boosted, got %f", rms)
	}

	// 3. Regression test: continuous speech (>90% active) with quiet start/end and loud middle
	// must NOT slice off the quiet opening or trailing speech!
	cont := make([]float32, 48000) // 3s continuous speech
	for i := 0; i < 16000; i++ {
		cont[i] = float32(0.015 * math.Sin(2*math.Pi*440*float64(i)/16000.0)) // quiet start
	}
	for i := 16000; i < 32000; i++ {
		cont[i] = float32(0.18 * math.Sin(2*math.Pi*440*float64(i)/16000.0)) // loud middle
	}
	for i := 32000; i < 48000; i++ {
		cont[i] = float32(0.015 * math.Sin(2*math.Pi*440*float64(i)/16000.0)) // quiet end
	}
	contOut := preprocessAudioForASR(cont, Config{})
	if len(contOut) < 46000 {
		t.Fatalf("VAD sliced off quiet start/end speech: got %d of %d samples", len(contOut), len(cont))
	}
}

func TestStitchTranscriptOverlap(t *testing.T) {
	a := "We should deploy LocalFlow on Kubernetes using PostgreSQL and"
	b := "using PostgreSQL and TypeScript with WebView2 today."
	got := stitchTranscriptOverlap(a, b)
	want := "We should deploy LocalFlow on Kubernetes using PostgreSQL and TypeScript with WebView2 today."
	if got != want {
		t.Fatalf("stitch mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestHotwordTrieShallowFusion(t *testing.T) {
	vocab := &parakeetVocab{
		pieceToID: map[string]int{
			"▁Local": 10,
			"Flow":   20,
			"▁local": 11,
			"flow":   21,
			"▁other": 30,
		},
	}
	trie := buildParakeetHotwordTrie([]string{"LocalFlow"}, vocab)
	if trie == nil {
		t.Fatal("expected non-nil hotword trie")
	}
	logits := make([]float32, 40)
	logits[30] = 5.0 // "▁other" slightly ahead
	logits[10] = 4.2 // "▁Local" slightly behind -> +1.2 root boost = 5.4 > 5.0
	tok, _ := trie.applyBoost(0, logits, 40, 30, 5.0)
	if tok != 10 {
		t.Fatalf("expected root hotword token 10, got %d", tok)
	}
	node := trie.step(0, tok)
	logits2 := make([]float32, 40)
	logits2[30] = 6.0
	logits2[20] = 4.0 // "Flow" + 2.4 continuation boost = 6.4 > 6.0
	tok2, _ := trie.applyBoost(node, logits2, 40, 30, 6.0)
	if tok2 != 20 {
		t.Fatalf("expected continuation token 20, got %d", tok2)
	}
}

func TestDeterministicITN(t *testing.T) {
	cases := []struct {
		in   string
		cat  string
		want string
	}{
		{"Send it to karthik at gmail dot com", "writing", "Send it to karthik@gmail.com"},
		{"It costs fifty dollars and twenty five percent tax", "general", "It costs $50 and 25% tax"},
		{"Pay five hundred rupees at three thirty pm", "general", "Pay ₹500 at 3:30 PM"},
		{"Pi is three point one four today", "general", "Pi is 3.14 today"},
		{"Run dash dash flash attention on slash api slash v1", "dev", "Run --flash-attention on /api/v1"},
		{"One of the two options is fine", "general", "One of the two options is fine"},
	}
	for _, tc := range cases {
		got := ApplyDeterministicITN(tc.in, tc.cat)
		if got != tc.want {
			t.Errorf("ITN(%q, %q)\ngot:  %q\nwant: %q", tc.in, tc.cat, got, tc.want)
		}
	}
}

func TestNonLLMPostProcess(t *testing.T) {
	in := "um I I think we should we should use pie torch and post gres. your welcome, its a great sequel query."
	got := ApplyNonLLMPostProcess(in, "dev")
	for _, mustContain := range []string{"I think we should use PyTorch and PostgreSQL.", "You're welcome, it's a great SQL query."} {
		if !strings.Contains(got, mustContain) {
			t.Errorf("PostProcess missing %q in %q", mustContain, got)
		}
	}

	cmdIn := "first line new line bullet point camel case get user id new paragraph snake case max retry count"
	cmdGot := ApplyNonLLMPostProcess(cmdIn, "dev")
	if !strings.Contains(cmdGot, "\n- getUserId\n\nmax_retry_count") {
		t.Errorf("unexpected voice command output: %q", cmdGot)
	}
}

func TestSmartInsertion(t *testing.T) {
	// 1. Preserves opening capitalization, never prepends leading space, appends trailing space
	sc := ScreenContext{
		PrecedingText:    "I think",
		CharsBeforeCaret: "hink",
	}
	got := ApplySmartInsertion("We should ship it.", sc, nil)
	if got != "We should ship it. " {
		t.Fatalf("smart insert = %q, want %q", got, "We should ship it. ")
	}

	// 2. Empty screen context also appends a single trailing space
	got2 := ApplySmartInsertion("Karthik about LocalFlow.", ScreenContext{}, []string{"LocalFlow"})
	if got2 != "Karthik about LocalFlow. " {
		t.Fatalf("empty context smart insert = %q, want %q", got2, "Karthik about LocalFlow. ")
	}

	// 3. Seam deduplication ("and " + "and then") + trailing space
	sc3 := ScreenContext{
		PrecedingText:    "We built it and ",
		CharsBeforeCaret: "and ",
	}
	got3 := ApplySmartInsertion("And then tested it.", sc3, nil)
	if got3 != "then tested it. " {
		t.Fatalf("seam dedup = %q, want %q", got3, "then tested it. ")
	}

	// 4. Excessive TinyASR ellipses cleanup
	dotsGot := ApplyNonLLMPostProcess("What I want next is... You know... stuff... like punctuation.", "general")
	if strings.Contains(dotsGot, "...") || strings.Contains(dotsGot, "..") {
		t.Fatalf("excessive dots not cleaned: %q", dotsGot)
	}
	if dotsGot != "What I want next is. You know, stuff, like punctuation." {
		t.Fatalf("cleanExcessiveDots = %q, want %q", dotsGot, "What I want next is. You know, stuff, like punctuation.")
	}
}

func TestExtractDistinctiveScreenTermsAndProsePrompt(t *testing.T) {
	terms := extractDistinctiveScreenTerms([]string{"File Edit View", "meeting_engine.go - LocalFlow", "Chat with Sreelakshmi"}, 10)
	joined := strings.Join(terms, ",")
	if !strings.Contains(joined, "meeting_engine.go") || !strings.Contains(joined, "LocalFlow") || !strings.Contains(joined, "Sreelakshmi") {
		t.Fatalf("missing expected screen terms: %v", terms)
	}
	if strings.Contains(strings.ToLower(joined), "file") || strings.Contains(strings.ToLower(joined), "edit") {
		t.Fatalf("UI chrome leaked into screen terms: %v", terms)
	}

	prompt := BuildWhisperProsePrompt("We were discussing the new architecture for", []string{"LocalFlow", "Parakeet"}, 10)
	if !strings.Contains(prompt, "We were discussing") || !strings.Contains(prompt, "LocalFlow, Parakeet") {
		t.Fatalf("unexpected prose prompt: %q", prompt)
	}
}

func BenchmarkAudioDSP_10s(b *testing.B) {
	samples := makeSynthAudio(10)
	cfg := Config{}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = preprocessAudioForASR(samples, cfg)
	}
}

func BenchmarkNonLLMPostProcess(b *testing.B) {
	in := "um I I think we should pay fifty dollars for pie torch and post gres at three thirty pm on slash api slash v1"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ApplyNonLLMPostProcess(in, "dev")
	}
}
