package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// startDoHStub 启动返回固定 A 记录的 DoH 桩（JSON 口径）。
func startDoHStub(t *testing.T, ips []string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		type answer struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		}
		out := struct {
			Status int      `json:"Status"`
			Answer []answer `json:"Answer"`
		}{Status: 0}
		for _, ip := range ips {
			out.Answer = append(out.Answer, answer{Type: 1, Data: ip})
		}
		w.Header().Set("Content-Type", "application/dns-json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv
}

const testDoHHost = "cli-doh-merge-probe.cloudfront.net"

func withDoHEndpoints(t *testing.T, endpoints ...string) {
	t.Helper()
	saved := dohEndpoints
	dohEndpoints = endpoints
	t.Cleanup(func() {
		dohEndpoints = saved
		dohCache.Delete(testDoHHost)
	})
}

// TestResolveCDNAllMergesAllEndpoints 锁定多端点合并：单一端点可能整批
// 不可用，另一端点才有可用地址（doh.pub 全 RST / alidns 可用）。
func TestResolveCDNAllMergesAllEndpoints(t *testing.T) {
	pub := startDoHStub(t, []string{"18.65.59.191", "18.65.59.23"}, http.StatusOK)
	ali := startDoHStub(t, []string{"143.204.178.185", "18.65.59.191"}, http.StatusOK)
	withDoHEndpoints(t, pub.URL, ali.URL)

	ips, err := resolveCDNAll(context.Background(), testDoHHost)
	if err != nil {
		t.Fatalf("resolveCDNAll 失败: %v", err)
	}
	want := []string{"18.65.59.191", "143.204.178.185", "18.65.59.23"}
	if len(ips) != len(want) {
		t.Fatalf("ips=%v want=%v", ips, want)
	}
	for i := range want {
		if ips[i] != want[i] {
			t.Fatalf("ips=%v want=%v", ips, want)
		}
	}
}

// TestResolveCDNAllSurvivesOneEndpointFailure 单端点故障不能拖垮解析。
func TestResolveCDNAllSurvivesOneEndpointFailure(t *testing.T) {
	down := startDoHStub(t, nil, http.StatusInternalServerError)
	ali := startDoHStub(t, []string{"143.204.178.144", "143.204.178.10"}, http.StatusOK)
	withDoHEndpoints(t, down.URL, ali.URL)

	ips, err := resolveCDNAll(context.Background(), testDoHHost)
	if err != nil {
		t.Fatalf("单端点故障不应导致失败: %v", err)
	}
	if len(ips) != 2 || ips[0] != "143.204.178.144" {
		t.Fatalf("ips=%v 期望仅剩可用端点的地址", ips)
	}
}

// TestResolveCDNAllAllEndpointsEmpty 全部端点无结果时必须报错。
func TestResolveCDNAllAllEndpointsEmpty(t *testing.T) {
	a := startDoHStub(t, nil, http.StatusOK)
	b := startDoHStub(t, nil, http.StatusInternalServerError)
	withDoHEndpoints(t, a.URL, b.URL)

	if _, err := resolveCDNAll(context.Background(), testDoHHost); err == nil {
		t.Fatal("全部端点无结果时应返回错误")
	}
}
