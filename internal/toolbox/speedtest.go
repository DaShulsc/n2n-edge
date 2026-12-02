package toolbox

import (
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const BuiltinSpeedPort = 15665

type PortSpeedResult struct {
	Target      string  `json:"target"`
	Port        int     `json:"port"`
	PortOpen    bool    `json:"port_open"`
	PortRTTMs   int     `json:"port_rtt_ms"`
	PortDetail  string  `json:"port_detail"`
	SpeedMbps   float64 `json:"speed_mbps"`
	SpeedDetail string  `json:"speed_detail"`
}

// SpeedResponder listens on TCP 15665 bound strictly to the active N2N virtual IP
// so teammates inside the virtual LAN can run 1-click P2P bandwidth tests without
// exposing the port on physical LAN or public WAN interfaces.
type SpeedResponder struct {
	mu      sync.Mutex
	ln      net.Listener
	boundIP string
	gen     uint64
}

// NewSpeedResponder creates an idle SpeedResponder; call Bind(virtualIP) once connected.
func NewSpeedResponder() *SpeedResponder {
	return &SpeedResponder{}
}

// Bind starts (or rebinds) the responder listener strictly on virtualIP:15665.
// Windows may assign the TAP IP a moment after edge reports it, so binding is retried
// in the background for up to ~15s. Passing an empty string stops the listener.
func (s *SpeedResponder) Bind(virtualIP string) {
	if s == nil {
		return
	}
	ipStr := strings.TrimSpace(strings.Split(virtualIP, "/")[0])
	if ipStr == "" {
		s.Close()
		return
	}
	parsed := net.ParseIP(ipStr)
	if parsed == nil || parsed.To4() == nil || parsed.IsUnspecified() || parsed.IsLoopback() {
		return
	}
	ipStr = parsed.To4().String()

	s.mu.Lock()
	if s.boundIP == ipStr {
		// Already bound or a retry loop for this IP is in progress
		s.mu.Unlock()
		return
	}
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
	s.gen++
	gen := s.gen
	s.boundIP = ipStr
	s.mu.Unlock()

	go func() {
		for attempt := 0; attempt < 30; attempt++ {
			s.mu.Lock()
			if s.gen != gen {
				s.mu.Unlock()
				return
			}
			ln, err := net.Listen("tcp4", net.JoinHostPort(ipStr, strconv.Itoa(BuiltinSpeedPort)))
			if err == nil {
				s.ln = ln
				s.mu.Unlock()
				s.serve(ln)
				return
			}
			s.mu.Unlock()
			time.Sleep(500 * time.Millisecond)
		}
	}()
}

func (s *SpeedResponder) serve(listener net.Listener) {
	for {
		c, err := listener.Accept()
		if err != nil {
			return
		}
		go func(conn net.Conn) {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			_, _ = io.Copy(io.Discard, conn)
		}(c)
	}
}

func (s *SpeedResponder) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	s.boundIP = ""
	if s.ln != nil {
		_ = s.ln.Close()
		s.ln = nil
	}
}

// TestPortAndBandwidth checks TCP/UDP reachability of targetIP:port and measures P2P throughput.
func TestPortAndBandwidth(targetIP string, port int) PortSpeedResult {
	targetIP = strings.TrimSpace(strings.Split(targetIP, ":")[0])
	if port <= 0 || port > 65535 {
		port = 25565
	}
	res := PortSpeedResult{
		Target: targetIP,
		Port:   port,
	}
	if targetIP == "" {
		res.PortDetail = "请输入目标队友虚拟 IP"
		return res
	}

	// 1. Test target TCP port reachability
	t0 := time.Now()
	addr := net.JoinHostPort(targetIP, strconv.Itoa(port))
	if conn, err := net.DialTimeout("tcp4", addr, 1200*time.Millisecond); err == nil {
		_ = conn.Close()
		res.PortOpen = true
		res.PortRTTMs = int(time.Since(t0).Milliseconds())
		if res.PortRTTMs <= 0 {
			res.PortRTTMs = 1
		}
		res.PortDetail = fmt.Sprintf("TCP 端口 %d 连通正常 (%dms，未被防火墙拦截)", port, res.PortRTTMs)
	} else {
		// Also check ICMP reachability to distinguish "host alive, game port not listening yet" vs "host unreachable"
		pr := PingOnce(targetIP)
		if pr.Success {
			res.PortRTTMs = pr.Latency
			res.PortDetail = fmt.Sprintf("主机可达 (%dms)，但 TCP 端口 %d 当前未开启监听或被防火墙拦截", pr.Latency, port)
		} else {
			res.PortDetail = fmt.Sprintf("目标主机 %s 与端口 %d 均无响应", targetIP, port)
		}
	}

	// 2. Measure P2P bandwidth against peer's BuiltinSpeedPort (15665) or target port if open
	speedPort := BuiltinSpeedPort
	speedConn, err := net.DialTimeout("tcp4", net.JoinHostPort(targetIP, strconv.Itoa(speedPort)), 1000*time.Millisecond)
	if err != nil && res.PortOpen {
		speedConn, err = net.DialTimeout("tcp4", addr, 1000*time.Millisecond)
	}
	if err == nil && speedConn != nil {
		defer speedConn.Close()
		buf := make([]byte, 32*1024)
		dur := 1200 * time.Millisecond
		_ = speedConn.SetWriteDeadline(time.Now().Add(dur))
		start := time.Now()
		var totalBytes int64
		for time.Since(start) < dur {
			n, werr := speedConn.Write(buf)
			if n > 0 {
				totalBytes += int64(n)
			}
			if werr != nil {
				break
			}
		}
		elapsed := time.Since(start).Seconds()
		if elapsed > 0.05 && totalBytes > 0 {
			res.SpeedMbps = (float64(totalBytes) * 8.0) / (elapsed * 1000 * 1000)
			res.SpeedDetail = fmt.Sprintf("P2P 实测吞吐带宽: %.1f Mbps (耗时 %.1fs)", res.SpeedMbps, elapsed)
			return res
		}
	}

	res.SpeedDetail = "提示：当对方也运行 N2N 边缘节点时，可免配置自动测出双方真实 TCP 吞吐带宽 (Mbps)"
	return res
}
