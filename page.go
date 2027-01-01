package main

// setupPageHTML 是 CLI 的配置界面：Windows 走 Wails 窗口，其他平台与
// headless 模式由本地 HTTP 服务直接提供同一份页面。
//
// 界面保持极简：主界面只有服务器地址、证书校验、连接、EasyTier 连接与高级设置入口；
// 高级设置收纳 Cookie、扫码登录、解析来源等低频选项；
// 视频预览已移除，页面不再依赖任何外部 CDN 脚本。
const setupPageHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <title>ZViewer CLI</title>
  <style>
    :root {
      color-scheme: light dark;
      --bg: #f3f3f3;
      --card: #fbfbfb;
      --surface: #ffffff;
      --surface-hover: #f0f0f0;
      --border: #e5e5e5;
      --border-strong: #d1d1d1;
      --text: #1a1a1a;
      --text-muted: #616161;
      --text-subtle: #8a8a8a;
      --accent: #0067c0;
      --accent-hover: #005ba8;
      --accent-text: #ffffff;
      --success: #0f7b0f;
      --error: #c42b1c;
      --warn: #9d5d00;
      --radius: 8px;
      --radius-sm: 4px;
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --bg: #202020;
        --card: #2b2b2b;
        --surface: #323232;
        --surface-hover: #3a3a3a;
        --border: #3d3d3d;
        --border-strong: #4d4d4d;
        --text: #ffffff;
        --text-muted: #c5c5c5;
        --text-subtle: #9a9a9a;
        --accent: #60cdff;
        --accent-hover: #7bd6ff;
        --accent-text: #002b4d;
        --success: #6ccb5f;
        --error: #ff99a4;
        --warn: #fce100;
      }
    }
    * { box-sizing: border-box; margin: 0; padding: 0; }
    html, body { height: 100%; }
    body {
      font-family: "Segoe UI Variable Text", "Segoe UI Variable", "Segoe UI", system-ui, -apple-system, "PingFang SC", "Microsoft YaHei UI", sans-serif;
      background: var(--bg);
      color: var(--text);
      font-size: 14px;
      line-height: 1.5;
      -webkit-font-smoothing: antialiased;
      display: flex;
      justify-content: center;
      align-items: flex-start;
      min-height: 100%;
      padding: 20px 18px 24px;
    }
    html.desktop-embedded body { background: transparent; padding: 4px; }
    .desktop-embedded #meshOpenBtn { display: none; }
    .app { width: 100%; max-width: 420px; display: flex; flex-direction: column; gap: 12px; }
    .top { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 2px 2px 0; }
    .brand { font-size: 16px; font-weight: 600; letter-spacing: -0.01em; }
    .state { display: inline-flex; align-items: center; gap: 6px; font-size: 12px; color: var(--text-muted); white-space: nowrap; }
    .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--text-subtle); flex-shrink: 0; }
    .dot.on { background: var(--success); }
    .dot.busy { background: var(--warn); }
    .dot.err { background: var(--error); }
    .card {
      background: var(--card);
      border: 1px solid var(--border);
      border-radius: var(--radius);
      padding: 16px;
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
    .label { display: block; font-size: 12px; color: var(--text-muted); margin-bottom: 5px; }
    .input, .textarea, select.input {
      width: 100%;
      background: var(--surface);
      border: 1px solid var(--border-strong);
      border-bottom: 1px solid var(--text-subtle);
      border-radius: var(--radius-sm);
      padding: 7px 10px;
      color: var(--text);
      font: inherit;
      outline: none;
      transition: border-color .12s, background .12s;
    }
    .input:hover, .textarea:hover { background: var(--surface-hover); }
    .input:focus, .textarea:focus {
      background: var(--surface);
      border-bottom: 2px solid var(--accent);
      padding-bottom: 6px;
    }
    .input::placeholder, .textarea::placeholder { color: var(--text-subtle); }
    .textarea { min-height: 76px; resize: vertical; font-family: ui-monospace, "Cascadia Mono", Consolas, monospace; font-size: 12px; line-height: 1.5; }
    .btn {
      width: 100%;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-sm);
      padding: 8px 12px;
      font: inherit;
      font-weight: 600;
      cursor: pointer;
      background: var(--surface);
      color: var(--text);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 8px;
      transition: background .12s, border-color .12s, opacity .12s;
      min-height: 36px;
    }
    .btn:hover:not(:disabled) { background: var(--surface-hover); }
    .btn:active:not(:disabled) { opacity: .85; }
    .btn:disabled { opacity: .5; cursor: not-allowed; }
    .btn.primary { background: var(--accent); border-color: var(--accent); color: var(--accent-text); }
    .btn.primary:hover:not(:disabled) { background: var(--accent-hover); border-color: var(--accent-hover); }
    .btn.subtle { border-color: transparent; background: transparent; font-weight: 500; }
    .btn.subtle:hover:not(:disabled) { background: var(--surface-hover); }
    .btn.danger { color: var(--error); }
    .foot { display: flex; justify-content: flex-end; align-items: center; gap: 6px; padding: 0 2px; }
    .foot .btn { width: auto; padding: 5px 10px; font-size: 12px; }
    .link {
      border: none; background: transparent; color: var(--text-muted);
      font: inherit; font-size: 12px; cursor: pointer; padding: 4px 6px; border-radius: var(--radius-sm);
    }
    .link:hover { color: var(--text); background: var(--surface-hover); }
    .status {
      font-size: 12px;
      padding: 8px 10px;
      border-radius: var(--radius-sm);
      background: var(--surface);
      border-left: 3px solid var(--border-strong);
      color: var(--text-muted);
      word-break: break-word;
      white-space: pre-wrap;
    }
    .status.error { border-left-color: var(--error); color: var(--error); }
    .status.success { border-left-color: var(--success); color: var(--success); }
    .status.warn { border-left-color: var(--warn); color: var(--warn); }
    .hint { font-size: 12px; color: var(--text-subtle); line-height: 1.55; }
    .field { display: flex; flex-direction: column; }
    .row { display: flex; gap: 10px; }
    .row > * { flex: 1; min-width: 0; }
    .check { display: flex; align-items: flex-start; gap: 8px; font-size: 13px; cursor: pointer; user-select: none; }
    .check input { margin-top: 3px; accent-color: var(--accent); flex-shrink: 0; }
    .source-option {
      display: flex; align-items: flex-start; gap: 8px; padding: 8px 10px;
      border: 1px solid var(--border); border-radius: var(--radius-sm);
      background: var(--surface); cursor: pointer; margin-bottom: 6px;
    }
    .source-option:last-child { margin-bottom: 0; }
    .source-option:has(input:checked) { border-color: var(--accent); }
    .source-option input { margin-top: 3px; accent-color: var(--accent); flex-shrink: 0; }
    .source-title { display: block; font-size: 13px; font-weight: 600; }
    .source-hint { display: block; font-size: 11px; color: var(--text-subtle); margin-top: 2px; }
    .qr-wrap {
      display: flex; flex-direction: column; align-items: center; gap: 8px;
      padding: 12px; background: var(--surface); border: 1px solid var(--border);
      border-radius: var(--radius-sm);
    }
    .qr-wrap img { width: 160px; height: 160px; background: #fff; padding: 4px; border-radius: var(--radius-sm); }
    .hidden { display: none !important; }
    .view { display: flex; flex-direction: column; gap: 12px; }
    .section-title { font-size: 13px; font-weight: 600; }
    .kv { display: flex; justify-content: space-between; gap: 10px; font-size: 12px; color: var(--text-muted); }
    .kv b { color: var(--text); font-weight: 500; text-align: right; word-break: break-all; }
    /* EasyTier 一键直连确认弹窗：只在 Windows GUI 窗口里显示 */
    .modal-backdrop {
      position: fixed; inset: 0; z-index: 50;
      background: rgba(0, 0, 0, .38);
      display: flex; align-items: center; justify-content: center;
      padding: 14px;
    }
    .modal {
      width: 100%; max-width: 400px; max-height: calc(100vh - 28px);
      overflow-y: auto;
      background: var(--card); border: 1px solid var(--border-strong);
      border-radius: var(--radius); padding: 16px;
      display: flex; flex-direction: column; gap: 10px;
      box-shadow: 0 12px 32px rgba(0, 0, 0, .28);
    }
    .modal-title { font-size: 15px; font-weight: 600; }
    .modal-copy { font-size: 13px; color: var(--text-muted); line-height: 1.55; }
    .modal-url {
      display: block; padding: 8px 10px; border-radius: var(--radius-sm);
      background: var(--surface); border: 1px solid var(--border);
      font-family: ui-monospace, "Cascadia Mono", Consolas, monospace;
      font-size: 12px; line-height: 1.5; color: var(--text);
      word-break: break-all; user-select: all;
    }
    .modal-actions { display: flex; gap: 8px; justify-content: flex-end; }
    .modal-actions .btn { width: auto; min-width: 96px; }
  </style>
</head>
<body>
  <div class="app">
    <div class="top">
      <div class="brand">ZViewer CLI</div>
      <div class="state"><span class="dot" id="stateDot"></span><span id="stateText">未连接</span></div>
    </div>

    <!-- 主界面 -->
    <div class="view" id="viewMain">
      <div class="card">
        <div class="field">
          <label class="label" for="server">服务器地址</label>
          <input type="text" id="server" class="input" placeholder="http://localhost:3333" autocomplete="off" spellcheck="false" />
        </div>
        <label class="check">
          <input type="checkbox" id="insecureTls" />
          <span>无需证书校验（服务器为自签名 / 无效 HTTPS 证书时勾选）</span>
        </label>
        <button class="btn primary" id="connectBtn" type="button">连接</button>
        <div class="status hidden" id="mainStatus"></div>
      </div>
      <div class="foot">
        <button class="btn" id="meshOpenBtn" type="button">EasyTier 连接</button>
        <button class="link" id="openAdvanced" type="button">高级设置 ›</button>
      </div>
    </div>

    <!-- 高级设置 -->
    <div class="view hidden" id="viewAdvanced">
      <div class="card">
        <div class="section-title">B站 Cookie</div>
        <div class="field">
          <textarea id="cookie" class="textarea" placeholder="可粘贴 Cookie，或扫码登录"></textarea>
          <div class="hint" id="cookieState" style="margin-top:6px">未设置 Cookie</div>
        </div>
        <button class="btn" id="qrBtn" type="button">扫码登录 B站</button>
        <div id="qrArea" class="qr-wrap hidden">
          <img id="qrImg" src="" alt="B站登录二维码" />
          <div class="hint" id="qrStatus">请使用哔哩哔哩 App 扫码</div>
        </div>
      </div>
      <div class="card">
        <div class="section-title">解析来源</div>
        <label class="source-option">
          <input type="radio" name="resolveSource" value="host" id="sourceHost" checked />
          <span>
            <span class="source-title">房主直链（默认）</span>
            <span class="source-hint">由房间房主账号解析，本机只负责拉流，无需登录 B站。</span>
          </span>
        </label>
        <label class="source-option">
          <input type="radio" name="resolveSource" value="local" id="sourceLocal" />
          <span>
            <span class="source-title">本地 Cookie</span>
            <span class="source-hint">用本机账号解析，首帧更快，画质由自己的账号决定。</span>
          </span>
        </label>
      </div>
      <div class="card">
        <div class="kv"><span>本地服务端口</span><b id="portText">9333</b></div>
        <div class="hint">端口由启动参数 -port 指定。修改 Cookie、解析来源后，返回主界面重新连接即可生效。</div>
      </div>
      <div class="foot"><button class="link" id="backFromAdvanced" type="button">‹ 返回</button></div>
    </div>

    <!-- EasyTier -->
    <div class="view hidden" id="viewMesh">
      <div class="card">
        <div class="section-title">Easytier 连接</div>
        <div class="field">
          <label class="label" for="inviteText">粘贴入网说明（可选）</label>
          <textarea id="inviteText" class="textarea" placeholder="粘贴房主发来的「ZViewer EasyTier 虚拟组网」入网说明，自动解析"></textarea>
        </div>
        <button class="btn" id="parseInviteBtn" type="button">解析填入</button>
      </div>
      <div class="card">
        <div class="field">
          <label class="label" for="meshName">网络名称</label>
          <input type="text" id="meshName" class="input" autocomplete="off" spellcheck="false" placeholder="zviewer-xxxx" />
        </div>
        <div class="field">
          <label class="label" for="meshSecret">网络密钥</label>
          <input type="password" id="meshSecret" class="input" autocomplete="off" spellcheck="false" />
        </div>
        <div class="field">
          <label class="label" for="meshPeers">对端地址（每行一个，可留空）</label>
          <textarea id="meshPeers" class="textarea" style="min-height:52px" placeholder="tcp://192.168.1.10:11010"></textarea>
        </div>
        <div class="row">
          <div class="field">
            <label class="label" for="meshHostIP">宿主虚拟 IP</label>
            <input type="text" id="meshHostIP" class="input" autocomplete="off" spellcheck="false" placeholder="10.126.126.1" />
          </div>
          <div class="field">
            <label class="label" for="meshHostPort">宿主端口</label>
            <input type="text" id="meshHostPort" class="input" value="3333" autocomplete="off" />
          </div>
        </div>
        <div class="field">
          <label class="label" for="meshForwardPort">本地转发端口（留空自动选择）</label>
          <input type="text" id="meshForwardPort" class="input" placeholder="自动" autocomplete="off" />
        </div>
        <button class="btn primary" id="meshJoinBtn" type="button">加入并连接</button>
        <button class="btn danger hidden" id="meshStopBtn" type="button">停止组网</button>
        <div class="status hidden" id="meshStatus"></div>
        <div class="hint">免管理员模式（no_tun）下通过本机端口转发访问宿主，加入成功后会自动填入服务器地址并连接。</div>
      </div>
      <div class="foot"><button class="link" id="backFromMesh" type="button">‹ 返回</button></div>
    </div>
  </div>

  <div class="modal-backdrop hidden" id="easytierModal" role="presentation">
    <div class="modal" role="dialog" aria-modal="true" aria-labelledby="etModalTitle">
      <div class="modal-title" id="etModalTitle">检测到服务端已开启 EasyTier</div>
      <div class="modal-copy">可通过虚拟局域网一键自动入网并直连服务端，不再经过 Cloudflare，连接更稳定、延迟更低。</div>
      <div class="modal-copy">虚拟局域网 ZViewer 访问地址：</div>
      <code class="modal-url" id="etAccessUrl"></code>
      <div class="status hidden" id="etModalStatus"></div>
      <div class="modal-actions">
        <button class="btn" id="etCancelBtn" type="button">暂不使用</button>
        <button class="btn primary" id="etJoinBtn" type="button">一键连接</button>
      </div>
    </div>
  </div>

  <script>
    const params = new URLSearchParams(location.search)
    if (params.get('desktop') === '1') document.documentElement.classList.add('desktop-embedded')
    const $ = (id) => document.getElementById(id)
    const views = { main: $('viewMain'), advanced: $('viewAdvanced'), mesh: $('viewMesh') }
    let userParam = params.get('user') || ''
    let connected = false, connecting = false
    // 用户手动改过证书校验后，配置轮询不能立刻把它改回旧值，等连接成功/服务端值一致再对齐
    let insecureDirty = false
    let meshState = { state: 'stopped', forwardPort: 0, available: false }
    let meshAutoConnected = false
    let qrTimer = null, currentQrKey = null
    // EasyTier 一键直连弹窗状态：guiMode 仅 Windows Wails 窗口为 true
    let guiMode = false, easytierHint = null, usingEasytier = false
    let etDismissedKey = '', etModalKey = '', etJoinBusy = false, configPollTimer = null

    // Windows 窗口模式下内容高度自适应：按当前可见视图的 .app 高度调整外框高度。
    // 外框与内容区的高度差（标题栏 + 边框）在首次运行时用 WindowGetSize 与
    // window.innerHeight 的差值校准，因此不受 DPI 缩放影响。
    let windowChrome = null
    let windowSizing = false
    let resizeQueued = false
    async function syncWindowHeight() {
      const rt = window.runtime
      if (!rt || typeof rt.WindowGetSize !== 'function' || typeof rt.WindowSetSize !== 'function') return
      if (windowSizing) return
      windowSizing = true
      try {
        const size = await rt.WindowGetSize()
        if (!size || !size.h) return
        if (windowChrome === null) windowChrome = Math.max(0, size.h - window.innerHeight)
        const app = document.querySelector('.app')
        if (!app) return
        const content = Math.ceil(app.getBoundingClientRect().bottom + window.scrollY + 24)
        const target = content + windowChrome
        if (Math.abs(size.h - target) > 1) {
          rt.WindowSetSize(size.w || 460, target)
        }
      } catch (e) {
      } finally {
        windowSizing = false
      }
    }
    function scheduleWindowHeight() {
      if (resizeQueued) return
      resizeQueued = true
      requestAnimationFrame(() => {
        resizeQueued = false
        syncWindowHeight()
      })
    }
    function show(view) {
      Object.keys(views).forEach((k) => views[k].classList.toggle('hidden', k !== view))
      window.scrollTo(0, 0)
      scheduleWindowHeight()
    }
    function setStatus(el, text, kind) {
      if (!text) { el.textContent = ''; el.classList.add('hidden'); return }
      el.textContent = text
      el.classList.remove('hidden', 'error', 'success', 'warn')
      if (kind) el.classList.add(kind)
    }
    function setMainStatus(text, kind) { setStatus($('mainStatus'), text, kind) }
    function updateStateDot() {
      const dot = $('stateDot'), text = $('stateText')
      dot.className = 'dot'
      if (connected) { dot.classList.add('on'); text.textContent = '已连接'; return }
      if (connecting) { dot.classList.add('busy'); text.textContent = '连接中…'; return }
      text.textContent = '未连接'
    }
    function updateConnectButton() {
      const btn = $('connectBtn')
      btn.textContent = connected ? '断开' : '连接'
      btn.classList.toggle('primary', !connected)
      btn.disabled = connecting
      $('meshOpenBtn').textContent = meshState.state === 'running' ? 'EasyTier 已连接' : 'EasyTier 连接'
      updateStateDot()
    }

    // ---- 解析来源 / Cookie ----
    function currentSource() {
      return $('sourceLocal').checked ? 'local' : 'host'
    }
    function setSource(value) {
      const local = value === 'local'
      $('sourceHost').checked = !local
      $('sourceLocal').checked = local
      updateCookieState(null)
    }
    function updateCookieState(valid, userName) {
      const el = $('cookieState'), c = $('cookie').value.trim()
      el.style.color = ''
      if (!c) {
        el.textContent = currentSource() === 'host' ? '房主直链模式无需登录 B站' : '未设置 Cookie'
        return
      }
      if (valid === true) {
        el.style.color = 'var(--success)'
        el.textContent = userName ? '已登录：' + userName : 'Cookie 有效'
      } else if (valid === false) {
        el.style.color = 'var(--error)'
        el.textContent = 'Cookie 已过期，请重新登录'
      } else {
        el.textContent = '已填写 Cookie'
      }
    }
    $('cookie').addEventListener('input', () => updateCookieState(null))
    $('sourceHost').addEventListener('change', () => updateCookieState(null))
    $('sourceLocal').addEventListener('change', () => updateCookieState(null))

    // ---- 扫码登录 ----
    async function startQrLogin() {
      if (qrTimer) { clearTimeout(qrTimer); qrTimer = null }
      $('qrArea').classList.remove('hidden')
      $('qrImg').src = ''
      $('qrStatus').textContent = '正在获取二维码…'
      $('qrBtn').disabled = true
      try {
        const res = await fetch('/api/qr')
        const data = await res.json()
        if (!data.success) throw new Error(data.message || '获取二维码失败')
        currentQrKey = data.qrcodeKey
        $('qrImg').src = data.qrDataUrl
        $('qrStatus').textContent = '请使用哔哩哔哩 App 扫码'
        pollQr(currentQrKey)
      } catch (err) {
        $('qrStatus').textContent = err.message
        $('qrBtn').disabled = false
      }
    }
    async function pollQr(key) {
      if (!key || key !== currentQrKey) return
      try {
        const res = await fetch('/api/qr/poll?qrcode_key=' + encodeURIComponent(key))
        const data = await res.json()
        if (!data.success) throw new Error(data.message || '轮询失败')
        if (data.status === 1) $('qrStatus').textContent = '已扫码，请在 App 中确认登录'
        else if (data.status === 2) {
          $('qrStatus').textContent = '登录成功' + (data.name ? '：' + data.name : '')
          if (data.cookie) { $('cookie').value = data.cookie; updateCookieState(data.cookieValid, data.name) }
          $('qrBtn').disabled = false
          return
        } else if (data.status === 3) {
          $('qrStatus').textContent = '二维码已过期，请重新获取'
          $('qrBtn').disabled = false
          return
        }
        qrTimer = setTimeout(() => pollQr(key), 2000)
      } catch (err) {
        $('qrStatus').textContent = err.message
        $('qrBtn').disabled = false
      }
    }
    $('qrBtn').addEventListener('click', startQrLogin)

    // ---- 连接 / 断开 ----
    async function connectNow() {
      const server = $('server').value.trim()
      const cookie = $('cookie').value.trim()
      const source = currentSource()
      if (!server) { setMainStatus('请填写服务器地址', 'error'); return false }
      if (source === 'local' && !cookie) { setMainStatus('本地 Cookie 解析需要先登录 B站', 'error'); return false }
      connecting = true
      etDismissedKey = ''
      updateConnectButton()
      setMainStatus('正在连接…')
      try {
        const res = await fetch('/api/connect', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            serverUrl: server, user: userParam, cookie, resolveSource: source,
            insecure: $('insecureTls').checked
          })
        })
        const data = await res.json()
        if (!res.ok || !data.success) throw new Error(data.message || '连接失败')
        connected = true
        insecureDirty = false
        setMainStatus('已连接，在任意房间开启「CLI 高画质代理」即可使用', 'success')
        return true
      } catch (err) {
        connected = false
        setMainStatus(err.message, 'error')
        return false
      } finally {
        connecting = false
        updateConnectButton()
      }
    }
    async function disconnectNow() {
      try {
        const res = await fetch('/api/disconnect', { method: 'POST' })
        const data = await res.json()
        if (!res.ok || !data.success) throw new Error(data.message || '断开失败')
        connected = false
        setMainStatus('已断开连接', 'success')
      } catch (err) {
        setMainStatus(err.message, 'error')
      } finally {
        updateConnectButton()
      }
    }
    $('connectBtn').addEventListener('click', async () => {
      if (connected) await disconnectNow()
      else await connectNow()
    })
    $('insecureTls').addEventListener('change', () => {
      insecureDirty = true
      if (connected) setMainStatus('证书校验设置已修改，断开后重新连接即可生效', 'warn')
    })
    $('openAdvanced').addEventListener('click', () => show('advanced'))
    $('backFromAdvanced').addEventListener('click', () => show('main'))
    $('meshOpenBtn').addEventListener('click', () => { show('mesh'); refreshMesh() })
    $('backFromMesh').addEventListener('click', () => show('main'))

    // ---- EasyTier ----
    function applyMeshConfig(cfg) {
      if (!cfg) return
      if (cfg.networkName) $('meshName').value = cfg.networkName
      if (cfg.networkSecret) $('meshSecret').value = cfg.networkSecret
      if (cfg.peers && cfg.peers.length) $('meshPeers').value = cfg.peers.join('\n')
      if (cfg.hostVirtualIP) $('meshHostIP').value = cfg.hostVirtualIP
      if (cfg.hostPort) $('meshHostPort').value = String(cfg.hostPort)
      if (cfg.forwardPort) $('meshForwardPort').value = String(cfg.forwardPort)
    }
    function collectMeshConfig() {
      const peers = $('meshPeers').value.split(/\r?\n/).map((s) => s.trim()).filter(Boolean)
      return {
        networkName: $('meshName').value.trim(),
        networkSecret: $('meshSecret').value.trim(),
        peers: peers,
        hostVirtualIP: $('meshHostIP').value.trim(),
        hostPort: parseInt($('meshHostPort').value.trim() || '3333', 10),
        forwardPort: parseInt($('meshForwardPort').value.trim() || '0', 10) || 0
      }
    }
    async function parseInvite() {
      const text = $('inviteText').value.trim()
      if (!text) { setStatus($('meshStatus'), '请先粘贴入网说明', 'error'); return }
      try {
        const res = await fetch('/api/mesh/parse', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ text: text })
        })
        const data = await res.json()
        if (!res.ok || !data.success) throw new Error(data.message || '解析失败')
        applyMeshConfig(data.config)
        setStatus($('meshStatus'), '已解析入网说明，确认后点击「加入并连接」', 'success')
      } catch (err) {
        setStatus($('meshStatus'), err.message, 'error')
      }
    }
    $('parseInviteBtn').addEventListener('click', parseInvite)
    $('inviteText').addEventListener('blur', () => { if ($('inviteText').value.trim() && !$('meshName').value.trim()) parseInvite() })
    $('meshJoinBtn').addEventListener('click', async () => {
      const btn = $('meshJoinBtn')
      if (meshState && meshState.downloading) return
      if (meshState && meshState.available === false) {
        // 组件尚未下载时，这一页先只做「下载 EasyTier 组件」；下完再变成加入并连接。
        btn.disabled = true
        setStatus($('meshStatus'), '正在连接下载源…')
        try {
          const res = await fetch('/api/mesh/download', { method: 'POST' })
          const data = await res.json()
          if (!res.ok || !data.success) throw new Error(data.message || (data.status && data.status.message) || '下载启动失败')
          if (data.status) { meshState = data.status; renderMesh(data.status) }
          refreshMesh()
        } catch (err) {
          setStatus($('meshStatus'), err.message, 'error')
          btn.disabled = false
        }
        return
      }
      const cfg = collectMeshConfig()
      if (!cfg.networkName || !cfg.networkSecret) { setStatus($('meshStatus'), '请填写网络名称和网络密钥', 'error'); return }
      if (!cfg.hostVirtualIP) { setStatus($('meshStatus'), '请填写宿主虚拟 IP（或粘贴完整入网说明）', 'error'); return }
      meshAutoConnected = false
      btn.disabled = true
      setStatus($('meshStatus'), '正在准备 EasyTier…')
      try {
        const res = await fetch('/api/mesh/start', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(cfg)
        })
        const data = await res.json()
        if (!res.ok || !data.success) throw new Error(data.message || (data.status && data.status.message) || '启动失败')
        setStatus($('meshStatus'), '组网已启动，等待分配地址…')
        refreshMesh()
      } catch (err) {
        setStatus($('meshStatus'), err.message, 'error')
      } finally {
        btn.disabled = false
      }
    })
    $('meshStopBtn').addEventListener('click', async () => {
      try {
        await fetch('/api/mesh/stop', { method: 'POST' })
        meshAutoConnected = false
        refreshMesh()
      } catch (err) { setStatus($('meshStatus'), err.message, 'error') }
    })
    function renderMesh(status) {
      meshState = status || meshState
      $('meshStopBtn').classList.toggle('hidden', !(status && (status.state === 'running' || status.state === 'starting')))
      if (status && status.config) applyMeshConfig(status.config)
      let text = '', kind = ''
      if (status) {
        if (status.downloading) {
          text = '正在下载 EasyTier 组件 ' + (status.progress || 0) + '%'
        } else if (status.state === 'starting') {
          text = '正在启动 EasyTier 并加入网络…'
        } else if (status.state === 'running') {
          text = '已加入网络'
          if (status.virtualIp) text += ' · 本机虚拟 IP ' + status.virtualIp
          if (status.forwardPort) text += '\n转发端口 127.0.0.1:' + status.forwardPort + ' → ' + (status.target || '宿主')
          if (easytierHint && easytierHint.accessURL) text += '\n虚拟局域网访问地址 ' + easytierHint.accessURL
          if (status.peers && status.peers.length > 1) text += '\n已发现 ' + (status.peers.length - 1) + ' 个对端节点'
          kind = 'success'
          if (status.message) { text += '\n' + status.message; kind = 'warn' }
        } else if (status.state === 'error') {
          text = status.message || '组网启动失败'
          kind = 'error'
          if (guiMode && etDismissedKey) setMainStatus('EasyTier 连接失败：' + text, 'error')
        } else {
          text = status.message || (status.available === false ? '尚未下载 EasyTier 组件，点击上方按钮下载' : '未启动组网')
        }
      }
      setStatus($('meshStatus'), text, kind)
      const downloading = !!(status && status.downloading)
      const missing = !!(status && status.available === false)
      if (downloading) $('meshJoinBtn').textContent = '下载中 ' + (status.progress || 0) + '%'
      else if (missing) $('meshJoinBtn').textContent = '下载 EasyTier 组件'
      else $('meshJoinBtn').textContent = status && status.state === 'running' ? '重新加入' : '加入并连接'
      $('meshJoinBtn').disabled = downloading
      if (status && status.state === 'running' && status.forwardPort) {
        const scheme = (status.config && status.config.scheme) || 'http'
        $('meshForwardPort').value = String(status.forwardPort)
        $('server').value = scheme + '://127.0.0.1:' + status.forwardPort
        if (scheme === 'https') $('insecureTls').checked = true
        if (!meshAutoConnected) {
          meshAutoConnected = true
          // 页面加载晚于自动连接时 connected 已为 true，不能用「正在连接服务器…」覆盖真实状态
          if (!connected) setMainStatus('EasyTier 已就绪，正在连接服务器…')
        }
        refreshConnectionState()
      }
      updateConnectButton()
    }
    let meshPollTimer = null
    let meshRefreshing = false
    async function refreshMesh() {
      if (meshRefreshing) return
      meshRefreshing = true
      try {
        const res = await fetch('/api/mesh/status')
        const data = await res.json()
        if (data.status) {
          meshState = data.status
          renderMesh(data.status)
        }
      } catch (e) {}
      finally { meshRefreshing = false }
      if (meshPollTimer) clearTimeout(meshPollTimer)
      if (meshState && (meshState.state === 'running' || meshState.state === 'starting' || meshState.downloading)) {
        meshPollTimer = setTimeout(refreshMesh, 1200)
      }
    }
    function hintKey(hint) {
      if (!hint || !hint.ready) return ''
      return [hint.networkName || '', hint.hostVirtualIP || '', hint.hostPort || 0, hint.scheme || ''].join('|')
    }
    function showEasytierModal(hint) {
      const scheme = hint.scheme || 'http'
      $('etAccessUrl').textContent = hint.accessURL || (scheme + '://' + hint.hostVirtualIP + ':' + hint.hostPort + '/')
      setStatus($('etModalStatus'), '', '')
      $('easytierModal').classList.remove('hidden')
      scheduleWindowHeight()
    }
    function hideEasytierModal() {
      if ($('easytierModal').classList.contains('hidden')) return
      $('easytierModal').classList.add('hidden')
      scheduleWindowHeight()
    }
    function maybeShowEasytierModal() {
      // 弹窗只在 CLI 的 Windows GUI 界面出现；浏览器/无窗口模式保持原流程
      if (!guiMode || !connected || usingEasytier || etJoinBusy) return
      if (!easytierHint || !easytierHint.ready) return
      const key = hintKey(easytierHint)
      if (!key || key === etDismissedKey) return
      if (!$('easytierModal').classList.contains('hidden') && etModalKey === key) return
      etModalKey = key
      showEasytierModal(easytierHint)
    }
    function applyConfigData(data) {
      const wasConnected = connected
      const wasUsingEasytier = usingEasytier
      connecting = !!data.connecting
      guiMode = !!data.gui
      usingEasytier = !!data.usingEasytier
      easytierHint = data.easytier && data.easytier.ready ? data.easytier : null
      if (typeof data.insecure === 'boolean' && (!insecureDirty || data.insecure === $('insecureTls').checked)) {
        $('insecureTls').checked = data.insecure
        insecureDirty = false
      }
      connected = !!data.connected
      // 线路切换到 EasyTier 时即使连接状态一直是 true，也要刷新提示文案
      if (connected && (!wasConnected || (usingEasytier && !wasUsingEasytier))) {
        setMainStatus(usingEasytier ? '已通过 EasyTier 直连服务器，不再经过 Cloudflare' : '已连接服务器', 'success')
      }
      if (usingEasytier) hideEasytierModal()
      else maybeShowEasytierModal()
      updateConnectButton()
    }
    async function refreshConnectionState() {
      try {
        const res = await fetch('/api/config')
        const data = await res.json()
        applyConfigData(data)
      } catch (e) {}
    }
    async function pollConfigLoop() {
      await refreshConnectionState()
      if (configPollTimer) clearTimeout(configPollTimer)
      configPollTimer = setTimeout(pollConfigLoop, 1800)
    }
    $('etCancelBtn').addEventListener('click', () => {
      etDismissedKey = etModalKey || hintKey(easytierHint)
      hideEasytierModal()
      setMainStatus('已继续使用当前服务器地址；之后可在「EasyTier 连接」里手动加入', 'warn')
    })
    $('etJoinBtn').addEventListener('click', async () => {
      if (etJoinBusy) return
      etJoinBusy = true
      const btn = $('etJoinBtn')
      btn.disabled = true
      btn.textContent = '正在连接…'
      setStatus($('etModalStatus'), '正在启动 EasyTier 并加入服务端网络…', '')
      try {
        const res = await fetch('/api/easytier/join', { method: 'POST' })
        const data = await res.json()
        if (!res.ok || !data.success) throw new Error(data.message || '启动 EasyTier 失败')
        // 同一条提示在本轮连接里不再重复弹出；组网就绪后会自动切换地址
        etDismissedKey = etModalKey || hintKey(easytierHint)
        hideEasytierModal()
        setMainStatus('正在加入 EasyTier 网络，就绪后会自动切换并连接服务器…')
        refreshMesh()
        refreshConnectionState()
      } catch (err) {
        setStatus($('etModalStatus'), err.message, 'error')
      } finally {
        etJoinBusy = false
        btn.disabled = false
        btn.textContent = '一键连接'
      }
    })

    // 状态文字、进度条、二维码等动态内容出现时同步窗口高度。
    if (window.ResizeObserver) {
      const appEl = document.querySelector('.app')
      if (appEl) new ResizeObserver(() => scheduleWindowHeight()).observe(appEl)
    }

    // ---- 初始化 ----
    if (params.get('server')) $('server').value = params.get('server')
    scheduleWindowHeight()
    fetch('/api/config')
      .then((r) => r.json())
      .then((data) => {
        setSource((data.config && data.config.resolveSource) || 'host')
        if (data.config) {
          if (data.config.serverUrl && !$('server').value) $('server').value = data.config.serverUrl
          if (data.config.user && !userParam) userParam = data.config.user
          if (data.config.cookie) {
            $('cookie').value = data.config.cookie
            updateCookieState(data.cookieValid, data.userInfo && data.userInfo.name)
          }
        }
        if (data.port) $('portText').textContent = String(data.port)
        applyConfigData(data)
        if (connected) setMainStatus(usingEasytier ? '已通过 EasyTier 直连服务器，不再经过 Cloudflare' : '已连接服务器', 'success')
        else if (connecting) setMainStatus('正在连接…')
        refreshMesh()
        pollConfigLoop()
      })
      .catch(() => { updateConnectButton(); pollConfigLoop() })
  </script>
</body>
</html>`
