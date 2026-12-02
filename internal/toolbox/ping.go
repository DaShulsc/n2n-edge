package toolbox

import (
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type PingResult struct {
	Target  string `json:"target"`
	Success bool   `json:"success"`
	Latency int    `json:"latency_ms"`
	TTL     int    `json:"ttl"`
	Line    string `json:"line"`
}

type PingSnapshot struct {
	Target  string   `json:"target"`
	Running bool     `json:"running"`
	History []int    `json:"history"`
	Lines   []string `json:"lines"`
	AvgMs   int      `json:"avg_ms"`
	MinMs   int      `json:"min_ms"`
	LossPct int      `json:"loss_pct"`
	Sent    int      `json:"sent"`
	Lost    int      `json:"lost"`
}

var (
	rePingTime = regexp.MustCompile(`(?i)[=<]\s*(\d+)\s*ms`)
	rePingTTL  = regexp.MustCompile(`(?i)TTL=(\d+)`)
)

// extractCleanHost strips URL schemes, paths, and ports to extract a pure hostname or IP.
// Preserves pure IPv6 addresses, rejects MAC addresses and flag-like inputs (starting with '-').
func extractCleanHost(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "：", ":")
	s = strings.ReplaceAll(s, "。", ".")
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	for _, prefix := range []string{"http://", "https://", "udp://", "tcp://", "ws://", "wss://"} {
		if strings.HasPrefix(low, prefix) {
			s = s[len(prefix):]
			break
		}
	}
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Reject MAC addresses (e.g. "00:FF:12:34:56:78") so they are never passed to ping.exe
	if _, err := net.ParseMAC(s); err == nil {
		return ""
	}
	// Pure IPv4 or IPv6 literal without port
	unbracketed := strings.Trim(s, "[]")
	if ip := net.ParseIP(unbracketed); ip != nil {
		return unbracketed
	}
	// Host:port or [IPv6]:port
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = strings.Trim(h, "[]")
	} else if strings.Count(s, ":") == 1 {
		s = strings.Split(s, ":")[0]
	}
	s = strings.TrimSpace(strings.Trim(s, "[]"))
	// Reject command-line flags or whitespace/shell metacharacters
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, " \t\r\n&|;<>") {
		return ""
	}
	return s
}

// PingOnce executes a single fast ICMP ping (900ms timeout) directly via ping.exe (no cmd.exe shell overhead).
func PingOnce(target string) PingResult {
	clean := extractCleanHost(target)
	if clean == "" {
		return PingResult{Target: strings.TrimSpace(target), Success: false, Line: "目标地址无效（请输入有效的 IP 或域名）"}
	}
	target = clean
	t0 := time.Now()
	cmd := exec.Command("ping.exe", "-n", "1", "-w", "900", target)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
	}
	out, err := cmd.CombinedOutput()
	text := string(out)

	if m := rePingTime.FindStringSubmatch(text); len(m) == 2 {
		ms, _ := strconv.Atoi(m[1])
		if ms <= 0 {
			ms = 1
		}
		ttl := 64
		if tm := rePingTTL.FindStringSubmatch(text); len(tm) == 2 {
			ttl, _ = strconv.Atoi(tm[1])
		}
		return PingResult{
			Target:  target,
			Success: true,
			Latency: ms,
			TTL:     ttl,
			Line:    fmt.Sprintf("来自 %s: 字节=32 时间=%dms TTL=%d", target, ms, ttl),
		}
	}

	if err == nil && (strings.Contains(text, "TTL=") || strings.Contains(text, "ttl=")) {
		ms := int(time.Since(t0).Milliseconds())
		if ms <= 0 {
			ms = 1
		}
		return PingResult{
			Target:  target,
			Success: true,
			Latency: ms,
			TTL:     64,
			Line:    fmt.Sprintf("来自 %s: 字节=32 时间=%dms TTL=64", target, ms),
		}
	}

	return PingResult{
		Target:  target,
		Success: false,
		Latency: 0,
		Line:    fmt.Sprintf("请求 %s 超时或不可达", target),
	}
}

// ProbeServerLatency measures round-trip latency to a supernode host:port or domain URL.
func ProbeServerLatency(hostPort string) int {
	host := extractCleanHost(hostPort)
	if host == "" {
		return -1
	}
	res := PingOnce(host)
	if res.Success {
		return res.Latency
	}
	return -1
}

type PingEngine struct {
	mu      sync.Mutex
	target  string
	running bool
	gen     uint64
	stopCh  chan struct{}
	history []int
	lines   []string
	sent    int
	lost    int
	onSnap  func(PingSnapshot)
}

func NewPingEngine(onSnap func(PingSnapshot)) *PingEngine {
	return &PingEngine{
		history: make([]int, 0, 12),
		lines:   make([]string, 0, 20),
		onSnap:  onSnap,
	}
}

func (p *PingEngine) Snapshot() PingSnapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.snapshotLocked()
}

func (p *PingEngine) snapshotLocked() PingSnapshot {
	hist := make([]int, len(p.history))
	copy(hist, p.history)
	lines := make([]string, len(p.lines))
	copy(lines, p.lines)

	avg, min := 0, 0
	valid := 0
	for _, v := range hist {
		if v > 0 {
			avg += v
			valid++
			if min == 0 || v < min {
				min = v
			}
		}
	}
	if valid > 0 {
		avg /= valid
	}
	loss := 0
	if p.sent > 0 {
		loss = (p.lost * 100) / p.sent
	}
	return PingSnapshot{
		Target:  p.target,
		Running: p.running,
		History: hist,
		Lines:   lines,
		AvgMs:   avg,
		MinMs:   min,
		LossPct: loss,
		Sent:    p.sent,
		Lost:    p.lost,
	}
}

func (p *PingEngine) PingSingle(target string) PingSnapshot {
	clean := extractCleanHost(target)
	if clean == "" {
		p.mu.Lock()
		p.recordLocked(PingResult{Target: strings.TrimSpace(target), Success: false, Line: "目标地址无效（请输入有效的 IP 或域名）"})
		snap := p.snapshotLocked()
		p.mu.Unlock()
		if p.onSnap != nil {
			p.onSnap(snap)
		}
		return snap
	}
	p.mu.Lock()
	myGen := p.gen
	p.mu.Unlock()

	res := PingOnce(clean)
	p.mu.Lock()
	// Discard stale single ping if a continuous ping session started/stopped in the meantime
	if p.gen != myGen {
		snap := p.snapshotLocked()
		p.mu.Unlock()
		return snap
	}
	if p.target != res.Target {
		p.target = res.Target
		p.sent = 0
		p.lost = 0
		p.history = p.history[:0]
	}
	p.recordLocked(res)
	snap := p.snapshotLocked()
	p.mu.Unlock()
	if p.onSnap != nil {
		p.onSnap(snap)
	}
	return snap
}

func (p *PingEngine) StartContinuous(target string) {
	clean := extractCleanHost(target)
	if clean == "" {
		p.PingSingle(target)
		return
	}
	p.StopContinuous()
	p.mu.Lock()
	p.gen++
	myGen := p.gen
	p.target = clean
	p.running = true
	p.sent = 0
	p.lost = 0
	p.history = p.history[:0]
	ch := make(chan struct{})
	p.stopCh = ch
	initSnap := p.snapshotLocked()
	p.mu.Unlock()

	if p.onSnap != nil {
		p.onSnap(initSnap)
	}

	runOnce := func() bool {
		res := PingOnce(clean)
		p.mu.Lock()
		if !p.running || p.gen != myGen {
			p.mu.Unlock()
			return false
		}
		p.recordLocked(res)
		snap := p.snapshotLocked()
		p.mu.Unlock()
		if p.onSnap != nil {
			p.onSnap(snap)
		}
		return true
	}

	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		if !runOnce() {
			return
		}
		for {
			select {
			case <-ch:
				return
			case <-ticker.C:
				if !runOnce() {
					return
				}
			}
		}
	}()
}

func (p *PingEngine) StopContinuous() PingSnapshot {
	p.mu.Lock()
	p.gen++
	if p.running && p.stopCh != nil {
		close(p.stopCh)
		p.stopCh = nil
	}
	p.running = false
	snap := p.snapshotLocked()
	p.mu.Unlock()
	if p.onSnap != nil {
		p.onSnap(snap)
	}
	return snap
}

func (p *PingEngine) recordLocked(res PingResult) {
	p.sent++
	if !res.Success {
		p.lost++
	}
	p.history = append(p.history, res.Latency)
	if len(p.history) > 12 {
		p.history = p.history[len(p.history)-12:]
	}
	p.lines = append(p.lines, res.Line)
	if len(p.lines) > 30 {
		p.lines = p.lines[len(p.lines)-30:]
	}
}
