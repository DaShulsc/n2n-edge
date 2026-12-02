package config

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	CoreV3   = "v3"
	CoreN2N6 = "n2n6"
)

type ServerBookmark struct {
	Host string `json:"host"`
	Note string `json:"note"`
}

type V3EdgeConfig struct {
	Server       string `json:"server"`
	Community    string `json:"community"`
	Key          string `json:"key"`
	Cipher       string `json:"cipher"`        // "A1"(none) | "A2"(twofish) | "A3"(aes) | "A4"(chacha20) | "A5"(speck)
	IPMode       string `json:"ip_mode"`       // "auto" | "static"
	StaticIP     string `json:"static_ip"`     // e.g. "10.128.255.10"
	SkipIPCheck  bool   `json:"skip_ip_check"` // EasyN2N 3.3: allow non-standard subnet IPs
	Nickname     string `json:"nickname"`      // -I <desc>
	Multicast    bool   `json:"multicast"`     // -E
	ForceRelay   bool   `json:"force_relay"`   // -S1
	PacketFwd    bool   `json:"packet_fwd"`    // -r
	HeaderEnc    bool   `json:"header_enc"`    // -H
	Compress     string `json:"compress"`      // "" | "z1"(lzo) | "z2"(zstd)
	AdapterName  string `json:"adapter_name"`  // -d <tap_name>
	MTU          int    `json:"mtu"`           // -M <mtu>
	LocalPort    int    `json:"local_port"`    // -p <port>
	MgmtPort     int    `json:"mgmt_port"`     // -t <port>, default 5647
	ExtraArgs    string `json:"extra_args"`
}

type N2N6EdgeConfig struct {
	Server       string `json:"server"`
	BackupServer string `json:"backup_server"` // second -l <host:port>
	Community    string `json:"community"`
	Key          string `json:"key"`
	Cipher       string `json:"cipher"`       // "A1".."A5"
	IPMode       string `json:"ip_mode"`      // "auto" | "static"
	StaticIP     string `json:"static_ip"`    // e.g. "10.64.0.8"
	SkipIPCheck  bool   `json:"skip_ip_check"`
	GamingMode   bool   `json:"gaming_mode"`  // -G active peer probing
	WSMode       bool   `json:"ws_mode"`      // -w WebSocket relay
	RelayStance  int    `json:"relay_stance"` // -Z 0..3 (2=willing, 0=refuse)
	ServerToken  string `json:"server_token"` // -T <token> (matches supernode -E)
	IPStack      string `json:"ip_stack"`     // "dual" | "4" | "6"
	Multicast    bool   `json:"multicast"`    // -E
	PacketFwd    bool   `json:"packet_fwd"`   // -r
	CustomRoute  string `json:"custom_route"` // -R <dest/len,gw>
	AdapterName  string `json:"adapter_name"` // -d <tap_name>
	LocalPort    int    `json:"local_port"`   // -p <port>
	MgmtPort     int    `json:"mgmt_port"`    // -t <port>, default 5664
	ExtraArgs    string `json:"extra_args"`
}

type Config struct {
	ActiveCore       string           `json:"active_core"` // "v3" | "n2n6"
	SavedServers     []ServerBookmark `json:"saved_servers"`
	V3               V3EdgeConfig     `json:"v3"`
	N2N6             N2N6EdgeConfig   `json:"n2n6"`
	BroadcastEnabled bool             `json:"broadcast_enabled"` // WinIPBroadcast global broadcast relay
	AutoMetric1      bool             `json:"auto_metric_1"`     // Auto set TAP interface metric = 1 on connect
	CloseAction      string           `json:"close_action"`      // "ask" | "tray" | "exit"
	Theme            string           `json:"theme"`             // "dark" | "light"
	LogLevel         string           `json:"log_level"`
	LogMaxSizeMB     int              `json:"log_max_size_mb"`
	LogMaxBackups    int              `json:"log_max_backups"`
}

func Default() Config {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "DaShu-PC"
	}
	return Config{
		ActiveCore: CoreV3,
		SavedServers: []ServerBookmark{
			{Host: "127.0.0.1:7654", Note: "本机自建超级节点"},
		},
		V3: V3EdgeConfig{
			Server:    "127.0.0.1:7654",
			Community: "mynetwork",
			Key:       "",
			Cipher:    "A4",
			IPMode:    "auto",
			StaticIP:  "10.128.255.10",
			Nickname:  hostname,
			Multicast: true,
			MTU:       1380,
			MgmtPort:  5647,
		},
		N2N6: N2N6EdgeConfig{
			Server:      "127.0.0.1:7654",
			Community:   "mynetwork",
			Key:         "",
			Cipher:      "A4",
			IPMode:      "auto",
			StaticIP:    "10.64.0.8",
			GamingMode:  true,
			WSMode:      false,
			RelayStance: 2,
			IPStack:     "dual",
			Multicast:   true,
			MgmtPort:    5664,
		},
		BroadcastEnabled: true,
		AutoMetric1:      true,
		CloseAction:      "ask",
		Theme:            "dark",
		LogLevel:         "INFO",
		LogMaxSizeMB:     10,
		LogMaxBackups:    5,
	}
}

// CleanServerInput sanitizes user-entered server addresses/URLs (e.g. full-width punctuation, stray schemes, trailing slashes).
func CleanServerInput(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "：", ":")
	s = strings.ReplaceAll(s, "。", ".")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	for _, prefix := range []string{"https://", "udp://", "tcp://", "ws://", "wss://"} {
		if strings.HasPrefix(low, prefix) {
			s = s[len(prefix):]
			break
		}
	}
	// If it starts with http:// but has no sub-path (e.g. http://domain.com:7654 or http://domain.com:7654/),
	// strip http:// so both v3 and n2n6 treat it as a normal host:port supernode rather than an HTTP 302 redirect endpoint.
	if strings.HasPrefix(strings.ToLower(s), "http://") {
		rest := strings.TrimSuffix(s[7:], "/")
		if !strings.Contains(rest, "/") {
			s = rest
		}
	} else {
		if idx := strings.IndexByte(s, '/'); idx > 0 {
			s = s[:idx]
		}
	}
	return strings.TrimSpace(strings.TrimSuffix(s, "/"))
}

// NormalizeServerForCLI prepares the supernode address string for the specific core's -l flag.
func NormalizeServerForCLI(raw string, core string) string {
	s := CleanServerInput(raw)
	if s == "" {
		return ""
	}
	if core == CoreV3 {
		if strings.HasPrefix(strings.ToLower(s), "http://") {
			s = s[7:]
		}
		if idx := strings.IndexByte(s, '/'); idx > 0 {
			s = s[:idx]
		}
		// n2n v3 requires host:port format; append default :7654 if user omitted port on a domain/IPv4
		if !strings.Contains(s, ":") {
			s = s + ":7654"
		}
	}
	return s
}

func (c *Config) Sanitize() {
	def := Default()
	if c.ActiveCore != CoreV3 && c.ActiveCore != CoreN2N6 {
		c.ActiveCore = CoreV3
	}
	c.V3.Server = CleanServerInput(c.V3.Server)
	c.N2N6.Server = CleanServerInput(c.N2N6.Server)
	c.N2N6.BackupServer = CleanServerInput(c.N2N6.BackupServer)

	// Synchronize server address & community between v3 and n2n6 so switching modes shares the same target server
	if c.ActiveCore == CoreN2N6 {
		if c.N2N6.Server != "" {
			c.V3.Server = c.N2N6.Server
		} else if c.V3.Server != "" {
			c.N2N6.Server = c.V3.Server
		}
		if c.N2N6.Community != "" {
			c.V3.Community = c.N2N6.Community
		} else if c.V3.Community != "" {
			c.N2N6.Community = c.V3.Community
		}
	} else {
		if c.V3.Server != "" {
			c.N2N6.Server = c.V3.Server
		} else if c.N2N6.Server != "" {
			c.V3.Server = c.N2N6.Server
		}
		if c.V3.Community != "" {
			c.N2N6.Community = c.V3.Community
		} else if c.N2N6.Community != "" {
			c.V3.Community = c.N2N6.Community
		}
	}

	// Avoid management port collision with local N2N Supernode (which uses 5644/5645/5646)
	if c.V3.MgmtPort < 1024 || c.V3.MgmtPort > 65535 || c.V3.MgmtPort == 5644 || c.V3.MgmtPort == 5645 || c.V3.MgmtPort == 5646 {
		c.V3.MgmtPort = def.V3.MgmtPort
	}
	if c.V3.MTU < 576 || c.V3.MTU > 1500 {
		c.V3.MTU = def.V3.MTU
	}
	if c.V3.IPMode != "auto" && c.V3.IPMode != "static" {
		c.V3.IPMode = "auto"
	}
	if c.V3.LocalPort < 0 || c.V3.LocalPort > 65535 {
		c.V3.LocalPort = 0
	}
	if c.N2N6.LocalPort < 0 || c.N2N6.LocalPort > 65535 {
		c.N2N6.LocalPort = 0
	}
	if c.N2N6.MgmtPort < 1024 || c.N2N6.MgmtPort > 65535 || c.N2N6.MgmtPort == 5644 || c.N2N6.MgmtPort == 5645 || c.N2N6.MgmtPort == 5646 {
		c.N2N6.MgmtPort = def.N2N6.MgmtPort
	}
	if c.N2N6.IPMode != "auto" && c.N2N6.IPMode != "static" {
		c.N2N6.IPMode = "auto"
	}
	if c.N2N6.RelayStance < 0 || c.N2N6.RelayStance > 3 {
		c.N2N6.RelayStance = 2
	}
	switch c.CloseAction {
	case "ask", "tray", "exit":
	default:
		c.CloseAction = "ask"
	}
	if c.Theme != "dark" && c.Theme != "light" {
		c.Theme = "dark"
	}
	if c.LogMaxSizeMB < 1 || c.LogMaxSizeMB > 100 {
		c.LogMaxSizeMB = 10
	}
	if c.LogMaxBackups < 1 || c.LogMaxBackups > 30 {
		c.LogMaxBackups = 5
	}
}

// SharePayload encodes a room configuration into a compact shareable token (`n2n://...`).
type SharePayload struct {
	Core        string `json:"c"`
	Server      string `json:"s"`
	Community   string `json:"g"`
	Key         string `json:"k,omitempty"`
	Cipher      string `json:"a,omitempty"`
	ServerToken string `json:"t,omitempty"`
	WSMode      bool   `json:"w,omitempty"`
	HeaderEnc   bool   `json:"h,omitempty"` // v3 -H (must match across the whole community)
}

func (c Config) ExportShareToken() string {
	var p SharePayload
	if c.ActiveCore == CoreN2N6 {
		p = SharePayload{
			Core:        CoreN2N6,
			Server:      strings.TrimSpace(c.N2N6.Server),
			Community:   strings.TrimSpace(c.N2N6.Community),
			Key:         c.N2N6.Key,
			Cipher:      c.N2N6.Cipher,
			ServerToken: c.N2N6.ServerToken,
			WSMode:      c.N2N6.WSMode,
		}
	} else {
		p = SharePayload{
			Core:      CoreV3,
			Server:    strings.TrimSpace(c.V3.Server),
			Community: strings.TrimSpace(c.V3.Community),
			Key:       c.V3.Key,
			Cipher:    c.V3.Cipher,
			HeaderEnc: c.V3.HeaderEnc,
		}
	}
	raw, _ := json.Marshal(p)
	return "n2n://" + base64.RawURLEncoding.EncodeToString(raw)
}

func (c *Config) ApplyShareToken(token string) error {
	// Be lenient with copy/paste from chat apps: strip whitespace, any case of the scheme, and base64 padding.
	token = strings.Join(strings.Fields(token), "")
	if strings.HasPrefix(strings.ToLower(token), "n2n://") {
		token = token[len("n2n://"):]
	}
	token = strings.TrimRight(token, "=")
	token = strings.NewReplacer("+", "-", "/", "_").Replace(token)
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return errors.New("口令格式无效，无法解析")
	}
	var p SharePayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Server == "" || p.Community == "" {
		return errors.New("口令内容不完整")
	}
	c.V3.Server = p.Server
	c.N2N6.Server = p.Server
	c.V3.Community = p.Community
	c.N2N6.Community = p.Community
	c.V3.Key = p.Key
	c.N2N6.Key = p.Key
	if p.Core == CoreN2N6 {
		c.ActiveCore = CoreN2N6
		if p.Cipher != "" {
			c.N2N6.Cipher = p.Cipher
		}
		c.N2N6.ServerToken = p.ServerToken
		c.N2N6.WSMode = p.WSMode
	} else {
		c.ActiveCore = CoreV3
		if p.Cipher != "" {
			c.V3.Cipher = p.Cipher
		}
		c.V3.HeaderEnc = p.HeaderEnc
	}
	c.Sanitize()
	return nil
}

type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func NewStore(baseDir string) (*Store, error) {
	s := &Store{
		path: filepath.Join(baseDir, "config.json"),
		cfg:  Default(),
	}
	if data, err := os.ReadFile(s.path); err == nil {
		if err := json.Unmarshal(data, &s.cfg); err != nil {
			_ = os.WriteFile(s.path+".bak", data, 0644)
			s.cfg = Default()
		}
		s.cfg.Sanitize()
	} else if os.IsNotExist(err) {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}
	return s, nil
}

func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Store) Update(next Config) (Config, error) {
	next.Sanitize()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = next
	if err := s.saveLocked(); err != nil {
		return s.cfg, err
	}
	return s.cfg, nil
}

func (s *Store) SetActiveCore(core string) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if core != CoreV3 && core != CoreN2N6 {
		return s.cfg, fmt.Errorf("未知内核: %s", core)
	}
	s.cfg.ActiveCore = core
	if err := s.saveLocked(); err != nil {
		return s.cfg, err
	}
	return s.cfg, nil
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = f.Sync()
	_ = f.Close()
	return os.Rename(tmp, s.path)
}
