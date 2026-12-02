package winutil

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW         = user32.NewProc("FindWindowW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
)

const swRestore = 9

// SingleInstance ensures only one instance of the app runs at a time.
type SingleInstance struct {
	handle windows.Handle
}

// AcquireSingleInstance returns (instance, true, nil) if this is the first instance.
// If another instance is already running, it returns (nil, false, nil) and tries to focus it.
func AcquireSingleInstance(mutexName, windowTitle string) (*SingleInstance, bool, error) {
	namePtr, err := syscall.UTF16PtrFromString(mutexName)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateMutex(nil, false, namePtr)
	if err != nil {
		if err == windows.ERROR_ALREADY_EXISTS {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			BringWindowToFront(windowTitle)
			return nil, false, nil
		}
		return nil, false, err
	}
	return &SingleInstance{handle: h}, true, nil
}

func (s *SingleInstance) Release() {
	if s != nil && s.handle != 0 {
		_ = windows.CloseHandle(s.handle)
		s.handle = 0
	}
}

func BringWindowToFront(title string) {
	tPtr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(tPtr)))
	if hwnd != 0 {
		procShowWindow.Call(hwnd, swRestore)
		procSetForegroundWindow.Call(hwnd)
	}
}
