package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const tinyASRHFBaseURL = "https://huggingface.co/TelegramMessenger/TinyASR/resolve/main/models/"

type tinyASRWord struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Join  bool    `json:"join"`
	Conf  float32 `json:"conf"`
}

// TinyASRCoreFile describes one of the base files downloaded during initial TinyASR installation.
type TinyASRCoreFile struct {
	Filename string // uncompressed destination filename inside models/tinyasr/
	URL      string // remote .gz URL
	ApproxMB int64
}

// tinyASRAllPackStems lists all 37 quantized INT4 language packs covering all 75 supported languages.
var tinyASRAllPackStems = []struct {
	Stem     string
	ApproxMB int64
}{
	{"en-ru-uk", 32},
	{"ta-te-kn-ml", 37},
	{"hi-mr-ur", 31},
	{"en-es-it-pt", 31},
	{"fr-de", 31},
	{"zh", 36},
	{"ar", 30},
	{"bn", 34},
	{"id-ms", 30},
	{"ja", 37},
	{"tr-az", 30},
	{"yue", 38},
	{"vi", 35},
	{"ko", 36},
	{"fa", 34},
	{"gu-bn-pa-si-or-as", 37},
	{"th-lo", 35},
	{"am", 35},
	{"my", 34},
	{"pl-cs-sk", 30},
	{"uz", 33},
	{"ro-sq", 35},
	{"nl-sv-no-da-is-af", 37},
	{"en-km", 29},
	{"kk-ky", 36},
	{"ku", 35},
	{"el", 34},
	{"hu-fi-et", 36},
	{"bg-sr-hr-bs-sl-mk", 35},
	{"tg", 35},
	{"he", 36},
	{"tk", 35},
	{"ka-hy", 35},
	{"tt-ba", 36},
	{"mn", 35},
	{"be", 35},
	{"lt-lv", 35},
}

// TinyASRCoreFiles returns the default TinyASR core bundle (~76 MB total):
// Silero VAD, TinyLID (78-lang spoken LID), TinyPar (paragraphing),
// plus the English (en-ru-uk) and Malayalam (ta-te-kn-ml) language packs.
func TinyASRCoreFiles() []TinyASRCoreFile {
	return TinyASRFilesForLanguages([]string{"en", "ml"})
}

// TinyASRFilesForLanguages returns the TinyASR runtime files (VAD, LID, TinyPar) plus
// every unique .tzf language pack required for the given spoken languages.
func TinyASRFilesForLanguages(langs []string) []TinyASRCoreFile {
	files := []TinyASRCoreFile{
		{Filename: "silero_vad.onnx", URL: tinyASRHFBaseURL + "silero_vad.onnx.gz?download=true", ApproxMB: 2},
		{Filename: "tinylid.bin", URL: tinyASRHFBaseURL + "tinylid.bin.gz?download=true", ApproxMB: 4},
		{Filename: "tinypar.tpar", URL: tinyASRHFBaseURL + "tinypar.tpar.gz?download=true", ApproxMB: 1},
	}
	seenPack := make(map[string]bool)
	for _, code := range langs {
		norm := normalizeTinyASRLang(code)
		if norm == "" || norm == "auto" {
			continue
		}
		stem, ok := tinyASRLangToPack[norm]
		if !ok || seenPack[stem] {
			continue
		}
		seenPack[stem] = true
		files = append(files, TinyASRCoreFile{
			Filename: stem + ".tzf",
			URL:      tinyASRHFBaseURL + stem + ".tzf.gz?download=true",
			ApproxMB: tinyASRPackApproxBytes(stem) / (1024 * 1024),
		})
	}
	return files
}

func tinyASRPackApproxBytes(packStem string) int64 {
	for _, p := range tinyASRAllPackStems {
		if p.Stem == packStem {
			return p.ApproxMB * 1024 * 1024
		}
	}
	return 35 * 1024 * 1024
}

// TinyASRPackDownloadProgress reports live progress for on-demand TinyASR language pack downloads.
type TinyASRPackDownloadProgress struct {
	Active  bool   `json:"active"`
	Lang    string `json:"lang"`
	Pack    string `json:"pack"`
	Percent int    `json:"percent"`
	Done    bool   `json:"done"`
	Failed  bool   `json:"failed,omitempty"`
}

var (
	tinyASRPackProgressMu sync.RWMutex
	tinyASRPackProgressFn func(TinyASRPackDownloadProgress)
)

// SetTinyASRPackDownloadCallback registers a listener (such as the dictation pill overlay)
// to receive progress updates during on-demand language pack downloads.
func SetTinyASRPackDownloadCallback(fn func(TinyASRPackDownloadProgress)) {
	tinyASRPackProgressMu.Lock()
	tinyASRPackProgressFn = fn
	tinyASRPackProgressMu.Unlock()
}

func emitTinyASRPackProgress(p TinyASRPackDownloadProgress) {
	tinyASRPackProgressMu.RLock()
	fn := tinyASRPackProgressFn
	tinyASRPackProgressMu.RUnlock()
	if fn != nil {
		fn(p)
	}
}

var tinyASRLangNames = map[string]string{
	"af": "Afrikaans", "sq": "Albanian", "am": "Amharic", "ar": "Arabic",
	"hy": "Armenian", "as": "Assamese", "az": "Azerbaijani", "ba": "Bashkir",
	"be": "Belarusian", "bn": "Bengali", "bs": "Bosnian", "bg": "Bulgarian",
	"my": "Burmese", "yue": "Cantonese", "zh-Hans": "Chinese", "zh-Hant": "Chinese",
	"hr": "Croatian", "cs": "Czech", "da": "Danish", "nl": "Dutch",
	"en": "English", "et": "Estonian", "fi": "Finnish", "fr": "French",
	"ka": "Georgian", "de": "German", "el": "Greek", "gu": "Gujarati",
	"he": "Hebrew", "hi": "Hindi", "hi-Deva": "Hindi", "hu": "Hungarian",
	"is": "Icelandic", "id": "Indonesian", "it": "Italian", "ja": "Japanese",
	"ja-Hira": "Japanese", "ja-Kana": "Japanese", "kn": "Kannada", "kk": "Kazakh",
	"km": "Khmer", "ko": "Korean", "ku-Kurmanji": "Kurdish", "ku-Sorani": "Kurdish",
	"ky": "Kyrgyz", "lo": "Lao", "lv": "Latvian", "lt": "Lithuanian",
	"mk": "Macedonian", "ms": "Malay", "ml": "Malayalam", "mr": "Marathi",
	"mr-Deva": "Marathi", "mn": "Mongolian", "no-Bokmål": "Norwegian", "no-Nynorsk": "Norwegian",
	"or": "Odia", "fa": "Persian", "pl": "Polish", "pt": "Portuguese",
	"pa": "Punjabi", "ro": "Romanian", "ru": "Russian", "sr": "Serbian",
	"sr_latn": "Serbian", "si": "Sinhala", "sk": "Slovak", "sl": "Slovenian",
	"es": "Spanish", "sv": "Swedish", "tg": "Tajik", "ta": "Tamil",
	"tt": "Tatar", "te": "Telugu", "th": "Thai", "tr": "Turkish",
	"tk": "Turkmen", "uk": "Ukrainian", "ur": "Urdu", "uz-Latn": "Uzbek",
	"uz-Latin-Russian": "Uzbek", "uz-Cyrl": "Uzbek", "vi": "Vietnamese",
}

func tinyASRLangDisplayName(code string) string {
	if name, ok := tinyASRLangNames[code]; ok {
		return name
	}
	return strings.ToUpper(code)
}

// tinyASRLangToPack maps every supported canonical language code (all 75 languages + script variants)
// to its quantized INT4 .tzf pack stem on TelegramMessenger/TinyASR.
var tinyASRLangToPack = map[string]string{
	// English, Russian, Ukrainian
	"en": "en-ru-uk",
	"ru": "en-ru-uk",
	"uk": "en-ru-uk",

	// Chinese (Simplified & Traditional)
	"zh-Hans": "zh",
	"zh-Hant": "zh",

	// Hindi, Marathi, Urdu
	"hi":      "hi-mr-ur",
	"hi-Deva": "hi-mr-ur",
	"mr":      "hi-mr-ur",
	"mr-Deva": "hi-mr-ur",
	"ur":      "hi-mr-ur",

	// Spanish, Portuguese, Italian
	"es": "en-es-it-pt",
	"pt": "en-es-it-pt",
	"it": "en-es-it-pt",

	// Arabic
	"ar": "ar",

	// French, German
	"fr": "fr-de",
	"de": "fr-de",

	// Bengali (dedicated pack)
	"bn": "bn",

	// Indonesian, Malay
	"id": "id-ms",
	"ms": "id-ms",

	// Japanese (Kanji+Kana, Hiragana, Katakana)
	"ja":      "ja",
	"ja-Hira": "ja",
	"ja-Kana": "ja",

	// South Indian: Telugu, Tamil, Kannada, Malayalam
	"te": "ta-te-kn-ml",
	"ta": "ta-te-kn-ml",
	"kn": "ta-te-kn-ml",
	"ml": "ta-te-kn-ml",

	// Turkish, Azerbaijani
	"tr": "tr-az",
	"az": "tr-az",

	// Cantonese
	"yue": "yue",

	// Vietnamese
	"vi": "vi",

	// Korean
	"ko": "ko",

	// Persian (dedicated pack)
	"fa": "fa",

	// Punjabi, Sinhala, Gujarati, Odia, Assamese
	"pa": "gu-bn-pa-si-or-as",
	"si": "gu-bn-pa-si-or-as",
	"gu": "gu-bn-pa-si-or-as",
	"or": "gu-bn-pa-si-or-as",
	"as": "gu-bn-pa-si-or-as",

	// Thai, Lao
	"th": "th-lo",
	"lo": "th-lo",

	// Amharic
	"am": "am",

	// Burmese
	"my": "my",

	// Polish, Czech, Slovak
	"pl": "pl-cs-sk",
	"cs": "pl-cs-sk",
	"sk": "pl-cs-sk",

	// Uzbek (Latin, Mixed, Cyrillic)
	"uz-Latn":          "uz",
	"uz-Latin-Russian": "uz",
	"uz-Cyrl":          "uz",

	// Romanian, Albanian
	"ro": "ro-sq",
	"sq": "ro-sq",

	// Dutch, Afrikaans, Swedish, Danish, Norwegian (Bokmål & Nynorsk), Icelandic
	"nl":         "nl-sv-no-da-is-af",
	"af":         "nl-sv-no-da-is-af",
	"sv":         "nl-sv-no-da-is-af",
	"da":         "nl-sv-no-da-is-af",
	"no-Bokmål":  "nl-sv-no-da-is-af",
	"no-Nynorsk": "nl-sv-no-da-is-af",
	"is":         "nl-sv-no-da-is-af",

	// Khmer
	"km": "en-km",

	// Kazakh, Kyrgyz
	"kk": "kk-ky",
	"ky": "kk-ky",

	// Kurdish (Kurmanji & Sorani)
	"ku-Kurmanji": "ku",
	"ku-Sorani":   "ku",

	// Greek
	"el": "el",

	// Hungarian, Finnish, Estonian
	"hu": "hu-fi-et",
	"fi": "hu-fi-et",
	"et": "hu-fi-et",

	// South Slavic: Serbian (Cyrillic & Latin), Bulgarian, Croatian, Slovenian, Bosnian, Macedonian
	"sr":      "bg-sr-hr-bs-sl-mk",
	"sr_latn": "bg-sr-hr-bs-sl-mk",
	"bg":      "bg-sr-hr-bs-sl-mk",
	"hr":      "bg-sr-hr-bs-sl-mk",
	"sl":      "bg-sr-hr-bs-sl-mk",
	"bs":      "bg-sr-hr-bs-sl-mk",
	"mk":      "bg-sr-hr-bs-sl-mk",

	// Tajik
	"tg": "tg",

	// Hebrew
	"he": "he",

	// Turkmen
	"tk": "tk",

	// Armenian, Georgian
	"hy": "ka-hy",
	"ka": "ka-hy",

	// Tatar, Bashkir
	"tt": "tt-ba",
	"ba": "tt-ba",

	// Mongolian
	"mn": "mn",

	// Belarusian
	"be": "be",

	// Lithuanian, Latvian
	"lt": "lt-lv",
	"lv": "lt-lv",
}

// tinyASRAllLIDCandidates is the ordered candidate list passed to tinylid_detect in Auto-Detect mode.
// For languages with multiple script variants, the primary script is listed first so tinylid returns it.
var tinyASRAllLIDCandidates = strings.Join([]string{
	"en", "ru", "uk", "zh-Hans", "hi", "ur", "mr", "es", "pt", "it",
	"ar", "fr", "de", "bn", "id", "ms", "ja", "te", "ta", "kn", "ml",
	"tr", "az", "yue", "vi", "ko", "fa", "pa", "si", "gu", "or", "as",
	"th", "lo", "am", "my", "pl", "cs", "sk", "uz-Latn", "ro", "sq",
	"nl", "af", "sv", "da", "no-Bokmål", "is", "km", "kk", "ky",
	"ku-Kurmanji", "ku-Sorani", "el", "hu", "fi", "et", "sr", "bg",
	"hr", "sl", "bs", "mk", "tg", "he", "tk", "hy", "ka", "tt", "ba",
	"mn", "be", "lt", "lv",
}, ",")

// normalizeTinyASRLang maps ISO aliases / user-friendly codes to the exact code expected by TinyASR .tzf files.
func normalizeTinyASRLang(code string) string {
	c := strings.TrimSpace(code)
	if c == "" || strings.EqualFold(c, "auto") {
		return "auto"
	}
	if _, ok := tinyASRLangToPack[c]; ok {
		return c
	}
	switch strings.ToLower(c) {
	case "zh", "zh-cn", "zh-hans":
		return "zh-Hans"
	case "zh-tw", "zh-hk", "zh-hant":
		return "zh-Hant"
	case "uz", "uz-latn":
		return "uz-Latn"
	case "uz-cyrl":
		return "uz-Cyrl"
	case "uz-latin-russian", "uz-mixed":
		return "uz-Latin-Russian"
	case "nb", "no", "no-bokmal", "no-bokmål":
		return "no-Bokmål"
	case "nn", "no-nynorsk":
		return "no-Nynorsk"
	case "ku", "ku-kurmanji":
		return "ku-Kurmanji"
	case "ku-sorani":
		return "ku-Sorani"
	case "sr-latn", "sr_latn":
		return "sr_latn"
	case "sr-cyrl":
		return "sr"
	case "ja-hira":
		return "ja-Hira"
	case "ja-kana":
		return "ja-Kana"
	}
	// Case-insensitive match against canonical keys
	for k := range tinyASRLangToPack {
		if strings.EqualFold(k, c) {
			return k
		}
	}
	return "en"
}

// IsTinyASRActive returns true if the specified model ID or filename refers to Telegram TinyASR.
func IsTinyASRActive(modelName string) bool {
	m := strings.ToLower(strings.TrimSpace(modelName))
	return m == "tinyasr" || m == "telegram-tinyasr"
}

// ResolveTinyASRModelDir returns the models/tinyasr directory for the current config.
func ResolveTinyASRModelDir(cfg Config) string {
	dataDir := getDataDir(cfg)
	targetDir := filepath.Join(dataDir, "models", "tinyasr")
	if IsTinyASRModelDownloaded(filepath.Join(dataDir, "models")) {
		return targetDir
	}
	legacyDir := filepath.Join("models", "tinyasr")
	if IsTinyASRModelDownloaded("models") {
		return legacyDir
	}
	return targetDir
}

// IsTinyASRModelDownloaded checks that the core TinyASR bundle (VAD, LID, and at least one .tzf pack) is present.
func IsTinyASRModelDownloaded(modelsDir string) bool {
	dir := filepath.Join(modelsDir, "tinyasr")
	if !fileExists(filepath.Join(dir, "silero_vad.onnx")) {
		return false
	}
	if !fileExists(filepath.Join(dir, "tinylid.bin")) {
		return false
	}
	// Check default pack or any downloaded .tzf pack
	if fileExists(filepath.Join(dir, "en-ru-uk.tzf")) {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tzf") {
			return true
		}
	}
	return false
}

// ── Dynamic DLL Loader for tinyasr.dll ──────────────────────────────────────

var (
	tinyASRDLLOnce sync.Once
	tinyASRDLL     *syscall.LazyDLL
	tinyASRDLLPath string
	tinyASRDLLErr  error

	procTinyASRVersion        *syscall.LazyProc
	procTinyASRLoadFile       *syscall.LazyProc
	procTinyASRSetParaFile    *syscall.LazyProc
	procTinyASRFree           *syscall.LazyProc
	procTinyASRSetThreads     *syscall.LazyProc
	procTinyASRLangCount      *syscall.LazyProc
	procTinyASRLang           *syscall.LazyProc
	procTinyASRFileNew        *syscall.LazyProc
	procTinyASRFileSetContext *syscall.LazyProc
	procTinyASRFilePush       *syscall.LazyProc
	procTinyASRFileFinish     *syscall.LazyProc
	procTinyASRFileNext       *syscall.LazyProc
	procTinyASRFileFree       *syscall.LazyProc

	procTinyLIDLoad       *syscall.LazyProc
	procTinyLIDFree       *syscall.LazyProc
	procTinyLIDSetThreads *syscall.LazyProc
	procTinyLIDSetVAD     *syscall.LazyProc
	procTinyLIDDetect     *syscall.LazyProc
)

func initTinyASRDLL() error {
	tinyASRDLLOnce.Do(func() {
		var dllPath string
		if exe, err := os.Executable(); err == nil {
			exeDir := filepath.Dir(exe)
			for i := 0; i < 4; i++ {
				p := filepath.Join(exeDir, "lib", "dll", "tinyasr.dll")
				if fileExists(p) {
					dllPath = p
					break
				}
				p = filepath.Join(exeDir, "tinyasr.dll")
				if fileExists(p) {
					dllPath = p
					break
				}
				parent := filepath.Dir(exeDir)
				if parent == exeDir {
					break
				}
				exeDir = parent
			}
		}
		if dllPath == "" {
			if cwd, err := os.Getwd(); err == nil {
				for _, rel := range []string{
					filepath.Join("lib", "dll", "tinyasr.dll"),
					filepath.Join("build", "bin", "tinyasr.dll"),
					"tinyasr.dll",
				} {
					p := filepath.Join(cwd, rel)
					if fileExists(p) {
						dllPath = p
						break
					}
				}
			}
		}
		if dllPath == "" {
			tinyASRDLLErr = fmt.Errorf("tinyasr.dll not found in lib/dll or application directory")
			return
		}

		dll := syscall.NewLazyDLL(dllPath)
		if err := dll.Load(); err != nil {
			tinyASRDLLErr = fmt.Errorf("failed to load tinyasr.dll from %s: %w", dllPath, err)
			return
		}

		tinyASRDLL = dll
		tinyASRDLLPath = dllPath
		procTinyASRVersion = dll.NewProc("tinyasr_version")
		procTinyASRLoadFile = dll.NewProc("tinyasr_load_file")
		procTinyASRSetParaFile = dll.NewProc("tinyasr_set_para_file")
		procTinyASRFree = dll.NewProc("tinyasr_free")
		procTinyASRSetThreads = dll.NewProc("tinyasr_set_threads")
		procTinyASRLangCount = dll.NewProc("tinyasr_lang_count")
		procTinyASRLang = dll.NewProc("tinyasr_lang")
		procTinyASRFileNew = dll.NewProc("tinyasr_file_new")
		procTinyASRFileSetContext = dll.NewProc("tinyasr_file_set_context")
		procTinyASRFilePush = dll.NewProc("tinyasr_file_push")
		procTinyASRFileFinish = dll.NewProc("tinyasr_file_finish")
		procTinyASRFileNext = dll.NewProc("tinyasr_file_next")
		procTinyASRFileFree = dll.NewProc("tinyasr_file_free")

		procTinyLIDLoad = dll.NewProc("tinylid_load")
		procTinyLIDFree = dll.NewProc("tinylid_free")
		procTinyLIDSetThreads = dll.NewProc("tinylid_set_threads")
		procTinyLIDSetVAD = dll.NewProc("tinylid_set_vad")
		procTinyLIDDetect = dll.NewProc("tinylid_detect")

		ver, _, _ := procTinyASRVersion.Call()
		fmt.Printf("[TinyASR] Loaded tinyasr.dll from %s (API version %d)\n", dllPath, uint32(ver))
	})
	return tinyASRDLLErr
}

func cStringBytes(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

func goStringFromPtr(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	var length int
	for {
		b := *(*byte)(unsafe.Pointer(ptr + uintptr(length)))
		if b == 0 {
			break
		}
		length++
		if length > 4*1024*1024 {
			break
		}
	}
	if length == 0 {
		return ""
	}
	out := make([]byte, length)
	copy(out, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), length))
	return string(out)
}

func cErrString(buf []byte) string {
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return string(buf)
}

// ── Runtime State & Pack Management (3-Pack LRU Cache for Instant Multi-Pack Switching) ──

const tinyASRMaxCachedPacks = 3

var (
	tinyASRMu         sync.Mutex
	tinyASRLIDPtr     uintptr
	tinyASRLIDDir     string
	tinyASRModelPtr   uintptr
	tinyASRLoadedPack string // full path to active .tzf
	tinyASRPackCache  = make(map[string]uintptr)
	tinyASRPackOrder  []string // LRU order (oldest first, newest last)
	tinyASRDownloadMu sync.Mutex
)

// FreeTinyASRSessions releases all loaded TinyASR and TinyLID native resources.
func FreeTinyASRSessions() {
	tinyASRMu.Lock()
	defer tinyASRMu.Unlock()

	if procTinyASRFree != nil {
		for _, ptr := range tinyASRPackCache {
			if ptr != 0 {
				procTinyASRFree.Call(ptr)
			}
		}
	}
	tinyASRPackCache = make(map[string]uintptr)
	tinyASRPackOrder = nil
	tinyASRModelPtr = 0
	tinyASRLoadedPack = ""

	if tinyASRLIDPtr != 0 && procTinyLIDFree != nil {
		procTinyLIDFree.Call(tinyASRLIDPtr)
		tinyASRLIDPtr = 0
		tinyASRLIDDir = ""
	}
}

func ensureTinyLIDLoadedLocked(modelDir string) error {
	if err := initTinyASRDLL(); err != nil {
		return err
	}
	if tinyASRLIDPtr != 0 && tinyASRLIDDir == modelDir {
		return nil
	}
	if tinyASRLIDPtr != 0 {
		procTinyLIDFree.Call(tinyASRLIDPtr)
		tinyASRLIDPtr = 0
		tinyASRLIDDir = ""
	}

	lidPath := filepath.Join(modelDir, "tinylid.bin")
	lidBytes, err := os.ReadFile(lidPath)
	if err != nil {
		return fmt.Errorf("failed to read tinylid.bin: %w", err)
	}
	if len(lidBytes) == 0 {
		return fmt.Errorf("tinylid.bin is empty")
	}

	ptr, _, _ := procTinyLIDLoad.Call(
		uintptr(unsafe.Pointer(&lidBytes[0])),
		uintptr(len(lidBytes)),
	)
	if ptr == 0 {
		return fmt.Errorf("tinylid_load failed for %s", lidPath)
	}

	threads := optimalInferenceThreads()
	if threads > 4 {
		threads = 4
	}
	procTinyLIDSetThreads.Call(ptr, uintptr(uint32(threads)))

	vadPath := filepath.Join(modelDir, "silero_vad.onnx")
	if vadBytes, err := os.ReadFile(vadPath); err == nil && len(vadBytes) > 0 {
		procTinyLIDSetVAD.Call(ptr, uintptr(unsafe.Pointer(&vadBytes[0])), uintptr(len(vadBytes)))
	}

	tinyASRLIDPtr = ptr
	tinyASRLIDDir = modelDir
	fmt.Printf("[TinyASR] Loaded TinyLID from %s (%d threads)\n", lidPath, threads)
	return nil
}

func touchTinyASRPackLRU(tzfPath string) {
	for i, p := range tinyASRPackOrder {
		if p == tzfPath {
			tinyASRPackOrder = append(tinyASRPackOrder[:i], tinyASRPackOrder[i+1:]...)
			break
		}
	}
	tinyASRPackOrder = append(tinyASRPackOrder, tzfPath)
}

func ensureTinyASRPackLoadedLocked(modelDir string, packStem string) error {
	if err := initTinyASRDLL(); err != nil {
		return err
	}
	tzfPath := filepath.Join(modelDir, packStem+".tzf")
	if ptr, ok := tinyASRPackCache[tzfPath]; ok && ptr != 0 {
		tinyASRModelPtr = ptr
		tinyASRLoadedPack = tzfPath
		touchTinyASRPackLRU(tzfPath)
		return nil
	}

	if !fileExists(tzfPath) {
		return fmt.Errorf("tinyasr pack not found: %s", tzfPath)
	}
	vadPath := filepath.Join(modelDir, "silero_vad.onnx")
	if !fileExists(vadPath) {
		return fmt.Errorf("silero_vad.onnx not found in %s", modelDir)
	}

	// Evict least-recently-used pack if cache is at capacity
	for len(tinyASRPackOrder) >= tinyASRMaxCachedPacks {
		evict := tinyASRPackOrder[0]
		tinyASRPackOrder = tinyASRPackOrder[1:]
		if ptr := tinyASRPackCache[evict]; ptr != 0 && procTinyASRFree != nil {
			procTinyASRFree.Call(ptr)
		}
		delete(tinyASRPackCache, evict)
	}

	cASR := cStringBytes(tzfPath)
	cVAD := cStringBytes(vadPath)
	errBuf := make([]byte, 512)

	ptr, _, _ := procTinyASRLoadFile.Call(
		uintptr(unsafe.Pointer(&cASR[0])),
		uintptr(unsafe.Pointer(&cVAD[0])),
		uintptr(unsafe.Pointer(&errBuf[0])),
		uintptr(len(errBuf)),
	)
	if ptr == 0 {
		return fmt.Errorf("tinyasr_load_file(%s) failed: %s", packStem, cErrString(errBuf))
	}

	threads := optimalInferenceThreads()
	if threads > 4 {
		threads = 4
	}
	procTinyASRSetThreads.Call(ptr, uintptr(uint32(threads)))

	paraPath := filepath.Join(modelDir, "tinypar.tpar")
	if fileExists(paraPath) {
		cPara := cStringBytes(paraPath)
		paraErr := make([]byte, 256)
		procTinyASRSetParaFile.Call(
			ptr,
			uintptr(unsafe.Pointer(&cPara[0])),
			uintptr(unsafe.Pointer(&paraErr[0])),
			uintptr(len(paraErr)),
		)
	}

	tinyASRPackCache[tzfPath] = ptr
	touchTinyASRPackLRU(tzfPath)
	tinyASRModelPtr = ptr
	tinyASRLoadedPack = tzfPath
	fmt.Printf("[TinyASR] Loaded pack %s.tzf (%d threads, cached=%d/%d)\n", packStem, threads, len(tinyASRPackCache), tinyASRMaxCachedPacks)
	return nil
}

// downloadGzippedFile downloads a .gz file from url and streams the uncompressed output to destPath atomically.
func downloadGzippedFile(url, destPath string, onProgress func(written, total int64)) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, url)
	}

	tmpPath := destPath + ".tmp"
	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}

	var reader io.Reader = resp.Body
	if onProgress != nil {
		reader = &countingReader{
			r:          resp.Body,
			total:      resp.ContentLength,
			onProgress: onProgress,
		}
	}

	gz, err := gzip.NewReader(reader)
	if err != nil {
		out.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("gzip reader failed for %s: %w", url, err)
	}

	_, copyErr := io.Copy(out, gz)
	gzErr := gz.Close()
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return copyErr
	}
	if gzErr != nil {
		_ = os.Remove(tmpPath)
		return gzErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

type countingReader struct {
	r          io.Reader
	read       int64
	total      int64
	lastUpdate time.Time
	onProgress func(written, total int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.read += int64(n)
		now := time.Now()
		if now.Sub(c.lastUpdate) >= 120*time.Millisecond || err == io.EOF {
			c.lastUpdate = now
			c.onProgress(c.read, c.total)
		}
	}
	return n, err
}

// EnsureTinyASRPackDownloaded ensures the .tzf pack for the given canonical language code exists locally,
// downloading and decompressing it on-demand from HuggingFace if missing.
func EnsureTinyASRPackDownloaded(modelDir string, langCode string) (string, error) {
	norm := normalizeTinyASRLang(langCode)
	if norm == "auto" {
		norm = "en"
	}
	packStem, ok := tinyASRLangToPack[norm]
	if !ok {
		packStem = "en-ru-uk"
	}
	destPath := filepath.Join(modelDir, packStem+".tzf")
	if fileExists(destPath) {
		return packStem, nil
	}

	tinyASRDownloadMu.Lock()
	defer tinyASRDownloadMu.Unlock()

	if fileExists(destPath) {
		return packStem, nil
	}

	url := tinyASRHFBaseURL + packStem + ".tzf.gz?download=true"
	langName := tinyASRLangDisplayName(norm)
	approxTotal := tinyASRPackApproxBytes(packStem)
	fmt.Printf("[TinyASR] On-demand downloading language pack %s.tzf.gz for language %q...\n", packStem, norm)

	emitTinyASRPackProgress(TinyASRPackDownloadProgress{
		Active:  true,
		Lang:    langName,
		Pack:    packStem,
		Percent: 0,
	})

	lastPct := -1
	err := downloadGzippedFile(url, destPath, func(written, total int64) {
		denom := total
		if denom <= 0 {
			denom = approxTotal
		}
		pct := 0
		if denom > 0 {
			pct = int((written * 100) / denom)
		}
		if pct < 0 {
			pct = 0
		}
		if pct > 99 {
			pct = 99
		}
		if pct != lastPct {
			lastPct = pct
			emitTinyASRPackProgress(TinyASRPackDownloadProgress{
				Active:  true,
				Lang:    langName,
				Pack:    packStem,
				Percent: pct,
			})
		}
	})
	if err != nil {
		emitTinyASRPackProgress(TinyASRPackDownloadProgress{
			Active:  false,
			Lang:    langName,
			Pack:    packStem,
			Percent: 0,
			Failed:  true,
		})
		return "", fmt.Errorf("failed to download TinyASR pack %s: %w", packStem, err)
	}

	emitTinyASRPackProgress(TinyASRPackDownloadProgress{
		Active:  true,
		Lang:    langName,
		Pack:    packStem,
		Percent: 100,
		Done:    true,
	})
	fmt.Printf("[TinyASR] Downloaded language pack %s.tzf successfully\n", packStem)
	return packStem, nil
}

// LoadTinyASRSessions preloads TinyLID and the appropriate language pack for the configured language.
func LoadTinyASRSessions(modelDir string, langPref string) error {
	norm := normalizeTinyASRLang(langPref)
	packStem := "en-ru-uk"
	if norm != "auto" {
		if p, ok := tinyASRLangToPack[norm]; ok {
			packStem = p
		}
		if !fileExists(filepath.Join(modelDir, packStem+".tzf")) {
			if downloaded, err := EnsureTinyASRPackDownloaded(modelDir, norm); err == nil {
				packStem = downloaded
			} else {
				// Fall back to default pack if offline during preload
				packStem = "en-ru-uk"
			}
		}
	}

	tinyASRMu.Lock()
	defer tinyASRMu.Unlock()

	if err := ensureTinyLIDLoadedLocked(modelDir); err != nil {
		return err
	}
	if fileExists(filepath.Join(modelDir, packStem+".tzf")) {
		return ensureTinyASRPackLoadedLocked(modelDir, packStem)
	}
	return nil
}

// localDownloadedCandidates returns a comma-separated list of language codes covered by locally cached .tzf packs.
func localDownloadedCandidates(modelDir string) string {
	entries, err := os.ReadDir(modelDir)
	if err != nil {
		return "en,ru,uk"
	}
	packs := make(map[string]bool)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tzf") {
			packs[strings.TrimSuffix(e.Name(), ".tzf")] = true
		}
	}
	var langs []string
	for _, code := range strings.Split(tinyASRAllLIDCandidates, ",") {
		if p, ok := tinyASRLangToPack[code]; ok && packs[p] {
			langs = append(langs, code)
		}
	}
	if len(langs) == 0 {
		return "en,ru,uk"
	}
	return strings.Join(langs, ",")
}

func detectLanguageWithTinyLIDLocked(samples []float32, candidates string) (string, float32, bool) {
	if tinyASRLIDPtr == 0 || len(samples) == 0 {
		return "", 0, false
	}
	cCand := cStringBytes(candidates)
	langBuf := make([]byte, 64)
	var prob float32

	ret, _, _ := procTinyLIDDetect.Call(
		tinyASRLIDPtr,
		uintptr(unsafe.Pointer(&samples[0])),
		uintptr(len(samples)),
		uintptr(unsafe.Pointer(&cCand[0])),
		uintptr(unsafe.Pointer(&langBuf[0])),
		uintptr(len(langBuf)),
		uintptr(unsafe.Pointer(&prob)),
	)
	if int32(ret) == 1 {
		return normalizeTinyASRLang(cErrString(langBuf)), prob, true
	}
	return "", 0, false
}

// TranscribeTinyASR transcribes 16kHz mono float32 PCM samples using Telegram TinyASR,
// returning the transcribed text and the detected/used language code.
func TranscribeTinyASR(samples []float32, cfg Config, hotwords []string) (string, string, error) {
	text, lang, _, err := TranscribeTinyASRWithTimestamps(samples, cfg, hotwords)
	return text, lang, err
}

// effectiveTinyASRSpokenLanguages returns the normalized, deduplicated list of languages
// the user speaks for TinyASR auto-detection (defaulting to ["en", "ml"] if unset).
// TinyLID is strictly restricted to this list so LocalFlow never misdetects or downloads
// packs for languages the user does not speak.
func effectiveTinyASRSpokenLanguages(cfg Config) []string {
	raw := cfg.TinyASRSpokenLanguages
	if len(raw) == 0 {
		return []string{"en", "ml"}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, code := range raw {
		norm := normalizeTinyASRLang(code)
		if norm == "" || norm == "auto" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	if len(out) == 0 {
		return []string{"en", "ml"}
	}
	return out
}

// hasMultipleNonEnglishPacks returns true when the user's spoken languages span >= 2 distinct
// non-English .tzf packs (e.g. Malayalam ta-te-kn-ml + Hindi hi-mr-ur), meaning no single pack
// contains both scripts and clause-level pause routing is needed for mid-utterance switches.
func hasMultipleNonEnglishPacks(spoken []string) bool {
	nonENPacks := make(map[string]struct{})
	for _, code := range spoken {
		if code == "en" {
			continue
		}
		if stem, ok := tinyASRLangToPack[code]; ok {
			nonENPacks[stem] = struct{}{}
		}
	}
	return len(nonENPacks) >= 2
}

type speechClause struct {
	startSample int
	endSample   int
}

// splitSpeechClauses segments an utterance at natural pauses (>= 240 ms low energy)
// while keeping each clause >= 1.4 s with 120 ms edge padding so multi-pack LID
// (e.g. English + Malayalam + Hindi in one recording) can route each clause to its own pack.
func splitSpeechClauses(samples []float32, sampleRate int) []speechClause {
	frameLen := sampleRate / 50 // 20 ms
	nFrames := len(samples) / frameLen
	if nFrames < 150 { // < 3.0 s: keep single pass
		return []speechClause{{0, len(samples)}}
	}
	rms := make([]float32, nFrames)
	var maxRMS float32
	for f := 0; f < nFrames; f++ {
		base := f * frameLen
		var sq float64
		for i := 0; i < frameLen; i++ {
			v := samples[base+i]
			sq += float64(v) * float64(v)
		}
		r := float32(math.Sqrt(sq / float64(frameLen)))
		rms[f] = r
		if r > maxRMS {
			maxRMS = r
		}
	}
	if maxRMS < 0.005 {
		return []speechClause{{0, len(samples)}}
	}
	silThresh := maxRMS * 0.08
	if silThresh < 0.003 {
		silThresh = 0.003
	}
	if silThresh > 0.015 {
		silThresh = 0.015
	}

	const minPauseFrames = 12  // 240 ms silence pause
	const minClauseFrames = 70 // 1.4 s minimum clause
	const padFrames = 6        // 120 ms context padding

	var cuts []int
	lastCut := 0
	silRun := 0
	for f := 0; f < nFrames; f++ {
		if rms[f] <= silThresh {
			silRun++
		} else {
			if silRun >= minPauseFrames {
				mid := f - silRun/2
				if mid-lastCut >= minClauseFrames && nFrames-mid >= minClauseFrames {
					cuts = append(cuts, mid)
					lastCut = mid
				}
			}
			silRun = 0
		}
	}
	if len(cuts) == 0 {
		return []speechClause{{0, len(samples)}}
	}

	clauses := make([]speechClause, 0, len(cuts)+1)
	prev := 0
	for _, c := range cuts {
		s0 := (prev - padFrames) * frameLen
		if s0 < 0 {
			s0 = 0
		}
		s1 := (c + padFrames) * frameLen
		if s1 > len(samples) {
			s1 = len(samples)
		}
		clauses = append(clauses, speechClause{s0, s1})
		prev = c
	}
	s0 := (prev - padFrames) * frameLen
	if s0 < 0 {
		s0 = 0
	}
	clauses = append(clauses, speechClause{s0, len(samples)})
	return clauses
}

// TranscribeTinyASRWithTimestamps transcribes 16kHz mono float32 PCM samples using Telegram TinyASR,
// returning the transcribed text, detected language code, and per-word timestamps for L3 prosodic fusion.
func TranscribeTinyASRWithTimestamps(samples []float32, cfg Config, hotwords []string) (string, string, []TimedWord, error) {
	if len(samples) == 0 {
		return "", "", nil, nil
	}

	langPref := normalizeTinyASRLang(cfg.TinyASRLanguage)
	if langPref == "auto" {
		spoken := effectiveTinyASRSpokenLanguages(cfg)
		if hasMultipleNonEnglishPacks(spoken) && len(samples) >= 3*16000 {
			// Whole-clip LID gate (benchmarked): if the entire recording is clearly one language
			// (prob >= 0.85), skip clause splitting completely (0.00 pp loss on pure EN & HI).
			modelDir := ResolveTinyASRModelDir(cfg)
			candidates := strings.Join(spoken, ",")
			tinyASRMu.Lock()
			_ = ensureTinyLIDLoadedLocked(modelDir)
			_, wholeProb, wholeOK := detectLanguageWithTinyLIDLocked(samples, candidates)
			tinyASRMu.Unlock()

			if !(wholeOK && wholeProb >= 0.85) {
				clauses := splitSpeechClauses(samples, 16000)
				if len(clauses) >= 2 {
					var combinedText string
					var allWords []TimedWord
					lastLang := spoken[0]
					for _, cl := range clauses {
						seg := samples[cl.startSample:cl.endSample]
						txt, lang, words, err := transcribeTinyASRSinglePass(seg, cfg, hotwords)
						if err != nil {
							return "", "", nil, err
						}
						if txt == "" {
							continue
						}
						lastLang = lang
						offsetSec := float64(cl.startSample) / 16000.0
						for i := range words {
							words[i].Start += offsetSec
							words[i].End += offsetSec
						}
						combinedText = stitchTranscriptOverlap(combinedText, txt)
						allWords = append(allWords, words...)
					}
					return combinedText, lastLang, allWords, nil
				}
			}
		}
	}

	return transcribeTinyASRSinglePass(samples, cfg, hotwords)
}

func transcribeTinyASRSinglePass(samples []float32, cfg Config, hotwords []string) (string, string, []TimedWord, error) {
	if len(samples) == 0 {
		return "", "", nil, nil
	}

	modelDir := ResolveTinyASRModelDir(cfg)
	langPref := normalizeTinyASRLang(cfg.TinyASRLanguage)

	// Step 1: Determine target language strictly within the user's configured spoken languages
	chosenLang := langPref
	if chosenLang == "auto" {
		spoken := effectiveTinyASRSpokenLanguages(cfg)
		if len(spoken) == 1 {
			// Single spoken language: skip TinyLID completely for zero misdetection & faster startup
			chosenLang = spoken[0]
		} else {
			hasEN, hasML := false, false
			for _, s := range spoken {
				if s == "en" {
					hasEN = true
				} else if s == "ml" {
					hasML = true
				}
			}

			candidates := strings.Join(spoken, ",")
			tinyASRMu.Lock()
			err := ensureTinyLIDLoadedLocked(modelDir)
			var detected string
			var prob float32
			var ok bool
			if err == nil {
				detected, prob, ok = detectLanguageWithTinyLIDLocked(samples, candidates)
			}
			tinyASRMu.Unlock()

			if err != nil {
				return "", "", nil, err
			}

			if ok && detected != "" && detected != "auto" {
				// Manglish-aware routing: when the user speaks both English and Malayalam,
				// only route directly to the English pack on very high confidence (>= 0.90).
				// Otherwise run the Malayalam pack with our M1 Hard-Zero Dual-Gate + M2 Trie,
				// which handles Manglish natively AND routes any remaining pure English to en-ru-uk.tzf.
				if hasEN && hasML && detected == "en" && prob < 0.90 {
					chosenLang = "ml"
					fmt.Printf("[TinyASR] LID=%s (p=%.2f < 0.90) among [%s]; routing to ml with M1+M2 code-mix gate\n", detected, prob, candidates)
				} else {
					chosenLang = detected
					fmt.Printf("[TinyASR] Detected language: %s (p=%.2f) among spoken [%s]\n", chosenLang, prob, candidates)
				}
			} else if hasML {
				chosenLang = "ml"
			} else {
				chosenLang = spoken[0]
			}
		}
	}

	// Step 2: Ensure the required language pack is downloaded
	packStem, err := EnsureTinyASRPackDownloaded(modelDir, chosenLang)
	if err != nil {
		return "", "", nil, err
	}

	// Step 3: Load pack and run full-context file transcription (beam=4, with confidence-triggered beam=8 rescue)
	tinyASRMu.Lock()
	defer tinyASRMu.Unlock()

	runFileDecode := func(pack string, lang string, beam uint32, enableCodeMix bool) (string, []TimedWord, int, error) {
		if err := ensureTinyASRPackLoadedLocked(modelDir, pack); err != nil {
			return "", nil, -1, err
		}

		cmActive := enableCodeMix && lang == "ml" && initTinyASRCodeMix()
		if cmActive {
			if len(hotwords) > 0 {
				addTinyASRCodeMixWords(hotwords)
			}
			setTinyASRCodeMixEnabled(true)
			defer setTinyASRCodeMixEnabled(false)
		}

		cLang := cStringBytes(lang)
		errBuf := make([]byte, 512)
		filePtr, _, _ := procTinyASRFileNew.Call(
			tinyASRModelPtr,
			uintptr(unsafe.Pointer(&cLang[0])),
			uintptr(beam), // 0 uses default beam=4; 8 used for low-confidence rescue
			uintptr(unsafe.Pointer(&errBuf[0])),
			uintptr(len(errBuf)),
		)
		if filePtr == 0 {
			return "", nil, -1, fmt.Errorf("tinyasr_file_new(%s) failed: %s", lang, cErrString(errBuf))
		}
		defer procTinyASRFileFree.Call(filePtr)

		// Optional context biasing from hotwords
		if len(hotwords) > 0 {
			seen := make(map[string]struct{}, len(hotwords))
			var cleaned []string
			for _, kw := range hotwords {
				kw = strings.TrimSpace(kw)
				if len(kw) < 2 || len(kw) > 48 {
					continue
				}
				low := strings.ToLower(kw)
				if _, dup := seen[low]; dup {
					continue
				}
				seen[low] = struct{}{}
				cleaned = append(cleaned, kw)
				if len(cleaned) >= 64 {
					break
				}
			}
			if len(cleaned) > 0 {
				cDesc := cStringBytes(strings.Join(cleaned, ", "))
				// score <= 0 uses default (1.5); on Windows x64 arg 5 is passed on stack
				procTinyASRFileSetContext.Call(
					filePtr,
					0,
					uintptr(unsafe.Pointer(&cDesc[0])),
					0,
					uintptr(math.Float32bits(0.0)),
				)
			}
		}

		var outBuilder strings.Builder
		var timedWords []TimedWord
		drainNext := func() {
			for {
				jsonPtr, _, _ := procTinyASRFileNext.Call(filePtr)
				if jsonPtr == 0 {
					break
				}
				raw := goStringFromPtr(jsonPtr)
				if raw == "" {
					continue
				}
				var words []tinyASRWord
				if err := json.Unmarshal([]byte(raw), &words); err != nil {
					continue
				}
				for _, w := range words {
					if w.Text == "" {
						continue
					}
					if outBuilder.Len() > 0 && !w.Join && !strings.HasSuffix(outBuilder.String(), "\n") {
						outBuilder.WriteByte(' ')
					}
					outBuilder.WriteString(w.Text)
					timedWords = append(timedWords, TimedWord{
						Text:       w.Text,
						Start:      w.Start,
						End:        w.End,
						Join:       w.Join,
						Confidence: w.Conf,
					})
				}
			}
		}

		// Push audio in 4-second chunks (64000 samples) and drain ready pieces
		const chunkSize = 64000
		for off := 0; off < len(samples); off += chunkSize {
			end := off + chunkSize
			if end > len(samples) {
				end = len(samples)
			}
			procTinyASRFilePush.Call(
				filePtr,
				uintptr(unsafe.Pointer(&samples[off])),
				uintptr(end-off),
			)
			drainNext()
		}

		procTinyASRFileFinish.Call(filePtr)
		drainNext()

		route := -1
		if cmActive {
			route = getTinyASRCodeMixLastRoute()
		}
		text := stripStrayTrailingQuotes(strings.TrimSpace(cleanExcessiveDots(cleanSoundTags(outBuilder.String()))))
		return text, timedWords, route, nil
	}

	text, timedWords, route, err := runFileDecode(packStem, chosenLang, 0, chosenLang == "ml")
	if err != nil {
		return "", chosenLang, nil, err
	}

	// M1 Hard-Zero Dual-Gate: if pure English was spoken while Malayalam pack ran,
	// seamlessly re-decode with the dedicated English pack (en-ru-uk.tzf) for 6.26% WER.
	if chosenLang == "ml" && route == 2 && fileExists(filepath.Join(modelDir, "en-ru-uk.tzf")) {
		fmt.Println("[TinyASR] CodeMix M1 detected pure English; routing to en-ru-uk.tzf")
		if enText, enWords, _, enErr := runFileDecode("en-ru-uk", "en", 0, false); enErr == nil && enText != "" {
			text, timedWords, chosenLang, packStem, route = enText, enWords, "en", "en-ru-uk", -1
		}
	}

	// Upgrade #7: Confidence-Triggered Second-Pass Rescue (0 ms cost on clear speech).
	// If mean acoustic confidence is low or >=40% of words are uncertain, retry once at beam=8
	// and keep the higher-confidence transcript.
	audioDurSec := float64(len(samples)) / 16000.0
	cp := BuildConfidenceProfile(timedWords)
	if cp.NeedsSecondPassRescue(audioDurSec) {
		fmt.Printf("[TinyASR] Low confidence (mean=%.2f, low=%d/%d); running beam=8 rescue pass\n", cp.MeanConf, cp.LowConfCount, cp.WordCount)
		if rText, rWords, rRoute, rErr := runFileDecode(packStem, chosenLang, 8, chosenLang == "ml"); rErr == nil && rText != "" {
			rcp := BuildConfidenceProfile(rWords)
			if rcp.MeanConf > cp.MeanConf+0.01 {
				fmt.Printf("[TinyASR] Rescue pass accepted (mean conf %.2f -> %.2f)\n", cp.MeanConf, rcp.MeanConf)
				text, timedWords, route = rText, rWords, rRoute
			}
		}
	}

	// M5 Loanword script policy: only when M1 confirmed code-mixed speech and Manglish mode is enabled.
	if chosenLang == "ml" && route == 1 && cfg.ManglishEnabled {
		text, timedWords = applyTinyASRLoanwordPolicy(text, timedWords)
	}

	return text, chosenLang, timedWords, nil
}
