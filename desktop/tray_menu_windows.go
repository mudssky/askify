//go:build windows

package main

import (
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	trayMenuKernel32DLL     = syscall.NewLazyDLL("kernel32.dll")
	procTrayGetModuleHandle = trayMenuKernel32DLL.NewProc("GetModuleHandleW")

	trayMenuUser32DLL        = syscall.NewLazyDLL("user32.dll")
	procTrayRegisterClassExW = trayMenuUser32DLL.NewProc("RegisterClassExW")
	procTrayCreateWindowExW  = trayMenuUser32DLL.NewProc("CreateWindowExW")
	procTrayDestroyWindow    = trayMenuUser32DLL.NewProc("DestroyWindow")
	procTrayDefWindowProcW   = trayMenuUser32DLL.NewProc("DefWindowProcW")
	procTrayCreatePopupMenu  = trayMenuUser32DLL.NewProc("CreatePopupMenu")
	procTrayDestroyMenu      = trayMenuUser32DLL.NewProc("DestroyMenu")
	procTrayAppendMenuW      = trayMenuUser32DLL.NewProc("AppendMenuW")
	procTrayTrackPopupMenuEx = trayMenuUser32DLL.NewProc("TrackPopupMenuEx")
	procTrayGetCursorPos     = trayMenuUser32DLL.NewProc("GetCursorPos")
	procTraySetForegroundWnd = trayMenuUser32DLL.NewProc("SetForegroundWindow")
	procTrayPostMessageW     = trayMenuUser32DLL.NewProc("PostMessageW")
)

const (
	winWSPopup        = 0x80000000
	winWSExToolWindow = 0x00000080

	winWMNull = 0x0000

	winMFString    = 0x0000
	winMFGrayed    = 0x0001
	winMFDisabled  = 0x0002
	winMFChecked   = 0x0008
	winMFPopup     = 0x0010
	winMFSeparator = 0x0800

	winTPMLeftAlign   = 0x0000
	winTPMRightButton = 0x0002
	winTPMBottomAlign = 0x0020
	winTPMNoNotify    = 0x0080
	winTPMReturnCmd   = 0x0100

	winTrayMenuClassName = "AskifyNativeTrayMenuOwner"
	winTrayMenuDebounce  = 180 * time.Millisecond
)

type winTrayWNDCLASSEXW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winTrayPOINT struct {
	x int32
	y int32
}

type winNativeTrayMenuState struct {
	classOnce    sync.Once
	ownerHWND    uintptr
	showing      atomic.Bool
	lastClosedNs atomic.Int64
}

var winTrayMenu winNativeTrayMenuState

// ensureWindowsTrayMenuOwner 懒创建一个真正的隐藏顶层窗口（非 HWND_MESSAGE、非 WS_DISABLED）
// 作为 TrackPopupMenuEx 的 owner：Wails v3.1.0 托盘窗口使用 HWND_MESSAGE，导致 SetForegroundWindow 必然失败，
// 进而引发 Windows 10/11 任务栏及溢出区右键菜单静默失效或秒关。
func ensureWindowsTrayMenuOwner() uintptr {
	if winTrayMenu.ownerHWND != 0 {
		return winTrayMenu.ownerHWND
	}
	hInst, _, _ := procTrayGetModuleHandle.Call(0)
	classNamePtr, err := syscall.UTF16PtrFromString(winTrayMenuClassName)
	if err != nil {
		return 0
	}
	winTrayMenu.classOnce.Do(func() {
		wc := winTrayWNDCLASSEXW{
			cbSize:        uint32(unsafe.Sizeof(winTrayWNDCLASSEXW{})),
			lpfnWndProc:   procTrayDefWindowProcW.Addr(),
			hInstance:     hInst,
			lpszClassName: classNamePtr,
		}
		_, _, _ = procTrayRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})
	hwnd, _, _ := procTrayCreateWindowExW.Call(
		winWSExToolWindow,
		uintptr(unsafe.Pointer(classNamePtr)),
		0,
		winWSPopup,
		0, 0, 0, 0,
		0, // 顶层窗口（hwndParent = 0），绝不使用 HWND_MESSAGE
		0,
		hInst,
		0,
	)
	winTrayMenu.ownerHWND = hwnd
	return hwnd
}

func (tc *trayController) openNativeTrayMenu() {
	if tc == nil || tc.ctrl == nil {
		return
	}
	nowNs := time.Now().UnixNano()
	if !shouldOpenNativeTrayMenu(&winTrayMenu.showing, &winTrayMenu.lastClosedNs, nowNs, winTrayMenuDebounce) {
		return
	}
	defer func() {
		winTrayMenu.lastClosedNs.Store(time.Now().UnixNano())
		winTrayMenu.showing.Store(false)
	}()

	ownerHWND := ensureWindowsTrayMenuOwner()
	if ownerHWND == 0 {
		return
	}

	snap := tc.ctrl.Snapshot()
	specs := tc.buildNativeMenuSpecs(snap)
	if len(specs) == 0 {
		return
	}

	callbacks := make(map[uint32]func())
	nextID := uint32(1)
	rootMenu, ok := buildWin32PopupMenu(specs, &nextID, callbacks)
	if !ok || rootMenu == 0 {
		return
	}
	defer func() {
		_, _, _ = procTrayDestroyMenu.Call(rootMenu)
	}()

	var pt winTrayPOINT
	if ret, _, _ := procTrayGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ret == 0 {
		return
	}

	_, _, _ = procTraySetForegroundWnd.Call(ownerHWND)
	flags := uintptr(winTPMReturnCmd | winTPMNoNotify | winTPMRightButton | winTPMLeftAlign | winTPMBottomAlign)
	cmdRet, _, _ := procTrayTrackPopupMenuEx.Call(
		rootMenu,
		flags,
		uintptr(int(pt.x)),
		uintptr(int(pt.y)),
		ownerHWND,
		0,
	)
	// 按 MS KB135788 在 TrackPopupMenuEx 返回后投递 WM_NULL，确保菜单状态机彻底复位。
	_, _, _ = procTrayPostMessageW.Call(ownerHWND, winWMNull, 0, 0)

	if cmdID := uint32(cmdRet); cmdID != 0 {
		if fn := callbacks[cmdID]; fn != nil {
			go fn()
		}
	}
}

func (tc *trayController) stopNativeTrayMenu() {
	if winTrayMenu.ownerHWND != 0 {
		_, _, _ = procTrayDestroyWindow.Call(winTrayMenu.ownerHWND)
		winTrayMenu.ownerHWND = 0
	}
}

func buildWin32PopupMenu(specs []trayMenuSpec, nextID *uint32, callbacks map[uint32]func()) (uintptr, bool) {
	hMenu, _, _ := procTrayCreatePopupMenu.Call()
	if hMenu == 0 {
		return 0, false
	}
	for _, spec := range specs {
		if spec.separator {
			_, _, _ = procTrayAppendMenuW.Call(hMenu, winMFSeparator, 0, 0)
			continue
		}
		labelPtr, err := syscall.UTF16PtrFromString(spec.label)
		if err != nil {
			continue
		}
		if len(spec.children) > 0 {
			subMenu, ok := buildWin32PopupMenu(spec.children, nextID, callbacks)
			if !ok || subMenu == 0 {
				continue
			}
			flags := uintptr(winMFString | winMFPopup)
			if spec.disabled {
				flags |= winMFGrayed | winMFDisabled
			}
			ret, _, _ := procTrayAppendMenuW.Call(hMenu, flags, subMenu, uintptr(unsafe.Pointer(labelPtr)))
			if ret == 0 {
				_, _, _ = procTrayDestroyMenu.Call(subMenu)
			}
			continue
		}
		id := *nextID
		*nextID++
		if spec.onClick != nil {
			callbacks[id] = spec.onClick
		}
		flags := uintptr(winMFString)
		if spec.disabled {
			flags |= winMFGrayed | winMFDisabled
		}
		if spec.checked {
			flags |= winMFChecked
		}
		_, _, _ = procTrayAppendMenuW.Call(hMenu, flags, uintptr(id), uintptr(unsafe.Pointer(labelPtr)))
	}
	return hMenu, true
}
