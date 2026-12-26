package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// EasyTier 一键直连（服务端同时开启 Cloudflare Tunnel 与 EasyTier 时）。
//
// 流程：
//  1. CLI 经 Cloudflare 连上服务端并 cli-register 后，服务端通过 socket 下发
//     easytier-hint（网络名、密钥、对端地址、宿主虚拟 IP、端口、协议、访问地址）；
//  2. 页面（仅 Windows GUI）发现提示且当前未走 EasyTier 时弹窗确认；
//  3. 确认后调 /api/easytier/join 自动下载/启动 EasyTier 加入服务端虚拟网络，
//     通过本地端口转发访问宿主；组网就绪后把服务器地址切到
//     scheme://127.0.0.1:<forwardPort>（自签 HTTPS 自动跳过证书校验）；
//  4. 失败或停止组网时回退到原服务器地址，保证 Cloudflare 连接仍可用。

// EasytierHint 是服务端通过 socket 下发的入网提示。
// NetworkSecret 只保存在内存里，不写日志、不通过页面接口返回。
type EasytierHint struct {
	Ready         bool     `json:"ready"`
	NetworkName   string   `json:"networkName,omitempty"`
	NetworkSecret string   `json:"networkSecret,omitempty"`
	Peers         []string `json:"peers,omitempty"`
	HostVirtualIP string   `json:"hostVirtualIP,omitempty"`
	HostPort      int      `json:"hostPort,omitempty"`
	Scheme        string   `json:"scheme,omitempty"`
	AccessURL     string   `json:"accessURL,omitempty"`
	UpdatedAt     int64    `json:"updatedAt,omitempty"`
	Reason        string   `json:"reason,omitempty"`
}

// parseEasytierHint 解析 easytier-hint 事件；ready=false 或关键字段缺失时返回 nil。
func parseEasytierHint(raw json.RawMessage) *EasytierHint {
	if len(raw) == 0 {
		return nil
	}
	var hint EasytierHint
	if err := json.Unmarshal(raw, &hint); err != nil || !hint.Ready {
		return nil
	}
	if strings.TrimSpace(hint.NetworkName) == "" || hint.NetworkSecret == "" {
		return nil
	}
	if strings.TrimSpace(hint.HostVirtualIP) == "" || hint.HostPort <= 0 || hint.HostPort > 65535 {
		return nil
	}
	if hint.Scheme == "" {
		hint.Scheme = "http"
	}
	hint.Scheme = strings.ToLower(hint.Scheme)
	if hint.Scheme != "http" && hint.Scheme != "https" {
		return nil
	}
	if hint.AccessURL == "" {
		hint.AccessURL = fmt.Sprintf("%s://%s:%d/", hint.Scheme, hint.HostVirtualIP, hint.HostPort)
	}
	hint.Peers = append([]string(nil), hint.Peers...)
	return &hint
}

func (a *Agent) setEasytierHint(hint *EasytierHint) {
	a.easytierMu.Lock()
	defer a.easytierMu.Unlock()
	if hint == nil {
		a.easytierHint = nil
		return
	}
	copied := *hint
	copied.Peers = append([]string(nil), hint.Peers...)
	a.easytierHint = &copied
}

func (a *Agent) easytierHintSnapshot() *EasytierHint {
	a.easytierMu.RLock()
	defer a.easytierMu.RUnlock()
	if a.easytierHint == nil {
		return nil
	}
	copied := *a.easytierHint
	copied.Peers = append([]string(nil), a.easytierHint.Peers...)
	return &copied
}

func (a *Agent) clearEasytierJoinFailure() {
	a.easytierMu.Lock()
	a.easytierJoinFail = false
	a.easytierMu.Unlock()
}

// publicEasytierHint 给页面展示用，不包含网络密钥。
// 最近一次自动入网失败后暂时不再提示，避免回退到原地址后又弹同一个窗。
func (a *Agent) publicEasytierHint() any {
	a.easytierMu.RLock()
	failed := a.easytierJoinFail
	hint := a.easytierHint
	a.easytierMu.RUnlock()
	if failed || hint == nil || !hint.Ready {
		return nil
	}
	return map[string]any{
		"ready":         true,
		"networkName":   hint.NetworkName,
		"hostVirtualIP": hint.HostVirtualIP,
		"hostPort":      hint.HostPort,
		"scheme":        hint.Scheme,
		"accessURL":     hint.AccessURL,
		"updatedAt":     hint.UpdatedAt,
	}
}

// handleEasytierHintEvent 由 socket 事件回调；ready=false 表示服务端关闭了组网。
func (a *Agent) handleEasytierHintEvent(hint *EasytierHint) {
	if hint == nil {
		had := a.easytierHintSnapshot() != nil
		a.setEasytierHint(nil)
		if had {
			logf("[mesh] 服务端已停止 EasyTier 或不再提供直连提示")
		}
		return
	}
	a.clearEasytierJoinFailure()
	a.setEasytierHint(hint)
	logf("[mesh] 收到服务端 EasyTier 提示：网络=%s 宿主=%s:%d 协议=%s",
		hint.NetworkName, hint.HostVirtualIP, hint.HostPort, hint.Scheme)
}

// isMeshLoopbackURL 判断地址是否是 EasyTier 本地转发端口（19333 起的一段）。
func isMeshLoopbackURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return false
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		return false
	}
	return port >= 19333 && port <= 19400
}

// usingEasytier 判断当前连接是否正走 EasyTier 本地转发端口。
func (a *Agent) usingEasytier() bool {
	cfgCopy := a.state.Config
	if cfgCopy == nil {
		return false
	}
	status := a.mesh.Snapshot()
	if status.State != "running" || status.ForwardPort <= 0 {
		return false
	}
	parsed, err := url.Parse(cfgCopy.ServerURL)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), "127.0.0.1") && parsed.Port() == strconv.Itoa(status.ForwardPort)
}

// meshUsesHTTPS 返回本次组网配置里的协议；没有配置时按 http。
func (a *Agent) meshUsesHTTPS() bool {
	if cur := a.mesh.Snapshot().Config; cur != nil && strings.EqualFold(cur.Scheme, "https") {
		return true
	}
	return false
}

// enableMeshInsecure 因 EasyTier 使用自签 HTTPS 而自动跳过证书校验；
// 记住用户原来的设置，回退到原地址时恢复。
func (a *Agent) enableMeshInsecure() {
	a.autoInsecureMu.Lock()
	if !a.autoInsecure {
		a.prevInsecure = allowInsecureTLS
		a.autoInsecure = true
	}
	a.autoInsecureMu.Unlock()
	SetAllowInsecureTLS(true)
}

func (a *Agent) restoreMeshInsecure() {
	a.autoInsecureMu.Lock()
	if !a.autoInsecure {
		a.autoInsecureMu.Unlock()
		return
	}
	previous := a.prevInsecure
	a.autoInsecure = false
	a.autoInsecureMu.Unlock()
	SetAllowInsecureTLS(previous)
}

// handleMeshReady 在 EasyTier 入网就绪后把连接切到本地转发端口。
// EasyTier 宾客端用 no_tun 模式（免管理员、不建虚拟网卡），只能经
// 127.0.0.1 的端口转发到宿主虚拟 IP，所以服务器地址填本地转发地址。
func (a *Agent) handleMeshReady(forwardPort int) {
	if forwardPort <= 0 {
		return
	}
	scheme := "http"
	if a.meshUsesHTTPS() {
		scheme = "https"
	}
	serverURL := fmt.Sprintf("%s://127.0.0.1:%d", scheme, forwardPort)
	logf("EasyTier 组网已就绪，服务器地址切换为 %s", serverURL)
	if scheme == "https" {
		a.enableMeshInsecure()
	}

	current := a.state.Config
	if current == nil {
		current = &LocalConfig{ResolveSource: resolveSourceHost}
	}
	next := *current
	// 第一次从 Cloudflare 地址切过来时记住回退地址；重复就绪不覆盖
	if next.ServerURL != "" && !isMeshLoopbackURL(next.ServerURL) {
		next.FallbackServerURL = next.ServerURL
	}
	next.ServerURL = serverURL
	a.setConfig(&next)
	_ = saveConnectionConfig(&next)

	go func() {
		// 原连接可能还挂在 Cloudflare 地址上，必须先断开再连新地址
		a.disconnect()
		for i := 0; i < 15; i++ {
			if !a.mesh.Running() {
				return
			}
			if err := a.doConnect(); err == nil {
				logf("已通过 EasyTier 连接服务器")
				return
			} else {
				logf("通过 EasyTier 连接服务器失败: %v", err)
			}
			time.Sleep(2 * time.Second)
		}
		// 转发端口直连不上：停掉组网并回退原地址，避免留在不可用的本地端口上
		a.markEasytierJoinFailed()
		a.mesh.Stop()
		a.recoverFromMeshOutage()
	}()
}

// handleMeshStopped 在用户停止组网后把连接恢复回原服务器地址。
func (a *Agent) handleMeshStopped(forwardPort int) {
	current := a.state.Config
	if current == nil {
		return
	}
	target := ""
	if forwardPort > 0 {
		target = fmt.Sprintf("127.0.0.1:%d", forwardPort)
	}
	if target == "" || !strings.Contains(current.ServerURL, target) {
		return
	}
	a.disconnect()
	if current.FallbackServerURL != "" {
		next := *current
		next.ServerURL = next.FallbackServerURL
		next.FallbackServerURL = ""
		a.setConfig(&next)
		_ = saveConnectionConfig(&next)
		a.restoreMeshInsecure()
		logf("已停止通过 EasyTier 连接，恢复原服务器地址 %s", next.ServerURL)
		go func() {
			if err := a.doConnect(); err != nil {
				logf("恢复原服务器地址连接失败: %v", err)
				go a.reconnectLoop()
			}
		}()
		return
	}
	a.restoreMeshInsecure()
}

// recoverFromMeshOutage 在 EasyTier 不可用/直连超时时回退到原服务器地址。
// 只在当前确实指向本地转发地址且记录了回退地址时动作。
func (a *Agent) recoverFromMeshOutage() {
	current := a.state.Config
	if current == nil || current.FallbackServerURL == "" || !isMeshLoopbackURL(current.ServerURL) {
		return
	}
	failed := a.mesh.Snapshot()
	if failed.State == "running" {
		return
	}
	a.markEasytierJoinFailed()
	next := *current
	next.ServerURL = next.FallbackServerURL
	next.FallbackServerURL = ""
	a.setConfig(&next)
	_ = saveConnectionConfig(&next)
	a.restoreMeshInsecure()
	logf("EasyTier 直连不可用，已回退到原服务器地址 %s", next.ServerURL)
	a.disconnect()
	if err := a.doConnect(); err != nil {
		logf("回退原地址连接失败: %v", err)
		go a.reconnectLoop()
	}
}

// setGUIMode 由 Windows 的 Wails 入口在窗口真正启动时调用。
func (a *Agent) setGUIMode(active bool) { a.guiActive.Store(active) }

func (a *Agent) markEasytierJoinFailed() {
	a.easytierMu.Lock()
	a.easytierJoinFail = true
	a.easytierMu.Unlock()
}

// restoreFallbackBeforeAutoConnect 启动自动连接前调用：上次保存的是 EasyTier
// 转发地址，但本次没有开启自动入网（或组件缺失）时，先用回退地址连接。
func (a *Agent) restoreFallbackBeforeAutoConnect() {
	current := a.state.Config
	if current == nil || !isMeshLoopbackURL(current.ServerURL) || current.FallbackServerURL == "" {
		return
	}
	meshCfg, err := loadMeshConfig()
	if err == nil && meshCfg != nil && meshCfg.Enabled && a.mesh.Available() {
		// 组网会随启动恢复并在就绪时切回转发地址，这里先保持原计划
		return
	}
	next := *current
	next.ServerURL = next.FallbackServerURL
	next.FallbackServerURL = ""
	a.setConfig(&next)
	_ = saveConnectionConfig(&next)
	a.restoreMeshInsecure()
	logf("未恢复 EasyTier 组网，使用原服务器地址 %s", next.ServerURL)
}

// handleEasytierJoin 一键加入服务端 EasyTier 网络。
// 系统会自动下载缺少的组件；加入成功后由 handleMeshReady 切换连接地址。
func (a *Agent) handleEasytierJoin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	hint := a.easytierHintSnapshot()
	if hint == nil || !hint.Ready {
		jsonResponse(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "未检测到服务端的 EasyTier 连接信息，请先连接服务端",
		})
		return
	}
	cfg := MeshConfig{
		NetworkName:   hint.NetworkName,
		NetworkSecret: hint.NetworkSecret,
		Peers:         append([]string(nil), hint.Peers...),
		HostVirtualIP: hint.HostVirtualIP,
		HostPort:      hint.HostPort,
		Scheme:        hint.Scheme,
	}
	if cfg.Scheme == "" {
		cfg.Scheme = "http"
	}
	// 已有其它组网配置时先停掉再按服务端提示重新加入；不经过 handleMeshStop，
	// 避免在这一步就把连接切回原地址（等组网真正就绪后 handleMeshReady 再切）。
	if existing := a.mesh.Snapshot(); existing.State == "running" || existing.State == "starting" {
		a.mesh.Stop()
	}
	a.clearEasytierJoinFailure()
	status, err := a.mesh.Start(cfg)
	if err != nil {
		jsonResponse(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": "启动 EasyTier 失败：" + err.Error(),
			"status":  status,
		})
		return
	}
	logf("[mesh] 已按服务端提示启动一键入网：网络=%s 目标=%s:%d", cfg.NetworkName, cfg.HostVirtualIP, cfg.HostPort)
	jsonResponse(w, http.StatusOK, map[string]any{"success": true, "status": status})
}
