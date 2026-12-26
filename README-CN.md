# Gogozune

[English](README.md) | 中文

基于 **Go 1.27+** 与 **[egoist/mygo](https://github.com/egoist/mygo)** Native UI 构建的原生 macOS 工具，用于通过 USB 浏览、备份、同步和管理第一代 **Microsoft Zune 30 GB**（原厂 3.3 固件）曲库。核心协议封装、Zune MTP 补丁与安全流程参考了 **[skrud/zune-manager](https://github.com/skrud/zune-manager)**。

全程不拆机、不刷机、不升降级、不格式化、不恢复出厂设置。

## 界面预览

> 以下截图由 MyGo 无头 UI 测试器使用合成测试数据渲染，不含任何真实设备信息。

![艺人三栏浏览器（浅色）](assets/screenshots/artists-light.png)

| 专辑网格（深色） | 同步计划预览 |
| --- | --- |
| ![专辑网格（深色）](assets/screenshots/album-grid-dark.png) | ![同步计划预览](assets/screenshots/plan-preview-light.png) |

| 播放列表管理（Full Manage） | 曲目元数据编辑 |
| --- | --- |
| ![播放列表管理（Full Manage）](assets/screenshots/playlists-full-manage-light.png) | ![曲目元数据编辑](assets/screenshots/edit-track-info-light.png) |

| 照片视图 | 视频视图 |
| --- | --- |
| ![照片视图](assets/screenshots/photos-light.png) | ![视频视图](assets/screenshots/videos-light.png) |

---

## 架构介绍

Gogozune 将全部业务逻辑、索引检索、标签解析、规划引擎与桌面界面保持在 **纯 Go 层**（离线测试无需 CGO），仅将 `libmtp` 与 macOS `IOKit` 隔离在两个薄薄的 Darwin CGO 叶子包中。

```mermaid
flowchart TD
    GUI["cmd/gogozune（MyGo Native UI）"] --> UI["internal/ui"]
    CLI["cmd/gogozune-probe（只读诊断 CLI）"] --> Store["internal/store"]
    UI --> Store
    Store --> Planning["internal/planning"]
    Store --> Library["internal/library"]
    Store --> Local["internal/local"]
    Store --> Device["internal/device"]
    Device -->|"ReadOnlyClient / AddTrackClient / WritableClient"| MTP["internal/mtp（CGO: libmtp-zune）"]
    GUI --> USB["internal/usb（CGO: IOKit 045E:0710）"]
```

### 参考上游与核心改进

项目沿用 [skrud/zune-manager](https://github.com/skrud/zune-manager) 的核心思路与 `zune-mtpz` `libmtp` 补丁（禁用会卡死设备的全量属性查询 `DEVICE_FLAG_BROKEN_MTPGETOBJPROPLIST_ALL`、连接进度回调、绕过缓存的 `LIBMTP_Object_Exists_On_Device` 等），并在架构上做了如下强化：

- **三层设备接口隔离**（`internal/device/client.go`）：
  - `ReadOnlyClient`：浏览、搜索、封面读取、容量刷新、对象存在性核验与校验导出。
  - `AddTrackClient`：仅暴露新增曲目所需的最小写接口（`SendSong`、`CreateAlbum`、`UpdateAlbum`、`SetAlbumArt`），供 `Add-Only` 专用。
  - `WritableClient`：完整管理接口（`UpdateTrackMetadata`、播放列表、图片、视频、删除）。
- **写前核对与会话归属保护**（`internal/store/{store,session,ops,flow,add}.go`）：
  - 每次连接默认进入 **`Read-Only`**。任何写入前均校验 MTPZ 认证、目标机型、3.3 固件、清单完整性及无待重扫状态。
  - `Add-Only` 预览绑定连接代次、曲库版本、本地文件 SHA-256 指纹、目标专辑和预计字节数；确认后一次性消费（防止双击重复提交），追加既有专辑前校验原有 `ItemIDs` 全部保留。
  - 每次操作绑定 `(generation, opID)` 令牌。一旦出现回执不确定或写入失败，立即中止批次、撤销写权限并退回 `Read-Only`，重连重扫后可通过 `ReconcilePending` 只读对账，禁止盲目重发。
  - 已断开连接的晚到回调只记入 `staleRecords`，绝不污染新会话。
- **排队取消与执行超时分离**（`internal/device/worker.go`）：
  - 所有 `libmtp` 调用在单 goroutine 串行执行。
  - 仅在队列等待时超时或取消返回 `KindQueueTimeout`，不会误触发熔断；只有*正在执行*的调用超时才会将 Worker 标记为 `stuck`。
- **可验证的原子备份**（`internal/planning/export.go`、`internal/store/export.go`）：
  - GUI 与 CLI 共用 `ExportItems` 实现。
  - 全量备份要求空目录，提前检测大小写、Unicode NFC 与路径清洗冲突；使用独占临时文件下载并核对字节数与 SHA-256；发布前重读磁盘文件复算校验和，并以不覆盖方式原子发布 `manifest.json`。
- **曲目元数据按字段增量更新**（`internal/mtp/session_darwin.go`）：
  - 修改标签时通过 `LIBMTP_Set_Object_String` / `LIBMTP_Set_Object_u16` **仅写入发生变化的字段**（标题、艺人、专辑、流派、轨号），避免 `LIBMTP_Update_Track_Metadata` 将时长、码率、采样率、播放次数或评分清零。
- **单次遍历曲库计数**（`internal/library/index.go`）：
  - `ArtistCounts` 与 `GenreCounts` 一次遍历匹配曲目即可得到总数与自然排序的分组计数，支持 NFC 与重音折叠归一化。
- **纯 Go 媒体解析与尺寸守卫**（`internal/local/`）：
  - 纯 Go ID3v2.2/v2.3/v2.4/ID3v1 标签解析（支持 UTF-16、UTF-8 及 GBK/GB18030 回退）与 MP3 帧/Xing/VBRI 时长估算。
  - 纯 Go JPEG/PNG 缩放与 EXIF 方向校正（专辑封面 ≤240×240，照片 ≤640px），解码前通过 `image.DecodeConfig` 限制最大宽高与像素面积。

### 目录结构

| 路径 | 职责 |
| --- | --- |
| `cmd/gogozune` | 桌面应用入口、macOS 菜单、文件选择器、USB 热插拔监听与安全退出 |
| `cmd/gogozune-probe` | 终端只读诊断 CLI 与合成 MP3 测试夹具生成器 |
| `internal/model` | 领域模型（`MediaItem`、`AlbumObject`、`PlaylistObject`、`TrackMetadataEdit`、`SafetyMode`、`DeviceIdentity`） |
| `internal/device` | `ReadOnlyClient` / `AddTrackClient` / `WritableClient`、错误分类、串行 `Worker` |
| `internal/mtp` | Darwin CGO 封装 `libmtp-zune`（附非 CGO stub） |
| `internal/usb` | Darwin CGO `IOKit` 热插拔监听 `045E:0710`（附 stub） |
| `internal/library` | NFC 归一化索引、自然排序、全文检索、单次遍历艺人/流派计数 |
| `internal/local` | 本地文件扫描、ID3 解析、MP3 时长估算、封面/图片预处理 |
| `internal/planning` | 重复检测、峰值空间规划（预留 10 MiB 余量）、删除规划、冲突检测与备份清单 |
| `internal/store` | 状态机、会话与操作生命周期、`AddFlow`、统一导出、元数据/专辑/播放列表/媒体操作 |
| `internal/ui` | MyGo Native UI（侧边栏、三栏浏览器、专辑网格、流派、播放列表、照片、视频与编辑弹窗） |
| `internal/testutil` | 合成 MP3/图片测试数据与内存模拟设备 `FakeZuneDevice` |

---

## 环境要求

- macOS（已在 Apple Silicon 上构建验证）与 Xcode Command Line Tools
- **Go 1.27+**
- 本地打过 Zune 补丁的 `libmtp`（位于 `../.local-build/mtp`，详见根目录 [README.md](../README.md) 与 `bash ../tools/build-local-libmtp.sh`）
- 用户自行提供的 MTPZ 认证文件（`~/.mtpz-data`），**切勿入库**

---

## 项目用法

### 构建与打包

在 `Gogozune/` 目录下执行：

```sh
# 打包独立 macOS 应用（自动收敛并重写动态库路径，执行本地 ad-hoc 签名）
bash scripts/bundle-macos.sh
# 产物：build/Gogozune.app

# 编译只读终端诊断 CLI
CGO_ENABLED=1 go build -o build/gogozune-probe ./cmd/gogozune-probe
```

### 桌面应用（`Gogozune.app`）

1. 可选：先运行无会话 USB 枚举检查：
   ```sh
   zsh ../tools/check-usb.zsh
   ```
2. 启动 `build/Gogozune.app` 并通过 USB 连接 Zune 30。应用会等待 2 秒让枚举稳定，完成 MTPZ 校验并读取曲库，默认进入 **`Read-Only`** 模式。
3. **三档安全模式**（工具栏 `Safety Mode` 菜单）：
   - **`Read-Only`（默认）**：浏览艺人（三栏列表 / 专辑网格）、流派、播放列表、照片、视频；搜索与排序；差异预览（Dry-Run）；导出全量 SHA-256 备份到空目录（`⌘B`）。
   - **`Add-Only`**：通过文件选择（`⌘O`）或拖拽添加新 MP3 曲目，自动跳过重复项。查看计划预览（新增曲数、新建/追加专辑、封面动作、预计占用空间）并勾选确认型号、3.3 固件、供电和备份后开始传输。
   - **`Full Manage`（需弹窗二次确认解锁）**：点击后勾选确认才对**当前连接会话**开放（拔线/重连后自动重置回锁定的 `Read-Only`）：
     - **单曲与批量元数据编辑**：右键曲目 → `Edit Info…`，修改标题、艺人、专辑、流派、轨号（批量模式留空表示保持原值）。
     - **专辑编辑与封面更换**：右键专辑 → `Edit Album…`、`Set Cover Art…`（JPEG/PNG 自动缩放至 ≤240×240）或 `Create Album Object…`；多选曲目右键 → `Group into New Album…`。
     - **播放列表管理**：新建、重命名、增删曲目、上下排序（`↑`/`↓`）与删除播放列表（不删除底层曲目）。
     - **照片与视频**：添加、导出与删除照片（自动旋转 JPEG ≤640px）与视频（`.wmv`/`.mp4`/`.m4v`，不做转码直传；Zune 30 硬件仅可靠播放 `320×240 WMV` ≤30 fps）。
     - **覆盖与删除**：在确认提示后覆盖重复曲目或删除选中曲目/专辑。
4. **异常恢复**：若写入出现回执不确定，批次会自动中止并退回 `Read-Only`，需重连重扫核对后再继续。若设备无响应（`stuck`），请退出 Gogozune 并软复位 Zune（长按 `Back + Up`）。

### 终端诊断 CLI（`gogozune-probe`）

CLI 当前**严格只读**。所有写命令在打开 USB 连接前即被拒绝（即使传入 `--allow-write`）。写入与编辑请使用桌面应用。

```sh
# 只读检查命令
./build/gogozune-probe info
./build/gogozune-probe list
./build/gogozune-probe albums
./build/gogozune-probe genres
./build/gogozune-probe playlists
./build/gogozune-probe folders
./build/gogozune-probe files
./build/gogozune-probe exists <id>
./build/gogozune-probe get <id> <file>
./build/gogozune-probe art-get <albumID> <file>
./build/gogozune-probe read-check <dir>
./build/gogozune-probe backup <empty-dir>   # 导出全部曲目并生成经校验的 manifest.json

# 生成合成测试 MP3（离线，无需连接设备）
./build/gogozune-probe make-test-album <dir>
./build/gogozune-probe make-unicode-check <dir>

# 打印连接各阶段耗时
ZUNE_PROBE_PROGRESS=1 ./build/gogozune-probe info
```

---

## 开发与离线测试

全部离线测试使用合成数据，不会连接或修改真机：

```sh
# 快速纯 Go 单元测试与 MyGo 无头 UI 测试
bash scripts/test.sh

# 完整离线质量检查
gofmt -l cmd internal
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 -cover ./...
CGO_ENABLED=0 go test -run=^$ -bench='Benchmark(Artist|Genre)Counts' -benchmem ./internal/library
CGO_ENABLED=0 go test -fuzz=FuzzParseID3v2 -fuzztime=3s ./internal/local
CGO_ENABLED=0 go test -fuzz=FuzzZuneAlbumArt -fuzztime=3s ./internal/local
CGO_ENABLED=1 go test -race -count=1 ./...
CGO_ENABLED=1 go vet ./... && CGO_ENABLED=1 go build ./cmd/...
```

## 相关文档与验收状态

- [重构方案与实施计划](docs/refactoring-plan.md) · [代码质量优化计划](docs/code-quality-plan.md) · [工作区开发约定](../AGENTS.md)
- **离线验证**：全部单元测试、回归测试（A1–D2）、无头 UI 测试、单次遍历基准测试、模糊测试、CGO 竞态测试、`vet` 及 `Gogozune.app` 本地签名打包均已通过。
- **真机验收（2026-12-25 基线记录；本轮改动后需重新验证）**：
  - 基线已通过：USB 检出（`045e:0710`）、固件 `03.30.00039.00-00435` 与 MTPZ 读取核验、4/4 全量备份与 SHA-256 清单、单曲合成 MP3 新增与回读 + 240×240 封面、二次连接旧曲与专辑引用完整性、原生播放列表读取/创建与设备端播放、`folders`/`files` 只读探测、图片上传与重连回读。
  - **待真机验证**：代码质量优化（A–F）后的各项行为、GUI 差异预览与确认流程、单曲/批量元数据编辑、专辑重命名/换封面/新建归组、播放列表编辑/排序/删除、视频上传与播放、设备端 `Pictures` 菜单显示、新增歌曲设备端播放、断线重连与取消边界安全恢复。
