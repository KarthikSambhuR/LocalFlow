package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// VoiceSnippet represents a user-defined spoken trigger phrase that expands
// verbatim into a full text snippet/macro (e.g. "my email" -> "user@example.com").
type VoiceSnippet struct {
	ID        int    `json:"id"`
	Trigger   string `json:"trigger"`
	Expansion string `json:"expansion"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
}

var (
	snippetCacheMu      sync.RWMutex
	snippetCacheLoaded  bool
	snippetCacheDataVer int64
	snippetByNorm       map[string]VoiceSnippet
	snippetMaxWords     int
)

func invalidateSnippetCache() {
	snippetCacheMu.Lock()
	snippetCacheLoaded = false
	snippetCacheDataVer = 0
	snippetByNorm = nil
	snippetMaxWords = 0
	snippetCacheMu.Unlock()
}

func currentSQLiteDataVersion() int64 {
	if db == nil {
		return 0
	}
	var ver int64
	if err := db.QueryRow(`PRAGMA data_version`).Scan(&ver); err != nil {
		return 0
	}
	return ver
}

func ensureSnippetCacheLoaded() {
	curVer := currentSQLiteDataVersion()

	snippetCacheMu.RLock()
	if snippetCacheLoaded && curVer != 0 && curVer == snippetCacheDataVer {
		snippetCacheMu.RUnlock()
		return
	}
	snippetCacheMu.RUnlock()

	byNorm := make(map[string]VoiceSnippet)
	maxW := 1

	if db != nil {
		rows, err := db.Query(`
			SELECT id, trigger_norm, trigger_display, expansion, enabled, created_at
			FROM voice_snippets
			WHERE enabled = 1
		`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var s VoiceSnippet
				var norm string
				var en int
				if err := rows.Scan(&s.ID, &norm, &s.Trigger, &s.Expansion, &en, &s.CreatedAt); err == nil {
					s.Enabled = en != 0
					byNorm[norm] = s
					if wc := len(strings.Fields(norm)); wc > maxW {
						maxW = wc
					}
				}
			}
		}
	}

	snippetCacheMu.Lock()
	snippetByNorm = byNorm
	snippetMaxWords = maxW
	snippetCacheDataVer = curVer
	snippetCacheLoaded = true
	snippetCacheMu.Unlock()
}

// GetVoiceSnippets returns all saved voice snippets for the Settings UI.
func GetVoiceSnippets() ([]VoiceSnippet, error) {
	if db == nil {
		return []VoiceSnippet{}, nil
	}
	rows, err := db.Query(`
		SELECT id, trigger_display, expansion, enabled, created_at
		FROM voice_snippets
		ORDER BY id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]VoiceSnippet, 0)
	for rows.Next() {
		var s VoiceSnippet
		var en int
		if err := rows.Scan(&s.ID, &s.Trigger, &s.Expansion, &en, &s.CreatedAt); err == nil {
			s.Enabled = en != 0
			out = append(out, s)
		}
	}
	return out, nil
}

// AddVoiceSnippet inserts or updates a voice snippet keyed by its normalized trigger phrase.
func AddVoiceSnippet(trigger, expansion string) error {
	if db == nil {
		return fmt.Errorf("database not initialized")
	}
	trigger = strings.TrimSpace(trigger)
	expansion = strings.TrimSpace(expansion)
	norm := normalizeSnippetPhrase(trigger)
	if norm == "" || expansion == "" {
		return fmt.Errorf("trigger and expansion are required")
	}
	now := time.Now().Format(time.RFC3339)
	_, err := db.Exec(`
		INSERT INTO voice_snippets (trigger_norm, trigger_display, expansion, enabled, created_at)
		VALUES (?, ?, ?, 1, ?)
		ON CONFLICT(trigger_norm) DO UPDATE SET
			trigger_display = excluded.trigger_display,
			expansion = excluded.expansion,
			enabled = 1
	`, norm, trigger, expansion, now)
	if err == nil {
		invalidateSnippetCache()
	}
	return err
}

// ToggleVoiceSnippet enables or disables a voice snippet.
func ToggleVoiceSnippet(id int, enabled bool) error {
	if db == nil {
		return nil
	}
	val := 0
	if enabled {
		val = 1
	}
	_, err := db.Exec(`UPDATE voice_snippets SET enabled = ? WHERE id = ?`, val, id)
	if err == nil {
		invalidateSnippetCache()
	}
	return err
}

// DeleteVoiceSnippet removes a voice snippet by ID.
func DeleteVoiceSnippet(id int) error {
	if db == nil {
		return nil
	}
	_, err := db.Exec(`DELETE FROM voice_snippets WHERE id = ?`, id)
	if err == nil {
		invalidateSnippetCache()
	}
	return err
}

// ApplyVoiceSnippets expands any enabled voice snippets found in text (both
// standalone and inline). Longest trigger phrase wins (up to snippetMaxWords).
func ApplyVoiceSnippets(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	ensureSnippetCacheLoaded()

	snippetCacheMu.RLock()
	byNorm := snippetByNorm
	maxW := snippetMaxWords
	snippetCacheMu.RUnlock()

	if len(byNorm) == 0 {
		return text
	}
	if maxW > 8 {
		maxW = 8
	}

	words := strings.Fields(text)
	if len(words) == 0 {
		return text
	}

	out := make([]string, 0, len(words))
	changed := false

	for i := 0; i < len(words); {
		matched := false
		maxSpan := maxW
		if i+maxSpan > len(words) {
			maxSpan = len(words) - i
		}
		for span := maxSpan; span >= 1; span-- {
			var normParts []string
			lead, _, _ := splitPunctuation(words[i])
			_, _, trail := splitPunctuation(words[i+span-1])
			valid := true
			for k := 0; k < span; k++ {
				_, core, _ := splitPunctuation(words[i+k])
				nc := normalizeAlphaNum(core)
				if nc == "" {
					valid = false
					break
				}
				normParts = append(normParts, nc)
			}
			if !valid {
				continue
			}
			key := strings.Join(normParts, " ")
			snip, ok := byNorm[key]
			if !ok {
				continue
			}

			exp := snip.Expansion
			// If the snippet is the entire utterance and Whisper added a stray trailing period,
			// omit the period so emails/URLs/commands paste cleanly.
			isWholeUtterance := (i == 0 && span == len(words))
			if isWholeUtterance && trail == "." {
				trail = ""
			}
			// Never double up terminal punctuation if expansion already ends with it.
			if trail != "" && len(exp) > 0 {
				last := exp[len(exp)-1]
				if (last == '.' || last == '!' || last == '?' || last == '\n') && trail == "." {
					trail = ""
				}
			}

			out = append(out, lead+exp+trail)
			i += span
			matched = true
			changed = true
			break
		}
		if !matched {
			out = append(out, words[i])
			i++
		}
	}

	if !changed {
		return text
	}
	return strings.Join(out, " ")
}

func normalizeSnippetPhrase(s string) string {
	fields := strings.Fields(s)
	var parts []string
	for _, f := range fields {
		_, core, _ := splitPunctuation(f)
		if nc := normalizeAlphaNum(core); nc != "" {
			parts = append(parts, nc)
		}
	}
	return strings.Join(parts, " ")
}
