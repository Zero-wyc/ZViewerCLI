package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// addMeshRoutes 注册 EasyTier 宾客端接口。
func (a *Agent) addMeshRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/mesh/status", a.handleMeshStatus)
	mux.HandleFunc("/api/mesh/parse", a.handleMeshParse)
	mux.HandleFunc("/api/mesh/start", a.handleMeshStart)
	mux.HandleFunc("/api/mesh/download", a.handleMeshDownload)
	mux.HandleFunc("/api/mesh/stop", a.handleMeshStop)
}

func (a *Agent) handleMeshStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{
		"success": true,
		"status":  a.mesh.Snapshot(),
	})
}

func (a *Agent) handleMeshParse(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		jsonResponse(w, http.StatusBadRequest, map[string]any{"success": false, "message": "请求体解析失败"})
		return
	}
	cfg := ParseMeshInvite(body.Text)
	if cfg.NetworkName == "" && cfg.NetworkSecret == "" && cfg.HostVirtualIP == "" && len(cfg.Peers) == 0 {
		jsonResponse(w, http.StatusBadRequest, map[string]any{"success": false, "message": "没有识别到有效的入网信息"})
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"success": true, "config": cfg})
}

func (a *Agent) handleMeshStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var cfg MeshConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&cfg); err != nil {
		jsonResponse(w, http.StatusBadRequest, map[string]any{"success": false, "message": "请求体解析失败"})
		return
	}
	status, err := a.mesh.Start(cfg)
	if err != nil {
		jsonResponse(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error(), "status": status})
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"success": true, "status": status})
}

// handleMeshDownload 仅下载 EasyTier 组件，不加入网络。
func (a *Agent) handleMeshDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	status, err := a.mesh.DownloadComponent()
	if err != nil {
		jsonResponse(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error(), "status": status})
		return
	}
	jsonResponse(w, http.StatusOK, map[string]any{"success": true, "status": status})
}

func (a *Agent) handleMeshStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	forwardPort := a.mesh.Snapshot().ForwardPort
	status := a.mesh.Stop()
	if forwardPort > 0 && a.state.Config != nil {
		// 如果当前连接指向的是本地转发端口，停止组网时一并断开，避免留下死连接。
		target := fmt.Sprintf("127.0.0.1:%d", forwardPort)
		if strings.Contains(a.state.Config.ServerURL, target) {
			a.disconnect()
		}
	}
	jsonResponse(w, http.StatusOK, map[string]any{"success": true, "status": status})
}

// meshAutoStart 在启动时恢复上次的组网配置（enabled=true 才自动入网）。
func (a *Agent) meshAutoStart() {
	cfg, err := loadMeshConfig()
	if err != nil || cfg == nil || !cfg.Enabled {
		return
	}
	if !a.mesh.Available() {
		// 组件未下载时不自动联网下载，避免启动即产生大流量；界面里手动加入时会下载。
		return
	}
	go func() {
		time.Sleep(600 * time.Millisecond)
		if _, err := a.mesh.Start(*cfg); err != nil {
			logf("[mesh] 自动入网失败: %v", err)
		}
	}()
}
