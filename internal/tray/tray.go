package tray

import (
	"bytes"
	"encoding/binary"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	shell32                 = windows.NewLazySystemDLL("shell32.dll")
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procCreateIconFromResEx = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon         = user32.NewProc("DestroyIcon")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmUser          = 0x0400
	wmTray          = wmUser + 1
	wmUpdateTooltip = wmUser + 2
	wmQuitTray      = wmUser + 3
	wmCommand       = 0x0111
	wmDestroy       = 0x0002
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	idOpen    = 1001
	idToggle  = 1002
	idRestart = 1003
	idExitAll = 1004
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	Hwnd    windows.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconData struct {
	CbSize           uint32
	Hwnd             windows.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     windows.Handle
}

type Callbacks struct {
	OnOpen      func()
	OnToggle    func()
	OnRestart   func()
	OnExitAll   func()
	StatusLabel func() (label string, running bool, busy bool)
}

type Tray struct {
	cb     Callbacks
	mu     sync.Mutex
	hwnd   windows.Handle
	icon   windows.Handle
	tip    string
	closed bool
	done   chan struct{}
	once   sync.Once
}

var (
	activeMu sync.RWMutex
	active   *Tray
)

func Start(cb Callbacks) *Tray {
	t := &Tray{
		cb:   cb,
		tip:  "N2N 边缘节点 - 未连接",
		done: make(chan struct{}),
	}
	activeMu.Lock()
	active = t
	activeMu.Unlock()
	go t.run()
	return t
}

func (t *Tray) SetTooltip(tip string) {
	t.mu.Lock()
	t.tip = tip
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd != 0 {
		procPostMessageW.Call(uintptr(hwnd), wmUpdateTooltip, 0, 0)
	}
}

func (t *Tray) Close() {
	t.once.Do(func() {
		t.mu.Lock()
		t.closed = true
		hwnd := t.hwnd
		t.mu.Unlock()
		if hwnd != 0 {
			procPostMessageW.Call(uintptr(hwnd), wmQuitTray, 0, 0)
		}
		<-t.done
	})
}

func (t *Tray) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("N2NEdgeTrayClass")

	wc := wndClassEx{
		Size:      uint32(unsafe.Sizeof(wndClassEx{})),
		WndProc:   syscall.NewCallback(trayWndProc),
		Instance:  windows.Handle(hInst),
		ClassName: className,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}

	hIcon := createDefaultIcon()

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		procDestroyWindow.Call(hwnd)
		if hIcon != 0 {
			procDestroyIcon.Call(uintptr(hIcon))
		}
		return
	}
	t.hwnd = windows.Handle(hwnd)
	t.icon = hIcon
	tip := t.tip
	t.mu.Unlock()

	t.notify(nimAdd, tip)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	t.notify(nimDelete, "")
	if hIcon != 0 {
		procDestroyIcon.Call(uintptr(hIcon))
	}
}

func (t *Tray) notify(action uint32, tip string) {
	t.mu.Lock()
	hwnd := t.hwnd
	hIcon := t.icon
	t.mu.Unlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTray
	nid.HIcon = hIcon
	u16, _ := syscall.UTF16FromString(tip)
	copy(nid.SzTip[:], u16)
	procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
}

func (t *Tray) showMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	label := "当前未连接"
	running := false
	busy := false
	if t.cb.StatusLabel != nil {
		label, running, busy = t.cb.StatusLabel()
	}

	appendItem := func(flags uintptr, id uintptr, text string) {
		if text == "" {
			procAppendMenuW.Call(hMenu, flags, id, 0)
			return
		}
		p, _ := syscall.UTF16PtrFromString(text)
		procAppendMenuW.Call(hMenu, flags, id, uintptr(unsafe.Pointer(p)))
	}

	appendItem(mfString|mfGrayed, 0, label)
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, idOpen, "打开主界面")
	toggleFlags := uintptr(mfString)
	if busy {
		toggleFlags |= mfGrayed
	}
	if running {
		appendItem(toggleFlags, idToggle, "断开连接")
		appendItem(toggleFlags, idRestart, "重新连接")
	} else {
		appendItem(toggleFlags, idToggle, "启动组网")
	}
	appendItem(mfSeparator, 0, "")
	appendItem(mfString, idExitAll, "全部退出")

	t.mu.Lock()
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd == 0 {
		return
	}

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(uintptr(hwnd))
	procTrackPopupMenu.Call(hMenu, tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(hwnd), 0)
}

func trayWndProc(hwnd windows.Handle, umsg uint32, wParam, lParam uintptr) uintptr {
	activeMu.RLock()
	t := active
	activeMu.RUnlock()

	switch umsg {
	case wmTray:
		switch lParam {
		case wmLButtonUp, wmLButtonDblClk:
			if t != nil && t.cb.OnOpen != nil {
				go t.cb.OnOpen()
			}
		case wmRButtonUp:
			if t != nil {
				t.showMenu()
			}
		}
		return 0
	case wmCommand:
		if t != nil {
			switch wParam & 0xffff {
			case idOpen:
				if t.cb.OnOpen != nil {
					go t.cb.OnOpen()
				}
			case idToggle:
				if t.cb.OnToggle != nil {
					go t.cb.OnToggle()
				}
			case idRestart:
				if t.cb.OnRestart != nil {
					go t.cb.OnRestart()
				}
			case idExitAll:
				if t.cb.OnExitAll != nil {
					go t.cb.OnExitAll()
				}
			}
		}
		return 0
	case wmUpdateTooltip:
		if t != nil {
			t.mu.Lock()
			tip := t.tip
			t.mu.Unlock()
			t.notify(nimModify, tip)
		}
		return 0
	case wmQuitTray:
		procDestroyWindow.Call(uintptr(hwnd))
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(umsg), wParam, lParam)
	return ret
}

// createDefaultIcon builds a crisp 32x32 32-bit BGRA DIB icon in memory (blue-purple gradient rounded badge with network node glyph).
func createDefaultIcon() windows.Handle {
	const w, h = 32, 32
	var buf bytes.Buffer
	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2)) // height * 2 for XOR + AND mask
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(w*h*4))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))

	// Pixels (bottom-up BGRA)
	px := make([]byte, w*h*4)
	setPx := func(x, y int, r, g, b, a byte) {
		if x < 0 || x >= w || y < 0 || y >= h {
			return
		}
		// flip Y for bottom-up DIB
		idx := ((h-1-y)*w + x) * 4
		px[idx+0] = b
		px[idx+1] = g
		px[idx+2] = r
		px[idx+3] = a
	}

	// Rounded rect background with emerald->cyan gradient (#10b981 -> #0891b2) matching companion Client icon
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := 0, 0
			if x < 7 {
				dx = 7 - x
			} else if x > 24 {
				dx = x - 24
			}
			if y < 7 {
				dy = 7 - y
			} else if y > 24 {
				dy = y - 24
			}
			if dx*dx+dy*dy <= 49 {
				t := float64(x+y) / float64(w+h)
				r := byte(16 + t*(8-16))
				g := byte(185 + t*(145-185))
				b := byte(129 + t*(178-129))
				setPx(x, y, r, g, b, 255)
			}
		}
	}

	// Draw 3 white nodes and connecting lines (top 16,8; bottom-left 9,23; bottom-right 23,23; center 16,16)
	drawLine := func(x0, y0, x1, y1 int) {
		steps := 32
		for i := 0; i <= steps; i++ {
			x := x0 + (x1-x0)*i/steps
			y := y0 + (y1-y0)*i/steps
			for ox := -1; ox <= 1; ox++ {
				for oy := -1; oy <= 1; oy++ {
					if ox*ox+oy*oy <= 1 {
						setPx(x+ox, y+oy, 255, 255, 255, 235)
					}
				}
			}
		}
	}
	drawDot := func(cx, cy, rad int) {
		for y := cy - rad; y <= cy+rad; y++ {
			for x := cx - rad; x <= cx+rad; x++ {
				if (x-cx)*(x-cx)+(y-cy)*(y-cy) <= rad*rad {
					setPx(x, y, 255, 255, 255, 255)
				}
			}
		}
	}
	drawLine(16, 8, 16, 16)
	drawLine(16, 16, 9, 23)
	drawLine(16, 16, 23, 23)
	drawDot(16, 8, 3)
	drawDot(9, 23, 3)
	drawDot(23, 23, 3)

	buf.Write(px)
	// AND mask (all 0s, 32/8 * 32 = 128 bytes)
	buf.Write(make([]byte, (w/8)*h))

	data := buf.Bytes()
	hIcon, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)),
		1,
		0x00030000,
		w, h, 0,
	)
	return windows.Handle(hIcon)
}
