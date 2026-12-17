//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// prepareMeshCmd 在非 Windows 平台把子进程放进独立进程组，
// 方便停止时连同子进程一起结束，并尽量隐藏子进程输出窗口（无窗口平台无影响）。
func prepareMeshCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killMeshCmd(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	// 先 SIGTERM 进程组，等待由调用方轮询后再升级为 Kill。
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	go func(pid int) {
		time.Sleep(2500 * time.Millisecond)
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}(cmd.Process.Pid)
}
