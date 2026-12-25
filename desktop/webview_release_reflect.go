package main

import "reflect"

// invokeWebViewChromiumClose 在 Windows Wails v3.1.0 窗口销毁前安全释放底层 WebView2 COM 引用。
// 背景：Wails v3.1.0 的 WM_CLOSE 仅调用 w.chromium.ShuttingDown()（清空 Go 回调），
// 未调用 w.chromium.Close() 来 Close/Release ICoreWebView2Controller 与 ICoreWebView2Environment，
// 会导致所有窗口关闭后 6 个 msedgewebview2.exe 进程仍驻留内存。
// 通过反射按字段路径 win.impl -> chromium.Close() 调用导出方法，若未来版本结构变更则安全降级为 no-op。
func invokeWebViewChromiumClose(target any) bool {
	if target == nil {
		return false
	}
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return false
	}
	elem := v.Elem()
	if elem.Kind() != reflect.Struct {
		return false
	}
	implField := elem.FieldByName("impl")
	if !implField.IsValid() || implField.Kind() != reflect.Interface || implField.IsNil() {
		return false
	}
	implVal := implField.Elem()
	if implVal.Kind() != reflect.Pointer || implVal.IsNil() {
		return false
	}
	implStruct := implVal.Elem()
	if implStruct.Kind() != reflect.Struct {
		return false
	}
	chromiumField := implStruct.FieldByName("chromium")
	if !chromiumField.IsValid() || chromiumField.Kind() != reflect.Pointer || chromiumField.IsNil() || !chromiumField.CanAddr() {
		return false
	}
	// 通过 Addr().UnsafePointer() 重建不带只读标记的同类指针反射值，以调用 *edge.Chromium 的导出方法 Close()。
	chromiumPtr := reflect.NewAt(chromiumField.Type(), chromiumField.Addr().UnsafePointer()).Elem()
	closeMethod := chromiumPtr.MethodByName("Close")
	if !closeMethod.IsValid() {
		return false
	}
	mt := closeMethod.Type()
	if mt.NumIn() != 0 || mt.NumOut() != 0 {
		return false
	}
	closeMethod.Call(nil)
	return true
}
