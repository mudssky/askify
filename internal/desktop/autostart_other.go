//go:build !windows && !darwin

package desktop

import "errors"

type unsupportedAutoStartBackend struct{}

func defaultAutoStartBackend() autoStartBackend {
	return unsupportedAutoStartBackend{}
}

func (unsupportedAutoStartBackend) Supported() bool {
	return false
}

func (unsupportedAutoStartBackend) Status(_ string) AutoStartStatus {
	return AutoStartStatus{Supported: false}
}

func (unsupportedAutoStartBackend) SetEnabled(_ string, _ bool) error {
	return errors.New("当前平台暂不支持开机自启动设置")
}
