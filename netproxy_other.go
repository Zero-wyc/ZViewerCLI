//go:build !windows

package main

// readSystemProxy 在非 Windows 平台返回空：Linux / macOS 的「系统代理」
// 没有统一的注册表位置，实际生效的是环境变量（http.ProxyFromEnvironment
// 已经覆盖），因此这里不需要额外实现。
func readSystemProxy() (enabled bool, server, override, pac string) {
	return false, "", "", ""
}
