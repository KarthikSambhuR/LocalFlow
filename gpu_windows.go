package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var (
	dxgiDLL                  = syscall.NewLazyDLL("dxgi.dll")
	procCreateDXGIFact1      = dxgiDLL.NewProc("CreateDXGIFactory1")
	procSetEnvVarW           = kernel32.NewProc("SetEnvironmentVariableW")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	vulkanLineRegex          = regexp.MustCompile(`^\s*Vulkan\d+:\s*(.+)$`)
	vulkanMemSuffixRe        = regexp.MustCompile(`\s*\(\d+\s*MiB,\s*\d+\s*MiB\s+free\)\s*$`)
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// getTotalSystemRAMGB returns total installed physical RAM in GiB via Win32 GlobalMemoryStatusEx.
func getTotalSystemRAMGB() int {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r == 0 || ms.TotalPhys == 0 {
		return 8
	}
	gb := int((ms.TotalPhys + (1<<29)) >> 30) // round to nearest GiB
	if gb < 1 {
		gb = 1
	}
	return gb
}

// setEnvBoth updates both Go's process env cache and the Win32 environment block
// so native C/C++ DLLs calling getenv() see the updated value before init.
func setEnvBoth(key, val string) {
	_ = os.Setenv(key, val)
	kPtr, errK := syscall.UTF16PtrFromString(key)
	vPtr, errV := syscall.UTF16PtrFromString(val)
	if errK == nil && errV == nil {
		_, _, _ = procSetEnvVarW.Call(uintptr(unsafe.Pointer(kPtr)), uintptr(unsafe.Pointer(vPtr)))
	}
}

// unsetEnvBoth removes key from both Go's env cache and the Win32 environment block.
func unsetEnvBoth(key string) {
	_ = os.Unsetenv(key)
	if kPtr, err := syscall.UTF16PtrFromString(key); err == nil {
		_, _, _ = procSetEnvVarW.Call(uintptr(unsafe.Pointer(kPtr)), 0)
	}
}

// listVulkanDevicesFromLlamaServer enumerates Vulkan GPUs via llama-server.exe
// in a child process so ggml-vulkan.dll is not prematurely initialized in-process.
func listVulkanDevicesFromLlamaServer() ([]string, bool) {
	exePath := findLlamaServerExe()
	if exePath == "" {
		return nil, false
	}

	cmd := exec.Command(exePath, "--list-devices")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	dllDir := filepath.Dir(exePath)
	if !strings.HasSuffix(strings.ToLower(dllDir), "dll") {
		candidateDll := filepath.Join(dllDir, "dll")
		if _, err := os.Stat(candidateDll); err == nil {
			dllDir = candidateDll
		}
	}

	var env []string
	for _, entry := range os.Environ() {
		upper := strings.ToUpper(entry)
		if strings.HasPrefix(upper, "GGML_VK_VISIBLE_DEVICES=") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, fmt.Sprintf("PATH=%s;%s", dllDir, os.Getenv("PATH")))
	cmd.Env = env

	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}

	var devices []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		m := vulkanLineRegex.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		name := strings.TrimSpace(vulkanMemSuffixRe.ReplaceAllString(m[1], ""))
		if name != "" {
			devices = append(devices, name)
		}
	}
	if len(devices) == 0 {
		return nil, false
	}
	return devices, true
}

func isSoftwareGPU(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "microsoft") ||
		strings.Contains(lower, "llvmpipe") ||
		strings.Contains(lower, "basic render") ||
		strings.Contains(lower, "swiftshader")
}

func isIntegratedOrSoftwareGPU(name string) bool {
	lower := strings.ToLower(name)
	return isSoftwareGPU(name) ||
		strings.Contains(lower, "intel") ||
		strings.Contains(lower, "radeon(tm) graphics") ||
		strings.Contains(lower, "vega")
}

// findIntegratedGPU returns the first real hardware integrated GPU (Intel Iris/UHD/Arc or AMD Radeon iGPU),
// excluding software renderers like Microsoft Basic Render Driver.
func findIntegratedGPU(gpus []string) string {
	for _, g := range gpus {
		if isIntegratedOrSoftwareGPU(g) && !isSoftwareGPU(g) {
			return g
		}
	}
	return ""
}

// resolveVulkanGPUIndex returns the Vulkan device index matching selectedGPU.
// When selectedGPU is "" or "Default", it prefers a discrete GPU (NVIDIA/AMD) over an iGPU.
func resolveVulkanGPUIndex(selectedGPU string) int {
	gpus := GetGPUDevicesList()
	if len(gpus) == 0 {
		return 0
	}
	if selectedGPU == "" || selectedGPU == "Default" {
		for i, name := range gpus {
			if !isIntegratedOrSoftwareGPU(name) {
				return i
			}
		}
		return 0
	}
	for i, name := range gpus {
		if name == selectedGPU {
			return i
		}
	}
	for i, name := range gpus {
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(selectedGPU)) {
			return i
		}
	}
	targetNorm := normalizeGPUName(selectedGPU)
	if targetNorm != "" {
		for i, name := range gpus {
			norm := normalizeGPUName(name)
			if norm == targetNorm || strings.Contains(norm, targetNorm) || strings.Contains(targetNorm, norm) {
				return i
			}
		}
	}
	fmt.Printf("[GPU] Warning: selected Vulkan GPU %q not found in %v, falling back to index 0\n", selectedGPU, gpus)
	return 0
}

// configureProcessVulkanDevice sets GGML_VK_VISIBLE_DEVICES before in-process
// Whisper Vulkan initialization, returning the gpu_device index to pass to Whisper.
func configureProcessVulkanDevice(engine, selectedGPU string) int {
	if engine == "vulkan" {
		gpuIndex := resolveVulkanGPUIndex(selectedGPU)
		setEnvBoth("GGML_VK_VISIBLE_DEVICES", strconv.Itoa(gpuIndex))
		fmt.Printf("[GPU] Configured Vulkan device: %q -> index %d (GGML_VK_VISIBLE_DEVICES=%d)\n", selectedGPU, gpuIndex, gpuIndex)
		return gpuIndex
	}
	unsetEnvBoth("GGML_VK_VISIBLE_DEVICES")
	return 0
}

type dxgiGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorId              uint32
	DeviceId              uint32
	SubSysId              uint32
	Revision              uint32
	DedicatedVideoMemory  uint64
	DedicatedSystemMemory uint64
	SharedSystemMemory    uint64
	AdapterLuid           [2]uint32
	Flags                 uint32
}

type comObject struct {
	vtbl *[16]uintptr
}

func normalizeGPUName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "(r)", "")
	s = strings.ReplaceAll(s, "(tm)", "")
	return strings.Join(strings.Fields(s), " ")
}

// resolveDirectMLDeviceIndex maps a Vulkan-selected GPU name to its DXGI adapter
// index for ONNX Runtime DirectML, because DXGI ordering can differ from Vulkan.
// When selectedGPU is "" or "Default", it picks the hardware adapter with the most dedicated VRAM.
func resolveDirectMLDeviceIndex(selectedGPU string) int {
	autoDiscrete := selectedGPU == "" || selectedGPU == "Default"

	iidFactory1 := dxgiGUID{
		Data1: 0x770aae78,
		Data2: 0xf26f,
		Data3: 0x4dba,
		Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87},
	}

	var factory *comObject
	hr, _, _ := procCreateDXGIFact1.Call(
		uintptr(unsafe.Pointer(&iidFactory1)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if hr != 0 || factory == nil {
		return 0
	}
	defer syscall.SyscallN(factory.vtbl[2], uintptr(unsafe.Pointer(factory))) // Release

	targetNorm := normalizeGPUName(selectedGPU)
	fallbackIdx := -1
	bestVRAMIdx := 0
	var bestVRAM uint64

	for idx := uint32(0); ; idx++ {
		var adapter *comObject
		// IDXGIFactory1::EnumAdapters1 is vtable slot 12
		hrEnum, _, _ := syscall.SyscallN(
			factory.vtbl[12],
			uintptr(unsafe.Pointer(factory)),
			uintptr(idx),
			uintptr(unsafe.Pointer(&adapter)),
		)
		if hrEnum != 0 || adapter == nil {
			break
		}

		var desc dxgiAdapterDesc1
		// IDXGIAdapter1::GetDesc1 is vtable slot 10
		hrDesc, _, _ := syscall.SyscallN(
			adapter.vtbl[10],
			uintptr(unsafe.Pointer(adapter)),
			uintptr(unsafe.Pointer(&desc)),
		)
		syscall.SyscallN(adapter.vtbl[2], uintptr(unsafe.Pointer(adapter))) // Release

		if hrDesc != 0 {
			continue
		}
		// Skip DXGI_ADAPTER_FLAG_SOFTWARE (2)
		if desc.Flags&2 != 0 {
			continue
		}

		if autoDiscrete {
			if desc.DedicatedVideoMemory > bestVRAM {
				bestVRAM = desc.DedicatedVideoMemory
				bestVRAMIdx = int(idx)
			}
			continue
		}

		name := strings.TrimSpace(syscall.UTF16ToString(desc.Description[:]))
		if strings.EqualFold(name, strings.TrimSpace(selectedGPU)) {
			return int(idx)
		}
		if fallbackIdx == -1 && targetNorm != "" {
			norm := normalizeGPUName(name)
			if norm == targetNorm || strings.Contains(norm, targetNorm) || strings.Contains(targetNorm, norm) {
				fallbackIdx = int(idx)
			}
		}
	}

	if autoDiscrete {
		return bestVRAMIdx
	}
	if fallbackIdx >= 0 {
		return fallbackIdx
	}
	return 0
}
