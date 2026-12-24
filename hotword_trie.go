package main

import (
	"strings"
)

type hotwordTrieNode struct {
	children map[int]int
	isEnd    bool
}

// hotwordTrie implements a lightweight token-prefix Trie for shallow-fusion
// logit biasing during Parakeet TDT and Conformer CTC decoding.
// Lookup cost is O(branching_factor) (~10 ns/step) with zero tensor mutation.
type hotwordTrie struct {
	nodes []hotwordTrieNode
}

func newHotwordTrie() *hotwordTrie {
	return &hotwordTrie{
		nodes: []hotwordTrieNode{{children: make(map[int]int)}},
	}
}

func (t *hotwordTrie) insert(tokenIDs []int) {
	if len(tokenIDs) == 0 {
		return
	}
	curr := 0
	for _, id := range tokenIDs {
		next, ok := t.nodes[curr].children[id]
		if !ok {
			next = len(t.nodes)
			t.nodes[curr].children[id] = next
			t.nodes = append(t.nodes, hotwordTrieNode{children: make(map[int]int)})
		}
		curr = next
	}
	t.nodes[curr].isEnd = true
}

// step advances the active Trie node on an emitted token ID.
// If the token does not continue the current prefix, it falls back to checking root.
func (t *hotwordTrie) step(currNode int, tokID int) int {
	if t == nil || len(t.nodes) == 0 {
		return 0
	}
	if currNode >= 0 && currNode < len(t.nodes) {
		if next, ok := t.nodes[currNode].children[tokID]; ok {
			return next
		}
	}
	if currNode != 0 {
		if next, ok := t.nodes[0].children[tokID]; ok {
			return next
		}
	}
	return 0
}

// applyBoost checks whether any Trie child at currNode (or root) beats the current
// argmax token once a calibrated shallow-fusion logit bonus is applied.
// Continuation tokens (mid-word) get a stronger boost (+2.4) than initial tokens (+1.2)
// so common words are never falsely hijacked.
func (t *hotwordTrie) applyBoost(currNode int, logits []float32, vocabLimit int, bestTok int, bestVal float32) (int, float32) {
	if t == nil || len(t.nodes) <= 1 {
		return bestTok, bestVal
	}
	// 1. Continuation boost when already inside a hotword prefix
	if currNode > 0 && currNode < len(t.nodes) {
		const contBoost = float32(2.4)
		for tokID := range t.nodes[currNode].children {
			if tokID >= 0 && tokID < vocabLimit && tokID < len(logits) {
				if v := logits[tokID] + contBoost; v > bestVal {
					bestVal = v
					bestTok = tokID
				}
			}
		}
	}
	// 2. Gentle root-start boost for hotword initial subwords
	const rootBoost = float32(1.2)
	for tokID := range t.nodes[0].children {
		if tokID >= 0 && tokID < vocabLimit && tokID < len(logits) {
			if v := logits[tokID] + rootBoost; v > bestVal {
				bestVal = v
				bestTok = tokID
			}
		}
	}
	return bestTok, bestVal
}

// tokenizeWordGreedy greedily segments a word into SentencePiece token IDs using
// longest-piece matching against pieceToID (supports "▁" word-initial marker).
func tokenizeWordGreedy(word string, pieceToID map[string]int) []int {
	if word == "" || len(pieceToID) == 0 {
		return nil
	}
	// SentencePiece represents spaces as "▁" (U+2581)
	s := "▁" + strings.ReplaceAll(strings.TrimSpace(word), " ", "▁")
	runes := []rune(s)
	var ids []int
	for i := 0; i < len(runes); {
		matched := false
		maxEnd := len(runes)
		if i+16 < maxEnd {
			maxEnd = i + 16
		}
		for end := maxEnd; end > i; end-- {
			cand := string(runes[i:end])
			if id, ok := pieceToID[cand]; ok {
				ids = append(ids, id)
				i = end
				matched = true
				break
			}
		}
		if !matched {
			// Try lowercase fallback for the single rune
			if id, ok := pieceToID[strings.ToLower(string(runes[i:i+1]))]; ok {
				ids = append(ids, id)
				i++
			} else {
				return nil
			}
		}
	}
	return ids
}

// buildParakeetHotwordTrie builds a Trie from hotwords using Parakeet's vocab map.
func buildParakeetHotwordTrie(hotwords []string, vocab *parakeetVocab) *hotwordTrie {
	if len(hotwords) == 0 || vocab == nil || len(vocab.pieceToID) == 0 {
		return nil
	}
	trie := newHotwordTrie()
	inserted := 0
	for _, w := range hotwords {
		w = strings.TrimSpace(w)
		if len(w) < 3 || len(w) > 40 {
			continue
		}
		if ids := tokenizeWordGreedy(w, vocab.pieceToID); len(ids) > 0 {
			trie.insert(ids)
			inserted++
		}
		// Also insert lowercase form if mixed case
		if low := strings.ToLower(w); low != w {
			if ids := tokenizeWordGreedy(low, vocab.pieceToID); len(ids) > 0 {
				trie.insert(ids)
				inserted++
			}
		}
		if inserted >= 128 {
			break
		}
	}
	if inserted == 0 {
		return nil
	}
	return trie
}
