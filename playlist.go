package main

// Twitch HLS 清单改写。
//
// CLI 线路下浏览器只连 127.0.0.1：主清单由 useVideoSource 包成代理地址，
// 子清单、分片、密钥则由这里改写。改写前必须把相对路径按当前清单地址解析
// 成绝对地址——Twitch 主清单里子清单是绝对 URL、子清单里分片是相对路径，
// 直接包相对路径会让 hls.js 基于 127.0.0.1 拼出错误地址。

import (
	"net/url"
	"strings"
)

// rewriteTwitchPlaylist 把清单里的子资源地址改写成本机代理地址。
func (a *Agent) rewriteTwitchPlaylist(body string, base *url.URL) string {
	proxyBase := a.proxyURL() + "/proxy"
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			lines[i] = rewritePlaylistURIAttrs(line, base, proxyBase)
			continue
		}
		if abs, err := base.Parse(trimmed); err == nil {
			lines[i] = localProxyURL(proxyBase, abs.String())
		}
	}
	return strings.Join(lines, "\n")
}

// localProxyURL 把上游绝对地址包成本机代理地址。
func localProxyURL(proxyBase, target string) string {
	return proxyBase + "?ref=live&url=" + url.QueryEscape(target)
}

// rewritePlaylistURIAttrs 处理 #EXT-X-KEY / #EXT-X-MAP 这类带 URI="..." 的标签。
func rewritePlaylistURIAttrs(line string, base *url.URL, proxyBase string) string {
	const marker = `URI="`
	var out strings.Builder
	rest := line
	for {
		idx := strings.Index(rest, marker)
		if idx < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rest[:idx+len(marker)])
		rest = rest[idx+len(marker):]
		end := strings.IndexByte(rest, '"')
		if end < 0 {
			out.WriteString(rest)
			return out.String()
		}
		uri := rest[:end]
		if abs, err := base.Parse(uri); err == nil {
			out.WriteString(localProxyURL(proxyBase, abs.String()))
		} else {
			out.WriteString(uri)
		}
		out.WriteByte('"')
		rest = rest[end+1:]
	}
}
