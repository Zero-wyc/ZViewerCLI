//go:build windows

package main

// Windows 图形窗口：Wails 加载与本地 HTTP 服务同一个处理器（同源），
// 关闭窗口时隐藏到系统托盘，托盘可恢复窗口或真正退出。

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"

	"fyne.io/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed assets/icon.ico
var appIcon []byte

func runWindowsGUI(agent *Agent, handler http.Handler) bool {
	var (
		ctxMu    sync.RWMutex
		appCtx   context.Context
		quitting atomic.Bool
	)
	setCtx := func(ctx context.Context) {
		ctxMu.Lock()
		appCtx = ctx
		ctxMu.Unlock()
	}
	getCtx := func() context.Context {
		ctxMu.RLock()
		defer ctxMu.RUnlock()
		return appCtx
	}
	showWindow := func() {
		if ctx := getCtx(); ctx != nil {
			wailsruntime.WindowShow(ctx)
			wailsruntime.WindowUnminimise(ctx)
		}
	}

	go systray.Run(func() {
		systray.SetIcon(appIcon)
		systray.SetTitle("ZViewer CLI")
		systray.SetTooltip("ZViewer CLI - 本地高画质代理")
		systray.SetOnTapped(showWindow)
		showItem := systray.AddMenuItem("显示主界面", "恢复 ZViewer CLI 窗口")
		systray.AddSeparator()
		quitItem := systray.AddMenuItem("退出", "退出 ZViewer CLI 并停止组网")
		go func() {
			for {
				select {
				case <-showItem.ClickedCh:
					showWindow()
				case <-quitItem.ClickedCh:
					quitting.Store(true)
					if ctx := getCtx(); ctx != nil {
						wailsruntime.Quit(ctx)
					} else {
						agent.mesh.Cleanup()
						systray.Quit()
					}
					return
				}
			}
		}()
	}, func() {})

	// 只有 Wails 窗口真正承载页面时才标记 GUI 模式：EasyTier 一键直连弹窗只在这里显示
	agent.setGUIMode(true)
	err := wails.Run(&options.App{
		Title:     "ZViewer CLI",
		Width:     460,
		Height:    360,
		MinWidth:  380,
		MinHeight: 280,
		MaxWidth:  720,
		MaxHeight: 1000,
		AssetServer: &assetserver.Options{
			Handler: handler,
		},
		BackgroundColour: &options.RGBA{R: 243, G: 243, B: 243, A: 1},
		OnStartup: func(ctx context.Context) {
			setCtx(ctx)
		},
		OnBeforeClose: func(ctx context.Context) bool {
			if quitting.Load() {
				return false
			}
			// 关闭按钮只隐藏窗口，程序留在托盘继续提供本地代理。
			wailsruntime.WindowHide(ctx)
			return true
		},
		OnShutdown: func(ctx context.Context) {
			quitting.Store(true)
			agent.mesh.Cleanup()
			systray.Quit()
		},
	})
	if err != nil {
		agent.setGUIMode(false)
		// 窗口起不来（例如系统缺少 WebView2）：退回浏览器模式，不让本地代理失效。
		logf("图形窗口启动失败，已退回浏览器模式: %v", err)
		systray.Quit()
		go openBrowser(fmt.Sprintf("http://127.0.0.1:%d", agent.port))
		return false
	}
	return true
}
