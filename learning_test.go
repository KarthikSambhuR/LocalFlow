package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func setupTempLearningDB(t *testing.T) func() {
	t.Helper()
	origDB := db
	testDB, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "learn_test.db"))
	if err != nil {
		t.Fatal(err)
	}
	testDB.SetMaxOpenConns(1)
	if err := initLearningTables(testDB); err != nil {
		t.Fatal(err)
	}
	db = testDB
	invalidateLearningCache()
	return func() {
		_ = testDB.Close()
		db = origDB
		invalidateLearningCache()
	}
}

func TestSelfLearningCasingPhoneticAndHotwordPromotion(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()

	// 1. Compound casing fix: "local flow" -> "LocalFlow" learns immediately (1 edit)
	n := LearnFromEdit("Deploy local flow on kubernetis now.", "Deploy LocalFlow on Kubernetes now.", "dev", "uia", nil)
	if n != 2 {
		t.Fatalf("expected 2 learned rules, got %d", n)
	}

	got, applied := ApplyLearnedPersonalization("We updated local flow on kubernetis today.", "writing")
	if got != "We updated LocalFlow on Kubernetes today." {
		t.Fatalf("unexpected learned output: %q", got)
	}
	if len(applied) != 2 {
		t.Fatalf("expected 2 applied rules, got %d", len(applied))
	}

	// Verify exact real-world video scenario: "Shambhwar." -> "Sambhu R." (1 word -> 2 words with trailing period)
	n2 := LearnFromEdit("Hello, my name is Karthik Shambhwar.", "Hello, my name is Karthik Sambhu R.", "writing", "uia", nil)
	if n2 != 1 {
		t.Fatalf("expected 1 learned rule for Shambhwar -> Sambhu R, got %d", n2)
	}
	gotVideo, _ := ApplyLearnedPersonalization("Hello, my name is Karthik Shambhwar.", "writing")
	if gotVideo != "Hello, my name is Karthik Sambhu R." {
		t.Fatalf("expected Shambhwar -> Sambhu R, got %q", gotVideo)
	}

	// Verify ASR hotword auto-promotion
	hotwords := strings.Join(GetLearnedHotwords(), ",")
	if !strings.Contains(hotwords, "LocalFlow") || !strings.Contains(hotwords, "Kubernetes") {
		t.Fatalf("expected auto-promoted hotwords, got %q", hotwords)
	}
}

func TestSelfLearningMindChangeRejection(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()

	// Mind-changes (numbers, days, unrelated semantic swaps) must NEVER be learned!
	if n := LearnFromEdit("Let us meet at 3 on Monday with red shirts.", "Let us meet at 4 on Tuesday with blue shirts.", "chat", "uia", nil); n != 0 {
		t.Fatalf("expected 0 rules learned from mind-changes, got %d", n)
	}
}

func TestSelfLearningContextScopedCommonWordAndAutoUnlearn(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()

	// Common English word "shampoo" -> "Sambhu" in context "my name is shampoo"
	LearnFromEdit("Hey my name is shampoo here.", "Hey my name is Sambhu here.", "chat", "history", nil)

	// In matching bigram context -> fixes to "Sambhu"!
	got1, applied := ApplyLearnedPersonalization("Hello my name is shampoo here.", "writing")
	if !strings.Contains(got1, "Sambhu") {
		t.Fatalf("expected bigram-scoped correction to Sambhu, got %q", got1)
	}

	// Outside that context (e.g. "buy shampoo at store" in writing) -> MUST NOT corrupt normal English!
	got2, _ := ApplyLearnedPersonalization("Please buy shampoo at the store.", "writing")
	if strings.Contains(got2, "Sambhu") {
		t.Fatalf("common English word was falsely overwritten outside scope: %q", got2)
	}

	// Negative feedback / Auto-Unlearn: user reverts "Sambhu" back to "shampoo" -> disables the rule!
	LearnFromEdit("Hello my name is Sambhu here.", "Hello my name is shampoo here.", "writing", "uia", applied)
	got3, _ := ApplyLearnedPersonalization("Hello my name is shampoo here.", "writing")
	if strings.Contains(got3, "Sambhu") {
		t.Fatalf("expected rule to be auto-unlearned after revert, got %q", got3)
	}
}

func TestSelfLearningPerAppStyleAndAnchorExtraction(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()

	// User deletes trailing period in chat 3 times -> learns to strip trailing period in chat only!
	for i := 0; i < 3; i++ {
		LearnFromEdit("Sounds good to me.", "Sounds good to me", "chat", "uia", nil)
	}
	chatOut, _ := ApplyLearnedPersonalization("See you soon.", "chat")
	if chatOut != "See you soon" {
		t.Fatalf("expected trailing period stripped in chat, got %q", chatOut)
	}
	emailOut, _ := ApplyLearnedPersonalization("See you soon.", "writing")
	if emailOut != "See you soon." {
		t.Fatalf("expected trailing period preserved in writing, got %q", emailOut)
	}

	// Anchored UIA span extraction (mid-document edit via mouse click!)
	full := "Earlier sentence here. We deployed LocalFlow on Kubernetes today. Following sentence."
	span, ok := extractAnchoredEditedSpan(full, "Earlier sentence here. ", " Following sentence.", "We deployed local flow on kubernetis today.")
	if !ok || span != "We deployed LocalFlow on Kubernetes today." {
		t.Fatalf("anchored span extraction failed: ok=%v span=%q", ok, span)
	}
}

func BenchmarkApplyLearnedPersonalization(b *testing.B) {
	origDB := db
	testDB, err := sql.Open("sqlite", filepath.Join(b.TempDir(), "bench_learn.db"))
	if err != nil {
		b.Fatal(err)
	}
	testDB.SetMaxOpenConns(1)
	_ = initLearningTables(testDB)
	db = testDB
	invalidateLearningCache()
	defer func() {
		_ = testDB.Close()
		db = origDB
		invalidateLearningCache()
	}()

	LearnFromEdit("Deploy local flow on kubernetis with post gres.", "Deploy LocalFlow on Kubernetes with PostgreSQL.", "dev", "history", nil)
	_, _ = ApplyLearnedPersonalization("warm cache", "dev")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = ApplyLearnedPersonalization("We deployed local flow on kubernetis today with zero issues.", "dev")
	}
}

func TestTier1PhoneticClusterGeneralization(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()

	// Teach once: "Shambhwar." -> "Sambhu R."
	LearnFromEdit("My name is Shambhwar.", "My name is Sambhu R.", "general", "uia", nil)

	// Unseen acoustically similar variant "Shambhoor" should generalize via phonetic key!
	got, applied := ApplyLearnedPersonalization("Hello Shambhoor, how are you?", "general")
	if got != "Hello Sambhu R, how are you?" {
		t.Fatalf("expected phonetic cluster generalization, got %q", got)
	}
	if len(applied) == 0 {
		t.Fatalf("expected applied rule to be recorded")
	}
}

func TestTier1ChatLowercaseOpeningStyle(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()

	// User lowercases opening letter 3 times in chat
	LearnFromEdit("Hey are you free", "hey are you free", "chat", "uia", nil)
	LearnFromEdit("Sounds good to me", "sounds good to me", "chat", "uia", nil)
	LearnFromEdit("Okay see you soon", "okay see you soon", "chat", "uia", nil)

	gotChat, _ := ApplyLearnedPersonalization("Sounds great", "chat")
	if gotChat != "sounds great" {
		t.Fatalf("expected chat opening to be lowercased, got %q", gotChat)
	}
	// Pronouns like "I" and writing apps must stay capitalized
	gotI, _ := ApplyLearnedPersonalization("I am on my way", "chat")
	if gotI != "I am on my way" {
		t.Fatalf("expected standalone 'I' to stay capitalized, got %q", gotI)
	}
	gotWrite, _ := ApplyLearnedPersonalization("Sounds great", "writing")
	if gotWrite != "Sounds great" {
		t.Fatalf("expected writing app to keep opening capitalization, got %q", gotWrite)
	}
}

func TestTier1ShadowBufferEditing(t *testing.T) {
	const (
		vkBack   = 0x08
		vkHome   = 0x24
		vkLeft   = 0x25
		vkDelete = 0x2E
	)
	sess := &postPasteSession{
		shadowBuf:    []rune("Hello Shambhwar"),
		shadowCursor: len([]rune("Hello Shambhwar")),
	}
	// Ctrl+Backspace deletes "Shambhwar"
	applyKeyToShadowBuffer(sess, vkBack, true)
	if string(sess.shadowBuf) != "Hello " {
		t.Fatalf("after Ctrl+Backspace expected %q, got %q", "Hello ", string(sess.shadowBuf))
	}
	// Move left 1, then Delete space
	applyKeyToShadowBuffer(sess, vkLeft, false)
	applyKeyToShadowBuffer(sess, vkDelete, false)
	if string(sess.shadowBuf) != "Hello" {
		t.Fatalf("after Left+Delete expected %q, got %q", "Hello", string(sess.shadowBuf))
	}
	// Backspace deletes 'o'
	applyKeyToShadowBuffer(sess, vkBack, false)
	if string(sess.shadowBuf) != "Hell" {
		t.Fatalf("after Backspace expected %q, got %q", "Hell", string(sess.shadowBuf))
	}
	// Home + Delete deletes 'H'
	applyKeyToShadowBuffer(sess, vkHome, false)
	applyKeyToShadowBuffer(sess, vkDelete, false)
	if string(sess.shadowBuf) != "ell" {
		t.Fatalf("after Home+Delete expected %q, got %q", "ell", string(sess.shadowBuf))
	}
}

func TestTier1SafeClipboardAndDevSymbols(t *testing.T) {
	secrets := []string{
		"sk-proj-1234567890abcdef1234567890",
		"ghp_A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abc",
		"postgres://admin:supersecret@db.prod.local:5432/app",
		"Authorization: Bearer x9K2mP7qR4tV8wZ1bN5cM3jH6",
	}
	for _, s := range secrets {
		if !looksLikeSecret(s) {
			t.Fatalf("expected secret to be rejected: %q", s)
		}
		if terms := extractSafeClipboardTerms(s, 10); len(terms) != 0 {
			t.Fatalf("expected 0 terms for secret clipboard, got %v", terms)
		}
	}

	safe := "Meeting with Sambhu and Karthik about LocalFlow and PostgreSQL"
	if looksLikeSecret(safe) {
		t.Fatalf("false positive secret detection on safe text")
	}
	terms := extractSafeClipboardTerms(safe, 10)
	if len(terms) == 0 {
		t.Fatalf("expected distinctive terms from safe clipboard text")
	}

	// Verify source symbol extraction on snippets.go
	syms := extractSymbolsFromSourceFile("snippets.go", 10)
	found := false
	for _, sym := range syms {
		if sym == "VoiceSnippet" || sym == "ApplyVoiceSnippets" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected to extract Go symbols from snippets.go, got %v", syms)
	}
}

func TestTier1VoiceSnippets(t *testing.T) {
	cleanup := setupTempLearningDB(t)
	defer cleanup()
	invalidateSnippetCache()

	if err := AddVoiceSnippet("my email", "sambhu@example.com"); err != nil {
		t.Fatalf("AddVoiceSnippet failed: %v", err)
	}
	if err := AddVoiceSnippet("my work email", "sambhu@company.dev"); err != nil {
		t.Fatalf("AddVoiceSnippet failed: %v", err)
	}

	// Standalone utterance with stray Whisper period -> clean email without trailing dot
	if got := ApplyVoiceSnippets("My email."); got != "sambhu@example.com" {
		t.Fatalf("standalone snippet: expected %q, got %q", "sambhu@example.com", got)
	}
	// Inline utterance preserves sentence punctuation
	if got := ApplyVoiceSnippets("Please send the invoice to my email."); got != "Please send the invoice to sambhu@example.com." {
		t.Fatalf("inline snippet: expected %q, got %q", "Please send the invoice to sambhu@example.com.", got)
	}
	// Longest phrase wins ("my work email" over "my email")
	if got := ApplyVoiceSnippets("Reach me at my work email"); got != "Reach me at sambhu@company.dev" {
		t.Fatalf("longest-match snippet: expected %q, got %q", "Reach me at sambhu@company.dev", got)
	}

	// Toggle off
	list, err := GetVoiceSnippets()
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 snippets, got %d (err=%v)", len(list), err)
	}
	for _, s := range list {
		if s.Trigger == "my email" {
			_ = ToggleVoiceSnippet(s.ID, false)
		}
	}
	if got := ApplyVoiceSnippets("My email."); got != "My email." {
		t.Fatalf("disabled snippet should not expand, got %q", got)
	}
}
