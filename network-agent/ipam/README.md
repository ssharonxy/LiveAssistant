# 设备子网规划

在仓库根目录执行 `go run ./network-agent`，用浏览器打开 [设备管理 → 子网规划](http://127.0.0.1:17890/devices.html#ipam)。不需要启动试验、Python 服务或大模型。按 Ctrl+C 结束服务。单独双击 HTML 或使用旧版 Agent 无法使用新接口。

## 先体验一次

空台账点击「体验演播室示例」，在设备管理网的备用终端上试填 `10.83.6.8`，点击「加入本页草案」查看冲突。点「推荐候选」会得到 `10.83.6.28`，加入后未分配数从 27 变为 26。点「预览子网分组」查看结果。「重新载入」退出示例。示例模式禁用保存。

如需在独立目录练习保存、导出和恢复，可从仓库根目录另开一个实例，在 [17892 端口](http://127.0.0.1:17892/devices.html#ipam) 操作。

```sh
work=$(mktemp -d)
go run ./network-agent -addr 127.0.0.1:17892 -settings "$work/network-selection.json"
```

在独立实例中点击「导入清单」，先导入 [example.json](example.json)，再导入 [example.csv](example.csv)。每次检查差异后加入本页草案。管理网点「批量分配待定 IP」，控制台应取得 `10.83.6.9`。保存并确认后，拓扑中主编码器分属管理、发送两个子网，话筒单列在无 IP 设备组。示例地址未在现场核实。

## 正式规划

1. 已有网络点「新建子网」，填写场地、地址域、唯一子网编号、用途与 CIDR。可从已选本机网卡复制前缀，网关按现场情况填写。预留和动态池均含首尾地址，多个区间用逗号分隔。
2. 新网络点「自动划分」，填获准使用的私有父块及各用途需求。用 `10.83.6.0/24` 和默认需求可得到 `10.83.6.0/26`、`10.83.6.64/27` 和 `10.83.6.96/28`。系统按需选择最小网段，先放大块，保留已有网段。增长量只影响容量，动态池排在末端，可再编辑。
3. 点「登记接口」。同一设备的不同端口复用设备编号。一个接口可手工关联多个采集源。静态地址留空可稍后分配，DHCP 接口只登记归属，网关接口使用子网网关。无 IP 设备也可单独登记。
4. 选中接口，点地址格或「推荐候选」，再点「加入本页草案」。批量分配仅处理所选子网的待定静态接口，按设备编号和接口编号排序。要改动已锁定地址，先解除锁定并单独保存一次草案。
5. 「保存草案」后其他页面可重新载入查看。解决全部阻塞问题后点「确认版本」，检查差异，填写操作员和变更说明。只有确认版本可导出，历史版本可以恢复为新草案。多标签页同时修改时，旧版本写入会被拒绝，可查看差异后决定是否载入新版。
6. 在 [网络拓扑 → 按子网查看](http://127.0.0.1:17890/topology.html#ipam) 点击接口可回到对应的规划页。这里仅显示逻辑归属。现场核实后在接口编辑框填写实测 IP，使用「刷新对照」查看本机网卡、重复前缀和所选目标的路由出口。收到网络变化或事件连接断开时快照标记过期。

### 地址规则

规划限 RFC 1918 私有 IPv4 局域网，最长 /30。场地和地址域共同确定地址空间，同域禁止子网交叠和重复分配。只有已核实隔离的网络才可另建地址域，VLAN 标签单独不构成隔离依据。编号以字母或数字开头，可包含中文、点、短横线和下划线，最长 64 字符。子网编号在台账内唯一。

主机容量扣除网络、广播地址。未分配数再扣除静态分配、网关、预留段、动态池。可推荐数还会排除同域已登记的现场地址。手工实测记录和本机网卡快照分开展示。本机地址不会自动写成资产。使用候选前请核查现场静态地址和 DHCP 租约。规划功能不会扫描网段、修改设备、操作系统网络配置或实验记录。

### 保存和导入

默认文件为 `~/Library/Application Support/LiveAssistant/ipam-plan.json`，与 `-settings` 指向的网卡选择文件同目录。更换设置文件名但使用同一目录仍会共享台账。单机存储，采用文件锁、修订号和原子替换。草案及确认都递增修订号，历史只包含确认版本。单个规划上限 4 MiB、512 个子网和 10,000 个接口，台账含历史上限 64 MiB。备份完整历史时请保留该文件，勿放入网页目录。

CSV 使用 UTF-8，固定表头如下。

```csv
device_id,device_name,port_id,scope_id,subnet_id,mode,ip,locked
ENC01,主编码器,MGMT,main,mgmt,static,10.83.6.8,false
```

CSV 按 `device_id + port_id` 合并至已有子网，保留原实测记录与采集源关联。模式可用 `static`、`dhcp`、`gateway`、`none`。JSON 使用 `schema_version: 1`，导入会替换本页整份规划。JSON 导出只含选中确认版本的规划数据。导入先预览，不会直接写文件。请勿在来源或名称中填入凭据。

## 本机 API

沿用同源会话和 `X-LiveAssistant-Token`。以下路径相对 `/api/v1/ipam/`。从 `GET plan` 读取 `revision`、`draft`、`current` 和 `report`。传入 `base_revision` 可检查编辑期间的并发更新。对空台账调用 `POST preview` 的示例请求如下。

```json
{"base_revision":0,"action":"split","division":{"site_id":"demo","scope_id":"main","parent":"10.83.6.0/24","needs":[{"id":"mgmt","name":"管理网","static":20,"dynamic":8,"reserved":6,"growth":4,"gateway":true}]}}
```

- `POST preview` 支持 `validate`、`split`、`allocate`。省略 `plan` 则使用已保存草案或当前确认版本。返回规划、容量和问题，页面按记录计算变更。待分配静态地址可加入草案，确认时必须全部补齐。
- `POST import-preview` 接收 `plan` 或 `plan` 与 CSV 文本 `csv`。不接受服务器路径。
- `PUT draft` 传入 `base_revision` 和 `plan`。`POST confirm` 仅确认已保存的草案，传入 `base_revision`、`author` 和 `reason`。并发冲突返回 409，确认校验失败返回 422。
- `GET history?cursor=0&limit=25` 获取摘要，`GET history?revision=2` 查看具体版本，`GET export?revision=2&format=csv` 或 `format=json` 下载。
- `POST tools` 供受信任的宿主调用，例如 `{"action":"suggest_ip_address","subnet_id":"mgmt"}`。其余只读动作有 `get_network_interfaces`、`get_device_inventory`、`get_subnet_plan`、`validate_subnet_plan`、`check_ip_conflicts`、`compare_network_plan`、`calculate_subnets`、`preview_network_plan`。当前未接入模型。规划工具只提供查询和计算，宿主应限制调用范围，避免向模型传递通用会话令牌。

从仓库根目录运行 `go test -race ./network-agent/...` 与 `go vet ./network-agent/...`。运行 `go test ./network-agent/ipam -bench=Validate1000 -benchmem` 可单独测量 100 网段、1,000 接口的核心校验。
