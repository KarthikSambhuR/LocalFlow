package main

import (
	"fmt"
	"slices"
	"strings"

	ort "github.com/yalue/onnxruntime_go"
)

// The three published ONNX interfaces share a tokenizer, but their caches
// and token layouts are incompatible. Keep all tensor ownership per segment.
type indicDecoderState struct {
	encoder   map[string]ort.Value
	cache     map[string]ort.Value
	inputs    []ort.Value
	outputs   []ort.Value
	scoresBuf []float32
	consumed  int
}

func indicLoopLength(ids []int) int {
	for n := 1; n <= 8 && n*3 <= len(ids); n++ {
		tail := ids[len(ids)-3*n:]
		if slices.Equal(tail[:2*n], tail[n:]) {
			return n
		}
	}
	return 0
}

func destroyIndicValues(values map[string]ort.Value) {
	for _, v := range values {
		if v != nil {
			v.Destroy()
		}
	}
}

func (s *indicDecoderState) step(ids []int64) ([]float32, error) {
	if len(s.inputs) != len(indicDecIns) {
		s.inputs = make([]ort.Value, len(indicDecIns))
	}
	if len(s.outputs) != len(indicDecOuts) {
		s.outputs = make([]ort.Value, len(indicDecOuts))
	}
	inputs := s.inputs
	outputs := s.outputs
	for i := range outputs {
		outputs[i] = nil
	}
	var token ort.Value
	defer func() {
		if token != nil {
			token.Destroy()
		}
	}()
	var err error
	for i, info := range indicDecIns {
		name := info.Name
		switch {
		case name == "input_ids":
			feed := ids
			if _, ok := s.encoder["cross_kv"]; ok {
				feed = ids[s.consumed:]
			}
			token, err = ort.NewTensor(ort.NewShape(1, int64(len(feed))), feed)
			inputs[i] = token
		case name == "decoder_input_ids":
			token, err = ort.NewTensor(ort.NewShape(1, 2), []int32{int32(ids[len(ids)-1]), int32(len(ids) - 1)})
			inputs[i] = token
		case name == "encoder_hidden_states":
			inputs[i] = s.encoder["hidden_states"]
		case name == "past_kv" || strings.HasPrefix(name, "decoder_mems_list_"):
			if s.cache[name] == nil {
				shape := ort.NewShape(1, 0, 1024)
				if name == "past_kv" {
					shape = ort.NewShape(24, 2, 8, 0, 128)
				}
				t, e := ort.NewEmptyTensor[float32](shape)
				if e != nil {
					return nil, e
				}
				s.cache[name] = t
			}
			inputs[i] = s.cache[name]
		default:
			inputs[i] = s.encoder[name]
		}
		if err != nil {
			return nil, err
		}
		if inputs[i] == nil {
			return nil, fmt.Errorf("missing Indic decoder input %s", name)
		}
	}

	defer func() {
		for i, v := range outputs {
			if v != nil {
				v.Destroy()
				outputs[i] = nil
			}
		}
	}()
	if err := indicDecoder.Run(inputs, outputs); err != nil {
		return nil, fmt.Errorf("Indic decoder at token %d: %w", len(ids), err)
	}
	var scores []float32
	for i, info := range indicDecOuts {
		name := info.Name
		if name == "logits" {
			t, ok := outputs[i].(*ort.Tensor[float32])
			if !ok {
				return nil, fmt.Errorf("expected float Indic logits")
			}
			data := t.GetData()
			width := indicVocabData.size
			if width <= 0 || len(data) < width || len(data)%width != 0 {
				return nil, fmt.Errorf("Indic vocabulary/logits mismatch: %d/%d", width, len(data))
			}
			if cap(s.scoresBuf) < width {
				s.scoresBuf = make([]float32, width)
			}
			s.scoresBuf = s.scoresBuf[:width]
			copy(s.scoresBuf, data[len(data)-width:])
			scores = s.scoresBuf
			continue
		}
		if name == "present_kv" {
			name = "past_kv"
		} else {
			name = strings.TrimPrefix(name, "next_")
		}
		if old := s.cache[name]; old != nil {
			old.Destroy()
			s.cache[name] = outputs[i]
			outputs[i] = nil
		}
	}
	if len(scores) == 0 {
		return nil, fmt.Errorf("missing Indic logits")
	}
	s.consumed = len(ids)
	return scores, nil
}

func decodeIndicGraph(cfg Config, enc map[string]ort.Value, frames int) (string, error) {
	s := indicDecoderState{encoder: enc, cache: make(map[string]ort.Value)}
	defer destroyIndicValues(s.cache)
	predict := func(ids []int64) ([]float32, error) {
		// Flex FP32 accepts just one [token, position] pair per call.
		if enc["enc_states"] != nil {
			for s.consumed+1 < len(ids) {
				if _, err := s.step(ids[:s.consumed+1]); err != nil {
					return nil, err
				}
			}
		}
		return s.step(ids)
	}
	seq, err := indicPrompt(indicVocabData, cfg.IndicTranscribeMode, cfg.IndicTranscribeLanguage, predict)
	if err != nil {
		return "", err
	}
	var generated []int
	for i := 0; i < (frames+7)/8+10; i++ {
		scores, err := predict(seq)
		if err != nil {
			return "", err
		}
		next := argmaxFloat32(scores)
		if next == indicVocabData.eosID || next == indicVocabData.padID || next == 1 {
			break
		}
		generated = append(generated, next)
		if n := indicLoopLength(generated); n > 0 {
			generated = generated[:len(generated)-2*n]
			break
		}
		seq = append(seq, int64(next))
	}
	return decodeIndicTokens(indicVocabData, generated), nil
}
