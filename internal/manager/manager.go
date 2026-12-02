package manager

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"n2n-edge/internal/config"
	"n2n-edge/internal/edgemgmt"
	"n2n-edge/internal/logger"
	"n2n-edge/internal/toolbox"
	"n2n-edge/internal/winutil"
)

type State string

const (
	StateDisconnected State = "disconnected"
	StateConnecting   State = "connecting"
	StateConnected    State = "connected"
	StateStopping     State = "stopping"
)

type Status struct {
	State         State  `json:"state"`
	Core          string `json:"core"` // "v3" | "n2n6"
	PID           int    `json:"pid"`
	MgmtPort      int    `json:"mgmt_port"`
	IsLocalServer bool   `json:"is_local_server"`
	VirtualIP     string `json:"virtual_ip"`
	Server        string `json:"server"`
	Community     string `json:"community"`
	Version       string `json:"version"`
	LastError     string `json:"last_error"`
	Broadcast     bool   `json:"broadcast"`
	StartedAt     int64  `json:"started_at"`
	UptimeSec     int64  `json:"uptime_sec"`
}

type instance struct {
	core            string
	cmd             *exec.Cmd
	pid             int
	done            chan struct{}
	waitErr         error
	mgmtPort        int
	mgmtPass        string
	isLocalSN       bool
	startedAt       time.Time
	virtualIP       string
	server          string
	community       string
	intentionalStop atomic.Bool
	startedOK       atomic.Bool
	fatalErr        atomic.Bool
}

var (
	reIPv4 = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

const maxAutoReconnectAttempts = 5

var reconnectBackoff = []time.Duration{
	2 * time.Second,
	4 * time.Second,
	8 * time.Second,
	15 * time.Second,
	30 * time.Second,
}

// Manager controls the dual-core edge.exe lifecycle with strict mutex serialization,
// Windows Job Object containment, orphan cleanup, TAP IP detection, and WinIPBroadcast activation.
type Manager struct {
	opMu    sync.Mutex
	stateMu sync.RWMutex

	baseDir string
	binV3   string
	binN2N6 string
	verV3   string
	verN2N6 string
	store   *config.Store
	log     *logger.Logger
	job     *winutil.JobObject
	bcast   *toolbox.BroadcastHelper

	state            State
	cur              *instance
	lastError        string
	shuttingDown     bool
	reconnectGen     uint64
	reconnectAttempt int

	onState func(Status)
}

func New(baseDir string, store *config.Store, log *logger.Logger, bcast *toolbox.BroadcastHelper) *Manager {
	job, err := winutil.NewJobObject()
	if err != nil {
		log.Warnf("创建 Windows Job Object 失败: %v", err)
	}
	binV3 := filepath.Join(baseDir, "bin", "n2n-v3", "edge.exe")
	binN2N6 := filepath.Join(baseDir, "bin", "n2n6", "edge.exe")

	m := &Manager{
		baseDir: baseDir,
		binV3:   binV3,
		binN2N6: binN2N6,
		verV3:   "3.1.1",
		verN2N6: "2.3_7.8",
		store:   store,
		log:     log,
		job:     job,
		bcast:   bcast,
		state:   StateDisconnected,
	}
	return m
}

func (m *Manager) SetStateHandler(fn func(Status)) {
	m.stateMu.Lock()
	m.onState = fn
	m.stateMu.Unlock()
}

func (m *Manager) BinaryPathFor(core string) string {
	if core == config.CoreN2N6 {
		return m.binN2N6
	}
	return m.binV3
}

func (m *Manager) VersionFor(core string) string {
	if core == config.CoreN2N6 {
		return m.verN2N6
	}
	return m.verV3
}

func (m *Manager) Status() Status {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	cfg := m.store.Get()
	core := cfg.ActiveCore
	srv := cfg.V3.Server
	comm := cfg.V3.Community
	vip := ""
	if cfg.V3.IPMode == "static" {
		vip = StripStaticIPHost(cfg.V3.StaticIP)
	}
	if core == config.CoreN2N6 {
		srv = cfg.N2N6.Server
		comm = cfg.N2N6.Community
		if cfg.N2N6.IPMode == "static" {
			vip = StripStaticIPHost(cfg.N2N6.StaticIP)
		} else {
			vip = ""
		}
	}

	st := Status{
		State:     m.state,
		Core:      core,
		VirtualIP: vip,
		Server:    srv,
		Community: comm,
		Version:   m.VersionFor(core),
		LastError: m.lastError,
		Broadcast: m.bcast != nil && m.bcast.IsEnabled(),
	}
	if m.cur != nil {
		st.Core = m.cur.core
		st.PID = m.cur.pid
		st.MgmtPort = m.cur.mgmtPort
		st.IsLocalServer = m.cur.isLocalSN
		st.Server = m.cur.server
		st.Community = m.cur.community
		if m.cur.virtualIP != "" {
			st.VirtualIP = m.cur.virtualIP
		}
		st.StartedAt = m.cur.startedAt.Unix()
		if m.state == StateConnected || m.state == StateConnecting {
			st.UptimeSec = int64(time.Since(m.cur.startedAt).Seconds())
		}
	}
	return st
}

func (m *Manager) emitState() {
	st := m.Status()
	m.stateMu.RLock()
	fn := m.onState
	m.stateMu.RUnlock()
	if fn != nil {
		fn(st)
	}
}

func (m *Manager) setState(s State, lastErr string) {
	m.stateMu.Lock()
	m.state = s
	if lastErr != "" || s == StateConnecting || s == StateConnected {
		m.lastError = lastErr
	}
	m.stateMu.Unlock()
	m.emitState()
}

// CleanupOrphans terminates any stray edge.exe processes belonging to this application directory
// that are not owned by this Manager. Third-party N2N clients (e.g. EasyN2N) are never touched.
func (m *Manager) CleanupOrphans() int {
	m.stateMu.RLock()
	myPID := uint32(0)
	if m.cur != nil {
		myPID = uint32(m.cur.pid)
	}
	m.stateMu.RUnlock()

	procs, err := winutil.FindProcessesByName("edge.exe")
	if err != nil {
		return 0
	}
	killed := 0
	for _, p := range procs {
		if p.PID == myPID {
			continue
		}
		if !winutil.IsPathUnderDir(p.Path, m.baseDir) {
			continue
		}
		m.log.Warnf("检测到本程序残留 edge.exe (PID %d)，正在清理...", p.PID)
		if err := winutil.KillPID(p.PID); err == nil {
			killed++
		}
	}
	return killed
}

func randomPassword() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func extractServerHost(srv string) string {
	s := strings.TrimSpace(srv)
	if strings.HasPrefix(strings.ToLower(s), "http://") {
		s = s[7:]
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return strings.Trim(h, "[]")
	}
	return strings.Trim(s, "[]")
}

func isLocalIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		var ifIP net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ifIP = v.IP
		case *net.IPAddr:
			ifIP = v.IP
		}
		if ifIP != nil && ifIP.Equal(ip) {
			return true
		}
	}
	return false
}

// isLocalTargetHost checks whether srv points to this machine (loopback, hostname, local NIC IP,
// or — when checkPublic is true — this host's own public IPv4, e.g. a DDNS domain of the host's router).
func isLocalTargetHost(srv string, checkPublic bool) bool {
	host := extractServerHost(srv)
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if hn, err := os.Hostname(); err == nil && hn != "" && strings.EqualFold(host, hn) {
		return true
	}
	var ips []net.IP
	if ip := net.ParseIP(host); ip != nil {
		ips = []net.IP{ip}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return false
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	for _, ip := range ips {
		if isLocalIP(ip) {
			return true
		}
	}
	if !checkPublic {
		return false
	}
	pub := net.ParseIP(toolbox.GetPublicIPv4())
	if pub == nil {
		return false
	}
	for _, ip := range ips {
		if ip.Equal(pub) {
			return true
		}
	}
	return false
}

// SplitCommandArgs splits a CLI argument string while respecting single/double quotes and escaped quotes.
func SplitCommandArgs(s string) []string {
	var args []string
	var cur strings.Builder
	inQuote := byte(0)
	hasToken := false

	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQuote != 0 {
			if c == '\\' && i+1 < len(s) && s[i+1] == inQuote {
				cur.WriteByte(inQuote)
				i++
				continue
			}
			if c == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
			hasToken = true
		case ' ', '\t', '\r', '\n':
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteByte(c)
			hasToken = true
		}
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args
}

// sanitizeExtraArgs filters out flags that conflict with Manager-controlled options (-t, --management-password, -c, or duplicate -p).
// Extra "-l host:port" (additional/backup supernodes) remains allowed.
func sanitizeExtraArgs(extra string, hasLocalPort bool, log *logger.Logger) []string {
	tokens := SplitCommandArgs(extra)
	if len(tokens) == 0 {
		return nil
	}
	var out []string
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		lower := strings.ToLower(tok)
		// Handle --flag=value form
		if strings.HasPrefix(lower, "--management-port=") ||
			strings.HasPrefix(lower, "--management-password=") ||
			strings.HasPrefix(lower, "--community=") {
			if log != nil {
				log.Warnf("附加参数 %q 与程序内置管理参数冲突，已自动忽略（请在界面中配置）", tok)
			}
			continue
		}
		if tok == "-t" || tok == "-c" ||
			lower == "--management-port" || lower == "--management-password" ||
			lower == "--community" {
			if log != nil {
				log.Warnf("附加参数 %q 与程序内置参数冲突，已自动忽略（请在界面中配置）", tok)
			}
			if i+1 < len(tokens) && !strings.HasPrefix(tokens[i+1], "-") {
				i++
			}
			continue
		}
		if hasLocalPort && tok == "-p" {
			if log != nil {
				log.Warnf("附加参数 -p 与已配置的本地端口冲突，已自动忽略")
			}
			if i+1 < len(tokens) && !strings.HasPrefix(tokens[i+1], "-") {
				i++
			}
			continue
		}
		out = append(out, tok)
	}
	return out
}

// StripStaticIPHost extracts the bare IPv4 string from a static IP input (stripping optional "static:"/"dhcp:" and "/prefix").
func StripStaticIPHost(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "static:")
	s = strings.TrimPrefix(s, "dhcp:")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

// ValidateStaticIP validates a user-specified static IPv4 (or IPv4/CIDR), enforcing private RFC1918 subnets unless skipIPCheck is true.
func ValidateStaticIP(raw string, skipIPCheck bool) error {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "static:")
	s = strings.TrimPrefix(s, "dhcp:")
	if s == "" {
		return nil
	}
	ipPart := s
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		ipPart = s[:idx]
		prefix, err := strconv.Atoi(s[idx+1:])
		if err != nil || prefix < 8 || prefix > 30 {
			return fmt.Errorf("静态虚拟 IP 子网掩码格式无效: %s", raw)
		}
	}
	ip := net.ParseIP(ipPart)
	if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsMulticast() {
		return fmt.Errorf("静态虚拟 IP 格式无效: %s", raw)
	}
	if !skipIPCheck && !ip.IsPrivate() {
		return fmt.Errorf("静态虚拟 IP (%s) 不在常规私网段 (10.x / 172.16-31.x / 192.168.x)，如需使用特殊网段请开启跳过 IP 网段校验", raw)
	}
	return nil
}

func extractServerPort(srv string) int {
	if _, pStr, err := net.SplitHostPort(srv); err == nil {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	if idx := strings.LastIndexByte(srv, ':'); idx >= 0 {
		if p, err := strconv.Atoi(srv[idx+1:]); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	return 7654
}

// detectLocalSupernode checks if supernode.exe is running on this machine on the given UDP port,
// and identifies whether it is running the v3 or n2n6 core.
func detectLocalSupernode(port int) (running bool, snCore string) {
	if port <= 0 {
		port = 7654
	}
	owners, err := winutil.FindUDPPids(port)
	if err != nil {
		return false, ""
	}
	hasSN := false
	for _, o := range owners {
		if strings.EqualFold(o.Name, "supernode.exe") {
			hasSN = true
			break
		}
	}
	if !hasSN {
		return false, ""
	}
	if owners6, err := winutil.FindUDPPids(5646); err == nil {
		for _, o := range owners6 {
			if strings.EqualFold(o.Name, "supernode.exe") {
				return true, config.CoreN2N6
			}
		}
	}
	if ownersAlt, err := winutil.FindUDPPids(port + 1); err == nil {
		for _, o := range ownersAlt {
			if strings.EqualFold(o.Name, "supernode.exe") {
				return true, config.CoreN2N6
			}
		}
	}
	return true, config.CoreV3
}

func (m *Manager) cancelAutoReconnect() {
	m.stateMu.Lock()
	m.reconnectGen++
	m.reconnectAttempt = 0
	m.stateMu.Unlock()
}

func (m *Manager) Start() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.cancelAutoReconnect()
	return m.startLocked()
}

func (m *Manager) startLocked() error {
	m.stateMu.RLock()
	curState := m.state
	shutting := m.shuttingDown
	m.stateMu.RUnlock()
	if shutting {
		return errors.New("程序正在退出")
	}
	if curState != StateDisconnected {
		return fmt.Errorf("当前状态为 %s", curState)
	}

	cfg := m.store.Get()
	core := cfg.ActiveCore
	binPath := m.BinaryPathFor(core)
	if _, err := os.Stat(binPath); err != nil {
		msg := fmt.Sprintf("未找到 [%s] edge.exe (%s)", core, binPath)
		m.log.Error(msg)
		m.setState(StateDisconnected, msg)
		return errors.New(msg)
	}

	var srv, cliSrv, comm, staticIP string
	var mgmtPort int
	var mgmtPass string
	var isLocalSN bool
	var args []string

	if core == config.CoreN2N6 {
		c6 := cfg.N2N6
		srv = config.NormalizeServerForCLI(c6.Server, config.CoreN2N6)
		comm = strings.TrimSpace(c6.Community)
		if srv == "" || comm == "" {
			msg := "请填写服务器地址和小组名称"
			m.setState(StateDisconnected, msg)
			return errors.New(msg)
		}
		if c6.IPMode == "static" && strings.TrimSpace(c6.StaticIP) != "" {
			if err := ValidateStaticIP(c6.StaticIP, c6.SkipIPCheck); err != nil {
				m.log.Warn(err.Error())
				m.setState(StateDisconnected, err.Error())
				return err
			}
		}
	} else {
		c3 := cfg.V3
		srv = config.NormalizeServerForCLI(c3.Server, config.CoreV3)
		comm = strings.TrimSpace(c3.Community)
		if srv == "" || comm == "" {
			msg := "请填写服务器地址和小组名称"
			m.setState(StateDisconnected, msg)
			return errors.New(msg)
		}
		if c3.IPMode == "static" && strings.TrimSpace(c3.StaticIP) != "" {
			if err := ValidateStaticIP(c3.StaticIP, c3.SkipIPCheck); err != nil {
				m.log.Warn(err.Error())
				m.setState(StateDisconnected, err.Error())
				return err
			}
		}
	}

	// Smart co-located Supernode detection:
	// ONLY when the configured target host actually points to THIS machine (loopback / local NIC IP / hostname),
	// verify core match with local supernode.exe and route via 127.0.0.1. Remote servers are never hijacked.
	cliSrv = srv
	targetPort := extractServerPort(srv)
	// Probe the local supernode first (cheap, in-process); only then check whether the target host is this machine,
	// including the host's own public IP / DDNS domain (STUN lookup only runs when a local supernode exists).
	if localSN, snCore := detectLocalSupernode(targetPort); localSN && isLocalTargetHost(srv, true) {
		if snCore != "" && snCore != core {
			snLabel := "n2n v3 标准"
			if snCore == config.CoreN2N6 {
				snLabel = "n2n6 双栈"
			}
			msg := fmt.Sprintf("检测到本机超级节点正在运行【%s】模式，请将本客户端也切换至【%s】模式以保持一致", snLabel, snLabel)
			m.log.Warn(msg)
			m.setState(StateDisconnected, msg)
			return errors.New(msg)
		}
		isLocalSN = true
		loopbackSrv := fmt.Sprintf("127.0.0.1:%d", targetPort)
		if cliSrv != loopbackSrv {
			m.log.Infof("检测到本机正在运行超级节点 (UDP %d)，已自动将本机连接路由至 %s 本地直连（绕过 NAT 回环与 VPN 代理干扰，分享口令仍保持 %s）", targetPort, loopbackSrv, srv)
			cliSrv = loopbackSrv
		}
	}

	if core == config.CoreN2N6 {
		c6 := cfg.N2N6
		mgmtPort = c6.MgmtPort
		if mgmtPort <= 0 || mgmtPort == 5644 || mgmtPort == 5645 || mgmtPort == 5646 {
			mgmtPort = 5664
		}
		args = []string{"-c", comm, "-l", cliSrv, "-t", fmt.Sprintf("%d", mgmtPort)}
		if bSrv := config.NormalizeServerForCLI(c6.BackupServer, config.CoreN2N6); bSrv != "" {
			args = append(args, "-l", bSrv)
		}
		if c6.IPMode == "static" && strings.TrimSpace(c6.StaticIP) != "" {
			staticIP = strings.TrimSpace(c6.StaticIP)
			args = append(args, "-a", staticIP)
		}
		if key := strings.TrimSpace(c6.Key); key != "" {
			args = append(args, "-k", key)
			switch c6.Cipher {
			case "A2", "A3", "A4", "A5":
				args = append(args, "-"+c6.Cipher)
			default:
				args = append(args, "-A4")
			}
		} else {
			args = append(args, "-A1")
		}
		if c6.GamingMode {
			args = append(args, "-G")
		}
		if c6.WSMode {
			args = append(args, "-w")
		}
		if c6.Multicast {
			args = append(args, "-E")
		}
		if c6.PacketFwd {
			args = append(args, "-r")
		}
		if c6.RelayStance != 1 {
			args = append(args, "-Z", fmt.Sprintf("%d", c6.RelayStance))
		}
		if tok := strings.TrimSpace(c6.ServerToken); tok != "" {
			args = append(args, "-T", tok)
		}
		switch c6.IPStack {
		case "4":
			args = append(args, "-4")
		case "6":
			args = append(args, "-6")
		}
		if adp := strings.TrimSpace(c6.AdapterName); adp != "" {
			args = append(args, "-d", adp)
		}
		if rt := strings.TrimSpace(c6.CustomRoute); rt != "" {
			args = append(args, "-R", rt)
		}
		hasLocalPort := c6.LocalPort > 0 && c6.LocalPort <= 65535
		if hasLocalPort {
			args = append(args, "-p", fmt.Sprintf("%d", c6.LocalPort))
		}
		if extra := strings.TrimSpace(c6.ExtraArgs); extra != "" {
			args = append(args, sanitizeExtraArgs(extra, hasLocalPort, m.log)...)
		}
	} else {
		c3 := cfg.V3
		mgmtPort = c3.MgmtPort
		if mgmtPort <= 0 || mgmtPort == 5644 || mgmtPort == 5645 || mgmtPort == 5646 {
			mgmtPort = 5647
		}
		mgmtPass = randomPassword()
		args = []string{
			"-c", comm,
			"-l", cliSrv,
			"-t", fmt.Sprintf("%d", mgmtPort),
			"--management-password", mgmtPass,
		}
		if c3.IPMode == "static" && strings.TrimSpace(c3.StaticIP) != "" {
			staticIP = strings.TrimSpace(c3.StaticIP)
			args = append(args, "-a", staticIP)
		}
		if key := strings.TrimSpace(c3.Key); key != "" {
			args = append(args, "-k", key)
			switch c3.Cipher {
			case "A2", "A3", "A4", "A5":
				args = append(args, "-"+c3.Cipher)
			default:
				args = append(args, "-A3")
			}
		}
		if nick := strings.TrimSpace(c3.Nickname); nick != "" {
			args = append(args, "-I", nick)
		}
		if c3.Multicast {
			args = append(args, "-E")
		}
		if c3.ForceRelay {
			args = append(args, "-S1")
		}
		if c3.PacketFwd {
			args = append(args, "-r")
		}
		if c3.HeaderEnc {
			args = append(args, "-H")
		}
		if c3.Compress == "z1" || c3.Compress == "z2" {
			args = append(args, "-"+c3.Compress)
		}
		if c3.MTU >= 576 && c3.MTU != 1390 {
			args = append(args, "-M", fmt.Sprintf("%d", c3.MTU))
		}
		if adp := strings.TrimSpace(c3.AdapterName); adp != "" {
			args = append(args, "-d", adp)
		}
		hasLocalPort := c3.LocalPort > 0 && c3.LocalPort <= 65535
		if hasLocalPort {
			args = append(args, "-p", fmt.Sprintf("%d", c3.LocalPort))
		}
		if extra := strings.TrimSpace(c3.ExtraArgs); extra != "" {
			args = append(args, sanitizeExtraArgs(extra, hasLocalPort, m.log)...)
		}
	}

	m.setState(StateConnecting, "")

	// Clean up any stray edge.exe belonging to this app holding TAP adapter
	if n := m.CleanupOrphans(); n > 0 {
		time.Sleep(250 * time.Millisecond)
	}

	// Ensure TAP-Windows V9 (tap0901) virtual adapter is installed and running automatically
	tapSt := toolbox.CheckTAPStatus(m.baseDir)
	if !tapSt.Installed || !tapSt.Running {
		m.log.Info("检测到本机尚未就绪 TAP 虚拟网卡，正在自动安装并启用虚拟网卡环境...")
		var err error
		tapSt, err = toolbox.InstallTAPDriver(m.baseDir)
		if err != nil || !tapSt.Installed {
			msg := "自动安装 TAP 虚拟网卡未完成，请在「工具箱 → TAP 虚拟网卡驱动管理」点击一键安装或修复"
			m.log.Warnf("%s: %v", msg, err)
			m.setState(StateDisconnected, msg)
			return errors.New(msg)
		}
		m.log.Infof("TAP 虚拟网卡环境已自动准备就绪: %s", tapSt.StatusText)
	} else if tapSt.AdapterName != "" {
		// Ensure the TAP interface is administratively enabled in Windows network connections
		enCmd := exec.Command("netsh", "interface", "set", "interface", tapSt.AdapterName, "admin=enabled")
		enCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = enCmd.Run()
	}

	// Sanitize log args
	safeArgs := make([]string, len(args))
	copy(safeArgs, args)
	for i := range safeArgs {
		if (safeArgs[i] == "-k" || safeArgs[i] == "-T" || safeArgs[i] == "--management-password") && i+1 < len(safeArgs) {
			safeArgs[i+1] = "******"
		}
	}
	m.log.Infof("正在启动 [%s] edge.exe，参数: %s", core, strings.Join(safeArgs, " "))

	cmd := exec.Command(binPath, args...)
	cmd.Dir = filepath.Dir(binPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.setState(StateDisconnected, err.Error())
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.setState(StateDisconnected, err.Error())
		return err
	}

	if err := cmd.Start(); err != nil {
		msg := fmt.Sprintf("启动 [%s] edge.exe 失败: %v", core, err)
		m.log.Error(msg)
		m.setState(StateDisconnected, msg)
		return errors.New(msg)
	}

	pid := cmd.Process.Pid
	if m.job != nil {
		_ = m.job.AssignPID(pid)
	}

	inst := &instance{
		core:      core,
		cmd:       cmd,
		pid:       pid,
		done:      make(chan struct{}),
		mgmtPort:  mgmtPort,
		mgmtPass:  mgmtPass,
		isLocalSN: isLocalSN,
		startedAt: time.Now(),
		virtualIP: StripStaticIPHost(staticIP),
		server:    srv,
		community: comm,
	}

	m.stateMu.Lock()
	m.cur = inst
	m.stateMu.Unlock()

	go m.pipeReader(inst, stdout)
	go m.pipeReader(inst, stderr)
	go m.waitProcess(inst)

	// Wait up to 2.2s to verify process stays alive or completes handshake
	deadline := time.Now().Add(2200 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-inst.done:
			m.stateMu.RLock()
			lastErr := m.lastError
			m.stateMu.RUnlock()
			if lastErr == "" {
				lastErr = fmt.Sprintf("edge.exe 退出 (%v)，请检查服务器地址或虚拟网卡状态", inst.waitErr)
			}
			m.stateMu.Lock()
			if m.cur == inst {
				m.cur = nil
			}
			m.stateMu.Unlock()
			m.setState(StateDisconnected, lastErr)
			return errors.New(lastErr)
		default:
		}
		m.stateMu.RLock()
		curS := m.state
		vip := inst.virtualIP
		m.stateMu.RUnlock()
		if curS == StateConnected && vip != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Process survived startup verification: eligible for automatic reconnect if it crashes later
	inst.startedOK.Store(true)

	// If still in StateConnecting (waiting for remote supernode REGISTER_SUPER_ACK),
	// do NOT fake StateConnected or read stale TAP IP; monitor handshake timeout in background.
	go func(target *instance) {
		time.Sleep(7 * time.Second)
		m.stateMu.Lock()
		if m.cur == target && m.state == StateConnecting && m.lastError == "" {
			m.lastError = "等待超级节点握手响应超时，请确认服务器已开启、端口已放行且双端内核模式一致"
		}
		stillConnecting := m.cur == target && m.state == StateConnecting
		m.stateMu.Unlock()
		if stillConnecting {
			m.emitState()
		}
	}(inst)

	return nil
}

func (m *Manager) onConnected(inst *instance) {
	m.stateMu.Lock()
	vip := inst.virtualIP
	wasConn := m.state == StateConnected
	m.reconnectAttempt = 0
	m.stateMu.Unlock()

	m.setState(StateConnected, "")
	if !wasConn || vip != "" {
		m.log.Infof("[%s] 已成功加入虚拟局域网 (PID %d · 虚拟 IP: %s)", inst.core, inst.pid, vip)
	}

	// Activate WinIPBroadcast & metric=1 & peer discovery
	cfg := m.store.Get()
	if cfg.AutoMetric1 && !wasConn {
		go func() { _ = toolbox.SetInterfaceMetric("", 1) }()
	}
	if m.bcast != nil && vip != "" {
		m.bcast.Start(vip)
	}
	if inst.core == config.CoreN2N6 {
		go func() {
			time.Sleep(250 * time.Millisecond)
			_ = edgemgmt.SyncN2N6Peers(inst.mgmtPort)
		}()
	} else if vip != "" {
		edgemgmt.WakeupV3Subnet(vip)
	}
}

func (m *Manager) pipeReader(inst *instance, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 64*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		lvl := logger.LevelInfo
		switch {
		case strings.Contains(low, "error") || strings.Contains(low, "unable to open") || strings.Contains(low, "no tap"):
			lvl = logger.LevelError
		case strings.Contains(low, "warning"):
			lvl = logger.LevelWarn
		}
		m.log.LogRaw(lvl, line)

		// Capture genuine TAP open failure (do NOT match normal "[wintap.c:xxx] Open device" info logs!)
		if strings.Contains(low, "no tap") ||
			strings.Contains(low, "no windows tap") ||
			strings.Contains(low, "unable to open tap") ||
			strings.Contains(low, "failed to open tap") ||
			(strings.Contains(low, "error") && strings.Contains(low, "tap") && !strings.Contains(low, "assigned ip")) {
			inst.fatalErr.Store(true)
			m.stateMu.Lock()
			m.lastError = "未能打开 TAP 虚拟网卡，请打开「工具箱 → TAP 虚拟网卡驱动管理」点击一键修复"
			m.stateMu.Unlock()
		}

		// Capture domain resolution, auth, or timeout errors clearly
		if strings.Contains(low, "failed to resolve supernode") || strings.Contains(low, "fails to resolve supernode") {
			m.stateMu.Lock()
			m.lastError = "无法解析该服务器网址/域名，请检查网址拼写或网络连接"
			m.stateMu.Unlock()
			m.emitState()
		} else if strings.Contains(low, "authentication error") || strings.Contains(low, "register_super_nak") {
			inst.fatalErr.Store(true)
			m.stateMu.Lock()
			m.lastError = "服务器拒绝接入：请检查接入令牌、加密密钥或虚拟 IP 是否冲突"
			m.stateMu.Unlock()
			m.emitState()
		} else if strings.Contains(low, "supernode not responding") {
			m.stateMu.Lock()
			m.lastError = "超级节点无响应，正在尝试重新连接…"
			m.stateMu.Unlock()
			m.emitState()
		}

		// Strictly parse assigned virtual IP ONLY from genuine TAP IP assignment lines
		// v3: "created local tap device IP: 10.x.x.x" or "Open device [name=...][ip=10.x.x.x]"
		// n2n6: "TAP interface configured with IP 10.64.0.x/24" or "keeping 10.64.0.x"
		if strings.Contains(low, "created local tap device ip") ||
			strings.Contains(low, "tap interface configured with ip") ||
			strings.Contains(low, "[ip=") ||
			strings.Contains(low, "keeping ") {
			for _, ipMatch := range reIPv4.FindAllString(line, -1) {
				parsed := net.ParseIP(ipMatch)
				if parsed == nil || parsed.To4() == nil || parsed.IsUnspecified() || parsed.IsLoopback() || parsed.IsMulticast() {
					continue
				}
				m.stateMu.Lock()
				changed := inst.virtualIP != ipMatch
				inst.virtualIP = ipMatch
				m.stateMu.Unlock()
				if changed {
					m.onConnected(inst)
				}
				break
			}
		}

		if strings.Contains(low, "[ok] edge") || strings.Contains(low, "supernode connected") {
			m.onConnected(inst)
		}
	}
}

func (m *Manager) waitProcess(inst *instance) {
	inst.waitErr = inst.cmd.Wait()
	close(inst.done)

	m.stateMu.Lock()
	isCur := m.cur == inst
	intentional := inst.intentionalStop.Load()
	shutting := m.shuttingDown
	gen := m.reconnectGen
	attempt := m.reconnectAttempt
	if isCur {
		m.cur = nil
	}
	shouldReconnect := isCur && !intentional && !shutting && inst.startedOK.Load() && !inst.fatalErr.Load() && attempt < maxAutoReconnectAttempts
	if shouldReconnect {
		m.reconnectAttempt = attempt + 1
	}
	m.stateMu.Unlock()

	if m.bcast != nil && isCur {
		m.bcast.Stop()
	}
	if !isCur || intentional || shutting {
		return
	}

	m.log.Warnf("[%s] edge.exe (PID %d) 已断开退出: %v", inst.core, inst.pid, inst.waitErr)

	if shouldReconnect {
		delay := reconnectBackoff[attempt]
		msg := fmt.Sprintf("连接意外中断，%d 秒后自动重连 (%d/%d)...", int(delay.Seconds()), attempt+1, maxAutoReconnectAttempts)
		m.log.Warn(msg)
		m.setState(StateDisconnected, msg)
		go m.scheduleReconnect(gen, attempt+1, delay)
		return
	}

	if inst.startedOK.Load() && !inst.fatalErr.Load() && attempt >= maxAutoReconnectAttempts {
		msg := "连接多次意外中断，已停止自动重连，请检查网络或服务器状态后手动重连"
		m.log.Warn(msg)
		m.setState(StateDisconnected, msg)
		return
	}

	m.setState(StateDisconnected, "")
}

func (m *Manager) scheduleReconnect(gen uint64, attempt int, delay time.Duration) {
	deadline := time.Now().Add(delay)
	for time.Now().Before(deadline) {
		m.stateMu.RLock()
		aborted := m.shuttingDown || m.reconnectGen != gen
		m.stateMu.RUnlock()
		if aborted {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}

	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.stateMu.RLock()
	aborted := m.shuttingDown || m.reconnectGen != gen || m.state != StateDisconnected
	m.stateMu.RUnlock()
	if aborted {
		return
	}

	m.log.Infof("正在执行第 %d/%d 次自动重连...", attempt, maxAutoReconnectAttempts)
	if err := m.startLocked(); err != nil {
		m.stateMu.Lock()
		stillValid := !m.shuttingDown && m.reconnectGen == gen && m.state == StateDisconnected
		nextAttempt := m.reconnectAttempt
		if stillValid && nextAttempt < maxAutoReconnectAttempts {
			m.reconnectAttempt = nextAttempt + 1
		}
		m.stateMu.Unlock()

		if stillValid && nextAttempt < maxAutoReconnectAttempts {
			nextDelay := reconnectBackoff[nextAttempt]
			msg := fmt.Sprintf("自动重连失败 (%v)，%d 秒后重试 (%d/%d)...", err, int(nextDelay.Seconds()), nextAttempt+1, maxAutoReconnectAttempts)
			m.log.Warn(msg)
			m.setState(StateDisconnected, msg)
			go m.scheduleReconnect(gen, nextAttempt+1, nextDelay)
		}
	}
}

func (m *Manager) Stop() error {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.cancelAutoReconnect()
	return m.stopLocked()
}

func (m *Manager) stopLocked() error {
	m.stateMu.RLock()
	inst := m.cur
	curState := m.state
	m.stateMu.RUnlock()

	if m.bcast != nil {
		m.bcast.Stop()
	}
	if curState == StateDisconnected || inst == nil {
		return nil
	}

	inst.intentionalStop.Store(true)
	m.setState(StateStopping, "")
	m.log.Infof("正在断开并停止 [%s] edge.exe (PID %d)...", inst.core, inst.pid)

	// 1. Send graceful stop command via local management port
	if inst.core == config.CoreN2N6 {
		_ = edgemgmt.StopN2N6(inst.mgmtPort)
	} else {
		_ = edgemgmt.StopV3(inst.mgmtPort, inst.mgmtPass)
	}

	// 2. Wait up to 650ms for graceful exit, then force terminate exact PID immediately
	select {
	case <-inst.done:
		m.log.Infof("[%s] edge.exe (PID %d) 已正常退出", inst.core, inst.pid)
	case <-time.After(650 * time.Millisecond):
		_ = winutil.KillPID(uint32(inst.pid))
		select {
		case <-inst.done:
		case <-time.After(1200 * time.Millisecond):
		}
		m.log.Infof("[%s] edge.exe (PID %d) 已停止并释放虚拟网卡", inst.core, inst.pid)
	}

	m.stateMu.Lock()
	if m.cur == inst {
		m.cur = nil
	}
	m.stateMu.Unlock()
	m.setState(StateDisconnected, "")
	return nil
}

// SwitchCore strictly serializes switching between n2n v3 and n2n6 edge cores.
// Guarantees old edge.exe is 100% terminated and TAP handle released before launching new core.
func (m *Manager) SwitchCore(targetCore string, onStep func(step int)) (wasConnected bool, err error) {
	if targetCore != config.CoreV3 && targetCore != config.CoreN2N6 {
		return false, fmt.Errorf("未知内核: %s", targetCore)
	}

	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.cancelAutoReconnect()

	m.stateMu.RLock()
	wasConnected = m.state == StateConnected || m.state == StateConnecting
	m.stateMu.RUnlock()

	curCore := m.store.Get().ActiveCore
	if curCore == targetCore && !wasConnected {
		return false, nil
	}

	m.log.Infof("开始切换客户端内核: %s → %s (原连接状态: %v)", curCore, targetCore, wasConnected)

	if wasConnected {
		if onStep != nil {
			onStep(0) // Step 0: stopping old edge
		}
		_ = m.stopLocked()
		if onStep != nil {
			onStep(1) // Step 1: verifying exit & releasing TAP handle
		}
		m.CleanupOrphans()
		time.Sleep(200 * time.Millisecond)
	}

	if _, err := m.store.SetActiveCore(targetCore); err != nil {
		return wasConnected, err
	}
	m.emitState()

	if wasConnected {
		if onStep != nil {
			onStep(2) // Step 2: starting new edge
		}
		if err := m.startLocked(); err != nil {
			return true, err
		}
		if onStep != nil {
			onStep(3)
		}
	}

	return wasConnected, nil
}

func (m *Manager) Shutdown(onStep func(step int)) {
	m.stateMu.Lock()
	m.shuttingDown = true
	m.reconnectGen++
	m.reconnectAttempt = 0
	m.stateMu.Unlock()

	if onStep != nil {
		onStep(0)
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	_ = m.stopLocked()
	if onStep != nil {
		onStep(1)
	}
	if m.job != nil {
		_ = m.job.Close()
		m.job = nil
	}
	m.CleanupOrphans()
	if onStep != nil {
		onStep(2)
	}
}
