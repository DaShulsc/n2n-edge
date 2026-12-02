package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"n2n-edge/internal/config"
	"n2n-edge/internal/edgemgmt"
	"n2n-edge/internal/logger"
	"n2n-edge/internal/manager"
	"n2n-edge/internal/toolbox"
	"n2n-edge/internal/tray"
	"n2n-edge/internal/winutil"
)

const (
	AppName    = "N2N 边缘节点"
	AppVersion = "2.2.0"
	AppAuthor  = "M_DaShu"
	GitHubURL  = "https://github.com/DaShulsc/n2n-edge"
)

type AppInfo struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	GitHubURL   string `json:"github_url"`
	V3Version   string `json:"v3_version"`
	N2N6Version string `json:"n2n6_version"`
	BaseDir     string `json:"base_dir"`
}

type App struct {
	ctx      context.Context
	baseDir  string
	store    *config.Store
	log      *logger.Logger
	bcast    *toolbox.BroadcastHelper
	ping     *toolbox.PingEngine
	speedSrv *toolbox.SpeedResponder
	mgr      *manager.Manager
	trayIcon *tray.Tray

	bgCancel context.CancelFunc
	bgWG     sync.WaitGroup

	exiting  atomic.Bool
	exitOnce sync.Once

	mu             sync.RWMutex
	peers          []edgemgmt.Peer
	peerFailStreak int
	tapMAC         string
}

func resolveBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if !strings.Contains(strings.ToLower(dir), "go-build") {
			return dir
		}
	}
	cwd, err := os.Getwd()
	if err == nil {
		return cwd
	}
	return "."
}

func NewApp() (*App, error) {
	baseDir := resolveBaseDir()
	store, err := config.NewStore(baseDir)
	if err != nil {
		return nil, fmt.Errorf("初始化配置失败: %w", err)
	}
	cfg := store.Get()
	log, err := logger.New(logger.Options{
		Dir:        filepath.Join(baseDir, "logs"),
		Level:      cfg.LogLevel,
		MaxSizeMB:  cfg.LogMaxSizeMB,
		MaxBackups: cfg.LogMaxBackups,
		UIBuffer:   1000,
		RecordRaw:  true,
	})
	if err != nil {
		return nil, fmt.Errorf("初始化日志失败: %w", err)
	}

	bcast := toolbox.NewBroadcastHelper(cfg.BroadcastEnabled)
	mgr := manager.New(baseDir, store, log, bcast)

	app := &App{
		baseDir: baseDir,
		store:   store,
		log:     log,
		bcast:   bcast,
		mgr:     mgr,
		peers:   []edgemgmt.Peer{},
	}
	app.ping = toolbox.NewPingEngine(func(snap toolbox.PingSnapshot) {
		if app.ctx != nil && !app.exiting.Load() {
			runtime.EventsEmit(app.ctx, "ping:update", snap)
		}
	})
	return app, nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.log.Infof("%s v%s 启动 (制作人: %s) · 绿色目录: %s", AppName, AppVersion, AppAuthor, a.baseDir)

	// Create built-in P2P bandwidth responder (binds strictly to active N2N virtual IP once connected)
	a.speedSrv = toolbox.NewSpeedResponder()

	a.log.SetBatchHandler(func(batch []logger.Entry) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "logs:batch", batch)
		}
	})

	a.mgr.SetStateHandler(func(st manager.Status) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "edge:state", st)
		}
		if st.State == manager.StateConnected && st.VirtualIP != "" {
			if a.speedSrv != nil {
				a.speedSrv.Bind(st.VirtualIP)
			}
			if mac := toolbox.GetTAPMAC(); mac != "" {
				a.mu.Lock()
				a.tapMAC = mac
				a.mu.Unlock()
			}
		} else if st.State == manager.StateDisconnected {
			if a.speedSrv != nil {
				a.speedSrv.Close()
			}
			a.mu.Lock()
			a.peers = []edgemgmt.Peer{}
			a.peerFailStreak = 0
			a.mu.Unlock()
			if a.ctx != nil && !a.exiting.Load() {
				runtime.EventsEmit(a.ctx, "peers:update", []edgemgmt.Peer{})
			}
		}
		a.updateTrayTooltip(st)
	})

	a.trayIcon = tray.Start(tray.Callbacks{
		OnOpen: func() {
			a.ShowWindow()
		},
		OnToggle: func() {
			st := a.mgr.Status()
			if st.State == manager.StateConnected || st.State == manager.StateConnecting {
				_ = a.mgr.Stop()
			} else if st.State == manager.StateDisconnected {
				_ = a.mgr.Start()
			}
		},
		OnRestart: func() {
			_ = a.mgr.Stop()
			time.Sleep(150 * time.Millisecond)
			_ = a.mgr.Start()
		},
		OnExitAll: func() {
			a.ShowWindow()
			a.ExitAll()
		},
		StatusLabel: func() (string, bool, bool) {
			st := a.mgr.Status()
			a.mu.RLock()
			cnt := len(a.peers)
			a.mu.RUnlock()
			coreTag := "n2n v3"
			if st.Core == config.CoreN2N6 {
				coreTag = "n2n6"
			}
			switch st.State {
			case manager.StateConnected:
				return fmt.Sprintf("[%s] 已连接 (%s) · %d 队友", coreTag, st.VirtualIP, cnt), true, false
			case manager.StateConnecting:
				return fmt.Sprintf("[%s] 正在连接...", coreTag), false, true
			case manager.StateStopping:
				return fmt.Sprintf("[%s] 正在断开...", coreTag), true, true
			default:
				return fmt.Sprintf("[%s] 未连接", coreTag), false, false
			}
		},
	})

	bgCtx, cancel := context.WithCancel(context.Background())
	a.bgCancel = cancel
	a.bgWG.Add(1)
	go a.pollPeersLoop(bgCtx)

	// Automatically verify and install TAP virtual adapter in background after initial UI paint
	go a.autoEnsureTAPOnStartup(bgCtx)
}

func (a *App) autoEnsureTAPOnStartup(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(900 * time.Millisecond):
	}
	if a.exiting.Load() {
		return
	}
	st := toolbox.CheckTAPStatus(a.baseDir)
	a.setCachedTAPMAC(st.MAC)
	if a.ctx != nil && !a.exiting.Load() {
		runtime.EventsEmit(a.ctx, "tap:status", st)
	}
	if !st.Installed || !st.Running {
		a.log.Info("检测到本机尚未就绪 TAP-Windows V9 虚拟网卡，正在首次自动安装并准备虚拟网卡环境...")
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "tap:installing", true)
		}
		updated, err := toolbox.InstallTAPDriver(a.baseDir)
		a.setCachedTAPMAC(updated.MAC)
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "tap:installing", false)
			runtime.EventsEmit(a.ctx, "tap:status", updated)
		}
		if err != nil {
			a.log.Warnf("首次自动安装 TAP 虚拟网卡未完成: %v", err)
		} else {
			a.log.Infof("TAP 虚拟网卡已自动安装并准备就绪: %s", updated.StatusText)
		}
	}
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.exiting.Load() {
		return false
	}
	cfg := a.store.Get()
	switch cfg.CloseAction {
	case "tray":
		a.HideToTray()
		return true
	case "exit":
		go a.ExitAll()
		return true
	default:
		runtime.EventsEmit(ctx, "app:close-requested")
		return true
	}
}

func (a *App) shutdown(ctx context.Context) {
	if !a.exiting.Load() {
		a.performExit(nil)
	}
}

func (a *App) updateTrayTooltip(st manager.Status) {
	if a.trayIcon == nil {
		return
	}
	coreTag := "v3"
	if st.Core == config.CoreN2N6 {
		coreTag = "n2n6"
	}
	switch st.State {
	case manager.StateConnected:
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 已连接 (%s)", AppName, coreTag, st.VirtualIP))
	case manager.StateConnecting:
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 正在连接...", AppName, coreTag))
	default:
		a.trayIcon.SetTooltip(fmt.Sprintf("%s [%s] - 未连接", AppName, coreTag))
	}
}

func (a *App) setCachedTAPMAC(mac string) {
	a.mu.Lock()
	a.tapMAC = strings.ToUpper(strings.TrimSpace(mac))
	a.mu.Unlock()
}

func (a *App) getCachedTAPMAC() string {
	a.mu.RLock()
	mac := a.tapMAC
	a.mu.RUnlock()
	if mac != "" {
		return mac
	}
	mac = toolbox.GetTAPMAC()
	if mac != "" {
		a.setCachedTAPMAC(mac)
	}
	return mac
}

func (a *App) pollPeersLoop(ctx context.Context) {
	defer a.bgWG.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	tickCount := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tickCount++
			st := a.mgr.Status()
			// For n2n v3, send a single lightweight directed broadcast every 30s; for n2n6, supernode and periodic
			// heartbeat already push PEER_INFO automatically, so background polling is 100% read-only.
			autoSync := st.Core == config.CoreV3 && (tickCount%15) == 0
			a.refreshPeers(autoSync)
		}
	}
}

func (a *App) refreshPeers(forceSync bool) []edgemgmt.Peer {
	st := a.mgr.Status()
	if st.State != manager.StateConnected && st.State != manager.StateConnecting {
		return []edgemgmt.Peer{}
	}
	cfg := a.store.Get()
	mgmtPort := st.MgmtPort
	var edgePeers []edgemgmt.Peer
	var queryErr error
	if st.Core == config.CoreN2N6 {
		if mgmtPort <= 0 {
			mgmtPort = cfg.N2N6.MgmtPort
		}
		if forceSync {
			_ = edgemgmt.SyncN2N6Peers(mgmtPort)
			time.Sleep(180 * time.Millisecond)
		}
		edgePeers, _, queryErr = edgemgmt.QueryN2N6Peers(mgmtPort)
	} else {
		if mgmtPort <= 0 {
			mgmtPort = cfg.V3.MgmtPort
		}
		if forceSync && st.VirtualIP != "" {
			edgemgmt.WakeupV3Subnet(st.VirtualIP)
			time.Sleep(200 * time.Millisecond)
		}
		edgePeers, queryErr = edgemgmt.QueryV3Peers(mgmtPort)
	}

	// Query co-located Supernode ONLY when this client is actually connected to a local supernode
	var snPeers []edgemgmt.Peer
	if st.IsLocalServer {
		snPeers = edgemgmt.QueryLocalSupernodePeers(st.Core, st.Community)
	}

	// Smooth over 1-2 transient management query timeouts without flashing empty UI;
	// if failures persist (>=3 consecutive ticks), clear stale peers so UI reflects reality.
	if queryErr != nil && len(edgePeers) == 0 && len(snPeers) == 0 {
		a.mu.Lock()
		a.peerFailStreak++
		streak := a.peerFailStreak
		if streak < 3 {
			prev := a.peers
			a.mu.Unlock()
			return prev
		}
		a.peers = []edgemgmt.Peer{}
		a.mu.Unlock()
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "peers:update", []edgemgmt.Peer{})
		}
		return []edgemgmt.Peer{}
	}

	myMAC := a.getCachedTAPMAC()
	list := edgemgmt.MergePeers(edgePeers, snPeers, myMAC, st.VirtualIP)
	if list == nil {
		list = []edgemgmt.Peer{}
	}

	a.mu.Lock()
	a.peerFailStreak = 0
	a.peers = list
	a.mu.Unlock()
	if a.ctx != nil && !a.exiting.Load() {
		runtime.EventsEmit(a.ctx, "peers:update", list)
	}
	return list
}

// ==================== Methods exposed to Frontend ====================

func (a *App) GetAppInfo() AppInfo {
	return AppInfo{
		Name:        AppName,
		Version:     AppVersion,
		Author:      AppAuthor,
		GitHubURL:   GitHubURL,
		V3Version:   a.mgr.VersionFor(config.CoreV3),
		N2N6Version: a.mgr.VersionFor(config.CoreN2N6),
		BaseDir:     a.baseDir,
	}
}

func (a *App) OpenAuthorGitHub() {
	if a.ctx != nil {
		runtime.BrowserOpenURL(a.ctx, GitHubURL)
	}
}

func (a *App) GetConfig() config.Config {
	return a.store.Get()
}

func (a *App) SaveConfig(next config.Config) (config.Config, error) {
	saved, err := a.store.Update(next)
	if err != nil {
		return saved, err
	}
	st := a.mgr.Status()
	a.bcast.SetEnabled(saved.BroadcastEnabled, st.VirtualIP)
	return saved, nil
}

func (a *App) GetStatus() manager.Status {
	return a.mgr.Status()
}

func (a *App) Connect() error {
	return a.mgr.Start()
}

func (a *App) Disconnect() error {
	return a.mgr.Stop()
}

func (a *App) SwitchCore(targetCore string) error {
	_, err := a.mgr.SwitchCore(targetCore, func(step int) {
		if a.ctx != nil && !a.exiting.Load() {
			runtime.EventsEmit(a.ctx, "core:switch-step", step)
		}
	})
	return err
}

func (a *App) GetPeers() []edgemgmt.Peer {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.peers
}

func (a *App) SyncPeers() []edgemgmt.Peer {
	return a.refreshPeers(true)
}

func (a *App) ProbeServerLatency(hostPort string) int {
	return toolbox.ProbeServerLatency(hostPort)
}

// ---- Ping Engine ----

func (a *App) GetPingSnapshot() toolbox.PingSnapshot {
	return a.ping.Snapshot()
}

func (a *App) PingSingle(target string) toolbox.PingSnapshot {
	return a.ping.PingSingle(target)
}

func (a *App) StartContinuousPing(target string) {
	a.ping.StartContinuous(target)
}

func (a *App) StopContinuousPing() toolbox.PingSnapshot {
	return a.ping.StopContinuous()
}

// ---- Share & Import Token ----

func (a *App) ExportShareToken() string {
	return a.store.Get().ExportShareToken()
}

func (a *App) ImportShareToken(token string) (config.Config, error) {
	cfg := a.store.Get()
	if err := cfg.ApplyShareToken(token); err != nil {
		return cfg, err
	}
	// If currently connected or connecting to an old room/core, cleanly disconnect first so UI & edge stay in sync
	st := a.mgr.Status()
	if st.State == manager.StateConnected || st.State == manager.StateConnecting {
		a.log.Info("导入新房间口令，正在自动断开旧房间连接以同步配置...")
		_ = a.mgr.Stop()
	}
	return a.store.Update(cfg)
}

// ---- Toolbox Methods ----

func (a *App) GetTAPStatus() toolbox.TAPStatus {
	st := toolbox.CheckTAPStatus(a.baseDir)
	a.setCachedTAPMAC(st.MAC)
	return st
}

func (a *App) InstallTAPDriver() (toolbox.TAPStatus, error) {
	a.log.Info("正在执行 TAP 虚拟网卡一键安装...")
	st, err := toolbox.InstallTAPDriver(a.baseDir)
	a.setCachedTAPMAC(st.MAC)
	if a.ctx != nil && !a.exiting.Load() {
		runtime.EventsEmit(a.ctx, "tap:status", st)
	}
	if err != nil {
		a.log.Warnf("TAP 虚拟网卡安装失败: %v", err)
	} else {
		a.log.Infof("TAP 虚拟网卡安装完成: %s", st.StatusText)
	}
	return st, err
}

func (a *App) RepairTAPDriver() (toolbox.TAPStatus, error) {
	a.log.Info("正在执行 TAP 虚拟网卡一键深度修复 (重装驱动并重置跃点)...")
	_ = a.mgr.Stop()
	st, err := toolbox.RepairTAPDriver(a.baseDir)
	a.setCachedTAPMAC(st.MAC)
	if a.ctx != nil && !a.exiting.Load() {
		runtime.EventsEmit(a.ctx, "tap:status", st)
	}
	if err != nil {
		a.log.Warnf("TAP 虚拟网卡修复失败: %v", err)
	} else {
		a.log.Infof("TAP 虚拟网卡修复完成: %s", st.StatusText)
	}
	return st, err
}

func (a *App) UninstallTAPDriver() (toolbox.TAPStatus, error) {
	a.log.Info("正在执行 TAP 虚拟网卡一键卸载...")
	_ = a.mgr.Stop()
	st, err := toolbox.UninstallTAPDriver(a.baseDir)
	a.setCachedTAPMAC("")
	if a.ctx != nil && !a.exiting.Load() {
		runtime.EventsEmit(a.ctx, "tap:status", st)
	}
	if err != nil {
		a.log.Warnf("TAP 虚拟网卡卸载失败: %v", err)
	} else {
		a.log.Info("TAP 虚拟网卡已从系统中卸载移除")
	}
	return st, err
}

func (a *App) ListAdapters() ([]toolbox.AdapterInfo, error) {
	return toolbox.ListAdapters()
}

func (a *App) SetAdapterMetric(adapterName string, metric int) error {
	return toolbox.SetInterfaceMetric(adapterName, metric)
}

func (a *App) DetectNAT(stunServer string) toolbox.NATResult {
	return toolbox.DetectNAT(stunServer)
}

func (a *App) TestPortAndBandwidth(targetIP string, port int) toolbox.PortSpeedResult {
	return toolbox.TestPortAndBandwidth(targetIP, port)
}

func (a *App) SelectGameExe() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择要绑定虚拟网卡启动的游戏主程序 (.exe)",
		Filters: []runtime.FileFilter{
			{DisplayName: "可执行文件 (*.exe)", Pattern: "*.exe"},
		},
	})
}

func (a *App) LaunchGameBound(gameExePath string) (string, error) {
	st := a.mgr.Status()
	return toolbox.LaunchGameBound(a.baseDir, st.VirtualIP, gameExePath)
}

func (a *App) CheckFirewall() winutil.FirewallStatus {
	cfg := a.store.Get()
	return winutil.CheckClientFirewall(a.mgr.BinaryPathFor(cfg.ActiveCore))
}

func (a *App) AllowFirewall() (winutil.FirewallStatus, error) {
	selfExe, _ := os.Executable()
	v3Path := a.mgr.BinaryPathFor(config.CoreV3)
	n6Path := a.mgr.BinaryPathFor(config.CoreN2N6)
	err := winutil.AllowClientFirewallElevated(v3Path, n6Path, selfExe)
	cfg := a.store.Get()
	return winutil.CheckClientFirewall(a.mgr.BinaryPathFor(cfg.ActiveCore)), err
}

func (a *App) GetRecentLogs() []logger.Entry {
	return a.log.Recent()
}

func (a *App) ClearLogs() {
	a.log.ClearUI()
}

func (a *App) OpenLogDir() error {
	return winutil.OpenFolder(a.log.Dir())
}

func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	winutil.BringWindowToFront(AppName)
}

func (a *App) HideToTray() {
	if a.ctx == nil {
		return
	}
	runtime.WindowHide(a.ctx)
	a.log.Info("主窗口已最小化到托盘")
}

func (a *App) MinimizeWindow() {
	if a.ctx != nil {
		runtime.WindowMinimise(a.ctx)
	}
}

func (a *App) RequestClose() {
	if a.ctx == nil {
		return
	}
	cfg := a.store.Get()
	switch cfg.CloseAction {
	case "tray":
		a.HideToTray()
	case "exit":
		go a.ExitAll()
	default:
		runtime.EventsEmit(a.ctx, "app:close-requested")
	}
}

func (a *App) ExitAll() {
	go a.performExit(func(step int) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "app:exit-step", step)
		}
	})
}

func (a *App) performExit(emit func(int)) {
	a.exitOnce.Do(func() {
		a.exiting.Store(true)
		a.log.Info("收到全部退出指令，正在断开组网并清理所有进程与后台线程...")

		a.ping.StopContinuous()
		if a.speedSrv != nil {
			a.speedSrv.Close()
		}
		a.mgr.Shutdown(emit)

		if emit != nil {
			emit(3)
		}
		if a.bgCancel != nil {
			a.bgCancel()
		}
		a.bgWG.Wait()

		if emit != nil {
			emit(4)
		}
		if a.trayIcon != nil {
			a.trayIcon.Close()
		}
		a.log.Info("客户端所有线程与子进程已清理完毕，正在退出")
		a.log.Close()

		if emit != nil {
			emit(5)
			time.Sleep(120 * time.Millisecond)
		}
		if a.ctx != nil {
			runtime.Quit(a.ctx)
		}
	})
}
