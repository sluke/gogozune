# 更新日志

## 0.1.0 - 2026-12-26

### 新功能
- 发布 Gogozune 首个 macOS（Apple Silicon）版本，基于 Go 1.27+ 与 MyGo Native UI，参考 `skrud/zune-manager`。
- 通过 USB 浏览第一代 Microsoft Zune 30 GB 曲库（艺人三栏列表与专辑网格、流派、播放列表、照片、视频），支持实时搜索、自然排序与专辑封面懒加载。
- 三档安全模式：启动默认 `Read-Only`，`Add-Only` 仅通过窄接口 `AddTrackClient` 执行已确认的新增 MP3，`Full Manage` 需弹窗二次确认解锁且仅对当前连接有效。
- 完整曲库编辑（`Full Manage`）：单曲/批量元数据编辑（通过 `LIBMTP_Set_Object_String` / `LIBMTP_Set_Object_u16` 仅更新变更字段）、专辑重命名与专辑艺人修改、封面更换（JPEG/PNG 自动旋转缩放至 ≤240×240）、曲目归组新建专辑对象、播放列表新建/编辑/排序/删除、照片与视频管理、确认式覆盖与删除。
- GUI 与 CLI 共用的可验证原子备份（`ExportItems`）：要求空目录、Unicode NFC/大小写/清洗冲突检测、字节数与 SHA-256 复算，以及不覆盖已有文件的原子 `manifest.json` 发布。
- 严格只读的终端诊断 CLI（`gogozune-probe`）与合成 MP3 测试夹具生成器。

### 安全与可靠性
- 写前校验 MTPZ 认证、目标机型、原厂 3.3 固件、清单完整性、可用空间（保留 10 MiB 余量）与源文件 SHA-256 指纹。
- 所有操作绑定 `(generation, opID)`；一旦出现回执不确定即中止批次并退回 `Read-Only`，重连重扫后只读对账，禁止盲目重发。
- `device.Worker` 分离排队等待超时/取消与执行超时，仅实际执行中的调用超时才触发熔断。
- 连接失败、拔线与退出共用幂等关闭路径；延迟连接定时器随拔线/退出立即取消。
- 为图像解码增加尺寸/面积上限守卫，并补齐 ID3v2 与封面解析的模糊测试。

### 性能优化
- 单次遍历实现 `ArtistCounts` 与 `GenreCounts`（5,000 首合成曲目空查询艺人计数：约 0.29 ms / 9.5 KB，原 8.31 ms / 22.71 MB）。

### 文档
- 新增中英文 README 与基于合成数据渲染的界面截图。

### 平台与验证说明
- `v0.1.0` **仅提供 macOS（Apple Silicon）构建**。由于 `internal/mtp` 与 `internal/usb` 尚未实现 Windows USB/MTP 后端（当前为 stub），本次暂不发布 Windows 产物。
- 离线检查（单元/回归/无头 UI 测试、基准测试、模糊测试、CGO 竞态、`vet` 与 ad-hoc 签名打包）已全部通过；本轮重构及新增编辑能力尚待真机验证。
