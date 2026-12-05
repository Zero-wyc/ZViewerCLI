//go:build integration

package main

// 端到端验证 CLI 的 /proxy 端点：真实拉一次 Twitch 主清单，
// 确认返回给浏览器的 m3u8 已被改写成本机代理地址。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHandleProxyRewritesTwitchPlaylist(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_ = ctx

	// 找在播频道
	login := ""
	for _, c := range []string{"ibai", "xqc", "tarik", "loltyler1", "riotgames", "shroud"} {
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

	// 取 token。身份跟产品一致用 embed，理由见 twitch_chain_integration_test.go。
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

	const port = 18080
	agent := &Agent{port: port}
	req := httptest.NewRequest(http.MethodGet, "/proxy?ref=live&url="+url.QueryEscape(usherURL), nil)
	rec := httptest.NewRecorder()
	agent.handleProxy(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", rec.Code, rec.Body.String()[:min(300, rec.Body.Len())])
	}
	body := rec.Body.String()
	wantPrefix := fmt.Sprintf("http://127.0.0.1:%d/proxy?ref=live&url=", port)
	if !strings.Contains(body, wantPrefix) {
		t.Fatalf("清单未改写成本机代理地址:\n%s", body[:min(600, len(body))])
	}
	t.Logf("改写后的主清单前 400 字节:\n%s", body[:min(400, len(body))])
	t.Logf(">>> /proxy 已把子清单地址改写成本机代理")
}
