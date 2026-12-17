//go:build !windows

package main

import "net/http"

// runWindowsGUI 在非 Windows 平台不会启用图形窗口，保持本地网页模式。
func runWindowsGUI(agent *Agent, handler http.Handler) bool {
	return false
}
