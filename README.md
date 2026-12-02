<div align="center">

<img src="docs/logo.svg" width="108" height="108" alt="N2N 边缘节点 Logo" />

# 🌐 N2N 边缘节点 (N2N Edge Pro)

**专为 Windows 10 / 11 打造的双核可切换 (`n2n v3.1.1` / `n2n6`) 异地组网与局域网游戏联机桌面客户端**  
*Crafted by **[M_DaShu](https://github.com/DaShulsc)** · 推荐搭配姐妹项目 **[🚀 N2N 超级节点服务端 (n2n-supernode)](https://github.com/DaShulsc/n2n-supernode)** 配套使用*

[![Version](https://img.shields.io/badge/Version-v2.2.0-10B981?style=flat-square)](https://github.com/DaShulsc/n2n-edge/releases)
[![Companion](https://img.shields.io/badge/配套服务端-N2N_超级节点_v2.2.0-5B8CFF?style=flat-square)](https://github.com/DaShulsc/n2n-supernode)
[![Core v3](https://img.shields.io/badge/Core_A-ntop%2Fn2n_v3.1.1-0284C7?style=flat-square)](https://github.com/ntop/n2n)
[![Core n2n6](https://img.shields.io/badge/Core_B-lucktu%2Fn2n6_v2.3__7.8-7C3AED?style=flat-square)](https://github.com/lucktu/n2n6)
[![Platform](https://img.shields.io/badge/Platform-Windows_10%2F11_x64-0891B2?style=flat-square)](#)
[![License](https://img.shields.io/badge/License-MIT-F59E0B?style=flat-square)](LICENSE)

</div>

---

## 🔗 黄金搭档：客户端 + 服务端全套组网生态

| 角色 | 项目名称 | 图标配色 | 适用场景与传送门 |
| :--- | :--- | :--- | :--- |
| 🌐 **客户端（本项目）** | **N2N 边缘节点** `v2.2.0` | 🟩 **极光翡翠青** | 玩家与异地办公电脑使用，自带虚拟网卡傻瓜式安装修复与八大联机工具箱<br/>👉 **[DaShulsc/n2n-edge](https://github.com/DaShulsc/n2n-edge)** |
| 🖥️ **服务端（配套推荐）** | **N2N 超级节点** `v2.2.0` | 🟪 **皇家靛蓝紫** | 部署于云服务器或公网主机，提供双核房间中枢、NAT 辅助打洞与中转服务<br/>👉 **[DaShulsc/n2n-supernode](https://github.com/DaShulsc/n2n-supernode)** |

---

## ✨ 核心亮点

### 🔀 1. 60FPS 双内核热切换 & 配置智能互通
- 🟦 **`ntop/n2n v3.1.1` 标准内核**：完整兼容全网标准 `v3` 超级节点与 EasyN2N 3.3 组网生态（内置 CVE-2026-136404 补丁、中转帧虚拟 IP 自动学习与 `/24` 队友唤醒）。
- 🟪 **`lucktu/n2n6 v2.3_7.8` 双栈内核**：支持 IPv4/IPv6 双栈直连、**🎮 游戏主动打洞**、**🌐 WebSocket 穿透**、**🔄 队友互助中继** 与 **🔑 接入令牌校验**。
- 🔄 **服务器地址与小组名自动互通**：切换内核模式时自动共享服务器地址、常用服务器收藏夹与小组名称，60 帧纯 GPU 动画丝滑无卡顿。
- 🖥️ **同机开服+联机智能直通**：当本机同时运行 **[N2N 超级节点](https://github.com/DaShulsc/n2n-supernode)** 与本客户端时，自动识别本机服务端并通过本地直连回路绕过路由器 NAT 回环与代理软件干扰，同时保持公网分享口令不变。

### 🔌 2. 傻瓜式 TAP 虚拟网卡自动准备（安装 / 修复 / 卸载）
- **首次启动与组网前全自动安装**：内置 OpenVPN `TAP-Windows V9 (tap0901)` 签名驱动与证书（兼容 `x64` / `x32`），首次打开自动静默准备虚拟网卡环境。
- **三大傻瓜式按钮**：工具箱内仅保留 **「📥 一键安装」**、**「🛠️ 一键修复」**、**「🗑️ 一键卸载」**，遇到网卡被禁用或驱动异常时点一下「一键修复」即可彻底搞定。

### 🎨 3. 零命令行负担的胶囊开关 & 常用服务器收藏夹
- **纯色高亮特性胶囊**：告别繁琐的 `-E / -G / -w` 命令行参数，所有特性以色彩胶囊呈现，点击即可查看通俗原理说明并一键开关。
- **服务器书签与延迟探测**：地址栏内置实时 `● XXms` 延迟指示灯与 `＋存` 下拉收藏夹（支持超长列表平滑滚动、备注管理与一键切换）。

### 👥 4. 同组当前在线列表 & ⚡ 快速 Ping 测速面板
- **实时队友状态感知**：自动展示同组在线队友的**虚拟 IP、昵称/系统版本、NAT 类型、P2P 直连 / IPv6 直连 / 服务器中转状态**（超过 3 人自动平滑滚动）。
- **⚡ 快速 Ping 面板**：点击任意队友即可单次或连续 Ping 测速，内置 12 柱实时延迟波形图、平均延迟/丢包率统计与可滚动回显终端。

### 🧰 5. 内置八大联机工具箱
1. 🔗 **房间口令分享 / 一键导入 (`n2n://...`)**：一键复制加密房间口令发给队友，粘贴口令自动切换对应内核并同步全部房间参数。
2. 📡 **局域网广播转发 (WinIPBroadcast)**：自动将 `255.255.255.255` 全局 UDP 广播以最高优先级绑定至虚拟网卡，彻底解决《我的世界》《魔兽争霸3》《红警》《星露谷》能 Ping 通却搜不到房间的问题。
3. ⚡ **虚拟网卡跃点数 (Metric) 一键改 1**：自动将虚拟网卡接口跃点数设为 `1`，确保多网卡环境下最优先走虚拟局域网。
4. 🔍 **NAT 类型检测器 (STUN)**：纯 Go 双 STUN 服务器四步探测，精准识别 `Full Cone / Restricted / Port Restricted / Symmetric` 并给出联机建议。
5. 🔌 **TAP 虚拟网卡环境管理**：傻瓜式一键安装、一键修复与一键卸载。
6. 🚀 **端口连通性 & P2P 带宽测速**：内置 TCP `15665` 零配置测速应答器，支持检测队友游戏端口是否被防火墙拦截并实测 P2P 吞吐带宽。
7. 🎮 **游戏网卡强制绑定 (ForceBindIP)**：针对只认第一块物理网卡的老游戏，一键绑定当前虚拟 IP 启动游戏。
8. 📋 **运行日志 & 防火墙一键放行**：实时查看 `edge.exe` 握手日志，单次 UAC 一键放行 Windows 防火墙。

---

## 📁 绿色版目录结构

```text
N2N边缘节点/
├── N2N边缘节点.exe              # 客户端桌面主程序 (v2.2.0)
├── config.json                 # 首次运行自动生成，保存配置与常用服务器收藏夹
├── logs/
│   └── edge.log                # 自动轮转的客户端运行日志
└── bin/
    ├── n2n-v3/edge.exe         # 静态编译 ntop/n2n v3.1.1 边缘节点内核
    ├── n2n6/edge.exe           # 静态编译 lucktu/n2n6 v2.3_7.8 边缘节点内核（已加固网卡兼容）
    └── tap-windows/            # 内置 OpenVPN TAP-Windows V9 (x64/x32) 虚拟网卡驱动与证书
```

---

## 🚀 快速上手

1. 前往 [Releases](https://github.com/DaShulsc/n2n-edge/releases) 下载 `N2N边缘节点-v2.2.0-win64.zip`，解压到任意目录，双击 **`N2N边缘节点.exe`**（程序会自动检测并准备好 TAP 虚拟网卡）。
2. 在顶部选择与服务器一致的内核模式（**`n2n v3 标准`** 或 **`n2n6 双栈`**），或点击 **「分享/导入口令」** 粘贴队友发来的 `n2n://` 口令。
3. 填写 **服务器地址** 与 **小组名称**（同房间队友填相同的小组名），点击右上角 **「启动组网」**。
4. 状态变为 **「已连接虚拟局域网」** 后，在左下方点击队友即可一键 Ping 测试连通性，开始愉快联机！

---

## 🛠️ 从源码编译

```powershell
git clone https://github.com/DaShulsc/n2n-edge.git
cd n2n-edge

# 1. 运行单元测试与静态检查
go test -v ./...
go vet ./...

# 2. 编译生产级可执行程序
wails build -clean -ldflags "-s -w"
```

---

## 🙏 致谢

感谢[小黄鸭](https://bugxia.com/357.html)及核心作者

- 🦆 **小黄鸭 (EasyN2N)**：<https://bugxia.com/357.html>
- ⚡ **n2n v3 官方核心 (ntop/n2n)**：<https://github.com/ntop/n2n>
- 🌐 **n2n6 双栈增强核心 (lucktu/n2n6)**：<https://github.com/lucktu/n2n6>

---

## 📄 开源协议

本桌面客户端由 **[M_DaShu](https://github.com/DaShulsc)** 设计与制作，采用 [MIT License](LICENSE) 开源；底层组网核心分别遵循 [ntop/n2n](https://github.com/ntop/n2n) 与 [lucktu/n2n6](https://github.com/lucktu/n2n6) 的 GPL-3.0 协议。
