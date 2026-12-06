//go:build integration

package main

// 往期直播（录播）在「本机没有任何代理」时的全链路验证。
//
// 现场：系统 DNS 给 Twitch 的 CloudFront distribution 返回的地址整段不可用，
// 而 DoH 给出的那组里有可用的；部分边缘 IP 还会在 TLS 阶段被 RST。
// 这条测试刻意使用 Proxy:nil + twitchCDNDialTLSContext，等价于关掉 Clash，
// 验证 主清单 → 子清单（CloudFront）→ 分片 三段全通。
//
// 运行：go test -tags integration -run TestTwitchVODNoProxyChain -v

import (
	"context"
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

const vodTokenQuery = `query VideoAccessToken($vodID: ID!, $playerType: String!) {
  videoPlaybackAccessToken(id: $vodID, params: {platform: "web", playerBackend: "mediaplayer", playerType: $playerType}) {
    value
    signature
  }
}`

func TestTwitchVODNoProxyChain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	// 取一条公开录播
	body := gqlFront(t, `{"operationName":"Videos","variables":{},"query":"query Videos { user(login: \"riotgames\") { videos(first: 1, type: ARCHIVE) { edges { node { id lengthSeconds } } } } }"}`)
	var list struct {
		Data struct {
			User *struct {
				Videos struct {
					Edges []struct {
						Node struct {
							ID            string `json:"id"`
							LengthSeconds int    `json:"lengthSeconds"`
						} `json:"node"`
					} `json:"edges"`
				} `json:"videos"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("解析录播列表失败: %.200s", body)
	}
	if list.Data.User == nil || len(list.Data.User.Videos.Edges) == 0 {
		t.Skipf("频道没有可用录播: %.200s", body)
	}
	vodID := list.Data.User.Videos.Edges[0].Node.ID
	t.Logf("VOD=%s 时长=%ds", vodID, list.Data.User.Videos.Edges[0].Node.LengthSeconds)

	// 取录播 token（显式查询，与 backend 一致用 embed 身份）
	queryJSON, _ := json.Marshal(vodTokenQuery)
	payload := fmt.Sprintf(`{"operationName":"VideoAccessToken","variables":{"vodID":%q,"playerType":"embed"},"query":%s}`,
		vodID, queryJSON)
	tokenBody := gqlFront(t, payload)
	var tr struct {
		Data struct {
			Token struct {
				Value     string `json:"value"`
				Signature string `json:"signature"`
			} `json:"videoPlaybackAccessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(tokenBody, &tr); err != nil || tr.Data.Token.Value == "" {
		t.Fatalf("取录播 token 失败: %.300s", tokenBody)
	}

	q := url.Values{}
	q.Set("allow_source", "true")
	q.Set("player", "twitchweb")
	q.Set("playlist_include_framerate", "true")
	q.Set("supported_codecs", "avc1")
	q.Set("sig", tr.Data.Token.Signature)
	q.Set("token", tr.Data.Token.Value)
	q.Set("p", "1234567")
	usherURL := "https://usher.ttvnw.net/vod/" + vodID + ".m3u8?" + q.Encode()

	// 关键：整条链路不挂任何代理
	direct := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
			DialTLSContext: twitchCDNDialTLSContext(
				&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second},
			),
		},
	}
	fetch := func(raw, what string, base *url.URL) string {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("%s 构造请求失败: %v", what, err)
		}
		req.Header.Set("User-Agent", userAgent)
		resp, err := direct.Do(req)
		if err != nil {
			t.Fatalf("%s 直连失败: %v", what, err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s HTTP %d", what, resp.StatusCode)
		}
		t.Logf("%s OK %d 字节", what, len(data))
		if base != nil {
			// 模拟 /proxy 的清单改写：登记清单里出现的媒体主机
			rememberPlaylistCDNHosts(string(data), base)
		}
		return string(data)
	}

	masterURL, _ := url.Parse(usherURL)
	master := fetch(usherURL, "主清单", masterURL)

	var variant string
	for _, line := range strings.Split(master, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			variant = line
			break
		}
	}
	if variant == "" {
		t.Fatal("主清单里没有变体")
	}
	t.Logf("子清单主机: %s", mustHost(variant))

	variantURL, _ := url.Parse(variant)
	sub := fetch(variant, "子清单", variantURL)

	for _, line := range strings.Split(sub, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		seg, err := variantURL.Parse(line)
		if err != nil {
			t.Fatalf("分片 URL 解析失败: %v", err)
		}
		fetch(seg.String(), "分片", nil)
		t.Logf(">>> 无代理条件下往期直播链路打通")
		return
	}
	t.Fatal("子清单里没有分片")
}

func mustHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Hostname()
}
