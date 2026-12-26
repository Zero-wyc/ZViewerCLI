package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseEasytierHint(t *testing.T) {
	raw := json.RawMessage(`{
		"ready": true,
		"networkName": "zviewer-test",
		"networkSecret": "secret-xyz",
		"peers": ["tcp://192.168.1.2:11010"],
		"hostVirtualIP": "10.126.126.1",
		"hostPort": 3333,
		"scheme": "HTTPS"
	}`)
	hint := parseEasytierHint(raw)
	if hint == nil {
		t.Fatal("应解析出提示")
	}
	if hint.Scheme != "https" || hint.HostPort != 3333 || hint.NetworkSecret != "secret-xyz" {
		t.Fatalf("提示=%+v", hint)
	}
	if hint.AccessURL != "https://10.126.126.1:3333/" {
		t.Fatalf("AccessURL=%q", hint.AccessURL)
	}
	if len(hint.Peers) != 1 {
		t.Fatalf("Peers=%v", hint.Peers)
	}
}

func TestParseEasytierHintRejectsInvalid(t *testing.T) {
	cases := []string{
		``,
		`{"ready":false}`,
		`{"ready":true,"networkName":"n","networkSecret":"s","hostVirtualIP":"","hostPort":3333}`,
		`{"ready":true,"networkName":"n","networkSecret":"s","hostVirtualIP":"10.0.0.2","hostPort":0}`,
		`{"ready":true,"networkName":"n","networkSecret":"s","hostVirtualIP":"10.0.0.2","hostPort":3333,"scheme":"ftp"}`,
		`{"ready":true,"networkName":"","networkSecret":"s","hostVirtualIP":"10.0.0.2","hostPort":3333}`,
	}
	for _, raw := range cases {
		if hint := parseEasytierHint(json.RawMessage(raw)); hint != nil {
			t.Fatalf("输入 %q 不应解析成功: %+v", raw, hint)
		}
	}
}

func TestPublicEasytierHintHidesSecretAndFailure(t *testing.T) {
	agent := newAgent(9333, nil)
	agent.setEasytierHint(&EasytierHint{
		Ready: true, NetworkName: "n", NetworkSecret: "top-secret",
		HostVirtualIP: "10.0.0.2", HostPort: 3333, Scheme: "https",
		AccessURL: "https://10.0.0.2:3333/", UpdatedAt: 123,
	})
	public, ok := agent.publicEasytierHint().(map[string]any)
	if !ok {
		t.Fatal("公开提示应为 map")
	}
	if _, exists := public["networkSecret"]; exists {
		t.Fatal("公开提示不应包含网络密钥")
	}
	if public["accessURL"] != "https://10.0.0.2:3333/" {
		t.Fatalf("公开提示=%v", public)
	}
	agent.markEasytierJoinFailed()
	if agent.publicEasytierHint() != nil {
		t.Fatal("最近一次入网失败后应暂时抑制提示")
	}
	agent.clearEasytierJoinFailure()
	if agent.publicEasytierHint() == nil {
		t.Fatal("清除失败状态后应恢复提示")
	}
}

func TestUsingEasytier(t *testing.T) {
	agent := newAgent(9333, &LocalConfig{ServerURL: "https://127.0.0.1:19333"})
	if agent.usingEasytier() {
		t.Fatal("组网未运行时不应视为 EasyTier 连接")
	}
	agent.mesh.state = "running"
	agent.mesh.forwardPort = 19333
	if !agent.usingEasytier() {
		t.Fatal("当前地址为转发端口时应判定为使用 EasyTier")
	}
	agent.state.SetConfig(&LocalConfig{ServerURL: "https://example.trycloudflare.com"})
	if agent.usingEasytier() {
		t.Fatal("Cloudflare 地址不应判定为使用 EasyTier")
	}
}

func TestIsMeshLoopbackURL(t *testing.T) {
	if !isMeshLoopbackURL("https://127.0.0.1:19333") {
		t.Fatal("19333 应识别为转发端口")
	}
	if !isMeshLoopbackURL("http://127.0.0.1:19340/") {
		t.Fatal("19340 应识别为转发端口")
	}
	if isMeshLoopbackURL("https://127.0.0.1:3333") {
		t.Fatal("3333 是本机后端端口，不是 EasyTier 转发端口")
	}
	if isMeshLoopbackURL("https://example.trycloudflare.com") {
		t.Fatal("外部地址不应识别为转发端口")
	}
}

func TestHandleEasytierJoinWithoutHint(t *testing.T) {
	agent := newAgent(9333, &LocalConfig{ServerURL: "https://example.trycloudflare.com"})
	req := httptest.NewRequest(http.MethodPost, "/api/easytier/join", nil)
	rec := httptest.NewRecorder()
	agent.handleEasytierJoin(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码=%d，期望 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "未检测到") {
		t.Fatalf("响应=%s", rec.Body.String())
	}
}
