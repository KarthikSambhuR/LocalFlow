package main

import (
	"database/sql"
	"strings"
	"sync"
	"time"
)

// LearnedCorrection represents a single self-learned transcription correction rule.
type LearnedCorrection struct {
	ID           int     `json:"id"`
	WrongNorm    string  `json:"wrong_norm"`
	WrongDisplay string  `json:"wrong_display"`
	RightText    string  `json:"right_text"`
	AppCategory  string  `json:"app_category"` // "" = global, or "dev", "chat", "writing", etc.
	PrevWord     string  `json:"prev_word"`    // optional normalized preceding word for bigram scope
	NextWord     string  `json:"next_word"`    // optional normalized following word for bigram scope
	Count        int     `json:"count"`
	Confidence   float64 `json:"confidence"`
	AutoApply    bool    `json:"auto_apply"`
	Source       string  `json:"source"` // "uia", "history", "shadow"
	UpdatedAt    string  `json:"updated_at"`
}

// AppStylePrefs holds learned per-app formatting preferences.
type AppStylePrefs struct {
	StripTrailingPeriod bool
	LowercaseOpening    bool
}

var (
	learningCacheMu       sync.RWMutex
	learningCacheLoaded   bool
	learningCacheDataVer  int64
	learnedByWrongNorm    map[string][]LearnedCorrection
	learnedByPhoneticKey  map[string][]LearnedCorrection
	learnedMaxWrongWords  int
	learnedHotwordsCache  []string
	learnedStyleCache     map[string]AppStylePrefs
)

func invalidateLearningCache() {
	learningCacheMu.Lock()
	learningCacheLoaded = false
	learningCacheDataVer = 0
	learnedByWrongNorm = nil
	learnedByPhoneticKey = nil
	learnedHotwordsCache = nil
	learnedStyleCache = nil
	learningCacheMu.Unlock()
}

func initLearningTables(database *sql.DB) error {
	if database == nil {
		return nil
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS learned_corrections (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			wrong_norm    TEXT NOT NULL,
			wrong_display TEXT NOT NULL,
			right_text    TEXT NOT NULL,
			app_category  TEXT NOT NULL DEFAULT '',
			prev_word     TEXT NOT NULL DEFAULT '',
			next_word     TEXT NOT NULL DEFAULT '',
			count         INTEGER NOT NULL DEFAULT 1,
			confidence    REAL NOT NULL DEFAULT 0.5,
			auto_apply    INTEGER NOT NULL DEFAULT 0,
			source        TEXT NOT NULL DEFAULT 'uia',
			updated_at    DATETIME NOT NULL
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_learned_corr_unique
			ON learned_corrections(wrong_norm, app_category, prev_word, next_word);`,
		`CREATE INDEX IF NOT EXISTS idx_learned_corr_wrong
			ON learned_corrections(wrong_norm);`,
		`CREATE TABLE IF NOT EXISTS user_style_profile (
			app_category TEXT NOT NULL,
			metric_key   TEXT NOT NULL,
			keep_count   INTEGER NOT NULL DEFAULT 0,
			strip_count  INTEGER NOT NULL DEFAULT 0,
			updated_at   DATETIME NOT NULL,
			PRIMARY KEY (app_category, metric_key)
		);`,
		`CREATE TABLE IF NOT EXISTS voice_snippets (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			trigger_norm    TEXT NOT NULL UNIQUE,
			trigger_display TEXT NOT NULL,
			expansion       TEXT NOT NULL,
			enabled         INTEGER NOT NULL DEFAULT 1,
			created_at      DATETIME NOT NULL
		);`,
	}
	for _, s := range stmts {
		if _, err := database.Exec(s); err != nil {
			return err
		}
	}
	return nil
}

func ensureLearningCacheLoaded() {
	curVer := currentSQLiteDataVersion()

	learningCacheMu.RLock()
	if learningCacheLoaded && curVer != 0 && curVer == learningCacheDataVer {
		learningCacheMu.RUnlock()
		return
	}
	learningCacheMu.RUnlock()

	byWrong := make(map[string][]LearnedCorrection)
	byPK := make(map[string][]LearnedCorrection)
	maxWords := 1
	hotwordSeen := make(map[string]struct{})
	var hotwords []string
	styles := make(map[string]AppStylePrefs)

	if db != nil {
		rows, err := db.Query(`
			SELECT id, wrong_norm, wrong_display, right_text, app_category, prev_word, next_word,
			       count, confidence, auto_apply, source, updated_at
			FROM learned_corrections
			WHERE auto_apply = 1
			ORDER BY confidence DESC, count DESC, id DESC
		`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var c LearnedCorrection
				var autoInt int
				if err := rows.Scan(
					&c.ID, &c.WrongNorm, &c.WrongDisplay, &c.RightText, &c.AppCategory,
					&c.PrevWord, &c.NextWord, &c.Count, &c.Confidence, &autoInt, &c.Source, &c.UpdatedAt,
				); err != nil {
					continue
				}
				c.AutoApply = autoInt != 0
				byWrong[c.WrongNorm] = append(byWrong[c.WrongNorm], c)
				// Index global non-common-word rules by phonetic key so fixing "Shambhwar" -> "Sambhu R"
				// automatically generalizes to phonetically close mishearings like "Shambhoor" / "Shambuar"!
				if len(c.WrongNorm) >= 5 && !isCommonEnglishWord(c.WrongNorm) {
					if pk := phoneticKey(c.WrongNorm); len(pk) >= 3 {
						bucket := pk[:3]
						byPK[bucket] = append(byPK[bucket], c)
					}
				}
				if wc := len(strings.Fields(c.WrongDisplay)); wc > maxWords && wc <= 4 {
					maxWords = wc
				}
				rn := normalizeAlphaNum(c.RightText)
				if len(rn) >= 3 {
					if _, dup := hotwordSeen[rn]; !dup {
						hotwordSeen[rn] = struct{}{}
						hotwords = append(hotwords, c.RightText)
					}
				}
			}
		}

		sRows, sErr := db.Query(`SELECT app_category, metric_key, keep_count, strip_count FROM user_style_profile`)
		if sErr == nil {
			defer sRows.Close()
			for sRows.Next() {
				var cat, key string
				var keepC, stripC int
				if err := sRows.Scan(&cat, &key, &keepC, &stripC); err != nil {
					continue
				}
				if key == "trailing_period" && stripC >= 3 && stripC >= keepC*2 {
					p := styles[cat]
					p.StripTrailingPeriod = true
					styles[cat] = p
				} else if key == "lowercase_opening" && stripC >= 3 && stripC >= keepC*2 {
					p := styles[cat]
					p.LowercaseOpening = true
					styles[cat] = p
				}
			}
		}
	}

	learningCacheMu.Lock()
	learnedByWrongNorm = byWrong
	learnedByPhoneticKey = byPK
	learnedMaxWrongWords = maxWords
	learnedHotwordsCache = hotwords
	learnedStyleCache = styles
	learningCacheDataVer = curVer
	learningCacheLoaded = true
	learningCacheMu.Unlock()
}

// GetLearnedHotwords returns auto-promoted vocabulary from learned user corrections
// for native ASR biasing (Whistle keywords, Parakeet/Conformer Trie, Whisper prompt).
func GetLearnedHotwords() []string {
	ensureLearningCacheLoaded()
	learningCacheMu.RLock()
	defer learningCacheMu.RUnlock()
	if len(learnedHotwordsCache) == 0 {
		return nil
	}
	return append([]string(nil), learnedHotwordsCache...)
}

func getLearnedStyleForApp(appCategory string) AppStylePrefs {
	ensureLearningCacheLoaded()
	learningCacheMu.RLock()
	defer learningCacheMu.RUnlock()
	return learnedStyleCache[appCategory]
}

// UpsertLearnedCorrection records or strengthens a learned correction rule.
func UpsertLearnedCorrection(wrongDisplay, rightText, appCategory, prevWord, nextWord, source string, initialConf float64, instantAuto bool) error {
	if db == nil {
		return sql.ErrConnDone
	}
	wrongDisplay = strings.TrimSpace(wrongDisplay)
	rightText = strings.TrimSpace(rightText)
	wrongNorm := normalizeAlphaNum(wrongDisplay)
	if wrongNorm == "" || rightText == "" {
		return nil
	}
	prevWord = normalizeAlphaNum(prevWord)
	nextWord = normalizeAlphaNum(nextWord)
	now := time.Now().UTC().Format(time.RFC3339)

	var existingID, existingCount, existingAuto int
	var existingRight string
	var existingConf float64
	err := db.QueryRow(`
		SELECT id, right_text, count, confidence, auto_apply
		FROM learned_corrections
		WHERE wrong_norm = ? AND app_category = ? AND prev_word = ? AND next_word = ?
	`, wrongNorm, appCategory, prevWord, nextWord).Scan(&existingID, &existingRight, &existingCount, &existingConf, &existingAuto)

	if err == sql.ErrNoRows {
		autoInt := 0
		if instantAuto {
			autoInt = 1
		}
		_, insErr := db.Exec(`
			INSERT INTO learned_corrections
				(wrong_norm, wrong_display, right_text, app_category, prev_word, next_word, count, confidence, auto_apply, source, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)
		`, wrongNorm, wrongDisplay, rightText, appCategory, prevWord, nextWord, initialConf, autoInt, source, now)
		if insErr == nil {
			invalidateLearningCache()
		}
		return insErr
	}
	if err != nil {
		return err
	}

	// If user consistently maps wrongNorm -> rightText, boost count & confidence and promote to auto_apply.
	newCount := existingCount + 1
	newConf := existingConf + 0.15
	if newConf > 0.99 {
		newConf = 0.99
	}
	newAuto := existingAuto
	if existingRight != rightText {
		// User changed their mind on the preferred target; reset count to 1 with new target
		newCount = 1
		newConf = initialConf
		if instantAuto {
			newAuto = 1
		} else {
			newAuto = 0
		}
	} else if newCount >= 2 || instantAuto {
		newAuto = 1
	}

	_, updErr := db.Exec(`
		UPDATE learned_corrections
		SET right_text = ?, wrong_display = ?, count = ?, confidence = ?, auto_apply = ?, source = ?, updated_at = ?
		WHERE id = ?
	`, rightText, wrongDisplay, newCount, newConf, newAuto, source, now, existingID)
	if updErr == nil {
		invalidateLearningCache()
	}
	return updErr
}

// DisableLearnedCorrectionByID disables auto_apply on a rule (used for negative feedback / auto-unlearn).
func DisableLearnedCorrectionByID(id int) error {
	if db == nil || id <= 0 {
		return nil
	}
	_, err := db.Exec(`UPDATE learned_corrections SET auto_apply = 0, confidence = MAX(0.1, confidence - 0.5), updated_at = ? WHERE id = ?`,
		time.Now().UTC().Format(time.RFC3339), id)
	if err == nil {
		invalidateLearningCache()
	}
	return err
}

// RecordStyleSignal updates per-app style counters (e.g., whether user strips or keeps trailing period in chat).
func RecordStyleSignal(appCategory, metricKey string, stripped bool) {
	if db == nil || appCategory == "" || metricKey == "" {
		return
	}
	keepInc, stripInc := 1, 0
	if stripped {
		keepInc, stripInc = 0, 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.Exec(`
		INSERT INTO user_style_profile (app_category, metric_key, keep_count, strip_count, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(app_category, metric_key) DO UPDATE SET
			keep_count = keep_count + excluded.keep_count,
			strip_count = strip_count + excluded.strip_count,
			updated_at = excluded.updated_at
	`, appCategory, metricKey, keepInc, stripInc, now)
	if err == nil {
		invalidateLearningCache()
	}
}

// GetLearnedCorrections returns all learned rules for display/management in Settings UI.
func GetLearnedCorrections() ([]LearnedCorrection, error) {
	if db == nil {
		return nil, nil
	}
	rows, err := db.Query(`
		SELECT id, wrong_norm, wrong_display, right_text, app_category, prev_word, next_word,
		       count, confidence, auto_apply, source, updated_at
		FROM learned_corrections
		ORDER BY auto_apply DESC, count DESC, updated_at DESC
		LIMIT 250
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LearnedCorrection
	for rows.Next() {
		var c LearnedCorrection
		var autoInt int
		if err := rows.Scan(
			&c.ID, &c.WrongNorm, &c.WrongDisplay, &c.RightText, &c.AppCategory,
			&c.PrevWord, &c.NextWord, &c.Count, &c.Confidence, &autoInt, &c.Source, &c.UpdatedAt,
		); err == nil {
			c.AutoApply = autoInt != 0
			out = append(out, c)
		}
	}
	return out, nil
}

func ToggleLearnedCorrection(id int, enabled bool) error {
	if db == nil {
		return sql.ErrConnDone
	}
	v := 0
	if enabled {
		v = 1
	}
	_, err := db.Exec(`UPDATE learned_corrections SET auto_apply = ?, updated_at = ? WHERE id = ?`,
		v, time.Now().UTC().Format(time.RFC3339), id)
	if err == nil {
		invalidateLearningCache()
	}
	return err
}

func DeleteLearnedCorrection(id int) error {
	if db == nil {
		return sql.ErrConnDone
	}
	_, err := db.Exec(`DELETE FROM learned_corrections WHERE id = ?`, id)
	if err == nil {
		invalidateLearningCache()
	}
	return err
}

func ClearLearnedCorrections() error {
	if db == nil {
		return sql.ErrConnDone
	}
	_, _ = db.Exec(`DELETE FROM user_style_profile`)
	_, err := db.Exec(`DELETE FROM learned_corrections`)
	if err == nil {
		invalidateLearningCache()
	}
	return err
}
