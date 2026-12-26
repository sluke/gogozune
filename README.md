# Gogozune

使用纯 Go（Go 1.27+）与 [egoist/mygo](https://github.com/egoist/mygo) Native UI 重构的 Microsoft Zune 30 GB macOS 曲库同步工具（参考上游 `../zune-manager`）。

- **详细设计**：见 [重构方案与实施计划](docs/refactoring-plan.md)。
- **首版安全要求**依照根目录 [AGENTS.md](../AGENTS.md) 与 [README.md](../README.md)。保留原厂 3.3 固件，默认只读，读接口、`AddTrackClient` 与 `WritableClient` 分离。认证、机型、3.3 固件、清单完整性与写前确认通过后，首版生产入口仅允许按本次确认的计划新增音频曲目；覆盖、删除、播放列表与图视频写入在首版生产入口关闭。断线或回执不确定时立即中止批次并撤销写权限，重连重扫核对。
- **代码质量优化进展**见 [代码质量优化计划](docs/code-quality-plan.md)。A–F 的离线修复、回归测试、单次遍历计数基准与模糊测试已落地；真机各项在修改后须重新验证。

## 构建与测试

在 `Gogozune/` 目录下执行：

```sh
# 离线单元测试 + MyGo 无头 UI 测试（无需连接设备，无需 CGO）
bash scripts/test.sh

# 离线质量检查。后两项使用 macOS 原生工具链及本地 libmtp，不启动应用
gofmt -l cmd internal
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 -cover ./...
CGO_ENABLED=0 go test -run=^$ -bench='Benchmark(Artist|Genre)Counts' -benchmem ./internal/library
CGO_ENABLED=0 go test -fuzz=FuzzParseID3v2 -fuzztime=3s ./internal/local
CGO_ENABLED=0 go test -fuzz=FuzzZuneAlbumArt -fuzztime=3s ./internal/local
CGO_ENABLED=1 go test -race -count=1 ./...
CGO_ENABLED=1 go vet ./... && CGO_ENABLED=1 go build ./cmd/...

# 编译终端诊断 CLI（启用 CGO，链接 ../.local-build/mtp/lib/libmtp.dylib）
CGO_ENABLED=1 go build -o build/gogozune-probe ./cmd/gogozune-probe

# 打包独立 macOS 应用 Gogozune.app（自动收敛并重写动态库路径）
bash scripts/bundle-macos.sh
```

## 诊断 CLI（默认只读）

```sh
# 只读命令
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
./build/gogozune-probe backup <empty-dir>   # 导出并生成含 SHA-256 的 manifest.json

# 合成测试 MP3（无需真机）
./build/gogozune-probe make-test-album <dir>
./build/gogozune-probe make-unicode-check <dir>

# 写命令在未接入统一确认计划流程前一律拒绝（含传入 --allow-write）
# 请使用桌面应用的 Read-Only 预览与 Add-Only 确认流程新增音频曲目。
```

## 真机验收状态

模拟与离线测试仅验证对应纯 Go 逻辑与 UI 交互；以下记录 2026-12-25 真机实测结果，未在设备端确认的项目均保持「待验证」：

- USB 检出（`zsh ../tools/check-usb.zsh`）— **已通过**（单台 `045e:0710`，退出码 `0`）
- 固件（3.3）与曲库只读读取、MTPZ 认证核验 — **已通过**（软复位后 `gogozune-probe` 捕获 `(MTPZ) Successfully authenticated with device.`，读出固件 `03.30.00039.00-00435`；此前卡在 `0x2020` 时亦已验证能正确阻断）
- 全量导出备份 + SHA-256 清单校验与抽查播放 — **备份校验已通过**（4/4 文件字节数与 SHA-256 一致，无路径冲突）
- 单曲（全新专辑、合成无 DRM MP3）新增 + `objectExists` 回读核验 — **已通过**（新增 1 首 + 新专辑 + 300×300→240×240 封面；回读音频字节与 SHA-256 完全一致，封面为有效 JPEG）
- 二次连接：旧曲与专辑引用完整 — **已通过**（重连比对原有 4 首曲目与 4 个专辑完全无变化，仅新增 1 首 / 1 专辑，重复键匹配一致）
- 原生播放列表读取、创建与设备端显示播放 — **已通过**（真机创建并回读验证测试播放列表，拔线后 Zune 30 原生 `Playlists` 菜单可显示并播放对应测试曲目）
- 播放列表编辑（重命名 / 加减曲目 / 排序）与删除 — **离线测试通过，真机待验证**
- 目录与全对象只读探测（`folders` / `files`）— **已通过**（Zune 30 默认目录句柄均为 `0xffffffff`，所有对象扁平存放在 `parent=0`，按格式与句柄前缀分类）
- 图片上传与回读（`put-pic`）— **上传与重连回读已通过**（合成 640×480 JPEG 上传并通过 `objectExists` 核验；重连后 `info` 与 `files` 准确检出该图片及字节数）
- 设备端 `Pictures` 菜单显示测试图片 — **待验证**（需拔线在 Zune 30 原生 `Pictures` 菜单目视确认）
- 视频上传、显示与播放（`put-video` / GUI）— **离线测试通过，真机待验证**（**不做转码**，直接同步 `.wmv`/`.mp4`/`.m4v`，含同名同大小去重与可用空间校验；Zune 30 硬件仅可靠播放 `320×240 WMV` ≤30 fps）
- 差异预览（Dry-Run）与确认计划（GUI 端） — 待验证
- 拔线后 Zune 音乐菜单查找新测试曲、封面显示与实际播放 — 待验证
- 断线重连与取消边界安全恢复 — 待验证
