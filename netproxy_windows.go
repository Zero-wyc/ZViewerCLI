//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// internetSettingsKey 是 IE / 系统代理所在的注册表位置。
//
// Clash、v2rayN、Shadowsocks 的「设置为系统代理」和浏览器的代理设置都读写这里。
const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// readSystemProxy 读取系统代理设置。
//
// 只读 HKCU：系统代理是每用户的设置，HKLM 那份是 IE 的旧默认值。
// 用 stdlib syscall 而不是 x/sys/windows/registry：CLI 只有三个依赖，
// 为读三个值引入一个新模块不值得。
func readSystemProxy() (enabled bool, server, override, pac string) {
	path, err := syscall.UTF16PtrFromString(internetSettingsKey)
	if err != nil {
		return false, "", "", ""
	}
	var handle syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_READ, &handle); err != nil {
		return false, "", "", ""
	}
	defer syscall.RegCloseKey(handle)

	if value, ok := regQueryDWORD(handle, "ProxyEnable"); ok {
		enabled = value != 0
	}
	server, _ = regQueryString(handle, "ProxyServer")
	override, _ = regQueryString(handle, "ProxyOverride")
	pac, _ = regQueryString(handle, "AutoConfigURL")
	return enabled, server, override, pac
}

// regQueryDWORD 读一个 REG_DWORD 值。
func regQueryDWORD(handle syscall.Handle, name string) (uint32, bool) {
	key, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	var value uint32
	var valueType uint32
	size := uint32(unsafe.Sizeof(value))
	err = syscall.RegQueryValueEx(
		handle,
		key,
		nil,
		&valueType,
		(*byte)(unsafe.Pointer(&value)),
		&size,
	)
	if err != nil || valueType != syscall.REG_DWORD {
		return 0, false
	}
	return value, true
}

// regQueryString 读一个 REG_SZ / REG_EXPAND_SZ 值。
//
// 缓冲区用固定长度而不是先查长度再读：注册表里这三个值都是短字符串，
// 2048 个 UTF-16 码元足够，少一次系统调用。
func regQueryString(handle syscall.Handle, name string) (string, bool) {
	key, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	var valueType uint32
	buf := make([]uint16, 2048)
	size := uint32(len(buf) * 2)
	err = syscall.RegQueryValueEx(
		handle,
		key,
		nil,
		&valueType,
		(*byte)(unsafe.Pointer(&buf[0])),
		&size,
	)
	if err != nil {
		return "", false
	}
	if valueType != syscall.REG_SZ && valueType != syscall.REG_EXPAND_SZ {
		return "", false
	}
	// size 是字节数，含结尾 NUL；UTF16ToString 会在 NUL 处停下
	return syscall.UTF16ToString(buf[:size/2]), true
}
