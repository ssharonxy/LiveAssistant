# 设备子网规划

在仓库根目录执行 `go run ./network-agent`，用浏览器打开 [设备管理 → 子网规划](http://127.0.0.1:17890/devices.html#ipam)。不需要启动试验、Python 服务或大模型。按 Ctrl+C 结束服务。单独双击 HTML 或使用旧版 Agent 无法使用新接口。

## 按场次一键规划

每次打开或刷新默认进入新手版。活动编号决定台账归属，同一台设备的多个网口共用设备编号。

1. 在活动总览或规划页创建场次。已有清单时按设备编号和网口编号带入。在设备清单中勾选网口后，从「IP 规划」或「一键规划 IP」进入都会沿用选择。空场默认提供工作室模板，包括助手主机、两台管理电脑、视频切换台、调音台、三台摄像机、主备编码器和两台返看终端。展开模板可调整名称、用途、数量、接口和地址方式。「添加设备组」可扩充模板。尚未掌握现场网络时可先看只读示例。
2. 核对获准使用的私有 IPv4 网段、网关和静态授权区间。按现场填写 DHCP 池，或勾选「已确认无 DHCP 池」。可从本机网卡带入，单个 IP 不能推断前缀。使用 `192.168.10.0/24` 时可点「填入 /24 工作室区间」，将 .2 至 .79 设为静态授权区，将 .80 至 .99 和 .200 至 .254 预留，.100 至 .199 划为动态地址。网关需按现场填写。静态授权区间之外的地址不会分配。填写多个区间时用逗号分隔，网关、动态池和预留的排除规则优先。启用备用地址须获授权，同时解除对应预留并扩展静态区间。
3. 按用途核对设备台数、静态口、保留和待分配数量，展开本次范围勾选网口。已有实测地址、尚无规划值的静态口可在核实归属后勾选沿用，仍须校验范围及占用。已有地址和锁定口保持原值，DHCP 口不占静态地址。清空选择后不能生成。单个 /24 优先按网络基础、管理、制作、摄像机、编码、返看用途分配，分别从 .2、.10、.20、.30、.40、.50 开始。通用补位从 .60 开始，工作室预设上限为 .79。其他前缀按实际授权区间选址。容量不足时整批不采用。多子网和 VLAN 请使用专家版。
4. 点击「一键规划 IP」，按网口检查预览，可复制配置或展开「地址空间与计算过程」。新增静态口点「换一个」前进到下一个允许的地址，耗尽后按钮禁用。「专家版调整」先将预览加入本页草案。顶部切换只改变视图。以 .1 为网关且没有其他占用时，上述 /24 模板分配 12 个后剩余 66 个静态地址。点击「保存草案」，核对差异。保存不会向设备写入，也不会提前把模板同步到正式清单。
5. 点击「确认并同步」，复核新增设备、网口和地址差异，填写操作员和说明。确认会重新校验本机已选网卡及整份本场清单的占用，包括未参与规划的网口。确认后可导出设备配置表，包含活动、版本、网口、地址方式、掩码、网关和核对信息。最新版本导出采用当前实测记录，查看历史版本保留当时快照。恢复历史只能新建草案。
6. 现场人员配置后，从设备清单核实实际 IP、掩码、网关和地址域。可在清单点击「开播前检查」，勾选网口时只检查所选范围。实测信息不随规划恢复而回滚。切换活动可取消、放弃或先保存。遇到修订冲突时请先比对新版，避免丢失输入。

专家版「多子网向导」保留原来的三组 20、6、4 固定网口需求。空白 /24 在默认参数下划分为 /26、/27 和 /28，剩余 144 个地址。

## 专家版示例

空台账点击「体验演播室示例」，在设备管理网的备用终端上试填 `10.83.6.8`，点击「加入本页草案」查看冲突。点「推荐候选」会得到 `10.83.6.28`，加入后未分配数从 27 变为 26。点「预览子网分组」查看结果。「重新载入」退出示例。示例模式禁用保存。

如需在独立目录练习保存、导出和恢复，可从仓库根目录另开一个实例，在 [17892 端口](http://127.0.0.1:17892/devices.html#ipam) 操作。

```sh
work=$(mktemp -d)
go run ./network-agent -addr 127.0.0.1:17892 -settings "$work/network-selection.json"
```

在独立实例中新建活动，切换专家版，点击「导入清单」，先导入 [example.json](example.json)，再导入 [example.csv](example.csv)。每次检查差异后加入本页草案。管理网点「批量分配待定 IP」，控制台应取得 `10.83.6.9`。保存并确认后，拓扑中主编码器分属管理、发送两个子网，话筒单列在无 IP 设备组。示例地址未在现场核实。

## 专家版操作

1. 已有网络点「新建子网」，填写场地、地址域、唯一子网编号、用途与 CIDR。可从已选本机网卡复制前缀，网关按现场情况填写。预留和动态池均含首尾地址，多个区间用逗号分隔。
2. 新网络点「自动划分」，填获准使用的私有父块及各用途需求。用 `10.83.6.0/24` 和默认需求可得到 `10.83.6.0/26`、`10.83.6.64/27` 和 `10.83.6.96/28`。系统按需选择最小网段，先放大块，保留已有网段。增长量只影响容量，动态池排在末端，可再编辑。
3. 点「登记接口」。同一设备的不同端口复用设备编号。一个接口可手工关联多个采集源。静态地址留空可稍后分配，DHCP 接口只登记归属，网关接口使用子网网关。无 IP 设备也可单独登记。
4. 选中接口，点地址格或「推荐候选」，再点「加入本页草案」。「补齐指定网口」默认不勾选，只处理选中的待定静态口。「批量分配待定 IP」处理所选子网的全部待定静态接口，按设备编号和接口编号排序。要改动已锁定地址，先解除锁定并单独保存一次草案。
5. 「保存草案」后其他页面可重新载入查看。解决全部阻塞问题后点「确认并同步」，检查差异，填写操作员和变更说明。只有确认版本可导出，历史版本可以恢复为新草案。多标签页同时修改时，旧版本写入会被拒绝，可查看差异后决定是否载入新版。
6. 在 [网络拓扑 → 按子网查看](http://127.0.0.1:17890/topology.html#ipam) 点击接口可回到对应的规划页。这里仅显示逻辑归属。现场核实后在设备清单填写实测 IP，使用「刷新对照」查看本机网卡、重复前缀和所选目标的路由出口。收到网络变化或事件连接断开时快照标记过期。

### 地址规则

规划限 RFC 1918 私有 IPv4 局域网，最长 /30。场地和地址域共同确定地址空间，同域禁止子网交叠和重复分配。只有已核实隔离的网络才可另建地址域，VLAN 标签单独不构成隔离依据。编号以字母或数字开头，可包含中文、点、短横线和下划线，最长 64 字符。子网编号在台账内唯一。

主机容量扣除网络、广播地址。未分配数再扣除静态分配、网关、预留段、动态池。可推荐数还会排除同域已登记的现场地址。手工实测记录和本机网卡快照分开展示。本机地址不会自动写成资产。使用候选前请核查现场静态地址和 DHCP 租约。规划功能不会扫描网段、修改设备、操作系统网络配置或实验记录。

### 保存和导入

默认目录是 `~/Library/Application Support/LiveAssistant/`，也可以通过 `-settings` 指向的网卡选择文件所在目录指定。系统总览、设备管理和网络拓扑共用 `activities.json`，每一场的规划独立存放在 `ipam-<活动编号>.json`。活动名不参与组成存储路径。

已有场次文件在首次改写前保留同目录 `.bak` 副本。旧版严格解析器无法读取扩展字段，降级时先留存新数据，再恢复对应的旧格式文件。升级后，旧的 `ipam-plan.json` 保持原样。在空白场次点「未关联历史规划」查看内容，核对后手动关联一次。首次写入前从原文件读取历史，首次保存后使用独立的场次文件。请整体备份活动名单、新旧规划文件，尤其不要在关联后移走旧文件。

更换设置文件名但使用同一目录仍会共享台账。单机存储，采用文件锁、修订号和原子替换。草案及确认都递增修订号，历史只包含确认版本。单个规划上限 4 MiB、512 个子网和 10,000 个接口，台账含历史上限 64 MiB。备份勿放入网页目录。

CSV 使用 UTF-8，固定表头如下。

```csv
device_id,device_name,port_id,scope_id,subnet_id,mode,ip,locked
ENC01,主编码器,MGMT,main,mgmt,static,10.83.6.8,false
```

CSV 按 `device_id + port_id` 合并至已有子网，保留原实测记录与采集源关联。模式可用 `static`、`dhcp`、`gateway`、`none`。JSON 使用 `schema_version: 1`，导入会替换本页整份规划。JSON 导出只含选中确认版本的规划数据。导入先预览，不会直接写文件。请勿在来源或名称中填入凭据。

## 本机 API

沿用同源会话和 `X-LiveAssistant-Token`。活动名单使用 `GET /api/v1/activities`，新建用 POST 提交 `{"name":"发布会（上午场）"}`，改名用 PUT 提交 `id` 和 `name`。关联旧台账用 PUT 提交 `id` 和 `"associate_legacy":true`。

以下路径相对 `/api/v1/ipam/`，均需附上查询参数 `activity_id=<活动编号>`，已有查询参数时用 `&` 连接。未选择活动时只支持独立的只读示例、工具计算和 `GET plan?legacy=1` 查看旧台账。从 `GET plan` 读取 `revision`、`draft`、`current` 和 `report`。传入 `base_revision` 可检查编辑期间的并发更新。对空台账调用 `POST preview` 的示例请求如下。

```json
{"base_revision":0,"action":"split","division":{"site_id":"demo","scope_id":"main","parent":"10.83.6.0/24","needs":[{"id":"mgmt","name":"管理网","static":20,"dynamic":8,"reserved":6,"growth":4,"gateway":true}]}}
```

- `GET / PUT inventory` 读写本场清单。写入时提供 `base_revision` 和完整 `devices`，设备字段为 `device_id`、`name`、`use` 和 `ports`，接口字段为 `port_id`、`mode`，有实测值时还需 `observed_ip`、`observed_at` 和 `source`。可选字段为 `observed_mask`、`observed_gateway` 和 `observed_domain`（场地编号与地址域用冒号连接）。仍被规划、采集或连接引用的接口禁止删除。
- `POST preview` 的 `plan_devices` 动作传入完整 `plan`、`devices`、`base_revision`、`subnet_id` 和非空 `port_keys`。子网的 `static_ranges` 为非空授权列表，例如 `[{"first":"192.168.10.2","last":"192.168.10.79"}]`。返回 `applicable`、`plan` 和 `report`，`report.next_ip` 按网口键提供可用的下一地址。`PUT draft` 一并提交设备快照及 `studio`（`batch`、`rows`、`selected`、`no_dhcp`），`GET export?format=config` 下载确认版现场配置表。
- `GET / PUT links` 管理节目、来源和接线，按 `action` 支持 `program`、`add`、`confirm`、`end`、`bind`、`unbind`。现场接口 `/api/v1/field/summary` 与 `/api/v1/field/issues` 按活动和节目查询。`POST /api/v1/field/checks` 需要 `base_revision`、确认版本 `version`（无确认版传 0）和可选 `port_keys`。`POST /api/v1/field/reviews` 同时要求 `check_id`、`issue_id`、`author` 和 `note`。

- `POST preview` 支持 `validate`、`split`、`allocate`。省略 `plan` 则使用已保存草案或当前确认版本。返回规划、容量和问题，页面按记录计算变更。待分配静态地址可加入草案，确认时必须全部补齐。
- `POST preview` 的 `guided` 动作接收 `plan`、`base_revision`、`division` 和可选的 `added_ports`，只划分新增用途，复查既有用途的容量。按指定网口分配用 `allocate_selected`，提供完整 `plan`、`base_revision`、`subnet_id` 和非空的 `port_keys`，例如 `["ENC01:MGMT"]`。未勾选的网口仍参与占用校验。请检查 `applicable`，业务校验未通过时不可采用候选。
- `POST import-preview` 接收 `plan` 或 `plan` 与 CSV 文本 `csv`。不接受服务器路径。
- `PUT draft` 传入 `base_revision` 和 `plan`。多子网向导的快照通过 `form` 同步提交，结构同 `division`。`POST confirm` 仅确认已保存的草案，传入 `base_revision`、`author` 和 `reason`。并发冲突返回 409，确认校验失败返回 422。
- `GET history?cursor=0&limit=25` 获取摘要，`GET history?revision=2` 查看具体版本，`GET export?revision=2&format=csv` 或 `format=json` 下载。
- `POST tools` 供受信任的宿主调用，例如 `{"action":"suggest_ip_address","subnet_id":"mgmt"}`。其余只读动作有 `get_network_interfaces`、`get_device_inventory`、`get_subnet_plan`、`validate_subnet_plan`、`check_ip_conflicts`、`compare_network_plan`、`calculate_subnets`、`preview_network_plan`。当前未接入模型。规划工具只提供查询和计算，宿主应限制调用范围，避免向模型传递通用会话令牌。

从仓库根目录运行 `go test -race ./network-agent/...` 与 `go vet ./network-agent/...`。运行 `go test ./network-agent/ipam -bench=Validate1000 -benchmem` 可单独测量 100 网段、1,000 接口的核心校验。

## 前端验证与参考来源

在仓库根目录执行 `node --test frontend/test/ipam.test.cjs`。另有可选的端到端测试 `node --test frontend/test/ipam.browser.cjs frontend/test/workspace.browser.cjs`。该测试需要本地可用的 Playwright、Chrome 和 Go，自动使用临时数据与本机随机端口。运行应用无需安装 Playwright。

[Visual Subnet Calculator](https://github.com/ckabalan/visualsubnetcalc/blob/7b26b90a3edc3d382878e3f1644a43d3baf2b718/dist/js/main.js) 的 IPv4 与整数转换、网络边界、地址数量和二等分函数用于输入提示和剩余空间展示。MIT 许可和原版权声明保留在 [ipv4.js](../../frontend/src/ipv4.js)。参考 IPMaze 的容量概览、CIDR.xyz 的范围展示和 NIPAP 的空闲区间思路。两版共用本项目 Go 的 `Split`、`Allocate`、`Validate` 与锁定检查，前端展示计算不替代后端校验。
