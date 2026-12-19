package main

// EasyTier 宾客端组网：让 CLI 用户免管理员加入房主的虚拟网络，
// 通过本机端口转发访问宿主上的 ZViewer，从而不需要手动安装 EasyTier。
//
// 关键约束：
//   - no_tun = true 且 bind_device = false（免管理员、不创建虚拟网卡）；
//   - 端口转发规则 [[port_forward]]：127.0.0.1:<本地端口> -> <宿主虚拟 IP>:<宿主端口>；
//   - 组件首次使用时按需下载，固定 2.6.4 版本并校验 SHA-256；
//   - 网络密钥只写 0600 配置文件与 TOML，日志与状态接口不回显明文密钥。

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	meshVersion       = "2.6.4"
	meshComponentMax  = 120 << 20
	meshReadyTimeout  = 15 * time.Second
	meshOutputLimit   = 30
	meshDefaultListen = 11010
	meshDefaultHostPt = 3333
	meshWaitingMsg    = "已加入网络，等待分配虚拟 IP / 发现对端"
)

// MeshConfig 是 CLI 宾客端入网参数。
type MeshConfig struct {
	NetworkName   string   `json:"networkName"`
	NetworkSecret string   `json:"networkSecret,omitempty"`
	Peers         []string `json:"peers"`
	// HostVirtualIP / HostPort 是宿主在虚拟网里的地址，端口转发目标。
	HostVirtualIP string `json:"hostVirtualIP"`
	HostPort      int    `json:"hostPort"`
	// ForwardPort 是本机监听端口；0 表示自动选择。
	ForwardPort int `json:"forwardPort"`
	// Scheme 是宿主观看地址的协议，默认 http。
	Scheme     string `json:"scheme,omitempty"`
	ListenPort int    `json:"listenPort,omitempty"`
	InstanceID string `json:"instanceId,omitempty"`
	Enabled    bool   `json:"enabled,omitempty"`
}

type MeshPeerInfo struct {
	Hostname string `json:"hostname"`
	IPv4     string `json:"ipv4"`
	Cost     string `json:"cost"`
	Latency  string `json:"latency"`
	Self     bool   `json:"self"`
	Direct   bool   `json:"direct"`
}

type MeshStatus struct {
	State       string         `json:"state"`
	Available   bool           `json:"available"`
	Downloading bool           `json:"downloading"`
	Progress    int            `json:"progress"`
	Version     string         `json:"version"`
	VirtualIP   string         `json:"virtualIp"`
	Hostname    string         `json:"hostname"`
	Peers       []MeshPeerInfo `json:"peers"`
	ForwardPort int            `json:"forwardPort"`
	Target      string         `json:"target"`
	Message     string         `json:"message"`
	Config      *MeshConfig    `json:"config,omitempty"`
}

type meshComponentSpec struct {
	File     string
	SHA256   string
	Size     int64
	Official string
	GitCode  string
	Files    []string
}

// meshSpecForPlatform 返回当前平台的 EasyTier 组件规格。
// Windows 优先走产物仓库 components 分支（覆盖国内网络），其余平台走官方 GitHub。
func meshSpecForPlatform() (meshComponentSpec, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return meshComponentSpec{
			File:     "easytier-windows-x86_64-v2.6.4.zip",
			SHA256:   "27af91e270e554709b048bd32327fefd2dfce5062ae1e8701af7550c6f525f84",
			Size:     32657720,
			Official: "https://github.com/EasyTier/EasyTier/releases/download/v2.6.4/easytier-windows-x86_64-v2.6.4.zip",
			GitCode:  "https://api.gitcode.com/api/v5/repos/Zero-wyc/ZviewerRelease/raw/easytier-windows-x86_64-v2.6.4.zip?ref=components",
			Files:    []string{"easytier-core.exe", "easytier-cli.exe", "Packet.dll", "WinDivert64.sys", "wintun.dll"},
		}, nil
	case "linux/amd64":
		return meshComponentSpec{
			File:     "easytier-linux-x86_64-v2.6.4.zip",
			SHA256:   "61b659eaedba658fa66fe47d17e1426cdd77e5d02fa15fed447bb4357c09dfd6",
			Size:     25506523,
			Official: "https://github.com/EasyTier/EasyTier/releases/download/v2.6.4/easytier-linux-x86_64-v2.6.4.zip",
			Files:    []string{"easytier-core", "easytier-cli"},
		}, nil
	case "linux/arm64":
		return meshComponentSpec{
			File:     "easytier-linux-aarch64-v2.6.4.zip",
			SHA256:   "f533ec25a7ea714e09f645615012200278058525795cc3bb690ff011aec1a70f",
			Size:     20487230,
			Official: "https://github.com/EasyTier/EasyTier/releases/download/v2.6.4/easytier-linux-aarch64-v2.6.4.zip",
			Files:    []string{"easytier-core", "easytier-cli"},
		}, nil
	case "darwin/arm64":
		return meshComponentSpec{
			File:     "easytier-macos-aarch64-v2.6.4.zip",
			SHA256:   "4be1882d1aa36d31c1d6ba0596f2cf8a097e371f8da124212324b2e0f8df7e4b",
			Size:     30174017,
			Official: "https://github.com/EasyTier/EasyTier/releases/download/v2.6.4/easytier-macos-aarch64-v2.6.4.zip",
			Files:    []string{"easytier-core", "easytier-cli"},
		}, nil
	case "darwin/amd64":
		return meshComponentSpec{
			File:     "easytier-macos-x86_64-v2.6.4.zip",
			SHA256:   "89fc28a6e6995259d76ce3f11775220e8a21c760e94df91a6a9db30a69b6982e",
			Size:     33733545,
			Official: "https://github.com/EasyTier/EasyTier/releases/download/v2.6.4/easytier-macos-x86_64-v2.6.4.zip",
			Files:    []string{"easytier-core", "easytier-cli"},
		}, nil
	}
	return meshComponentSpec{}, fmt.Errorf("当前平台 %s/%s 暂不支持 EasyTier 组件", runtime.GOOS, runtime.GOARCH)
}

type MeshManager struct {
	mu sync.Mutex

	dir    string
	binDir string

	state       string
	downloading bool
	progress    int
	version     string
	virtualIP   string
	hostname    string
	peers       []MeshPeerInfo
	forwardPort int
	target      string
	message     string
	cfg         MeshConfig

	cmd        *exec.Cmd
	rpcPort    int
	stopping   bool
	pollStop   chan struct{}
	output     []string
	lastErr    string
	started    bool
	readyFired bool

	onReady func(port int) // 组网就绪后回填服务器地址并连接
}

func NewMeshManager() *MeshManager {
	dir := filepath.Join(configDir(), "mesh")
	m := &MeshManager{
		dir:      dir,
		binDir:   filepath.Join(dir, "bin"),
		state:    "stopped",
		hostname: meshHostname(),
		version:  meshVersion,
	}
	if persisted, err := loadMeshConfig(); err == nil && persisted != nil {
		m.cfg = *persisted
		if m.cfg.HostPort <= 0 {
			m.cfg.HostPort = meshDefaultHostPt
		}
	}
	return m
}

func (m *MeshManager) SetOnReady(fn func(port int)) {
	m.mu.Lock()
	m.onReady = fn
	m.mu.Unlock()
}

func meshBinaryName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func (m *MeshManager) corePath() string {
	return filepath.Join(m.binDir, meshBinaryName("easytier-core"))
}
func (m *MeshManager) cliPath() string {
	return filepath.Join(m.binDir, meshBinaryName("easytier-cli"))
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func (m *MeshManager) Available() bool {
	return fileExists(m.corePath()) && fileExists(m.cliPath())
}

func (m *MeshManager) Snapshot() MeshStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *MeshManager) snapshotLocked() MeshStatus {
	cfgCopy := m.cfg
	if cfgCopy.HostPort <= 0 {
		cfgCopy.HostPort = meshDefaultHostPt
	}
	peers := make([]MeshPeerInfo, len(m.peers))
	copy(peers, m.peers)
	return MeshStatus{
		State:       m.state,
		Available:   m.Available(),
		Downloading: m.downloading,
		Progress:    m.progress,
		Version:     m.version,
		VirtualIP:   m.virtualIP,
		Hostname:    m.hostname,
		Peers:       peers,
		ForwardPort: m.forwardPort,
		Target:      m.target,
		Message:     m.message,
		Config:      &cfgCopy,
	}
}

func (m *MeshManager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cmd != nil
}

// ParseMeshInvite 解析桌面端「复制入网说明」生成的文本。
func ParseMeshInvite(text string) MeshConfig {
	cfg := MeshConfig{HostPort: meshDefaultHostPt, Scheme: "http"}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var peers []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		key, value := splitInviteLine(line)
		switch key {
		case "网络名称":
			cfg.NetworkName = strings.TrimSpace(value)
		case "网络密钥":
			cfg.NetworkSecret = strings.TrimSpace(value)
		case "对端地址", "接入地址":
			for _, item := range splitInvitePeers(value) {
				if peer := normalizeMeshPeer(item); peer != "" && !containsStr(peers, peer) {
					peers = append(peers, peer)
				}
			}
		case "观看地址":
			if u, err := url.Parse(strings.TrimSpace(value)); err == nil && u.Hostname() != "" {
				cfg.HostVirtualIP = u.Hostname()
				if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 && p < 65536 {
					cfg.HostPort = p
				}
				if u.Scheme == "https" {
					cfg.Scheme = "https"
				}
			}
		}
	}
	cfg.Peers = peers
	if cfg.NetworkName == "" && cfg.NetworkSecret == "" && cfg.HostVirtualIP == "" && len(peers) == 0 {
		return MeshConfig{}
	}
	return cfg
}

func splitInviteLine(line string) (string, string) {
	// 支持全角冒号与半角冒号；只看第一个分隔符。
	for i, r := range line {
		if r == '：' || r == ':' {
			return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+len(string(r)):])
		}
	}
	return strings.TrimSpace(line), ""
}

func splitInvitePeers(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '、', ',', '，', ';', '；', ' ', '\t':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

var meshPeerRe = regexp.MustCompile(`^(tcp|udp|ws|wss)://`)

func normalizeMeshPeer(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if !strings.Contains(text, "://") {
		text = "tcp://" + text
	}
	if !meshPeerRe.MatchString(text) {
		return ""
	}
	rest := text[strings.Index(text, "://")+3:]
	host, port, err := net.SplitHostPort(rest)
	if err != nil || host == "" || port == "" {
		return ""
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return ""
	}
	return text
}

func containsStr(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func meshHostname() string {
	raw, err := os.Hostname()
	if err != nil || strings.TrimSpace(raw) == "" {
		return "zviewer-cli"
	}
	cleaned := make([]rune, 0, 32)
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			cleaned = append(cleaned, r)
		default:
			cleaned = append(cleaned, '-')
		}
		if len(cleaned) >= 32 {
			break
		}
	}
	text := strings.Trim(string(cleaned), "-_")
	if text == "" {
		return "zviewer-cli"
	}
	return text
}

func newMeshInstanceID() string {
	buf := make([]byte, 16)
	if _, err := io.ReadFull(randReader, buf); err != nil {
		now := time.Now().UnixNano()
		for i := range buf {
			buf[i] = byte(now >> (i * 3))
		}
	}
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	h := hex.EncodeToString(buf)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func tomlEscape(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// buildMeshTOML 生成宾客端 EasyTier 配置。
func buildMeshTOML(cfg MeshConfig, listenPort, forwardPort int, hostname string) string {
	instanceID := cfg.InstanceID
	if instanceID == "" {
		instanceID = newMeshInstanceID()
	}
	if listenPort <= 0 {
		listenPort = meshDefaultListen
	}
	lines := []string{
		"instance_id = " + tomlEscape(instanceID),
		"hostname = " + tomlEscape(hostname),
		"dhcp = true",
		"listeners = [",
		"    " + tomlEscape(fmt.Sprintf("tcp://0.0.0.0:%d", listenPort)) + ",",
		"    " + tomlEscape(fmt.Sprintf("udp://0.0.0.0:%d", listenPort)) + ",",
		"]",
		"",
		"[network_identity]",
		"network_name = " + tomlEscape(cfg.NetworkName),
		"network_secret = " + tomlEscape(cfg.NetworkSecret),
	}
	for _, peer := range cfg.Peers {
		lines = append(lines, "", "[[peer]]", "uri = "+tomlEscape(peer))
	}
	if forwardPort > 0 && cfg.HostVirtualIP != "" {
		hostPort := cfg.HostPort
		if hostPort <= 0 {
			hostPort = meshDefaultHostPt
		}
		lines = append(lines,
			"",
			"[[port_forward]]",
			`proto = "tcp"`,
			`bind_addr = "`+fmt.Sprintf("127.0.0.1:%d", forwardPort)+`"`,
			`dst_addr = "`+fmt.Sprintf("%s:%d", cfg.HostVirtualIP, hostPort)+`"`,
		)
	}
	lines = append(lines, "", "[flags]", "no_tun = true", "bind_device = false", "")
	return strings.Join(lines, "\n")
}

func meshConfigPath() string { return filepath.Join(configDir(), "mesh.json") }

func loadMeshConfig() (*MeshConfig, error) {
	data, err := os.ReadFile(meshConfigPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cfg MeshConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.HostPort <= 0 {
		cfg.HostPort = meshDefaultHostPt
	}
	if cfg.Scheme == "" {
		cfg.Scheme = "http"
	}
	return &cfg, nil
}

func saveMeshConfig(cfg MeshConfig) error {
	if err := os.MkdirAll(configDir(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(meshConfigPath(), data, 0o600)
}

func meshTCPFree(addr string) bool {
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

func meshUDPFree(addr string) bool {
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		return false
	}
	_ = pc.Close()
	return true
}

func meshPortFree(network, addr string) bool {
	if network == "udp" || network == "udp4" {
		return meshUDPFree(addr)
	}
	return meshTCPFree(addr)
}

func pickMeshTCPPort(preferred int) int {
	for p := preferred; p < preferred+40 && p < 65535; p++ {
		if meshPortFree("tcp4", fmt.Sprintf("127.0.0.1:%d", p)) {
			return p
		}
	}
	for i := 0; i < 20; i++ {
		if ln, err := net.Listen("tcp4", "127.0.0.1:0"); err == nil {
			p := ln.Addr().(*net.TCPAddr).Port
			_ = ln.Close()
			return p
		}
	}
	return preferred
}

func pickMeshListenPort(preferred int) int {
	if preferred <= 0 {
		preferred = meshDefaultListen
	}
	for p := preferred; p < preferred+40 && p < 65535; p++ {
		addr := fmt.Sprintf("0.0.0.0:%d", p)
		if meshTCPFree(addr) && meshUDPFree(addr) {
			return p
		}
	}
	return preferred
}

func (m *MeshManager) setState(state, message string) {
	m.mu.Lock()
	m.state = state
	m.message = message
	m.mu.Unlock()
}

// Start 异步启动组网：接口立即返回，下载/启动进度通过 Snapshot 轮询。
func (m *MeshManager) Start(cfg MeshConfig) (MeshStatus, error) {
	cfg.NetworkName = strings.ToLower(strings.TrimSpace(cfg.NetworkName))
	cfg.NetworkSecret = strings.TrimSpace(cfg.NetworkSecret)
	cfg.HostVirtualIP = strings.TrimSpace(cfg.HostVirtualIP)
	if cfg.NetworkName == "" {
		return m.Snapshot(), errors.New("请填写网络名称")
	}
	if cfg.NetworkSecret == "" {
		return m.Snapshot(), errors.New("请填写网络密钥")
	}
	if cfg.HostVirtualIP == "" {
		return m.Snapshot(), errors.New("请填写宿主虚拟 IP")
	}
	if net.ParseIP(cfg.HostVirtualIP) == nil {
		return m.Snapshot(), errors.New("宿主虚拟 IP 格式不正确")
	}
	if cfg.HostPort <= 0 || cfg.HostPort > 65535 {
		cfg.HostPort = meshDefaultHostPt
	}
	peers := make([]string, 0, len(cfg.Peers))
	for _, raw := range cfg.Peers {
		if peer := normalizeMeshPeer(raw); peer != "" && !containsStr(peers, peer) {
			peers = append(peers, peer)
		}
	}
	cfg.Peers = peers
	if cfg.Scheme == "" {
		cfg.Scheme = "http"
	}
	cfg.Enabled = true
	if cfg.InstanceID == "" {
		if old, err := loadMeshConfig(); err == nil && old != nil {
			cfg.InstanceID = old.InstanceID
		}
	}
	if cfg.InstanceID == "" {
		cfg.InstanceID = newMeshInstanceID()
	}

	m.mu.Lock()
	if m.cmd != nil || m.state == "starting" || m.downloading {
		m.mu.Unlock()
		return m.Snapshot(), errors.New("组网正在启动或运行中，请先停止")
	}
	m.cfg = cfg
	m.state = "starting"
	m.message = ""
	m.output = nil
	m.lastErr = ""
	m.virtualIP = ""
	m.peers = nil
	m.forwardPort = 0
	m.target = ""
	m.readyFired = false
	m.mu.Unlock()
	_ = saveMeshConfig(cfg)

	go m.startAsync(cfg)
	return m.Snapshot(), nil
}

func (m *MeshManager) fail(msg string) {
	m.mu.Lock()
	m.state = "error"
	m.message = msg
	m.downloading = false
	m.cfg.Enabled = false
	cfgCopy := m.cfg
	m.mu.Unlock()
	_ = saveMeshConfig(cfgCopy)
	logf("[mesh] %s", msg)
}

// DownloadComponent 仅按需下载当前平台的 EasyTier 组件，不启动入网。
// 界面首次进入 EasyTier 页时用：先下载组件，下载完成后才显示「加入并连接」。
func (m *MeshManager) DownloadComponent() (MeshStatus, error) {
	spec, err := meshSpecForPlatform()
	if err != nil {
		return m.Snapshot(), err
	}
	m.mu.Lock()
	if m.Available() || m.downloading {
		m.mu.Unlock()
		return m.Snapshot(), nil
	}
	if m.cmd != nil || m.state == "starting" {
		m.mu.Unlock()
		return m.Snapshot(), errors.New("组网正在启动或运行中")
	}
	m.downloading = true
	m.progress = 0
	m.message = "正在下载 EasyTier 组件…"
	m.state = "stopped"
	m.mu.Unlock()
	go func() {
		downloadErr := m.downloadComponent(spec)
		m.mu.Lock()
		m.downloading = false
		if downloadErr != nil {
			m.progress = 0
			m.state = "error"
			m.message = "下载 EasyTier 组件失败：" + downloadErr.Error()
		} else {
			m.progress = 100
			m.message = "EasyTier 组件已下载，可以加入并连接"
		}
		m.mu.Unlock()
		if downloadErr != nil {
			logf("[mesh] 下载 EasyTier 组件失败: %v", downloadErr)
		} else {
			logf("[mesh] EasyTier 组件已下载")
		}
	}()
	return m.Snapshot(), nil
}

func (m *MeshManager) startAsync(cfg MeshConfig) {
	spec, err := meshSpecForPlatform()
	if err != nil {
		m.fail(err.Error())
		return
	}
	if !m.Available() {
		m.mu.Lock()
		m.downloading = true
		m.progress = 0
		m.message = "正在下载 EasyTier 组件…"
		m.mu.Unlock()
		if err := m.downloadComponent(spec); err != nil {
			m.fail("下载 EasyTier 组件失败：" + err.Error())
			return
		}
		m.mu.Lock()
		m.downloading = false
		m.progress = 100
		m.mu.Unlock()
	}

	listenPort := pickMeshListenPort(cfg.ListenPort)
	rpcPort := pickMeshTCPPort(15888)
	forwardPort := cfg.ForwardPort
	if forwardPort <= 0 {
		forwardPort = pickMeshTCPPort(19333)
	} else if !meshPortFree("tcp4", fmt.Sprintf("127.0.0.1:%d", forwardPort)) {
		m.fail(fmt.Sprintf("本地转发端口 %d 已被占用，请换一个端口或留空自动选择", forwardPort))
		return
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		m.fail("无法创建组网目录：" + err.Error())
		return
	}
	configPath := filepath.Join(m.dir, "config.toml")
	content := buildMeshTOML(cfg, listenPort, forwardPort, m.hostname)
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		m.fail("写入组网配置失败：" + err.Error())
		return
	}

	if err := m.spawnCore(configPath, rpcPort); err != nil {
		m.fail("启动 EasyTier 失败：" + err.Error())
		return
	}

	m.mu.Lock()
	m.forwardPort = forwardPort
	m.target = fmt.Sprintf("%s:%d", cfg.HostVirtualIP, cfg.HostPort)
	m.rpcPort = rpcPort
	m.mu.Unlock()

	// 等待 RPC 就绪（或进程提前退出）。
	deadline := time.Now().Add(meshReadyTimeout)
	ready := false
	for time.Now().Before(deadline) {
		if !m.Running() {
			break
		}
		if m.probeNode(rpcPort) {
			ready = true
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !ready {
		m.mu.Lock()
		exited := m.cmd == nil
		lastErr := m.lastErr
		m.mu.Unlock()
		if exited {
			m.fail("EasyTier 启动失败：" + meshFailureText(lastErr))
		} else {
			m.stopCore()
			m.fail("EasyTier 已启动但读不到状态，请检查管理端口是否被占用")
		}
		return
	}

	m.mu.Lock()
	m.state = "running"
	m.message = meshWaitingMsg
	m.started = true
	m.mu.Unlock()
	m.updateFromRPC(rpcPort)
	m.startPolling(rpcPort)

	m.mu.Lock()
	cfg.Enabled = true
	m.mu.Unlock()
	_ = saveMeshConfig(cfg)
}

func meshFailureText(last string) string {
	lower := strings.ToLower(last)
	switch {
	case strings.Contains(lower, "parse config"), strings.Contains(lower, "load config"):
		return "配置文件无效"
	case strings.Contains(lower, "address already in use"), strings.Contains(lower, "os error 10048"):
		return "监听端口已被占用"
	case strings.Contains(lower, "permission denied"), strings.Contains(lower, "access is denied"):
		return "权限不足"
	case last != "":
		return last
	default:
		return "进程提前退出，详情见日志"
	}
}

func (m *MeshManager) spawnCore(configPath string, rpcPort int) error {
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd := exec.Command(m.corePath(), "-c", configPath, "-r", fmt.Sprintf("127.0.0.1:%d", rpcPort))
	cmd.Dir = m.binDir
	cmd.Env = os.Environ()
	cmd.Stdout = pw
	cmd.Stderr = pw
	prepareMeshCmd(cmd)
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return err
	}
	_ = pw.Close()

	m.mu.Lock()
	m.cmd = cmd
	m.stopping = false
	m.mu.Unlock()

	go func() {
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := strings.TrimSpace(redactMeshLine(scanner.Text()))
			if line == "" {
				continue
			}
			m.mu.Lock()
			m.output = append(m.output, line)
			if len(m.output) > meshOutputLimit {
				m.output = m.output[len(m.output)-meshOutputLimit:]
			}
			if strings.Contains(line, "ERROR") {
				m.lastErr = line
			}
			m.mu.Unlock()
		}
		_ = pr.Close()
	}()

	go func() {
		waitErr := cmd.Wait()
		m.mu.Lock()
		if m.cmd != cmd {
			m.mu.Unlock()
			return
		}
		intentional := m.stopping
		m.cmd = nil
		if intentional {
			m.state = "stopped"
		} else {
			m.state = "error"
			if m.message == "" || m.message == meshWaitingMsg {
				reason := m.lastErr
				if waitErr != nil {
					reason = meshFailureText2(reason, waitErr)
				}
				m.message = "EasyTier 进程已退出：" + reason
			}
		}
		m.virtualIP = ""
		m.peers = nil
		m.forwardPort = 0
		m.mu.Unlock()
		if !intentional {
			logf("[mesh] %s", m.message)
		}
	}()
	return nil
}

func meshFailureText2(last string, waitErr error) string {
	if txt := meshFailureText(last); txt != "" && txt != "进程提前退出，详情见日志" {
		return txt
	}
	if waitErr != nil {
		return waitErr.Error()
	}
	return "未知原因"
}

// redactMeshLine 给 EasyTier 启动回显里的网络密钥打码。
func redactMeshLine(line string) string {
	idx := strings.Index(line, "network_secret")
	if idx < 0 {
		return line
	}
	if eq := strings.Index(line[idx:], "="); eq >= 0 {
		return line[:idx+eq+1] + ` "***"`
	}
	return line
}

func (m *MeshManager) probeNode(rpcPort int) bool {
	raw, err := runMeshCLI(m.cliPath(), rpcPort, "node")
	if err != nil {
		return false
	}
	_, err = parseMeshNode(raw)
	return err == nil
}

func (m *MeshManager) updateFromRPC(rpcPort int) {
	raw, err := runMeshCLI(m.cliPath(), rpcPort, "node")
	if err != nil {
		return
	}
	node, err := parseMeshNode(raw)
	if err != nil {
		return
	}
	peers := []MeshPeerInfo{}
	if rawPeers, err := runMeshCLI(m.cliPath(), rpcPort, "peer"); err == nil {
		if parsed, err := parseMeshPeers(rawPeers); err == nil {
			peers = parsed
		}
	}
	m.mu.Lock()
	m.virtualIP = virtualIPOnly(node.IPv4)
	if node.Hostname != "" {
		m.hostname = node.Hostname
	}
	m.peers = peers
	fire := false
	port := 0
	if m.state == "running" {
		others := 0
		for _, p := range peers {
			if !p.Self && p.IPv4 != "" {
				others++
			}
		}
		if (m.virtualIP != "" || others > 0) && !m.readyFired {
			m.readyFired = true
			fire = true
			port = m.forwardPort
			m.message = ""
		} else if m.virtualIP != "" && others > 0 {
			m.message = ""
		} else if m.message == "" {
			m.message = meshWaitingMsg
		}
	}
	cb := m.onReady
	m.mu.Unlock()
	if fire && cb != nil && port > 0 {
		go cb(port)
	}
}

func (m *MeshManager) startPolling(rpcPort int) {
	m.mu.Lock()
	if m.pollStop != nil {
		m.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	m.pollStop = stop
	m.mu.Unlock()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			if !m.Running() {
				return
			}
			m.updateFromRPC(rpcPort)
		}
	}()
}

func (m *MeshManager) stopPolling() {
	m.mu.Lock()
	if m.pollStop != nil {
		close(m.pollStop)
		m.pollStop = nil
	}
	m.mu.Unlock()
}

func (m *MeshManager) stopCore() {
	m.mu.Lock()
	cmd := m.cmd
	m.stopping = true
	m.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	killMeshCmd(cmd)
	deadline := time.Now().Add(3 * time.Second)
	for m.Running() && time.Now().Before(deadline) {
		time.Sleep(80 * time.Millisecond)
	}
	if m.Running() {
		_ = cmd.Process.Kill()
	}
}

// Stop 停止组网，并取消下次启动自动入网。
func (m *MeshManager) Stop() MeshStatus {
	m.stopPolling()
	m.mu.Lock()
	cfg := m.cfg
	cfg.Enabled = false
	m.cfg = cfg
	m.mu.Unlock()
	_ = saveMeshConfig(cfg)
	m.stopCore()
	m.mu.Lock()
	m.state = "stopped"
	m.message = ""
	m.virtualIP = ""
	m.peers = nil
	m.forwardPort = 0
	m.target = ""
	m.cmd = nil
	m.mu.Unlock()
	return m.Snapshot()
}

func (m *MeshManager) Cleanup() {
	if m.Running() {
		m.Stop()
	}
}

func runMeshCLI(executable string, rpcPort int, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable,
		append([]string{"-o", "json", "-p", fmt.Sprintf("127.0.0.1:%d", rpcPort)}, args...)...)
	prepareMeshCmd(cmd)
	return cmd.Output()
}

func virtualIPOnly(value string) string {
	if i := strings.IndexByte(value, '/'); i > 0 {
		return value[:i]
	}
	return value
}

type meshNodeInfo struct {
	IPv4     string
	Hostname string
}

func parseMeshNode(raw []byte) (meshNodeInfo, error) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return meshNodeInfo{}, err
	}
	text := func(key string) string {
		if v, ok := obj[key].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	out := meshNodeInfo{IPv4: text("ipv4_addr"), Hostname: text("hostname")}
	if out.IPv4 == "" && out.Hostname == "" {
		// 空对象被视为未就绪
		if len(obj) == 0 {
			return out, errors.New("empty node")
		}
	}
	return out, nil
}

func parseMeshPeers(raw []byte) ([]MeshPeerInfo, error) {
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make([]MeshPeerInfo, 0, len(list))
	txt := func(obj map[string]any, key string) string {
		switch v := obj[key].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.FormatInt(int64(v), 10)
		}
		return ""
	}
	for _, item := range list {
		cost := txt(item, "cost")
		ip := txt(item, "ipv4")
		host := txt(item, "hostname")
		if ip == "" && host == "" {
			continue
		}
		out = append(out, MeshPeerInfo{
			Hostname: host,
			IPv4:     ip,
			Cost:     cost,
			Latency:  txt(item, "lat_ms"),
			Self:     cost == "Local",
			Direct:   cost == "p2p" || cost == "Local",
		})
	}
	return out, nil
}

// ---- 组件下载 ----

func (m *MeshManager) downloadComponent(spec meshComponentSpec) error {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.dir, ".easytier-*.zip")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	links := []string{}
	if spec.GitCode != "" {
		links = append(links, spec.GitCode)
	}
	if strings.HasPrefix(spec.Official, "https://github.com/") {
		// 部分网络直连 GitHub Release 极慢或超时，优先走仓库同款 ghfast 镜像；
		// 内容仍由固定 SHA-256 校验，镜像不能篡改组件。镜像失败再回官方源。
		links = append(links, "https://ghfast.top/"+spec.Official)
	}
	links = append(links, spec.Official)
	var lastErr error
	for _, link := range links {
		if err := m.downloadTo(link, tmpPath, spec); err != nil {
			lastErr = err
			continue
		}
		if err := verifyMeshZip(tmpPath, spec); err != nil {
			lastErr = err
			continue
		}
		if err := extractMeshZip(tmpPath, m.binDir, spec.Files); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的下载源")
	}
	return lastErr
}

func (m *MeshManager) downloadTo(link, target string, spec meshComponentSpec) error {
	parsed, err := url.Parse(link)
	if err != nil || parsed.Scheme != "https" {
		return errors.New("下载地址无效")
	}
	if !allowedMeshHost(parsed.Hostname()) {
		return errors.New("下载地址不在允许的来源中")
	}
	client := &http.Client{
		Timeout: 10 * time.Minute,
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
		},
	}
	req, err := http.NewRequest(http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ZViewerCLI/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接下载源失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载源返回 HTTP %d", resp.StatusCode)
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	if total <= 0 {
		total = spec.Size
	}
	buf := make([]byte, 64*1024)
	var done int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			done += int64(n)
			if done > meshComponentMax {
				_ = file.Close()
				return errors.New("组件文件超过大小上限")
			}
			if _, err := file.Write(buf[:n]); err != nil {
				_ = file.Close()
				return err
			}
			if total > 0 {
				p := int(done * 100 / total)
				if p > 99 {
					p = 99
				}
				m.mu.Lock()
				m.progress = p
				m.mu.Unlock()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = file.Close()
			return readErr
		}
	}
	if err := file.Close(); err != nil {
		return err
	}
	if done == 0 {
		return errors.New("下载内容为空")
	}
	return nil
}

func allowedMeshHost(host string) bool {
	switch strings.ToLower(host) {
	case "api.gitcode.com", "gitcode.com", "raw.gitcode.com",
		"github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com", "ghfast.top":
		return true
	}
	return false
}

func verifyMeshZip(path string, spec meshComponentSpec) error {
	if spec.SHA256 != "" {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		h := sha256.New()
		if _, err := io.Copy(h, file); err != nil {
			return err
		}
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, spec.SHA256) {
			return fmt.Errorf("组件校验失败（SHA-256 不匹配）")
		}
	}
	return nil
}

func extractMeshZip(archive, dir string, names []string) error {
	// 复用桌面端同款 ZIP 白名单思路；标准库 zip 在 mesh_zip.go 中实现。
	return extractMeshZipFiles(archive, dir, names)
}

// logMeshf 使用标准日志前缀，便于在终端里过滤 [ZViewer CLI] 与 [mesh]。
func logMeshf(format string, args ...any) {
	log.Printf("[ZViewer CLI] [mesh] "+format+"\n", args...)
}
