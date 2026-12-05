package main

import (
	"context"
	"net/http"
	"testing"
)

// TestResolveTwitchHost 验证 DoH 对 Twitch CDN 域名的解析。
//
// 只测 CDN 域名：gql.twitch.tv 的公共 DoH 结果可能被污染，CLI 也不做 GQL，
// 拿它做断言只会制造假失败。
func TestResolveTwitchHost(t *testing.T) {
	if testing.Short() {
		t.Skip("需要真实网络")
	}
	for _, host := range []string{"usher.ttvnw.net", "h2.twitch.map.fastly.net"} {
		ip, err := resolveTwitchHost(context.Background(), host)
		t.Logf("%-26s -> ip=%q err=%v", host, ip, err)
		if err != nil {
			t.Errorf("%s 解析失败: %v", host, err)
		}
	}
}

// TestProxyClientTwitchConnect 验证 CLI 的代理客户端经 DoH 能连上 Twitch CDN。
//
// usher 根路径返回 403 属正常（没有 token），能拿到状态码就说明
// DoH 解析 + TCP + TLS 全部走通。
func TestProxyClientTwitchConnect(t *testing.T) {
	if testing.Short() {
		t.Skip("需要真实网络")
	}
	req, err := http.NewRequest(http.MethodGet, "https://usher.ttvnw.net/", nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", twitchReferer)
	req.Header.Set("Origin", twitchReferer)
	resp, err := proxyHTTPClient.Do(req)
	if err != nil {
		t.Fatalf("代理客户端连接失败: %v", err)
	}
	defer resp.Body.Close()
	t.Logf("usher 根路径 -> HTTP %d（403 属正常，无 token）", resp.StatusCode)
}
