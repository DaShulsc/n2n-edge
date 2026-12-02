package manager_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"n2n-edge/internal/config"
	"n2n-edge/internal/edgemgmt"
	"n2n-edge/internal/logger"
	"n2n-edge/internal/manager"
	"n2n-edge/internal/toolbox"
	"n2n-edge/internal/winutil"
)

func TestConfigStoreAndShareToken(t *testing.T) {
	tmp := t.TempDir()
	store, err := config.NewStore(tmp)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	cfg := store.Get()
	cfg.ActiveCore = config.CoreN2N6
	cfg.N2N6.Server = "edge.test.local:7788"
	cfg.N2N6.Community = "game_room_9"
	cfg.N2N6.Key = "secret123"
	cfg.N2N6.IPMode = "static"
	cfg.N2N6.StaticIP = "10.16.0.99"
	cfg.N2N6.GamingMode = true
	cfg.N2N6.ServerToken = "tok888"

	if _, err := store.Update(cfg); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "config.json")); err != nil {
		t.Fatalf("config.json not created: %v", err)
	}

	reloadedStore, err := config.NewStore(tmp)
	if err != nil {
		t.Fatalf("Reload store failed: %v", err)
	}
	loaded := reloadedStore.Get()
	if loaded.N2N6.Community != "game_room_9" || loaded.N2N6.ServerToken != "tok888" {
		t.Fatalf("Reload mismatch: %+v", loaded.N2N6)
	}

	token := loaded.ExportShareToken()
	if !strings.HasPrefix(token, "n2n://") {
		t.Fatalf("invalid share token prefix: %s", token)
	}

	target := config.Default()
	target.ActiveCore = config.CoreV3
	if err := target.ApplyShareToken(token); err != nil {
		t.Fatalf("ApplyShareToken failed: %v", err)
	}
	if target.ActiveCore != config.CoreN2N6 || target.N2N6.Server != "edge.test.local:7788" || target.N2N6.Community != "game_room_9" {
		t.Fatalf("ApplyShareToken result mismatch: %+v", target)
	}
	// Verify v3 and n2n6 server address & community are synchronized across both cores
	if target.V3.Server != "edge.test.local:7788" || target.V3.Community != "game_room_9" {
		t.Fatalf("expected V3 server & community synced with N2N6, got V3=%+v", target.V3)
	}
	// Verify URL normalization
	if got := config.NormalizeServerForCLI("https://my.n2n.host：7654/", config.CoreV3); got != "my.n2n.host:7654" {
		t.Fatalf("unexpected normalized v3 URL: %s", got)
	}
	if got := config.NormalizeServerForCLI("my.n2n.host", config.CoreV3); got != "my.n2n.host:7654" {
		t.Fatalf("expected default port appended for v3 domain: %s", got)
	}
	if got := config.NormalizeServerForCLI("http://my.n2n.host:7654/", config.CoreN2N6); got != "my.n2n.host:7654" {
		t.Fatalf("unexpected normalized n2n6 URL: %s", got)
	}
}

func TestPingEngineSnapshot(t *testing.T) {
	pe := toolbox.NewPingEngine(nil)
	snap := pe.Snapshot()
	if snap.Running {
		t.Fatalf("expected not running initially")
	}
	res := toolbox.PingOnce("127.0.0.1")
	if res.Target != "127.0.0.1" || !res.Success {
		t.Fatalf("unexpected loopback ping result: %+v", res)
	}
}

func TestEdgeMgmtEmptyGraceful(t *testing.T) {
	// Querying an unallocated management port should return empty slice without panic
	peers, _ := edgemgmt.QueryV3Peers(55499)
	if len(peers) != 0 {
		t.Fatalf("expected 0 peers on unused port, got %d", len(peers))
	}
	peers6, _, _ := edgemgmt.QueryN2N6Peers(55498)
	if len(peers6) != 0 {
		t.Fatalf("expected 0 n2n6 peers on unused port, got %d", len(peers6))
	}
}

func TestCheckTAPStatusFast(t *testing.T) {
	baseDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs path failed: %v", err)
	}
	st := toolbox.CheckTAPStatus(baseDir)
	t.Logf("TAP Status: installed=%v running=%v name=%q desc=%q mac=%q ver=%q text=%q",
		st.Installed, st.Running, st.AdapterName, st.Description, st.MAC, st.DriverVer, st.StatusText)
	if st.StatusText == "" {
		t.Fatalf("expected non-empty status text")
	}
}

func TestSplitCommandArgsAndStaticIPValidation(t *testing.T) {
	got := manager.SplitCommandArgs(`-d "Local Area Connection 2" -p 50001 -r --note 'hello world'`)
	want := []string{"-d", "Local Area Connection 2", "-p", "50001", "-r", "--note", "hello world"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitCommandArgs mismatch:\n got: %#v\nwant: %#v", got, want)
	}

	if err := manager.ValidateStaticIP("10.64.0.8", false); err != nil {
		t.Fatalf("expected valid private IP, got: %v", err)
	}
	if err := manager.ValidateStaticIP("100.64.0.8", false); err == nil {
		t.Fatalf("expected non-RFC1918 IP rejected when skipIPCheck=false")
	}
	if err := manager.ValidateStaticIP("100.64.0.8/24", true); err != nil {
		t.Fatalf("expected non-RFC1918 IP allowed when skipIPCheck=true, got: %v", err)
	}
	if err := manager.ValidateStaticIP("127.0.0.1", true); err == nil {
		t.Fatalf("expected loopback IP rejected even when skipIPCheck=true")
	}
	if got := manager.StripStaticIPHost("static:10.128.255.10/24"); got != "10.128.255.10" {
		t.Fatalf("StripStaticIPHost mismatch: got %q", got)
	}
}

func TestIsPathUnderDir(t *testing.T) {
	if !winutil.IsPathUnderDir(`D:\GO\N2NEdgePro\bin\n2n-v3\edge.exe`, `d:\go\n2nedgepro`) {
		t.Fatalf("expected path under baseDir to match case-insensitively")
	}
	if winutil.IsPathUnderDir(`C:\Tools\EasyN2N\edge.exe`, `D:\GO\N2NEdgePro`) {
		t.Fatalf("expected external EasyN2N path NOT to match baseDir")
	}
	if winutil.IsPathUnderDir(`D:\GO\N2NEdgePro2\edge.exe`, `D:\GO\N2NEdgePro`) {
		t.Fatalf("expected sibling prefix directory NOT to match baseDir")
	}
}

func TestSpeedResponderIdleByDefault(t *testing.T) {
	sr := toolbox.NewSpeedResponder()
	defer sr.Close()
	// Passing empty string or loopback must remain safely idle without panic
	sr.Bind("")
	sr.Bind("127.0.0.1")
	sr.Close()
}

func TestPingSanitizationAndRejectsInvalid(t *testing.T) {
	if res := toolbox.PingOnce("00:FF:4B:A7:9A:8A"); res.Success {
		t.Fatalf("expected MAC address rejected by PingOnce, got: %+v", res)
	}
	if res := toolbox.PingOnce("-t 127.0.0.1"); res.Success {
		t.Fatalf("expected flag injection rejected by PingOnce, got: %+v", res)
	}
	if res := toolbox.PingOnce("::1"); !res.Success || res.Target != "::1" {
		t.Fatalf("expected IPv6 loopback preserved and pingable, got: %+v", res)
	}
}

func TestLoggerEdgeFilenameAndConcurrentClose(t *testing.T) {
	dir := t.TempDir()
	log, err := logger.New(logger.Options{
		Dir:       dir,
		Level:     "INFO",
		RecordRaw: true,
	})
	if err != nil {
		t.Fatalf("logger.New failed: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				log.Info("concurrent message")
				log.LogRaw(logger.LevelInfo, "raw edge line")
			}
		}()
	}
	log.ClearUI()
	log.Close()
	wg.Wait()

	if _, err := os.Stat(filepath.Join(dir, "edge.log")); err != nil {
		t.Fatalf("expected edge.log to be created: %v", err)
	}
}

func TestShareTokenHeaderEncAndWhitespace(t *testing.T) {
	c := config.Default()
	c.ActiveCore = config.CoreV3
	c.V3.Server = "play.example.com:7654"
	c.V3.Community = "mc_room"
	c.V3.Key = "pass123"
	c.V3.HeaderEnc = true
	tok := c.ExportShareToken()

	// Simulate copy/paste from chat app with spaces, newline, uppercase prefix
	noisy := "  N2N://" + tok[6:14] + "\n  " + tok[14:] + "  "
	dst := config.Default()
	if err := dst.ApplyShareToken(noisy); err != nil {
		t.Fatalf("ApplyShareToken failed on noisy token: %v", err)
	}
	if !dst.V3.HeaderEnc || dst.V3.Community != "mc_room" {
		t.Fatalf("expected HeaderEnc=true and Community=mc_room, got %+v", dst.V3)
	}
}

