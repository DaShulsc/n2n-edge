package toolbox

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"n2n-edge/internal/winutil"
)

// BroadcastHelper implements the WinIPBroadcast mechanism in pure Go:
// 1. Binds global broadcast (255.255.255.255) & multicast (224.0.0.0/4) routes with metric 1 to the active N2N TAP virtual IP.
// 2. Periodically refreshes broadcast routing so LAN games (Minecraft, Warcraft III, Red Alert, StarCraft, etc.)
//    always transmit room discovery packets across the N2N virtual LAN.
type BroadcastHelper struct {
	mu      sync.Mutex
	enabled bool
	running bool
	tapIP   string
	stopCh  chan struct{}
}

func NewBroadcastHelper(enabled bool) *BroadcastHelper {
	return &BroadcastHelper{enabled: enabled}
}

func (b *BroadcastHelper) IsEnabled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.enabled
}

func (b *BroadcastHelper) SetEnabled(on bool, currentTapIP string) {
	b.mu.Lock()
	b.enabled = on
	b.mu.Unlock()
	if on && currentTapIP != "" {
		b.Start(currentTapIP)
	} else if !on {
		b.Stop()
	}
}

func (b *BroadcastHelper) Start(tapIP string) {
	tapIP = strings.TrimSpace(strings.Split(tapIP, "/")[0])
	if tapIP == "" || net.ParseIP(tapIP) == nil {
		return
	}
	b.mu.Lock()
	if !b.enabled {
		b.mu.Unlock()
		return
	}
	if b.running && b.tapIP == tapIP {
		b.mu.Unlock()
		return
	}
	var prevIP string
	if b.running {
		prevIP = b.tapIP
		if b.stopCh != nil {
			close(b.stopCh)
		}
	}
	b.tapIP = tapIP
	b.running = true
	ch := make(chan struct{})
	b.stopCh = ch
	b.mu.Unlock()

	if prevIP != "" && prevIP != tapIP {
		removeBroadcastRoutes(prevIP)
	}
	go b.loop(tapIP, ch)
}

func (b *BroadcastHelper) Stop() {
	b.mu.Lock()
	if !b.running {
		b.mu.Unlock()
		return
	}
	if b.stopCh != nil {
		close(b.stopCh)
		b.stopCh = nil
	}
	ip := b.tapIP
	b.running = false
	b.tapIP = ""
	b.mu.Unlock()

	if ip != "" {
		removeBroadcastRoutes(ip)
	}
}

func (b *BroadcastHelper) loop(tapIP string, stopCh chan struct{}) {
	applyBroadcastRoutes(tapIP)
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			applyBroadcastRoutes(tapIP)
		}
	}
}

func applyBroadcastRoutes(tapIP string) {
	// WinIPBroadcast core route injection: bind limited broadcast 255.255.255.255 to the TAP interface with metric 1.
	// NOTE: multicast (224.0.0.0/4) is intentionally NOT hijacked, otherwise mDNS / SSDP / DLNA / Chromecast
	// discovery on the physical LAN would break while connected.
	script := fmt.Sprintf(
		`route change 255.255.255.255 mask 255.255.255.255 %s metric 1 >nul 2>&1 || route add 255.255.255.255 mask 255.255.255.255 %s metric 1 >nul 2>&1`,
		tapIP, tapIP,
	)
	_ = winutil.RunSilentCmd(script)
}

func removeBroadcastRoutes(tapIP string) {
	// Also clean up any 224.0.0.0/4 route left behind by a previous build.
	script := fmt.Sprintf(
		`route delete 255.255.255.255 mask 255.255.255.255 %s >nul 2>&1 & route delete 224.0.0.0 mask 240.0.0.0 %s >nul 2>&1`,
		tapIP, tapIP,
	)
	_ = winutil.RunSilentCmd(script)
}
