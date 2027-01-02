package main

import "testing"

func TestVoiceSnippetPhoneticPasteMatching(t *testing.T) {
	entries := []voiceSnippetEntry{
		{
			words:   []string{"paste", "my", "email"},
			snippet: VoiceSnippet{Trigger: "paste my email", Expansion: "karthiksambhu123@gmail.com"},
		},
		{
			words:   []string{"paste", "my", "college", "mail"},
			snippet: VoiceSnippet{Trigger: "paste my college mail", Expansion: "karthiksambhur2028@cs.ajce.in"},
		},
	}

	cases := []struct {
		spoken []string
		want   string
		ok     bool
	}{
		{[]string{"based", "my", "email"}, "karthiksambhu123@gmail.com", true},
		{[]string{"base", "my", "email"}, "karthiksambhu123@gmail.com", true},
		{[]string{"paced", "my", "email"}, "karthiksambhu123@gmail.com", true},
		{[]string{"based", "my", "college", "mail"}, "karthiksambhur2028@cs.ajce.in", true},
		{[]string{"delete", "my", "email"}, "", false}, // must NOT false-trigger on unrelated verb!
	}

	for _, tc := range cases {
		got, ok := matchSnippetPhonetic(tc.spoken, entries)
		if ok != tc.ok || (ok && got.Expansion != tc.want) {
			t.Errorf("matchSnippetPhonetic(%v) = (%q, %v), want (%q, %v)", tc.spoken, got.Expansion, ok, tc.want, tc.ok)
		}
	}
}
