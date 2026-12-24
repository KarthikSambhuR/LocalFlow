package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/gen2brain/malgo"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// SpeakerVoiceProfile tracks the acoustic characteristics of an unidentified loopback speaker.
type SpeakerVoiceProfile struct {
	SpeakerID       string
	AverageCentroid float64
	AverageEnergy   float64
	ZeroCrossRate   float64
	SampleCount     int
}

// SpeechSegment represents an audio segment ready for speech recognition.
type SpeechSegment struct {
	MeetingID string
	Speaker   string
	StartMs   int64
	EndMs     int64
	Samples   []float32
}

// MeetingEngine manages dual-channel recording (Mic + WASAPI Loopback),
// VAD turn segmentation, speaker attribution, and meeting transcription.
type MeetingEngine struct {
	ctx          context.Context
	mutex        sync.Mutex
	isRecording  bool
	meetingID    string
	title        string
	startTime    time.Time
	micDevice    *malgo.Device
	loopbackDev  *malgo.Device
	malgoCtx     *malgo.AllocatedContext
	segmentQueue chan SpeechSegment
	workerStop   chan struct{}
	workerDone   chan struct{}
	stopping     bool
	flushCapture func()
	allSegments  []MeetingSegment
	micPCMPath   string
	sysPCMPath   string
	micPCMFile   *os.File
	sysPCMFile   *os.File
	micPCMBuf    *bufio.Writer
	sysPCMBuf    *bufio.Writer
	micPCMMu     sync.Mutex
	sysPCMMu     sync.Mutex

	// Loopback speaker clustering
	speakerProfiles []SpeakerVoiceProfile
	nextSpeakerNum  int

	// Acoustic Echo Cancellation (AEC) State
	recentSysAudio []float32
	recentSysRms   float32
	sysRmsMutex    sync.RWMutex
}

var globalMeetingEngine *MeetingEngine
var meetingEngineOnce sync.Once

func GetMeetingEngine() *MeetingEngine {
	meetingEngineOnce.Do(func() {
		globalMeetingEngine = &MeetingEngine{
			nextSpeakerNum: 2, // Speaker 1 is reserved for "You" (Microphone)
		}
	})
	return globalMeetingEngine
}

func (m *MeetingEngine) SetContext(ctx context.Context) {
	m.ctx = ctx
}

func (m *MeetingEngine) IsRecording() bool {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	return m.isRecording
}

// computeAcousticFeatures computes Spectral Centroid, Energy RMS, and Zero Crossing Rate
// for acoustic voice clustering on the loopback channel.
func computeAcousticFeatures(samples []float32, sampleRate int) (float64, float64, float64) {
	if len(samples) == 0 {
		return 0, 0, 0
	}

	var sumSq float64
	var zcrCount int
	for i := 0; i < len(samples); i++ {
		sumSq += float64(samples[i] * samples[i])
		if i > 0 && ((samples[i] >= 0 && samples[i-1] < 0) || (samples[i] < 0 && samples[i-1] >= 0)) {
			zcrCount++
		}
	}
	rms := math.Sqrt(sumSq / float64(len(samples)))
	zcr := float64(zcrCount) / float64(len(samples))

	// Approximate spectral centroid using frame differences
	var weightedDiff float64
	var diffNorm float64
	for i := 1; i < len(samples); i++ {
		diff := math.Abs(float64(samples[i] - samples[i-1]))
		weightedDiff += diff * float64(i)
		diffNorm += diff
	}
	centroid := 0.0
	if diffNorm > 1e-6 {
		centroid = (weightedDiff / diffNorm) / float64(len(samples))
	}

	return centroid, rms, zcr
}

// NotifyExtensionSpeaker registers an active participant identified by the browser extension
func (m *MeetingEngine) NotifyExtensionSpeaker(speakerName string) {
	if strings.TrimSpace(speakerName) == "" {
		return
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()
	for _, p := range m.speakerProfiles {
		if p.SpeakerID == speakerName {
			return
		}
	}
	m.speakerProfiles = append(m.speakerProfiles, SpeakerVoiceProfile{
		SpeakerID:   speakerName,
		SampleCount: 1,
	})
}

// attributeLoopbackSpeaker assigns a speaker name to loopback audio segments.
// When browser companion or Google Meet is active, it strictly attributes to the detected participant name
// without erroneously splitting the single conversation into multiple random speakers.
func (m *MeetingEngine) attributeLoopbackSpeaker(samples []float32) string {
	// 1. If extension detected an active participant name, ALWAYS use that exact name!
	if extSpeaker := GetExtensionLoopbackSpeaker(); extSpeaker != "" {
		return extSpeaker
	}

	globalExtensionServer.mutex.Lock()
	connected := globalExtensionServer.activeClient != nil
	globalExtensionServer.mutex.Unlock()
	if connected {
		return "Remote Speaker"
	}
	m.mutex.Lock()
	defer m.mutex.Unlock()

	// 3. Fallback: Pure audio clustering when recording standalone apps without companion
	centroid, rms, zcr := computeAcousticFeatures(samples, 16000)

	// If only 1 remote speaker profile exists so far, be very conservative about creating another:
	// A single person talking naturally varies pitch and energy, and shouldn't be split.
	if len(m.speakerProfiles) == 0 {
		newSpeaker := fmt.Sprintf("Speaker %d", m.nextSpeakerNum)
		m.nextSpeakerNum++
		m.speakerProfiles = append(m.speakerProfiles, SpeakerVoiceProfile{
			SpeakerID:       newSpeaker,
			AverageCentroid: centroid,
			AverageEnergy:   rms,
			ZeroCrossRate:   zcr,
			SampleCount:     1,
		})
		return newSpeaker
	}

	bestMatch := ""
	minDist := math.MaxFloat64
	for i := range m.speakerProfiles {
		p := &m.speakerProfiles[i]
		dCentroid := (p.AverageCentroid - centroid) * 2.0
		dZCR := (p.ZeroCrossRate - zcr) * 1.5
		dist := math.Sqrt(dCentroid*dCentroid + dZCR*dZCR)
		if dist < minDist {
			minDist = dist
			bestMatch = p.SpeakerID
		}
	}

	// Use a forgiving clustering threshold (0.42 instead of 0.18) to avoid splitting the same person
	const voiceClusterThreshold = 0.42
	if bestMatch != "" && minDist < voiceClusterThreshold {
		for i := range m.speakerProfiles {
			if m.speakerProfiles[i].SpeakerID == bestMatch {
				p := &m.speakerProfiles[i]
				p.AverageCentroid = (p.AverageCentroid*float64(p.SampleCount) + centroid) / float64(p.SampleCount+1)
				p.AverageEnergy = (p.AverageEnergy*float64(p.SampleCount) + rms) / float64(p.SampleCount+1)
				p.ZeroCrossRate = (p.ZeroCrossRate*float64(p.SampleCount) + zcr) / float64(p.SampleCount+1)
				p.SampleCount++
				break
			}
		}
		return bestMatch
	}

	// If only 1 remote speaker profile exists and minDist is moderate, stick to it!
	if len(m.speakerProfiles) == 1 && minDist < 0.65 {
		return m.speakerProfiles[0].SpeakerID
	}

	newSpeaker := fmt.Sprintf("Speaker %d", m.nextSpeakerNum)
	m.nextSpeakerNum++
	m.speakerProfiles = append(m.speakerProfiles, SpeakerVoiceProfile{
		SpeakerID:       newSpeaker,
		AverageCentroid: centroid,
		AverageEnergy:   rms,
		ZeroCrossRate:   zcr,
		SampleCount:     1,
	})
	return newSpeaker
}

// StartRecording initializes both mic capture and WASAPI loopback capture streams.
func (m *MeetingEngine) StartRecording(title string) (string, error) {
	m.mutex.Lock()
	started := false
	defer func() {
		// Device shutdown waits for callbacks, which also acquire m.mutex.
		if !started {
			m.stopping = true
		}
		m.mutex.Unlock()
		if !started {
			if m.micDevice != nil {
				_ = m.micDevice.Stop()
				m.micDevice.Uninit()
				m.micDevice = nil
			}
			if m.loopbackDev != nil {
				_ = m.loopbackDev.Stop()
				m.loopbackDev.Uninit()
				m.loopbackDev = nil
			}
			if m.malgoCtx != nil {
				_ = m.malgoCtx.Uninit()
				m.malgoCtx.Free()
				m.malgoCtx = nil
			}
			m.mutex.Lock()
			m.stopping = false
			m.mutex.Unlock()
		}
	}()

	if m.isRecording || m.stopping {
		started = true
		return m.meetingID, fmt.Errorf("a meeting is already being recorded")
	}

	if title == "" {
		title = fmt.Sprintf("Meeting %s", time.Now().Format("Jan 02, 15:04"))
	}

	m.meetingID = fmt.Sprintf("meet_%d", time.Now().UnixNano())
	m.title = title
	m.startTime = time.Now()
	m.allSegments = nil
	m.speakerProfiles = nil
	m.nextSpeakerNum = 2

	cfg := loadConfig()
	meetingsDir := filepath.Join(getDataDir(cfg), "meetings")
	_ = os.MkdirAll(meetingsDir, 0755)
	m.micPCMPath = filepath.Join(meetingsDir, m.meetingID+"_mic.pcm")
	m.sysPCMPath = filepath.Join(meetingsDir, m.meetingID+"_sys.pcm")
	if f, fErr := os.Create(m.micPCMPath); fErr == nil {
		m.micPCMFile = f
		m.micPCMBuf = bufio.NewWriterSize(f, 65536)
	}
	if f, fErr := os.Create(m.sysPCMPath); fErr == nil {
		m.sysPCMFile = f
		m.sysPCMBuf = bufio.NewWriterSize(f, 65536)
	}

	m.segmentQueue = make(chan SpeechSegment, 256)
	m.workerStop = make(chan struct{})
	m.workerDone = make(chan struct{})
	m.recentSysRms = 0

	// Insert initial meeting row into database
	if err := InsertMeeting(Meeting{
		ID:              m.meetingID,
		Title:           m.title,
		CreatedAt:       m.startTime.Format(time.RFC3339),
		DurationSeconds: 0,
	}); err != nil {
		return "", fmt.Errorf("failed to save meeting: %w", err)
	}

	mctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		return "", fmt.Errorf("failed to init audio context: %w", err)
	}
	m.malgoCtx = mctx

	// 1. Setup Microphone Device
	micConfig := malgo.DefaultDeviceConfig(malgo.Capture)
	micConfig.Capture.Format = malgo.FormatF32
	micConfig.Capture.Channels = 1
	micConfig.SampleRate = 16000

	if cfg.ActiveMicrophone != "" && cfg.ActiveMicrophone != "Default" {
		devices, err := mctx.Devices(malgo.Capture)
		if err == nil {
			for _, info := range devices {
				if info.Name() == cfg.ActiveMicrophone {
					micConfig.Capture.DeviceID = info.ID.Pointer()
					break
				}
			}
		}
	}

	// VAD buffers for mic
	var micBuf []float32
	var micSpeechStartMs int64 = -1
	var micSilenceCount int = 0
	const silenceCutoffSamples = 16000 * 600 / 1000
	const baseEnergyThreshold = 0.0015

	var lastMicLevelEmit time.Time
	var micEncScratch []byte
	onMicData := func(pOutput, pInput []byte, frameCount uint32) {
		if frameCount == 0 || len(pInput) == 0 {
			return
		}
		samples := (*[1 << 30]float32)(unsafe.Pointer(&pInput[0]))[:frameCount]
		now := time.Now()
		nowMs := now.Sub(m.startTime).Milliseconds()

		// Calculate volume level for UI
		var sum float32
		for _, s := range samples {
			sum += s * s
		}
		rms := float32(math.Sqrt(float64(sum / float32(len(samples)))))
		if m.ctx != nil && now.Sub(lastMicLevelEmit) >= 33*time.Millisecond {
			lastMicLevelEmit = now
			wailsRuntime.EventsEmit(m.ctx, "meeting-level-mic", rms*100)
		}

		// Stream int16 PCM directly to disk buffer instead of holding unbounded float32 in RAM.
		if m.micPCMBuf != nil {
			need := len(samples) * 2
			if cap(micEncScratch) < need {
				micEncScratch = make([]byte, need)
			}
			micEncScratch = micEncScratch[:need]
			for i, s := range samples {
				if s > 1.0 {
					s = 1.0
				} else if s < -1.0 {
					s = -1.0
				}
				binary.LittleEndian.PutUint16(micEncScratch[i*2:i*2+2], uint16(int16(s*32767.0)))
			}
			m.micPCMMu.Lock()
			if m.micPCMBuf != nil {
				_, _ = m.micPCMBuf.Write(micEncScratch)
			}
			m.micPCMMu.Unlock()
		}

		m.sysRmsMutex.RLock()
		activeSysRms := m.recentSysRms
		m.sysRmsMutex.RUnlock()

		// Acoustic Echo Cancellation (AEC):
		// Only reject as speaker bleed if:
		//   1. The loopback (system output) is measurably active, AND
		//   2. Mic energy is not significantly above loopback (less than 1.5× loopback RMS), AND
		//   3. Mic energy is not above the strong-speech floor (0.018 is a clear human voice)
		// This prevents accidentally killing the user's speech when they speak while remote audio plays.
		strongSpeech := rms > 0.018
		isSpeakerBleed := !strongSpeech && activeSysRms > 0.003 && (rms <= activeSysRms*0.60)

		// Voice Activity Detection with Strict Acoustic Leakage Rejection
		isSpeech := (rms > baseEnergyThreshold) && !isSpeakerBleed
		if isSpeech {
			if micSpeechStartMs == -1 {
				micSpeechStartMs = nowMs
			}
			micBuf = append(micBuf, samples...)
			micSilenceCount = 0
		} else if micSpeechStartMs != -1 {
			micBuf = append(micBuf, samples...)
			micSilenceCount += len(samples)
		}
		if micSpeechStartMs != -1 {
			// If silence persists or speech chunk exceeds 12 seconds, dispatch
			if micSilenceCount >= silenceCutoffSamples || len(micBuf) >= 16000*12 {
				if len(micBuf) >= 16000/2 { // At least 0.5s of audio
					chunk := make([]float32, len(micBuf))
					copy(chunk, micBuf)
					select {
					case m.segmentQueue <- SpeechSegment{
						MeetingID: m.meetingID,
						Speaker:   "You",
						StartMs:   micSpeechStartMs,
						EndMs:     nowMs,
						Samples:   chunk,
					}:
					default:
						fmt.Println("[Meeting] Transcription queue full; audio remains in the saved recording")
						if m.ctx != nil {
							wailsRuntime.EventsEmit(m.ctx, "meeting-warning", "Transcription is falling behind. Some dialogue could not be transcribed live; audio is retained in the recording.")
						}
					}
				}
				micBuf = nil
				micSpeechStartMs = -1
				micSilenceCount = 0
			}
		}
	}

	micDev, err := malgo.InitDevice(mctx.Context, micConfig, malgo.DeviceCallbacks{Data: onMicData})
	if err != nil {
		return "", fmt.Errorf("failed to init microphone device: %w", err)
	}
	m.micDevice = micDev

	// 2. Setup WASAPI Loopback Capture (System Output)
	// malgo creates loopback capture when DeviceType is Loopback
	loopbackConfig := malgo.DefaultDeviceConfig(malgo.Loopback)
	loopbackConfig.Capture.Format = malgo.FormatF32
	loopbackConfig.Capture.Channels = 1
	loopbackConfig.SampleRate = 16000

	var sysSpeaker string
	var sysBuf []float32
	var sysSpeechStartMs int64 = -1
	var sysSilenceCount int = 0

	var lastSysLevelEmit time.Time
	var sysEncScratch []byte
	onLoopbackData := func(pOutput, pInput []byte, frameCount uint32) {
		if frameCount == 0 || len(pInput) == 0 {
			return
		}
		samples := (*[1 << 30]float32)(unsafe.Pointer(&pInput[0]))[:frameCount]
		now := time.Now()
		nowMs := now.Sub(m.startTime).Milliseconds()

		var sum float32
		for _, s := range samples {
			sum += s * s
		}
		rms := float32(math.Sqrt(float64(sum / float32(len(samples)))))
		if m.ctx != nil && now.Sub(lastSysLevelEmit) >= 33*time.Millisecond {
			lastSysLevelEmit = now
			wailsRuntime.EventsEmit(m.ctx, "meeting-level-sys", rms*100)
		}

		// Update AEC loopback energy reference (smoothed)
		m.sysRmsMutex.Lock()
		m.recentSysRms = m.recentSysRms*0.7 + rms*0.3
		m.sysRmsMutex.Unlock()

		// Stream int16 PCM directly to disk buffer instead of holding unbounded float32 in RAM.
		if m.sysPCMBuf != nil {
			need := len(samples) * 2
			if cap(sysEncScratch) < need {
				sysEncScratch = make([]byte, need)
			}
			sysEncScratch = sysEncScratch[:need]
			for i, s := range samples {
				if s > 1.0 {
					s = 1.0
				} else if s < -1.0 {
					s = -1.0
				}
				binary.LittleEndian.PutUint16(sysEncScratch[i*2:i*2+2], uint16(int16(s*32767.0)))
			}
			m.sysPCMMu.Lock()
			if m.sysPCMBuf != nil {
				_, _ = m.sysPCMBuf.Write(sysEncScratch)
			}
			m.sysPCMMu.Unlock()
		}

		isSpeech := rms > baseEnergyThreshold
		// Metadata can arrive a little after the first audio callback. Name the
		// pending unknown turn instead of saving an avoidable generic fragment.
		if sysSpeaker == "Remote Speaker" {
			if name := GetExtensionLoopbackSpeaker(); name != "" {
				sysSpeaker = name
			}
		}
		if next := GetExtensionLoopbackSpeaker(); isSpeech && next != "" && next != sysSpeaker && sysSpeechStartMs >= 0 && len(sysBuf) >= 1600 {
			select {
			case m.segmentQueue <- SpeechSegment{MeetingID: m.meetingID, Speaker: sysSpeaker, StartMs: sysSpeechStartMs, EndMs: nowMs, Samples: append([]float32(nil), sysBuf...)}:
			default:
				fmt.Println("[Meeting] Transcription queue full at speaker change; audio retained")
			}
			sysBuf = nil
			sysSpeechStartMs = -1
			sysSilenceCount = 0
		}
		if isSpeech {
			if sysSpeechStartMs == -1 {
				sysSpeechStartMs = nowMs
				sysSpeaker = m.attributeLoopbackSpeaker(samples)
			}
			sysBuf = append(sysBuf, samples...)
			sysSilenceCount = 0
		} else if sysSpeechStartMs != -1 {
			sysBuf = append(sysBuf, samples...)
			sysSilenceCount += len(samples)
		}
		if sysSpeechStartMs != -1 {
			if sysSilenceCount >= silenceCutoffSamples || len(sysBuf) >= 16000*12 {
				if len(sysBuf) >= 16000/2 {
					chunk := make([]float32, len(sysBuf))
					copy(chunk, sysBuf)
					select {
					case m.segmentQueue <- SpeechSegment{
						MeetingID: m.meetingID,
						Speaker:   sysSpeaker,
						StartMs:   sysSpeechStartMs,
						EndMs:     nowMs,
						Samples:   chunk,
					}:
					default:
						fmt.Println("[Meeting] Transcription queue full; audio remains in the saved recording")
						if m.ctx != nil {
							wailsRuntime.EventsEmit(m.ctx, "meeting-warning", "Transcription is falling behind. Some dialogue could not be transcribed live; audio is retained in the recording.")
						}
					}
				}
				sysBuf = nil
				sysSpeechStartMs = -1
				sysSilenceCount = 0
			}
		}
	}

	loopbackDev, err := malgo.InitDevice(mctx.Context, loopbackConfig, malgo.DeviceCallbacks{Data: onLoopbackData})
	if err != nil {
		fmt.Printf("Warning: WASAPI Loopback init failed (%v). Continuing with Mic-only.\n", err)
		if m.ctx != nil {
			wailsRuntime.EventsEmit(m.ctx, "meeting-warning", "System audio could not be opened. Only your microphone will be recorded.")
		}
	} else {
		m.loopbackDev = loopbackDev
	}

	m.flushCapture = func() {
		nowMs := time.Since(m.startTime).Milliseconds()
		if micSpeechStartMs >= 0 && len(micBuf) >= 1600 {
			m.segmentQueue <- SpeechSegment{MeetingID: m.meetingID, Speaker: "You", StartMs: micSpeechStartMs, EndMs: nowMs, Samples: append([]float32(nil), micBuf...)}
		}
		if sysSpeechStartMs >= 0 && len(sysBuf) >= 1600 {
			m.segmentQueue <- SpeechSegment{MeetingID: m.meetingID, Speaker: sysSpeaker, StartMs: sysSpeechStartMs, EndMs: nowMs, Samples: append([]float32(nil), sysBuf...)}
		}
	}

	// Start devices
	if err := m.micDevice.Start(); err != nil {
		return "", fmt.Errorf("failed to start microphone capture: %w", err)
	}
	if m.loopbackDev != nil {
		if err := m.loopbackDev.Start(); err != nil {
			fmt.Printf("Warning: failed to start loopback device: %v\n", err)
			if m.ctx != nil {
				wailsRuntime.EventsEmit(m.ctx, "meeting-warning", "System audio could not be started. Remote participants will not be recorded.")
			}
		}
	}

	m.isRecording = true
	started = true

	// Launch background transcription worker
	go m.transcriptionWorker()

	return m.meetingID, nil
}

// transcriptionWorker consumes speech chunks and transcribes them.
func (m *MeetingEngine) transcriptionWorker() {
	defer close(m.workerDone)
	for {
		select {
		case <-m.workerStop:
			// Flush any remaining segments
			for len(m.segmentQueue) > 0 {
				seg := <-m.segmentQueue
				m.processSegment(seg)
			}
			return
		case seg := <-m.segmentQueue:
			m.processSegment(seg)
		}
	}
}

func (m *MeetingEngine) processSegment(seg SpeechSegment) {
	text, lang := transcribeMeetingChunk(seg.Samples)
	text = strings.TrimSpace(text)
	if text == "" || text == "[BLANK_AUDIO]" || text == "(blank audio)" || text == "[silence]" {
		return
	}

	segmentItem := MeetingSegment{
		MeetingID: seg.MeetingID,
		Speaker:   seg.Speaker,
		StartMs:   seg.StartMs,
		EndMs:     seg.EndMs,
		Text:      text,
		Language:  lang,
	}

	m.mutex.Lock()
	m.allSegments = append(m.allSegments, segmentItem)
	m.mutex.Unlock()

	// Persist to database
	_ = InsertMeetingSegment(segmentItem)

	// Emit live event to UI
	if m.ctx != nil {
		wailsRuntime.EventsEmit(m.ctx, "meeting-segment-transcribed", segmentItem)
	}
}

// StopRecording halts audio capture, saves mixed audio, and kicks off Gemma meeting summary.
func (m *MeetingEngine) StopRecording() (string, error) {
	m.mutex.Lock()
	if !m.isRecording {
		m.mutex.Unlock()
		return "", fmt.Errorf("no meeting is currently recording")
	}
	m.isRecording = false
	m.stopping = true
	meetingID := m.meetingID
	durationSec := int(time.Since(m.startTime).Seconds())
	m.mutex.Unlock()

	defer func() { m.mutex.Lock(); m.stopping = false; m.mutex.Unlock() }()
	// Stop devices
	if m.micDevice != nil {
		_ = m.micDevice.Stop()
		m.micDevice.Uninit()
		m.micDevice = nil
	}
	if m.loopbackDev != nil {
		_ = m.loopbackDev.Stop()
		m.loopbackDev.Uninit()
		m.loopbackDev = nil
	}
	if m.malgoCtx != nil {
		_ = m.malgoCtx.Uninit()
		m.malgoCtx.Free()
		m.malgoCtx = nil
	}

	// Stop transcription worker
	if m.flushCapture != nil {
		m.flushCapture()
		m.flushCapture = nil
	}
	close(m.workerStop)
	<-m.workerDone

	// Flush and close streaming PCM temp files
	m.micPCMMu.Lock()
	if m.micPCMBuf != nil {
		_ = m.micPCMBuf.Flush()
		m.micPCMBuf = nil
	}
	if m.micPCMFile != nil {
		_ = m.micPCMFile.Close()
		m.micPCMFile = nil
	}
	m.micPCMMu.Unlock()

	m.sysPCMMu.Lock()
	if m.sysPCMBuf != nil {
		_ = m.sysPCMBuf.Flush()
		m.sysPCMBuf = nil
	}
	if m.sysPCMFile != nil {
		_ = m.sysPCMFile.Close()
		m.sysPCMFile = nil
	}
	m.sysPCMMu.Unlock()

	m.mutex.Lock()
	sort.SliceStable(m.allSegments, func(i, j int) bool { return m.allSegments[i].StartMs < m.allSegments[j].StartMs })

	// Build full transcript
	var sb strings.Builder
	for _, s := range m.allSegments {
		minutes := s.StartMs / 60000
		seconds := (s.StartMs % 60000) / 1000
		sb.WriteString(fmt.Sprintf("[%02d:%02d] %s: %s\n", minutes, seconds, s.Speaker, s.Text))
	}
	fullTranscript := sb.String()
	micPath, sysPath := m.micPCMPath, m.sysPCMPath
	m.micPCMPath, m.sysPCMPath = "", ""
	m.mutex.Unlock()

	// Mix streamed PCM temp files into final WAV in constant memory and clean up temp files
	audioFilename, _ := mixMeetingPCMToWav(meetingID, micPath, sysPath)
	if micPath != "" {
		_ = os.Remove(micPath)
	}
	if sysPath != "" {
		_ = os.Remove(sysPath)
	}

	// Update DB record
	_ = UpdateMeetingSummary(meetingID, "", "", fullTranscript, durationSec)
	if db != nil {
		_, _ = db.Exec("UPDATE meetings SET audio_path = ? WHERE id = ?", audioFilename, meetingID)
	}

	// Trigger async Gemma summarization
	go func() {
		if m.ctx != nil {
			wailsRuntime.EventsEmit(m.ctx, "meeting-summary-generating", meetingID)
		}
		summary, shortSummary, err := generateMeetingSummary(meetingID, fullTranscript)
		if err != nil {
			summary = fmt.Sprintf("Summary generation encountered an error: %v\n\nFull dialogue is saved in transcript.", err)
			shortSummary = ""
		}
		fmt.Printf("[MeetingEngine] Summary generated: %d chars, %d newlines\n",
			len(summary), strings.Count(summary, "\n"))
		_ = UpdateMeetingSummary(meetingID, summary, shortSummary, fullTranscript, durationSec)
		if m.ctx != nil {
			wailsRuntime.EventsEmit(m.ctx, "meeting-summary-completed", map[string]interface{}{
				"id":               meetingID,
				"meeting_id":       meetingID,
				"summary":          summary,
				"summary_markdown": summary,
				"short_summary":    shortSummary,
			})
		}
	}()

	return meetingID, nil
}

func mixMeetingPCMToWav(meetingID, micPath, sysPath string) (string, error) {
	var micSize, sysSize int64
	if st, err := os.Stat(micPath); err == nil {
		micSize = st.Size()
	}
	if st, err := os.Stat(sysPath); err == nil {
		sysSize = st.Size()
	}
	maxBytes := micSize
	if sysSize > maxBytes {
		maxBytes = sysSize
	}
	maxBytes &^= 1 // align to int16 sample boundary
	if maxBytes <= 0 {
		return "", nil
	}

	cfg := loadConfig()
	meetingsDir := filepath.Join(getDataDir(cfg), "meetings")
	_ = os.MkdirAll(meetingsDir, 0755)
	baseName := fmt.Sprintf("%s.wav", meetingID)
	fullPath := filepath.Join(meetingsDir, baseName)

	outFile, err := os.Create(fullPath)
	if err != nil {
		return "", err
	}
	defer outFile.Close()

	bw := bufio.NewWriterSize(outFile, 65536)
	writeWavHeaderToWriter(bw, int(maxBytes/2), 16000, 1)

	var micFile, sysFile *os.File
	if micSize > 0 {
		micFile, _ = os.Open(micPath)
		if micFile != nil {
			defer micFile.Close()
		}
	}
	if sysSize > 0 {
		sysFile, _ = os.Open(sysPath)
		if sysFile != nil {
			defer sysFile.Close()
		}
	}

	const chunkBytes = 65536
	micChunk := make([]byte, chunkBytes)
	sysChunk := make([]byte, chunkBytes)
	outChunk := make([]byte, chunkBytes)

	var remaining int64 = maxBytes
	for remaining > 0 {
		toRead := chunkBytes
		if remaining < int64(toRead) {
			toRead = int(remaining)
		}
		var nMic, nSys int
		if micFile != nil {
			nMic, _ = io.ReadFull(micFile, micChunk[:toRead])
		}
		if sysFile != nil {
			nSys, _ = io.ReadFull(sysFile, sysChunk[:toRead])
		}
		n := nMic
		if nSys > n {
			n = nSys
		}
		n &^= 1
		if n == 0 {
			break
		}
		for i := 0; i < n; i += 2 {
			var sum int32
			if i+2 <= nMic {
				sum += int32(int16(binary.LittleEndian.Uint16(micChunk[i : i+2])))
			}
			if i+2 <= nSys {
				sum += int32(int16(binary.LittleEndian.Uint16(sysChunk[i : i+2])))
			}
			if sum > 32767 {
				sum = 32767
			} else if sum < -32768 {
				sum = -32768
			}
			binary.LittleEndian.PutUint16(outChunk[i:i+2], uint16(int16(sum)))
		}
		if _, err := bw.Write(outChunk[:n]); err != nil {
			return "", err
		}
		remaining -= int64(n)
	}
	if err := bw.Flush(); err != nil {
		return "", err
	}
	return baseName, nil
}

func saveMeetingWav(meetingID string, samples []float32) (string, error) {
	if len(samples) == 0 {
		return "", nil
	}
	cfg := loadConfig()
	dataDir := getDataDir(cfg)
	meetingsDir := filepath.Join(dataDir, "meetings")
	_ = os.MkdirAll(meetingsDir, 0755)

	baseName := fmt.Sprintf("%s.wav", meetingID)
	fullPath := filepath.Join(meetingsDir, baseName)

	f, err := os.Create(fullPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	bw := bufio.NewWriterSize(f, 65536)
	writeWavHeaderToWriter(bw, len(samples), 16000, 1)

	const chunkSamples = 4096
	chunk := make([]byte, chunkSamples*2)
	for offset := 0; offset < len(samples); offset += chunkSamples {
		end := offset + chunkSamples
		if end > len(samples) {
			end = len(samples)
		}
		outIdx := 0
		for _, s := range samples[offset:end] {
			if s > 1.0 {
				s = 1.0
			} else if s < -1.0 {
				s = -1.0
			}
			binary.LittleEndian.PutUint16(chunk[outIdx:outIdx+2], uint16(int16(s*32767.0)))
			outIdx += 2
		}
		if _, err := bw.Write(chunk[:outIdx]); err != nil {
			return "", err
		}
	}
	if err := bw.Flush(); err != nil {
		return "", err
	}
	return baseName, nil
}

func writeWavHeaderToWriter(w io.Writer, numSamples int, sampleRate int, numChannels int) {
	const bytesPerSample = 2
	dataChunkSize := uint32(numSamples * bytesPerSample * numChannels)
	fileSize := 36 + dataChunkSize
	byteRate := uint32(sampleRate * numChannels * bytesPerSample)
	blockAlign := uint16(numChannels * bytesPerSample)
	bitsPerSample := uint16(bytesPerSample * 8)

	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], fileSize)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1)
	binary.LittleEndian.PutUint16(hdr[22:24], uint16(numChannels))
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], blockAlign)
	binary.LittleEndian.PutUint16(hdr[34:36], bitsPerSample)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataChunkSize)
	_, _ = w.Write(hdr[:])
}

func writeWavHeader(f *os.File, numSamples int, sampleRate int, numChannels int) {
	writeWavHeaderToWriter(f, numSamples, sampleRate, numChannels)
}
