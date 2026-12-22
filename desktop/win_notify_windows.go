//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/desktop"
)

var (
	kernel32DLL                  = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentPackageFullNam = kernel32DLL.NewProc("GetCurrentPackageFullName")
	procRtlMoveMemory            = kernel32DLL.NewProc("RtlMoveMemory")

	combaseDLL                  = syscall.NewLazyDLL("combase.dll")
	procRoInitialize            = combaseDLL.NewProc("RoInitialize")
	procRoUninitialize          = combaseDLL.NewProc("RoUninitialize")
	procRoGetActivationFactory  = combaseDLL.NewProc("RoGetActivationFactory")
	procWindowsCreateString     = combaseDLL.NewProc("WindowsCreateString")
	procWindowsDeleteString     = combaseDLL.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuff = combaseDLL.NewProc("WindowsGetStringRawBuffer")

	shell32DLL        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")
)

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	// Windows.UI.Notifications.Management.IUserNotificationListenerStatics
	iidUserNotificationListenerStatics = winGUID{
		Data1: 0xff6123cf, Data2: 0x4386, Data3: 0x4aa3,
		Data4: [8]byte{0xb7, 0x3d, 0xb8, 0x04, 0xe5, 0xb6, 0x3b, 0x23},
	}
	// Windows.Foundation.IAsyncInfo
	iidAsyncInfo = winGUID{
		Data1: 0x00000036, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
)

const (
	roInitMultithreaded = 1
	hrOK                = 0
	hrFalse             = 1
	hrRPCChangedMode    = 0x80010106

	appModelErrorNoPackage  = 15700
	errorInsufficientBuffer = 122

	notificationKindToast = 1

	asyncStatusCompleted = 1
	asyncStatusCanceled  = 2
	asyncStatusError     = 3

	filetimeUnixDiffSec = 11644473600
)

type windowsWinRTNotifyProvider struct{}

func newPlatformWinNotifyProvider() desktop.WindowsNotifyProvider {
	return &windowsWinRTNotifyProvider{}
}

func (p *windowsWinRTNotifyProvider) ProbeStatus() desktop.WindowsNotifyProviderStatus {
	pkgName, packaged := currentPackageFullName()
	if !packaged {
		return desktop.WindowsNotifyProviderStatus{
			Supported:    true,
			Packaged:     false,
			AccessStatus: desktop.WinNotifyAccessUnpackaged,
		}
	}

	access := desktop.WinNotifyAccessUnspecified
	var lastErr string
	if err := withWinRT(func() error {
		listener, err := getCurrentUserNotificationListener()
		if err != nil {
			return err
		}
		defer comRelease(listener)

		var rawStatus int32
		// IUserNotificationListener::GetAccessStatus (slot 7)
		hr := comCall(listener, 7, uintptr(unsafe.Pointer(&rawStatus)))
		if hrFailed(hr) {
			return fmt.Errorf("GetAccessStatus failed: 0x%08x", uint32(hr))
		}
		access = mapWinRTAccessStatus(rawStatus)
		return nil
	}); err != nil {
		lastErr = err.Error()
	}

	return desktop.WindowsNotifyProviderStatus{
		Supported:       true,
		Packaged:        true,
		PackageFullName: pkgName,
		AccessStatus:    access,
		LastError:       lastErr,
	}
}

func (p *windowsWinRTNotifyProvider) RequestAccess(ctx context.Context) (desktop.WindowsNotifyAccessStatus, error) {
	if _, packaged := currentPackageFullName(); !packaged {
		return desktop.WinNotifyAccessUnpackaged, errors.New("当前为非打包 exe 模式，请先运行 register-windows-sparse-package.ps1 注册 Sparse Package 包身份")
	}
	outStatus := desktop.WinNotifyAccessUnspecified
	err := withWinRT(func() error {
		listener, err := getCurrentUserNotificationListener()
		if err != nil {
			return err
		}
		defer comRelease(listener)

		var asyncOp unsafe.Pointer
		// IUserNotificationListener::RequestAccessAsync (slot 6)
		hr := comCall(listener, 6, uintptr(unsafe.Pointer(&asyncOp)))
		if hrFailed(hr) || asyncOp == nil {
			return fmt.Errorf("RequestAccessAsync failed: 0x%08x", uint32(hr))
		}
		defer comRelease(asyncOp)

		if err := waitWinRTAsync(ctx, asyncOp); err != nil {
			return err
		}
		var rawStatus int32
		// IAsyncOperation<UserNotificationListenerAccessStatus>::GetResults (slot 8)
		hr = comCall(asyncOp, 8, uintptr(unsafe.Pointer(&rawStatus)))
		if hrFailed(hr) {
			return fmt.Errorf("RequestAccessAsync.GetResults failed: 0x%08x", uint32(hr))
		}
		outStatus = mapWinRTAccessStatus(rawStatus)
		return nil
	})
	return outStatus, err
}

func (p *windowsWinRTNotifyProvider) ListNotifications(ctx context.Context) ([]core.WindowsCapturedNotification, error) {
	if _, packaged := currentPackageFullName(); !packaged {
		return nil, errors.New("unpackaged process cannot query UserNotificationListener")
	}
	var out []core.WindowsCapturedNotification
	err := withWinRT(func() error {
		listener, err := getCurrentUserNotificationListener()
		if err != nil {
			return err
		}
		defer comRelease(listener)

		var asyncOp unsafe.Pointer
		// IUserNotificationListener::GetNotificationsAsync (slot 10)
		hr := comCall(listener, 10, uintptr(notificationKindToast), uintptr(unsafe.Pointer(&asyncOp)))
		if hrFailed(hr) || asyncOp == nil {
			return fmt.Errorf("GetNotificationsAsync failed: 0x%08x", uint32(hr))
		}
		defer comRelease(asyncOp)

		if err := waitWinRTAsync(ctx, asyncOp); err != nil {
			return err
		}
		var vecView unsafe.Pointer
		// IAsyncOperation<IVectorView<UserNotification>>::GetResults (slot 8)
		hr = comCall(asyncOp, 8, uintptr(unsafe.Pointer(&vecView)))
		if hrFailed(hr) {
			return fmt.Errorf("GetNotificationsAsync.GetResults failed: 0x%08x", uint32(hr))
		}
		if vecView == nil {
			return nil
		}
		defer comRelease(vecView)

		var count uint32
		// IVectorView::get_Size (slot 7)
		hr = comCall(vecView, 7, uintptr(unsafe.Pointer(&count)))
		if hrFailed(hr) {
			return fmt.Errorf("IVectorView.Size failed: 0x%08x", uint32(hr))
		}

		out = make([]core.WindowsCapturedNotification, 0, count)
		for i := uint32(0); i < count; i++ {
			var userNotif unsafe.Pointer
			// IVectorView::GetAt (slot 6)
			hr = comCall(vecView, 6, uintptr(i), uintptr(unsafe.Pointer(&userNotif)))
			if hrFailed(hr) || userNotif == nil {
				continue
			}
			parsed, ok := extractUserNotification(userNotif)
			comRelease(userNotif)
			if ok {
				out = append(out, parsed)
			}
		}
		return nil
	})
	return out, err
}

func (p *windowsWinRTNotifyProvider) RemoveNotification(id uint32) error {
	if _, packaged := currentPackageFullName(); !packaged {
		return errors.New("unpackaged process cannot remove notifications")
	}
	return withWinRT(func() error {
		listener, err := getCurrentUserNotificationListener()
		if err != nil {
			return err
		}
		defer comRelease(listener)

		// IUserNotificationListener::RemoveNotification (slot 13)
		hr := comCall(listener, 13, uintptr(id))
		if hrFailed(hr) {
			return fmt.Errorf("RemoveNotification(%d) failed: 0x%08x", id, uint32(hr))
		}
		return nil
	})
}

func (p *windowsWinRTNotifyProvider) OpenSettings() error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := syscall.UTF16PtrFromString("ms-settings:privacy-notifications")
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(target)),
		0,
		0,
		1, // SW_SHOWNORMAL
	)
	if r <= 32 {
		return fmt.Errorf("open Windows notification settings failed: %v", callErr)
	}
	return nil
}

func currentPackageFullName() (string, bool) {
	if err := procGetCurrentPackageFullNam.Find(); err != nil {
		return "", false
	}
	var length uint32
	ret, _, _ := procGetCurrentPackageFullNam.Call(uintptr(unsafe.Pointer(&length)), 0)
	if ret == appModelErrorNoPackage || (ret != errorInsufficientBuffer && ret != 0) || length == 0 {
		return "", false
	}
	buf := make([]uint16, length)
	ret, _, _ = procGetCurrentPackageFullNam.Call(
		uintptr(unsafe.Pointer(&length)),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ret != 0 {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func withWinRT(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procRoInitialize.Call(uintptr(roInitMultithreaded))
	shouldUninit := hr == hrOK || hr == hrFalse
	if !shouldUninit && uint32(hr) != hrRPCChangedMode {
		return fmt.Errorf("RoInitialize failed: 0x%08x", uint32(hr))
	}
	if shouldUninit {
		defer procRoUninitialize.Call()
	}
	return fn()
}

func getCurrentUserNotificationListener() (unsafe.Pointer, error) {
	className, err := newHString("Windows.UI.Notifications.Management.UserNotificationListener")
	if err != nil {
		return nil, err
	}
	defer deleteHString(className)

	var statics unsafe.Pointer
	hr, _, _ := procRoGetActivationFactory.Call(
		className,
		uintptr(unsafe.Pointer(&iidUserNotificationListenerStatics)),
		uintptr(unsafe.Pointer(&statics)),
	)
	if hrFailed(hr) || statics == nil {
		return nil, fmt.Errorf("RoGetActivationFactory(UserNotificationListener) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(statics)

	var listener unsafe.Pointer
	// IUserNotificationListenerStatics::get_Current (slot 6)
	hr = comCall(statics, 6, uintptr(unsafe.Pointer(&listener)))
	if hrFailed(hr) || listener == nil {
		return nil, fmt.Errorf("UserNotificationListener.Current failed: 0x%08x", uint32(hr))
	}
	return listener, nil
}

func waitWinRTAsync(ctx context.Context, asyncOp unsafe.Pointer) error {
	var asyncInfo unsafe.Pointer
	// IUnknown::QueryInterface (slot 0)
	hr := comCall(asyncOp, 0, uintptr(unsafe.Pointer(&iidAsyncInfo)), uintptr(unsafe.Pointer(&asyncInfo)))
	if hrFailed(hr) || asyncInfo == nil {
		return fmt.Errorf("QueryInterface(IAsyncInfo) failed: 0x%08x", uint32(hr))
	}
	defer comRelease(asyncInfo)

	for {
		var status int32
		// IAsyncInfo::get_Status (slot 7)
		hr = comCall(asyncInfo, 7, uintptr(unsafe.Pointer(&status)))
		if hrFailed(hr) {
			return fmt.Errorf("IAsyncInfo.Status failed: 0x%08x", uint32(hr))
		}
		switch status {
		case asyncStatusCompleted:
			return nil
		case asyncStatusCanceled:
			return errors.New("winrt async operation canceled")
		case asyncStatusError:
			var errCode int32
			// IAsyncInfo::get_ErrorCode (slot 8)
			_ = comCall(asyncInfo, 8, uintptr(unsafe.Pointer(&errCode)))
			return fmt.Errorf("winrt async operation error: 0x%08x", uint32(errCode))
		}
		select {
		case <-ctx.Done():
			// IAsyncInfo::Cancel (slot 9)
			_ = comCall(asyncInfo, 9)
			return ctx.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func extractUserNotification(userNotif unsafe.Pointer) (core.WindowsCapturedNotification, bool) {
	var id uint32
	// IUserNotification::get_Id (slot 8)
	if hrFailed(comCall(userNotif, 8, uintptr(unsafe.Pointer(&id)))) {
		return core.WindowsCapturedNotification{}, false
	}

	var universalTime int64
	// IUserNotification::get_CreationTime (slot 9)
	createdAt := time.Now().UTC()
	if !hrFailed(comCall(userNotif, 9, uintptr(unsafe.Pointer(&universalTime)))) && universalTime > 0 {
		sec := universalTime/10_000_000 - filetimeUnixDiffSec
		nsec := (universalTime % 10_000_000) * 100
		if sec > 0 {
			createdAt = time.Unix(sec, nsec).UTC()
		}
	}

	var appID, appName string
	var appInfo unsafe.Pointer
	// IUserNotification::get_AppInfo (slot 7)
	if !hrFailed(comCall(userNotif, 7, uintptr(unsafe.Pointer(&appInfo)))) && appInfo != nil {
		defer comRelease(appInfo)
		var aumidH uintptr
		// IAppInfo::get_AppUserModelId (slot 7)
		if !hrFailed(comCall(appInfo, 7, uintptr(unsafe.Pointer(&aumidH)))) && aumidH != 0 {
			appID = hStringToGo(aumidH)
			deleteHString(aumidH)
		}
		var dispInfo unsafe.Pointer
		// IAppInfo::get_DisplayInfo (slot 8)
		if !hrFailed(comCall(appInfo, 8, uintptr(unsafe.Pointer(&dispInfo)))) && dispInfo != nil {
			defer comRelease(dispInfo)
			var nameH uintptr
			// IAppDisplayInfo::get_DisplayName (slot 6)
			if !hrFailed(comCall(dispInfo, 6, uintptr(unsafe.Pointer(&nameH)))) && nameH != 0 {
				appName = hStringToGo(nameH)
				deleteHString(nameH)
			}
		}
	}

	var title, body string
	var notif unsafe.Pointer
	// IUserNotification::get_Notification (slot 6)
	if !hrFailed(comCall(userNotif, 6, uintptr(unsafe.Pointer(&notif)))) && notif != nil {
		defer comRelease(notif)
		title, body = extractNotificationText(notif)
	}

	return core.WindowsCapturedNotification{
		ID:        id,
		AppID:     strings.TrimSpace(appID),
		AppName:   strings.TrimSpace(appName),
		Title:     strings.TrimSpace(title),
		Body:      strings.TrimSpace(body),
		CreatedAt: createdAt,
	}, true
}

func extractNotificationText(notif unsafe.Pointer) (string, string) {
	var visual unsafe.Pointer
	// INotification::get_Visual (slot 8)
	if hrFailed(comCall(notif, 8, uintptr(unsafe.Pointer(&visual)))) || visual == nil {
		return "", ""
	}
	defer comRelease(visual)

	tplH, err := newHString("ToastGeneric")
	if err != nil {
		return "", ""
	}
	defer deleteHString(tplH)

	var binding unsafe.Pointer
	// INotificationVisual::GetBinding (slot 9)
	if hrFailed(comCall(visual, 9, tplH, uintptr(unsafe.Pointer(&binding)))) || binding == nil {
		// 退回读取第一个 Binding（兼容非 ToastGeneric 模板）
		var bindingsVec unsafe.Pointer
		// INotificationVisual::get_Bindings (slot 8)
		if !hrFailed(comCall(visual, 8, uintptr(unsafe.Pointer(&bindingsVec)))) && bindingsVec != nil {
			defer comRelease(bindingsVec)
			var bCount uint32
			if !hrFailed(comCall(bindingsVec, 7, uintptr(unsafe.Pointer(&bCount)))) && bCount > 0 {
				_ = comCall(bindingsVec, 6, 0, uintptr(unsafe.Pointer(&binding)))
			}
		}
	}
	if binding == nil {
		return "", ""
	}
	defer comRelease(binding)

	var textVec unsafe.Pointer
	// INotificationBinding::GetTextElements (slot 11)
	if hrFailed(comCall(binding, 11, uintptr(unsafe.Pointer(&textVec)))) || textVec == nil {
		return "", ""
	}
	defer comRelease(textVec)

	var count uint32
	if hrFailed(comCall(textVec, 7, uintptr(unsafe.Pointer(&count)))) || count == 0 {
		return "", ""
	}

	lines := make([]string, 0, count)
	for i := uint32(0); i < count; i++ {
		var textElem unsafe.Pointer
		if hrFailed(comCall(textVec, 6, uintptr(i), uintptr(unsafe.Pointer(&textElem)))) || textElem == nil {
			continue
		}
		var textH uintptr
		// IAdaptiveNotificationText::get_Text (slot 6)
		if !hrFailed(comCall(textElem, 6, uintptr(unsafe.Pointer(&textH)))) && textH != 0 {
			s := strings.TrimSpace(hStringToGo(textH))
			deleteHString(textH)
			if s != "" {
				lines = append(lines, s)
			}
		}
		comRelease(textElem)
	}
	if len(lines) == 0 {
		return "", ""
	}
	if len(lines) == 1 {
		return lines[0], ""
	}
	return lines[0], strings.Join(lines[1:], "\n")
}

func mapWinRTAccessStatus(raw int32) desktop.WindowsNotifyAccessStatus {
	switch raw {
	case 1:
		return desktop.WinNotifyAccessAllowed
	case 2:
		return desktop.WinNotifyAccessDenied
	default:
		return desktop.WinNotifyAccessUnspecified
	}
}

func hrFailed(hr uintptr) bool {
	return int32(hr) < 0
}

func comCall(obj unsafe.Pointer, slot int, args ...uintptr) uintptr {
	vtbl := *(**[32]uintptr)(obj)
	fn := vtbl[slot]
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, uintptr(obj))
	callArgs = append(callArgs, args...)
	ret, _, _ := syscall.SyscallN(fn, callArgs...)
	return ret
}

func comRelease(obj unsafe.Pointer) {
	if obj != nil {
		// IUnknown::Release (slot 2)
		_ = comCall(obj, 2)
	}
}

func newHString(s string) (uintptr, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	length := uint32(len(u16) - 1)
	var ptr uintptr
	if length > 0 {
		ptr = uintptr(unsafe.Pointer(&u16[0]))
	}
	hr, _, _ := procWindowsCreateString.Call(ptr, uintptr(length), uintptr(unsafe.Pointer(&h)))
	if hrFailed(hr) {
		return 0, fmt.Errorf("WindowsCreateString failed: 0x%08x", uint32(hr))
	}
	return h, nil
}

func deleteHString(h uintptr) {
	if h != 0 {
		_, _, _ = procWindowsDeleteString.Call(h)
	}
}

func hStringToGo(h uintptr) string {
	if h == 0 {
		return ""
	}
	var length uint32
	rawPtr, _, _ := procWindowsGetStringRawBuff.Call(h, uintptr(unsafe.Pointer(&length)))
	if rawPtr == 0 || length == 0 {
		return ""
	}
	buf := make([]uint16, length)
	_, _, _ = procRtlMoveMemory.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		rawPtr,
		uintptr(length)*2,
	)
	return syscall.UTF16ToString(buf)
}
