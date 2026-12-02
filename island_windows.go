//go:build windows

package main

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// islandColors holds COLORREF values (0x00BBGGRR) for one theme. It is the
// single source of island colours; ensureGDI is the only place that turns
// these into GDI objects, and paint only reads them.
type islandColors struct {
	bg, title, secondary, div, orange uint32
	panelBorder, cardBg, cardBorder   uint32
	hoverBorder, pillBg, pillBorder   uint32
	pressedBorder, pressedCardBg      uint32
}

// islandPalette returns the fixed island palette for the given theme.
// Values mirror the expiry-card palette exactly.
func islandPalette(dark bool) islandColors {
	if dark {
		return islandColors{
			bg:            0x00271811, // #111827
			title:         0x00FFFFFF, // #FFFFFF
			secondary:     0x00AFA39C, // #9CA3AF
			div:           0x0037291F, // #1F2937
			orange:        0x001673F9, // #F97316
			panelBorder:   0x0063554B, // #4B5563
			cardBg:        0x0037291F, // #1F2937
			cardBorder:    0x00515137, // #374151
			hoverBorder:   0x0063554B, // #4B5563
			pillBg:        0x0037291F, // #1F2937
			pillBorder:    0x00515137, // #374151
			pressedBorder: 0x0080726B, // #6B7280 (one step past hover)
			pressedCardBg: 0x00515137, // #374151
		}
	}
	return islandColors{
		bg:            0x00FBFAF9, // #F9FAFB
		title:         0x00182711, // #111827
		secondary:     0x0080726B, // #6B7280
		div:           0x00EBE7E5, // #E5E7EB
		orange:        0x000C58EA, // #EA580C
		panelBorder:   0x00EBE7E5, // #E5E7EB
		cardBg:        0x00FFFFFF, // #FFFFFF
		cardBorder:    0x00EBE7E5, // #E5E7EB
		hoverBorder:   0x00DBD5D1, // #D1D5DB
		pillBg:        0x00FFFFFF, // #FFFFFF
		pillBorder:    0x00EBE7E5, // #E5E7EB
		pressedBorder: 0x00AFA39C, // #9CA3AF (darker than hover, visible on white)
		pressedCardBg: 0x00F6F4F3, // #F3F4F6
	}
}

const (
	islandClassName     = "MeCountdownIslandWindow"
	islandWMCommand     = wmAppCommand + 20
	islandWMMouseHover  = 0x02A1
	islandWMMouseLeave  = 0x02A3
	islandTMEHover      = 0x00000001
	islandTMELeave      = 0x00000002
	islandTimerLeave    = uintptr(1)
	islandTimerPulse    = uintptr(2)
	islandTimerAnim     = uintptr(3)
	islandTimerTick     = uintptr(4)
	islandTimerLeaveRow = uintptr(5)
	islandTimerFull     = uintptr(6)
	islandExNoActivate  = 0x08000000
	islandExLayered     = 0x00080000
	islandWSPopup       = 0x80000000
	islandSWPShowWindow = 0x0040
	islandSWPNoActivate = 0x0010
	islandSWPNoZOrder   = 0x0004
	islandSWPNoSize     = 0x0001
	islandWheelDelta    = 120
	islandBaseWidth     = islandCollapsedWidth
	islandBaseHeight    = 36
	islandRowHeight     = 52
	islandMaxRows       = 6
	islandCollapsedMin  = 160
	islandCollapsedMax  = 300
	islandCollapsedPad  = 12
	islandCollapsedGap  = 8
	islandWMNCHitTest   = 0x0084
	islandHTTransparent = ^uintptr(0) // HTTRANSPARENT
	islandHTClient      = 0x00000001
	islandULWAlpha      = 0x00000002
	islandACSrcOver     = 0x00
	islandACSrcAlpha    = 0x01
)

type islandTrackMouseEvent struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

var (
	islandUser32                   = syscall.NewLazyDLL("user32.dll")
	islandGDI32                    = syscall.NewLazyDLL("gdi32.dll")
	islandProcTrackMouseEvent      = islandUser32.NewProc("TrackMouseEvent")
	islandProcRoundRect            = islandGDI32.NewProc("RoundRect")
	islandProcCreatePen            = islandGDI32.NewProc("CreatePen")
	islandProcGetCursorPos         = islandUser32.NewProc("GetCursorPos")
	islandProcGetWindowRect        = islandUser32.NewProc("GetWindowRect")
	islandProcSetWindowPos         = islandUser32.NewProc("SetWindowPos")
	islandProcGetSystemMetrics     = islandUser32.NewProc("GetSystemMetrics")
	islandProcInvalidateRect       = islandUser32.NewProc("InvalidateRect")
	islandProcGetStockObject       = islandGDI32.NewProc("GetStockObject")
	islandProcRegisterClassEx      = islandUser32.NewProc("RegisterClassExW")
	islandProcCreateWindowEx       = islandUser32.NewProc("CreateWindowExW")
	islandProcDestroyWindow        = islandUser32.NewProc("DestroyWindow")
	islandProcShowWindow           = islandUser32.NewProc("ShowWindow")
	islandProcSetTimer             = islandUser32.NewProc("SetTimer")
	islandProcKillTimer            = islandUser32.NewProc("KillTimer")
	islandProcDefWindowProc        = islandUser32.NewProc("DefWindowProcW")
	islandProcGetModuleHandle      = syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW")
	islandProcFillRect             = islandUser32.NewProc("FillRect")
	islandProcCreateSolidBrush     = islandGDI32.NewProc("CreateSolidBrush")
	islandProcDeleteObject         = islandGDI32.NewProc("DeleteObject")
	islandProcSelectObject         = islandGDI32.NewProc("SelectObject")
	islandProcSetTextColor         = islandGDI32.NewProc("SetTextColor")
	islandProcSetBkMode            = islandGDI32.NewProc("SetBkMode")
	islandProcDrawText             = islandUser32.NewProc("DrawTextW")
	islandProcCreateFont           = islandGDI32.NewProc("CreateFontW")
	islandProcBeginPaint           = islandUser32.NewProc("BeginPaint")
	islandProcEndPaint             = islandUser32.NewProc("EndPaint")
	islandProcGetClientRect        = islandUser32.NewProc("GetClientRect")
	islandProcPostMessage          = islandUser32.NewProc("PostMessageW")
	islandProcGetMessage           = islandUser32.NewProc("GetMessageW")
	islandProcTranslateMessage     = islandUser32.NewProc("TranslateMessage")
	islandProcDispatchMessage      = islandUser32.NewProc("DispatchMessageW")
	islandProcPostQuitMessage      = islandUser32.NewProc("PostQuitMessage")
	islandProcGetDpiForWindow      = islandUser32.NewProc("GetDpiForWindow")
	islandProcGetDC                = islandUser32.NewProc("GetDC")
	islandProcReleaseDC            = islandUser32.NewProc("ReleaseDC")
	islandProcGetTextExtentPoint32 = islandGDI32.NewProc("GetTextExtentPoint32W")
	islandProcUpdateLayeredWindow  = islandUser32.NewProc("UpdateLayeredWindow")
	islandProcMonitorFromWindow    = islandUser32.NewProc("MonitorFromWindow")
	islandProcGetMonitorInfoW      = islandUser32.NewProc("GetMonitorInfoW")
	islandProcCreateDIBSection     = islandGDI32.NewProc("CreateDIBSection")
	islandProcCreateCompatibleDC   = islandGDI32.NewProc("CreateCompatibleDC")
	islandProcDeleteDC             = islandGDI32.NewProc("DeleteDC")
	islandProcSetCapture           = islandUser32.NewProc("SetCapture")
	islandProcReleaseCapture       = islandUser32.NewProc("ReleaseCapture")
	islandProcGetForegroundWindow  = islandUser32.NewProc("GetForegroundWindow")
	islandProcIsZoomed             = islandUser32.NewProc("IsZoomed")
	islandProcGetWindowThreadPID   = islandUser32.NewProc("GetWindowThreadProcessId")
	islandProcGetClassNameW        = islandUser32.NewProc("GetClassNameW")
	islandProcClientToScreen       = islandUser32.NewProc("ClientToScreen")
	islandProcGetCurrentPID        = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentProcessId")
	islandClassMu                  sync.Mutex
	islandClassRegistered          bool
	// islandBackends maps window handles to their backend. The window
	// procedure runs on the GUI thread while the backend is created and
	// torn down from the plugin, so the lookup is guarded by a mutex:
	// the old package-level pointer was read and written without one.
	islandBackendsMu sync.Mutex
	islandBackends   = map[uintptr]*islandWinBackend{}
)

func registerIslandBackend(hwnd uintptr, b *islandWinBackend) {
	islandBackendsMu.Lock()
	islandBackends[hwnd] = b
	islandBackendsMu.Unlock()
}

func lookupIslandBackend(hwnd uintptr) *islandWinBackend {
	islandBackendsMu.Lock()
	defer islandBackendsMu.Unlock()
	return islandBackends[hwnd]
}

func unregisterIslandBackend(hwnd uintptr) {
	islandBackendsMu.Lock()
	delete(islandBackends, hwnd)
	islandBackendsMu.Unlock()
}

type islandCommand struct {
	kind    int
	enabled bool
	dark    bool
	offset  int
	items   []trayTimerSnapshot
	pending bool
}

const (
	islandCmdEnable = iota + 1
	islandCmdRefresh
	islandCmdHide
	islandCmdDarkMode
	islandCmdOffset
	islandCmdFull
)

type islandWinBackend struct {
	callbacks     islandCallbacks
	ready         chan bool
	cmdMu         sync.Mutex
	commands      []islandCommand
	hwnd          uintptr
	enabled       bool
	dark          bool
	colors        islandColors
	visible       atomic.Bool
	expanded      bool
	hasPending    bool
	items         []trayTimerSnapshot
	scroll        int
	dpi           int
	width         int
	height        int
	font          uintptr
	mouseTracking bool
	hoverRow      int
	hoverHalf     int
	pressed       bool
	pressedRow    int
	pressedHalf   int
	// Top-edge drag state and persisted horizontal offset.
	offset, dragStartOffset int
	dragArmed, dragging     bool
	dragStartX, dragStartY  int
	grabX                   int
	dragMagnet, magnetHeld  bool
	snap                    animation
	snapFromX, snapToX      int
	snapping                bool
	hideFullscreen          bool
	fullHidden              bool
	lastFullHwnd            uintptr
	lastFullPID             uint32
	leavingID               string
	leavingAction           string
	leaveStart              time.Time
	leaveProgress           float64
	collapsedTitle          string
	collapsedText           string
	collapsedExtra          int
	collapsedPending        bool
	spring                  spring
	animLast                time.Time
	animKind                int
	animating               bool
	alpha                   int
	corner                  int
	animFromW               int
	animFromH               int
	animFromC               int
	animToW                 int
	animToH                 int
	animToC                 int
	failed                  bool
	// Derived caches, invalidated only when their inputs change.
	// visibleCache holds the sorted running+paused+pending snapshot;
	// leavingCache is the visible index of the row mid-leave (-1: none);
	// modelCache is the view model (its remaining-time text only changes
	// once a second, so the 1s tick invalidates it).
	visibleCache      []trayTimerSnapshot
	visibleCacheValid bool
	leavingCache      int
	leavingCacheValid bool
	modelCache        islandViewModel
	modelCacheValid   bool
	// GDI objects for the fixed island colours, created once by ensureGDI
	// and deleted by destroyGDI when the message loop exits. paint only
	// selects them in and out, never deletes them.
	brushBg, brushDiv, brushCard, brushPill, brushCardPressed  uintptr
	penOutline, penCard, penCardHover, penPill, penCardPressed uintptr
	// Last alpha applied by the breathing pulse (-1: none yet). The pulse
	// skips the system call while the value is unchanged and no size
	// animation is running.
	lastPulseAlpha int
	// DIB backing store for UpdateLayeredWindow. dibDC draws into
	// dibBitmap; dibBits points at its pixels. The bitmap is sized to
	// the largest island ever shown and never shrunk; present() only
	// uploads the current window rectangle from its top-left corner.
	dibDC        uintptr
	dibBitmap    uintptr
	dibOldBitmap uintptr
	dibBits      unsafe.Pointer
	dibW         int
	dibH         int
	// Alpha mask for the current window size and corner, cached until
	// the geometry changes. mask[i] is the coverage of pixel i.
	dibMask       []byte
	dibMaskW      int
	dibMaskH      int
	dibMaskCorner int
}

type islandMessage struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       point
	lPrivate uint32
}

type islandBitmapInfoHeader struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
}

type islandBitmapInfo struct {
	header islandBitmapInfoHeader
	colors uint32 // one RGBQUAD; unused for 32bpp BI_RGB
}

type islandBlendFunction struct {
	blendOp             byte
	blendFlags          byte
	sourceConstantAlpha byte
	alphaFormat         byte
}

type islandSize struct {
	cx, cy int32
}

func newIslandBackend(callbacks islandCallbacks) islandBackend {
	b := &islandWinBackend{callbacks: callbacks, ready: make(chan bool, 1), dpi: 96, width: islandBaseWidth, height: islandBaseHeight, hoverRow: -1, hoverHalf: -1, pressedRow: -1, pressedHalf: -1, lastPulseAlpha: -1, alpha: 255, dark: true, hideFullscreen: true, colors: islandPalette(true)}
	go b.loop()
	<-b.ready
	return b
}

func (b *islandWinBackend) post(command islandCommand) {
	b.cmdMu.Lock()
	b.commands = append(b.commands, command)
	hwnd := b.hwnd
	b.cmdMu.Unlock()
	if hwnd != 0 {
		islandProcPostMessage.Call(hwnd, uintptr(islandWMCommand), 0, 0)
	}
}

func (b *islandWinBackend) SetEnabled(enabled bool) {
	b.post(islandCommand{kind: islandCmdEnable, enabled: enabled})
}

func (b *islandWinBackend) Refresh(items []trayTimerSnapshot, hasPending bool) {
	b.post(islandCommand{kind: islandCmdRefresh, items: append([]trayTimerSnapshot(nil), items...), pending: hasPending})
}

func (b *islandWinBackend) Hide() { b.post(islandCommand{kind: islandCmdHide}) }

func (b *islandWinBackend) SetDarkMode(dark bool) {
	b.post(islandCommand{kind: islandCmdDarkMode, dark: dark})
}

func (b *islandWinBackend) SetIslandOffset(offset int) {
	b.post(islandCommand{kind: islandCmdOffset, offset: offset})
}

func (b *islandWinBackend) SetHideFullscreen(enabled bool) {
	b.post(islandCommand{kind: islandCmdFull, enabled: enabled})
}

func (b *islandWinBackend) Visible() bool { return b.visible.Load() }

func (b *islandWinBackend) drain() {
	b.cmdMu.Lock()
	commands := b.commands
	b.commands = nil
	b.cmdMu.Unlock()
	for _, command := range commands {
		switch command.kind {
		case islandCmdEnable:
			b.enabled = command.enabled
			if !b.enabled {
				b.hideOnGUI()
			} else {
				b.updateVisibility()
			}
		case islandCmdRefresh:
			// If a row is mid-leave, settle it before replacing the snapshot.
			// This guarantees exactly-once even when a refresh removes it.
			b.finishLeave()
			b.items = command.items
			b.hasPending = command.pending
			b.invalidateVisible()
			b.invalidateModel()
			b.updateVisibility()
		case islandCmdHide:
			b.hideOnGUI()
		case islandCmdDarkMode:
			if b.dark == command.dark {
				break
			}
			b.dark = command.dark
			b.colors = islandPalette(command.dark)
			// Theme switch is delete-then-create on the GUI thread; paint
			// never deletes GDI objects, so nothing is selected here.
			b.destroyGDI()
			b.ensureGDI()
			b.render()
		case islandCmdOffset:
			b.offset = command.offset
			b.layout()
		case islandCmdFull:
			b.hideFullscreen = command.enabled
			if !b.hideFullscreen {
				b.clearFullHidden()
			}
			b.updateFullscreenTimer()
		}
	}
}

func (b *islandWinBackend) loop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !b.ensureWindow() {
		b.ready <- false
		if b.callbacks.Failed != nil {
			b.callbacks.Failed()
		}
		return
	}
	b.ready <- true
	var message islandMessage
	for {
		result, _, _ := islandProcGetMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		islandProcTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		islandProcDispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
	}
	if b.font != 0 {
		islandProcDeleteObject.Call(b.font)
		b.font = 0
	}
	b.destroyGDI()
	b.destroyDIB()
	// Window teardown is the final safety net for a leave animation.
	b.finishLeave()
	if b.hwnd != 0 {
		hwnd := b.hwnd
		islandProcDestroyWindow.Call(hwnd)
		// Unregister after the destroy: WM_DESTROY still needs the
		// backend (finishLeave runs there).
		unregisterIslandBackend(hwnd)
		b.hwnd = 0
	}
}

func (b *islandWinBackend) ensureWindow() bool {
	islandClassMu.Lock()
	defer islandClassMu.Unlock()
	if !islandClassRegistered {
		name, _ := syscall.UTF16PtrFromString(islandClassName)
		instance, _, _ := islandProcGetModuleHandle.Call(0)
		class := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), lpfnWndProc: syscall.NewCallback(islandWndProc), hInstance: instance, lpszClassName: name}
		result, _, _ := islandProcRegisterClassEx.Call(uintptr(unsafe.Pointer(&class)))
		if result == 0 {
			return false
		}
		islandClassRegistered = true
	}
	name, _ := syscall.UTF16PtrFromString(islandClassName)
	title, _ := syscall.UTF16PtrFromString("倒计时灵动岛")
	instance, _, _ := islandProcGetModuleHandle.Call(0)
	hwnd, _, _ := islandProcCreateWindowEx.Call(
		uintptr(wsExTool|wsExTopmost|islandExLayered|islandExNoActivate),
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)),
		uintptr(islandWSPopup), 0, 0, 1, 1, 0, 0, instance, 0,
	)
	if hwnd == 0 {
		return false
	}
	b.hwnd = hwnd
	b.dpi = b.getDPI()
	// The layered window starts fully transparent; the first render
	// presents the DIB with UpdateLayeredWindow.
	// Register only once the window is fully built; messages that arrive
	// during creation (WM_NCCREATE, WM_CREATE, ...) get default handling
	// from DefWindowProc until then.
	registerIslandBackend(hwnd, b)
	return true
}

func islandWndProc(hwnd uintptr, message, wParam, lParam uintptr) uintptr {
	// Messages that arrive during window creation, before the backend is
	// registered, fall through to DefWindowProc.
	b := lookupIslandBackend(hwnd)
	if b == nil {
		result, _, _ := islandProcDefWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return result
	}
	{
		switch message {
		case wmPaint:
			b.paint()
			return 0
		case islandWMNCHitTest:
			// lParam carries screen coordinates. Transparent corners
			// stay click-through, as they were with the window region.
			var bounds rect
			if ok, _, _ := islandProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok != 0 {
				x := int(int16(lParam)) - int(bounds.left)
				y := int(int16(lParam>>16)) - int(bounds.top)
				if !islandPointInRoundedRect(x, y, b.width, b.height, b.corner) {
					return uintptr(islandHTTransparent)
				}
				return uintptr(islandHTClient)
			}
		case islandWMCommand:
			b.drain()
			return 0
		case wmMouseMove:
			x, y := int(int16(lParam)), int(int16(lParam>>16))
			// dragMove also promotes an armed press into a drag once the
			// movement passes the click threshold.
			if b.dragging || b.dragArmed {
				b.dragMove(x, y)
				return 0
			}
			b.trackMouse()
			b.updateHover(x, y)
		case islandWMMouseHover:
			// TME_HOVER is one-shot; re-arm it after expanding so a later
			// move-in still opens the panel.
			b.mouseTracking = false
			b.trackMouse()
			// The re-arm above makes WM_MOUSEHOVER fire again after 1ms of
			// stillness, so only expand once: restarting the enter animation
			// on every hover event repainted the panel non-stop and the
			// hover highlight visibly flickered.
			if !b.expanded {
				b.expanded = true
				b.invalidateModel()
				b.startIslandAnimation(animEnter)
			}
			return 0
		case islandWMMouseLeave:
			b.mouseTracking = false
			b.onPointerLeave()
			islandProcSetTimer.Call(hwnd, islandTimerLeave, 300, 0)
			return 0
		case wmTimer:
			switch wParam {
			case islandTimerLeave:
				islandProcKillTimer.Call(hwnd, islandTimerLeave)
				if !b.pointerInside() {
					b.onPointerLeave()
					b.expanded = false
					b.invalidateModel()
					b.startIslandAnimation(animExit)
				}
			case islandTimerPulse:
				// Gentle breathing pulse while at least one timer awaits acknowledgement.
				// 250..255 over 2s: no whole-window flicker.
				phase := float64(time.Now().UnixNano()%int64(2000*time.Millisecond)) / float64(2000*time.Millisecond)
				alpha := byte(250 + int(5*(0.5+0.5*math.Sin(phase*2*math.Pi))))
				// The byte value repeats across ticks; skip the system call
				// while it is unchanged and no size animation is
				// rewriting alpha in the meantime.
				if b.animating || int(alpha) != b.lastPulseAlpha {
					b.lastPulseAlpha = int(alpha)
					// Only the global alpha changed: re-present the
					// existing DIB instead of redrawing it.
					b.alpha = int(alpha)
					b.present()
				}
			case islandTimerAnim:
				now := time.Now()
				if b.snapping {
					b.stepSnap(now)
					return 0
				}
				dt := now.Sub(b.animLast)
				if dt < 0 {
					dt = 0
				}
				b.animLast = now
				done := b.spring.step(dt)
				progress := b.spring.x // unclamped: the spring's overshoot is the bounce
				frame := clamp01(progress)
				alpha := byte(245 + int(10*frame))
				if b.animKind == animExit {
					alpha = byte(255 - int(10*frame))
				}
				// The frame alpha is picked up by the render that
				// applyAnimFrame triggers through InvalidateRect.
				b.alpha = int(alpha)
				b.applyAnimFrame(progress)
				if done {
					islandProcKillTimer.Call(hwnd, islandTimerAnim)
					b.animating = false
					b.alpha = 255
					b.lastPulseAlpha = 255
					b.layout()
				}
			case islandTimerLeaveRow:
				b.stepLeave()
			case islandTimerFull:
				b.pollFullscreen()
			case islandTimerTick:
				// The remaining-time text is the only per-second change.
				b.invalidateModel()
				scoped := false
				if b.expanded {
					// Invalidate just the rows band; the title and bottom
					// bar are static. The collapsed pill takes the full
					// window.
					rows := len(b.visibleItems())
					if rows > islandMaxRows {
						rows = islandMaxRows
					}
					if rows > 0 {
						r := rect{left: 0, top: int32(b.scale(58)), right: int32(b.width), bottom: int32(b.scale(58) + rows*b.scale(islandRowHeight))}
						islandProcInvalidateRect.Call(hwnd, uintptr(unsafe.Pointer(&r)), 1)
						scoped = true
					}
				}
				if !scoped {
					islandProcInvalidateRect.Call(hwnd, 0, 1)
				}
			}
			return 0
		case wmDpiChanged:
			b.dpi = b.getDPI()
			// The suggested rect comes from the monitor that moved to a new
			// DPI; refresh the cached work area before repositioning.
			b.layout()
			x, y := b.islandTopPoint(b.width)
			islandProcSetWindowPos.Call(b.hwnd, 0, uintptr(x), uintptr(y), 0, 0, islandSWPNoActivate|islandSWPNoZOrder|islandSWPNoSize|islandSWPShowWindow)
			return 0
		case wmMouseWheel:
			delta := int16(uint16(wParam >> 16))
			maxScroll := len(b.visibleItems()) - islandMaxRows
			if maxScroll < 0 {
				maxScroll = 0
			}
			if delta < 0 && b.scroll < maxScroll {
				b.scroll++
				b.invalidateLeaving()
			} else if delta > 0 && b.scroll > 0 {
				b.scroll--
				b.invalidateLeaving()
			}
			b.layout()
			return 0
		case wmLButtonDown:
			x, y := int(int16(lParam)), int(int16(lParam>>16))
			b.pressAt(x, y)
			b.dragBegin(x, y)
			return 0
		case wmLButtonUp:
			if b.dragging {
				b.dragEnd()
				return 0
			}
			b.dragArmed = false
			b.releasePress()
			b.handleClick(int(int16(lParam)), int(int16(lParam>>16)))
			return 0
		case wmKeyDown:
			// Esc cancels an in-flight drag and restores the original offset.
			if wParam == 0x1B && (b.dragging || b.dragArmed) {
				b.dragCancel()
				return 0
			}
		case wmDestroy:
			b.finishLeave()
		}
	}
	result, _, _ := islandProcDefWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func (b *islandWinBackend) getDPI() int {
	if b.hwnd != 0 {
		dpi, _, _ := islandProcGetDpiForWindow.Call(b.hwnd)
		if dpi > 0 {
			return int(dpi)
		}
	}
	return 96
}

func (b *islandWinBackend) scale(value int) int {
	dpi := b.dpi
	if dpi <= 0 {
		dpi = 96
	}
	return value * dpi / 96
}

func (b *islandWinBackend) startIslandAnimation(kind int) {
	if b.hwnd == 0 {
		return
	}
	// A new animation starts from the current size (x=0). On reversal the
	// inherited velocity is converted between pixel spans, so the first frame
	// keeps moving at the same pixel speed instead of jumping size.
	reversing := b.animating && b.animKind != kind
	oldX, oldV := b.spring.x, b.spring.v
	oldSpan := float64(b.animToW - b.animFromW)
	toW, toH, toC := b.islandTargetSize()
	newSpan := float64(toW - b.width)
	x, v := 0.0, 0.0
	if reversing {
		x, v = springReverse(oldX, oldV, oldSpan, newSpan)
	}
	b.cancelIslandAnimation()
	spec := islandExpandSpring
	if kind == animExit {
		spec = islandCollapseSpring
	}
	b.spring = newSpring(spec.stiffness, spec.damping, spec.mass)
	b.spring.reset(x, v, 1)
	fromC := b.corner
	if fromC == 0 {
		fromC = b.scale(36)
	}
	b.animFromW, b.animFromH, b.animFromC = b.width, b.height, fromC
	b.animToW, b.animToH, b.animToC = toW, toH, toC
	b.animKind = kind
	b.animLast = time.Now()
	b.animating = true
	islandProcSetTimer.Call(b.hwnd, islandTimerAnim, animationFrameInterval, 0)
}

func (b *islandWinBackend) cancelIslandAnimation() {
	if b.hwnd != 0 && b.animating {
		islandProcKillTimer.Call(b.hwnd, islandTimerAnim)
	}
	b.animating = false
	b.animKind = animNone
	b.spring.v = 0
}

func (b *islandWinBackend) applyAnimFrame(progress float64) {
	w := b.animFromW + int(float64(b.animToW-b.animFromW)*progress)
	h := b.animFromH + int(float64(b.animToH-b.animFromH)*progress)
	c := b.animFromC + int(float64(b.animToC-b.animFromC)*progress)
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	if c < 1 {
		c = 1
	}
	b.applyIslandSize(w, h, c)
}

func (b *islandWinBackend) updateVisibility() {
	if b.failed || !b.enabled {
		b.hideOnGUI()
		return
	}
	model := b.islandModel()
	if !model.Visible {
		b.hideOnGUI()
		return
	}
	b.visible.Store(true)
	b.updateFullscreenTimer()
	if b.hasPending {
		islandProcSetTimer.Call(b.hwnd, 2, 80, 0)
	} else {
		islandProcKillTimer.Call(b.hwnd, 2)
		b.alpha = 255
		b.lastPulseAlpha = 255
	}
	b.layout()
	// One-second tick: the collapsed text and the expanded rows show the
	// remaining time computed at paint time, so invalidating once a second
	// makes the island count down live instead of only on scheduler wakes.
	islandProcSetTimer.Call(b.hwnd, islandTimerTick, 1000, 0)
}

func (b *islandWinBackend) hideOnGUI() {
	// A pending row's action must not be lost just because the panel is
	// collapsing/hiding mid-animation. Settle it before hiding.
	b.finishLeave()
	b.clearHover()
	b.releasePress()
	b.visible.Store(false)
	b.expanded = false
	b.scroll = 0
	b.invalidateLeaving()
	b.invalidateModel()
	if b.hwnd != 0 {
		islandProcKillTimer.Call(b.hwnd, islandTimerLeave)
		islandProcKillTimer.Call(b.hwnd, islandTimerPulse)
		islandProcKillTimer.Call(b.hwnd, islandTimerAnim)
		islandProcKillTimer.Call(b.hwnd, islandTimerTick)
		islandProcKillTimer.Call(b.hwnd, islandTimerLeaveRow)
		islandProcShowWindow.Call(b.hwnd, swHide)
	}
}

type islandTextSize struct {
	cx int32
	cy int32
}

func (b *islandWinBackend) textExtent(hdc uintptr, text string) int {
	if hdc == 0 || text == "" {
		return 0
	}
	old := uintptr(0)
	if b.font != 0 {
		old, _, _ = islandProcSelectObject.Call(hdc, b.font)
	}
	wide, err := syscall.UTF16FromString(text)
	if err != nil {
		if old != 0 {
			islandProcSelectObject.Call(hdc, old)
		}
		return 0
	}
	var size islandTextSize
	islandProcGetTextExtentPoint32.Call(hdc, uintptr(unsafe.Pointer(&wide[0])), uintptr(len(wide)-1), uintptr(unsafe.Pointer(&size)))
	if old != 0 {
		islandProcSelectObject.Call(hdc, old)
	}
	return int(size.cx)
}

func (b *islandWinBackend) collapsedWidth() int {
	model := b.islandModel()
	b.collapsedTitle = model.CollapsedTitle
	b.collapsedExtra = model.CollapsedExtra
	b.collapsedText = model.CollapsedText
	b.collapsedPending = model.HasPending
	if b.hwnd == 0 {
		return b.scale(islandCollapsedWidth)
	}
	hdc, _, _ := islandProcGetDC.Call(b.hwnd)
	if hdc == 0 {
		return b.scale(islandCollapsedWidth)
	}
	defer islandProcReleaseDC.Call(b.hwnd, hdc)

	title := model.CollapsedTitle
	text := model.CollapsedText
	extra := ""
	if model.CollapsedExtra > 0 {
		extra = "+" + strconv.Itoa(model.CollapsedExtra)
	}
	// text and extra never change while the title is being truncated;
	// measure them once instead of on every loop pass.
	textWidth := b.textExtent(hdc, text)
	extraWidth := 0
	if extra != "" {
		extraWidth = b.textExtent(hdc, extra)
	}
	measure := func(candidate string) int {
		titleW := 0
		if candidate != "" {
			titleW = b.textExtent(hdc, candidate)
		}
		return islandCollapsedWidthFor(titleW, textWidth, extraWidth, b.scale(islandCollapsedPad), b.scale(islandCollapsedGap))
	}
	width := measure(title)
	limit := b.scale(islandCollapsedMax)
	for width > limit && title != "" {
		runes := []rune(title)
		if len(runes) > 1 {
			title = string(runes[:len(runes)-1])
			if title != "" && !strings.HasSuffix(title, "…") {
				title += "…"
			}
		} else {
			title = ""
		}
		width = measure(title)
	}
	b.collapsedTitle = title
	minimum := b.scale(islandCollapsedMin)
	if width < minimum {
		width = minimum
	}
	if width > limit {
		width = limit
	}
	return width
}

// islandTargetSize returns the window size and corner ellipse for the current

// expanded state, in scaled pixels. The size animation interpolates between
// two such targets.
func (b *islandWinBackend) islandTargetSize() (width, height, corner int) {
	if !b.expanded {
		return b.collapsedWidth(), b.scale(islandBaseHeight), b.scale(36)
	}
	width, height = islandExpandedWidth, islandBaseHeight
	corner = 36
	if b.expanded {
		width = islandExpandedWidth
		rows := len(b.visibleItems())
		if rows > islandMaxRows {
			rows = islandMaxRows
		}
		height = 58 + rows*islandRowHeight + 42
		if b.leavingVisibleIndex() >= 0 {
			height -= int(float64(islandRowHeight) * b.leaveProgress)
		}
		corner = 56
	}
	return b.scale(width), b.scale(height), b.scale(corner)
}

func (b *islandWinBackend) islandModelVisible() bool {
	return b.islandModel().Visible
}

// islandTopCenter centers width on top of a monitor work area. Negative
// left coordinates (a secondary monitor left of the primary) are kept as-is.
func islandTopCenter(work rect, width int) (int, int) {
	x, _ := centerPositionInArea(int(work.left), int(work.top), int(work.right), int(work.bottom), width, 1)
	return x, int(work.top)
}

// islandWorkArea returns the work area of the monitor the island window is
// currently on. It falls back to the primary screen metrics when the monitor
// APIs are unavailable.
func (b *islandWinBackend) islandWorkArea() rect {
	monitor, _, _ := islandProcMonitorFromWindow.Call(b.hwnd, 2) // MONITOR_DEFAULTTONEAREST
	if monitor != 0 {
		info := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
		if ok, _, _ := islandProcGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
			return info.rcWork
		}
	}
	screenW, _, _ := islandProcGetSystemMetrics.Call(0)
	screenH, _, _ := islandProcGetSystemMetrics.Call(1)
	return rect{right: int32(screenW), bottom: int32(screenH)}
}

// islandTopPoint is the single source of truth for the island position used
// by both SetWindowPos and UpdateLayeredWindow.
func (b *islandWinBackend) islandTopPoint(width int) (int, int) {
	cx, y := islandTopCenter(b.islandWorkArea(), width)
	x := cx + b.offset
	work := b.islandWorkArea()
	return islandDragX(x+width/2, width/2, int(work.left), int(work.right), width, b.scale(8)), y
}

func (b *islandWinBackend) applyIslandSize(width, height, corner int) {
	if b.hwnd == 0 {
		return
	}
	// A late animation frame or 300ms leave timer can arrive after the last
	// pending item was confirmed. Never resurrect an empty island.
	if !b.islandModelVisible() {
		b.hideOnGUI()
		return
	}
	b.width, b.height, b.corner = width, height, corner
	x, y := b.islandTopPoint(b.width)
	// No window region: the rounded shape now comes from the DIB's
	// per-pixel alpha, and WM_NCHITTEST keeps the transparent corners
	// click-through.
	if result, _, _ := islandProcSetWindowPos.Call(b.hwnd, 0, uintptr(x), uintptr(y), uintptr(b.width), uintptr(b.height), islandSWPNoActivate|islandSWPNoZOrder|islandSWPShowWindow); result == 0 {
		b.failOnGUI()
		return
	}
	islandProcInvalidateRect.Call(b.hwnd, 0, 1)
	islandProcShowWindow.Call(b.hwnd, swShowNoActivate)
	b.visible.Store(true)
}

func (b *islandWinBackend) layout() {
	if b.hwnd == 0 {
		return
	}
	// A snap (refresh, DPI change, scroll) wins over any in-flight animation.
	b.cancelIslandAnimation()
	// Font first: collapsed width is measured with the real title font.
	if b.font != 0 {
		islandProcDeleteObject.Call(b.font)
	}
	b.font, _, _ = islandProcCreateFont.Call(uintptr(-b.scale(16)), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(mustUTF16("Segoe UI"))))
	w, h, corner := b.islandTargetSize()
	b.applyIslandSize(w, h, corner)
	if b.failed {
		return
	}
}

// invalidateVisible drops the sorted visible-items cache (and, with it, the
// leaving-row index). Call it whenever b.items changes.
func (b *islandWinBackend) invalidateVisible() {
	b.visibleCacheValid = false
	b.leavingCacheValid = false
}

// invalidateLeaving drops the leaving-row index cache. Call it whenever
// b.scroll or b.leavingID changes.
func (b *islandWinBackend) invalidateLeaving() {
	b.leavingCacheValid = false
}

// invalidateModel drops the view-model cache. Call it whenever b.items,
// b.hasPending or b.expanded changes, or a second has passed.
func (b *islandWinBackend) invalidateModel() {
	b.modelCacheValid = false
}

func (b *islandWinBackend) visibleItems() []trayTimerSnapshot {
	if b.visibleCacheValid {
		return b.visibleCache
	}
	running, paused, pending := sortedTraySnapshots(b.items)
	out := make([]trayTimerSnapshot, 0, len(b.items))
	out = append(out, running...)
	out = append(out, paused...)
	out = append(out, pending...)
	b.visibleCache = out
	b.visibleCacheValid = true
	return out
}

// islandModel returns the view model for the current snapshot, computed
// once per change cycle. The remaining-time text only changes once a
// second, so the 1s tick invalidates the cache.
func (b *islandWinBackend) islandModel() islandViewModel {
	if b.modelCacheValid {
		return b.modelCache
	}
	b.modelCache = buildIslandViewModel(b.items, b.hasPending, true, b.expanded, time.Now())
	b.modelCacheValid = true
	return b.modelCache
}

// ensureGDI creates the fixed-colour brushes and pens once. They live
// until destroyGDI runs when the message loop exits; paint only selects
// them in and out and never deletes them.
func (b *islandWinBackend) ensureGDI() {
	c := b.colors
	if b.brushBg == 0 {
		b.brushBg, _, _ = islandProcCreateSolidBrush.Call(uintptr(c.bg))
	}
	if b.brushDiv == 0 {
		b.brushDiv, _, _ = islandProcCreateSolidBrush.Call(uintptr(c.div))
	}
	if b.brushCard == 0 {
		b.brushCard, _, _ = islandProcCreateSolidBrush.Call(uintptr(c.cardBg))
	}
	if b.brushPill == 0 {
		b.brushPill, _, _ = islandProcCreateSolidBrush.Call(uintptr(c.pillBg))
	}
	if b.brushCardPressed == 0 {
		b.brushCardPressed, _, _ = islandProcCreateSolidBrush.Call(uintptr(c.pressedCardBg))
	}
	if b.penOutline == 0 {
		b.penOutline, _, _ = islandProcCreatePen.Call(0, 1, uintptr(c.panelBorder))
	}
	if b.penCard == 0 {
		b.penCard, _, _ = islandProcCreatePen.Call(0, 1, uintptr(c.cardBorder))
	}
	if b.penCardHover == 0 {
		b.penCardHover, _, _ = islandProcCreatePen.Call(0, 1, uintptr(c.hoverBorder))
	}
	if b.penPill == 0 {
		b.penPill, _, _ = islandProcCreatePen.Call(0, 1, uintptr(c.pillBorder))
	}
	if b.penCardPressed == 0 {
		b.penCardPressed, _, _ = islandProcCreatePen.Call(0, 1, uintptr(c.pressedBorder))
	}
}

// destroyGDI deletes the cached GDI objects. Only call it after the
// message loop ends, when no paint can have one selected.
func (b *islandWinBackend) destroyGDI() {
	for _, obj := range []uintptr{b.brushBg, b.brushDiv, b.brushCard, b.brushPill, b.brushCardPressed, b.penOutline, b.penCard, b.penCardHover, b.penPill, b.penCardPressed} {
		if obj != 0 {
			islandProcDeleteObject.Call(obj)
		}
	}
	b.brushBg, b.brushDiv, b.brushCard, b.brushPill, b.brushCardPressed = 0, 0, 0, 0, 0
	b.penOutline, b.penCard, b.penCardHover, b.penPill, b.penCardPressed = 0, 0, 0, 0, 0
}

func (b *islandWinBackend) trackMouse() {
	if b.mouseTracking || b.hwnd == 0 {
		return
	}
	event := islandTrackMouseEvent{cbSize: uint32(unsafe.Sizeof(islandTrackMouseEvent{})), dwFlags: islandTMEHover | islandTMELeave, hwndTrack: b.hwnd, dwHoverTime: 1}
	if ok, _, _ := islandProcTrackMouseEvent.Call(uintptr(unsafe.Pointer(&event))); ok != 0 {
		b.mouseTracking = true
	}
}

func (b *islandWinBackend) pointerInside() bool {
	var cursor point
	var bounds rect
	if ok, _, _ := islandProcGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); ok == 0 {
		return false
	}
	if ok, _, _ := islandProcGetWindowRect.Call(b.hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return false
	}
	return cursor.x >= bounds.left && cursor.x < bounds.right && cursor.y >= bounds.top && cursor.y < bounds.bottom
}

func (b *islandWinBackend) clearHover() {
	if b.hoverRow == -1 && b.hoverHalf == -1 {
		return
	}
	b.hoverRow, b.hoverHalf = -1, -1
	if b.hwnd != 0 {
		islandProcInvalidateRect.Call(b.hwnd, 0, 0)
	}
}

// pressAt records the pressed row/half (or the collapsed pill when row is -1)
// and repaints immediately. Press feedback is instantaneous and is never
// timed or gated by the animations setting.
func (b *islandWinBackend) pressAt(x, y int) {
	row, half := -1, -1
	if b.expanded && b.leavingID == "" {
		row, half = islandHoverTarget(
			x, y, b.scale(58), b.scale(islandRowHeight), len(b.visibleItems()),
			b.scale(islandActionStartX), b.scale(islandActionSplitX),
		)
	}
	b.pressed, b.pressedRow, b.pressedHalf = true, row, half
	if b.hwnd != 0 {
		islandProcInvalidateRect.Call(b.hwnd, 0, 0)
		// The collapsed pill dims by alpha rather than by a new fill.
		if !b.expanded {
			b.alpha = 235
			b.present()
		}
	}
}

func (b *islandWinBackend) releasePress() {
	if !b.pressed {
		return
	}
	b.pressed, b.pressedRow, b.pressedHalf = false, -1, -1
	if b.hwnd != 0 {
		b.alpha = 255
		b.lastPulseAlpha = 255
		islandProcInvalidateRect.Call(b.hwnd, 0, 0)
	}
}

// --- top-edge drag -------------------------------------------------------

func (b *islandWinBackend) dragBegin(x, y int) {
	if !islandDragAllowed(y, b.height, b.expanded, b.scale(58), b.scale(40)) {
		return
	}
	// A size animation still using islandTimerAnim must settle first, or
	// the snap's KillTimer would freeze the island mid-size.
	if b.animating && b.hwnd != 0 {
		b.cancelIslandAnimation()
		b.applyIslandSize(b.animToW, b.animToH, b.animToC)
	}
	b.dragArmed = true
	b.dragStartX, b.dragStartY = x, y
	b.grabX = x // within the pill/title bar; x is relative to the window
	b.dragStartOffset = b.offset
}

func (b *islandWinBackend) dragMove(x, y int) {
	if b.dragArmed && !b.dragging {
		dx, dy := x-b.dragStartX, y-b.dragStartY
		if !islandDragStarted(dx, dy) {
			return
		}
		if b.hwnd == 0 {
			b.dragging = true
			return
		}
		// Entering a real drag: capture the pointer and clear press/hover.
		b.dragging = true
		b.releasePress()
		b.clearHover()
		islandProcSetCapture.Call(b.hwnd)
	}
	work := b.islandWorkArea()
	var bounds rect
	islandProcGetWindowRect.Call(b.hwnd, uintptr(unsafe.Pointer(&bounds)))
	cursorX := int(bounds.left) + x
	centre := (int(work.left) + int(work.right)) / 2
	xPos := islandDragX(cursorX, b.grabX, int(work.left), int(work.right), b.width, b.scale(8))
	offset, magnet := islandMagnetOffset(xPos, centre, b.width, b.magnetHeld)
	b.magnetHeld = magnet
	b.offset = offset
	// Gentle 2px sink while snapped into the centre slot.
	yPos := int(work.top)
	if magnet {
		yPos += 2
	}
	islandProcSetWindowPos.Call(b.hwnd, 0, uintptr(xPos), uintptr(yPos), 0, 0, islandSWPNoActivate|islandSWPNoZOrder|islandSWPNoSize)
}

func (b *islandWinBackend) dragEnd() {
	b.dragging = false
	b.dragArmed = false
	if b.hwnd == 0 {
		b.magnetHeld = false
		return
	}
	islandProcReleaseCapture.Call()
	snapped := b.magnetHeld
	if snapped {
		var bounds rect
		islandProcGetWindowRect.Call(b.hwnd, uintptr(unsafe.Pointer(&bounds)))
		work := b.islandWorkArea()
		centre, _ := islandTopCenter(work, b.width)
		b.snapFromX, b.snapToX = int(bounds.left), centre
		b.snap.begin(animEnter, time.Now(), 180*time.Millisecond, 0, 1)
		b.snapping = true
		// Position is owned entirely by stepSnap from here; moving the
		// window now would flash to centre then fall back on frame one.
		islandProcSetTimer.Call(b.hwnd, islandTimerAnim, animationFrameInterval, 0)
		b.offset = 0
	}
	b.magnetHeld = false
	if b.callbacks.SaveOffset != nil {
		b.callbacks.SaveOffset(b.offset)
	}
	if !snapped {
		b.restoreDragY()
	}
	b.updateFullscreenTimer()
}

func (b *islandWinBackend) dragCancel() {
	b.dragging = false
	b.dragArmed = false
	b.offset = b.dragStartOffset
	b.magnetHeld = false
	if b.hwnd == 0 {
		return
	}
	islandProcReleaseCapture.Call()
	b.restoreDragY()
	b.layout()
}

func (b *islandWinBackend) restoreDragY() {
	x, y := b.islandTopPoint(b.width)
	islandProcSetWindowPos.Call(b.hwnd, 0, uintptr(x), uintptr(y), 0, 0, islandSWPNoActivate|islandSWPNoZOrder|islandSWPNoSize)
}

func (b *islandWinBackend) stepSnap(now time.Time) {
	raw, done := b.snap.rawProgress(now)
	x := b.snapFromX + int(float64(b.snapToX-b.snapFromX)*easeOutCubic(clamp01(raw)))
	work := b.islandWorkArea()
	islandProcSetWindowPos.Call(b.hwnd, 0, uintptr(x), uintptr(work.top), 0, 0, islandSWPNoActivate|islandSWPNoZOrder|islandSWPNoSize)
	if done {
		b.snapping = false
		islandProcKillTimer.Call(b.hwnd, islandTimerAnim)
		b.offset = 0
		b.restoreDragY()
	}
}

// --- fullscreen auto-hide -------------------------------------------------

func (b *islandWinBackend) updateFullscreenTimer() {
	if b.hwnd == 0 || !b.hideFullscreen || b.dragging {
		islandProcKillTimer.Call(b.hwnd, islandTimerFull)
		return
	}
	islandProcSetTimer.Call(b.hwnd, islandTimerFull, 500, 0)
}

func (b *islandWinBackend) clearFullHidden() {
	if !b.fullHidden {
		return
	}
	b.fullHidden = false
	b.lastFullHwnd, b.lastFullPID = 0, 0
	b.updateVisibility()
}

func (b *islandWinBackend) pollFullscreen() {
	if b.dragging {
		return
	}
	fg, _, _ := islandProcGetForegroundWindow.Call()
	if fg == 0 {
		if b.fullHidden {
			b.clearFullHidden()
		}
		return
	}
	var pid uint32
	islandProcGetWindowThreadPID.Call(fg, uintptr(unsafe.Pointer(&pid)))
	selfPID, _, _ := islandProcGetCurrentPID.Call()
	if fg == b.hwnd || pid == uint32(selfPID) {
		if b.fullHidden {
			b.clearFullHidden()
		}
		return
	}
	name := make([]uint16, 64)
	n, _, _ := islandProcGetClassNameW.Call(fg, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	class := strings.ToLower(classNameFromUTF16(name, n))
	if class == "progman" || class == "workerw" || class == "shell_traywnd" {
		if b.fullHidden {
			b.clearFullHidden()
		}
		return
	}
	// Sticky: a child/companion window of the remembered fullscreen app
	// keeps the island hidden while the original window still covers screen.
	if b.fullHidden && b.lastFullHwnd != 0 {
		if pid == b.lastFullPID || isOwnedBy(fg, b.lastFullHwnd) {
			if b.stillCoversMonitor(b.lastFullHwnd) {
				return
			}
		}
	}
	var wr, cr rect
	islandProcGetWindowRect.Call(fg, uintptr(unsafe.Pointer(&wr)))
	islandProcGetClientRect.Call(fg, uintptr(unsafe.Pointer(&cr)))
	pt := point{x: cr.left, y: cr.top}
	islandProcClientToScreen.Call(fg, uintptr(unsafe.Pointer(&pt)))
	cr.left, cr.top, cr.right, cr.bottom = pt.x, pt.y, pt.x+cr.right, pt.y+cr.bottom
	monitor, _, _ := islandProcMonitorFromWindow.Call(fg, 2)
	info := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	monitorRect := info.rcMonitor
	if ok, _, _ := islandProcGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok != 0 {
		monitorRect = info.rcMonitor
	}
	zoomed, _, _ := islandProcIsZoomed.Call(fg)
	candidate := isFullscreenCandidate(
		islandLogicRect{int(wr.left), int(wr.top), int(wr.right), int(wr.bottom)},
		islandLogicRect{int(cr.left), int(cr.top), int(cr.right), int(cr.bottom)},
		islandLogicRect{int(monitorRect.left), int(monitorRect.top), int(monitorRect.right), int(monitorRect.bottom)},
		zoomed != 0,
	)
	islandMonitor, _, _ := islandProcMonitorFromWindow.Call(b.hwnd, 2)
	sameMonitor := monitor == islandMonitor
	iw := b.islandWorkArea()
	hide := candidate && hideForFullscreen(b.hideFullscreen,
		islandLogicRect{int(wr.left), int(wr.top), int(wr.right), int(wr.bottom)},
		islandLogicRect{int(iw.left), int(iw.top), int(iw.right), int(iw.bottom)},
		sameMonitor)
	if hide {
		b.fullHidden = true
		b.lastFullHwnd, b.lastFullPID = fg, pid
		b.hideOnGUI()
		// hideOnGUI kills all timers; keep the fullscreen poll alive so
		// leaving fullscreen can restore the island.
		islandProcSetTimer.Call(b.hwnd, islandTimerFull, 500, 0)
	} else if b.fullHidden {
		b.clearFullHidden()
	}
}

func isOwnedBy(hwnd, owner uintptr) bool {
	// GW_OWNER = 4; GetWindow is resolved lazily to stay cheap.
	ret, _, _ := islandUser32.NewProc("GetWindow").Call(hwnd, 4)
	return ret == owner
}

func (b *islandWinBackend) stillCoversMonitor(hwnd uintptr) bool {
	var wr, mr rect
	islandProcGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	monitor, _, _ := islandProcMonitorFromWindow.Call(hwnd, 2)
	info := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := islandProcGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	mr = info.rcMonitor
	return isFullscreenCandidate(
		islandLogicRect{int(wr.left), int(wr.top), int(wr.right), int(wr.bottom)},
		islandLogicRect{int(wr.left), int(wr.top), int(wr.right), int(wr.bottom)},
		islandLogicRect{int(mr.left), int(mr.top), int(mr.right), int(mr.bottom)},
		false,
	)
}

func (b *islandWinBackend) onPointerLeave() {
	b.clearHover()
	b.releasePress()
}

func (b *islandWinBackend) updateHover(x, y int) {
	if !b.expanded || b.leavingID != "" {
		b.clearHover()
		return
	}
	row, half := islandHoverTarget(
		x, y, b.scale(58), b.scale(islandRowHeight), len(b.visibleItems()),
		b.scale(islandActionStartX), b.scale(islandActionSplitX),
	)
	if row == b.hoverRow && half == b.hoverHalf {
		return
	}
	b.hoverRow, b.hoverHalf = row, half
	if b.hwnd != 0 {
		islandProcInvalidateRect.Call(b.hwnd, 0, 0)
	}
}

func (b *islandWinBackend) startLeave(id, action string) {
	if b.leavingID != "" || b.hwnd == 0 {
		return
	}
	b.leavingID = id
	b.leavingAction = action
	b.leaveStart = time.Now()
	b.leaveProgress = 0
	b.invalidateLeaving()
	b.onPointerLeave()
	islandProcSetTimer.Call(b.hwnd, islandTimerLeaveRow, 16, 0)
}

func (b *islandWinBackend) stepLeave() {
	if b.leavingID == "" || b.hwnd == 0 {
		islandProcKillTimer.Call(b.hwnd, islandTimerLeaveRow)
		return
	}
	progress, done := islandLeaveFraction(b.leaveStart, time.Now())
	b.leaveProgress = progress
	if !b.islandModelVisible() {
		b.hideOnGUI()
		return
	}
	islandProcInvalidateRect.Call(b.hwnd, 0, 0)
	w, h, c := b.islandTargetSize()
	b.applyIslandSize(w, h, c)
	if done {
		b.finishLeave()
	}
}

func (b *islandWinBackend) finishLeave() {
	if b.leavingID == "" {
		return
	}
	id, action := b.leavingID, b.leavingAction
	b.leavingID, b.leavingAction = "", ""
	b.leaveProgress = 0
	b.invalidateLeaving()
	if b.hwnd != 0 {
		islandProcKillTimer.Call(b.hwnd, islandTimerLeaveRow)
	}
	// Clear our state before invoking: the callback may synchronously
	// Refresh/Hide, and must not be able to settle this action twice.
	if action == "acknowledge" {
		// Drop the row from the local snapshot immediately so a late
		// animation frame cannot paint an empty expanded panel before the
		// asynchronous Refresh arrives.
		filtered := b.items[:0]
		for _, item := range b.items {
			if item.ID != id {
				filtered = append(filtered, item)
			}
		}
		b.items = filtered
		b.hasPending = false
		for _, item := range b.items {
			if normalizedTrayStatus(item.Status) == statusPending {
				b.hasPending = true
				break
			}
		}
		b.invalidateVisible()
		b.invalidateModel()
	}
	b.invoke(id, action)
	b.updateVisibility()
}

func (b *islandWinBackend) leavingVisibleIndex() int {
	if b.leavingCacheValid {
		return b.leavingCache
	}
	b.leavingCache = b.computeLeavingVisibleIndex()
	b.leavingCacheValid = true
	return b.leavingCache
}

func (b *islandWinBackend) computeLeavingVisibleIndex() int {
	if b.leavingID == "" {
		return -1
	}
	items := b.visibleItems()
	page := pageIndices(len(items), b.scroll, islandMaxRows)
	for visibleIndex, itemIndex := range page {
		if items[itemIndex].ID == b.leavingID {
			return visibleIndex
		}
	}
	return -1
}

func (b *islandWinBackend) handleClick(x, y int) {
	if !b.expanded {
		b.expanded = true
		b.invalidateModel()
		b.startIslandAnimation(animEnter)
		return
	}
	rowHeight := b.scale(islandRowHeight)
	startY := b.scale(58)
	items := b.visibleItems()
	page := pageIndices(len(items), b.scroll, islandMaxRows)
	leavingIndex := b.leavingVisibleIndex()
	shift := int(float64(rowHeight) * b.leaveProgress)
	for visibleIndex, itemIndex := range page {
		if visibleIndex == leavingIndex {
			return
		}
		top := startY + visibleIndex*rowHeight
		if leavingIndex >= 0 && visibleIndex > leavingIndex {
			top -= shift
		}
		if y < top || y >= top+rowHeight {
			continue
		}
		item := items[itemIndex]
		first, second := islandRowActions(item.Status)
		actionStart := b.scale(islandActionStartX)
		actionSplit := b.scale(islandActionSplitX)
		if x < actionStart {
			return
		}
		action := first
		if x >= actionSplit {
			action = second
		}
		status := normalizedTrayStatus(item.Status)
		if status == statusPending && (action == "acknowledge" || action == "snooze") {
			// Another pending row may already be leaving. Settle that one
			// first so a click on a different row is never swallowed.
			if b.leavingID != "" && b.leavingID != item.ID {
				b.finishLeave()
			}
			b.startLeave(item.ID, action)
			return
		}
		b.invoke(item.ID, action)
		return
	}
	if y >= b.height-b.scale(40) {
		if x < b.width/2 {
			if b.callbacks.OpenList != nil {
				b.callbacks.OpenList()
			}
		} else if b.hasPending && b.callbacks.AckAll != nil {
			b.callbacks.AckAll()
		}
	}
}

func (b *islandWinBackend) invoke(id, action string) {
	dispatchIslandAction(b.callbacks, id, action)
}

func (b *islandWinBackend) failOnGUI() {
	if b.failed {
		return
	}
	b.failed = true
	b.hideOnGUI()
	if b.callbacks.Failed != nil {
		b.callbacks.Failed()
	}
}

func (b *islandWinBackend) paint() {
	if b.hwnd == 0 {
		return
	}
	// Validate the update region. All drawing goes to the DIB and is
	// presented with UpdateLayeredWindow, never to the window DC.
	var ps paintStruct
	hdc, _, _ := islandProcBeginPaint.Call(b.hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	islandProcEndPaint.Call(b.hwnd, uintptr(unsafe.Pointer(&ps)))
	b.render()
}

// renderIsland draws the island into hdc, which is the DIB memory DC
// when presenting. Colours are written without alpha;
// applyDIBAlpha supplies the alpha channel afterwards.
func (b *islandWinBackend) renderIsland(hdc uintptr) {
	if b.hwnd == 0 || hdc == 0 {
		return
	}
	var client rect
	islandProcGetClientRect.Call(b.hwnd, uintptr(unsafe.Pointer(&client)))
	b.ensureGDI()
	now := time.Now()
	// The pill stays near-black in every state; an expired timer is signalled
	// by orange text plus the alpha pulse, not a full orange fill.
	if b.brushBg != 0 {
		islandProcFillRect.Call(hdc, uintptr(unsafe.Pointer(&client)), b.brushBg)
	}
	// Subtle 1px outline so the pill reads against dark wallpapers.
	corner := b.scale(36)
	if b.expanded {
		corner = b.scale(56)
	}
	if b.penOutline != 0 {
		nullBrush, _, _ := islandProcGetStockObject.Call(5)
		oldPen, _, _ := islandProcSelectObject.Call(hdc, b.penOutline)
		var oldBrush uintptr
		if nullBrush != 0 {
			oldBrush, _, _ = islandProcSelectObject.Call(hdc, nullBrush)
		}
		islandProcRoundRect.Call(hdc, 0, 0, uintptr(client.right), uintptr(client.bottom), uintptr(corner), uintptr(corner))
		if nullBrush != 0 {
			islandProcSelectObject.Call(hdc, oldBrush)
		}
		islandProcSelectObject.Call(hdc, oldPen)
	}
	oldFont := uintptr(0)
	if b.font != 0 {
		oldFont, _, _ = islandProcSelectObject.Call(hdc, b.font)
	}
	islandProcSetBkMode.Call(hdc, 1)
	white := uintptr(b.colors.title)
	orange := uintptr(b.colors.orange)
	islandProcSetTextColor.Call(hdc, white)
	if !b.expanded {
		model := b.islandModel()
		title := b.collapsedTitle
		if title == "" {
			title = model.CollapsedTitle
		}
		text := model.CollapsedText
		extra := ""
		if model.CollapsedExtra > 0 {
			extra = "+" + strconv.Itoa(model.CollapsedExtra)
		}
		pad := int32(scaleInt(b.dpi, islandCollapsedPad))
		gap := int32(scaleInt(b.dpi, islandCollapsedGap))
		center := client.right / 2
		if model.HasPending {
			islandProcSetTextColor.Call(hdc, orange)
		}
		if model.CollapsedExtra == 0 {
			// Single timer: title left, time right-aligned. The time uses
			// the full width with dtRight (not just the right half), or a
			// long paused label gets clipped on the left.
			islandProcSetTextColor.Call(hdc, white)
			drawIslandText(hdc, title, rect{left: pad, top: 0, right: center - gap, bottom: client.bottom}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			timeRect := islandCollapsedTimeRect(int(client.right), int(pad), int(gap), 0, b.textExtent(hdc, text))
			if model.HasPending {
				islandProcSetTextColor.Call(hdc, orange)
			}
			drawIslandText(hdc, text, rect{left: int32(timeRect.Left), top: 0, right: int32(timeRect.Right), bottom: client.bottom}, dtRight|dtVCenter|dtSingleLine)
			islandProcSetTextColor.Call(hdc, white)
		} else {
			drawIslandText(hdc, text, rect{left: 0, top: 0, right: client.right, bottom: client.bottom}, dtCenter|dtVCenter|dtSingleLine)
			islandProcSetTextColor.Call(hdc, white)
			drawIslandText(hdc, title, rect{left: pad, top: 0, right: center - gap, bottom: client.bottom}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
		}
		if extra != "" {
			if model.HasPending {
				islandProcSetTextColor.Call(hdc, orange)
			} else {
				islandProcSetTextColor.Call(hdc, uintptr(b.colors.secondary))
			}
			drawIslandText(hdc, extra, rect{left: center + gap, top: 0, right: client.right - pad, bottom: client.bottom}, dtRight|dtVCenter|dtSingleLine)
		}
	} else {
		drawIslandText(hdc, "倒计时", rect{left: 0, top: int32(scaleInt(b.dpi, 8)), right: client.right, bottom: int32(scaleInt(b.dpi, 42))}, dtCenter|dtVCenter|dtSingleLine)
		if b.brushDiv != 0 {
			divRect := rect{left: int32(scaleInt(b.dpi, 12)), top: int32(scaleInt(b.dpi, 48)), right: client.right - int32(scaleInt(b.dpi, 12)), bottom: int32(scaleInt(b.dpi, 48)) + 1}
			islandProcFillRect.Call(hdc, uintptr(unsafe.Pointer(&divRect)), b.brushDiv)
		}
		items := b.visibleItems()
		leavingIndex := b.leavingVisibleIndex()
		leaveShift := int(float64(scaleInt(b.dpi, islandRowHeight)) * b.leaveProgress)
		for visibleIndex, itemIndex := range pageIndices(len(items), b.scroll, islandMaxRows) {
			item := items[itemIndex]
			top := scaleInt(b.dpi, 58) + visibleIndex*scaleInt(b.dpi, islandRowHeight)
			if leavingIndex >= 0 && visibleIndex > leavingIndex {
				top -= leaveShift
			}
			cardLeft := int32(scaleInt(b.dpi, 10))
			cardRight := int32(b.width - scaleInt(b.dpi, 10))
			cardTop := int32(top + scaleInt(b.dpi, 4))
			cardBottom := int32(top + scaleInt(b.dpi, 48))
			if visibleIndex == leavingIndex {
				cardBottom = cardTop + int32(float64(scaleInt(b.dpi, 44))*(1-b.leaveProgress))
			}
			if cardBottom < cardTop {
				cardBottom = cardTop
			}
			cardCorner := int32(scaleInt(b.dpi, 20))
			// Row card: slightly lighter fill + 1px border. Only the border
			// changes on hover; the card surface stays put so the small
			// action pill is the single hover target.
			cardPen := b.penCard
			cardBrush := b.brushCard
			if b.pressed && b.pressedRow == visibleIndex && b.leavingID == "" {
				cardPen, cardBrush = b.penCardPressed, b.brushCardPressed
			} else if visibleIndex == b.hoverRow && b.leavingID == "" {
				cardPen = b.penCardHover
			}
			if cardBrush != 0 && cardPen != 0 {
				oldPen, _, _ := islandProcSelectObject.Call(hdc, cardPen)
				oldBrush, _, _ := islandProcSelectObject.Call(hdc, cardBrush)
				islandProcRoundRect.Call(hdc, uintptr(cardLeft), uintptr(cardTop), uintptr(cardRight), uintptr(cardBottom), uintptr(cardCorner), uintptr(cardCorner))
				islandProcSelectObject.Call(hdc, oldBrush)
				islandProcSelectObject.Call(hdc, oldPen)
			}
			sub := ""
			status := normalizedTrayStatus(item.Status)
			switch status {
			case statusRunning:
				sub = formatRemaining(item.EndsAt, now)
			case statusPaused:
				sub = formatSeconds(item.RemainingSeconds) + " 已暂停"
			case statusPending:
				sub = "已到期"
			}
			if status == statusPending {
				islandProcSetTextColor.Call(hdc, orange)
			}
			// Single line per row: timer on the left, the two actions
			// centred in their click zones on the same line.
			drawIslandText(hdc, item.Title+"  "+sub, rect{left: cardLeft + int32(scaleInt(b.dpi, 4)), top: cardTop, right: int32(b.width - scaleInt(b.dpi, 170)), bottom: cardBottom}, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
			if status == statusPending {
				islandProcSetTextColor.Call(hdc, white)
			}
			left, right := "暂停", "取消"
			switch status {
			case statusPaused:
				left, right = "继续", "取消"
			case statusPending:
				left, right = "已知晓", "稍后提醒"
			}
			firstRect := rect{left: int32(b.scale(islandActionStartX)), top: cardTop, right: int32(b.scale(islandActionSplitX)), bottom: cardBottom}
			secondRect := rect{left: int32(b.scale(islandActionSplitX)), top: cardTop, right: cardRight - int32(scaleInt(b.dpi, 8)), bottom: cardBottom}
			pillHalf := -1
			if b.pressed && b.pressedRow == visibleIndex {
				pillHalf = b.pressedHalf
			} else if visibleIndex == b.hoverRow {
				pillHalf = b.hoverHalf
			}
			if b.leavingID == "" && (pillHalf == 0 || pillHalf == 1) {
				// The label is centred in its own action zone and the pill
				// is centred on the label (6px padding each side), clamped
				// inside the zone so it never reaches into the other
				// action's label. The previous right-aligned pill put all
				// its padding on the left and overlapped the first action.
				label, zone := left, firstRect
				if pillHalf == 1 {
					label, zone = right, secondRect
				}
				pad := int32(scaleInt(b.dpi, 6))
				textW := int32(b.textExtent(hdc, label))
				textLeft := zone.left + (zone.right-zone.left-textW)/2
				pillHeight := int32(scaleInt(b.dpi, 28))
				pillRect := rect{
					left: textLeft - pad, top: cardTop + (cardBottom-cardTop-pillHeight)/2,
					right: textLeft + textW + pad, bottom: cardTop + (cardBottom-cardTop-pillHeight)/2 + pillHeight,
				}
				if pillHalf == 0 {
					if pillRect.right > firstRect.right-2 {
						pillRect.right = firstRect.right - 2
					}
				} else {
					if pillRect.left < secondRect.left+2 {
						pillRect.left = secondRect.left + 2
					}
				}
				if pillRect.right > cardRight-2 {
					pillRect.right = cardRight - 2
				}
				if pillRect.left < cardLeft+2 {
					pillRect.left = cardLeft + 2
				}
				if b.brushPill != 0 && b.penPill != 0 {
					oldPen, _, _ := islandProcSelectObject.Call(hdc, b.penPill)
					oldBrush, _, _ := islandProcSelectObject.Call(hdc, b.brushPill)
					islandProcRoundRect.Call(hdc, uintptr(pillRect.left), uintptr(pillRect.top), uintptr(pillRect.right), uintptr(pillRect.bottom), uintptr(scaleInt(b.dpi, 14)), uintptr(scaleInt(b.dpi, 14)))
					islandProcSelectObject.Call(hdc, oldBrush)
					islandProcSelectObject.Call(hdc, oldPen)
				}
			}
			drawIslandText(hdc, left, firstRect, dtCenter|dtVCenter|dtSingleLine)
			drawIslandText(hdc, right, secondRect, dtCenter|dtVCenter|dtSingleLine)
		}
		if b.brushDiv != 0 {
			divRect := rect{left: int32(scaleInt(b.dpi, 12)), top: client.bottom - int32(scaleInt(b.dpi, 42)), right: client.right - int32(scaleInt(b.dpi, 12)), bottom: client.bottom - int32(scaleInt(b.dpi, 42)) + 1}
			islandProcFillRect.Call(hdc, uintptr(unsafe.Pointer(&divRect)), b.brushDiv)
		}
		drawIslandText(hdc, "打开列表", rect{left: int32(scaleInt(b.dpi, 12)), top: client.bottom - int32(scaleInt(b.dpi, 38)), right: int32(b.width / 2), bottom: client.bottom}, dtLeft|dtVCenter|dtSingleLine)
		if b.hasPending {
			drawIslandText(hdc, "全部已知晓", rect{left: int32(b.width / 2), top: client.bottom - int32(scaleInt(b.dpi, 38)), right: client.right - int32(scaleInt(b.dpi, 12)), bottom: client.bottom}, dtRight|dtVCenter|dtSingleLine)
		}
	}
	if oldFont != 0 {
		islandProcSelectObject.Call(hdc, oldFont)
	}
}

// ensureDIB makes sure a DIB section at least width x height exists.
// The bitmap is sized to the largest island ever shown and never
// shrunk, so size animations do not reallocate it on every frame.
func (b *islandWinBackend) ensureDIB(width, height int) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	if b.dibDC != 0 && b.dibBitmap != 0 && b.dibW >= width && b.dibH >= height {
		return true
	}
	b.destroyDIB()
	allocW, allocH := width, height
	if maxW := b.scale(islandExpandedWidth); allocW < maxW {
		allocW = maxW
	}
	if maxH := b.scale(58 + islandMaxRows*islandRowHeight + 42); allocH < maxH {
		allocH = maxH
	}
	hdc, _, _ := islandProcGetDC.Call(0)
	if hdc == 0 {
		return false
	}
	defer islandProcReleaseDC.Call(0, hdc)
	memDC, _, _ := islandProcCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return false
	}
	info := islandBitmapInfo{}
	info.header.size = uint32(unsafe.Sizeof(islandBitmapInfoHeader{}))
	info.header.width = int32(allocW)
	info.header.height = -int32(allocH) // top-down DIB
	info.header.planes = 1
	info.header.bitCount = 32
	info.header.compression = 0 // BI_RGB
	var bits unsafe.Pointer
	bitmap, _, _ := islandProcCreateDIBSection.Call(hdc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 || bits == nil {
		islandProcDeleteDC.Call(memDC)
		return false
	}
	old, _, _ := islandProcSelectObject.Call(memDC, bitmap)
	b.dibDC = memDC
	b.dibBitmap = bitmap
	b.dibOldBitmap = old
	b.dibBits = bits
	b.dibW = allocW
	b.dibH = allocH
	return true
}

// destroyDIB releases the DIB section and its memory DC. Only call it
// after the message loop ends, when no paint can use them.
func (b *islandWinBackend) destroyDIB() {
	if b.dibDC != 0 {
		if b.dibBitmap != 0 && b.dibOldBitmap != 0 {
			islandProcSelectObject.Call(b.dibDC, b.dibOldBitmap)
		}
		islandProcDeleteDC.Call(b.dibDC)
		b.dibDC = 0
	}
	if b.dibBitmap != 0 {
		islandProcDeleteObject.Call(b.dibBitmap)
		b.dibBitmap = 0
	}
	b.dibBits = nil
	b.dibW, b.dibH = 0, 0
	b.dibOldBitmap = 0
	b.dibMask = nil
	b.dibMaskW, b.dibMaskH, b.dibMaskCorner = 0, 0, 0
}

// render draws the island into the DIB and presents it with
// UpdateLayeredWindow. The DIB is reused across frames; only the
// current window rectangle (from the top-left corner) is uploaded.
func (b *islandWinBackend) render() {
	if b.hwnd == 0 || b.width <= 0 || b.height <= 0 {
		return
	}
	if !b.ensureDIB(b.width, b.height) {
		b.failOnGUI()
		return
	}
	b.renderIsland(b.dibDC)
	b.applyDIBAlpha()
	b.present()
}

// applyDIBAlpha writes the cached rounded-rect mask into the DIB's
// alpha channel and premultiplies the colour channels.
func (b *islandWinBackend) applyDIBAlpha() {
	if b.dibBits == nil || b.width <= 0 || b.height <= 0 {
		return
	}
	if b.dibMask == nil || b.dibMaskW != b.width || b.dibMaskH != b.height || b.dibMaskCorner != b.corner {
		b.dibMask = islandAlphaMask(b.width, b.height, b.corner)
		b.dibMaskW, b.dibMaskH, b.dibMaskCorner = b.width, b.height, b.corner
	}
	// The DIB rows are dibW wide, not width wide: the bitmap is
	// allocated at the largest island size and reused. Applying the
	// mask as if the rows were width wide shears it and leaves the
	// lower rows with no alpha at all.
	pixels := unsafe.Slice((*uint32)(b.dibBits), b.dibW*b.dibH)
	applyIslandMask(pixels, b.dibW, b.width, b.height, b.dibMask)
}

// present uploads the current DIB contents with the current global
// alpha. It does not redraw: call it when only the pulse or animation
// alpha changed.
func (b *islandWinBackend) present() {
	if b.hwnd == 0 || b.dibDC == 0 || b.width <= 0 || b.height <= 0 {
		return
	}
	x, y := b.islandTopPoint(b.width)
	dst := point{x: int32(x), y: int32(y)}
	size := islandSize{cx: int32(b.width), cy: int32(b.height)}
	src := point{x: 0, y: 0}
	blend := islandBlendFunction{blendOp: islandACSrcOver, blendFlags: 0, sourceConstantAlpha: byte(b.alpha), alphaFormat: islandACSrcAlpha}
	result, _, _ := islandProcUpdateLayeredWindow.Call(
		b.hwnd, 0,
		uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)),
		b.dibDC, uintptr(unsafe.Pointer(&src)),
		0, uintptr(unsafe.Pointer(&blend)), uintptr(islandULWAlpha),
	)
	if result == 0 {
		b.failOnGUI()
	}
}

func scaleInt(dpi, value int) int {
	if dpi <= 0 {
		dpi = 96
	}
	return value * dpi / 96
}

func drawIslandText(hdc uintptr, text string, bounds rect, flags uintptr) {
	ptr, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	islandProcDrawText.Call(hdc, uintptr(unsafe.Pointer(ptr)), uintptr(^uint32(0)), uintptr(unsafe.Pointer(&bounds)), flags)
}
