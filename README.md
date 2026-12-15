<p align="center">
  <img src="assets/logo.png" alt="oh-my-antigravity logo" width="96" />
</p>

# oh-my-antigravity

**Antigravity Desktop 桌面启动助手（Windows / macOS / Linux 单文件零依赖版）** —— 解决部分账号登录官方原版 Antigravity 时被地区资格页拦截（`Sorry, this account is ineligible to use Antigravity`）的问题，**不修改客户端安装包、不改 `app.asar`、不污染系统根证书库**，官方客户端自动更新也不会失效。

> 💬 **学 AI 和技术加 QQ 群：`971026075`**  
> 欢迎进群交流 AI 工具、开发实战、问题排障与后续版本更新。

---

## 一、效果预览

### 1. 背景：Google 账号服务条款归属地为「中国」（单换海外节点/IP 仍会被拦截）
![Google账号归属地为中国](assets/00-account-region-cn.png)

### 2. 使用前：登录后被资格页整页拦截
![使用前地区资格拦截界面](assets/01-ineligible.jpg)

### 3. 使用中：启动助手自动接管、剥离拦截并记录全流程日志
![Antigravity 启动助手运行界面](assets/02-launcher.png)

### 4. 使用后：顺利进入客户端并正常发起对话
![成功进入对话效果](assets/03-chat-working.png)

---

## 二、核心特点

- **跨平台单文件即下即用**：仅需在 [Releases](https://github.com/zc-zhangchen/oh-my-antigravity/releases) 下载对应系统的版本（Windows `AgyLauncher.exe` / macOS `AgyLauncher-darwin-arm64.zip` & `darwin-amd64.zip` 解压即得 `AgyLauncher.app` / Linux `agy-launcher-linux-amd64` & `linux-arm64`），无需安装 Node.js、Python 或 GTK/Qt 运行库。
- **零改包、抗升级**：通过原版客户端原生环境变量启动本地转发通道与独立本地证书，完全不改动官方 `Antigravity`、`app.asar` 或系统证书库。
- **网络自适应**：Windows 自动跟随 WinHTTP 系统代理；macOS 自动通过 `scutil --proxy` 跟随系统代理；Linux 自动读取环境变量（`HTTPS_PROXY`/`HTTP_PROXY`/`ALL_PROXY`）与 GNOME (`gsettings`) / KDE (`kioslaverc`) 桌面代理，并支持手动指定 `HTTP` / `SOCKS5` 上游或直连。
- **原生兼容 WSL 2（NAT 与镜像网络）**：默认开启 **“WSL 兼容模式”**，自动绑定宿主机 WSL 虚拟网卡并通过 `WSLENV` 透传代理通道与 `/mnt/...` 证书路径（同时兼容 `.wslconfig` `networkingMode=mirrored`），切换 Antigravity 至 WSL 模式后同样生效。
- **多屏高分屏适配 + 系统托盘常驻**：支持在不同分辨率与缩放比显示器之间自由拖动不变形；点击右上角关闭默认最小化到右下角系统托盘持续提供本地转发。
- **清晰流程日志**：窗口内置“流程执行日志”，分阶段展示初始化、网络测速、客户端拉起、资格校验与改写、模型可用性验证和对话连接状态。

---

## 三、下载与使用教程

### 第 1 步：下载程序（`v2.4.1`）
前往本仓库的 [Releases 页面](https://github.com/zc-zhangchen/oh-my-antigravity/releases) 或直接点击下方直链下载对应平台版本：

| 平台 | 文件 | SHA-256 |
| :--- | :--- | :--- |
| Windows (`amd64` 桌面版) | [`AgyLauncher.exe`](https://github.com/zc-zhangchen/oh-my-antigravity/releases/download/v2.4.1/AgyLauncher.exe) | `A45340CED17B03C9D2C7399E432007BAEF1563A23C778AE43E0C960DBDC7A3D8` |
| macOS (Apple Silicon `arm64` `.app` 压缩包) | [`AgyLauncher-darwin-arm64.zip`](https://github.com/zc-zhangchen/oh-my-antigravity/releases/download/v2.4.1/AgyLauncher-darwin-arm64.zip) | `EA5971466D20A75BE5FD5CB76566F551F97080DDCC2DD5D3A40962AF024AB78A` |
| macOS (Intel `amd64` `.app` 压缩包) | [`AgyLauncher-darwin-amd64.zip`](https://github.com/zc-zhangchen/oh-my-antigravity/releases/download/v2.4.1/AgyLauncher-darwin-amd64.zip) | `33F5E15D0035541EE588DEAA9FF93804568A153F901665116383A6DAE758CC68` |
| Linux Desktop (`amd64`) | [`agy-launcher-linux-amd64`](https://github.com/zc-zhangchen/oh-my-antigravity/releases/download/v2.4.1/agy-launcher-linux-amd64) | `6A1142730786FE6D046D1D1787993F9C0E02A1675738F5E69092794AB0A75295` |
| Linux Desktop (`arm64`) | [`agy-launcher-linux-arm64`](https://github.com/zc-zhangchen/oh-my-antigravity/releases/download/v2.4.1/agy-launcher-linux-arm64) | `8971284C3FB929EFD08DEDD5C40452A46AD19F116351FDFAAAF6694562E1A473` |

### 第 2 步：先退出已在运行的 Antigravity（重要）
由于 Antigravity 客户端自带单实例保护机制，**如果之前直接打开了 Antigravity，请先完全关闭所有 Antigravity 窗口**，再由本启动助手重新拉起，否则代理配置不会注入到后台语言服务。

### 第 3 步：确认上游代理正常开启
若你的网络需要代理访问 Google，请先正常开启常用的代理工具（如 Clash / v2ray 等系统代理）。

### 第 4 步：启动助手并拉起 Antigravity
**Windows 桌面端**：
1. 双击运行 `AgyLauncher.exe`；
2. 确认界面中 **“客户端路径”** 已自动识别到你的 `Antigravity.exe`（若为自定义路径，点击 **“浏览...”** 手动选择一次即可自动记住）；
3. 确认 **“上游模式”**（默认 `自动跟随系统代理`，如需固定端口可切为 `手动指定代理地址` 并填如 `http://127.0.0.1:7890` 后点 **“保存”**），可点击 **“测试连接”** 验证到云端的延迟；
4. 点击蓝色主按钮 **“启动 Antigravity”**，在弹出的官方客户端中完成登录即可正常使用。

> 保持 `AgyLauncher.exe` 在系统托盘运行即可持续工作；如需彻底关闭，右键托盘图标选择 **“退出程序”** 或点击界面右下角 **“退出程序”**。

**Linux Desktop 桌面端**：
```bash
chmod +x ./agy-launcher-linux-amd64
./agy-launcher-linux-amd64
```
- 常用参数：
  - `--client /path/to/antigravity`：指定 Linux 版 Antigravity 路径（支持 `/usr/bin/antigravity`、`/opt/...`、`*.AppImage`，会自动记住）；
  - `--upstream http://127.0.0.1:7890`（或 `auto` / `direct` / `socks5://...`）：指定上游代理并保存；
  - `--probe`：启动前测试到云端的加密握手延迟；
  - `--relaxed-cert`：开启宽松证书模式；
  - `--proxy-only`：仅启动本地网关并打印可直接用于手动启动客户端的 `export` 环境变量；
  - `--install-desktop`：在 `~/.local/share/applications/agy-launcher.desktop` 创建 Linux 桌面应用快捷方式（并安装应用图标）。

**macOS 桌面端（Apple Silicon `arm64` / Intel `amd64`）**：
1. 根据芯片架构下载 `AgyLauncher-darwin-arm64.zip`（M1/M2/M3/M4）或 `AgyLauncher-darwin-amd64.zip`（Intel），在访达中双击解压得到带图标的 **`AgyLauncher.app`**（可拖入「应用程序 / `/Applications`」）；
2. 双击 **`AgyLauncher.app`** 启动（会自动弹出终端窗口显示实时流程日志并拉起 Antigravity）；
3. 若首次打开提示 **“无法验证开发者 / 已损坏”**（未签名应用触发 macOS Gatekeeper 隔离），打开终端执行一次以下命令移除隔离属性后即可正常双击：
   ```bash
   xattr -cr ~/Downloads/AgyLauncher.app   # 若已移至应用程序目录，改为 /Applications/AgyLauncher.app
   ```
- 高级命令行参数（如需自定义参数，可直接调用包内可执行文件）：
  ```bash
  /Applications/AgyLauncher.app/Contents/MacOS/agy-launcher --probe --upstream auto
  ```
  - `--client /Applications/Antigravity.app`：指定 macOS 版 Antigravity 路径（支持直接传 `.app` 包或内部二进制路径，默认自动识别 `/Applications/Antigravity.app` 与 `~/Applications/Antigravity.app`）；
  - `--upstream auto`（自动通过 `scutil --proxy` 读取系统代理）/ `http://127.0.0.1:7890` / `socks5://...` / `direct`；
  - `--probe` / `--relaxed-cert` / `--proxy-only`：与 Linux 端一致；
  - `--install-app`：在 `~/Applications/AgyLauncher.app` 生成独立副本应用。

---

## 四、进阶用法

- **绿色便携模式**：默认配置、本地证书与运行日志存放在 `%APPDATA%\AgyLauncher\`。如果在 `AgyLauncher.exe` 同级目录新建一个名为 `data` 的空文件夹，程序会自动切换为纯便携模式，所有文件均保存在 `./data/` 下。
- **快捷命令行参数**（可用于创建桌面快捷方式一键无感启动）：
  - `AgyLauncher.exe --tray`：启动后直接静默最小化到系统托盘；
  - `AgyLauncher.exe --quick-launch`：在托盘常驻并立即拉起注入后的 Antigravity。

---

## 五、常见问题（FAQ）

1. **已经进入主界面，但发消息或拉取模型时日志提示 `403` / 权限受限？**
   - 本工具负责解除客户端侧的资格页拦截；如果你的账号原本在云端未分配可用服务档位且 Google 服务端直接拒绝开通或模型请求，本地转发无法替代服务端赋权，请更换已有可用资格的账号或使用合规企业/GCP 项目。
2. **日志提示本地证书握手失败？**
   - 勾选界面上的 **“宽松证书模式”**，点击 **“保存”**，关闭旧 Antigravity 窗口后重新点击 **“启动 Antigravity”** 即可。
3. **默认端口 `50100` 被占用怎么办？**
   - 无需手动处理，程序会自动检测并切换到空闲本地端口（在右上角绿色状态胶囊与日志中可见）。
4. **Antigravity 切换到 WSL 模式后如何使用？**
   - 程序默认已勾选 **“WSL 兼容模式”**，会自动探测 WSL 虚拟网卡（若冷启动尚未初始化虚拟网卡或存在多张虚拟网卡，则会通过当前发行版的 `/proc/net/route` 动态识别宿主机网关 IP），并通过 `WSLENV` 透传代理与证书路径（兼容 UTF-8/UTF-16 编码的 `.wslconfig` 镜像网络 `networkingMode=mirrored` 配置及含中文/空格路径）。
   - 请确保 WSL 自身网络可正常访问 Google 账号认证服务（如开启代理工具 TUN 模式、镜像网络，或在 WSL `~/.bashrc` 配置可用的 `https_proxy`）；若 Windows 防火墙拦截 WSL 到宿主机的 NAT 连接，请在防火墙放行 `AgyLauncher.exe` 或切至镜像网络模式。

---

## 六、源码结构与自行编译

本项目已开源完整 Go 桌面端与代理内核源码（零第三方依赖，仅依赖 Go 标准库与对应平台原生接口；构建脚本仅使用 Python 3 标准库）：

- **环境要求**：Go `1.23+`、Python `3.x`（支持 Windows `amd64`、Linux `amd64` / `arm64`、macOS `amd64` / `arm64` 交叉编译）
- **目录结构**：
  - `cmd/agy-unlocker/`：平台入口（`main_windows.go` 桌面 GUI / `main_unix.go` macOS & Linux CLI / `desktop_linux.go` / `desktop_darwin.go`）与 Windows 资源清单（`.syso`）
  - `internal/ui/`：Windows 原生 Win32 + GDI 窗口界面、品牌 Logo 绘制、动态 DPI 适配与系统托盘（`//go:build windows`）
  - `internal/proxy/`：跨平台本地 CONNECT 网关、分流转发、流程日志与单元测试
  - `internal/rewrite/`：初始化阶段资格校验响应兼容改写与解压处理
  - `internal/cert/`：本地私有根证书生成与按域名动态签发证书
  - `internal/upstream/`：Windows WinHTTP / macOS `scutil` / Linux GNOME & KDE 系统代理探测、WSL 虚拟网卡与镜像模式识别、HTTP / SOCKS5 上游隧道拨号
  - `internal/launcher/`：Windows / macOS (`.app` 解析与直拉) / Linux 客户端自动定位、单实例检测、隔离环境注入与安全拉起
  - `internal/config/`：运行目录（Windows `%APPDATA%\AgyLauncher` / macOS `~/Library/Application Support/AgyLauncher` / Linux `$XDG_CONFIG_HOME/agy-launcher`）、便携 `./data` 模式、内嵌 Logo 与配置持久化
  - `internal/vault/`：构建期动态密钥加密的字符串库
  - `tools/`：图标与清单生成器（`gen_rsrc.py`）、加密串生成器（`gen_vault.py`）、Go AST 混淆暂存器（`stager/`）、多平台发布构建脚本（`build_release.py`）与二进制明文审计工具（`audit_binary.py`）

- **运行测试**：
  ```powershell
  go test -v ./...
  ```
- **一键构建全平台发布版**（自动重生成资源与随机密钥加密表，执行编译、自检及 `audit_binary.py` 审计，输出至 `dist\`）：
  ```powershell
  # 构建 Windows + Linux (amd64/arm64) + macOS (amd64/arm64) 全部版本
  python .\tools\build_release.py --target all

  # 或仅构建单平台：windows-amd64 / linux-amd64 / linux-arm64 / darwin-amd64 / darwin-arm64
  python .\tools\build_release.py --target darwin-arm64
  ```
- **普通开发编译**：
  ```powershell
  # Windows
  go build -ldflags "-H=windowsgui" -o AgyLauncher.exe ./cmd/agy-unlocker
  # Linux
  GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o agy-launcher-linux-amd64 ./cmd/agy-unlocker
  # macOS (Apple Silicon)
  GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o agy-launcher-darwin-arm64 ./cmd/agy-unlocker
  ```

---

## 七、交流与反馈

- **QQ 交流群：`971026075`**（学 AI 和技术加 QQ 群：`971026075`）
- 觉得好用欢迎点个 ⭐ Star 支持！
