package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	version   = "0.2.2"
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

func init() {
	log.SetFlags(0)
}

func main() {
	var (
		port      int
		serverURL string
		user      string
		cookie    string
		insecure  bool
		setupMode bool
		noOpen    bool
		showHelp  bool
	)

	flag.IntVar(&port, "port", 9333, "本地 HTTP 服务端口")
	flag.StringVar(&serverURL, "server", "", "ZViewer 后端地址")
	flag.StringVar(&user, "user", "", "注册归属用户名（网页端经 ?user= 传入）")
	flag.StringVar(&cookie, "cookie", "", "B站 Cookie")
	flag.BoolVar(&insecure, "insecure", false, "信任自签名/无效 TLS 证书（跳过证书校验，也可用环境变量 ZVIEWER_CLI_INSECURE=1）")
	flag.BoolVar(&setupMode, "setup", true, "启动本地配置页面")
	flag.BoolVar(&noOpen, "no-open", true, "不自动打开浏览器")
	flag.BoolVar(&showHelp, "help", false, "显示帮助")
	flag.Parse()

	// 旗标优先，其次环境变量 ZVIEWER_CLI_INSECURE=1
	SetAllowInsecureTLS(insecure || os.Getenv("ZVIEWER_CLI_INSECURE") == "1")

	if showHelp {
		printHelp()
		os.Exit(0)
	}

	logf("ZViewer CLI v%s", version)

	persisted, err := loadConfig()
	if err != nil {
		logf("加载本地配置失败: %v", err)
	}

	cfg := &LocalConfig{ResolveSource: resolveSourceHost}
	if persisted != nil {
		cfg.Cookie = persisted.Cookie
		cfg.ResolveSource = normalizeResolveSource(persisted.ResolveSource)
		// 恢复持久化的连接信息：旗标仍然优先（显式传入覆盖磁盘配置）。
		if persisted.ServerURL != "" {
			cfg.ServerURL = persisted.ServerURL
		}
		if persisted.User != "" {
			cfg.User = persisted.User
		}
	}

	if serverURL != "" {
		cfg.ServerURL = strings.TrimSpace(serverURL)
	}
	if user != "" {
		cfg.User = strings.TrimSpace(user)
	}
	if cookie != "" {
		cfg.Cookie = strings.TrimSpace(cookie)
	}

	agent := newAgent(port, cfg)

	srv, err := agent.startHTTPServer()
	if err != nil {
		logf("启动 HTTP 服务失败: %v", err)
		os.Exit(1)
	}
	defer srv.Close()

	proxyURL := agent.proxyURL()
	logf("本地代理已启动: %s", proxyURL)
	// 出站方式必须打出来：用户反馈「网页能打开、播放器拉不到流」时，
	// 第一件事就是确认 CLI 有没有跟随系统代理（见 netproxy.go）。
	logf("出站方式: %s", describeProxy())

	if setupMode {
		u := fmt.Sprintf("http://127.0.0.1:%d", port)
		if cfg.ServerURL != "" {
			u += "?server=" + urlEncode(cfg.ServerURL)
		}
		if cfg.User != "" {
			sep := "?"
			if strings.Contains(u, "?") {
				sep = "&"
			}
			u += sep + "user=" + urlEncode(cfg.User)
		}
		if !noOpen {
			go openBrowser(u)
		}
	}

	// 自动连接条件：配置了后端地址，且「本地 Cookie 模式已登录」或「房主直链模式」。
	// 房主直链（默认）不需要本机 Cookie——解析由服务端房主身份完成，CLI 只负责
	// 转发。此前这里额外要求 Cookie 非空，导致房主直链模式下每次启动都不注册，
	// 用户必须手动打开配置页点一次「连接」才能被网页端看到，表现为「房主直链
	// 不可用」。
	if cfg.ServerURL != "" && (cfg.Cookie != "" || normalizeResolveSource(cfg.ResolveSource) == resolveSourceHost) {
		go func() {
			time.Sleep(500 * time.Millisecond)
			if err := agent.doConnect(); err != nil {
				logf("自动连接失败: %v", err)
			}
		}()
	}

	select {}
}

func printHelp() {
	fmt.Println(`ZViewer CLI - 本地高画质代理客户端

CLI 全局注册到服务器（不绑定房间）：只需填写后端地址 + B站 Cookie，
一个 CLI 实例对服务器上所有房间可用；网页端任意房间开启
「CLI 高画质代理」即自动使用。

用法:
  zviewer-cli [选项]

选项:`)
	flag.PrintDefaults()
	fmt.Println(`
示例:
  zviewer-cli                          # 启动命令行（不自动打开浏览器）
  zviewer-cli --no-open=false          # 启动时自动打开浏览器
  zviewer-cli --server http://localhost:3333 --cookie "..."
  zviewer-cli --server https://example.com --insecure   # 自签名证书服务器`)
}

func urlEncode(s string) string {
	return strings.ReplaceAll(s, "&", "%26")
}

func openBrowser(u string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "windows":
		cmd = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", u}
	case "darwin":
		cmd = "open"
		args = []string{u}
	default:
		cmd = "xdg-open"
		args = []string{u}
	}
	if err := exec.Command(cmd, args...).Start(); err != nil {
		logf("打开浏览器失败: %v", err)
	}
}

func nowISO() string {
	return time.Now().Format(time.RFC3339)
}

func logf(format string, args ...any) {
	fmt.Printf("[ZViewer CLI] "+format+"\n", args...)
}
