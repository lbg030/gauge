package main

// Small Win32 helpers. The program is Windows-only (WebView2).

import (
	"fmt"
	"hash/fnv"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32                    = windows.NewLazySystemDLL("user32.dll")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procGetWindowRect         = user32.NewProc("GetWindowRect")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procFindWindowW           = user32.NewProc("FindWindowW")
	procShowWindow            = user32.NewProc("ShowWindow")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procSetProcessDpiAwareCtx = user32.NewProc("SetProcessDpiAwarenessContext")
	procIsIconic              = user32.NewProc("IsIconic")
	procMessageBoxW           = user32.NewProc("MessageBoxW")
)

const (
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	swRestore     = 9
	createNoWin   = 0x08000000

	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "Gauge"
)

// hiddenProcess: child processes (agy) get no console window.
func hiddenProcess() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWin}
}

// setDPIAware: per-monitor v2, so WebView2 is sharp on scaled displays.
func setDPIAware() {
	if procSetProcessDpiAwareCtx.Find() == nil {
		procSetProcessDpiAwareCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	}
}

func setTopmost(hwnd uintptr, on bool) {
	after := ^uintptr(1) // HWND_NOTOPMOST = -2
	if on {
		after = ^uintptr(0) // HWND_TOPMOST = -1
	}
	procSetWindowPos.Call(hwnd, after, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

type rect struct{ Left, Top, Right, Bottom int32 }

func windowRect(hwnd uintptr) (WindowRect, bool) {
	var r rect
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if ok == 0 {
		return WindowRect{}, false
	}
	if minimized, _, _ := procIsIconic.Call(hwnd); minimized != 0 {
		return WindowRect{}, false
	}
	return WindowRect{X: r.Left, Y: r.Top, W: r.Right - r.Left, H: r.Bottom - r.Top}, true
}

// moveWindow places the window, if the spot is still on the virtual screen.
func moveWindow(hwnd uintptr, w WindowRect) {
	metric := func(i uintptr) int32 { v, _, _ := procGetSystemMetrics.Call(i); return int32(v) }
	vx, vy, vw, vh := metric(76), metric(77), metric(78), metric(79) // SM_X/Y/CX/CYVIRTUALSCREEN
	if w.X+60 > vx+vw || w.Y+30 > vy+vh || w.X+w.W < vx+60 || w.Y < vy-10 {
		return
	}
	procSetWindowPos.Call(hwnd, 0, uintptr(w.X), uintptr(w.Y), uintptr(w.W), uintptr(w.H), swpNoZOrder|swpNoActivate)
}

func resizeWindow(hwnd uintptr, width, height int32) {
	procSetWindowPos.Call(hwnd, 0, 0, 0, uintptr(width), uintptr(height), swpNoZOrder|swpNoMove|swpNoActivate)
}

// singleInstance: false when Gauge is already running; that window is
// brought forward instead.
// One instance per settings file (GAUGE_DIR gives a separate one).
func singleInstance(settingsFile string) (release func(), first bool) {
	h32 := fnv.New32a()
	h32.Write([]byte(strings.ToLower(settingsFile)))
	name, _ := windows.UTF16PtrFromString(fmt.Sprintf("Local\\GaugeDesktop-%08x", h32.Sum32()))
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		if h != 0 {
			windows.CloseHandle(h)
		}
		focusExisting()
		return func() {}, false
	}
	return func() {
		if h != 0 {
			windows.CloseHandle(h)
		}
	}, true
}

func focusExisting() {
	class, _ := windows.UTF16PtrFromString("webview")
	title, _ := windows.UTF16PtrFromString(windowTitle)
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)))
	if hwnd != 0 {
		procShowWindow.Call(hwnd, swRestore)
		procSetForegroundWindow.Call(hwnd)
	}
}

func messageBox(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x30) // MB_ICONWARNING
}

// Start with Windows: one value under HKCU\...\Run, pointing at this exe.
func autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil {
		return false
	}
	exe, _ := os.Executable()
	return strings.EqualFold(strings.Trim(v, `"`), exe)
}

// repairAutostart: when the start-with-Windows entry points at a gauge.exe
// that no longer exists (the folder was moved), point it at this one.
func repairAutostart() {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil {
		return
	}
	if _, err := os.Stat(strings.Trim(v, `"`)); err == nil {
		return
	}
	if exe, err := os.Executable(); err == nil {
		k.SetStringValue(runValue, `"`+exe+`"`)
	}
}

func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue(runValue); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(runValue, `"`+exe+`"`)
}

// iconID: the icon group in rsrc_windows_amd64.syso.
const iconID = 1

var (
	procLoadImageW   = user32.NewProc("LoadImageW")
	procSendMessageW = user32.NewProc("SendMessageW")
)

// setWindowIcons gives the title bar and the taskbar icons drawn for their
// exact size at the window's DPI, instead of one icon scaled by Windows.
func setWindowIcons(hwnd uintptr) {
	const (
		wmSetIcon = 0x0080
		iconSmall = 0
		iconBig   = 1
		imageIcon = 1
	)
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	h := windows.Handle(0)
	windows.GetModuleHandleEx(0, nil, &h)
	for _, it := range []struct{ kind, px uintptr }{{iconSmall, 16}, {iconBig, 32}} {
		size := it.px * dpi / 96
		icon, _, _ := procLoadImageW.Call(uintptr(h), iconID, imageIcon, size, size, 0)
		if icon != 0 {
			procSendMessageW.Call(hwnd, wmSetIcon, it.kind, icon)
		}
	}
}
