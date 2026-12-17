package main

import (
	"strings"
	"testing"
)

func TestParseMeshInvite(t *testing.T) {
	text := `ZViewer EasyTier 虚拟组网
网络名称：zviewer-abcd
网络密钥：secret123456
对端地址：tcp://192.168.1.5:11010、10.0.0.8:11010
观看地址：http://10.126.126.1:3333/

入网方式：装 EasyTier 客户端，按上面的网络名称与密钥加入同一网络。`
	cfg := ParseMeshInvite(text)
	if cfg.NetworkName != "zviewer-abcd" {
		t.Fatalf("network name = %q", cfg.NetworkName)
	}
	if cfg.NetworkSecret != "secret123456" {
		t.Fatalf("secret = %q", cfg.NetworkSecret)
	}
	if cfg.HostVirtualIP != "10.126.126.1" || cfg.HostPort != 3333 {
		t.Fatalf("host = %s:%d", cfg.HostVirtualIP, cfg.HostPort)
	}
	if len(cfg.Peers) != 2 || cfg.Peers[0] != "tcp://192.168.1.5:11010" || cfg.Peers[1] != "tcp://10.0.0.8:11010" {
		t.Fatalf("peers = %#v", cfg.Peers)
	}
}

func TestParseMeshInviteEmpty(t *testing.T) {
	cfg := ParseMeshInvite("not an invite")
	if cfg.NetworkName != "" || cfg.HostVirtualIP != "" {
		t.Fatalf("unexpected parse: %#v", cfg)
	}
}

func TestBuildMeshTOML(t *testing.T) {
	cfg := MeshConfig{
		NetworkName:   "zviewer-test",
		NetworkSecret: "secret123456",
		Peers:         []string{"tcp://192.168.1.5:11010"},
		HostVirtualIP: "10.126.126.1",
		HostPort:      3333,
	}
	out := buildMeshTOML(cfg, 11011, 19333, "cli-host")
	for _, want := range []string{
		`network_name = "zviewer-test"`,
		`network_secret = "secret123456"`,
		`uri = "tcp://192.168.1.5:11010"`,
		`[[port_forward]]`,
		`proto = "tcp"`,
		`bind_addr = "127.0.0.1:19333"`,
		`dst_addr = "10.126.126.1:3333"`,
		`no_tun = true`,
		`bind_device = false`,
		`tcp://0.0.0.0:11011`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("TOML 缺少 %q:\n%s", want, out)
		}
	}
}

func TestWailsOriginAllowed(t *testing.T) {
	if !isWailsHost("wails.localhost") || !isWailsOrigin([]string{"http://wails.localhost"}) {
		t.Fatal("wails origin should be allowed")
	}
	if isWailsOrigin([]string{"http://evil.example"}) {
		t.Fatal("evil origin must be rejected")
	}
}

func TestRedactMeshLine(t *testing.T) {
	line := `network_secret = "secret123456"`
	got := redactMeshLine(line)
	if strings.Contains(got, "secret123456") || !strings.Contains(got, `***`) {
		t.Fatalf("redact failed: %s", got)
	}
}
