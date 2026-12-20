# DJOneHub · Intel Mac / Windows 实测修复版

> 让大疆第一代 4G 模块成为电脑上长期可用的实体 SIM 终端。

DJOneHub 是一个非官方开源项目。它通过模块已有 USB 接口提供短信、4G、GPS、eSIM、来电及通话控制，不修改模块固件。

本分支基于 [rogerbush007-a11y/DJOneHub-mac-enhanced](https://github.com/rogerbush007-a11y/DJOneHub-mac-enhanced) 的 `v1.2.9`，基线提交为 `1c9c5da25ee79ebcc559b8d0c8128f541e932ca2`。2026 年 12 月 4 日在一台 Intel MacBook Pro 上完成真实 SIM 和另一部手机配合的验证；2026 年 12 月 20 日在 Windows 上补齐通话音频、打通 4G 上网并修复启动与界面问题。原作者提供的 Universal 包已包含 Intel 架构，本分支修正实机使用中发现的启动、日期解析、音频恢复和 Windows 适配问题。

## 平台状态

| 平台 | 包 | 当前状态 |
| --- | --- | --- |
| macOS 13+（x86_64） | 文件名含 `macOS-x86_64` 的完整 ZIP | 实机验证：蜂窝上网、短信收发、来电弹窗、接听、呼出、双向声音 |
| Windows x86-64 | `DJOneHub.exe`（本地构建，本分支可交叉编译） | 实机验证：4G 上网、短信、通话控制、通话音频链路；安装包待发布 |

Windows 的功能由本分支在 2026-12-20 补齐。此前上游 Windows 包只提供控制台，不提供 macOS 专用的 USB AT/eSIM、USB 4G 自动策略、原生通知、MapKit 或双向通话音频；本分支在这些缺失项上做了 Windows 原生实现，详见下文。

## 已验证的环境与功能

### Intel Mac（2026-12-04）

| 项目 | 实测情况 |
| --- | --- |
| 电脑 | Intel MacBook Pro（x86_64） |
| 系统 | macOS 15.7.4，x86_64 |
| 模块 | 大疆第一代 Baiwang QDC507，QDC507GLEFM21 |
| USB 身份 | `2CA3:4006`，保留原厂 VID/PID |
| 蜂窝数据 | 用户确认 4G 上网正常 |
| 短信 | 接收正常，发送测试短信并由接收方确认实际送达 |
| 电话 | 来电弹窗、接听、呼出、双向声音 |
| 连续通话 | 同一个 App 进程内连续两通呼出，再一通呼入，用户确认三通均有双向声音 |

### Windows（2026-12-20）

| 项目 | 实测情况 |
| --- | --- |
| 系统 | Windows x86-64 |
| 模块 | 大疆第一代 Baiwang QDC507，USB 身份 `2CA3:4006` |
| 驱动 | Quectel 驱动，AT 端口识别为 `COM7`（以设备管理器实际端口为准） |
| 蜂窝数据 | 切至 QMI 模式、`cmnet` APN 后获得 IP，用户确认 4G 上网正常 |
| 短信 | 收发链路通过 PDU AT 指令实现，控制功能可用 |
| 电话 | 拨号、接听、拒接、挂断、DTMF、来电显示、通话记录可用 |
| 通话音频 | WASAPI 桥接模块 UAC 端点与系统默认设备，启停生命周期验证通过 |
| 窗口与启动 | 控制面板正常弹出，重复启动时复用已有界面，黑窗闪烁已消除 |

这份记录对应一台电脑、一块模块和当天的 SIM/网络环境。其他 Intel 型号、Windows 版本、模块固件和运营商组合需要实机验证。**Windows 真实通话的双方听感尚未实测**，软件链路、设备识别与音频启停均已验证通过；长期运行、休眠唤醒、重插及长期反复通话尚未完成系统性验收。Mac 详见 [实测记录](docs/INTEL-MAC-VALIDATION.md)。

## 界面预览

> 以下均为真实界面截图；设备 IMEI 已遮蔽，号码、短信内容、联系人、验证码等隐私数据未纳入截图。

### Windows

<p align="center">
  <img src="docs/images/windows/overview.png" alt="Windows 概览" width="48%" />
  <img src="docs/images/windows/call.png" alt="Windows 通话" width="48%" />
</p>

概览页显示运营商、信号、网络与 SIM 状态；通话页提供拨号盘、呼叫按钮与通话音频开关。音频开关对应本次新增的 WASAPI 桥接能力。

### macOS

Mac 端界面预览见 [上游 README](docs/UPSTREAM-README-v1.2.9.md) 与 [v1.2.4 截图目录](docs/images/v1.2.4/)。

## 安装

### Windows

1. 从源码交叉编译得到 `DJOneHub.exe`（见[从源码构建](#从源码构建)），或等待本分支发布 Windows 包。程序为无控制台窗口的 GUI 程序，本地服务只监听 `127.0.0.1:7575`。
2. 插入已开通流量、短信和语音服务的 nano-SIM，使用支持数据传输的 USB 线连接模块。
3. 安装 Quectel 驱动。设备管理器中会出现多个接口，其中 AT 端口即为串口参数 `-port` 要填的端口（本实测机为 `COM7`）；蜂窝数据接口由系统识别为网卡。
4. 启动程序并指定 AT 端口，例如：

```text
DJOneHub.exe -port COM7
```

5. 桌面与开始菜单快捷方式已固定该参数。首次或重复双击都会同步打开控制面板；已有实例运行时复用其界面，不会因抢占串口而崩溃。

### macOS

从[本 fork 的发行页](https://github.com/Leon-Zhaohw/DJOneHub-mac-enhanced/releases/tag/v1.2.9-intel.20261204)下载文件名含 `macOS-x86_64` 的完整 ZIP 及对应的 `.sha256` 校验文件。

- 优先选择带 `-tested` 后缀的 ZIP：核心 App、后台和 libusb 与当天通过真实通话测试的安装逐字节一致。
- 不带 `-tested` 后缀的 ZIP 为同一业务源码的重新构建包，已通过自检、架构及签名结构检查，未另做一轮硬件听音测试。

1. 更新已有安装时先在 App 中"完全退出"。解压完整 ZIP，保留 `DJOneHubNotifier.app`、`djonehub`、`scripts` 和安装命令之间的目录关系。
2. 插入已开通流量、短信和语音服务的 nano-SIM，使用支持数据传输的 USB 线连接模块。
3. 双击 `安装 DJOneHub.command`。它安装本机后台与原生 App，并注册登录后自动启动。
4. 打开 DJOneHub，确认 SIM 已接入、运营商已注册。
5. macOS 阻止打开时，先尝试运行，再前往"系统设置 → 隐私与安全性"选择"仍要打开"。本地构建使用 ad-hoc 签名，尚未经过 Apple 公证。

安装位置为：

```text
~/Library/Application Support/DJOneHub/notifier/DJOneHubNotifier.app
```

日常打开该 App。关闭主窗口后可在菜单栏继续使用。"完全退出"会停止后台服务，之后需要重新打开 App 才能接收来电提示。

### 初次配置 4G 上网

两个平台使用的 USB 上网模式不同，请按平台操作。

**Windows（QMI 模式）**

1. 在设置的 AT 调试中查询当前模式：

```text
AT+QCFG="usbnet"
```

2. 若为 ECM 等其他模式，切到 QMI 并重启模块，等待重新枚举：

```text
AT+QCFG="usbnet",0
AT+CFUN=1,1
```

3. 模块以 QMI 方式重新枚举后，在 Windows 移动宽带连接中建立 APN 为 `cmnet` 的配置并连接。若收到 PDP 冲突提示，先释放已被占用的 PDP 上下文再连接。
4. 在系统网络设置确认已获得 IP（本实测为 `10.115.65.156`），并检查默认路由。

**macOS（ECM 模式）**

实测模块使用 `usbnet=1` 的 ECM 模式。若仍为原厂模式 0，可在 AT 调试执行：

```text
AT+QCFG="usbnet",1
AT+CFUN=1,1
```

SIM 应已开通数据服务，APN 应适合当前运营商。随后在系统网络设置检查 Baiwang 网卡和 DHCP 地址。模块重启会短暂中断其蜂窝连接，实测中用 Wi-Fi 保持电脑联网，单独验证模块蜂窝出口。项目的"检查 4G 出口"检查默认路由，其结果还需结合真实网页访问确认。

### 短信

在短信页撰写新信息，填入完整国际格式号码，例如中国大陆手机使用 `+86` 加 11 位手机号，中间不加空格。点击发送后，等待结果。

本分支把 App 短信请求超时从 8 秒提高到 65 秒，覆盖后台单段短信最长 45 秒的等待。多段长短信的耗时仍可能超过该窗口，需核对收件方后再重试，避免重复发送。模块返回 `sent=true` 只代表提交成功，实际送达应由接收方确认。后台默认关闭"读取后自动清理模块短信"，可在短信页自行开启。

### 双向语音

接通电话和传输声音是两条不同链路，两个平台的实现不同。

**Windows**

Windows 版使用 WASAPI 直接桥接模块 UAC 端点与系统默认设备，无需模块侧语音运行时：

- 下行（听到对方）：模块采集端点 → 系统默认扬声器。
- 上行（对方听到我）：系统默认麦克风 → 模块播放端点。
- 两端均为 8 kHz / 单声道 / float32，系统端使用混格式，桥接时实时重采样、单声道合并。
- 通话接通自动启动、挂断自动停止。设置中"通话音频"开关可手动开启。

前置条件：模块 USBCFG 已是完整 UAC 模式，Windows 原生识别模块的麦克风/扬声器端点。通话音频是否可用可在设置平台信息中查看 `call_audio` 状态。

**macOS**

设置显示"语音运行时已就绪"表示本机已下载组件，还需要模块侧 ADB、USB Audio、语音驱动和 Mac 麦克风/扬声器共同工作。

1. 在设置的"语音运行时"确认下载。App 从固定 MaVo 提交下载并校验组件。
2. 若模块已经具备 ADB/UAC，先直接进行通话测试。原厂组合末尾两位为 `0,0` 时，阅读下面的授权说明，再在发行包目录执行：

```sh
python3 scripts/enable-qdc507-voice.py --authorize-adb
```

辅助脚本面向本次验证的 QDC507 原厂 USB 身份。脚本检查当前无通话，先把 USB/网络/IMS/VoLTE 配置备份到本机，再使用旧式 `QADBKEY` 挑战完成授权，保留 `2CA3:4006` 和已有数据接口，只开启 ADB 与 USB Audio。授权密码仅在本机内存中生成和使用。

**这一步会持久授权模块 ADB 调试。配置备份能用于恢复 USB 设置，无法保证撤销 ADB 授权。模块重启期间网络会中断。请在理解这项变更后执行。**

3. 等待模块重新连接，确认设置中的 USB 配置末尾两个功能位均为 `1`。首次可能需要十几至几十秒。
4. 允许 App 使用麦克风。系统默认输入/输出选择 MacBook Pro 麦克风和扬声器，避免把模块自身的 AC/AS 设备当作电脑默认音频。
5. 首次通话会经 ADB 将已校验的运行时部署到模块临时目录，并建立语音路由。接通后等待数秒，再让双方讲话。
6. 连续测试两通呼出和一通呼入，分别确认双方有声音。

脚本会对不匹配的 USB 配置停止操作，请保留提示并检查实际模块身份。IMS/VoLTE、SIM 套餐与运营商兼容性仍是语音的前提。本次实测初始化前 `IMS=1,1`、`volte/disable=0` 已满足，辅助脚本保留这些值。模块内核需匹配上游语音运行时所要求的 `3.18.44`。

## 本分支的改动

### 2026-12-20：Windows 通话、短信与音频

- 新增 Windows WASAPI 音频桥：模块 UAC 采集端点接到系统扬声器，系统麦克风接到模块播放端点；8 kHz 单声道与系统混格式之间实时重采样，通话接通自动启动、挂断自动停止。
- 打通 Windows 通话链路，使拨号、接听、拒接、挂断、DTMF、来电显示、通话记录与通话音频开关可用；平台信息上报 `call_audio:true`。
- 启动最前面检测已有实例，复用其控制面板而非抢占串口崩溃；串口被占用时优雅退出并打开已有界面。
- 新增同步打开界面的 `openControlPanelSync()`，修复退出前异步 goroutine 来不及弹窗、快捷方式双击"没反应"的问题。
- macOS 专属的 `ifconfig` / `route` / `netstat` 调用加 `runtime.GOOS` 保护，消除每秒黑窗闪烁。
- 修复 WASAPI 的 COM 稳定性问题：选中设备被提前 `Release()` 的野指针、以及 defer 的 LIFO 顺序让 `Release()` 跑在 `Stop()` 前面导致的进程崩溃，改为显式有序清理。
- 将 WASAPI/COM 依赖（go-wca、go-ole）本地化到 `third_party/` 并通过 `go.mod replace` 引用，保证离线可编译。
- 4G 上网改为 QMI 模式 + `cmnet` APN，处理 PDP 冲突，验证获得 IP。

### 2026-12-04：Intel Mac 实测修复

- USB 启动探测使用现有的 12 秒超时保护，避免主服务卡在启动前。
- QDC507 AT 探测限定在 interface 2/3，避开诊断和数据接口。
- libusb 传输超时至少为 1 ms，避免不足 1 ms 被截断成无限等待。
- 接收完整秒与带小数秒的 ISO 8601 时间，修复来电记录解析失败引发的 App 重启后台循环。
- 延长短信提交请求超时，默认保留模块短信。
- 连接 Mac 音频桥的运行错误回调，清除失败会话标记以允许自动重连，并记录启动/失败信息。
- 提供经过本机实际执行的 QDC507 ADB/USB Audio 初始化辅助脚本、Intel 构建入口和使用说明。

文件级变更和技术边界见 [变更说明](docs/INTEL-MAC-CHANGES.md)。[原版 README](docs/UPSTREAM-README-v1.2.9.md) 保留供参考。

## 故障排查

| 现象 | 检查顺序 |
| --- | --- |
| 无法连接服务器 | 检查本机 `127.0.0.1:7575/api/health` 与后台日志，重新打开 App。该服务由本机后台提供 |
| 来电有回铃，Mac 无提示 | 保持 App 运行，查看 `call started ... incoming` 和后续是否出现后台重启。时间解析修复覆盖了本次遇到的问题 |
| 能收短信，发不出去 | 收件号码使用完整国际格式，记录实际错误，核对短信中心/套餐/运营商与收件方 |
| 通话接通无声（Windows） | 确认模块 UAC 麦克风/扬声器端点已被识别、`call_audio:true`、系统默认设备未被设为模块自身设备；通话页"通话音频"开关是否已开启 |
| 通话接通无声（Mac） | 检查 ADB 和 AC/AS 接口是否存在、麦克风权限、默认音频设备、日志的 `audio` 错误与模块语音路由状态 |
| 挂断后语音状态变为未启动 | 语音路由按通话生命周期启停，下一通接通后应重新启动。单凭空闲时 `ready=false` 无法判断授权丢失 |
| Windows 双击快捷方式没反应 | 确认 `-port` 参数为实际 AT 端口；已有实例运行时会复用其控制面板而非新开窗口 |
| Windows 4G 无 IP | 确认为 QMI 模式（`usbnet=0`）、APN 为 `cmnet`，释放冲突 PDP 后重连 |
| 换卡后表现不同 | 重新核对 SIM 服务、IMS/VoLTE 和运营商配置 |

日志与本机配置可能包含号码、短信与 SIM 标识，分享前先脱敏。

## 从源码构建

需要 Go 1.26.3 或更新的兼容版本、系统 `make`、`curl`、Python 3，以及可以下载 Go 依赖的网络。Windows 依赖已本地化到 `third_party/`，可离线编译。

```sh
# macOS Universal（需要 Intel Mac、完整 Xcode、pkg-config 与官方 libusb 源码）
scripts/package-macos-universal.sh v1.2.9
scripts/build-dmg-universal.sh v1.2.9

# Intel Mac 安装包（仅生成 x86_64 包）
./scripts/build-intel.sh

# Windows x86-64（交叉编译，产物为无控制台窗口的 GUI 程序）
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false \
  -ldflags="-s -w -H=windowsgui" -o dist/DJOneHub.exe ./cmd/djonehub-macos
```

Windows 包在 Mac 上只能交叉编译，不能替代 Windows 真机验证。2026-12-20 已在真机完成编译、服务健康、平台能力、音频启停与快捷方式启动验证。

## 使用提醒

- 使用蜂窝数据、短信、通话与 eSIM 前，请确认运营商协议、资费及当地法律要求。
- GPS 默认关闭；定位信息仅在本机读取和展示。
- 本项目不会上传 SIM、短信、联系人、录音或卡片资料。
- 与 DJI、Quectel、运营商及 eSIM 厂商不存在隶属或授权关系。

## 来源与许可证

本分支继续遵循上游的 PolyForm Noncommercial 1.0.0，仅允许许可证定义的非商业用途。保留原始版权、Required Notice 和各第三方许可证。MaVo 主机端代码、libusb、go-wca、go-ole 等组件分别遵循其自己的许可。

模块侧语音运行时从固定上游获取，本仓库及发行包不包含 `.ko` 和 `.armv7` 文件。初始化辅助脚本参考了 [DJOneHubNative 的 QDC507 研究](https://github.com/cr-zhichen/DJOneHubNative/blob/v1.1.2/docs/MODULE_RESEARCH.md)，使用系统 OpenSSL 完成旧式授权计算。该参考项目提及的 QADBKEY 兼容资料来源保留在第三方说明中。

许可证与第三方声明见 [LICENSE](LICENSE)、[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)、[OPEN_SOURCE_SCOPE.md](OPEN_SOURCE_SCOPE.md)。

Required Notice: Copyright iniwex5 (https://github.com/iniwex5/vohive)
