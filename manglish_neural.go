package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
)

//go:embed assets/manglish_lexicon.tsv.gz
var manglishLexiconGZ []byte

//go:embed assets/manglish_seq2seq.bin.gz
var manglishSeq2SeqGZ []byte

var (
	manglishAssetsOnce sync.Once
	manglishHumanLex   map[string][]string
	manglishSeq2Seq    *charSeq2SeqModel
)

type charSeq2SeqModel struct {
	srcVocab int
	tgtVocab int
	emb      int
	encHid   int
	decHid   int
	srcStoi  map[rune]int

	srcEmb  []float32 // [srcVocab, emb]
	encWihF []float32 // [3*encHid, emb]
	encWhhF []float32 // [3*encHid, encHid]
	encBihF []float32 // [3*encHid]
	encBhhF []float32 // [3*encHid]
	encWihB []float32 // [3*encHid, emb]
	encWhhB []float32 // [3*encHid, encHid]
	encBihB []float32 // [3*encHid]
	encBhhB []float32 // [3*encHid]
	bridgeW []float32 // [decHid, 2*encHid]
	bridgeB []float32 // [decHid]
	tgtEmb  []float32 // [tgtVocab, emb]
	attnEnc []float32 // [decHid, 2*encHid]
	attnDec []float32 // [decHid, decHid]
	attnDB  []float32 // [decHid]
	attnV   []float32 // [decHid]
	decWih  []float32 // [3*decHid, emb + 2*encHid]
	decWhh  []float32 // [3*decHid, decHid]
	decBih  []float32 // [3*decHid]
	decBhh  []float32 // [3*decHid]
	outW    []float32 // [tgtVocab, decHid + 2*encHid]
	outB    []float32 // [tgtVocab]
}

func fp16ToFloat32(h uint16) float32 {
	sign := uint32(h>>15) & 1
	exp := uint32(h>>10) & 0x1F
	frac := uint32(h) & 0x3FF
	switch exp {
	case 0:
		if frac == 0 {
			return math.Float32frombits(sign << 31)
		}
		// Subnormal
		f := float32(frac) / 1024.0 * float32(math.Pow(2, -14))
		if sign == 1 {
			return -f
		}
		return f
	case 31:
		if frac == 0 {
			return math.Float32frombits((sign << 31) | 0x7F800000)
		}
		return float32(math.NaN())
	default:
		bits := (sign << 31) | ((exp + 112) << 23) | (frac << 13)
		return math.Float32frombits(bits)
	}
}

func ensureManglishModelsLoaded() {
	manglishAssetsOnce.Do(func() {
		// 1. Load 45k Aksharantar/Dakshina human-typed variant lexicon
		if len(manglishLexiconGZ) > 0 {
			if gz, err := gzip.NewReader(bytes.NewReader(manglishLexiconGZ)); err == nil {
				m := make(map[string][]string, 46000)
				sc := bufio.NewScanner(gz)
				for sc.Scan() {
					line := sc.Text()
					tab := strings.IndexByte(line, '\t')
					if tab <= 0 || tab >= len(line)-1 {
						continue
					}
					ml := line[:tab]
					vars := strings.Split(line[tab+1:], ",")
					if len(vars) > 0 {
						m[ml] = vars
					}
				}
				_ = gz.Close()
				manglishHumanLex = m
			}
		}

		// 2. Load FP16 BiGRU+Attention neural char Seq2Seq model
		if len(manglishSeq2SeqGZ) > 0 {
			if gz, err := gzip.NewReader(bytes.NewReader(manglishSeq2SeqGZ)); err == nil {
				raw, rerr := io.ReadAll(gz)
				_ = gz.Close()
				if rerr == nil {
					if mdl := parseManglishSeq2Seq(raw); mdl != nil {
						manglishSeq2Seq = mdl
						fmt.Printf("[Manglish] Loaded Aksharantar/Dakshina lexicon (%d words) + Neural CharSeq2Seq (%d chars)\n", len(manglishHumanLex), len(mdl.srcStoi))
					}
				}
			}
		}
	})
}

func parseManglishSeq2Seq(data []byte) *charSeq2SeqModel {
	if len(data) < 32 || string(data[0:4]) != "MGL1" {
		return nil
	}
	u32 := func(off int) int { return int(binary.LittleEndian.Uint32(data[off : off+4])) }
	if u32(4) != 1 {
		return nil
	}
	srcV, tgtV, emb, encH, decH := u32(8), u32(12), u32(16), u32(20), u32(24)
	nChars := u32(28)
	off := 32
	if off+nChars*4 > len(data) {
		return nil
	}
	stoi := make(map[rune]int, nChars)
	for i := 0; i < nChars; i++ {
		r := rune(binary.LittleEndian.Uint32(data[off : off+4]))
		stoi[r] = i + 2
		off += 4
	}
	take := func(n int) []float32 {
		if off+n*2 > len(data) {
			return nil
		}
		out := make([]float32, n)
		for i := 0; i < n; i++ {
			bits := binary.LittleEndian.Uint16(data[off : off+2])
			out[i] = fp16ToFloat32(bits)
			off += 2
		}
		return out
	}

	m := &charSeq2SeqModel{
		srcVocab: srcV, tgtVocab: tgtV, emb: emb, encHid: encH, decHid: decH,
		srcStoi: stoi,
		srcEmb:  take(srcV * emb),
		encWihF: take(3 * encH * emb),
		encWhhF: take(3 * encH * encH),
		encBihF: take(3 * encH),
		encBhhF: take(3 * encH),
		encWihB: take(3 * encH * emb),
		encWhhB: take(3 * encH * encH),
		encBihB: take(3 * encH),
		encBhhB: take(3 * encH),
		bridgeW: take(decH * 2 * encH),
		bridgeB: take(decH),
		tgtEmb:  take(tgtV * emb),
		attnEnc: take(decH * 2 * encH),
		attnDec: take(decH * decH),
		attnDB:  take(decH),
		attnV:   take(decH),
		decWih:  take(3 * decH * (emb + 2*encH)),
		decWhh:  take(3 * decH * decH),
		decBih:  take(3 * decH),
		decBhh:  take(3 * decH),
		outW:    take(tgtV * (decH + 2*encH)),
		outB:    take(tgtV),
	}
	if m.outB == nil {
		return nil
	}
	return m
}

func sigmoid32(x float32) float32 {
	return float32(1.0 / (1.0 + math.Exp(float64(-x))))
}

func matvecAdd(w []float32, x []float32, bias []float32, rows, cols int, out []float32) {
	for r := 0; r < rows; r++ {
		var acc float32
		if bias != nil {
			acc = bias[r]
		}
		row := w[r*cols : (r+1)*cols]
		for c := 0; c < cols; c++ {
			acc += row[c] * x[c]
		}
		out[r] = acc
	}
}

func gruStep(x, h, wih, whh, bih, bhh []float32, inDim, hid int, nextH []float32) {
	ih := make([]float32, 3*hid)
	hh := make([]float32, 3*hid)
	matvecAdd(wih, x, bih, 3*hid, inDim, ih)
	matvecAdd(whh, h, bhh, 3*hid, hid, hh)
	for i := 0; i < hid; i++ {
		r := sigmoid32(ih[i] + hh[i])
		z := sigmoid32(ih[hid+i] + hh[hid+i])
		n := float32(math.Tanh(float64(ih[2*hid+i] + r*hh[2*hid+i])))
		nextH[i] = (1.0-z)*n + z*h[i]
	}
}

type seqBeam struct {
	toks  []int
	h     []float32
	score float32
	done  bool
}

// beamDecode runs Beam=4 character decoding on a single normalized Malayalam word,
// returning up to 4 top-scoring natural Romanized Manglish candidates with log-probs.
func (m *charSeq2SeqModel) beamDecode(mlWord string, beamWidth int) ([]string, []float32) {
	runes := []rune(mlWord)
	S := len(runes)
	if S == 0 || S > 36 {
		return nil, nil
	}
	encH := m.encHid
	enc2 := encH * 2
	decH := m.decHid

	// 1. Embed source chars
	embs := make([][]float32, S)
	for t, r := range runes {
		id, ok := m.srcStoi[r]
		if !ok {
			id = 1 // UNK
		}
		embs[t] = m.srcEmb[id*m.emb : (id+1)*m.emb]
	}

	// 2. Bidirectional GRU encoder
	fwd := make([][]float32, S)
	bwd := make([][]float32, S)
	hF := make([]float32, encH)
	for t := 0; t < S; t++ {
		nxt := make([]float32, encH)
		gruStep(embs[t], hF, m.encWihF, m.encWhhF, m.encBihF, m.encBhhF, m.emb, encH, nxt)
		fwd[t] = nxt
		hF = nxt
	}
	hB := make([]float32, encH)
	for t := S - 1; t >= 0; t-- {
		nxt := make([]float32, encH)
		gruStep(embs[t], hB, m.encWihB, m.encWhhB, m.encBihB, m.encBhhB, m.emb, encH, nxt)
		bwd[t] = nxt
		hB = nxt
	}

	encOut := make([][]float32, S)
	encProj := make([][]float32, S)
	for t := 0; t < S; t++ {
		eo := make([]float32, enc2)
		copy(eo[:encH], fwd[t])
		copy(eo[encH:], bwd[t])
		encOut[t] = eo
		ep := make([]float32, decH)
		matvecAdd(m.attnEnc, eo, nil, decH, enc2, ep)
		encProj[t] = ep
	}

	// Bridge initial decoder state: tanh(bridge(concat(fwd[S-1], bwd[0])))
	hCat := make([]float32, enc2)
	copy(hCat[:encH], fwd[S-1])
	copy(hCat[encH:], bwd[0])
	initH := make([]float32, decH)
	matvecAdd(m.bridgeW, hCat, m.bridgeB, decH, enc2, initH)
	for i := range initH {
		initH[i] = float32(math.Tanh(float64(initH[i])))
	}

	// 3. Beam search decoding
	beams := []seqBeam{{toks: []int{1}, h: initH, score: 0}}
	maxSteps := S*2 + 8
	if maxSteps > 38 {
		maxSteps = 38
	}

	decProj := make([]float32, decH)
	attnScores := make([]float32, S)
	ctx := make([]float32, enc2)
	decIn := make([]float32, m.emb+enc2)
	outIn := make([]float32, decH+enc2)
	logits := make([]float32, m.tgtVocab)

	for step := 0; step < maxSteps; step++ {
		allDone := true
		for _, b := range beams {
			if !b.done {
				allDone = false
				break
			}
		}
		if allDone {
			break
		}

		var nextBeams []seqBeam
		for _, b := range beams {
			if b.done {
				nextBeams = append(nextBeams, b)
				continue
			}
			lastTok := b.toks[len(b.toks)-1]
			yEmb := m.tgtEmb[lastTok*m.emb : (lastTok+1)*m.emb]

			// Bahdanau attention
			matvecAdd(m.attnDec, b.h, m.attnDB, decH, decH, decProj)
			maxS := float32(-1e9)
			for t := 0; t < S; t++ {
				var e float32
				ep := encProj[t]
				for j := 0; j < decH; j++ {
					e += m.attnV[j] * float32(math.Tanh(float64(ep[j]+decProj[j])))
				}
				attnScores[t] = e
				if e > maxS {
					maxS = e
				}
			}
			var sumE float32
			for t := 0; t < S; t++ {
				attnScores[t] = float32(math.Exp(float64(attnScores[t] - maxS)))
				sumE += attnScores[t]
			}
			for j := range ctx {
				ctx[j] = 0
			}
			invS := 1.0 / sumE
			for t := 0; t < S; t++ {
				a := attnScores[t] * invS
				eo := encOut[t]
				for j := 0; j < enc2; j++ {
					ctx[j] += a * eo[j]
				}
			}

			copy(decIn[:m.emb], yEmb)
			copy(decIn[m.emb:], ctx)
			nxtH := make([]float32, decH)
			gruStep(decIn, b.h, m.decWih, m.decWhh, m.decBih, m.decBhh, m.emb+enc2, decH, nxtH)

			copy(outIn[:decH], nxtH)
			copy(outIn[decH:], ctx)
			matvecAdd(m.outW, outIn, m.outB, m.tgtVocab, decH+enc2, logits)

			// Log-softmax
			maxL := float32(-1e9)
			for v := 1; v < m.tgtVocab; v++ {
				if logits[v] > maxL {
					maxL = logits[v]
				}
			}
			var sumL float64
			for v := 1; v < m.tgtVocab; v++ {
				sumL += math.Exp(float64(logits[v] - maxL))
			}
			lse := maxL + float32(math.Log(sumL))

			// Pick top beamWidth tokens (skip PAD=0 and BOS=1)
			type candTok struct {
				id int
				lp float32
			}
			cands := make([]candTok, 0, m.tgtVocab-2)
			for v := 2; v < m.tgtVocab; v++ {
				cands = append(cands, candTok{v, logits[v] - lse})
			}
			sort.Slice(cands, func(i, j int) bool { return cands[i].lp > cands[j].lp })
			k := beamWidth
			if k > len(cands) {
				k = len(cands)
			}
			for _, ct := range cands[:k] {
				nt := make([]int, len(b.toks)+1)
				copy(nt, b.toks)
				nt[len(b.toks)] = ct.id
				nextBeams = append(nextBeams, seqBeam{
					toks:  nt,
					h:     nxtH,
					score: b.score + ct.lp,
					done:  ct.id == 2,
				})
			}
		}

		sort.Slice(nextBeams, func(i, j int) bool {
			li := float32(max(1, len(nextBeams[i].toks)-1))
			lj := float32(max(1, len(nextBeams[j].toks)-1))
			return nextBeams[i].score/li > nextBeams[j].score/lj
		})
		if len(nextBeams) > beamWidth {
			nextBeams = nextBeams[:beamWidth]
		}
		beams = nextBeams
	}

	words := make([]string, 0, len(beams))
	scores := make([]float32, 0, len(beams))
	seen := make(map[string]bool, len(beams))
	for _, b := range beams {
		var sb strings.Builder
		for _, id := range b.toks {
			if id >= 3 && id < 29 {
				sb.WriteByte(byte('a' + id - 3))
			}
		}
		w := sb.String()
		if w == "" || seen[w] {
			continue
		}
		seen[w] = true
		words = append(words, w)
		scores = append(scores, b.score/float32(max(1, len(w))))
	}
	return words, scores
}

// rankManglishCandidates selects the best natural Manglish spelling from top-K human/neural
// candidates using the user's personal typing accent (ManglishStyle).
func rankManglishCandidates(cands []string, baseScores []float32, style ManglishStyle) string {
	if len(cands) == 0 {
		return ""
	}
	bestIdx := 0
	bestScore := float32(-1e9)
	for i, w := range cands {
		s := float32(0)
		if i < len(baseScores) {
			s = baseScores[i]
		} else {
			// Lexicon rank prior (rank 0 is most frequent human spelling)
			s = -0.18 * float32(i)
		}
		// Count doubled long vowels (aa/ee/oo/uu)
		dblA := strings.Count(w, "aa")
		if style.DoubleLongA {
			s += 0.12 * float32(dblA)
		} else {
			s -= 0.14 * float32(dblA)
		}
		// Trailing -u accent preference (excluding naturally -u ending verbs like cheythu/varunnu/paranju)
		if len(w) >= 4 && strings.HasSuffix(w, "u") &&
			!strings.HasSuffix(w, "nnu") && !strings.HasSuffix(w, "thu") &&
			!strings.HasSuffix(w, "nju") && !strings.HasSuffix(w, "ndu") &&
			!strings.HasSuffix(w, "chu") && !strings.HasSuffix(w, "ttu") {
			if style.DropTrailingU {
				s -= 0.12
			} else {
				s += 0.12
			}
		}
		if style.SingleFinalK {
			if strings.HasSuffix(w, "kk") {
				s -= 0.10
			} else if strings.HasSuffix(w, "k") {
				s += 0.08
			}
		}
		if s > bestScore {
			bestScore = s
			bestIdx = i
		}
	}
	return cands[bestIdx]
}
