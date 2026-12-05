package main

// 出站代理解析：让 CLI 的上游请求和浏览器走同一条出口。
//
// 为什么需要这一层：Go 的 http.Transport 只有 http.DefaultTransport 才带
// ProxyFromEnvironment；CLI 为了控制连接池自己 new 了 Transport，Proxy 字段
// 为 nil 的含义是「明确不走代理」。用户开着 Clash 之类的系统代理时浏览器能
// 打开 Twitch，CLI 却直连超时——同一台机器两套结果，用户完全无从下手。
//
// 解析顺序：环境变量 > 系统代理（Windows 注册表 Internet Settings）> 直连。
// 与 backend-go/internal/netproxy 保持同一套语义，两边行为必须一致，
// 否则「服务器能解析、CLI 拉不到流」这类问题会非常难排查。

import (
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

// proxyFunc 按请求解析代理，供 http.Transport.Proxy 使用。
//
// 返回 nil 表示直连（http.Transport 的约定），不是错误。
func proxyFunc() func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if !proxyableURL(req.URL) {
			return nil, nil
		}
		// 环境变量优先，语义与 Go 默认客户端完全一致（含 NO_PROXY）。
		if u, err := http.ProxyFromEnvironment(req); err != nil {
			return nil, err
		} else if u != nil {
			return u, nil
		}
		system := loadSystemProxy()
		if system == nil {
			return nil, nil
		}
		if isLocalHost(req.URL.Hostname()) || system.bypasses(req.URL.Hostname()) {
			return nil, nil
		}
		addr, kind := system.pick(req.URL.Scheme)
		if addr == "" {
			return nil, nil
		}
		return buildProxyURL(addr, kind)
	}
}

// proxyableURL 只处理 http/https：其它 scheme 交给 transport 自己判断。
func proxyableURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Hostname() != ""
}

// isLocalHost 判断是否本机地址，本机请求永不走代理。
func isLocalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return true
	}
	if h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "[::1]" {
		return true
	}
	// 不含点的主机名是内网短名
	return !strings.Contains(h, ".")
}

// systemCacheTTL 是系统代理设置的缓存时长：30 秒足够让「用户刚开关代理」
// 在下一次请求时生效，又不用每个分片都读一次注册表。
const systemCacheTTL = 30 * time.Second

type systemSettings struct {
	// shared 是 ProxyServer 只写了一个地址（不带 scheme=）时的那一个。
	shared string
	// perScheme 是 ProxyServer 按协议分开写的形态（http=…;https=…;socks=…）。
	perScheme map[string]string
	// bypass 是 ProxyOverride 拆出来的排除列表。
	bypass []string
}

var (
	systemMu        sync.Mutex
	systemValue     *systemSettings
	systemLoaded    bool
	systemFetchedAt time.Time
)

// loadSystemProxy 返回系统代理设置（没有则 nil），带 TTL 缓存。
func loadSystemProxy() *systemSettings {
	systemMu.Lock()
	defer systemMu.Unlock()
	if systemLoaded && time.Since(systemFetchedAt) < systemCacheTTL {
		return systemValue
	}
	enabled, server, override, _ := readSystemProxy()
	systemValue = nil
	if enabled && strings.TrimSpace(server) != "" {
		systemValue = parseProxyServer(server, override)
	}
	systemLoaded = true
	systemFetchedAt = time.Now()
	return systemValue
}

// parseProxyServer 解析 WinINET 的 ProxyServer 值。
//
// 两种形态都见过：
//
//	127.0.0.1:7890
//	http=127.0.0.1:7890;https=127.0.0.1:7890;ftp=127.0.0.1:7890
func parseProxyServer(raw, override string) *systemSettings {
	settings := &systemSettings{
		perScheme: map[string]string{},
		bypass:    splitBypass(override),
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return settings
	}
	if !strings.Contains(trimmed, "=") {
		settings.shared = trimmed
		return settings
	}
	for _, entry := range strings.Split(trimmed, ";") {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		settings.perScheme[key] = value
	}
	return settings
}

// pick 选出该 scheme 用的代理地址与它的类别（http / socks…）。
//
// https 请求优先用 https 项，没有就退 http 项——Windows 上绝大多数代理工具
// 只写 http= 一行，把 https 当成「没配代理」会让所有站点都直连。
func (s *systemSettings) pick(scheme string) (string, string) {
	if s.shared != "" {
		return s.shared, ""
	}
	for _, key := range []string{scheme, "https", "http", "socks", "socks5"} {
		if value, ok := s.perScheme[key]; ok {
			return value, key
		}
	}
	return "", ""
}

// bypasses 判断主机是否命中 ProxyOverride。
func (s *systemSettings) bypasses(host string) bool {
	for _, pattern := range s.bypass {
		if matchHost(pattern, host) {
			return true
		}
	}
	return false
}

// splitBypass 拆开 ProxyOverride（分号分隔，也见过逗号）。
func splitBypass(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ';' || r == ',' })
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	return out
}

// matchHost 按 WinINET 的规则匹配排除项。
//
// `<local>` 表示「不含点的主机名」；其余支持 `*` / `?` 通配，
// 以及 `foo.com` 这种「本域 + 所有子域」的写法。
func matchHost(pattern, host string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	host = strings.ToLower(strings.TrimSpace(host))
	if pattern == "" || host == "" {
		return false
	}
	if pattern == "<local>" {
		return !strings.Contains(host, ".")
	}
	if strings.ContainsAny(pattern, "*?") {
		if ok, _ := path.Match(pattern, host); ok {
			return true
		}
	}
	trimmed := strings.TrimPrefix(pattern, "*.")
	return host == trimmed || strings.HasSuffix(host, "."+trimmed)
}

// buildProxyURL 把「host:port」或「scheme://host:port」变成 *url.URL。
func buildProxyURL(addr, kind string) (*url.URL, error) {
	if strings.Contains(addr, "://") {
		return url.Parse(addr)
	}
	scheme := "http"
	if strings.HasPrefix(kind, "socks") {
		scheme = "socks5"
	}
	return &url.URL{Scheme: scheme, Host: addr}, nil
}

// describeProxy 描述当前出站方式，用于启动日志。
func describeProxy() string {
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return "代理 " + value + "（环境变量）"
		}
	}
	system := loadSystemProxy()
	if system == nil {
		return "直连"
	}
	addr, kind := system.pick("https")
	if addr == "" {
		return "直连"
	}
	parsed, err := buildProxyURL(addr, kind)
	if err != nil {
		return "直连"
	}
	return "系统代理 " + parsed.String()
}
