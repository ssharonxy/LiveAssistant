# LiveAssistant 采集与本机工作台

[八周实验操作手册](../research/EXPERIMENTS.md) 包含 Agent B、多主机归档、试验控制、盲测和前端回放。运行 `sh research/reproduce.sh "$(mktemp -d)/study" --serve` 可启动本机模拟演示。

[现场工作区说明](../frontend/README.md) 介绍设备清单、现场任务用途、节目来源绑定、证据时效和检查记录。只有明确配置 `"purpose":"field"` 的 LIVE 任务可用于现场。

[设备子网规划使用说明](ipam/README.md) 包含离线示例、CSV 与 JSON 导入、地址分配和版本恢复。执行 `go run ./network-agent` 后打开[子网规划](http://127.0.0.1:17890/devices.html#ipam)，无需启动采集任务。

## Agent A

Go 进程在本机托管页面，读取网络、设备和编码器状态。一次记录对应一个试验和一个采集实例。Agent 只写本地文件，不操作信号路径、不注入故障、不写证据库。浏览器关闭不会停止记录。

## 快速验证

从仓库根目录执行。当前工作区使用 Go 1.27，WebSocket 依赖为 gorilla/websocket v1.5.3。首次构建需要本地模块缓存或可用的 Go 代理。离线归档使用 Python 3.11+、标准库和支持 JSON 的 SQLite。

仅查看网络接口、路由、快照变化时运行 `go run ./network-agent`。默认监听 http://127.0.0.1:17890/network.html 。不传 `-record` 不创建试验文件，不允许主动 TCP 探测。

下面的命令在临时目录完成一次 10 秒模拟记录、封存、归档和导入。每次运行使用新目录，保留 `$work` 以便复核。

```sh
work=$(mktemp -d)
sed "s|/tmp/liveassistant-demo|$work/obs|" network-agent/config/mock.json > "$work/agent.json"
go build -o "$work/agent" ./network-agent
"$work/agent" -record "$work/agent.json" -headless -duration 10s
python3 -B research/prepare.py "$work/archive" "$work/obs/MOCK/S001/T101/demo01"
python3 -B research/evidence.py "$work/mock.db" --import-dir research/fixture
python3 -B research/evidence.py "$work/mock.db" --import-dir "$work/archive"
python3 -B research/evidence.py "$work/mock.db"
```

保留证据服务，在另一个终端从仓库根目录运行下列命令。采集页每两秒刷新。浏览器访问 http://127.0.0.1:17890/evidence.html ，选择模拟试验 T001 或 T101。T001 在 30 至 40 秒窗口内包含 A2 的有效否定值和 P2 的缺测。T101 为设备与网络模拟状态，其中 A3 刻意未核实。两轮均无真实媒体。

```sh
preview=$(mktemp -d)
sed "s|/tmp/liveassistant-demo|$preview|" network-agent/config/mock.json > "$preview/config.json"
go run ./network-agent -record "$preview/config.json"
```

按 Ctrl+C 分别结束两个进程。Go 收到中断或 SIGTERM 会停止采样并封存尾段，正常到期也会退出。已存在的试验实例目录拒绝覆盖。要再次记录，请使用新编号或新输出根。没有现场权限时只运行 MOCK。

## 现场记录

将 [live.example.json](config/live.example.json) 复制到仓库外受限目录。模板的授权已过期、时钟误差留空，且所有来源均待核验。使用前按实测结果配置。

- `session_id`、`trial_id` 采用中性 S/T 加数字编号。每轮试验号在索引内唯一。每台机器使用不同的 `collector_id`。同一轮的 `graph_rev`、`stream_session_id` 与 `trial_start_utc` 必须一致。多机需明确设置共同的 RFC3339 起点，未到起点时等待。单机可省略起点。不要用文件复制时间对齐。
- `clock_source`、`clock_error_ms` 填入实际时钟来源和误差上界，`authorized_until` 填入授权截止时间。到期后停止任务。主机间时间映射、内容比对由后续模块核实。
- `output_dir` 指向独立本地 SSD 的绝对目录。原始记录、凭据、标签与操作日志均放在代码库和网页目录之外。真值目录只授予独立评测人员访问权。只使用受信任的配置、快照目录和证据服务。协议字段只写中性编号，禁止故障标签和密钥。
- `sources` 配置来源编号、点位、适配器、实际边界和采样周期。只有现场核实后才设 `verified: true`。未核验的来源保留未知记录，不读取设备。可按 [mock.json](config/mock.json) 的 `edges` 结构登记音频、视频、管理网和发送网络的独立连接。
- 运行 `go run ./network-agent -record /absolute/path/to/agent.json`。独立网关加 `-headless` 关闭 HTTP。可用 `-duration 5m` 限定进程总时长，包含等待试验起点的时间。正式实验先分别验证每路，再进行至少 5 分钟正常预采集和多路负载测试。

| adapter | 采集方式与限制 |
|---|---|
| network | 在真实发送主机上填写 `interface` 和目标 IP `target_ip`。核对内核选出的源地址与接口。路由不匹配时 N1 为未知，停止跨段差分。路由查询不能单独证明应用连接确实经该口。接口计数覆盖整张网卡。 |
| gateway | 在核验过的出口主机读取指定接口，Linux 读取 /proc/net/dev 及 tc 的根队列统计。需要 iproute2 才能提供队列指标。硬件网关也可通过 snapshot 导入 N1。 |
| ping | 仅为明确授权的 IPv4 目标单独添加该来源，配置接口及目标 IP，使用系统 ping。每周期一次，统计最近最多 30 次确认已发送的探测。波动为相邻成功 RTT 差的绝对值均值。权限或命令失败不计作丢包。 |
| obs | 只在实际 OBS 编码器上启用 D1。WebSocket v5 只发送 Identify 和 GetStreamStatus。使用环回 ws 或有可信证书的 wss，显式指定 IP 与端口。密码通过 password_env 指定的环境变量读取。掉帧、重连、发送字节等按返回字段记录。 |
| dm3s、atem、encoder、snapshot | 读取现场人员或厂商工具转换后的带时间快照。没有内置 DM3S、ATEM 私有协议客户端。不支持的指标保留缺测。 |
| mock | 仅供 MOCK，禁止混用真实适配器。 |
| 自动主机状态 | LIVE 每 5 秒读取 CPU、内存、磁盘、Swap 等可用指标。HOST 保留在原始记录及质量清单中，不进入 v1.0 节目观测点。 |

设备快照每个来源一个 JSON 文件，生产方写临时文件后原子替换，保留真实观测时刻。以下仅说明格式，必须使用本轮实际时间和已确认单位。

```json
{"source_id":"mix_in","observed_at":"2026-01-01T00:00:35Z","values":{"channel_on":false,"level":-18.6}}
```

`metrics` 只登记可读的布尔或数值字段及单位。使用 `boolean`、`dBFS`、`bps` 等符合现有导入器的单位。快照超过三个周期后标为过期。同一时标的重复轮询在归档时合并。A2 总线和实际输出须分别登记，D1 不能替代 P2，RTT 不能代表媒体延时。

## 文件与恢复

每个任务写入 `output_dir/MODE/session_id/trial_id/collector_id/`。所有来源按 source_id 区分，共用 samples 分段，默认 60 秒一段。heartbeat 每 5 秒更新。原始记录保存 UTC、本机单调时间、相对秒、耗时、原始数值和缺失标志。计数重置、切口、超时后不跨缺口计算速率。单源错误触发退避，最长 8 个采样周期。质量清单含最后有效时刻、失败计数、漏采估计、队列峰值及授权到期状态。

分段写入 .partial，关闭同步后改名。正常结束生成 quality.json，最后写 checksums.json。写入失败、断电或强杀后保留原目录和完整分段，禁止伪造封存清单。检查最后有效时间，登记缺口后另开记录。当前导入拒绝不完整的包，不会自动修复原件。

多台机器各自在本地封存，转存后给 `research/prepare.py OUTPUT BUNDLE1 BUNDLE2 ...` 一次传入所有 Agent A 实例。输出目录必须尚不存在。程序核对摘要、场次、路径版本、来源和时间起点，生成原件副本、context、quality、checksums、manifest 和 evidence.jsonl。证据编号可追溯到具体文件行。MOCK 原样导入，LIVE 封存后以 REPLAY 导入。两种来源使用独立数据库。重复导入相同试验与摘要返回 unchanged，冲突拒绝。

`prepare.py` 可单独归并 Agent A。联合媒体分析使用 `assemble.py` 汇齐同轮 A/B 来源后一次性建索引。已有同号试验不接受后续追加。采集质量、时钟与取点仍需独立复核。

## 本机 HTTP 接口

浏览器只连接 Go。先 GET /api/v1/session，之后请求带 X-LiveAssistant-Token。WebSocket /api/v1/events 使用同一令牌。请勿记录包含令牌的 URL。仅限受信任的单机用户环境。

| 方法和路径（前缀 /api/v1） | 用途 |
|---|---|
| GET /network/interfaces、/network/snapshot、/network/route?target=IP | 本机接口、快照和候选出口 |
| PUT /network/selection | 保存 interface_ids，空列表表示全部。仅改变应用内监测范围，不修改系统网络 |
| POST /network/connectivity | 指定 interface_id、address、可选 timeout_ms。仅限 LIVE 配置 allowed_tcp 内的 IP:端口，每秒最多一次 |
| GET /agents、/agents/{id}、/agents/{id}/capabilities | 本实例、心跳与声明指标。现场有效性以实际采样为准 |
| GET /devices、/devices/{source_id}、/topology | 来源状态、路径版本和显式登记的连接 |
| GET /network/metrics、/network/bindings、/encoder/status、/resources | 分组查看 N1、D1 和主机最新状态 |
| GET /trials、/trials/{id}、/trials/{id}/evidence | 只读转发至 127.0.0.1:17891。3 秒超时，响应不超过 2 MiB，保留 Python 原始 JSON 结构 |

网络选择默认保存在 ~/Library/Application Support/LiveAssistant/network-selection.json。可用 -settings 指定其他路径。常规快照默认每 5 秒更新，-poll-interval 只影响页面后台快照。试验采集独立使用 interval_s，默认 1 秒。

## 回归检查

```sh
go test -race ./network-agent/...
go vet ./network-agent/...
(cd research && python3 -B -m unittest)
GOOS=linux GOARCH=amd64 go build ./network-agent/...
GOOS=darwin GOARCH=amd64 go build ./network-agent/...
```

集成测试会在本机开临时回环端口，读取回环网卡和资源计数，使用模拟 OBS 服务。执行 `go test -race -tags integration ./network-agent/collector`。这些检查不验证厂商设备、实际直播路径或多路媒体容量。
