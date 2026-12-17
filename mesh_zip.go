package main

import (
	"archive/zip"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var randReader io.Reader = rand.Reader

// extractMeshZipFiles 只解出白名单文件（按 basename 匹配），避免把官方包里的
// easytier-web / easytier-gui 等无关程序落盘。
func extractMeshZipFiles(archive, dir string, names []string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return errors.New("组件包不是有效的 ZIP")
	}
	defer reader.Close()
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[strings.ToLower(name)] = true
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("无法创建组件目录：%w", err)
	}
	found := 0
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(entry.Name)
		if !wanted[strings.ToLower(base)] {
			continue
		}
		if err := extractMeshZipEntry(entry, filepath.Join(dir, base)); err != nil {
			return err
		}
		found++
	}
	if found != len(names) {
		return fmt.Errorf("组件包内容不完整（%d/%d 个文件）", found, len(names))
	}
	return nil
}

func extractMeshZipEntry(entry *zip.File, target string) error {
	source, err := entry.Open()
	if err != nil {
		return fmt.Errorf("无法读取组件包：%w", err)
	}
	defer source.Close()
	temp, err := os.CreateTemp(filepath.Dir(target), ".extract-*")
	if err != nil {
		return fmt.Errorf("无法写入组件目录：%w", err)
	}
	tempPath := temp.Name()
	written, copyErr := io.Copy(temp, io.LimitReader(source, meshComponentMax))
	closeErr := temp.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tempPath)
		if copyErr != nil {
			return fmt.Errorf("解压组件失败：%w", copyErr)
		}
		return fmt.Errorf("写入组件失败：%w", closeErr)
	}
	if written == 0 {
		_ = os.Remove(tempPath)
		return errors.New("组件包内文件为空")
	}
	mode := os.FileMode(0o644)
	if runtime.GOOS != "windows" && (strings.HasSuffix(strings.ToLower(target), "easytier-core") ||
		strings.HasSuffix(strings.ToLower(target), "easytier-cli")) {
		mode = 0o755
	}
	_ = os.Chmod(tempPath, mode)
	if err := os.Rename(tempPath, target); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("无法安装组件文件（可能仍被占用）：%w", err)
	}
	return nil
}
