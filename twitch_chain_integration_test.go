//go:build integration

package main

// CLI 侧 Twitch 直连链路验证：
//  1. 用 CLI 的 DoH 解析真实边缘 IP，域前置拿 PlaybackAccessToken
//  2. 用 CLI 实际使用的 proxyHTTPClient 拉主清单 → 子清单 → 分片
//
// 它覆盖的正是 CLI 线路「主清单由本机代理、其余由浏览器直连」里的本机代理段。
// 运行：go test -tags integration -run TestProxyClientTwitchChain -v

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	gqlFrontSNI  = "map.fastly.net"
	gqlAddrHost  = "h2.twitch.map.fastly.net"
	gqlClientID  = "kimne78kx3ncx6brgo4mv6wki5h1ko"
	tokenHash    = "0828119ded1c13477966434e15800ff57ddacf13ba1911c129dc2200705b0712"
	chainTimeout = 90 * time.Second
)

// gqlFront 走域前置发一次 GQL 请求，返回响应正文。
func gqlFront(t *testing.T, payload string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ips, err := resolveCDNAll(ctx, gqlAddrHost)
	if err != nil || len(ips) == 0 {
		t.Fatalf("DoH 解析 %s 失败: %v", gqlAddrHost, err)
	}
	ip := ips[0]
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(ip, "443"), &tls.Config{
		ServerName:         gqlFrontSNI,
		InsecureSkipVerify: true,
		NextProtos:         []string{"http/1.1"},
	})
	if err != nil {
		t.Fatalf("域前置 TLS 握手失败: %v", err)
	}
	defer conn.Close()
	req := fmt.Sprintf("POST /gql HTTP/1.1\r\nHost: gql.twitch.tv\r\nClient-Id: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		gqlClientID, len(payload), payload)
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatalf("写入 GQL 请求失败: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	raw, err := io.ReadAll(io.LimitReader(conn, 1<<20))
	if err != nil && len(raw) == 0 {
		t.Fatalf("读取 GQL 响应失败: %v", err)
	}
	idx := strings.Index(string(raw), "\r\n\r\n")
	if idx < 0 {
		t.Fatalf("GQL 响应格式异常: %.120s", raw)
	}
	return raw[idx+4:]
}

func TestProxyClientTwitchChain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), chainTimeout)
	defer cancel()

	// 找一个在播频道
	login := ""
	for _, c := range []string{"ibai", "xqc", "tarik", "loltyler1", "riotgames", "shroud", "summit1g"} {
		payload, _ := json.Marshal(map[string]string{
			"query": fmt.Sprintf(`query{user(login:%q){stream{id}}}`, c),
		})
		body := gqlFront(t, string(payload))
		var r struct {
			Data struct {
				User *struct {
					Stream *struct {
						ID string `json:"id"`
					} `json:"stream"`
				} `json:"user"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &r)
		if r.Data.User != nil && r.Data.User.Stream != nil {
			login = c
			break
		}
	}
	if login == "" {
		t.Skip("候选频道都没开播")
	}
	t.Logf("频道=%s", login)

	// 取 token。身份必须跟产品一致用 embed：site 身份在广告时段会被 Twitch
	// 换发一份 MEDIA-SEQUENCE 从 0 重开、只含广告占位图的清单，
	// 那种清单同样能拉通，但验证的就不是真实直播流了。
	tokenBody := gqlFront(t, fmt.Sprintf(`{"operationName":"PlaybackAccessToken","variables":{"isLive":true,"login":%q,"isVod":false,"vodID":"","playerType":"embed"},"extensions":{"persistedQuery":{"version":1,"sha256Hash":%q}}}`, login, tokenHash))
	var tr struct {
		Data struct {
			Token struct {
				Value     string `json:"value"`
				Signature string `json:"signature"`
			} `json:"streamPlaybackAccessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(tokenBody, &tr); err != nil || tr.Data.Token.Value == "" {
		t.Fatalf("取 token 失败: %.200s", tokenBody)
	}

	v := url.Values{}
	for k, val := range map[string]string{
		"allow_source": "true", "allow_audio_only": "true", "p": "1234567",
		"player": "twitchweb", "playlist_include_framerate": "true",
		"supported_codecs": "avc1", "sig": tr.Data.Token.Signature, "token": tr.Data.Token.Value,
	} {
		v.Set(k, val)
	}
	usherURL := "https://usher.ttvnw.net/api/channel/hls/" + login + ".m3u8?" + v.Encode()

	// 用 CLI 实际使用的 proxyHTTPClient 拉流（模拟 /proxy 端点）
	fetch := func(raw string, live bool) []byte {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("构造请求失败: %v", err)
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Referer", twitchReferer)
		req.Header.Set("Origin", twitchReferer)
		client := proxyHTTPClient
		if live {
			client = liveProxyClient
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("代理请求失败: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("HTTP %d: %s", resp.StatusCode, raw[:min(100, len(raw))])
		}
		return body
	}

	master := fetch(usherURL, true)
	t.Logf("主清单 %d 字节", len(master))

	var variant string
	lines := strings.Split(string(master), "\n")
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "#EXT-X-STREAM-INF") && i+1 < len(lines) {
			variant = strings.TrimSpace(lines[i+1])
			break
		}
	}
	if variant == "" {
		t.Fatal("主清单里没有变体")
	}

	media := fetch(variant, false)
	t.Logf("子清单 %d 字节", len(media))
	if strings.Contains(string(media), "twitch-stitched-ad") {
		t.Fatalf("子清单里出现了拼接广告，取流身份没生效")
	}

	var segRef string
	sc := bufio.NewScanner(strings.NewReader(string(media)))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l != "" && !strings.HasPrefix(l, "#") {
			segRef = l
			break
		}
	}
	if segRef == "" {
		t.Fatal("子清单里没有分片")
	}
	vu, _ := url.Parse(variant)
	su, err := vu.Parse(segRef)
	if err != nil {
		t.Fatalf("分片 URL 解析失败: %v", err)
	}

	data := fetch(su.String(), false)
	t.Logf("分片 %d 字节，首字节=%#x", len(data), data[0])
	if len(data) == 0 {
		t.Fatal("分片为空")
	}
	t.Logf(">>> CLI 直连链路打通（DoH 解析 + 直连）")
}
