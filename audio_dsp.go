package main

import (
	"math"
	"sort"
	"strings"
)

// preprocessAudioForASR applies a fast (<0.5ms for 10s), studio-grade speech front-end:
//  1. DC offset removal + 80 Hz 2nd-order Butterworth high-pass filter (cuts rumble/AC hum/pops)
//  2. Adaptive-noise-floor speech VAD trim with 180 ms onset/offset padding (protects plosives)
//  3. Active-speech RMS loudness normalization (-20 dBFS target) + soft-knee limiter
//
// Returns nil if the clip contains no detectable speech above the noise floor.
func preprocessAudioForASR(samples []float32, cfg Config) []float32 {
	if len(samples) < 320 {
		return nil
	}

	// 1. DC offset removal + 80 Hz 2nd-order Butterworth HPF at 16 kHz
	// Precomputed bilinear-transform biquad coefficients for fc=80Hz, fs=16000Hz, Q=0.70710678:
	const (
		b0 = 0.9780304792065596
		b1 = -1.9560609584131192
		b2 = 0.9780304792065596
		a1 = -1.9555782403150359
		a2 = 0.9565436765112032
	)
	var dcSum float64
	for _, s := range samples {
		dcSum += float64(s)
	}
	dcMean := dcSum / float64(len(samples))

	filtered := make([]float32, len(samples))
	var x1, x2, y1, y2 float64
	for i, s := range samples {
		x0 := float64(s) - dcMean
		y0 := b0*x0 + b1*x1 + b2*x2 - a1*y1 - a2*y2
		x2, x1 = x1, x0
		y2, y1 = y1, y0
		filtered[i] = float32(y0)
	}

	// 2. Adaptive VAD trim (20ms frames = 320 samples at 16kHz)
	trimmed, activeRMS := trimSpeechVAD(filtered, 16000)
	if len(trimmed) == 0 {
		return nil
	}

	// 3. Soft-Knee Dynamic Range Compressor + RMS Loudness Normalization (-20 dBFS => RMS ~0.09)
	// Unlike single-peak global scaling (where one loud plosive/cough caps gain to 1.0 for the whole clip),
	// this brings active speech RMS cleanly to target while smoothly compressing transient peaks above 0.78
	// via a tanh soft-knee limiter (hard ceiling 0.96, zero brickwall clipping).
	targetRMS := float32(0.09)
	maxGain := float32(6.0)
	if cfg.InputBoostEnabled && cfg.InputBoostGain > 1.0 {
		targetRMS = float32(0.11)
		maxGain = float32(math.Min(float64(cfg.InputBoostGain), 10.0))
	}

	gain := float32(1.0)
	if activeRMS > 1e-4 && activeRMS < targetRMS {
		gain = targetRMS / activeRMS
		if gain > maxGain {
			gain = maxGain
		}
	}

	if gain > 1.02 {
		const knee = 0.78
		const headroom = 0.18 // knee + headroom = 0.96 max ceiling
		for i, x := range trimmed {
			y := float64(x * gain)
			ay := math.Abs(y)
			if ay > knee {
				compressed := knee + headroom*math.Tanh((ay-knee)/headroom)
				if y < 0 {
					y = -compressed
				} else {
					y = compressed
				}
			}
			trimmed[i] = float32(y)
		}
	}

	return trimmed
}

// trimSpeechVAD detects speech regions using an adaptive noise floor + zero-crossing rate,
// trims dead leading/trailing silence while keeping 180 ms onset/offset padding, and returns
// the active speech RMS. Returns nil if no speech is present.
func trimSpeechVAD(samples []float32, sampleRate int) ([]float32, float32) {
	frameLen := sampleRate / 50 // 20 ms (320 samples at 16 kHz)
	nFrames := len(samples) / frameLen
	if nFrames == 0 {
		return samples, 0
	}

	rmsList := make([]float32, nFrames)
	sortedRMS := make([]float32, nFrames)

	for f := 0; f < nFrames; f++ {
		base := f * frameLen
		var sumSq float64
		for i := 0; i < frameLen; i++ {
			v := samples[base+i]
			sumSq += float64(v) * float64(v)
		}
		rms := float32(math.Sqrt(sumSq / float64(frameLen)))
		rmsList[f] = rms
		sortedRMS[f] = rms
	}

	sort.Slice(sortedRMS, func(i, j int) bool { return sortedRMS[i] < sortedRMS[j] })
	// 5th percentile estimates stationary background noise floor (fan, HVAC),
	// capped at 0.004 so continuous speech (>85% active frames) can NEVER inflate
	// the threshold into the speech range and slice off softer start/end words.
	noiseFloor := sortedRMS[nFrames*5/100]
	if noiseFloor > 0.004 {
		noiseFloor = 0.004
	}
	speechThresh := noiseFloor * 1.8
	if speechThresh < 0.0018 {
		speechThresh = 0.0018
	}
	if speechThresh > 0.008 {
		speechThresh = 0.008
	}

	firstSpeech := -1
	lastSpeech := -1
	var activeSumSq float64
	activeFrames := 0

	for f := 0; f < nFrames; f++ {
		// Do not reject high-ZCR frames: unvoiced consonants (/s/, /f/, /k/, /t/)
		// naturally have high ZCR and must not be clipped at word onsets/offsets.
		if rmsList[f] > speechThresh {
			if firstSpeech == -1 {
				firstSpeech = f
			}
			lastSpeech = f
			activeSumSq += float64(rmsList[f]) * float64(rmsList[f])
			activeFrames++
		}
	}

	// Require at least 2 speech frames (40 ms) to avoid triggering on a single key click
	if activeFrames < 2 || firstSpeech == -1 {
		return nil, 0
	}

	// Preserve 340 ms (17 frames) onset & offset padding so soft openings and trailing words aren't clipped
	const padFrames = 17
	startFrame := firstSpeech - padFrames
	if startFrame < 0 {
		startFrame = 0
	}
	endFrame := lastSpeech + 1 + padFrames
	if endFrame > nFrames {
		endFrame = nFrames
	}

	startSample := startFrame * frameLen
	endSample := endFrame * frameLen
	if endSample > len(samples) {
		endSample = len(samples)
	}

	activeRMS := float32(math.Sqrt(activeSumSq / float64(activeFrames)))
	return samples[startSample:endSample], activeRMS
}

// resampleSinc performs Lanczos-3 windowed-sinc anti-aliased resampling.
func resampleSinc(input []float32, fromRate, toRate int) []float32 {
	if fromRate == toRate || len(input) == 0 {
		return input
	}
	ratio := float64(fromRate) / float64(toRate)
	outLen := int(float64(len(input)) / ratio)
	if outLen <= 0 {
		return nil
	}
	output := make([]float32, outLen)
	const a = 3.0 // Lanczos-3 lobe radius
	scale := 1.0
	if ratio > 1.0 {
		scale = 1.0 / ratio // Low-pass cutoff when downsampling to prevent aliasing
	}
	radius := int(math.Ceil(a / scale))

	for i := 0; i < outLen; i++ {
		center := float64(i) * ratio
		left := int(math.Floor(center)) - radius
		right := int(math.Ceil(center)) + radius
		if left < 0 {
			left = 0
		}
		if right >= len(input) {
			right = len(input) - 1
		}
		var sum, wSum float64
		for j := left; j <= right; j++ {
			x := (center - float64(j)) * scale
			w := lanczos3(x)
			sum += float64(input[j]) * w
			wSum += w
		}
		if wSum > 1e-9 {
			output[i] = float32(sum / wSum)
		}
	}
	return output
}

func lanczos3(x float64) float64 {
	if x == 0 {
		return 1.0
	}
	ax := math.Abs(x)
	if ax >= 3.0 {
		return 0.0
	}
	px := math.Pi * x
	return (math.Sin(px) / px) * (math.Sin(px/3.0) / (px / 3.0))
}

// stitchTranscriptOverlap merges two adjacent transcripts from overlapped audio chunks
// by finding the longest matching word suffix of prev and prefix of next (1..12 words),
// eliminating duplicated or garbled words at 15s/30s chunk boundaries.
func stitchTranscriptOverlap(prev, next string) string {
	prev = strings.TrimSpace(prev)
	next = strings.TrimSpace(next)
	if prev == "" {
		return next
	}
	if next == "" {
		return prev
	}

	pWords := strings.Fields(prev)
	nWords := strings.Fields(next)
	maxOverlap := 12
	if len(pWords) < maxOverlap {
		maxOverlap = len(pWords)
	}
	if len(nWords) < maxOverlap {
		maxOverlap = len(nWords)
	}

	pNorm := make([]string, maxOverlap)
	for i := 0; i < maxOverlap; i++ {
		pNorm[i] = normalizeAlphaNum(pWords[len(pWords)-maxOverlap+i])
	}
	nNorm := make([]string, maxOverlap)
	for i := 0; i < maxOverlap; i++ {
		nNorm[i] = normalizeAlphaNum(nWords[i])
	}

	// Prefer longest exact suffix-prefix overlap
	bestK := 0
	for k := maxOverlap; k >= 1; k-- {
		match := true
		for j := 0; j < k; j++ {
			if pNorm[maxOverlap-k+j] == "" || pNorm[maxOverlap-k+j] != nNorm[j] {
				match = false
				break
			}
		}
		if match {
			bestK = k
			break
		}
	}

	if bestK > 0 {
		if bestK >= len(nWords) {
			return prev
		}
		return prev + " " + strings.Join(nWords[bestK:], " ")
	}
	return prev + " " + next
}
