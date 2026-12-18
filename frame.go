package main

// Frameless window: Gauge draws its own title bar in the page.
//
// The window keeps its normal styles (so Windows still gives it a shadow,
// rounded corners on Windows 11, Alt+F4, the taskbar button and minimize
// animations), but its non-client area is made zero-sized: the page covers
// the whole window. Moving and resizing are started from the page through
// bindings, which hand the mouse to Windows' own move/size loop.

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW   = user32.NewProc("CallWindowProcW")
	procReleaseCapture    = user32.NewProc("ReleaseCapture")
	procPostMessageW      = user32.NewProc("PostMessageW")

	dwmapi                    = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wsMaximizeBox = 0x00010000

	wmNCCalcSize    = 0x0083
	wmNCLButtonDown = 0x00A1
	wmSysCommand    = 0x0112

	htCaption = 2
	htLeft    = 10
	htRight   = 11

	scMinimize = 0xF020

	swpFrameChanged = 0x0020

	dwmaUseImmersiveDarkMode = 20
	dwmaCornerPreference     = 33
	dwmaBorderColor          = 34
	dwmcpRound               = 2
)

// GWL_STYLE (-16) and GWLP_WNDPROC (-4), as the unsigned values Windows reads.
var (
	gwlStyle   = ^uintptr(15)
	gwlWndProc = ^uintptr(3)
)

var (
	frameOnce    sync.Once
	frameOldProc uintptr
	frameProc    uintptr
)

// frameless removes the system title bar of hwnd. Call once, on the window's
// thread, before the window is shown.
func frameless(hwnd uintptr) {
	frameOnce.Do(func() {
		frameProc = windows.NewCallback(frameWndProc)
	})
	idx := gwlStyle
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, idx)
	procSetWindowLongPtrW.Call(hwnd, idx, style&^wsMaximizeBox) // no maximize: the height follows the content

	frameOldProc, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlWndProc, frameProc)

	dwmInt := func(attr uintptr, v uint32) {
		if procDwmSetWindowAttribute.Find() == nil {
			procDwmSetWindowAttribute.Call(hwnd, attr, uintptr(unsafe.Pointer(&v)), 4)
		}
	}
	dwmInt(dwmaUseImmersiveDarkMode, 1)
	dwmInt(dwmaCornerPreference, dwmcpRound) // Windows 11; ignored before
	dwmInt(dwmaBorderColor, 0x00302A26)      // COLORREF 0x00BBGGRR = #262A30, the page's line colour

	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
}

func frameWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmNCCalcSize && wp != 0 {
		return 0 // client area = whole window
	}
	r, _, _ := procCallWindowProcW.Call(frameOldProc, hwnd, msg, wp, lp)
	return r
}

// startMove lets Windows move the window with the mouse, as if its title bar
// had been pressed. Posted, so it runs from the message loop and not inside
// the WebView2 callback.
func startMove(hwnd uintptr) {
	procReleaseCapture.Call()
	procPostMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
}

// startResize does the same for the left or right edge.
func startResize(hwnd uintptr, edge string) {
	ht := uintptr(htRight)
	if edge == "left" {
		ht = htLeft
	}
	procReleaseCapture.Call()
	procPostMessageW.Call(hwnd, wmNCLButtonDown, ht, 0)
}

func minimizeWindow(hwnd uintptr) {
	procPostMessageW.Call(hwnd, wmSysCommand, scMinimize, 0)
}
