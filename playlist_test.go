package main

import (
	"net/url"
	"strings"
	"testing"
)

// TestRewriteTwitchPlaylist 覆盖三类改写：主清单里的绝对子清单地址、
// 子清单里的相对分片路径、以及 #EXT-X-KEY 的 URI 属性。
func TestRewriteTwitchPlaylist(t *testing.T) {
	a := &Agent{port: 18080}
	proxyPrefix := "http://127.0.0.1:18080/proxy?ref=live&url="

	t.Run("主清单绝对地址", func(t *testing.T) {
		base, _ := url.Parse("https://usher.ttvnw.net/api/channel/hls/x.m3u8?token=abc")
		input := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=6817817,RESOLUTION=1920x1080\nhttps://aps11.playlist.ttvnw.net/v1/playlist/XYZ\n"
		out := a.rewriteTwitchPlaylist(input, base)
		want := proxyPrefix + url.QueryEscape("https://aps11.playlist.ttvnw.net/v1/playlist/XYZ")
		if !strings.Contains(out, want) {
			t.Fatalf("子清单地址未改写:\n%s", out)
		}
	})

	t.Run("子清单相对分片", func(t *testing.T) {
		base, _ := url.Parse("https://aps11.playlist.ttvnw.net/v1/playlist/XYZ")
		input := "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6.0,\nf10\n"
		out := a.rewriteTwitchPlaylist(input, base)
		want := proxyPrefix + url.QueryEscape("https://aps11.playlist.ttvnw.net/v1/playlist/f10")
		if !strings.Contains(out, want) {
			t.Fatalf("相对分片未解析成绝对地址:\n%s", out)
		}
	})

	t.Run("密钥 URI 属性", func(t *testing.T) {
		base, _ := url.Parse("https://aps11.playlist.ttvnw.net/v1/playlist/XYZ")
		input := "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"key.bin\"\n"
		out := a.rewriteTwitchPlaylist(input, base)
		want := url.QueryEscape("https://aps11.playlist.ttvnw.net/v1/playlist/key.bin")
		if !strings.Contains(out, want) {
			t.Fatalf("密钥 URI 未改写:\n%s", out)
		}
	})

	t.Run("保留标签行结构", func(t *testing.T) {
		base, _ := url.Parse("https://aps11.playlist.ttvnw.net/v1/playlist/XYZ")
		input := "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:6.0,\nf10\n"
		out := a.rewriteTwitchPlaylist(input, base)
		if !strings.Contains(out, "#EXT-X-VERSION:3") || !strings.Contains(out, "#EXTINF:6.0,") {
			t.Fatalf("标签行被破坏:\n%s", out)
		}
	})
}
