# Go 模块与多节点部署

配套《技术概要设计文档》v2.2 第 13.8–13.10 节。开发基线为 `feat_subnet_planning` 的 `dd30824`。管理端和采集端使用同一份 Go 源码。默认仍可独立运行，启用跨主机上报需要显式配置两端。

## 1. 业务对象与依赖

![Go 后端业务模块](figures/15-go-modules.svg)

下表中的路径相对于 `network-agent/`。模块通过 Go 结构体封装状态，接口由使用方定义，入口负责组装各实现。模块化单体避免把一次本地规划、保存和确认变成多次网络调用。

| 业务 | 对象及职责 | 外部依赖和约束 |
|---|---|---|
| 地址规划 | `internal/planning.Service` 编排预览、草案与确认，`ipam.State.propose` 校验候选版本 | `Ledger` 由 `ipam.Store` 实现。保存和确认在写锁内检查修订号。兼容旧 Go 调用的 `SavePlan` 仍保留 |
| 监测范围 | `internal/monitor.Scope` 管理网卡集合、选择代次与最近快照 | 通过函数注入持久化。写入失败保留原选择，切换后拒绝旧代次快照 |
| 现场判定 | `internal/field.Evaluate` 按节目、确认版和绑定判断，`Summary.Check` 生成检查记录 | 使用显式时间与采集状态。版本、来源、有效期及节目范围不得混用 |
| 诊断 | `internal/diagnosis.Service` 校验方法与预算、调度运行、复核缓存 | `Evidence` 读取本机 Python 证据，`Journal` 追加复核。每实例最多两项并发、128 条缓存，30 分钟后失效。关闭时取消上下文并等待任务 |
| 设备读取 | `collector.Adapter` 统一采样。`readProfile` 分别实现摄像机、HyperDeck、Dxx 固定路径查询 | 共享超时和响应校验。新增型号需要验证协议和只读路径，禁止把浏览器参数拼入设备 URL |
| 节点汇聚 | `internal/fleet.Registry` 校验任务与来源并保留最新状态 | `internal/reporting` 处理双向 TLS、JSON、超时及上报。`api.StatusReader` 提供本机查询入口 |
| 既有模块 | `network` 处理本机网络，`storage` 保存设置，`media` 采录媒体，`ipam` 管理活动、地址与绑定 | `api` 保留 HTTP 路由、会话、任务启停、媒体与日志适配。`main.go` 启动和关闭进程 |

`architecture_test.go` 检查五个业务包的直接导入，避免重新依赖管理 API、上报实现、HTTP 或文件操作。现有 `collector`、`network` 和 `ipam` 仍同时包含共享类型与部分底层实现。后续若需替换整个采集器，再考虑提取最小数据契约。

**确认规划只更新台账。** 预览不写文件，确认只能采用已保存的草案。确认没有设备驱动或下发端口。现场地址仍需人工核对和登记。设备写入的协议、读回、恢复路径及变更审批均未纳入本次实现。

## 2. 部署和授权

![节点上报和管理访问](figures/16-field-hub.svg)

在仓库根目录构建，以下命令均使用新二进制。旧的 `network-agent/dist/LiveAssistantAgent` 不参与交付。下列地址为示例，截止时间故意设置为过去，部署前请替换为实测地址与实际授权时间。

```sh
bin=$(mktemp -d)
go build -o "$bin/agent" ./network-agent
# 默认本机管理界面
"$bin/agent" -static frontend/src
```

管理页面默认位于 `http://127.0.0.1:17890/`。诊断查询仍访问 `127.0.0.1:17891` 的 Python 服务。仅汇集现场状态时无需启动 Python。启用中心模式时先退出占用同一管理端口的单机实例。

### 中心

在网页静态目录和 Git 仓库之外放置现场配置、证书和密钥。所有配置及证书路径使用绝对路径，私钥只允许属主访问。建议使用独立签发机构和节点专属密钥。服务端证书的 IP SAN 必须包含节点实际访问的 IPv4 地址。每个客户端证书仅设置一个 DNS SAN，与下方唯一的 `dns_name` 完全相同。为每个节点分配独立的 `collector_id`。

`/private/live/hub.json` 示例

```json
{
  "listen": "192.168.50.10:17892",
  "ca": "/private/live/ca.pem",
  "cert": "/private/live/hub.pem",
  "key": "/private/live/hub.key",
  "grants": [
    {"dns_name":"left.field","collector_id":"left","session_id":"S001","trial_id":"T017","graph_rev":"g1","sources":["mic"],"authorized_until":"2000-01-01T00:00:00Z"},
    {"dns_name":"right.field","collector_id":"right","session_id":"S001","trial_id":"T017","graph_rev":"g1","sources":["mic"],"authorized_until":"2000-01-01T00:00:00Z"}
  ]
}
```

```sh
"$bin/agent" -static frontend/src -hub-config /private/live/hub.json
```

上报端口只允许明确的私网或环回 IPv4 地址，不接受通配地址。现场网络只向授权采集主机开放该端口。独立监听器只处理 `POST /v1/field/status`。管理 API、静态页面、证据代理和任务控制均不在该端口提供。

### 节点

在每台主机上单独构建或部署同版本二进制。下例为左节点的 `/private/live/report.json`。右节点替换为自己的证书和私钥，中心地址不变。

```json
{
  "hub": "192.168.50.10:17892",
  "ca": "/private/live/ca.pem",
  "cert": "/private/live/left.pem",
  "key": "/private/live/left.key"
}
```

按 [8306 设备只读接入](8306设备只读接入.md) 准备节点本地 `/private/live/record.json`。要求 `mode=LIVE`、`purpose=field`。会话、试验、采集器、拓扑版本与中心授权一致。将中心样例的 `mic` 替换为该节点全部实际来源 ID，自动附加的 host 不在其中。每次试采使用新的归档位置或新任务标识，中心授权同步更新。先实测主机时差，再核对每个来源的 `verified`。

```sh
"$bin/agent" -headless -record /private/live/record.json \
  -report-config /private/live/report.json
```

## 3. 状态契约及失败处理

- 节点在 running 或 degraded 时每秒尝试一次上报，单次请求超时 3 秒，不跟随重定向，不补发积压历史。连续失败最多每 30 秒记录一次告警，本地采集独立继续。
- 节点使用 TLS 1.3 双向认证。每个中心最多配置 128 个授权条目，每个条目最多 64 个来源。单次请求上限 256 KiB。证书、中心授权、节点授权中最早的截止时间生效。
- 传输会话和节点标识、心跳、来源位置与类型、核实标志、采样周期、时间、有效性、出口与缺测标志。指标仅含 `audio_ok`、`video_ok`、`interface_up`、`outputActive`、`outputReconnecting` 和 `frame`。设备详情、网络统计全集、原始媒体、设备 URL、令牌及拓扑边均不随此接口传输。
- 成功返回 204。字段或请求体异常返回 400，身份或任务不符返回 403，过期、倒退或重复时间戳返回 409。证书链无效时握手失败。未来的发送时间和观测时间将被拒绝，先检查两端时钟。重复检测仅覆盖本次中心进程生命周期。
- 管理端使用原会话令牌查询 `GET /api/v1/agents`、`GET /api/v1/agents/left`。重名设备使用 `GET /api/v1/devices/mic?collector_id=left`，不指定且存在歧义时返回 409。本地同名采集器优先。绑定节目后才参与对应检查。
- 读数超过三个采样周期即失效。心跳达到 15 秒或授权到期时，节点从有效列表移除。再次收到有效上报后自动恢复。中心只保存内存快照，重启后等待新上报。此链路没有远程任务启停、配置推送或 IP 写入能力。

## 4. 验收及回退

从仓库根目录运行。三进程测试依赖 Python 3、OpenSSL 和可用的回环端口。脚本只使用临时密钥、合成快照和隔离目录，结束后回收进程及文件。

```sh
go test -race -count=1 ./network-agent/...
go vet ./network-agent/...
go build -o "$bin/agent" ./network-agent
go build -o "$bin/media" ./network-agent/cmd/media-agent
python3 network-agent/test/field_loopback.py "$bin/agent"
node --test frontend/test/*.test.cjs
(cd research && TEST_MEDIA_AGENT="$bin/media" python3 -B -m unittest)
```

本轮通过 Go 全包竞态检测、静态检查、两个程序构建、前端 12 项和 Python 40 项测试。回环联调验证两台节点的同名来源返回相反读数，停止右节点并等待 16 秒后只剩左节点。证书不匹配、来源越权、错误任务、过期和重复上报另有自动化测试。真实 PyRCA 模型本轮未复跑。此前数据见 [第一阶段验收](第一阶段验收.md)。

现场验收需另行检查跨主机时钟、证书、断开与重连、浏览器页面以及 8306 实机和厂商 SDK。若需回退，节点去掉 `-report-config`，中心去掉 `-hub-config`，按原模式重新启动并保留已有台账和归档。不要复用已封存的采集任务目录。
