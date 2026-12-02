<script>
  import { onMount, onDestroy, tick } from 'svelte'
  import {
    GetAppInfo,
    OpenAuthorGitHub,
    GetConfig,
    SaveConfig,
    GetStatus,
    Connect,
    Disconnect,
    SwitchCore,
    GetPeers,
    SyncPeers,
    ProbeServerLatency,
    GetPingSnapshot,
    PingSingle,
    StartContinuousPing,
    StopContinuousPing,
    ExportShareToken,
    ImportShareToken,
    GetTAPStatus,
    InstallTAPDriver,
    RepairTAPDriver,
    UninstallTAPDriver,
    ListAdapters,
    SetAdapterMetric,
    DetectNAT,
    TestPortAndBandwidth,
    SelectGameExe,
    LaunchGameBound,
    CheckFirewall,
    AllowFirewall,
    GetRecentLogs,
    ClearLogs,
    OpenLogDir,
    MinimizeWindow,
    RequestClose,
    HideToTray,
    ExitAll,
  } from '../wailsjs/go/main/App.js'
  import { EventsOn } from '../wailsjs/runtime/runtime.js'

  const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
  const nextFrame = () => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
  const isIPv4 = (s) => typeof s === 'string' && /^\d{1,3}(\.\d{1,3}){3}$/.test(s.trim())

  let appInfo = $state({
    name: 'N2N 边缘节点',
    version: '2.2.0',
    author: 'M_DaShu',
    github_url: 'https://github.com/DaShulsc/n2n-edge',
    v3_version: '3.1.1',
    n2n6_version: '2.3_7.8',
    base_dir: '',
  })

  let cfg = $state({
    active_core: 'v3',
    saved_servers: [{ host: '127.0.0.1:7654', note: '本机自建超级节点' }],
    v3: {
      server: '127.0.0.1:7654',
      community: 'mynetwork',
      key: '',
      cipher: 'A4',
      ip_mode: 'auto',
      static_ip: '10.128.255.10',
      skip_ip_check: false,
      nickname: 'DaShu-PC',
      multicast: true,
      force_relay: false,
      packet_fwd: false,
      header_enc: false,
      compress: '',
      adapter_name: '',
      mtu: 1380,
      local_port: 0,
      mgmt_port: 5647,
      extra_args: '',
    },
    n2n6: {
      server: '127.0.0.1:7654',
      backup_server: '',
      community: 'mynetwork',
      key: '',
      cipher: 'A4',
      ip_mode: 'auto',
      static_ip: '10.64.0.8',
      skip_ip_check: false,
      gaming_mode: true,
      ws_mode: false,
      relay_stance: 2,
      server_token: '',
      ip_stack: 'dual',
      multicast: true,
      packet_fwd: false,
      custom_route: '',
      adapter_name: '',
      local_port: 0,
      mgmt_port: 5664,
      extra_args: '',
    },
    broadcast_enabled: true,
    auto_metric_1: true,
    close_action: 'ask',
    theme: 'dark',
    log_level: 'INFO',
    log_max_size_mb: 10,
    log_max_backups: 5,
  })

  let status = $state({
    state: 'disconnected',
    core: 'v3',
    pid: 0,
    virtual_ip: '',
    server: '127.0.0.1:7654',
    community: 'mynetwork',
    version: '3.1.1',
    last_error: '',
    broadcast: true,
    uptime_sec: 0,
  })

  let tapStatus = $state({
    installed: true,
    running: true,
    adapter_name: '',
    description: 'TAP-Windows Adapter V9',
    guid: '',
    mac: '',
    ipv4: '',
    metric: 1,
    driver_ver: '9.24.6.601',
    status_text: '正在检测虚拟网卡环境…',
  })
  let tapInstalling = $state(false)
  let tapActionBusy = $state(false)
  let tapActionMsg = $state('')

  let peers = $state([])
  let srvLatency = $state(0)
  let srvMenuOpen = $state(false)
  let newSrvNote = $state('')
  let toolboxOpen = $state(false)

  // Decoupled themeCore (pill thumb + aura) and visualCore (form content) for 60fps zero-jank switching
  let themeCore = $state('v3')
  let visualCore = $state('v3')
  let switching = $state(false)
  let stageOut = $state(false)
  let stageAnim = $state('')
  let showHandoff = $state(false)
  let handoffStep = $state(0)
  let handoffFrom = $state('')
  let handoffTo = $state('')
  let waveKey = $state(0)
  let waveActive = $state(false)

  // Quick Ping state
  let pingTarget = $state('127.0.0.1')
  let pingSnap = $state({
    target: '127.0.0.1',
    running: false,
    history: [],
    lines: ['提示：点击左侧队友或输入虚拟 IP 即可检测连通性'],
    avg_ms: 0,
    min_ms: 0,
    loss_pct: 0,
  })
  let pingConsoleEl = $state(null)

  // Modals
  let activeModal = $state('') // '' | 'feat' | 'advanced' | 'share' | 'broadcast' | 'metric' | 'nat' | 'tap' | 'iperf' | 'bindip' | 'logs'
  let activeFeatKey = $state('')
  let shareTokenStr = $state('')
  let shareCopied = $state(false)
  let importTokenInput = $state('')
  let importMsg = $state('')
  let needReconnectHint = $state(false)

  // Toolbox modal data
  let adapters = $state([])
  let natRes = $state({ nat_type: '点击下方按钮开始 STUN 检测', public_addr: '-', local_addr: '-', advice: '检测本机圆锥型 / 对称型 NAT，评估 P2P 打洞成功率' })
  let stunSrv = $state('stun.miwifi.com:3478')
  let natBusy = $state(false)
  let speedPort = $state(25565)
  let speedBusy = $state(false)
  let speedRes = $state({ port_detail: '输入目标队友虚拟 IP 与游戏端口（如 MC 25565）后点击开始测试', speed_detail: '' })
  let gameExePath = $state('')
  let bindMsg = $state('')
  let fwStatus = $state({ allowed: false, detail: '检测中...' })
  let logs = $state([])

  // Close & Exit modals
  let showCloseModal = $state(false)
  let rememberClose = $state(false)
  let exitStep = $state(-1)
  const exitSteps = [
    '断开并停止 edge 组网进程',
    '等待进程完全退出并释放 TAP 虚拟网卡',
    '关闭 Job Object 并清理广播路由',
    '停止同组轮询与 Ping 后台线程',
    '移除系统托盘，刷新日志并关闭文件',
    '退出程序',
  ]

  const unsubs = []

  function applyTheme(t) {
    document.documentElement.classList.toggle('light', t === 'light')
  }

  async function probeCurrentServer() {
    const host = visualCore === 'n2n6' ? cfg.n2n6.server : cfg.v3.server
    try {
      const ms = await ProbeServerLatency(host)
      srvLatency = ms > 0 ? ms : 0
    } catch {}
  }

  onMount(async () => {
    try {
      const [info, c, st, pr, ps, recent, tapSt] = await Promise.all([
        GetAppInfo(),
        GetConfig(),
        GetStatus(),
        GetPeers(),
        GetPingSnapshot(),
        GetRecentLogs(),
        GetTAPStatus(),
      ])
      appInfo = info
      cfg = c
      const initCore = c.active_core || 'v3'
      themeCore = initCore
      visualCore = initCore
      applyTheme(c.theme)
      status = st
      peers = pr || []
      if (ps && ps.lines && ps.lines.length) pingSnap = ps
      logs = recent || []
      if (tapSt) tapStatus = tapSt

      // Defer background server latency ping so first interaction is 100% smooth
      setTimeout(() => probeCurrentServer(), 650)
    } catch (e) {
      console.error(e)
    }

    unsubs.push(
      EventsOn('edge:state', (st) => {
        status = st
        if (st.state === 'disconnected' || st.state === 'connecting') {
          needReconnectHint = false
        }
        if (!switching && st.core) {
          themeCore = st.core
          visualCore = st.core
        }
      }),
      EventsOn('tap:status', (st) => {
        if (st) tapStatus = st
      }),
      EventsOn('tap:installing', (flag) => {
        tapInstalling = !!flag
      }),
      EventsOn('peers:update', (list) => {
        peers = list || []
        if (peers.length > 0 && (pingTarget === '127.0.0.1' || !isIPv4(pingTarget))) {
          const validPeer = peers.find((p) => isIPv4(p.ip4addr))
          if (validPeer) pingTarget = validPeer.ip4addr
        }
      }),
      EventsOn('ping:update', async (snap) => {
        pingSnap = snap
        await tick()
        if (pingConsoleEl) pingConsoleEl.scrollTop = pingConsoleEl.scrollHeight
      }),
      EventsOn('core:switch-step', (step) => {
        handoffStep = step
      }),
      EventsOn('logs:batch', (batch) => {
        if (!batch || !batch.length) return
        const seen = new Set(logs.map((x) => x.id))
        const fresh = batch.filter((x) => x && !seen.has(x.id))
        if (!fresh.length) return
        const next = logs.concat(fresh)
        logs = next.length > 500 ? next.slice(next.length - 500) : next
      }),
      EventsOn('app:close-requested', () => {
        rememberClose = false
        showCloseModal = true
      }),
      EventsOn('app:exit-step', (step) => {
        showCloseModal = false
        exitStep = step
      })
    )
  })

  onDestroy(() => {
    unsubs.forEach((fn) => fn && fn())
  })

  async function saveCfg(markConnDirty = true) {
    try {
      if (visualCore === 'n2n6') {
        cfg.v3.server = cfg.n2n6.server
        cfg.v3.community = cfg.n2n6.community
      } else {
        cfg.n2n6.server = cfg.v3.server
        cfg.n2n6.community = cfg.v3.community
      }
      cfg = await SaveConfig(cfg)
      applyTheme(cfg.theme)
      if (markConnDirty && (status.state === 'connected' || status.state === 'connecting')) {
        needReconnectHint = true
      }
    } catch {}
  }

  function toggleTheme() {
    cfg.theme = cfg.theme === 'light' ? 'dark' : 'light'
    saveCfg(false)
  }

  // 60FPS Pure-GPU Choreographed Dual-Core Switch
  async function handleSwitchCore(targetCore) {
    if (switching || targetCore === themeCore) return
    switching = true
    toolboxOpen = false
    srvMenuOpen = false
    const wasConn = status.state === 'connected' || status.state === 'connecting'
    const dir = targetCore === 'n2n6' ? 'right' : 'left'

    // Phase 1: Immediately slide top pill & crossfade pre-composited background aura,
    // while fading out current stage WITHOUT mutating form DOM on the first frame.
    themeCore = targetCore
    stageAnim = ''
    stageOut = true
    waveActive = false
    waveKey += 1
    await tick()
    waveActive = true

    if (!wasConn) {
      // Fast path when disconnected: fire backend persistence asynchronously without blocking animation frames
      const bgSwitch = SwitchCore(targetCore).catch(() => {})
      await sleep(130)

      // Swap form content while invisible at trough of fade-out
      cfg.active_core = targetCore
      visualCore = targetCore
      status.core = targetCore
      await nextFrame()

      // Phase 3: Smooth GPU slide-in
      stageOut = false
      stageAnim = dir === 'right' ? 'stage-in-right' : 'stage-in-left'
      switching = false

      setTimeout(async () => {
        stageAnim = ''
        await bgSwitch
        probeCurrentServer()
      }, 240)
      return
    }

      //Connected path: display 3-step live process handoff card while stopping old core & starting new core
    handoffFrom = visualCore === 'n2n6' ? 'n2n6 双栈' : 'n2n v3 标准'
    handoffTo = targetCore === 'n2n6' ? 'n2n6 双栈内核' : 'n2n v3 标准内核'
    handoffStep = 0
    await sleep(140)
    showHandoff = true

    const t0 = Date.now()
    let switchErr = ''
    try {
      await SwitchCore(targetCore)
    } catch (e) {
      switchErr = typeof e === 'string' ? e : (e && e.message) ? e.message : ''
      console.error(e)
    }

    const elapsed = Date.now() - t0
    if (elapsed < 600) await sleep(600 - elapsed)
    handoffStep = 3
    await sleep(150)
    showHandoff = false
    await sleep(150)

    try {
      const [c, st, pr] = await Promise.all([GetConfig(), GetStatus(), GetPeers()])
      cfg = c
      themeCore = c.active_core
      visualCore = c.active_core
      if (switchErr && !st.last_error) {
        st.last_error = switchErr
      }
      status = st
      peers = pr || []
    } catch {}

    await nextFrame()
    stageOut = false
    stageAnim = dir === 'right' ? 'stage-in-right' : 'stage-in-left'
    switching = false
    setTimeout(() => {
      stageAnim = ''
      probeCurrentServer()
    }, 240)
  }

  async function toggleConnect() {
    if (switching || status.state === 'stopping') return
    if (status.state === 'connected' || status.state === 'connecting') {
      needReconnectHint = false
      await Disconnect()
    } else {
      await saveCfg(false)
      try {
        await Connect()
      } catch (e) {
        const errMsg = typeof e === 'string' ? e : (e && e.message) ? e.message : ''
        status = await GetStatus()
        if (errMsg && !status.last_error) {
          status.last_error = errMsg
        }
      }
      tapStatus = await GetTAPStatus()
    }
  }

  async function handleSyncPeers() {
    peers = await SyncPeers()
  }

  async function quickPing(ip) {
    if (!isIPv4(ip)) return
    pingTarget = ip
    await PingSingle(ip)
  }

  async function handlePingBtn() {
    if (!pingTarget.trim()) return
    await PingSingle(pingTarget.trim())
  }

  async function handleContinuousBtn() {
    if (pingSnap.running) {
      pingSnap = await StopContinuousPing()
    } else if (pingTarget.trim()) {
      await StartContinuousPing(pingTarget.trim())
    }
  }

  // Server bookmarks (shared across both v3 & n2n6 modes)
  function pickServer(host) {
    cfg.v3.server = host
    cfg.n2n6.server = host
    srvMenuOpen = false
    saveCfg()
    probeCurrentServer()
  }

  function quickSaveServer(e) {
    e.stopPropagation()
    const h = (visualCore === 'n2n6' ? cfg.n2n6.server : cfg.v3.server || '').trim()
    if (!h) return
    if (!cfg.saved_servers.some((x) => x.host === h)) {
      cfg.saved_servers = [{ host: h, note: '常用服务器' }, ...cfg.saved_servers]
      saveCfg(false)
    }
    srvMenuOpen = true
  }

  function addServerWithNote() {
    const h = (visualCore === 'n2n6' ? cfg.n2n6.server : cfg.v3.server || '').trim()
    if (!h) return
    const note = newSrvNote.trim() || '常用服务器'
    const idx = cfg.saved_servers.findIndex((x) => x.host === h)
    if (idx >= 0) {
      cfg.saved_servers[idx].note = note
    } else {
      cfg.saved_servers = [{ host: h, note }, ...cfg.saved_servers]
    }
    newSrvNote = ''
    saveCfg(false)
  }

  function delServer(e, idx) {
    e.stopPropagation()
    cfg.saved_servers = cfg.saved_servers.filter((_, i) => i !== idx)
    saveCfg(false)
  }

  // Feature explanation modal
  const featDefs = {
    n6_gaming: {
      title: '🎮 游戏主动打洞模式',
      desc: '默认情况下，节点之间只有产生流量时才会临时尝试打洞。开启此功能后，一加入房间就会主动对组内所有在线队友发起 P2P 握手探测，提前建立直连通道，大幅减少刚进游戏时的卡顿与搜不到房问题。',
      tip: '推荐：所有局域网联机游戏保持开启。',
      isOn: () => cfg.n2n6.gaming_mode,
      toggle: () => { cfg.n2n6.gaming_mode = !cfg.n2n6.gaming_mode; saveCfg() },
    },
    n6_ws: {
      title: '🌐 WebSocket 穿透模式',
      desc: '当你在校园网、公司内网或运营商对 UDP 流量做了严格封锁/限流，导致常规 UDP 完全连不上服务器时，开启此项会将所有流量通过 TCP / WebSocket 协议经服务器中转穿透。',
      tip: '注意：开启后不再走 UDP 直连，正常家用宽带建议关闭以获得最低延迟。',
      isOn: () => cfg.n2n6.ws_mode,
      toggle: () => { cfg.n2n6.ws_mode = !cfg.n2n6.ws_mode; saveCfg() },
    },
    n6_relay: {
      title: '🔄 队友互助中继',
      desc: '当房间内某两位队友因为对称型 NAT 无法直接打洞时，允许网络条件好（如拥有公网 IPv6 或圆锥型 NAT）的队友自动帮他们接力中转数据，比绕行远端服务器延迟更低。',
      tip: '推荐：保持开启，提升全组联机连通率。',
      isOn: () => cfg.n2n6.relay_stance === 2,
      toggle: () => { cfg.n2n6.relay_stance = cfg.n2n6.relay_stance === 2 ? 0 : 2; saveCfg() },
    },
    n6_token: {
      title: '🔑 服务器接入令牌',
      desc: '如果连接的 n2n6 超级节点服务器开启了客户端接入验证（防陌生人白嫖节点），请在此填入服务器管理员提供的接入令牌；普通公开服务器留空即可。',
      tip: '与配套服务器端 n2n6 设置里的「客户端接入令牌 (-E)」一一对应。',
      hasInput: true,
      inputLabel: '接入令牌密钥',
      inputPlaceholder: '输入服务器接入令牌（留空则关闭）…',
      getVal: () => cfg.n2n6.server_token,
      setVal: (v) => { cfg.n2n6.server_token = v.trim(); saveCfg() },
      isOn: () => !!cfg.n2n6.server_token,
      toggle: () => { cfg.n2n6.server_token = cfg.n2n6.server_token ? '' : 'my-token'; saveCfg() },
    },
    v3_mcast: {
      title: '📡 局域网多播与广播支持',
      desc: '绝大多数局域网联机游戏（如《我的世界》《红警》《魔兽争霸》《星际》）需要通过多播与广播数据包在局域网内宣告房间。关闭此项会导致能 Ping 通队友但在游戏列表看不到房间。',
      tip: '推荐：联机游戏必开（默认开启）。',
      isOn: () => cfg.v3.multicast,
      toggle: () => { cfg.v3.multicast = !cfg.v3.multicast; saveCfg() },
    },
    v3_relay: {
      title: '🔄 强制服务器中转',
      desc: '当双方网络环境极差（如均为严格对称型 Symmetric NAT）导致 P2P 打洞反复失败或 Ping 不通时，开启此项会跳过打洞，强制所有数据统一走超级节点服务器中转。',
      tip: '注意：平时建议关闭以优先享受 P2P 低延迟直连；仅在打洞失败 Ping 不通时开启。',
      isOn: () => cfg.v3.force_relay,
      toggle: () => { cfg.v3.force_relay = !cfg.v3.force_relay; saveCfg() },
    },
    v3_nick: {
      title: '🏷️ 房间显示昵称',
      desc: '设置你的设备备注昵称后，同组队友在「同组当前在线」列表以及服务器管理后台中都能直接看到你的名字，方便联机时认人。',
      tip: '建议使用英文、数字或短横线。',
      hasInput: true,
      inputLabel: '我的房间昵称',
      inputPlaceholder: '如 DaShu-PC',
      getVal: () => cfg.v3.nickname,
      setVal: (v) => { cfg.v3.nickname = v.trim(); saveCfg() },
      isOn: () => !!cfg.v3.nickname,
      toggle: () => { cfg.v3.nickname = cfg.v3.nickname ? '' : 'DaShu-PC'; saveCfg() },
    },
  }

  function openFeature(key) {
    toolboxOpen = false
    srvMenuOpen = false
    activeFeatKey = key
    activeModal = 'feat'
  }

  async function openToolModal(kind) {
    toolboxOpen = false
    srvMenuOpen = false
    activeModal = kind
    if (kind === 'share') {
      await saveCfg(false)
      shareTokenStr = await ExportShareToken()
      shareCopied = false
      importTokenInput = ''
      importMsg = ''
    } else if (kind === 'tap') {
      tapActionMsg = ''
      tapStatus = await GetTAPStatus()
    } else if (kind === 'metric') {
      adapters = (await ListAdapters()) || []
    } else if (kind === 'logs') {
      fwStatus = await CheckFirewall()
      logs = (await GetRecentLogs()) || []
    }
  }

  async function copyShareToken() {
    if (!shareTokenStr) return
    try {
      await navigator.clipboard.writeText(shareTokenStr)
    } catch {
      const ta = document.createElement('textarea')
      ta.value = shareTokenStr
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      try { document.execCommand('copy') } catch {}
      document.body.removeChild(ta)
    }
    shareCopied = true
    setTimeout(() => { shareCopied = false }, 2000)
  }

  async function handleTAPAction(action) {
    if (tapActionBusy) return
    tapActionBusy = true
    if (action === 'install') {
      tapActionMsg = '⏳ 正在为您自动安装并启用 TAP-Windows V9 虚拟网卡，请稍候…'
    } else if (action === 'repair') {
      tapActionMsg = '⏳ 正在清理旧驱动并为您重新安装修复虚拟网卡环境，请稍候…'
    } else {
      tapActionMsg = '⏳ 正在卸载移除系统中的 TAP 虚拟网卡，请稍候…'
    }
    try {
      let res
      if (action === 'install') {
        res = await InstallTAPDriver()
        tapActionMsg = '✓ 虚拟网卡安装完成，环境已就绪，现在可以直接启动组网！'
      } else if (action === 'repair') {
        res = await RepairTAPDriver()
        tapActionMsg = '✓ 虚拟网卡已成功修复并重置最高优先级 (跃点数=1)，环境已就绪！'
      } else {
        res = await UninstallTAPDriver()
        tapActionMsg = '✓ 已从系统中彻底卸载 TAP 虚拟网卡（下次启动或点击一键安装可随时恢复）'
      }
      if (res) tapStatus = res
    } catch (e) {
      tapActionMsg = '✕ 操作未完成：' + String(e)
      tapStatus = await GetTAPStatus()
    } finally {
      tapActionBusy = false
    }
  }

  async function handleImportToken() {
    if (!importTokenInput.trim()) return
    try {
      cfg = await ImportShareToken(importTokenInput.trim())
      status = await GetStatus()
      themeCore = cfg.active_core
      visualCore = cfg.active_core
      needReconnectHint = false
      shareTokenStr = await ExportShareToken()
      importMsg = '✓ 已成功导入房间配置，点击「启动组网」即可加入！'
      probeCurrentServer()
    } catch (e) {
      importMsg = '✕ ' + String(e)
    }
  }

  async function handleSetMetric(m) {
    try {
      await SetAdapterMetric('', m)
      cfg.auto_metric_1 = m === 1
      await saveCfg(false)
      adapters = (await ListAdapters()) || []
    } catch {}
  }

  async function handleDetectNAT() {
    natBusy = true
    try {
      natRes = await DetectNAT(stunSrv)
    } finally {
      natBusy = false
    }
  }

  async function handleSpeedTest() {
    speedBusy = true
    try {
      speedRes = await TestPortAndBandwidth(pingTarget, +speedPort)
    } finally {
      speedBusy = false
    }
  }

  async function handleBrowseGame() {
    const p = await SelectGameExe()
    if (p) gameExePath = p
  }

  async function handleLaunchGame() {
    bindMsg = ''
    try {
      bindMsg = '✓ ' + (await LaunchGameBound(gameExePath))
    } catch (e) {
      bindMsg = '✕ ' + String(e)
    }
  }

  async function handleAllowFw() {
    try {
      fwStatus = await AllowFirewall()
    } catch {}
  }

  async function pickClose(action) {
    showCloseModal = false
    if (rememberClose) {
      cfg.close_action = action
      await saveCfg(false)
    }
    if (action === 'tray') {
      await HideToTray()
    } else {
      exitStep = 0
      await ExitAll()
    }
  }

  let isThemeN6 = $derived(themeCore === 'n2n6')
  let isN6 = $derived(visualCore === 'n2n6')
  let isConnected = $derived(status.state === 'connected')
  let isConnecting = $derived(status.state === 'connecting')
  let isBusy = $derived(switching || status.state === 'connecting' || status.state === 'stopping')
  let isConnectBtnDisabled = $derived(switching || status.state === 'stopping')
  let curFeat = $derived(featDefs[activeFeatKey])
  let tapReady = $derived(tapStatus.installed && tapStatus.running)
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="app-shell {isThemeN6 ? 'core-n2n6' : ''}" onclick={() => { toolboxOpen = false; srvMenuOpen = false }}>
  <div class="aura aura-v3"></div>
  <div class="aura aura-n2n6"></div>

  <div class="wave-layer">
    {#key waveKey}
      <div class="wave-ring {waveActive ? 'fire' : ''}"></div>
    {/key}
  </div>

  <!-- 顶部标题栏 (44px) -->
  <header class="titlebar">
    <div style="display:flex;align-items:center;gap:8px;">
      <div class="logo-box">
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4">
          <path d="M12 2L2 7l10 5 10-5-10-5zM2 17l10 5 10-5M2 12l10 5 10-5" />
        </svg>
      </div>
      <span style="font-size:13px;font-weight:600;letter-spacing:0.2px;">{appInfo.name}</span>
      <button class="author-badge no-drag" onclick={() => OpenAuthorGitHub()} title="访问 GitHub: DaShulsc/n2n-edge">
        <span class="author-star">✦</span>
        <span>{appInfo.author}</span>
      </button>
    </div>

    <!-- 居中醒目双核切换胶囊 -->
    <div style="flex:1;display:flex;justify-content:center;">
      <div class="core-switch no-drag {switching ? 'locked' : ''}" role="tablist">
        <div class="core-thumb"></div>
        <button class="core-opt {!isThemeN6 ? 'active' : ''}" onclick={() => handleSwitchCore('v3')}>
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <circle cx="12" cy="12" r="9" /><path d="M12 7v5l3 3" />
          </svg>
          <span>n2n v3 标准</span>
        </button>
        <button class="core-opt {isThemeN6 ? 'active' : ''}" onclick={() => handleSwitchCore('n2n6')}>
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <path d="M13 2L3 14h9l-1 8 10-12h-9l1-8z" />
          </svg>
          <span>n2n6 双栈</span>
        </button>
      </div>
    </div>

    <!-- 右侧操作区 -->
    <div class="no-drag" style="display:flex;align-items:center;gap:6px;">
      <button class="btn-soft" style="height:28px;padding:0 10px;border-radius:8px;font-size:11.5px;display:flex;align-items:center;gap:4px;" onclick={(e) => { e.stopPropagation(); openToolModal('advanced') }}>
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
          <circle cx="12" cy="12" r="3" />
          <path d="M19.4 15a1.7 1.7 0 00.3 1.8l.1.1a2 2 0 11-2.8 2.8l-.1-.1a1.7 1.7 0 00-1.8-.3 1.7 1.7 0 00-1 1.5V21a2 2 0 11-4 0v-.1a1.7 1.7 0 00-1.1-1.5 1.7 1.7 0 00-1.8.3l-.1.1a2 2 0 11-2.8-2.8l.1-.1a1.7 1.7 0 00.3-1.8 1.7 1.7 0 00-1.5-1H3a2 2 0 110-4h.1a1.7 1.7 0 001.5-1.1 1.7 1.7 0 00-.3-1.8l-.1-.1a2 2 0 112.8-2.8l.1.1a1.7 1.7 0 001.8.3H9a1.7 1.7 0 001-1.5V3a2 2 0 114 0v.1a1.7 1.7 0 001 1.5 1.7 1.7 0 001.8-.3l.1-.1a2 2 0 112.8 2.8l-.1.1a1.7 1.7 0 00-.3 1.8V9a1.7 1.7 0 001.5 1H21a2 2 0 110 4h-.1a1.7 1.7 0 00-1.5 1z" />
        </svg>
        <span>高级</span>
      </button>

      <button
        class="btn-soft"
        style="height:28px;padding:0 10px;border-radius:8px;font-size:11.5px;font-weight:500;display:flex;align-items:center;gap:4px;border-color:rgba(var(--acc-rgb),0.38);background:rgba(var(--acc-rgb),0.1);"
        onclick={(e) => { e.stopPropagation(); srvMenuOpen = false; toolboxOpen = !toolboxOpen }}
      >
        <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="var(--acc)" stroke-width="2">
          <path d="M14.7 6.3a1 1 0 000 1.4l1.6 1.6a1 1 0 001.4 0l3.77-3.77a6 6 0 01-7.94 7.94l-6.91 6.91a2.12 2.12 0 01-3-3l6.91-6.91a6 6 0 017.94-7.94l-3.76 3.76z" />
        </svg>
        <span>工具箱</span>
        <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2"><path d="M6 9l6 6 6-6" /></svg>
      </button>

      <button class="tb-btn" onclick={toggleTheme} title="切换深浅主题">
        <svg width="13.5" height="13.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M21 12.8A9 9 0 1111.2 3a7 7 0 009.8 9.8z" /></svg>
      </button>
      <button class="tb-btn" onclick={() => MinimizeWindow()} title="最小化">
        <svg width="9" height="9"><path d="M0 4.5h9" stroke="currentColor" /></svg>
      </button>
      <button class="tb-btn close" onclick={() => RequestClose()} title="关闭">
        <svg width="9" height="9"><path d="M0 0l9 9M9 0L0 9" stroke="currentColor" /></svg>
      </button>
    </div>

    <!-- 工具箱下拉菜单 -->
    {#if toolboxOpen}
      <div class="toolbox-menu no-drag" onclick={(e) => e.stopPropagation()}>
        <button class="tool-item" onclick={() => openToolModal('broadcast')}>
          <div class="tool-icon">📡</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;display:flex;justify-content:space-between;">
              <span>局域网广播转发 (WinIPBroadcast)</span>
              <span style="font-size:10px;padding:1px 6px;border-radius:4px;background:{cfg.broadcast_enabled ? 'rgba(52,211,153,0.15)' : 'var(--hover)'};color:{cfg.broadcast_enabled ? 'var(--ok)' : 'var(--mute)'};">
                {cfg.broadcast_enabled ? '已开' : '已关'}
              </span>
            </div>
            <div class="mute" style="font-size:10.5px;">解决游戏能 Ping 通但列表搜不到房间</div>
          </div>
        </button>
        <button class="tool-item" onclick={() => openToolModal('metric')}>
          <div class="tool-icon">⚡</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;display:flex;justify-content:space-between;">
              <span>虚拟网卡跃点数 (优先级)</span>
              <span class="mono" style="font-size:10px;padding:1px 6px;border-radius:4px;background:rgba(var(--acc-rgb),0.15);color:var(--acc);">
                {cfg.auto_metric_1 ? '跃点=1' : '自动'}
              </span>
            </div>
            <div class="mute" style="font-size:10.5px;">一键设为 1 最高优先级，防多网卡冲突</div>
          </div>
        </button>
        <button class="tool-item" onclick={() => openToolModal('nat')}>
          <div class="tool-icon">🔍</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;">NAT 类型检测器 (STUN)</div>
            <div class="mute" style="font-size:10.5px;">检测圆锥型 / 对称型 NAT，评估直连率</div>
          </div>
        </button>
        <button class="tool-item" onclick={() => openToolModal('tap')}>
          <div class="tool-icon">🔌</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;display:flex;justify-content:space-between;">
              <span>TAP 虚拟网卡驱动管理</span>
              <span style="font-size:10px;padding:1px 6px;border-radius:4px;background:{tapReady ? 'rgba(52,211,153,0.15)' : 'rgba(251,191,36,0.18)'};color:{tapReady ? 'var(--ok)' : 'var(--warn)'};">
                {tapReady ? '已就绪' : '待修复'}
              </span>
            </div>
            <div class="mute" style="font-size:10.5px;">傻瓜式一键安装、修复与卸载虚拟网卡</div>
          </div>
        </button>
        <button class="tool-item" onclick={() => openToolModal('iperf')}>
          <div class="tool-icon">🚀</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;">端口连通性 & P2P 带宽测速</div>
            <div class="mute" style="font-size:10.5px;">检测游戏端口是否被防火墙拦截及实测带宽</div>
          </div>
        </button>
        <button class="tool-item" onclick={() => openToolModal('bindip')}>
          <div class="tool-icon">🎮</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;">游戏网卡强制绑定 (ForceBindIP)</div>
            <div class="mute" style="font-size:10.5px;">强制老游戏绑定 N2N 虚拟网卡 IP 启动</div>
          </div>
        </button>
        <button class="tool-item" onclick={() => openToolModal('logs')}>
          <div class="tool-icon">📋</div>
          <div style="flex:1">
            <div style="font-size:12px;font-weight:500;">运行日志 & 防火墙放行</div>
            <div class="mute" style="font-size:10.5px;">查看 edge 握手日志，一键放行防火墙</div>
          </div>
        </button>
      </div>
    {/if}
  </header>

  <!-- 主工作区 -->
  <div class="workspace">
    <!-- 运行中切换内核的中央交接过渡层 -->
    <div class="handoff {showHandoff ? 'show' : ''}">
      <div class="handoff-card">
        <div class="logo-box" style="width:44px;height:44px;border-radius:14px;margin:0 auto 10px;">
          <svg class="spin" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4"><path d="M21 12a9 9 0 11-6.22-8.56" stroke-linecap="round" /></svg>
        </div>
        <div style="font-size:14px;font-weight:600;">切换至 {handoffTo}</div>
        <div class="mute" style="font-size:11px;margin-top:2px;">安全断开旧进程并释放虚拟网卡</div>
        <div style="margin-top:14px;display:flex;flex-direction:column;gap:8px;text-align:left;font-size:12px;">
          {#each [
            `正在断开并停止旧内核 (${handoffFrom})`,
            '确认旧进程退出并释放 TAP 虚拟网卡',
            `启动 ${handoffTo} 并同步同组队友`,
          ] as stepText, i}
            <div style="display:flex;align-items:center;gap:8px;color:{i <= handoffStep ? 'var(--fg)' : 'var(--mute)'};">
              <span style="width:15px;text-align:center;">
                {#if i < handoffStep}
                  <span style="color:var(--ok);font-weight:700;">✓</span>
                {:else if i === handoffStep}
                  <svg class="spin" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="var(--acc)" stroke-width="3"><path d="M12 3a9 9 0 019 9" /></svg>
                {:else}
                  ○
                {/if}
              </span>
              <span>{stepText}</span>
            </div>
          {/each}
        </div>
      </div>
    </div>

    <div class="stage-wrap {stageOut ? 'stage-out' : ''} {stageAnim}">
      <!-- 第一区（上方）：状态 + 服务器地址/小组名称/虚拟IP + 底部纯色特性胶囊（z-20 无外层 overflow-hidden，下拉框不遮挡） -->
      <div class="card" style="padding:13px 14px;position:relative;z-index:20;">
        <div style="position:absolute;inset:0;overflow:hidden;border-radius:13px;pointer-events:none;">
          <div style="position:absolute;inset:0;background:radial-gradient(420px 130px at 0% 0%,rgba(var(--acc-rgb),0.16),transparent 70%);"></div>
        </div>

        <!-- 顶部连接状态行 -->
        <div style="position:relative;display:flex;align-items:center;gap:12px;padding-bottom:11px;margin-bottom:11px;border-bottom:1px solid var(--line);">
          <div style="width:36px;height:36px;border-radius:11px;background:rgba(var(--acc-rgb),0.14);display:flex;align-items:center;justify-content:center;flex-shrink:0;">
            <span class={isConnected ? 'pulse-ok' : ''} style="width:10px;height:10px;border-radius:50%;background:{isConnected ? 'var(--acc)' : isBusy ? 'var(--warn)' : 'var(--mute)'};"></span>
          </div>
          <div style="flex:1;min-width:0;">
            <div style="display:flex;align-items:center;gap:8px;">
              <span style="font-size:14px;font-weight:600;">
                {#if isConnected}
                  已连接虚拟局域网
                {:else if status.state === 'connecting'}
                  正在握手连接…
                {:else if status.state === 'stopping'}
                  正在断开连接…
                {:else}
                  未连接
                {/if}
              </span>
              <span class="pill-badge">{isN6 ? 'n2n6 双栈' : 'v3 标准'}</span>
            </div>
            <div class="mute" style="font-size:11.5px;margin-top:2px;display:flex;align-items:center;gap:6px;">
              <span>本机虚拟 IP：</span>
              <span class="mono" style="font-weight:600;color:var(--fg);user-select:text;">{status.virtual_ip || '自动获取'}</span>
              <span>·</span>
              <button style="border:none;background:none;padding:0;color:var(--acc);font-size:11px;cursor:pointer;font-family:inherit;" onclick={(e) => { e.stopPropagation(); openToolModal('share') }}>
                分享/导入口令
              </button>
            </div>
            {#if status.last_error}
              <div style="margin-top:4px;font-size:11.5px;color:var(--err);line-height:1.4;word-break:break-word;">
                ⚠️ {status.last_error}
              </div>
            {:else if needReconnectHint && (isConnected || isConnecting)}
              <div style="margin-top:4px;font-size:11px;color:var(--warn);line-height:1.4;">
                ℹ️ 参数已保存，断开后重新连接即可生效
              </div>
            {/if}
          </div>
          <button
            class={isConnected || isConnecting ? 'btn-soft' : 'btn-acc'}
            style="height:35px;padding:0 18px;border-radius:10px;font-size:12px;font-weight:500;flex-shrink:0;{isConnected ? 'color:var(--err);border-color:rgba(248,113,113,0.3);background:rgba(248,113,113,0.12);' : isConnecting ? 'color:var(--warn);border-color:rgba(251,191,36,0.35);background:rgba(251,191,36,0.12);' : ''}"
            disabled={isConnectBtnDisabled}
            onclick={toggleConnect}
          >
            {isConnected ? '断开连接' : isConnecting ? '取消连接' : isConnectBtnDisabled ? '处理中…' : '启动组网'}
          </button>
        </div>

        <!-- 中部三栏表单：服务器地址 | 小组名称 | 虚拟 IP -->
        <div style="position:relative;display:grid;grid-template-columns:5fr 3fr 4fr;gap:10px;">
          <!-- 服务器地址（带可滚动下拉收藏夹） -->
          <div style="position:relative;">
            <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:4px;">
              <span class="mute" style="font-size:11px;">{isN6 ? '服务器地址 (IP:端口 / TXT域名)' : '服务器地址'}</span>
              <span class="mono" style="font-size:10.5px;color:var(--ok);">{srvLatency > 0 ? `● ${srvLatency}ms` : ''}</span>
            </div>
            <div style="position:relative;display:flex;align-items:center;">
              {#if isN6}
                <input class="inp mono" style="padding-right:52px;" bind:value={cfg.n2n6.server} oninput={() => (cfg.v3.server = cfg.n2n6.server)} onchange={() => { saveCfg(); probeCurrentServer() }} placeholder="如 127.0.0.1:7654 或域名" />
              {:else}
                <input class="inp mono" style="padding-right:52px;" bind:value={cfg.v3.server} oninput={() => (cfg.n2n6.server = cfg.v3.server)} onchange={() => { saveCfg(); probeCurrentServer() }} placeholder="如 127.0.0.1:7654 或域名" />
              {/if}
              <button
                style="position:absolute;right:26px;height:22px;padding:0 5px;border:none;background:transparent;color:var(--acc);font-size:11px;cursor:pointer;border-radius:4px;"
                onclick={quickSaveServer}
                title="保存当前地址到常用列表"
              >＋存</button>
              <button
                style="position:absolute;right:4px;height:22px;width:22px;border:none;background:transparent;color:var(--mute);cursor:pointer;border-radius:4px;"
                onclick={(e) => { e.stopPropagation(); toolboxOpen = false; srvMenuOpen = !srvMenuOpen }}
                title="选择常用服务器"
              >▾</button>
            </div>

            {#if srvMenuOpen}
              <div
                style="position:absolute;left:0;right:0;top:52px;z-index:45;border-radius:12px;padding:6px;background:var(--modal);border:1px solid var(--line);box-shadow:0 18px 45px rgba(0,0,0,0.68);"
                onclick={(e) => e.stopPropagation()}
              >
                <div class="mute" style="padding:3px 8px;font-size:10.5px;display:flex;justify-content:space-between;border-bottom:1px solid var(--line);margin-bottom:4px;">
                  <span>常用服务器列表（点击直接切换）</span>
                </div>
                <div style="max-height:124px;overflow-y:auto;display:flex;flex-direction:column;gap:2px;padding-right:2px;">
                  {#each cfg.saved_servers as s, idx}
                    <div
                      style="display:flex;align-items:center;gap:8px;padding:5px 8px;border-radius:8px;cursor:pointer;font-size:12px;"
                      onmouseenter={(e) => (e.currentTarget.style.background = 'var(--hover)')}
                      onmouseleave={(e) => (e.currentTarget.style.background = 'transparent')}
                      onclick={() => pickServer(s.host)}
                    >
                      <div style="flex:1;min-width:0;">
                        <div class="mono" style="font-weight:500;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:{(isN6 ? cfg.n2n6.server : cfg.v3.server) === s.host ? 'var(--acc)' : 'var(--fg)'};">
                          {s.host}
                        </div>
                        <div class="mute" style="font-size:10.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">{s.note}</div>
                      </div>
                      <button
                        style="border:none;background:transparent;color:var(--mute);cursor:pointer;padding:2px 4px;font-size:11px;"
                        onclick={(e) => delServer(e, idx)}
                        title="删除此地址"
                      >✕</button>
                    </div>
                  {/each}
                </div>
                <div style="border-top:1px solid var(--line);margin-top:5px;padding-top:6px;display:flex;gap:6px;">
                  <input class="inp" style="height:25px;font-size:11px;padding:2px 7px;" bind:value={newSrvNote} placeholder="输入备注名（如：主力联机服）" />
                  <button class="btn-acc" style="height:25px;padding:0 9px;border-radius:6px;font-size:11px;flex-shrink:0;" onclick={addServerWithNote}>保存当前地址</button>
                </div>
              </div>
            {/if}
          </div>

          <!-- 小组名称 -->
          <div>
            <div style="margin-bottom:4px;"><span class="mute" style="font-size:11px;">小组名称</span></div>
            {#if isN6}
              <input class="inp mono" bind:value={cfg.n2n6.community} oninput={() => (cfg.v3.community = cfg.n2n6.community)} onchange={saveCfg} placeholder="房间名" />
            {:else}
              <input class="inp mono" bind:value={cfg.v3.community} oninput={() => (cfg.n2n6.community = cfg.v3.community)} onchange={saveCfg} placeholder="房间名" />
            {/if}
          </div>

          <!-- 虚拟 IP -->
          <div>
            <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:4px;">
              <span class="mute" style="font-size:11px;">虚拟 IP</span>
              <button
                style="border:none;background:none;padding:0;color:var(--acc);font-size:10.5px;cursor:pointer;font-family:inherit;"
                onclick={() => {
                  if (isN6) cfg.n2n6.ip_mode = cfg.n2n6.ip_mode === 'auto' ? 'static' : 'auto'
                  else cfg.v3.ip_mode = cfg.v3.ip_mode === 'auto' ? 'static' : 'auto'
                  saveCfg()
                }}
              >
                {(isN6 ? cfg.n2n6.ip_mode : cfg.v3.ip_mode) === 'auto' ? '切为手动固定' : '切回自动分配'}
              </button>
            </div>
            {#if (isN6 ? cfg.n2n6.ip_mode : cfg.v3.ip_mode) === 'auto'}
              <input class="inp mono mute" value={status.virtual_ip ? `${status.virtual_ip} (自动)` : '由服务器自动分配'} readonly />
            {:else if isN6}
              <input class="inp mono" bind:value={cfg.n2n6.static_ip} onchange={saveCfg} placeholder="如 10.64.0.8" />
            {:else}
              <input class="inp mono" bind:value={cfg.v3.static_ip} onchange={saveCfg} placeholder="如 10.128.255.10" />
            {/if}
          </div>
        </div>

        <!-- 底部一行：无参数符号、纯靠颜色表达开启状态的独特功能胶囊（点击弹出介绍卡片+胶囊开关） -->
        <div style="position:relative;margin-top:10px;padding-top:9px;border-top:1px solid var(--line);display:flex;align-items:center;gap:7px;">
          {#if isN6}
            <span class="mute" style="font-size:11px;font-weight:600;flex-shrink:0;">增强特性</span>
            <button class="feat-pill {cfg.n2n6.gaming_mode ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('n6_gaming') }}>🎮 游戏主动打洞</button>
            <button class="feat-pill {cfg.n2n6.ws_mode ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('n6_ws') }}>🌐 WebSocket 穿透</button>
            <button class="feat-pill {cfg.n2n6.relay_stance === 2 ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('n6_relay') }}>🔄 队友互助中继</button>
            <button class="feat-pill {cfg.n2n6.server_token ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('n6_token') }}>🔑 接入令牌</button>
          {:else}
            <span class="mute" style="font-size:11px;font-weight:600;flex-shrink:0;">联机特性</span>
            <button class="feat-pill {cfg.v3.multicast ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('v3_mcast') }}>📡 局域网多播支持</button>
            <button class="feat-pill {cfg.v3.force_relay ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('v3_relay') }}>🔄 强制服务器中转</button>
            <button class="feat-pill {cfg.v3.nickname ? 'on' : ''}" onclick={(e) => { e.stopPropagation(); openFeature('v3_nick') }}>🏷️ 房间昵称</button>
          {/if}
        </div>
      </div>

      <!-- 第二区（下方左右分栏）：左侧「同组当前在线」 + 右侧「快速 Ping」（超过 3 条均平滑滚动） -->
      <div style="flex:1;min-height:0;display:grid;grid-template-columns:1fr 1fr;gap:11px;overflow:hidden;">
        <!-- 左侧：同组当前在线 -->
        <div class="card" style="padding:12px 13px;display:flex;flex-direction:column;min-height:0;overflow:hidden;">
          <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px;flex-shrink:0;">
            <div style="display:flex;align-items:center;gap:6px;">
              <span style="font-size:12px;font-weight:600;">同组当前在线</span>
              <span class="pill-badge">{peers.length} 人</span>
            </div>
            <button class="btn-soft" style="height:24px;padding:0 8px;border-radius:6px;font-size:11px;" onclick={handleSyncPeers}>🔄 同步</button>
          </div>

          <div style="flex:1;min-height:0;max-height:192px;overflow-y:auto;display:flex;flex-direction:column;gap:6px;padding-right:3px;">
            {#if peers.length === 0}
              <div class="mute" style="flex:1;display:flex;align-items:center;justify-content:center;font-size:11.5px;padding:36px 0;">
                {isConnected ? '当前房间暂无其他在线队友（可点击右上角同步）' : '启动组网连接后自动展示同组在线队友'}
              </div>
            {:else}
              {#each peers as p ((p.macaddr || '') + '|' + (p.ip4addr || ''))}
                {@const canPing = isIPv4(p.ip4addr)}
                <div
                  onclick={() => canPing && quickPing(p.ip4addr)}
                  style="padding:7px 10px;border-radius:10px;display:flex;align-items:center;gap:9px;cursor:{canPing ? 'pointer' : 'default'};background:{canPing && pingTarget === p.ip4addr ? 'rgba(var(--acc-rgb),0.13)' : 'var(--hover)'};border:1px solid {canPing && pingTarget === p.ip4addr ? 'rgba(var(--acc-rgb),0.36)' : 'transparent'};"
                >
                  <span style="width:7px;height:7px;border-radius:50%;flex-shrink:0;background:{p.is_p2p ? 'var(--ok)' : 'var(--warn)'};"></span>
                  <div style="flex:1;min-width:0;">
                    <div style="display:flex;align-items:center;gap:6px;">
                      <span class="mono" style="font-size:12px;font-weight:600;">{p.ip4addr}</span>
                      <span style="font-size:10px;padding:1px 5px;border-radius:4px;background:rgba(0,0,0,0.18);color:{p.is_p2p ? 'var(--ok)' : 'var(--warn)'};">{p.mode}</span>
                    </div>
                    <div class="mute" style="font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">{p.nick}</div>
                  </div>
                  {#if canPing}
                    <button class="btn-soft" style="height:23px;padding:0 8px;border-radius:6px;font-size:11px;color:var(--acc);flex-shrink:0;">🎯 Ping</button>
                  {:else}
                    <span class="mute" style="font-size:10.5px;flex-shrink:0;">等待 IP</span>
                  {/if}
                </div>
              {/each}
            {/if}
          </div>
        </div>

        <!-- 右侧：快速 Ping 连通性检测 -->
        <div class="card" style="padding:12px 13px;display:flex;flex-direction:column;min-height:0;overflow:hidden;">
          <div style="display:flex;align-items:center;gap:6px;margin-bottom:8px;flex-shrink:0;">
            <span style="font-size:12px;font-weight:600;">⚡ 快速 Ping</span>
            <div style="flex:1"></div>
            <input class="inp mono" style="width:120px;height:25px;padding:2px 7px;" bind:value={pingTarget} placeholder="虚拟 IP" />
            <button class="btn-acc" style="height:25px;padding:0 10px;border-radius:6px;font-size:11px;font-weight:500;flex-shrink:0;" onclick={handlePingBtn}>Ping</button>
            <button class="btn-soft" style="height:25px;padding:0 8px;border-radius:6px;font-size:11px;flex-shrink:0;" onclick={handleContinuousBtn}>
              {pingSnap.running ? '⏹' : '连续'}
            </button>
          </div>

          <div style="display:flex;align-items:center;gap:8px;margin-bottom:8px;flex-shrink:0;">
            <div style="padding:4px 9px;border-radius:8px;background:var(--hover);display:flex;align-items:center;gap:7px;font-size:11.5px;flex-shrink:0;">
              <span class="mute" style="font-size:11px;">平均</span>
              <span class="mono" style="font-weight:600;color:var(--ok);">{pingSnap.avg_ms}ms</span>
              <span class="mute" style="font-size:11px;">丢包 {pingSnap.loss_pct}%</span>
            </div>
            <div style="flex:1;height:30px;padding:4px 7px;border-radius:8px;background:var(--hover);display:flex;align-items:flex-end;gap:3px;">
              {#each (pingSnap.history && pingSnap.history.length ? pingSnap.history : [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0]) as v}
                <div
                  style="flex:1;border-radius:2px 2px 0 0;transition:height 0.2s;height:{v > 0 ? Math.max(20, Math.min(100, Math.round((v / 60) * 100))) : 12}%;background:{v === 0 ? 'var(--line)' : v > 45 ? 'var(--warn)' : 'var(--acc)'};"
                  title="{v}ms"
                ></div>
              {/each}
            </div>
          </div>

          <!-- Ping 回复列表（超过 3 条可滚动） -->
          <div
            bind:this={pingConsoleEl}
            class="mono"
            style="flex:1;min-height:0;max-height:148px;overflow-y:auto;border-radius:8px;padding:7px 9px;font-size:11px;line-height:1.55;background:rgba(0,0,0,0.22);border:1px solid var(--line);user-select:text;"
          >
            {#each pingSnap.lines as line}
              <div style="word-break:break-all;">
                <span style="color:{line.includes('超时') || line.includes('不可达') ? 'var(--err)' : 'var(--ok)'};">●</span>
                {line}
              </div>
            {/each}
          </div>
        </div>
      </div>
    </div>

    <!-- 底部状态与创作者铭文栏 -->
    <footer class="mute" style="height:18px;padding:0 2px;display:flex;align-items:center;justify-content:space-between;font-size:11px;flex-shrink:0;">
      <button
        style="border:none;background:none;padding:0;color:var(--mute);font-size:11px;cursor:pointer;font-family:inherit;display:flex;align-items:center;gap:7px;"
        onclick={(e) => { e.stopPropagation(); openToolModal('tap') }}
        title="点击管理 TAP 虚拟网卡环境"
      >
        <span style="width:6px;height:6px;border-radius:50%;background:{tapInstalling ? 'var(--acc)' : tapReady ? 'var(--ok)' : 'var(--warn)'};"></span>
        <span>
          {#if tapInstalling}
            正在首次自动安装配置 TAP 虚拟网卡环境…
          {:else if tapReady}
            {tapStatus.description} 已就绪 · 广播转发{cfg.broadcast_enabled ? '已启用' : '已关闭'} · 跃点数={cfg.auto_metric_1 ? '1' : '自动'}
          {:else}
            TAP 虚拟网卡待准备（点击一键安装/修复） · 广播转发{cfg.broadcast_enabled ? '已启用' : '已关闭'}
          {/if}
        </span>
      </button>
      <button
        style="border:none;background:none;padding:0;color:var(--mute);font-size:11px;cursor:pointer;font-family:inherit;display:flex;align-items:center;gap:5px;"
        onclick={() => OpenAuthorGitHub()}
        title="访问 GitHub: DaShulsc/n2n-edge"
      >
        <span>Crafted by</span>
        <span style="font-weight:600;color:var(--fg);">{appInfo.author}</span>
        <span style="opacity:0.65;">· v{appInfo.version}</span>
      </button>
    </footer>
  </div>
</div>

<!-- 功能介绍与胶囊开关弹窗 -->
{#if activeModal === 'feat' && curFeat}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">{curFeat.title}</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div style="font-size:12px;line-height:1.6;opacity:0.92;">{curFeat.desc}</div>
      <div class="mute" style="margin-top:10px;padding:8px 11px;border-radius:8px;background:var(--hover);font-size:11.5px;">💡 {curFeat.tip}</div>
      {#if curFeat.hasInput}
        <div style="margin-top:11px;">
          <label class="mute" style="font-size:11px;display:block;margin-bottom:4px;">{curFeat.inputLabel}</label>
          <input class="inp mono" value={curFeat.getVal()} oninput={(e) => curFeat.setVal(e.currentTarget.value)} placeholder={curFeat.inputPlaceholder} />
        </div>
      {/if}
      <div
        class="card"
        style="padding:12px 14px;margin-top:13px;display:flex;align-items:center;justify-content:space-between;border-color:{curFeat.isOn() ? 'rgba(var(--acc-rgb),0.45)' : 'var(--line)'};background:{curFeat.isOn() ? 'rgba(var(--acc-rgb),0.1)' : 'var(--card)'};"
      >
        <div>
          <div style="font-size:12px;font-weight:600;">{curFeat.isOn() ? '当前状态：已开启' : '当前状态：未开启'}</div>
          <div class="mute" style="font-size:11px;margin-top:2px;">点击右侧胶囊按钮切换状态，主界面同步点亮</div>
        </div>
        <button
          onclick={() => curFeat.toggle()}
          style="height:31px;padding:0 15px;border-radius:999px;font-size:12px;font-weight:600;display:flex;align-items:center;gap:7px;cursor:pointer;font-family:inherit;transition:0.2s;{curFeat.isOn() ? 'border:none;background:linear-gradient(135deg,var(--acc),var(--acc2));color:#fff;box-shadow:0 4px 14px -2px rgba(var(--acc-rgb),0.55);' : 'background:var(--hover);color:var(--mute);border:1px solid var(--line);'}"
        >
          <span style="width:7px;height:7px;border-radius:50%;background:{curFeat.isOn() ? '#fff' : 'var(--mute)'};"></span>
          <span>{curFeat.isOn() ? '已开启' : '已关闭'}</span>
        </button>
      </div>
    </div>
  </div>
{/if}

<!-- 高级设置弹窗（已去除与主界面重复的项） -->
{#if activeModal === 'advanced'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">⚙️ {isN6 ? 'n2n6 双栈' : 'n2n v3'} 高级参数</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div style="display:flex;flex-direction:column;gap:11px;font-size:12px;">
        <div style="display:flex;align-items:center;justify-content:space-between;">
          <div>
            <div>🔒 数据加密密钥与算法</div>
            <div class="mute" style="font-size:11px;">留空则不加密（延迟最低，推荐联机游戏使用）</div>
          </div>
          <div style="display:flex;gap:6px;">
            {#if isN6}
              <input class="inp mono" style="width:105px;" bind:value={cfg.n2n6.key} onchange={saveCfg} placeholder="密钥(可选)" />
              <select class="inp mono" style="width:122px;" bind:value={cfg.n2n6.cipher} onchange={saveCfg}>
                <option value="A4">ChaCha20</option>
                <option value="A3">AES-CBC</option>
                <option value="A5">Speck</option>
                <option value="A2">Twofish</option>
              </select>
            {:else}
              <input class="inp mono" style="width:105px;" bind:value={cfg.v3.key} onchange={saveCfg} placeholder="密钥(可选)" />
              <select class="inp mono" style="width:122px;" bind:value={cfg.v3.cipher} onchange={saveCfg}>
                <option value="A4">ChaCha20</option>
                <option value="A3">AES-CBC</option>
                <option value="A5">Speck</option>
                <option value="A2">Twofish</option>
              </select>
            {/if}
          </div>
        </div>

        {#if isN6}
          <div style="display:flex;align-items:center;justify-content:space-between;">
            <div>
              <div>🛡️ 备用服务器地址</div>
              <div class="mute" style="font-size:11px;">主服不可达时自动切换至备用服务器</div>
            </div>
            <input class="inp mono" style="width:170px;text-align:right;" bind:value={cfg.n2n6.backup_server} onchange={saveCfg} placeholder="可选 host:port" />
          </div>
          <div style="display:flex;align-items:center;justify-content:space-between;">
            <div>
              <div>📡 服务器域名解析偏好</div>
              <div class="mute" style="font-size:11px;">默认自动双栈，或强制 IPv4 / IPv6 解析</div>
            </div>
            <select class="inp" style="width:140px;" bind:value={cfg.n2n6.ip_stack} onchange={saveCfg}>
              <option value="dual">自动双栈 (默认)</option>
              <option value="4">仅 IPv4 解析</option>
              <option value="6">仅 IPv6 解析</option>
            </select>
          </div>
        {:else}
          <div style="display:flex;align-items:center;justify-content:space-between;">
            <div>
              <div>📦 数据包压缩</div>
              <div class="mute" style="font-size:11px;">低带宽环境下可开启 LZO 或 ZSTD 压缩</div>
            </div>
            <select class="inp" style="width:140px;" bind:value={cfg.v3.compress} onchange={saveCfg}>
              <option value="">不压缩 (默认)</option>
              <option value="z1">LZO 压缩</option>
              <option value="z2">ZSTD 压缩</option>
            </select>
          </div>
          <div style="display:flex;align-items:center;justify-content:space-between;">
            <div>
              <div>🛡️ 报头加密保护</div>
              <div class="mute" style="font-size:11px;">对数据包头部进行混淆加密（需全组统一）</div>
            </div>
            <button class="tg {cfg.v3.header_enc ? 'on' : ''}" aria-label="报头加密" onclick={() => { cfg.v3.header_enc = !cfg.v3.header_enc; saveCfg() }}></button>
          </div>
        {/if}

        <div style="display:flex;align-items:center;justify-content:space-between;">
          <div>
            <div>点击关闭按钮时</div>
            <div class="mute" style="font-size:11px;">可最小化到托盘保持后台联机，或直接退出</div>
          </div>
          <select class="inp" style="width:140px;" bind:value={cfg.close_action} onchange={() => saveCfg(false)}>
            <option value="ask">每次询问</option>
            <option value="tray">最小化到托盘</option>
            <option value="exit">直接全部退出</option>
          </select>
        </div>

        <div>
          <div class="mute" style="font-size:11px;margin-bottom:4px;">附加自定义参数（高级用户可选）</div>
          {#if isN6}
            <input class="inp mono" bind:value={cfg.n2n6.extra_args} onchange={saveCfg} placeholder="如 -p 50001 -r" />
          {:else}
            <input class="inp mono" bind:value={cfg.v3.extra_args} onchange={saveCfg} placeholder="如 -M 1380 -p 50001 -r" />
          {/if}
        </div>
      </div>
    </div>
  </div>
{/if}

<!-- 房间口令分享 / 一键导入弹窗 -->
{#if activeModal === 'share'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">🔗 房间口令分享 / 一键导入</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div class="mute" style="font-size:11.5px;margin-bottom:6px;">复制下方本房间口令发给队友（自动包含服务器、当前内核模式、小组名与密钥）：</div>
      <div style="display:flex;gap:6px;margin-bottom:12px;">
        <input class="inp mono" value={shareTokenStr} readonly />
        <button class="btn-acc" style="height:29px;padding:0 12px;border-radius:8px;font-size:11.5px;flex-shrink:0;" onclick={copyShareToken}>
          {shareCopied ? '✓ 已复制' : '复制口令'}
        </button>
      </div>
      <div class="mute" style="font-size:11.5px;margin-bottom:6px;">或在此粘贴队友发来的口令一键同步配置：</div>
      <div style="display:flex;gap:6px;">
        <input class="inp mono" bind:value={importTokenInput} placeholder="粘贴 n2n:// 开头的房间口令…" />
        <button class="btn-soft" style="height:29px;padding:0 12px;border-radius:8px;font-size:11.5px;flex-shrink:0;" onclick={handleImportToken}>一键导入</button>
      </div>
      {#if importMsg}
        <div style="margin-top:8px;font-size:11.5px;color:{importMsg.startsWith('✓') ? 'var(--ok)' : 'var(--err)'};">{importMsg}</div>
      {/if}
    </div>
  </div>
{/if}

<!-- 工具箱：局域网广播转发 (WinIPBroadcast) -->
{#if activeModal === 'broadcast'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">📡 局域网广播转发 (WinIPBroadcast)</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div class="mute" style="font-size:12px;line-height:1.6;">
        许多经典局域网联机游戏（如《我的世界》《红警》《魔兽争霸3》《星际》）通过向 <code class="mono">255.255.255.255</code> 发送全局 UDP 广播寻找房间。开启后，客户端会自动将全局广播路由以最高优先级绑定到 N2N 虚拟网卡，彻底解决“能 Ping 通但游戏列表搜不到房间”的问题。
      </div>
      <div class="card" style="padding:12px 14px;margin-top:12px;display:flex;align-items:center;justify-content:space-between;">
        <span style="font-size:12px;font-weight:500;">启用 WinIPBroadcast 全局广播转发</span>
        <button class="tg {cfg.broadcast_enabled ? 'on' : ''}" aria-label="广播转发" onclick={() => { cfg.broadcast_enabled = !cfg.broadcast_enabled; saveCfg(false) }}></button>
      </div>
    </div>
  </div>
{/if}

<!-- 工具箱：虚拟网卡跃点数修改 -->
{#if activeModal === 'metric'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">⚡ 虚拟网卡跃点数 (优先级) 修改</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div class="mute" style="font-size:12px;line-height:1.55;">
        当电脑同时存在多块网卡或其他加速器虚拟网卡时，将 N2N 虚拟网卡的<b>接口跃点数设为 1</b>（数值越小优先级越高）可确保系统最优先走虚拟局域网。
      </div>
      <div class="card" style="padding:10px 12px;margin-top:10px;max-height:130px;overflow-y:auto;display:flex;flex-direction:column;gap:6px;font-size:11.5px;">
        {#each adapters as adp}
          <div style="display:flex;align-items:center;justify-content:space-between;">
            <span>{adp.is_tap ? '🔌' : '🌐'} {adp.name} <span class="mute">({adp.ipv4 || '未分配'})</span></span>
            <span class="mono" style="color:{adp.is_tap ? 'var(--acc)' : 'var(--mute)'};font-weight:{adp.is_tap ? '600' : '400'};">跃点 = {adp.metric}</span>
          </div>
        {/each}
      </div>
      <div style="display:flex;gap:8px;margin-top:12px;">
        <button class="btn-acc" style="height:31px;padding:0 14px;border-radius:8px;font-size:12px;" onclick={() => handleSetMetric(1)}>一键将虚拟网卡设为 1 (推荐)</button>
        <button class="btn-soft" style="height:31px;padding:0 14px;border-radius:8px;font-size:12px;" onclick={() => handleSetMetric(0)}>恢复系统自动跃点</button>
      </div>
    </div>
  </div>
{/if}

<!-- 工具箱：NAT 类型检测器 -->
{#if activeModal === 'nat'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">🔍 NAT 类型检测器 (STUN)</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div class="card" style="padding:14px;text-align:center;">
        <div class="mute" style="font-size:11px;">当前公网 NAT 类型检测结果</div>
        <div style="font-size:15px;font-weight:600;margin-top:5px;color:{natRes.p2p_rating === 'low' ? 'var(--warn)' : 'var(--ok)'};">{natRes.nat_type}</div>
        <div class="mono mute" style="font-size:11px;margin-top:4px;">公网映射: {natRes.public_addr || '-'} · 本地: {natRes.local_addr || '-'}</div>
        <div class="mute" style="font-size:11.5px;margin-top:8px;line-height:1.5;">{natRes.advice}</div>
      </div>
      <div style="display:flex;gap:8px;margin-top:11px;">
        <input class="inp mono" bind:value={stunSrv} placeholder="STUN 服务器，如 stun.miwifi.com:3478" />
        <button class="btn-acc" style="height:30px;padding:0 14px;border-radius:8px;font-size:12px;flex-shrink:0;" disabled={natBusy} onclick={handleDetectNAT}>
          {natBusy ? '检测中…' : '开始检测'}
        </button>
      </div>
    </div>
  </div>
{/if}

<!-- 工具箱：TAP 虚拟网卡驱动傻瓜式管理（安装 / 修复 / 卸载） -->
{#if activeModal === 'tap'}
  <div class="modal-mask" onclick={() => { if (!tapActionBusy) activeModal = '' }}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">🔌 TAP 虚拟网卡环境管理</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" disabled={tapActionBusy} onclick={() => (activeModal = '')}>✕</button>
      </div>

      <!-- 环境状态诊断卡片 -->
      <div
        class="card"
        style="padding:13px 14px;font-size:12px;display:flex;flex-direction:column;gap:8px;border-color:{tapReady ? 'rgba(52,211,153,0.38)' : 'rgba(251,191,36,0.4)'};background:{tapReady ? 'rgba(52,211,153,0.06)' : 'rgba(251,191,36,0.06)'};"
      >
        <div style="display:flex;align-items:center;justify-content:space-between;">
          <span style="font-weight:600;font-size:12.5px;display:flex;align-items:center;gap:7px;">
            <span style="width:8px;height:8px;border-radius:50%;background:{tapReady ? 'var(--ok)' : 'var(--warn)'};"></span>
            <span>{tapReady ? '虚拟网卡环境已就绪' : tapStatus.installed ? '虚拟网卡被禁用或异常' : '尚未安装虚拟网卡'}</span>
          </span>
          <span class="mono" style="font-size:10.5px;padding:2px 7px;border-radius:6px;background:var(--hover);color:{tapReady ? 'var(--ok)' : 'var(--warn)'};">
            {tapReady ? '正常可用' : '需安装或修复'}
          </span>
        </div>
        <div style="display:flex;justify-content:space-between;">
          <span class="mute">适配器名称 / 驱动：</span>
          <span class="mono">{tapStatus.installed ? `${tapStatus.adapter_name || 'TAP-Windows'} (${tapStatus.description} v${tapStatus.driver_ver || '9.24'})` : '未检测到 tap0901'}</span>
        </div>
        <div style="display:flex;justify-content:space-between;">
          <span class="mute">硬件 MAC / 虚拟 IP：</span>
          <span class="mono">{tapStatus.installed ? `${tapStatus.mac || '00:FF:xx'} / ${tapStatus.ipv4 || '连接后自动分配'}` : '-'}</span>
        </div>
      </div>

      <div class="mute" style="font-size:11.5px;margin-top:10px;line-height:1.55;">
        💡 客户端在首次运行和启动组网时会自动检测并安装虚拟网卡。如果遇到<b>连不上、提示打不开网卡或被杀毒软件误禁用</b>，直接点击下方<b>「🛠️ 一键修复」</b>即可自动搞定一切环境问题。
      </div>

      <!-- 傻瓜式三大核心操作按钮：安装 | 修复 | 卸载 -->
      <div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:9px;margin-top:13px;">
        <button
          class="btn-soft"
          style="height:38px;border-radius:9px;font-size:12px;font-weight:500;display:flex;align-items:center;justify-content:center;gap:5px;"
          disabled={tapActionBusy}
          onclick={() => handleTAPAction('install')}
        >
          <span>📥 一键安装</span>
        </button>
        <button
          class="btn-acc"
          style="height:38px;border-radius:9px;font-size:12px;font-weight:600;display:flex;align-items:center;justify-content:center;gap:5px;"
          disabled={tapActionBusy}
          onclick={() => handleTAPAction('repair')}
        >
          <span>🛠️ 一键修复</span>
        </button>
        <button
          class="btn-soft"
          style="height:38px;border-radius:9px;font-size:12px;font-weight:500;color:var(--err);border-color:rgba(248,113,113,0.28);display:flex;align-items:center;justify-content:center;gap:5px;"
          disabled={tapActionBusy}
          onclick={() => handleTAPAction('uninstall')}
        >
          <span>🗑️ 一键卸载</span>
        </button>
      </div>

      {#if tapActionMsg}
        <div
          style="margin-top:11px;padding:8px 11px;border-radius:8px;background:var(--hover);font-size:11.5px;color:{tapActionMsg.startsWith('✓') ? 'var(--ok)' : tapActionMsg.startsWith('✕') ? 'var(--err)' : 'var(--fg)'};"
        >
          {tapActionMsg}
        </div>
      {/if}
    </div>
  </div>
{/if}

<!-- 工具箱：端口连通性 & P2P 带宽测速 -->
{#if activeModal === 'iperf'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">🚀 端口连通性 & P2P 带宽测速</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div style="display:flex;gap:7px;">
        <input class="inp mono" bind:value={pingTarget} placeholder="队友虚拟 IP" />
        <input class="inp mono" style="width:95px;" type="number" bind:value={speedPort} placeholder="游戏端口" />
        <button class="btn-acc" style="height:30px;padding:0 13px;border-radius:8px;font-size:12px;flex-shrink:0;" disabled={speedBusy} onclick={handleSpeedTest}>
          {speedBusy ? '测试中…' : '开始测试'}
        </button>
      </div>
      <div class="card mono" style="padding:12px;margin-top:11px;font-size:11.5px;line-height:1.6;">
        <div style="color:{speedRes.port_open ? 'var(--ok)' : 'var(--fg)'};">{speedRes.port_detail}</div>
        {#if speedRes.speed_detail}
          <div class="mute" style="margin-top:4px;">{speedRes.speed_detail}</div>
        {/if}
      </div>
    </div>
  </div>
{/if}

<!-- 工具箱：游戏网卡强制绑定 -->
{#if activeModal === 'bindip'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:12px;">
        <span style="font-size:13.5px;font-weight:600;">🎮 游戏网卡强制绑定 (ForceBindIP)</span>
        <button style="border:none;background:none;color:var(--mute);cursor:pointer;" onclick={() => (activeModal = '')}>✕</button>
      </div>
      <div class="mute" style="font-size:12px;line-height:1.55;">
        针对部分只认电脑第一块物理网卡的老旧单机联机游戏，选择游戏主程序后将自动置顶虚拟网卡路由优先级并绑定当前虚拟 IP (<code class="mono">{status.virtual_ip || '请先连接'}</code>) 启动。
      </div>
      <div style="display:flex;gap:7px;margin-top:11px;">
        <input class="inp mono" bind:value={gameExePath} placeholder="选择游戏 .exe 主程序路径…" />
        <button class="btn-soft" style="height:30px;padding:0 12px;border-radius:8px;font-size:12px;flex-shrink:0;" onclick={handleBrowseGame}>浏览…</button>
      </div>
      <div style="margin-top:11px;display:flex;align-items:center;justify-content:space-between;">
        <span style="font-size:11.5px;color:{bindMsg.startsWith('✓') ? 'var(--ok)' : 'var(--err)'};">{bindMsg}</span>
        <button class="btn-acc" style="height:31px;padding:0 15px;border-radius:8px;font-size:12px;" onclick={handleLaunchGame}>🚀 绑定虚拟网卡并启动</button>
      </div>
    </div>
  </div>
{/if}

<!-- 工具箱：运行日志 & 防火墙放行 -->
{#if activeModal === 'logs'}
  <div class="modal-mask" onclick={() => (activeModal = '')}>
    <div class="modal-box" style="width:510px;" onclick={(e) => e.stopPropagation()}>
      <div style="display:flex;align-items:center;justify-content:space-between;padding-bottom:10px;border-bottom:1px solid var(--line);margin-bottom:10px;">
        <span style="font-size:13.5px;font-weight:600;">📋 运行日志 & 防火墙放行</span>
        <div style="display:flex;gap:6px;">
          <button class="btn-soft" style="height:24px;padding:0 8px;border-radius:6px;font-size:11px;" onclick={async () => { await ClearLogs(); logs = [] }}>清空</button>
          <button class="btn-soft" style="height:24px;padding:0 8px;border-radius:6px;font-size:11px;" onclick={() => OpenLogDir()}>日志目录</button>
          <button style="border:none;background:none;color:var(--mute);cursor:pointer;margin-left:4px;" onclick={() => (activeModal = '')}>✕</button>
        </div>
      </div>
      <div class="card" style="padding:9px 12px;margin-bottom:10px;display:flex;align-items:center;justify-content:space-between;font-size:12px;">
        <span>🛡️ Windows 防火墙：{fwStatus.detail}</span>
        <button class="btn-acc" style="height:26px;padding:0 11px;border-radius:6px;font-size:11px;" onclick={handleAllowFw}>一键 UAC 放行</button>
      </div>
      <div class="mono" style="height:190px;overflow-y:auto;border-radius:9px;padding:8px 10px;font-size:11px;line-height:1.55;background:rgba(0,0,0,0.25);border:1px solid var(--line);user-select:text;">
        {#if logs.length === 0}
          <div class="mute">暂无日志</div>
        {:else}
          {#each logs as entry, idx (`${entry.id}-${idx}`)}
            <div style="word-break:break-all;">
              <span class="mute">{entry.time}</span>
              <span style="margin-left:6px;color:{entry.level === 'ERROR' ? 'var(--err)' : entry.level === 'WARN' ? 'var(--warn)' : 'var(--acc)'};">[{entry.level}]</span>
              <span> {entry.message}</span>
            </div>
          {/each}
        {/if}
      </div>
    </div>
  </div>
{/if}

<!-- 关闭窗口询问弹窗 -->
{#if showCloseModal}
  <div class="modal-mask">
    <div class="modal-box" style="width:400px;">
      <div style="font-size:15px;font-weight:600;">关闭窗口</div>
      <div class="mute" style="margin-top:5px;font-size:12px;">
        {isConnected ? '当前正在联机组网中，你希望：' : '你希望：'}
      </div>
      <div style="margin-top:13px;display:flex;flex-direction:column;gap:8px;">
        <button class="card btn-soft" style="width:100%;padding:10px 13px;text-align:left;" onclick={() => pickClose('tray')}>
          <div style="font-weight:500;font-size:12.5px;">最小化到托盘</div>
          <div class="mute" style="font-size:11px;margin-top:2px;">保持后台联机不断线，可从任务栏托盘图标随时恢复</div>
        </button>
        <button class="card btn-soft" style="width:100%;padding:10px 13px;text-align:left;" onclick={() => pickClose('exit')}>
          <div style="font-weight:500;font-size:12.5px;color:var(--err);">全部退出</div>
          <div class="mute" style="font-size:11px;margin-top:2px;">断开组网，结束所有子进程和后台线程，完全退出程序</div>
        </button>
      </div>
      <label class="mute" style="display:flex;align-items:center;gap:7px;margin-top:12px;font-size:11.5px;cursor:pointer;">
        <input type="checkbox" bind:checked={rememberClose} style="accent-color:var(--acc);" />
        记住我的选择（可在 高级 中修改）
      </label>
      <div style="display:flex;justify-content:flex-end;margin-top:12px;">
        <button class="btn-soft" style="height:27px;padding:0 12px;border-radius:7px;font-size:11.5px;" onclick={() => (showCloseModal = false)}>取消</button>
      </div>
    </div>
  </div>
{/if}

<!-- 全部退出进度弹窗 -->
{#if exitStep >= 0}
  <div class="modal-mask">
    <div class="modal-box" style="width:400px;">
      <div style="font-size:15px;font-weight:600;">正在全部退出…</div>
      <div style="margin-top:13px;display:flex;flex-direction:column;gap:9px;font-size:12px;">
        {#each exitSteps as label, i}
          <div style="display:flex;align-items:center;gap:9px;color:{i <= exitStep ? 'var(--fg)' : 'var(--mute)'};">
            <span style="width:15px;text-align:center;">
              {#if i < exitStep}
                <span style="color:var(--ok);font-weight:700;">✓</span>
              {:else if i === exitStep}
                <svg class="spin" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="var(--acc)" stroke-width="3"><path d="M12 3a9 9 0 019 9" /></svg>
              {:else}
                ○
              {/if}
            </span>
            <span>{label}</span>
          </div>
        {/each}
      </div>
    </div>
  </div>
{/if}
