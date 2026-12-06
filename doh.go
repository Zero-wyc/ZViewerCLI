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

// dohEndpoints 是解析媒体 CDN 域名的 DoH 端点（JSON 口径）。
//
// 必须是**多个**端点、结果全部合并：不同 DoH 提供商对同一个 CloudFront
// distribution 给出的边缘地址集不同，可用性还可能完全相反。实测 2026-12
// （nacho_dayo 往期直播，d3vd9lfkzbru3h.cloudfront.net）：
//
//	doh.pub → 18.65.59.191/.23/.112/.28    整组 RST（TLS 阶段被掐断）
//	alidns  → 143.204.178.185/.57/.144/.10 全部 200，分片 10MB 正常下载
//
// 只查一个端点时，若它给的是坏的那批，候选集里压根没有可用地址，
// 拨号重试救不回来 —— 这就是「关了代理播不了录播」的直接原因。
var dohEndpoints = []string{
	"https://doh.pub/dns-query",
	"https://dns.alidns.com/resolve",
}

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

// twitchMediaHostSuffixes 是「Twitch 媒体的宿主 CDN」后缀（仅用于选路）。
//
// 往期直播的分片在 Twitch 的 CloudFront distribution 上。单列一份比
// isTwitchCDN 更宽的判定，是因为学习表在进程刚起时是空的：按 isTwitchCDN
// 决定「要不要走 DoH」，首次请求就会退回系统 DNS —— 而系统 DNS 对这一批
// 域名给的正是整组被 RST 的地址（2026-12 实测）。
//
// 不并进 isTwitchCDN：那个函数还决定清单改写范围，放宽到整个 cloudfront.net
// 会把非 Twitch 的 HLS 源也改写成 CLI 代理。
var twitchMediaHostSuffixes = []string{"cloudfront.net"}

// isTwitchMediaHost 判断拨号时是否应当用 DoH + 多地址并发。
func isTwitchMediaHost(host string) bool {
	if isTwitchCDN(host) {
		return true
	}
	h := strings.ToLower(strings.TrimSpace(host))
	for _, suffix := range twitchMediaHostSuffixes {
		if h == suffix || strings.HasSuffix(h, "."+suffix) {
			return true
		}
	}
	return false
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

// queryDoH 向单个端点查询 host 的 A 记录。
func queryDoH(ctx context.Context, endpoint, host string) ([]string, error) {
	sep := "?"
	if strings.Contains(endpoint, "?") {
		sep = "&"
	}
	reqURL := endpoint + sep + "name=" + url.QueryEscape(host) + "&type=A"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := dohClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s 返回 %d", endpoint, resp.StatusCode)
	}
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
		return nil, fmt.Errorf("响应解析失败: %w", err)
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
	return ips, nil
}

// resolveCDNAll 用多个 DoH 端点解析主机名的全部 A 记录，带进程内缓存。
//
// 各端点并发查询、结果按端点顺序交错合并：首个候选不会总是某个提供商
// （可能是坏的那批）的首个地址；坏地址在并发拨号里被淘汰后，后面的候选
// 来自其他端点。返回列表仍可能混着不可用地址，调用方必须逐个尝试。
func resolveCDNAll(ctx context.Context, host string) ([]string, error) {
	if v, ok := dohCache.Load(host); ok {
		if e, ok := v.(dohCacheEntry); ok && time.Now().Before(e.expire) && len(e.ips) > 0 {
			return e.ips, nil
		}
	}

	endpoints := dohEndpoints
	if len(endpoints) == 0 {
		endpoints = []string{"https://doh.pub/dns-query"}
	}

	type result struct {
		idx int
		ips []string
		err error
	}
	ch := make(chan result, len(endpoints))
	for i, ep := range endpoints {
		go func(idx int, endpoint string) {
			ips, err := queryDoH(ctx, endpoint, host)
			ch <- result{idx: idx, ips: ips, err: err}
		}(i, ep)
	}

	buckets := make([][]string, len(endpoints))
	errs := make([]error, len(endpoints))
	for range endpoints {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-ch:
			if r.err != nil {
				errs[r.idx] = r.err
				continue
			}
			buckets[r.idx] = r.ips
		}
	}

	// 交错合并：pub[0], ali[0], pub[1], ali[1], …
	ips := make([]string, 0, 16)
	seen := make(map[string]bool, 16)
	for depth := 0; ; depth++ {
		added := false
		for _, bucket := range buckets {
			if depth >= len(bucket) {
				continue
			}
			ip := bucket[depth]
			added = true
			if seen[ip] {
				continue
			}
			seen[ip] = true
			ips = append(ips, ip)
		}
		if !added {
			break
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("DoH 未解析出 %s 的 A 记录（%d 个端点全部失败，首个错误: %v）", host, len(endpoints), errs[0])
	}
	dohCache.Store(host, dohCacheEntry{ips: ips, expire: time.Now().Add(dohCacheTTL)})
	return ips, nil
}

// cdnCandidates 返回 Twitch 主机的候选地址：DoH 优先，系统 DNS 兜底。
//
// DoH 必须阻塞等待且排在前面：系统 DNS 对 Twitch 的 CloudFront distribution
// 给的是整组坏地址，抢在 DoH 前面用等于直接失败。热态 DoH 走缓存 0ms，
// 冷态约 150-250ms；系统 DNS 并发在途，不阻塞主路径。
func cdnCandidates(ctx context.Context, host string) []string {
	type lookup struct{ ips []string }

	dohCh := make(chan lookup, 1)
	sysCh := make(chan lookup, 1)
	go func() {
		ips, err := resolveCDNAll(ctx, host)
		if err != nil {
			ips = nil
		}
		dohCh <- lookup{ips: ips}
	}()
	go func() {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			sysCh <- lookup{}
			return
		}
		sys := make([]string, 0, len(addrs))
		for _, a := range addrs {
			if v4 := a.IP.To4(); v4 != nil {
				sys = append(sys, v4.String())
			}
		}
		sysCh <- lookup{ips: sys}
	}()

	var dohIPs, sysIPs []string
	select {
	case l := <-dohCh:
		dohIPs = l.ips
	case <-ctx.Done():
		return nil
	case <-time.After(cdnDoHDeadline):
	}
	select {
	case l := <-sysCh:
		sysIPs = l.ips
	default:
	}

	out := make([]string, 0, len(dohIPs)+len(sysIPs))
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
	add(dohIPs)
	add(sysIPs)
	return out
}

// cdnDoHDeadline 是等待 DoH 的上限，超过就用系统 DNS 先上网。
const cdnDoHDeadline = 1200 * time.Millisecond

// cdnHedgeDelay 是并发拨号时相邻两个地址的启动间隔。
const cdnHedgeDelay = 120 * time.Millisecond

// cdnSessionCache 复用 TLS 会话票据，省掉重复握手的证书校验开销。
var cdnSessionCache = tls.NewLRUClientSessionCache(64)

// twitchCDNDialTLSContext 返回 DialTLSContext：Twitch 媒体主机用 DoH + 多地址
// 并发拨号，其余主机走系统 DNS + 标准握手。
//
// 并发而不是串行：一批 A 记录里常混着被 RST 的边缘，单个地址要 200ms~1.2s
// 才失败；串行时哪怕可用地址排在后面，也要先白等前几个。
func twitchCDNDialTLSContext(base *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		host = strings.ToLower(host)

		if !isTwitchMediaHost(host) {
			conn, err := base.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return tlsHandshake(ctx, conn, host)
		}

		ips := cdnCandidates(ctx, host)
		if len(ips) == 0 {
			return nil, fmt.Errorf("Twitch CDN %s 没有可用地址", host)
		}
		if len(ips) == 1 {
			return dialTwitchTLS(ctx, ips[0], port, host)
		}

		raceCtx, cancel := context.WithCancel(ctx)
		defer cancel()

		type dialResult struct {
			conn net.Conn
			ip   string
			err  error
		}
		results := make(chan dialResult, len(ips))
		go func() {
			for i, ip := range ips {
				if i > 0 {
					select {
					case <-raceCtx.Done():
						return
					case <-time.After(cdnHedgeDelay):
					}
				}
				go func(ip string) {
					conn, err := dialTwitchTLS(raceCtx, ip, port, host)
					results <- dialResult{conn: conn, ip: ip, err: err}
				}(ip)
			}
		}()

		var lastErr error
		for range ips {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case r := <-results:
				if r.err == nil {
					return r.conn, nil
				}
				lastErr = r.err
			}
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("Twitch CDN %s 没有可用地址", host)
		}
		return nil, lastErr
	}
}

// dialTwitchTLS 连一个地址并在其上完成 TLS 握手。
func dialTwitchTLS(ctx context.Context, ip, port, host string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
	if err != nil {
		return nil, err
	}
	conn := tls.Client(raw, &tls.Config{
		ServerName:         host,
		NextProtos:         []string{"http/1.1"},
		MinVersion:         tls.VersionTLS12,
		ClientSessionCache: cdnSessionCache,
	})
	hctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := conn.HandshakeContext(hctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return conn, nil
}

// tlsHandshake 在已建立的 TCP 连接上完成 TLS 握手（按真实主机名校验证书）。
func tlsHandshake(ctx context.Context, raw net.Conn, host string) (net.Conn, error) {
	conn := tls.Client(raw, &tls.Config{
		ServerName:         host,
		NextProtos:         []string{"http/1.1"},
		MinVersion:         tls.VersionTLS12,
		ClientSessionCache: cdnSessionCache,
	})
	hctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := conn.HandshakeContext(hctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return conn, nil
}
