package main

// Twitch 媒体 CDN 的解析与拨号。
//
// 分两段问题，实测 2026-12：
//
//  1. 解析：系统 DNS 对 *.ttvnw.net / Twitch 的 CloudFront distribution 会给出
//     一整组不可用地址，而 DoH 给出的那组里有可用的。只用系统 DNS 就是
//     「代理没报错，播放器一直转圈」。
//  2. 连接：往期直播的分片落在 Twitch 的 CloudFront distribution 上，部分边缘
//     IP 的 TCP 能通、TLS 阶段被 RST。多 IP 重试如果停在 TCP 层就救不回来，
//     必须在 TLS 握手失败后换下一个地址。
//
// 所以这里提供的是「DialTLSContext」而不是 DialContext：自己完成握手，
// 握手成功才把连接交出去。非 Twitch 域名走原来的系统 DNS + 标准握手，
// 行为与 transport 默认一致（HTTP/1.1，证书按真实主机名校验）。
//
// 往期直播的子清单/分片主机名（d2nvs31859zcd8.cloudfront.net 这类）不在
// twitch.tv 后缀里也无规律，靠清单学习：见 rememberTwitchCDN。

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const dohEndpoint = "https://doh.pub/dns-query"

const dohCacheTTL = 5 * time.Minute

type dohCacheEntry struct {
	ips    []string
	expire time.Time
}

var (
	dohCache  sync.Map
	dohClient = &http.Client{
		Timeout: 6 * time.Second,
		// DoH 必须直连：系统代理本身未必能通 doh.pub
		Transport: &http.Transport{Proxy: nil},
	}
)

// learnedCDNHosts 记录从 Twitch 清单里学到的媒体主机（往期直播的 CloudFront
// distribution 就靠它识别）。
var learnedCDNHosts sync.Map

// learnedCDNHostLimit 防止异常清单把内存撑大，真实分布只有个位数。
const learnedCDNHostLimit = 256

var learnedCDNHostCount int

// rememberTwitchCDN 登记一个出现在 Twitch 清单里的主机。
func rememberTwitchCDN(host string) {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || net.ParseIP(h) != nil || isTwitchCDN(h) {
		return
	}
	if _, dup := learnedCDNHosts.Load(h); dup {
		return
	}
	if learnedCDNHostCount >= learnedCDNHostLimit {
		return
	}
	learnedCDNHosts.Store(h, struct{}{})
	learnedCDNHostCount++
}

// isTwitchCDN 判断是否 Twitch 媒体主机：自有后缀，或从清单里学到的。
func isTwitchCDN(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if isTwitchHost(h) {
		return true
	}
	_, ok := learnedCDNHosts.Load(h)
	return ok
}

// rememberPlaylistCDNHosts 把清单里的绝对 URL 主机登记为 Twitch 媒体主机。
//
// 往期直播的主清单在 usher.ttvnw.net，而子清单在别的 distribution 上；
// 改写清单时顺手登记，后续子清单与分片请求就能命中 DoH 路径。
func rememberPlaylistCDNHosts(body string, base *url.URL) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" {
			continue
		}
		for _, raw := range playlistURLs(line) {
			ref := base
			if ref == nil {
				ref = &url.URL{}
			}
			if abs, err := ref.Parse(raw); err == nil && abs.Host != "" {
				rememberTwitchCDN(abs.Hostname())
			}
		}
	}
}

// playlistURLs 取一条清单行里可能的 URL：裸 URI 行与 URI="…" 属性。
func playlistURLs(line string) []string {
	if !strings.HasPrefix(line, "#") {
		return []string{line}
	}
	var out []string
	rest := line
	for {
		idx := strings.Index(rest, `URI="`)
		if idx < 0 {
			return out
		}
		rest = rest[idx+len(`URI="`):]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			return out
		}
		out = append(out, rest[:end])
		rest = rest[end:]
	}
}

// resolveCDNAll 用 DoH 解析主机名的全部 A 记录，带进程内缓存。
//
// 返回的列表里可能混着不可用地址（同一批 A 记录里不同边缘策略不一致），
// 调用方必须逐个尝试。
func resolveCDNAll(ctx context.Context, host string) ([]string, error) {
	if v, ok := dohCache.Load(host); ok {
		if e, ok := v.(dohCacheEntry); ok && time.Now().Before(e.expire) && len(e.ips) > 0 {
			return e.ips, nil
		}
	}
	reqURL := dohEndpoint + "?name=" + url.QueryEscape(host) + "&type=A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := dohClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DoH 解析 %s 失败: %w", host, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("DoH 响应解析失败: %w", err)
	}
	ips := make([]string, 0, len(parsed.Answer))
	seen := make(map[string]bool, len(parsed.Answer))
	for _, a := range parsed.Answer {
		if a.Type != 1 || net.ParseIP(a.Data) == nil || strings.Count(a.Data, ".") != 3 {
			continue
		}
		if seen[a.Data] {
			continue
		}
		seen[a.Data] = true
		ips = append(ips, a.Data)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("DoH 未解析出 %s 的 A 记录", host)
	}
	dohCache.Store(host, dohCacheEntry{ips: ips, expire: time.Now().Add(dohCacheTTL)})
	return ips, nil
}

// cdnCandidates 返回 Twitch 主机的候选地址：DoH 优先，系统 DNS 兜底。
func cdnCandidates(ctx context.Context, host string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(ips []string) {
		for _, ip := range ips {
			if ip == "" || seen[ip] {
				continue
			}
			seen[ip] = true
			out = append(out, ip)
		}
	}
	if ips, err := resolveCDNAll(ctx, host); err == nil {
		add(ips)
	}
	if addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host); err == nil {
		sys := make([]string, 0, len(addrs))
		for _, a := range addrs {
			if v4 := a.IP.To4(); v4 != nil {
				sys = append(sys, v4.String())
			}
		}
		add(sys)
	}
	return out
}

// twitchCDNDialTLSContext 返回 DialTLSContext：Twitch 媒体主机用 DoH + 多地址
// TLS 重试，其余主机走系统 DNS + 标准握手。
func twitchCDNDialTLSContext(base *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		host = strings.ToLower(host)

		if !isTwitchCDN(host) {
			conn, err := base.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return tlsHandshake(ctx, conn, host)
		}

		var lastErr error
		for _, ip := range cdnCandidates(ctx, host) {
			raw, err := base.DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
			if err != nil {
				lastErr = err
				continue
			}
			conn, err := tlsHandshake(ctx, raw, host)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("Twitch CDN %s 没有可用地址", host)
		}
		return nil, lastErr
	}
}

// tlsHandshake 在已建立的 TCP 连接上完成 TLS 握手（按真实主机名校验证书）。
func tlsHandshake(ctx context.Context, raw net.Conn, host string) (net.Conn, error) {
	conn := tls.Client(raw, &tls.Config{
		ServerName: host,
		NextProtos: []string{"http/1.1"},
		MinVersion: tls.VersionTLS12,
	})
	hctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := conn.HandshakeContext(hctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return conn, nil
}
