package winutil

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = shell32.NewProc("ShellExecuteExW")
)

const seeMaskNoCloseProcess = 0x00000040

type shellExecuteInfoW struct {
	CbSize         uint32
	FMask          uint32
	Hwnd           windows.Handle
	LpVerb         *uint16
	LpFile         *uint16
	LpParameters   *uint16
	LpDirectory    *uint16
	NShow          int32
	HInstApp       windows.Handle
	LpIDList       uintptr
	LpClass        *uint16
	HKeyClass      windows.Handle
	DwHotKey       uint32
	HIconOrMonitor windows.Handle
	HProcess       windows.Handle
}

type FirewallStatus struct {
	Allowed bool   `json:"allowed"`
	Detail  string `json:"detail"`
}

// IsAdmin checks if the current process already has Administrator privileges.
func IsAdmin() bool {
	var sid *windows.SID
	err := windows.AllocateAndInitializeSid(
		&windows.SECURITY_NT_AUTHORITY,
		2,
		windows.SECURITY_BUILTIN_DOMAIN_RID,
		windows.DOMAIN_ALIAS_RID_ADMINS,
		0, 0, 0, 0, 0, 0,
		&sid,
	)
	if err != nil {
		return false
	}
	defer windows.FreeSid(sid)
	member, err := windows.Token(0).IsMember(sid)
	return err == nil && member
}

// RunSilentCmd executes a cmd.exe script silently without elevation prompt.
func RunSilentCmd(script string) error {
	cmd := exec.Command("cmd.exe", "/C", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

// RunElevatedCmd runs a cmd.exe script directly if already elevated, or via UAC ShellExecuteExW("runas") if not.
func RunElevatedCmd(paramsStr string) error {
	if IsAdmin() {
		trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(paramsStr), "/C"))
		return RunSilentCmd(trimmed)
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString("cmd.exe")
	params, _ := syscall.UTF16PtrFromString(paramsStr)

	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProcess,
		LpVerb:       verb,
		LpFile:       file,
		LpParameters: params,
		NShow:        0, // SW_HIDE
	}
	r, _, err := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		if err == windows.ERROR_CANCELLED {
			return fmt.Errorf("用户取消了管理员授权")
		}
		return fmt.Errorf("请求管理员权限失败: %v", err)
	}
	if sei.HProcess != 0 {
		defer windows.CloseHandle(sei.HProcess)
		_, _ = windows.WaitForSingleObject(sei.HProcess, 30000)
	}
	return nil
}

const edgeFirewallRule = "N2N Edge Client"

// CheckClientFirewall checks whether the Windows Firewall inbound allow rule exists for the active edge.exe.
func CheckClientFirewall(edgePath string) FirewallStatus {
	cmdLine := fmt.Sprintf(`chcp 65001>nul & netsh advfirewall firewall show rule name="%s" verbose`, edgeFirewallRule)
	cmd := exec.Command("cmd.exe", "/C", cmdLine)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return FirewallStatus{Allowed: false, Detail: "未放行客户端防火墙规则"}
	}
	text := strings.ToLower(string(out))
	if edgePath != "" && !strings.Contains(text, strings.ToLower(edgePath)) {
		return FirewallStatus{Allowed: false, Detail: "规则路径已变更，请点击一键放行更新"}
	}
	return FirewallStatus{Allowed: true, Detail: "已放行客户端入站与局域网联机通信"}
}

// AllowClientFirewallElevated adds inbound allow rules for both v3 and n2n6 edge.exe binaries plus the client exe.
func AllowClientFirewallElevated(v3Path, n6Path, selfExe string) error {
	script := fmt.Sprintf(
		`/C chcp 65001>nul & netsh advfirewall firewall delete rule name="%s" >nul 2>&1 & netsh advfirewall firewall add rule name="%s" dir=in action=allow program="%s" enable=yes profile=any & netsh advfirewall firewall add rule name="%s" dir=in action=allow program="%s" enable=yes profile=any & netsh advfirewall firewall add rule name="%s" dir=in action=allow program="%s" enable=yes profile=any`,
		edgeFirewallRule,
		edgeFirewallRule, v3Path,
		edgeFirewallRule, n6Path,
		edgeFirewallRule, selfExe,
	)
	return RunElevatedCmd(script)
}

func OpenFolder(dir string) error {
	cmd := exec.Command("explorer", dir)
	return cmd.Start()
}
