package toolbox

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LaunchGameBound launches a game executable bound to the N2N virtual IP:
// 1. Ensures the N2N TAP adapter interface metric is promoted to 1 (highest routing priority).
// 2. If ForceBindIP64.exe / ForceBindIP.exe is present in bin/ForceBindIP, invokes it to hook bind().
// 3. Otherwise launches the game directly in its working directory with the highest-priority TAP route active.
func LaunchGameBound(baseDir, virtualIP, gameExePath string) (string, error) {
	gameExePath = strings.Trim(strings.TrimSpace(gameExePath), `"`)
	if gameExePath == "" {
		return "", fmt.Errorf("请选择或输入游戏主程序 (.exe) 路径")
	}
	if _, err := os.Stat(gameExePath); err != nil {
		return "", fmt.Errorf("未找到游戏文件: %s", gameExePath)
	}
	virtualIP = strings.TrimSpace(strings.Split(virtualIP, "/")[0])

	// 1. Promote TAP interface metric to 1 so Windows routes all LAN broadcast/multicast traffic via N2N TAP
	_ = SetInterfaceMetric("", 1)

	workDir := filepath.Dir(gameExePath)

	// 2. Check for optional ForceBindIP binary
	if virtualIP != "" {
		for _, fb := range []string{
			filepath.Join(baseDir, "bin", "ForceBindIP", "ForceBindIP64.exe"),
			filepath.Join(baseDir, "bin", "ForceBindIP", "ForceBindIP.exe"),
		} {
			if _, err := os.Stat(fb); err == nil {
				cmd := exec.Command(fb, virtualIP, gameExePath)
				cmd.Dir = workDir
				if err := cmd.Start(); err != nil {
					return "", err
				}
				return fmt.Sprintf("已通过 ForceBindIP 强制绑定虚拟 IP (%s) 启动游戏", virtualIP), nil
			}
		}
	}

	// 3. Launch game with TAP metric=1 and broadcast route active
	if virtualIP != "" {
		applyBroadcastRoutes(virtualIP)
	}
	cmd := exec.Command(gameExePath)
	cmd.Dir = workDir
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动游戏失败: %w", err)
	}
	return fmt.Sprintf("已将虚拟网卡跃点数置顶为 1 并激活广播路由，成功启动 %s", filepath.Base(gameExePath)), nil
}
