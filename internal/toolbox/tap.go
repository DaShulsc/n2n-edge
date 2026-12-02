package toolbox

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"

	"n2n-edge/internal/winutil"
)

type AdapterInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	MAC         string `json:"mac"`
	IPv4        string `json:"ipv4"`
	Metric      int    `json:"metric"`
	IsTAP       bool   `json:"is_tap"`
	Connected   bool   `json:"connected"`
}

// TAPStatus describes the current readiness of the OpenVPN TAP-Windows V9 (tap0901) virtual adapter.
type TAPStatus struct {
	Installed   bool   `json:"installed"`
	Running     bool   `json:"running"`
	AdapterName string `json:"adapter_name"`
	Description string `json:"description"`
	GUID        string `json:"guid"`
	MAC         string `json:"mac"`
	IPv4        string `json:"ipv4"`
	Metric      int    `json:"metric"`
	DriverVer   string `json:"driver_ver"`
	StatusText  string `json:"status_text"`
}

const netClassKey = `SYSTEM\CurrentControlSet\Control\Class\{4d36e972-e325-11ce-bfc1-08002be10318}`

type regTAPInfo struct {
	Name       string
	DriverDesc string
	GUID       string
	DriverVer  string
}

// scanRegistryTAP0901 inspects the Windows network class registry purely in-process (<2ms)
// and returns all installed tap0901 (TAP-Windows Adapter V9) adapters.
func scanRegistryTAP0901() []regTAPInfo {
	var list []regTAPInfo
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, netClassKey, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		return list
	}
	defer k.Close()

	subs, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return list
	}
	for _, sub := range subs {
		if len(sub) != 4 {
			continue
		}
		sk, err := registry.OpenKey(k, sub, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		compID, _, _ := sk.GetStringValue("ComponentId")
		driverDesc, _, _ := sk.GetStringValue("DriverDesc")
		guid, _, _ := sk.GetStringValue("NetCfgInstanceId")
		drvVer, _, _ := sk.GetStringValue("DriverVersion")
		sk.Close()

		compLow := strings.ToLower(strings.TrimSpace(compID))
		descLow := strings.ToLower(strings.TrimSpace(driverDesc))
		// Strictly match tap0901 / TAP-Windows Adapter V9 (exclude wintun / tun2socks)
		if compLow == "tap0901" || strings.Contains(compLow, "tap0901") || strings.Contains(descLow, "tap-windows") {
			connName := ""
			if guid != "" {
				connKey := fmt.Sprintf(`SYSTEM\CurrentControlSet\Control\Network\{4D36E972-E325-11CE-BFC1-08002BE10318}\%s\Connection`, guid)
				if ck, err := registry.OpenKey(registry.LOCAL_MACHINE, connKey, registry.QUERY_VALUE); err == nil {
					if n, _, err := ck.GetStringValue("Name"); err == nil {
						connName = strings.TrimSpace(n)
					}
					ck.Close()
				}
			}
			if driverDesc == "" {
				driverDesc = "TAP-Windows Adapter V9"
			}
			list = append(list, regTAPInfo{
				Name:       connName,
				DriverDesc: driverDesc,
				GUID:       guid,
				DriverVer:  drvVer,
			})
		}
	}
	return list
}

func resolveTAPDriverPaths(baseDir string) (archDir, tapInstallExe, infPath, cerPath string, err error) {
	subArch := "x64"
	if runtime.GOARCH == "386" {
		subArch = "x32"
	}
	root := filepath.Join(baseDir, "bin", "tap-windows")
	archDir = filepath.Join(root, subArch)
	tapInstallExe = filepath.Join(archDir, "tapinstall.exe")
	infPath = filepath.Join(archDir, "OemVista.inf")
	cerPath = filepath.Join(root, "openvpn.cer")

	if _, err := os.Stat(tapInstallExe); err != nil {
		return "", "", "", "", fmt.Errorf("未找到内置驱动组件: %s", tapInstallExe)
	}
	if _, err := os.Stat(infPath); err != nil {
		return "", "", "", "", fmt.Errorf("未找到内置驱动配置: %s", infPath)
	}
	return archDir, tapInstallExe, infPath, cerPath, nil
}

// GetTAPMAC returns the MAC address of the primary TAP-Windows V9 adapter purely in-process
// without spawning any external tools (safe for high-frequency polling).
func GetTAPMAC() string {
	regTAPs := scanRegistryTAP0901()
	primaryName := ""
	if len(regTAPs) > 0 {
		primaryName = regTAPs[0].Name
	}
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifc := range ifaces {
			mac := strings.ToUpper(ifc.HardwareAddr.String())
			if (primaryName != "" && strings.EqualFold(ifc.Name, primaryName)) || strings.HasPrefix(mac, "00:FF:") {
				return mac
			}
		}
	}
	return ""
}

// CheckTAPStatus performs a fast (<15ms) check of the TAP-Windows V9 (tap0901) driver & device status.
func CheckTAPStatus(baseDir string) TAPStatus {
	regTAPs := scanRegistryTAP0901()

	// Check device driver running state via tapinstall status tap0901 if available
	devFound := len(regTAPs) > 0
	devRunning := false
	if _, tapExe, _, _, err := resolveTAPDriverPaths(baseDir); err == nil {
		cmd := exec.Command(tapExe, "status", "tap0901")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if out, err := cmd.CombinedOutput(); err == nil {
			text := strings.ToLower(string(out))
			if strings.Contains(text, "matching device(s) found") && !strings.Contains(text, "no matching") {
				devFound = true
				if strings.Contains(text, "driver is running") {
					devRunning = true
				}
			} else if strings.Contains(text, "no matching") {
				devFound = false
				devRunning = false
			}
		}
	} else if devFound {
		devRunning = true
	}

	if !devFound {
		return TAPStatus{
			Installed:  false,
			Running:    false,
			StatusText: "未安装 TAP 虚拟网卡驱动",
		}
	}

	st := TAPStatus{
		Installed:   true,
		Running:     devRunning,
		Description: "TAP-Windows Adapter V9",
		DriverVer:   "9.24.6.601",
		Metric:      1,
	}
	if len(regTAPs) > 0 {
		primary := regTAPs[0]
		st.AdapterName = primary.Name
		st.Description = primary.DriverDesc
		st.GUID = primary.GUID
		if primary.DriverVer != "" {
			st.DriverVer = primary.DriverVer
		}
	}

	// Match live MAC & IPv4 via pure-Go net.Interfaces() (zero external processes)
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifc := range ifaces {
			mac := strings.ToUpper(ifc.HardwareAddr.String())
			if (st.AdapterName != "" && strings.EqualFold(ifc.Name, st.AdapterName)) || strings.HasPrefix(mac, "00:FF:") {
				if st.AdapterName == "" {
					st.AdapterName = ifc.Name
				}
				st.MAC = mac
				addrs, _ := ifc.Addrs()
				for _, a := range addrs {
					if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
						st.IPv4 = ipnet.IP.String()
						break
					}
				}
				break
			}
		}
	}

	if st.Running {
		if st.AdapterName != "" {
			st.StatusText = fmt.Sprintf("环境已就绪 · %s (%s)", st.AdapterName, st.Description)
		} else {
			st.StatusText = fmt.Sprintf("环境已就绪 · %s", st.Description)
		}
	} else {
		st.StatusText = "虚拟网卡已安装但处于禁用或异常状态，请点击「一键修复」"
	}
	return st
}

// InstallTAPDriver installs the bundled OpenVPN TAP-Windows V9 (tap0901) driver & trusts its certificate.
// If already installed and running, returns current status immediately.
// If installed but disabled, enables it.
func InstallTAPDriver(baseDir string) (TAPStatus, error) {
	archDir, tapExe, _, cerPath, err := resolveTAPDriverPaths(baseDir)
	if err != nil {
		return CheckTAPStatus(baseDir), err
	}

	cur := CheckTAPStatus(baseDir)
	var script string
	if cur.Installed && !cur.Running {
		// Enable existing tap0901 device
		script = fmt.Sprintf(
			`/C chcp 65001>nul & cd /d "%s" & "%s" enable tap0901`,
			archDir, tapExe,
		)
		if cur.AdapterName != "" {
			script += fmt.Sprintf(` & netsh interface set interface "%s" admin=enabled >nul 2>&1`, cur.AdapterName)
		}
	} else if !cur.Installed {
		script = fmt.Sprintf(
			`/C chcp 65001>nul & certutil -addstore -f "TrustedPublisher" "%s" >nul 2>&1 & cd /d "%s" & "%s" install "OemVista.inf" tap0901 & "%s" enable tap0901 >nul 2>&1`,
			cerPath, archDir, tapExe, tapExe,
		)
	} else {
		// Already installed and running: ensure network interface is enabled in netsh
		if cur.AdapterName != "" {
			_ = SetInterfaceMetric(cur.AdapterName, 1)
		}
		return CheckTAPStatus(baseDir), nil
	}

	if err := winutil.RunElevatedCmd(script); err != nil {
		return CheckTAPStatus(baseDir), err
	}

	// Wait briefly for Windows PnP manager to finish binding the network interface
	var updated TAPStatus
	for i := 0; i < 6; i++ {
		time.Sleep(350 * time.Millisecond)
		updated = CheckTAPStatus(baseDir)
		if updated.Installed && updated.Running {
			break
		}
	}
	if !updated.Installed {
		return updated, fmt.Errorf("驱动安装未完成，请确认已允许管理员权限或关闭杀毒软件拦截后重试")
	}
	if updated.AdapterName != "" {
		_ = SetInterfaceMetric(updated.AdapterName, 1)
	}
	return updated, nil
}

// RepairTAPDriver performs a foolproof clean reinstall of the TAP-Windows V9 virtual adapter:
// 1. Terminates any stray edge.exe holding the device handle
// 2. Removes all existing/corrupted tap0901 device instances
// 3. Re-imports certificate and cleanly installs a fresh tap0901 adapter
// 4. Enables the adapter and sets its IPv4/IPv6 metric to 1
func RepairTAPDriver(baseDir string) (TAPStatus, error) {
	archDir, tapExe, _, cerPath, err := resolveTAPDriverPaths(baseDir)
	if err != nil {
		return CheckTAPStatus(baseDir), err
	}

	// Kill only stray edge.exe belonging to this app directory holding TAP device handle
	if procs, err := winutil.FindProcessesByName("edge.exe"); err == nil {
		for _, p := range procs {
			if winutil.IsPathUnderDir(p.Path, baseDir) {
				_ = winutil.KillPID(p.PID)
			}
		}
	}

	script := fmt.Sprintf(
		`/C chcp 65001>nul & certutil -addstore -f "TrustedPublisher" "%s" >nul 2>&1 & cd /d "%s" & "%s" remove tap0901 >nul 2>&1 & timeout /t 1 /nobreak >nul & "%s" install "OemVista.inf" tap0901 & "%s" enable tap0901 >nul 2>&1`,
		cerPath, archDir, tapExe, tapExe, tapExe,
	)
	if err := winutil.RunElevatedCmd(script); err != nil {
		return CheckTAPStatus(baseDir), err
	}

	var updated TAPStatus
	for i := 0; i < 8; i++ {
		time.Sleep(350 * time.Millisecond)
		updated = CheckTAPStatus(baseDir)
		if updated.Installed && updated.Running {
			break
		}
	}
	if !updated.Installed {
		return updated, fmt.Errorf("修复过程中重新安装虚拟网卡失败，请检查管理员权限")
	}
	if updated.AdapterName != "" {
		_ = SetInterfaceMetric(updated.AdapterName, 1)
	}
	return updated, nil
}

// UninstallTAPDriver cleanly removes all TAP-Windows V9 (tap0901) virtual adapters from the system.
func UninstallTAPDriver(baseDir string) (TAPStatus, error) {
	archDir, tapExe, _, _, err := resolveTAPDriverPaths(baseDir)
	if err != nil {
		return CheckTAPStatus(baseDir), err
	}

	if procs, err := winutil.FindProcessesByName("edge.exe"); err == nil {
		for _, p := range procs {
			if winutil.IsPathUnderDir(p.Path, baseDir) {
				_ = winutil.KillPID(p.PID)
			}
		}
	}

	script := fmt.Sprintf(
		`/C chcp 65001>nul & cd /d "%s" & "%s" remove tap0901`,
		archDir, tapExe,
	)
	if err := winutil.RunElevatedCmd(script); err != nil {
		return CheckTAPStatus(baseDir), err
	}

	time.Sleep(450 * time.Millisecond)
	updated := CheckTAPStatus(baseDir)
	return updated, nil
}

// ListAdapters enumerates network adapters, identifying TAP-Windows V9 (tap0901) virtual adapters
// and reading their live IPv4 address and interface metric (跃点数).
func ListAdapters() ([]AdapterInfo, error) {
	regTAPs := scanRegistryTAP0901()
	tapNames := make(map[string]string)
	for _, rt := range regTAPs {
		if rt.Name != "" {
			tapNames[strings.ToLower(rt.Name)] = rt.DriverDesc
		}
	}
	metrics, states := queryNetshInterfaces()

	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var list []AdapterInfo
	seenTAP := false
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		var ipv4 string
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				ipv4 = ipnet.IP.String()
				break
			}
		}
		nameLow := strings.ToLower(ifc.Name)
		mac := strings.ToUpper(ifc.HardwareAddr.String())
		desc := tapNames[nameLow]
		isTAP := desc != "" || strings.HasPrefix(mac, "00:FF:")

		if !isTAP && ipv4 == "" {
			continue
		}
		if isTAP {
			seenTAP = true
			if desc == "" {
				desc = "TAP-Windows Adapter V9"
			}
		} else {
			desc = "物理 / 系统网络适配器"
		}
		metric := metrics[ifc.Name]
		if metric == 0 {
			metric = 25
		}
		conn := states[ifc.Name] || (ifc.Flags&net.FlagUp != 0 && ipv4 != "")
		list = append(list, AdapterInfo{
			Name:        ifc.Name,
			Description: desc,
			MAC:         mac,
			IPv4:        ipv4,
			Metric:      metric,
			IsTAP:       isTAP,
			Connected:   conn,
		})
	}

	// If TAP is registered in Windows Registry even when media is unplugged and skipped by some filter
	if !seenTAP && len(regTAPs) > 0 {
		rt := regTAPs[0]
		name := rt.Name
		if name == "" {
			name = "TAP-Windows V9"
		}
		met := metrics[name]
		if met == 0 {
			met = 1
		}
		list = append([]AdapterInfo{{
			Name:        name,
			Description: rt.DriverDesc,
			Metric:      met,
			IsTAP:       true,
			Connected:   false,
		}}, list...)
	}

	return list, nil
}

func queryNetshInterfaces() (map[string]int, map[string]bool) {
	metrics := make(map[string]int)
	states := make(map[string]bool)
	cmd := exec.Command("cmd.exe", "/C", "chcp 65001>nul & netsh interface ipv4 show interfaces")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return metrics, states
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if _, err := strconv.Atoi(fields[0]); err != nil {
			continue
		}
		met, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		state := strings.ToLower(fields[3])
		name := strings.Join(fields[4:], " ")
		metrics[name] = met
		states[name] = state == "connected" || state == "已连接"
	}
	return metrics, states
}

// SetInterfaceMetric sets the IPv4 & IPv6 interface metric of the target adapter (metric=1 for highest priority, or <=0 for automatic).
func SetInterfaceMetric(adapterName string, metric int) error {
	if strings.TrimSpace(adapterName) == "" {
		regTAPs := scanRegistryTAP0901()
		if len(regTAPs) > 0 && regTAPs[0].Name != "" {
			adapterName = regTAPs[0].Name
		}
		if adapterName == "" {
			return fmt.Errorf("未检测到 TAP 虚拟网卡")
		}
	}
	metArg := "automatic"
	if metric > 0 {
		metArg = strconv.Itoa(metric)
	}
	script := fmt.Sprintf(
		`/C chcp 65001>nul & netsh interface set interface "%s" admin=enabled >nul 2>&1 & netsh interface ipv4 set interface "%s" metric=%s & netsh interface ipv6 set interface "%s" metric=%s >nul 2>&1`,
		adapterName, adapterName, metArg, adapterName, metArg,
	)
	return winutil.RunElevatedCmd(script)
}
