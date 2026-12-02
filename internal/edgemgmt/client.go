package edgemgmt

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"
)

// Peer represents a same-community teammate discovered via the local edge or local supernode management port.
type Peer struct {
	IP4Addr  string `json:"ip4addr"`
	MACAddr  string `json:"macaddr"`
	SockAddr string `json:"sockaddr"`
	Nick     string `json:"nick"`     // v3: dev_desc (-I); n2n6: OS + NAT
	Mode     string `json:"mode"`     // "P2P 直连" | "IPv6 直连" | "服务器中转" | "队友中继" | "本机服直通"
	IsP2P    bool   `json:"is_p2p"`
	OS       string `json:"os"`       // n2n6
	Version  string `json:"version"`  // n2n6
	NATType  string `json:"nat_type"` // n2n6
	LastSeen int64  `json:"last_seen"`
}

var tagSeq atomic.Uint64

// QueryV3Peers queries n2n v3.1.1 edge's local JSON management port (`r <tag> edges`).
func QueryV3Peers(mgmtPort int) ([]Peer, error) {
	if mgmtPort <= 0 {
		mgmtPort = 5647
	}
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", mgmtPort), 350*time.Millisecond)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	tag := fmt.Sprintf("%d", tagSeq.Add(1))
	_ = conn.SetDeadline(time.Now().Add(450 * time.Millisecond))
	if _, err := conn.Write([]byte(fmt.Sprintf("r %s edges\n", tag))); err != nil {
		return nil, err
	}

	var peers []Peer
	seen := make(map[string]int) // MAC -> index in peers
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			break
		}
		line := strings.TrimSpace(string(buf[:n]))
		if line == "" {
			continue
		}
		var row struct {
			Tag      string `json:"_tag"`
			Type     string `json:"_type"`
			Mode     string `json:"mode"` // "p2p" or "pSp"
			IP4Addr  string `json:"ip4addr"`
			MACAddr  string `json:"macaddr"`
			SockAddr string `json:"sockaddr"`
			Desc     string `json:"desc"`
			LastSeen int64  `json:"last_seen"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		if row.Tag != tag {
			continue
		}
		if row.Type == "end" {
			break
		}
		if row.Type != "row" {
			continue
		}
		mac := strings.ToUpper(strings.TrimSpace(row.MACAddr))
		ip := strings.TrimSpace(strings.Split(row.IP4Addr, "/")[0])
		if mac == "" && ip == "" {
			continue
		}
		key := mac
		if key == "" {
			key = ip
		}
		mode := "服务器中转"
		isP2P := false
		if row.Mode == "p2p" {
			mode = "P2P 直连"
			isP2P = true
		}
		nick := strings.TrimSpace(row.Desc)
		if nick == "" {
			if row.SockAddr != "" {
				nick = fmt.Sprintf("%s (%s)", mac, row.SockAddr)
			} else {
				nick = mac
			}
		}

		if idx, exists := seen[key]; exists {
			// Prefer entry with non-empty IP or P2P mode
			if peers[idx].IP4Addr == "" && ip != "" {
				peers[idx].IP4Addr = ip
			}
			if isP2P {
				peers[idx].Mode = mode
				peers[idx].IsP2P = true
			}
			if strings.TrimSpace(row.Desc) != "" {
				peers[idx].Nick = strings.TrimSpace(row.Desc)
			}
			continue
		}

		seen[key] = len(peers)
		peers = append(peers, Peer{
			IP4Addr:  ip,
			MACAddr:  mac,
			SockAddr: row.SockAddr,
			Nick:     nick,
			Mode:     mode,
			IsP2P:    isP2P,
			LastSeen: row.LastSeen,
		})
	}
	return peers, nil
}

// StopV3 sends a graceful `stop` write command to n2n v3 edge's management port.
func StopV3(mgmtPort int, password string) error {
	if mgmtPort <= 0 {
		mgmtPort = 5647
	}
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", mgmtPort), 350*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	tag := fmt.Sprintf("%d", tagSeq.Add(1))
	req := fmt.Sprintf("w %s:1:%s stop\n", tag, password)
	if password == "" {
		req = fmt.Sprintf("w %s:1:n2n stop\n", tag)
	}
	_, err = conn.Write([]byte(req))
	return err
}

// WakeupPeerIP sends a targeted UDP packet from our virtual IP to a specific teammate's virtual IP
// so the local edge immediately establishes layer-2 ARP / peer state with that teammate.
func WakeupPeerIP(myVirtualIP string, targetVirtualIP string) {
	myIP := net.ParseIP(strings.Split(strings.TrimSpace(myVirtualIP), "/")[0])
	dstIP := net.ParseIP(strings.Split(strings.TrimSpace(targetVirtualIP), "/")[0])
	if myIP == nil || dstIP == nil || myIP.Equal(dstIP) {
		return
	}
	myIP4 := myIP.To4()
	dstIP4 := dstIP.To4()
	if myIP4 == nil || dstIP4 == nil {
		return
	}
	go func() {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: myIP4, Port: 0})
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.WriteToUDP([]byte("N2N_HELLO"), &net.UDPAddr{IP: dstIP4, Port: 56445})
	}()
}

// WakeupV3Subnet sends a single lightweight UDP subnet-directed broadcast packet (.255)
// on the virtual /24 subnet so official n2n v3 edge refreshes peer presence without
// triggering a 254-host ARP broadcast storm.
func WakeupV3Subnet(myVirtualIP string) {
	ip := net.ParseIP(strings.Split(strings.TrimSpace(myVirtualIP), "/")[0])
	if ip == nil {
		return
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return
	}
	go func() {
		laddr := &net.UDPAddr{IP: ip4, Port: 0}
		conn, err := net.ListenUDP("udp4", laddr)
		if err != nil {
			return
		}
		defer conn.Close()
		payload := []byte("N2N_DISCOVER")
		// Single subnet-directed broadcast (.255): zero ARP Who-Has flood
		bcast := net.IPv4(ip4[0], ip4[1], ip4[2], 255)
		_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: bcast, Port: 56445})
	}()
}

// SyncN2N6Peers sends the `f` command to n2n6 edge's local UDP 5664 management port,
// instructing it to immediately pull the full online peer list from the supernode.
func SyncN2N6Peers(mgmtPort int) error {
	if mgmtPort <= 0 {
		mgmtPort = 5664
	}
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", mgmtPort), 350*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	_, err = conn.Write([]byte("f\n"))
	return err
}

// StopN2N6 sends the graceful `stop` command to n2n6 edge's local UDP 5664 management port.
func StopN2N6(mgmtPort int) error {
	if mgmtPort <= 0 {
		mgmtPort = 5664
	}
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", mgmtPort), 350*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	_, err = conn.Write([]byte("stop\n"))
	return err
}

// QueryN2N6Peers queries n2n6 edge's local UDP 5664 management port and parses `PsP_with:`, `P2P_with:`, and `Relay:`.
func QueryN2N6Peers(mgmtPort int) ([]Peer, string, error) {
	if mgmtPort <= 0 {
		mgmtPort = 5664
	}
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", mgmtPort), 400*time.Millisecond)
	if err != nil {
		return nil, "", err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := conn.Write([]byte("\n")); err != nil {
		return nil, "", err
	}

	var raw strings.Builder
	buf := make([]byte, 4096)
	got := false
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if got {
				break
			}
			return nil, "", err
		}
		got = true
		chunk := string(buf[:n])
		raw.WriteString(chunk)
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Millisecond))
	}

	return parseN2N6EdgeMgmt(raw.String())
}

func cleanWanAddr(wan string) string {
	wan = strings.TrimSpace(wan)
	if wan == "-" || wan == "0.0.0.0:0" || wan == "0.0.0.0" || strings.HasPrefix(wan, "unknown_af") {
		return ""
	}
	if strings.HasPrefix(wan, "0.0.0.0:0/") {
		return strings.TrimPrefix(wan, "0.0.0.0:0/")
	}
	return wan
}

func parseN2N6EdgeMgmt(text string) ([]Peer, string, error) {
	var peers []Peer
	section := ""
	selfNAT := ""
	seen := make(map[string]bool)

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "id  mac") || strings.HasPrefix(trimmed, "---") {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "PsP_with:"):
			section = "psp"
			continue
		case strings.HasPrefix(trimmed, "P2P_with:"):
			section = "p2p"
			continue
		case strings.HasPrefix(trimmed, "Relay:"):
			section = "relay"
			continue
		case strings.HasPrefix(trimmed, "Supernodes"), strings.HasPrefix(trimmed, "Supernode:"):
			section = "sn"
			continue
		}

		if (section == "psp" || section == "p2p" || section == "relay") && strings.HasPrefix(line, " ") {
			fields := strings.Fields(line)
			if len(fields) >= 7 {
				mac := strings.ToUpper(fields[1])
				vip := fields[2]
				if vip == "-" || vip == "0.0.0.0" {
					vip = ""
				}
				wan := cleanWanAddr(fields[3])
				ver := fields[4]
				osName := fields[5]
				nat := strings.Join(fields[6:], " ")
				key := mac
				if key == "" {
					key = vip
				}
				if key == "" || seen[key] {
					continue
				}
				seen[key] = true
				mode := "服务器中转"
				isP2P := false
				if section == "p2p" {
					isP2P = true
					if strings.Contains(wan, "[") {
						mode = "IPv6 直连"
					} else {
						mode = "P2P 直连"
					}
				} else if section == "relay" {
					mode = "队友中继"
					isP2P = true
				}
				nick := fmt.Sprintf("%s · %s", osName, nat)
				if wan != "" {
					nick = fmt.Sprintf("%s · %s · %s", osName, nat, wan)
				}
				peers = append(peers, Peer{
					IP4Addr:  vip,
					MACAddr:  mac,
					SockAddr: wan,
					Nick:     nick,
					Mode:     mode,
					IsP2P:    isP2P,
					OS:       osName,
					Version:  ver,
					NATType:  nat,
				})
			}
		}
	}
	return peers, selfNAT, nil
}

// QueryLocalSupernodePeers queries a co-located N2N Supernode running on the same machine
// (UDP 5644/5645 for v3, UDP 5646 for n2n6) and returns all online peers in the target community.
// This guarantees 100% peer visibility when the user hosts both Supernode and Edge on the same PC.
func QueryLocalSupernodePeers(core string, community string) []Peer {
	community = strings.TrimSpace(community)
	if community == "" {
		return nil
	}
	if core == "n2n6" {
		return queryLocalN2N6Supernode(5646, community)
	}
	if list := queryLocalV3Supernode(5644, community); len(list) > 0 {
		return list
	}
	return queryLocalV3Supernode(5645, community)
}

func queryLocalV3Supernode(port int, community string) []Peer {
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", port), 180*time.Millisecond)
	if err != nil {
		return nil
	}
	defer conn.Close()

	tag := fmt.Sprintf("%d", tagSeq.Add(1))
	_ = conn.SetDeadline(time.Now().Add(220 * time.Millisecond))
	if _, err := conn.Write([]byte(fmt.Sprintf("r %s edges\n", tag))); err != nil {
		return nil
	}

	var peers []Peer
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			break
		}
		line := strings.TrimSpace(string(buf[:n]))
		if line == "" {
			continue
		}
		var row struct {
			Tag       string `json:"_tag"`
			Type      string `json:"_type"`
			Community string `json:"community"`
			IP4Addr   string `json:"ip4addr"`
			MACAddr   string `json:"macaddr"`
			SockAddr  string `json:"sockaddr"`
			Desc      string `json:"desc"`
			LastSeen  int64  `json:"last_seen"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		if row.Tag != tag {
			continue
		}
		if row.Type == "end" {
			break
		}
		if row.Type != "row" {
			continue
		}
		if row.Community != "" && row.Community != community {
			continue
		}
		ip := strings.TrimSpace(strings.Split(row.IP4Addr, "/")[0])
		mac := strings.ToUpper(strings.TrimSpace(row.MACAddr))
		if ip == "" && mac == "" {
			continue
		}
		nick := strings.TrimSpace(row.Desc)
		if nick == "" {
			nick = mac
		}
		peers = append(peers, Peer{
			IP4Addr:  ip,
			MACAddr:  mac,
			SockAddr: row.SockAddr,
			Nick:     nick,
			Mode:     "本机服直通",
			IsP2P:    true,
			LastSeen: row.LastSeen,
		})
	}
	return peers
}

func queryLocalN2N6Supernode(port int, community string) []Peer {
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("127.0.0.1:%d", port), 180*time.Millisecond)
	if err != nil {
		return nil
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(220 * time.Millisecond))
	if _, err := conn.Write([]byte("\n")); err != nil {
		return nil
	}

	var raw strings.Builder
	buf := make([]byte, 4096)
	got := false
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if got {
				break
			}
			return nil
		}
		got = true
		raw.WriteString(string(buf[:n]))
		_ = conn.SetReadDeadline(time.Now().Add(35 * time.Millisecond))
	}

	// In unencrypted (-A1) mode, n2n6 truncates the wire community name to the first half (len/2).
	halfComm := community
	if len(community) > 1 {
		halfComm = community[:len(community)/2]
	}

	var peers []Peer
	curComm := ""
	inFooter := false
	for _, line := range strings.Split(raw.String(), "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "id  mac") || strings.HasPrefix(trimmed, "----") {
			if strings.Contains(trimmed, "v2.3") {
				inFooter = true
			}
			continue
		}
		if inFooter || strings.Contains(trimmed, "| cmnts ") || strings.HasPrefix(trimmed, "Total_traffic") || strings.HasPrefix(trimmed, "Offline_over_24h") {
			continue
		}
		if strings.HasPrefix(line, "  ") {
			if curComm != community && curComm != halfComm {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 7 {
				mac := strings.ToUpper(fields[1])
				vip := fields[2]
				if vip == "-" || vip == "0.0.0.0" {
					vip = ""
				}
				wan := cleanWanAddr(fields[3])
				ver := fields[4]
				osName := fields[5]
				nat := strings.Join(fields[6:], " ")
				nick := fmt.Sprintf("%s · %s", osName, nat)
				if wan != "" {
					nick = fmt.Sprintf("%s · %s · %s", osName, nat, wan)
				}
				peers = append(peers, Peer{
					IP4Addr:  vip,
					MACAddr:  mac,
					SockAddr: wan,
					Nick:     nick,
					Mode:     "本机服直通",
					IsP2P:    true,
					OS:       osName,
					Version:  ver,
					NATType:  nat,
				})
			}
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 1 {
			curComm = fields[0]
		}
	}
	return peers
}

// MergePeers combines peers discovered from the local edge management port with peers from a co-located
// local supernode (excluding our own MAC/VirtualIP) and automatically wakes up newly discovered peers.
func MergePeers(edgePeers []Peer, snPeers []Peer, myMAC string, myVIP string) []Peer {
	myMAC = strings.ToUpper(strings.TrimSpace(myMAC))
	myVIP = strings.TrimSpace(strings.Split(myVIP, "/")[0])

	var out []Peer
	byMAC := make(map[string]int)

	for _, p := range edgePeers {
		mac := strings.ToUpper(strings.TrimSpace(p.MACAddr))
		ip := strings.TrimSpace(strings.Split(p.IP4Addr, "/")[0])
		if ip == "0.0.0.0" || ip == "-" {
			ip = ""
		}
		if (myMAC != "" && mac == myMAC) || (myVIP != "" && ip != "" && ip == myVIP) {
			continue
		}
		p.MACAddr = mac
		p.IP4Addr = ip
		p.SockAddr = cleanWanAddr(p.SockAddr)
		if mac != "" {
			byMAC[mac] = len(out)
		}
		out = append(out, p)
	}

	for _, sp := range snPeers {
		mac := strings.ToUpper(strings.TrimSpace(sp.MACAddr))
		ip := strings.TrimSpace(strings.Split(sp.IP4Addr, "/")[0])
		if ip == "0.0.0.0" || ip == "-" {
			ip = ""
		}
		if (myMAC != "" && mac == myMAC) || (myVIP != "" && ip != "" && ip == myVIP) {
			continue
		}
		// Also skip any entry whose SockAddr is 127.0.0.1 (which is our own local edge on the co-located supernode)
		if strings.HasPrefix(sp.SockAddr, "127.0.0.1:") || strings.HasPrefix(sp.SockAddr, "[::1]:") {
			continue
		}
		if idx, ok := byMAC[mac]; ok {
			if out[idx].IP4Addr == "" && ip != "" {
				out[idx].IP4Addr = ip
			}
			if out[idx].SockAddr == "" && sp.SockAddr != "" {
				out[idx].SockAddr = cleanWanAddr(sp.SockAddr)
			}
			if (out[idx].Nick == "" || out[idx].Nick == mac || strings.HasPrefix(out[idx].Nick, mac)) && sp.Nick != "" && sp.Nick != mac {
				out[idx].Nick = sp.Nick
			}
		} else {
			sp.MACAddr = mac
			sp.IP4Addr = ip
			sp.SockAddr = cleanWanAddr(sp.SockAddr)
			if mac != "" {
				byMAC[mac] = len(out)
			}
			out = append(out, sp)
			// Proactively send a targeted packet to wake up layer-2 forwarding with this peer
			if myVIP != "" && ip != "" {
				WakeupPeerIP(myVIP, ip)
			}
		}
	}

	// Ensure every displayed peer has a usable display string in IP4Addr (never 0.0.0.0)
	for i := range out {
		if out[i].IP4Addr == "" || out[i].IP4Addr == "0.0.0.0" {
			out[i].IP4Addr = out[i].MACAddr
		}
	}
	return out
}
