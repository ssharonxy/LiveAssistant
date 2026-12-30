> 2026-12-29 更新见 [E1 受控定位与回归](E1.md) 和 [E2、E3 实验](PILOT.md)。下文保留首轮交接基线。

# LiveAssistant 首轮交接记录 · 2026-12-24

依据技术文档《LiveAssistant 三类异常与多观测点联合科研实验方案 v1.0》第 2、7.3–7.6、8、9.1 节。当前仅 P0-1 离线验证。**MOCK 是模拟数据，真实 F02 复核数为 0。**

## 本地复现

在仓库根目录执行，Python 3.11+ 标准库，SQLite 需支持 JSON。
 
```sh
cd research
python3 -B -m unittest
work=$(mktemp -d)
python3 evidence.py "$work/index.db" --import-dir fixture
python3 evidence.py "$work/index.db"
```

打开 [试验列表](http://127.0.0.1:17891/api/v1/trials)、[六点覆盖](http://127.0.0.1:17891/api/v1/trials/T001)、[35 秒附近证据](http://127.0.0.1:17891/api/v1/trials/T001/evidence?points=A1,A2,P2&start_s=30&end_s=40)。Ctrl+C 停止。只绑定本机，未做用户鉴权，不对外转发。

| GET /api/v1 下的路径 | 参数和返回 |
|---|---|
| /trials | session、mode 可选，返回来源及摘要哈希 |
| /trials/{id} | 点位按有效性分组的记录数和起止秒 |
| /trials/{id}/evidence 或 /timeline | points 逗号分隔、metric、start_s、end_s 闭区间。按试验秒和证据号排序，尚无内容对齐 |

列表和明细流用 limit 1–500、cursor 从 0 开始，next_cursor 为 null 时结束。未知路径 404，非法过滤 400，索引不可用 503。无写接口、文件读取或真值路由。

## 导入契约 v1.0

fixture 是可执行示例。每轮一个目录，中心单写入，先汇总各主机记录，再导入。manifest.json 仅含 session_id、全局唯一 trial_id、mode 和 evidence.jsonl 原始字节 SHA-256。同号同摘要同来源跳过，冲突拒绝，重建时用新库。MOCK 与真实 REPLAY 分库，模式由归档者声明，不能证明来源。LIVE 尚未接入。

JSONL 每行字段见 fixture 首行和 evidence.py 的 FIELDS。保留主机 UTC、单调纳秒、试验秒、时钟误差毫秒、可空媒体 PTS/时基。当前支持布尔或数值指标，非 valid 时 value=null、program_state=unknown，原因限 no_source、expired、capture_error、unverified。file_path 只定位归并后 JSONL 行，原始媒体另存，尚未校验媒体或建立片段映射。归并前须人工审查来源标识等自由字段，禁止包含标签、密钥、操作日志和故障名。模拟数据在 10、35、55 秒各六条，P2 全程 unavailable，不能据此计算传播时延。

## 仓库与环境核验

| 模块 | 现有能力及验证 | 缺口与下一步 |
|---|---|---|
| frontend/src | 7 个 HTML，network.html 使用 session、network/{interfaces,snapshot,selection,route,connectivity} 与 events | 其它页面仍为原型。接入来源标记、质量与回放，隔离配置操作 |
| network-agent | 根目录 go build -o /tmp/la24-check ./network-agent 生成 arm64。默认缓存下测试找不到 testing 和 httptest，GOCACHE=$(mktemp -d) go test ./network-agent/... 通过 api、network | 仅复用只读快照，核验实际出口再转 N1。未执行路由、选网或设备操作 |
| Agent A/B | 网络模块已有，当前两个工作目录未找到交接所述 v0.1 脚本包 | 找回脚本，确认 DM3S、ATEM、编码器只读字段，接入采集卡、同会话媒体与返看导入 |
| 中心索引与诊断 | 新增离线导入和只读查询 | 尚缺媒体分段校验、对齐、拒判、诊断报告及盲测。先验证真实单轮 |

本机 Darwin arm64，macOS 27.2.1，Go 1.27.4，Node 24.24.0，Python 3.14.7，SQLite 3.54.0，Homebrew ffprobe 9.1。未实测采集权限、总线、SSD 长时写入或并发能力。

## 8306 核验单与首轮 F02

以下均待现场确认。逐行填写设备型号/编号、源端口 → 线缆编号 → 目的端口、采集主机、实测方法、可用性及原因。主链和旁路分别记录，未验证不填正常。

| 点位 | 源与旁路方式 | 核验字段与归档输出 | 可用性 |
|---|---|---|---|
| A1 | 接收机 → DM3S CH01，核验静音前表头或独立分接 | channel、取点、单位、电平 → aux/A1/meter.jsonl | 待核 |
| A2 | DM3S 实际输出 → ATEM，独立监听或输出表 | bus、物理口、取点、电平 → aux/A2/output_meter.jsonl，表头不能证明线缆末端 | 待核 |
| A3 | ATEM 实际输入，只读表头或画面记录 | input、ON/AFV、表头位置 → aux/A3/input_state.jsonl | 待核 |
| P1 | ATEM 真 PGM → SDI 卡或已验证 USB | 帧率、声道、采样率、PTS、掉帧 → P1/media、features.jsonl | 待核 |
| P2 | 确认内置编码或外置 OBS，同会话旁路或接收服务 | 会话、接收边界、轨道、PTS/DTS → P2/media、packets.jsonl | 待核 |
| P3 | 独立终端实际播放 → 屏录及系统伴音 | 缓冲、错误、时间、音轨 → P3/media、player.jsonl | 待核 |
| V0/V1/V2 | 授权参照、导播实际输入、编码实际输入分别分接 | 源编号、格式、时间 → ref 与 aux/V1、aux/V2 | 待核 |
| D1/N1 | 编码器只读统计、实际出口网口快照 | 掉帧、码率、接口、计数、采样时间 → P2/encoder.jsonl、network.jsonl | 待核 |

1. 仅限授权隔离彩排。备份配置，确认连续语音与画面、角色和恢复手段。预接全部可用点，逐路再并发试录，回看音画并记录磁盘、掉帧、时钟偏差。容量不足就分主机。禁止正式直播注入。
2. 分配中性编号，独立受限根目录保存操作真值。采集员连续留存各点，记录 UTC、单调时间和起录误差。先录 30 秒稳定基线，确认 P3 稳定。由授权操作员约 30 秒关闭 CH01 ON，约 40 秒恢复，分别记尝试、生效与恢复。70 秒后待 P3 稳定、配置复核再停录。
3. 封存原件、逐文件计算 SHA-256，核对转存副本。按连续视频及前后锚点做内容匹配，记录误差，低置信不测。独立复核六点、物理边界、缺失与采集质量。归并脱敏数值证据后用 REPLAY 新库试导入，核对条数与时间范围。未完成复核前不扩大 E1。

验证记录：模拟导入 18 条，重复返回 unchanged。测试使用内存 HTTP 请求验证处理器，含查询、分页、缺失、非法参数、拒绝 POST 与真值路径隔离，另测摘要不匹配。沙箱拒绝监听且未获额外授权，未验证实际端口访问和浏览器页面。
