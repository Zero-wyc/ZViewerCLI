package main

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

// TestResolveCDNAll 验证 DoH 对 Twitch CDN 域名的多地址解析。
//
// 只测 CDN 域名：gql.twitch.tv 的公共 DoH 结果可能被污染，CLI 也不做 GQL，
// 拿它做断言只会制造假失败。
func TestResolveCDNAll(t *testing.T) {
	if testing.Short() {
		t.Skip("需要真实网络")
	}
	for _, host := range []string{"usher.ttvnw.net", "h2.twitch.map.fastly.net"} {
		ips, err := resolveCDNAll(context.Background(), host)
		t.Logf("%-26s -> ips=%v err=%v", host, ips, err)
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

// TestRememberTwitchCDN 验证往期直播的分片主机能被清单学习认出。
//
// d2nvs31859zcd8.cloudfront.net 这类 Twitch 的 CloudFront distribution 既不在
// twitch.tv 后缀里也无规律，只能靠清单里出现的绝对地址学习。
func TestRememberTwitchCDN(t *testing.T) {
	const host = "d2nvs31859zcd8.cloudfront.net"
	if isTwitchCDN(host) {
		t.Fatal("学习前不该命中")
	}
	rememberTwitchCDN(host)
	if !isTwitchCDN(host) {
		t.Fatal("登记后应命中")
	}
	if !isTwitchCDN("usher.ttvnw.net") {
		t.Fatal("自有域名应恒定命中")
	}
	if isTwitchCDN("d1m7jfoe9zdc1j.cloudfront.net") {
		t.Fatal("未登记的其他 distribution 不该命中")
	}
}

// TestRememberPlaylistCDNHosts 验证从清单里抽取并登记子清单/分片主机。
func TestRememberPlaylistCDNHosts(t *testing.T) {
	base, err := url.Parse("https://usher.ttvnw.net/vod/123.m3u8?x=1")
	if err != nil {
		t.Fatal(err)
	}
	body := "#EXTM3U\n" +
		"https://dqrpb9wgowsf5.cloudfront.net/a/720p30/index-dvr.m3u8\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"https://vod-secure.twitch.tv/key.bin\"\n"
	rememberPlaylistCDNHosts(body, base)

	if !isTwitchCDN("dqrpb9wgowsf5.cloudfront.net") {
		t.Fatal("裸 URI 行里的主机应被登记")
	}
	if !isTwitchCDN("vod-secure.twitch.tv") {
		t.Fatal("URI 属性里的主机应被登记（自有域名本就命中）")
	}
}
