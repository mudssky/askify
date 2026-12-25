//go:build !windows

package main

func (tc *trayController) openNativeTrayMenu() {}

func (tc *trayController) stopNativeTrayMenu() {}
