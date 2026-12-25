package main

import "testing"

type fakeWindowImpl interface {
	dummy()
}

type fakeChromium struct {
	closed int
}

func (f *fakeChromium) Close() {
	f.closed++
}

type fakeBadChromium struct{}

func (*fakeBadChromium) Close(int) {}

type fakeWindowsImpl struct {
	chromium *fakeChromium
}

func (*fakeWindowsImpl) dummy() {}

type fakeBadWindowsImpl struct {
	chromium *fakeBadChromium
}

func (*fakeBadWindowsImpl) dummy() {}

type fakeWebviewWindow struct {
	impl fakeWindowImpl
}

func TestInvokeWebViewChromiumClose(t *testing.T) {
	t.Parallel()

	ch := &fakeChromium{}
	win := &fakeWebviewWindow{impl: &fakeWindowsImpl{chromium: ch}}
	if !invokeWebViewChromiumClose(win) {
		t.Fatalf("expected invokeWebViewChromiumClose to invoke exported Close()")
	}
	if ch.closed != 1 {
		t.Fatalf("expected Close() called once, got %d", ch.closed)
	}

	// nil / 缺字段 / 错误签名均应安全返回 false，绝不 panic
	if invokeWebViewChromiumClose(nil) {
		t.Fatalf("expected false for nil target")
	}
	if invokeWebViewChromiumClose(&fakeWebviewWindow{}) {
		t.Fatalf("expected false for nil impl")
	}
	if invokeWebViewChromiumClose(&fakeWebviewWindow{impl: &fakeWindowsImpl{}}) {
		t.Fatalf("expected false for nil chromium")
	}
	if invokeWebViewChromiumClose(&fakeWebviewWindow{impl: &fakeBadWindowsImpl{chromium: &fakeBadChromium{}}}) {
		t.Fatalf("expected false for mismatched Close signature")
	}
}
