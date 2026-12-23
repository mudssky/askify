//go:build windows

package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/desktop"
)

//go:embed build/windows/AppxManifest.xml
var embeddedSparseAppxManifest string

const sparsePackageName = "Mudssky.Askify"

var (
	kernel32DLL                    = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentPackageFullNam   = kernel32DLL.NewProc("GetCurrentPackageFullName")
	procRtlMoveMemory              = kernel32DLL.NewProc("RtlMoveMemory")
	procGetProcessHeap             = kernel32DLL.NewProc("GetProcessHeap")
	procHeapAlloc                  = kernel32DLL.NewProc("HeapAlloc")
	procHeapFree                   = kernel32DLL.NewProc("HeapFree")
	procOpenProcess                = kernel32DLL.NewProc("OpenProcess")
	procCloseHandle                = kernel32DLL.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32DLL.NewProc("QueryFullProcessImageNameW")
	procGetCurrentThreadId         = kernel32DLL.NewProc("GetCurrentThreadId")

	combaseDLL                  = syscall.NewLazyDLL("combase.dll")
	procRoInitialize            = combaseDLL.NewProc("RoInitialize")
	procRoUninitialize          = combaseDLL.NewProc("RoUninitialize")
	procRoGetActivationFactory  = combaseDLL.NewProc("RoGetActivationFactory")
	procWindowsCreateString     = combaseDLL.NewProc("WindowsCreateString")
	procWindowsDeleteString     = combaseDLL.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuff = combaseDLL.NewProc("WindowsGetStringRawBuffer")

	shell32DLL        = syscall.NewLazyDLL("shell32.dll")
	procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")

	winUser32DLL                = syscall.NewLazyDLL("user32.dll")
	procEnumWindows             = winUser32DLL.NewProc("EnumWindows")
	procIsWindowVisible         = winUser32DLL.NewProc("IsWindowVisible")
	procIsIconic                = winUser32DLL.NewProc("IsIconic")
	procShowWindow              = winUser32DLL.NewProc("ShowWindow")
	procSetForegroundWindow     = winUser32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop        = winUser32DLL.NewProc("BringWindowToTop")
	procGetForegroundWindow     = winUser32DLL.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessI = winUser32DLL.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput       = winUser32DLL.NewProc("AttachThreadInput")
	procGetWindowTextW          = winUser32DLL.NewProc("GetWindowTextW")
	procGetWindowTextLengthW    = winUser32DLL.NewProc("GetWindowTextLengthW")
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
	// IUnknown
	iidIUnknown = winGUID{
		Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	// IAgileObject (marker interface telling WinRT MTA our handler is free-threaded)
	iidIAgileObject = winGUID{
		Data1: 0x94ea2b94, Data2: 0xe9cc, Data3: 0x49e0,
		Data4: [8]byte{0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90},
	}
	// ITypedEventHandler<UserNotificationListener, UserNotificationChangedEventArgs>
	// Verified via RFC 4122 UUIDv5 PIID: 10242902-b897-5507-9922-2c0a7d34464d
	iidNotificationChangedHandler = winGUID{
		Data1: 0x10242902, Data2: 0xb897, Data3: 0x5507,
		Data4: [8]byte{0x99, 0x22, 0x2c, 0x0a, 0x7d, 0x34, 0x46, 0x4d},
	}
)

const (
	roInitMultithreaded = 1
	hrOK                = 0
	hrFalse             = 1
	hrNoInterface       = 0x80004002
	hrFail              = 0x80004005
	hrRPCChangedMode    = 0x80010106

	heapZeroMemory = 0x00000008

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
		return desktop.WinNotifyAccessUnpackaged, errors.New("当前为非打包模式，请先点击「一键注册包身份」并重启 Askify 桌面端")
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

// GetNotificationByID 通过 IUserNotificationListener::GetNotification (slot 11) 按 ID 单条直取通知，
// 配合 NotificationChanged 事件回调实现 O(1) 低开销读取，无需遍历全量操作中心列表。
func (p *windowsWinRTNotifyProvider) GetNotificationByID(_ context.Context, id uint32) (core.WindowsCapturedNotification, bool, error) {
	if _, packaged := currentPackageFullName(); !packaged {
		return core.WindowsCapturedNotification{}, false, errors.New("unpackaged process cannot query notification")
	}
	var result core.WindowsCapturedNotification
	var found bool
	err := withWinRT(func() error {
		listener, err := getCurrentUserNotificationListener()
		if err != nil {
			return err
		}
		defer comRelease(listener)

		var userNotif unsafe.Pointer
		// IUserNotificationListener::GetNotification (slot 11)
		hr := comCall(listener, 11, uintptr(id), uintptr(unsafe.Pointer(&userNotif)))
		if hrFailed(hr) {
			return fmt.Errorf("GetNotification(%d) failed: 0x%08x", id, uint32(hr))
		}
		if userNotif == nil {
			return nil
		}
		defer comRelease(userNotif)
		parsed, ok := extractUserNotification(userNotif)
		if ok {
			result = parsed
			found = true
		}
		return nil
	})
	return result, found, err
}

// SubscribeNotifications 订阅 WinRT IUserNotificationListener::NotificationChanged 事件，
// 在独立 MTA 常驻线程上保持监听器与回调令牌生命周期，彻底消除高频轮询唤醒。
func (p *windowsWinRTNotifyProvider) SubscribeNotifications(
	ctx context.Context,
	onChange func(desktop.WindowsNotifyChangeEvent),
) (func(), error) {
	if _, packaged := currentPackageFullName(); !packaged {
		return nil, errors.New("unpackaged process cannot subscribe NotificationChanged")
	}
	if onChange == nil {
		return nil, errors.New("onChange callback is nil")
	}

	readyCh := make(chan error, 1)
	unsubCh := make(chan struct{})
	doneCh := make(chan struct{})

	go func() {
		defer close(doneCh)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := procRoInitialize.Call(uintptr(roInitMultithreaded))
		shouldUninit := hr == hrOK || hr == hrFalse
		if !shouldUninit && uint32(hr) != hrRPCChangedMode {
			readyCh <- fmt.Errorf("RoInitialize failed: 0x%08x", uint32(hr))
			return
		}
		if shouldUninit {
			defer procRoUninitialize.Call()
		}

		listener, err := getCurrentUserNotificationListener()
		if err != nil {
			readyCh <- err
			return
		}
		defer comRelease(listener)

		handlerAddr, handleID, err := allocWinNotifyEventHandler(onChange)
		if err != nil {
			readyCh <- err
			return
		}

		var token int64
		// IUserNotificationListener::NotificationChanged (slot 8)
		regHR := comCall(listener, 8, handlerAddr, uintptr(unsafe.Pointer(&token)))
		if hrFailed(regHR) {
			closeWinNotifyEventHandler(handleID)
			_ = comCallAddr(handlerAddr, 2) // Release initial ref
			readyCh <- fmt.Errorf("add_NotificationChanged failed: 0x%08x", uint32(regHR))
			return
		}

		readyCh <- nil

		select {
		case <-unsubCh:
		case <-ctx.Done():
		}

		// IUserNotificationListener::RemoveNotificationChanged (slot 9)
		_ = comCall(listener, 9, uintptr(token))
		closeWinNotifyEventHandler(handleID)
		_ = comCallAddr(handlerAddr, 2) // Release initial ref
	}()

	if err := <-readyCh; err != nil {
		<-doneCh
		return nil, err
	}

	var unsubOnce sync.Once
	unsubscribe := func() {
		unsubOnce.Do(func() {
			close(unsubCh)
			<-doneCh
		})
	}
	return unsubscribe, nil
}

type winNotifyHandlerEntry struct {
	refCount int32
	closed   bool
	onChange func(desktop.WindowsNotifyChangeEvent)
}

var (
	winNotifyVtblOnce sync.Once
	winNotifyVtblAddr uintptr

	winNotifyHandlersMu sync.Mutex
	winNotifyNextID     uintptr = 1
	winNotifyHandlers           = make(map[uintptr]*winNotifyHandlerEntry)
)

func ensureWinNotifyHandlerVtbl() (uintptr, error) {
	winNotifyVtblOnce.Do(func() {
		heap, _, _ := procGetProcessHeap.Call()
		if heap == 0 {
			return
		}
		ptrSize := unsafe.Sizeof(uintptr(0))
		mem, _, _ := procHeapAlloc.Call(heap, heapZeroMemory, 4*ptrSize)
		if mem == 0 {
			return
		}
		slots := [4]uintptr{
			syscall.NewCallback(winNotifyHandlerQueryInterface),
			syscall.NewCallback(winNotifyHandlerAddRef),
			syscall.NewCallback(winNotifyHandlerRelease),
			syscall.NewCallback(winNotifyHandlerInvoke),
		}
		_, _, _ = procRtlMoveMemory.Call(mem, uintptr(unsafe.Pointer(&slots[0])), 4*ptrSize)
		winNotifyVtblAddr = mem
	})
	if winNotifyVtblAddr == 0 {
		return 0, errors.New("allocate WinRT event handler vtable failed")
	}
	return winNotifyVtblAddr, nil
}

func allocWinNotifyEventHandler(onChange func(desktop.WindowsNotifyChangeEvent)) (uintptr, uintptr, error) {
	vtbl, err := ensureWinNotifyHandlerVtbl()
	if err != nil {
		return 0, 0, err
	}
	heap, _, _ := procGetProcessHeap.Call()
	if heap == 0 {
		return 0, 0, errors.New("GetProcessHeap failed")
	}
	ptrSize := unsafe.Sizeof(uintptr(0))
	objAddr, _, _ := procHeapAlloc.Call(heap, heapZeroMemory, 2*ptrSize)
	if objAddr == 0 {
		return 0, 0, errors.New("HeapAlloc COM handler failed")
	}

	winNotifyHandlersMu.Lock()
	id := winNotifyNextID
	winNotifyNextID++
	winNotifyHandlers[id] = &winNotifyHandlerEntry{
		refCount: 1,
		onChange: onChange,
	}
	winNotifyHandlersMu.Unlock()

	objFields := [2]uintptr{vtbl, id}
	_, _, _ = procRtlMoveMemory.Call(objAddr, uintptr(unsafe.Pointer(&objFields[0])), 2*ptrSize)
	return objAddr, id, nil
}

func closeWinNotifyEventHandler(id uintptr) {
	winNotifyHandlersMu.Lock()
	if entry, ok := winNotifyHandlers[id]; ok {
		entry.closed = true
		entry.onChange = nil
	}
	winNotifyHandlersMu.Unlock()
}

func readHandlerID(thisAddr uintptr) uintptr {
	if thisAddr == 0 {
		return 0
	}
	var id uintptr
	ptrSize := unsafe.Sizeof(uintptr(0))
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&id)), thisAddr+ptrSize, ptrSize)
	return id
}

func winNotifyHandlerQueryInterface(thisAddr, riidAddr, ppvAddr uintptr) uintptr {
	if ppvAddr == 0 {
		return hrFail
	}
	var zero uintptr
	ptrSize := unsafe.Sizeof(uintptr(0))
	if riidAddr == 0 {
		_, _, _ = procRtlMoveMemory.Call(ppvAddr, uintptr(unsafe.Pointer(&zero)), ptrSize)
		return hrNoInterface
	}
	var guid winGUID
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&guid)), riidAddr, unsafe.Sizeof(guid))
	if guid == iidIUnknown || guid == iidIAgileObject || guid == iidNotificationChangedHandler {
		_, _, _ = procRtlMoveMemory.Call(ppvAddr, uintptr(unsafe.Pointer(&thisAddr)), ptrSize)
		winNotifyHandlerAddRef(thisAddr)
		return hrOK
	}
	_, _, _ = procRtlMoveMemory.Call(ppvAddr, uintptr(unsafe.Pointer(&zero)), ptrSize)
	return hrNoInterface
}

func winNotifyHandlerAddRef(thisAddr uintptr) uintptr {
	id := readHandlerID(thisAddr)
	winNotifyHandlersMu.Lock()
	defer winNotifyHandlersMu.Unlock()
	entry, ok := winNotifyHandlers[id]
	if !ok {
		return 1
	}
	entry.refCount++
	return uintptr(entry.refCount)
}

func winNotifyHandlerRelease(thisAddr uintptr) uintptr {
	id := readHandlerID(thisAddr)
	winNotifyHandlersMu.Lock()
	entry, ok := winNotifyHandlers[id]
	if !ok {
		winNotifyHandlersMu.Unlock()
		return 0
	}
	entry.refCount--
	rem := entry.refCount
	if rem <= 0 {
		delete(winNotifyHandlers, id)
	}
	winNotifyHandlersMu.Unlock()
	if rem <= 0 && thisAddr != 0 {
		if heap, _, _ := procGetProcessHeap.Call(); heap != 0 {
			_, _, _ = procHeapFree.Call(heap, 0, thisAddr)
		}
		return 0
	}
	return uintptr(rem)
}

func winNotifyHandlerInvoke(thisAddr, _senderAddr, argsAddr uintptr) uintptr {
	id := readHandlerID(thisAddr)
	winNotifyHandlersMu.Lock()
	entry := winNotifyHandlers[id]
	var cb func(desktop.WindowsNotifyChangeEvent)
	if entry != nil && !entry.closed {
		cb = entry.onChange
	}
	winNotifyHandlersMu.Unlock()
	if cb == nil {
		return hrOK
	}

	var changeKind int32
	var notifID uint32
	if argsAddr != 0 {
		// IUserNotificationChangedEventArgs::get_ChangeKind (slot 6): 0 = Added, 1 = Removed
		_ = comCallAddr(argsAddr, 6, uintptr(unsafe.Pointer(&changeKind)))
		// IUserNotificationChangedEventArgs::get_UserNotificationId (slot 7)
		_ = comCallAddr(argsAddr, 7, uintptr(unsafe.Pointer(&notifID)))
	}
	cb(desktop.WindowsNotifyChangeEvent{
		Added:          changeKind == 0,
		NotificationID: notifID,
	})
	return hrOK
}

func comCallAddr(objAddr uintptr, slot int, args ...uintptr) uintptr {
	if objAddr == 0 {
		return hrFail
	}
	var vtblAddr uintptr
	ptrSize := unsafe.Sizeof(uintptr(0))
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&vtblAddr)), objAddr, ptrSize)
	if vtblAddr == 0 {
		return hrFail
	}
	var fnAddr uintptr
	_, _, _ = procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&fnAddr)), vtblAddr+uintptr(slot)*ptrSize, ptrSize)
	if fnAddr == 0 {
		return hrFail
	}
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, objAddr)
	callArgs = append(callArgs, args...)
	ret, _, _ := syscall.SyscallN(fnAddr, callArgs...)
	return ret
}

func (p *windowsWinRTNotifyProvider) RegisterPackage(ctx context.Context) (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前可执行文件路径失败: %w", err)
	}
	if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil && resolved != "" {
		exePath = resolved
	}
	installDir := filepath.Dir(exePath)
	exeName := filepath.Base(exePath)

	sparseDir := filepath.Join(installDir, "sparse-pkg")
	sparseAssetsDir := filepath.Join(sparseDir, "assets")
	externalAssetsDir := filepath.Join(installDir, "assets")
	for _, dir := range []string{sparseAssetsDir, externalAssetsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("创建图标资源目录失败: %w", err)
		}
	}
	logoFiles := []struct {
		name string
		data []byte
	}{
		{name: "StoreLogo.png", data: winLogo50PNG},
		{name: "Square44x44Logo.png", data: winLogo44PNG},
		{name: "Square44x44Logo.targetsize-24_altform-unplated.png", data: winLogo24PNG},
		{name: "Square44x44Logo.targetsize-32_altform-unplated.png", data: winLogo32PNG},
		{name: "Square44x44Logo.targetsize-48_altform-unplated.png", data: winLogo48PNG},
		{name: "Square150x150Logo.png", data: winLogo150PNG},
		{name: "appicon.png", data: appIconPNG},
	}
	// Windows 11 的 Add-AppxPackage 在校验时读取 manifest 目录(sparse-pkg\assets)，
	// 而任务栏壳层渲染 AllowExternalContent 的 Sparse Package 时按 ExternalLocation(installDir\assets) 解析，
	// 两处同步写入同一套 unplated targetsize 图标即可彻底避免灰块占位。
	for _, dir := range []string{sparseAssetsDir, externalAssetsDir} {
		for _, lf := range logoFiles {
			if len(lf.data) == 0 {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, lf.name), lf.data, 0o644); err != nil {
				return "", fmt.Errorf("写入应用图标 %s 失败: %w", lf.name, err)
			}
		}
	}

	manifestXML := strings.ReplaceAll(embeddedSparseAppxManifest, "__ASKIFY_EXE__", exeName)
	manifestPath := filepath.Join(sparseDir, "AppxManifest.xml")
	if err := os.WriteFile(manifestPath, []byte(manifestXML), 0o644); err != nil {
		return "", fmt.Errorf("写入 AppxManifest.xml 失败: %w", err)
	}

	// PE 资源表已通过 rsrc_windows_amd64.syso 内嵌完整 RT_MANIFEST（含 msix.v1），清理旧版遗留外部旁挂文件避免缓存干扰
	_ = os.Remove(exePath + ".manifest")

	psScript := fmt.Sprintf(
		"$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; "+
			"Add-AppxPackage -Register '%s' -ExternalLocation '%s'; "+
			"(Get-AppxPackage -Name '%s' | Select-Object -First 1 -ExpandProperty PackageFullName)",
		escapePSLiteral(manifestPath),
		escapePSLiteral(installDir),
		sparsePackageName,
	)
	out, err := runHiddenPowerShell(ctx, psScript)
	if err != nil {
		return "", fmt.Errorf("注册 Sparse Package 失败: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	pkgFullName := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			pkgFullName = s
			break
		}
	}
	return pkgFullName, nil
}

func (p *windowsWinRTNotifyProvider) UnregisterPackage(ctx context.Context) error {
	psScript := fmt.Sprintf(
		"$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[System.Text.Encoding]::UTF8; "+
			"$pkg = Get-AppxPackage -Name '%s' -ErrorAction SilentlyContinue; "+
			"if ($null -ne $pkg) { Remove-AppxPackage -Package $pkg.PackageFullName }",
		sparsePackageName,
	)
	if _, err := runHiddenPowerShell(ctx, psScript); err != nil {
		return fmt.Errorf("移除 Sparse Package 失败: %w", err)
	}
	if exePath, err := os.Executable(); err == nil {
		if resolved, evalErr := filepath.EvalSymlinks(exePath); evalErr == nil && resolved != "" {
			exePath = resolved
		}
		_ = os.Remove(exePath + ".manifest")
		_ = os.RemoveAll(filepath.Join(filepath.Dir(exePath), "sparse-pkg"))
	}
	return nil
}

func runHiddenPowerShell(ctx context.Context, script string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		runCtx,
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-Command", script,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW，避免 Windows 11 Windows Terminal 忽略 SW_HIDE 闪窗
	}
	outBytes, err := cmd.CombinedOutput()
	out := strings.TrimSpace(string(outBytes))
	if err != nil {
		if out != "" {
			return out, errors.New(out)
		}
		return "", err
	}
	return out, nil
}

func escapePSLiteral(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func (p *windowsWinRTNotifyProvider) OpenSettings(target string) error {
	uri := "ms-settings:privacy-notifications"
	if strings.EqualFold(strings.TrimSpace(target), "developers") {
		uri = "ms-settings:developers"
	}
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	targetPtr, err := syscall.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(targetPtr)),
		0,
		0,
		1, // SW_SHOWNORMAL
	)
	if r <= 32 {
		return fmt.Errorf("open Windows settings (%s) failed: %v", uri, callErr)
	}
	return nil
}

// ActivateApp 尝试激活发出被接管通知的来源应用：
// 1. 优先枚举已运行的可见顶层窗口并还原/前置（适合 Chrome/Edge/微信等常驻应用，避免多开新窗口）；
// 2. 若未命中运行中窗口且提供了 AppUserModelID，则兜底通过 shell:AppsFolder\<AUMID> 唤起。
func (p *windowsWinRTNotifyProvider) ActivateApp(appID, appName string) error {
	cleanID := strings.TrimSpace(appID)
	cleanName := strings.TrimSpace(appName)
	if cleanID == "" && cleanName == "" {
		return errors.New("缺少来源应用标识")
	}
	if focusRunningAppWindow(cleanID, cleanName) {
		return nil
	}
	if cleanID != "" {
		verb, err := syscall.UTF16PtrFromString("open")
		if err != nil {
			return err
		}
		target, err := syscall.UTF16PtrFromString(`shell:AppsFolder\` + cleanID)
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
		if r > 32 {
			return nil
		}
		return fmt.Errorf("唤起应用 %s 失败: %v", cleanID, callErr)
	}
	return fmt.Errorf("未找到运行中的 %s 窗口", cleanName)
}

func candidateProcessStems(appID, appName string) []string {
	lowID := strings.ToLower(strings.TrimSpace(appID))
	lowName := strings.ToLower(strings.TrimSpace(appName))
	combined := lowID + " " + lowName
	seen := make(map[string]struct{})
	var stems []string
	add := func(s string) {
		s = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(s), ".exe"))
		if len(s) < 2 {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			stems = append(stems, s)
		}
	}

	aliasRules := []struct {
		match []string
		stems []string
	}{
		{match: []string{"chrome", "google chrome"}, stems: []string{"chrome"}},
		{match: []string{"msedge", "microsoft edge"}, stems: []string{"msedge"}},
		{match: []string{"firefox"}, stems: []string{"firefox"}},
		{match: []string{"brave"}, stems: []string{"brave"}},
		{match: []string{"wechat", "weixin", "微信"}, stems: []string{"wechat", "weixin"}},
		{match: []string{"tencent.qq", "qq"}, stems: []string{"qq"}},
		{match: []string{"slack"}, stems: []string{"slack"}},
		{match: []string{"dingtalk", "钉钉"}, stems: []string{"dingtalk"}},
		{match: []string{"feishu", "lark", "飞书"}, stems: []string{"feishu", "lark"}},
		{match: []string{"telegram"}, stems: []string{"telegram"}},
		{match: []string{"discord"}, stems: []string{"discord"}},
		{match: []string{"visual studio code", "vscode"}, stems: []string{"code"}},
		{match: []string{"orca"}, stems: []string{"orca"}},
		{match: []string{"windowsterminal", "windows terminal"}, stems: []string{"windowsterminal"}},
	}
	for _, rule := range aliasRules {
		for _, m := range rule.match {
			if strings.Contains(combined, m) {
				for _, st := range rule.stems {
					add(st)
				}
				break
			}
		}
	}
	if lowID != "" {
		base := lowID
		if idx := strings.LastIndexAny(base, `\/`); idx >= 0 {
			base = base[idx+1:]
		}
		if idx := strings.Index(base, "!"); idx > 0 {
			base = base[:idx]
		}
		if idx := strings.Index(base, "_"); idx > 0 {
			add(base[:idx])
		}
		add(base)
	}
	if lowName != "" {
		add(strings.ReplaceAll(lowName, " ", ""))
		for _, tok := range strings.Fields(lowName) {
			add(tok)
		}
	}
	return stems
}

func focusRunningAppWindow(appID, appName string) bool {
	stems := candidateProcessStems(appID, appName)
	lowName := strings.ToLower(strings.TrimSpace(appName))
	selfPID := uint32(os.Getpid())

	var bestHWND uintptr
	bestScore := 0

	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadProcessI.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 || pid == selfPID {
			return 1
		}
		titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
		if titleLen == 0 {
			return 1
		}
		exeStem := queryProcessExeStem(pid)
		score := 0
		for _, st := range stems {
			if exeStem == st {
				score = 100
				break
			}
			if exeStem != "" && (strings.Contains(exeStem, st) || (len(exeStem) >= 3 && strings.Contains(st, exeStem))) {
				if score < 70 {
					score = 70
				}
			}
		}
		if score == 0 && lowName != "" {
			title := strings.ToLower(readWindowTitle(hwnd, int(titleLen)))
			if strings.Contains(title, lowName) {
				score = 40
			}
		}
		if score > bestScore {
			bestScore = score
			bestHWND = hwnd
			if score >= 100 {
				return 0 // stop enumeration on exact match
			}
		}
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)

	if bestHWND == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(bestHWND); iconic != 0 {
		_, _, _ = procShowWindow.Call(bestHWND, 9) // SW_RESTORE
	} else {
		_, _, _ = procShowWindow.Call(bestHWND, 5) // SW_SHOW
	}
	fgHWND, _, _ := procGetForegroundWindow.Call()
	curTID, _, _ := procGetCurrentThreadId.Call()
	var fgTID uintptr
	if fgHWND != 0 {
		fgTID, _, _ = procGetWindowThreadProcessI.Call(fgHWND, 0)
	}
	attached := false
	if fgTID != 0 && fgTID != curTID {
		if ret, _, _ := procAttachThreadInput.Call(curTID, fgTID, 1); ret != 0 {
			attached = true
		}
	}
	_, _, _ = procBringWindowToTop.Call(bestHWND)
	_, _, _ = procSetForegroundWindow.Call(bestHWND)
	if attached {
		_, _, _ = procAttachThreadInput.Call(curTID, fgTID, 0)
	}
	return true
}

func queryProcessExeStem(pid uint32) string {
	const processQueryLimitedInfo = 0x1000
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer func() {
		_, _, _ = procCloseHandle.Call(hProc)
	}()
	buf := make([]uint16, 512)
	size := uint32(len(buf))
	ret, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ret == 0 || size == 0 {
		return ""
	}
	fullPath := syscall.UTF16ToString(buf[:size])
	base := strings.ToLower(filepath.Base(fullPath))
	return strings.TrimSuffix(base, ".exe")
}

func readWindowTitle(hwnd uintptr, length int) string {
	if length <= 0 || length > 512 {
		length = 256
	}
	buf := make([]uint16, length+1)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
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
