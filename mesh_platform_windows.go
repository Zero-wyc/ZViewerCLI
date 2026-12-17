//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// prepareMeshCmd 让 easytier-core 不弹出控制台窗口。
func prepareMeshCmd(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= 0x08000000 // CREATE_NO_WINDOW
}

// killMeshCmd 结束 easytier-core；Windows 没有进程组信号，直接 Kill。
func killMeshCmd(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
