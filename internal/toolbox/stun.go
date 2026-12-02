package toolbox

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

type NATResult struct {
	Server     string `json:"server"`
	NATType    string `json:"nat_type"`
	PublicAddr string `json:"public_addr"`
	LocalAddr  string `json:"local_addr"`
	P2PRating  string `json:"p2p_rating"` // "high" | "medium" | "low"
	Advice     string `json:"advice"`
}

const (
	stunBindingRequest = 0x0001
	stunMagicCookie    = 0x2112A442
	attrMappedAddress  = 0x0001
	attrChangeRequest  = 0x0003
	attrXorMappedAddr  = 0x0020
	attrXorMappedAddr2 = 0x8020
)

// DetectNAT performs RFC 3489 / 5389 STUN probing to classify the host's NAT behavior.
func DetectNAT(stunServer string) NATResult {
	stunServer = strings.TrimSpace(stunServer)
	if stunServer == "" {
		stunServer = "stun.miwifi.com:3478"
	}
	if !strings.Contains(stunServer, ":") {
		stunServer += ":3478"
	}

	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return NATResult{
			Server:    stunServer,
			NATType:   "检测失败 (本地套接字错误)",
			P2PRating: "low",
			Advice:    err.Error(),
		}
	}
	defer conn.Close()

	localIP := discoverLocalOutboundIP()
	lport := conn.LocalAddr().(*net.UDPAddr).Port
	localAddrStr := fmt.Sprintf("%s:%d", localIP, lport)

	// Test I (Primary STUN server)
	mapped1, err := stunQuery(conn, stunServer, 0)
	if err != nil {
		// Fallback to backup public STUN server
		for _, fb := range []string{"stun.qq.com:3478", "stun.syncthing.net:3478", "stun.l.google.com:19302"} {
			if fb == stunServer {
				continue
			}
			if m, err2 := stunQuery(conn, fb, 0); err2 == nil {
				stunServer = fb
				mapped1 = m
				err = nil
				break
			}
		}
	}
	if err != nil {
		return NATResult{
			Server:    stunServer,
			LocalAddr: localAddrStr,
			NATType:   "UDP 受阻或 STUN 超时",
			P2PRating: "low",
			Advice:    "当前网络可能封锁了 UDP，建议在 n2n6 模式下开启「WebSocket 穿透」或在 v3 下开启「强制服务器中转」",
		}
	}

	// Check if public IP matches local IP (Open Internet / Public IP)
	if strings.HasPrefix(mapped1, localIP+":") {
		return NATResult{
			Server:     stunServer,
			NATType:    "Public IP (公网直连 / 无 NAT)",
			PublicAddr: mapped1,
			LocalAddr:  localAddrStr,
			P2PRating:  "high",
			Advice:     "本机拥有公网 IPv4，可与任何类型的队友实现 100% P2P 直连，也可开启「队友互助中继」帮助全组加速",
		}
	}

	// Test II: Request response from different IP and different port (Change-Request = 0x06)
	if _, err := stunQuery(conn, stunServer, 0x06); err == nil {
		return NATResult{
			Server:     stunServer,
			NATType:    "Full Cone NAT (完全圆锥型 NAT1)",
			PublicAddr: mapped1,
			LocalAddr:  localAddrStr,
			P2PRating:  "high",
			Advice:     "最理想的 NAT 类型！P2P 打洞直连成功率极高，无需开启强制服务器中转",
		}
	}

	// Test I against a second independent STUN server using the SAME local UDP socket to test Symmetric NAT
	altServers := []string{"stun.qq.com:3478", "stun.miwifi.com:3478", "stun.syncthing.net:3478"}
	for _, alt := range altServers {
		if alt == stunServer {
			continue
		}
		if mapped2, err := stunQuery(conn, alt, 0); err == nil && mapped2 != "" {
			_, port1, _ := net.SplitHostPort(mapped1)
			_, port2, _ := net.SplitHostPort(mapped2)
			if port1 != "" && port2 != "" && port1 != port2 {
				return NATResult{
					Server:     stunServer,
					NATType:    "Symmetric NAT (对称型 NAT4)",
					PublicAddr: fmt.Sprintf("%s (端口动态变化 → %s)", mapped1, port2),
					LocalAddr:  localAddrStr,
					P2PRating:  "low",
					Advice:     "对称型 NAT 打洞较难：推荐使用 n2n6 双栈内核（优先走 IPv6 直连或队友互助中继），若在 v3 下 Ping 不通请开启「强制服务器中转」",
				}
			}
			break
		}
	}

	// Test III: Request response from same IP but different port (Change-Request = 0x02)
	if _, err := stunQuery(conn, stunServer, 0x02); err == nil {
		return NATResult{
			Server:     stunServer,
			NATType:    "Restricted Cone NAT (受限圆锥型 NAT2)",
			PublicAddr: mapped1,
			LocalAddr:  localAddrStr,
			P2PRating:  "high",
			Advice:     "良好的圆锥型 NAT！与绝大多数队友均可顺利建立 P2P 直连",
		}
	}

	return NATResult{
		Server:     stunServer,
		NATType:    "Port Restricted Cone NAT (端口受限圆锥型 NAT3)",
		PublicAddr: mapped1,
		LocalAddr:  localAddrStr,
		P2PRating:  "medium",
		Advice:     "常见的家用路由器 NAT 类型：除对方为对称型 NAT 外，均可正常打洞 P2P 直连；建议开启 n2n6「游戏主动打洞」",
	}
}

func stunQuery(conn *net.UDPConn, server string, changeFlags byte) (string, error) {
	raddr, err := net.ResolveUDPAddr("udp4", server)
	if err != nil {
		return "", err
	}
	var txID [12]byte
	_, _ = rand.Read(txID[:])

	var attrs []byte
	if changeFlags != 0 {
		// CHANGE-REQUEST attribute (type 0x0003, len 4, value: 3 zero bytes + flag byte)
		attrs = []byte{0x00, 0x03, 0x00, 0x04, 0x00, 0x00, 0x00, changeFlags}
	}

	pkt := make([]byte, 20+len(attrs))
	binary.BigEndian.PutUint16(pkt[0:2], stunBindingRequest)
	binary.BigEndian.PutUint16(pkt[2:4], uint16(len(attrs)))
	binary.BigEndian.PutUint32(pkt[4:8], stunMagicCookie)
	copy(pkt[8:20], txID[:])
	copy(pkt[20:], attrs)

	_ = conn.SetDeadline(time.Now().Add(1100 * time.Millisecond))
	if _, err := conn.WriteToUDP(pkt, raddr); err != nil {
		return "", err
	}

	buf := make([]byte, 512)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			return "", err
		}
		if n < 20 {
			continue
		}
		if string(buf[8:20]) != string(txID[:]) {
			continue
		}
		mapped := parseSTUNMappedAddr(buf[:n])
		if mapped == "" {
			return "", fmt.Errorf("STUN response missing mapped address")
		}
		return mapped, nil
	}
}

func parseSTUNMappedAddr(pkt []byte) string {
	msgLen := int(binary.BigEndian.Uint16(pkt[2:4]))
	end := 20 + msgLen
	if end > len(pkt) {
		end = len(pkt)
	}
	off := 20
	var fallback string
	for off+4 <= end {
		aType := binary.BigEndian.Uint16(pkt[off : off+2])
		aLen := int(binary.BigEndian.Uint16(pkt[off+2 : off+4]))
		valStart := off + 4
		valEnd := valStart + aLen
		if valEnd > end {
			break
		}
		val := pkt[valStart:valEnd]
		if (aType == attrXorMappedAddr || aType == attrXorMappedAddr2) && len(val) >= 8 && val[1] == 0x01 {
			port := binary.BigEndian.Uint16(val[2:4]) ^ uint16(stunMagicCookie>>16)
			ipBytes := binary.BigEndian.Uint32(val[4:8]) ^ stunMagicCookie
			ip := net.IPv4(byte(ipBytes>>24), byte(ipBytes>>16), byte(ipBytes>>8), byte(ipBytes))
			return fmt.Sprintf("%s:%d", ip.String(), port)
		}
		if aType == attrMappedAddress && len(val) >= 8 && val[1] == 0x01 {
			port := binary.BigEndian.Uint16(val[2:4])
			ip := net.IPv4(val[4], val[5], val[6], val[7])
			fallback = fmt.Sprintf("%s:%d", ip.String(), port)
		}
		// Attributes are padded to 4-byte boundary
		pad := (4 - (aLen % 4)) % 4
		off = valEnd + pad
	}
	return fallback
}

func discoverLocalOutboundIP() string {
	c, err := net.DialTimeout("udp4", "223.5.5.5:53", 500*time.Millisecond)
	if err != nil {
		return "0.0.0.0"
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

var (
	publicIPMu    sync.Mutex
	publicIPCache string
	publicIPAt    time.Time
)

// GetPublicIPv4 returns this host's public IPv4 as seen by public STUN servers (cached for 5 minutes).
// Returns "" if UDP is blocked or all STUN servers time out.
func GetPublicIPv4() string {
	publicIPMu.Lock()
	defer publicIPMu.Unlock()
	if publicIPCache != "" && time.Since(publicIPAt) < 5*time.Minute {
		return publicIPCache
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return ""
	}
	defer conn.Close()
	for _, srv := range []string{"stun.miwifi.com:3478", "stun.qq.com:3478", "stun.l.google.com:19302"} {
		mapped, err := stunQuery(conn, srv, 0)
		if err != nil || mapped == "" {
			continue
		}
		if h, _, err := net.SplitHostPort(mapped); err == nil && net.ParseIP(h) != nil {
			publicIPCache = h
			publicIPAt = time.Now()
			return h
		}
	}
	return ""
}
