package main

// Twitch 域名的 DoH 解析。
//
// CLI 代理主清单/分片时如果只用系统 DNS，一旦 *.ttvnw.net 被污染，就会
// 连到错误地址后静默超时，表现为「代理没报错但播放器一直转圈」。DoH 让
// Twitch 域名的解析不依赖本地 DNS，与 backend-go 的域前置共用同一套
// 「腾讯 DoH」口径，两边行为保持一致。
//
// 只对 Twitch 域名走 DoH：其他源站（B站 等）的 CDN 解析正常，没必要为
// 每次连接多付一次加密 DNS 往返。

import (
	"context"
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
	ip     string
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

// resolveTwitchHost 用 DoH 解析 Twitch 域名的 A 记录，带进程内缓存。
func resolveTwitchHost(ctx context.Context, host string) (string, error) {
	if v, ok := dohCache.Load(host); ok {
		if e, ok := v.(dohCacheEntry); ok && time.Now().Before(e.expire) {
			return e.ip, nil
		}
	}
	reqURL := dohEndpoint + "?name=" + url.QueryEscape(host) + "&type=A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := dohClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("DoH 解析 %s 失败: %w", host, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("DoH 响应解析失败: %w", err)
	}
	for _, a := range parsed.Answer {
		if a.Type == 1 && net.ParseIP(a.Data) != nil && strings.Count(a.Data, ".") == 3 {
			dohCache.Store(host, dohCacheEntry{ip: a.Data, expire: time.Now().Add(dohCacheTTL)})
			return a.Data, nil
		}
	}
	return "", fmt.Errorf("DoH 未解析出 %s 的 A 记录", host)
}

// twitchDoHDialContext 返回一个 DialContext：Twitch 域名走 DoH，其余走系统 DNS。
//
// 解析失败时回退系统 DNS——DoH 抖动不该让本来能用的源站整体不可用。
func twitchDoHDialContext(base *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || !isTwitchHost(host) {
			return base.DialContext(ctx, network, addr)
		}
		if ip, err := resolveTwitchHost(ctx, host); err == nil {
			return base.DialContext(ctx, network, net.JoinHostPort(ip, port))
		}
		return base.DialContext(ctx, network, addr)
	}
}
