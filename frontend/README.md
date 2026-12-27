# LiveAssistant 现场工作区

在仓库根目录执行 `go run ./network-agent`，从 [活动总览](http://127.0.0.1:17890/index.html) 进入。前端使用同源接口，直接双击 HTML 无法建立会话。

## 准备一场直播

1. 选择或新建活动。同名场次可用日期和编号区分。活动沿用当前标签页选择，跨页链接携带活动编号。改名保留编号。
2. 在「设备管理」添加、批量录入或导入设备。空场可用 12 台工作室模板，也可直接在 IP 规划中编辑模板。每台设备可有多个接口。信号接口可选择「无 IP」。
3. 在清单中勾选网口，点击「一键规划 IP」。核对设备台数、待分配网口、授权前缀、静态范围、网关、动态池和预留后生成。无动态池需明确勾选。用「换一个」依次查看其他可用地址，用「专家版调整」继续编辑，核对差异后保存草案并确认。详见[单子网规则与专家版工具](../network-agent/ipam/README.md)。
4. 导出设备配置表，由工作人员配置设备。回到清单，核实身份、接口、实际 IP、掩码、网关及地址域，填写来源及核对时间，取消「身份待确认」。每条人工地址记录默认有效 8 小时，超时需重新核对。
5. 在「连接关系」按节目补充信号方向和网络接线。先登记，再由现场人员确认。换线时结束旧连接并新增一段。按子网视图仅展示确认版地址归属。

清单导入支持以英文逗号或制表符分隔的简单文本，无表头。每行新建一台，列顺序为名称、用途、型号、接口编号、地址方式。后三项可省略，字段内不要包含分隔符。已登记设备请按编号编辑。专家版的接口 CSV 使用[另一套格式](../network-agent/ipam/README.md)。

```text
摄像机01,摄像机,Model A,LAN,static
返看终端,返看,,LAN,dhcp
```

## 采集、检查和排查

「设置 → 采集管理」可增加节目，并将本机预配置任务的会话、试验、实例、来源和路径版本绑定到一个节目环节与具体设备网口。解除绑定不停止任务。启停任务作用于本机。网卡选择同样影响本机全部场次，指定模式禁止空选。只有网络接入页的授权检测按钮会请求主动 TCP 检测。预配置采集任务的行为取决于各自的适配器。

- 单独使用 `-record` 时在 Agent A 配置中设置 `"purpose":"field"`，使用 `-lab` 时在对应的 `profiles[]` 中设置该字段。只有 `mode=LIVE` 且用途为 `field` 的任务可进入现场。未标明用途的旧配置按科研处理。沿用 [Agent 的授权与启动方式](../network-agent/README.md)。
- 现场页仅使用已绑定、已核实、授权有效且未过期的记录。单个来源超过三个采样周期即失效。业务快照可按已有 metrics 机制声明布尔指标 `video_ok` 和 `audio_ok`。编码使用 `outputActive`、`outputReconnecting`。指标缺失时保留未知状态。
- 需要核对出口时，在绑定中填写预期网卡。只有实际发送主机提供的 D1 快照可在 `values` 同级填写 `application_interface`。路由接口和网卡吞吐量均不能替代该字段。OBS 原生状态没有网卡绑定时，出口仍待核实。
- 「开播前检查」记录当前证据，允许只接入部分设备。直播监测按节目展示导播输出、编码发送和观众返看。故障排查可定位网口、查看证据和当时连接，填写处理说明，再单口复查。人工说明不会改变判定。没有已核实的归档时间映射时，现场不自动跳转试验。

## 页面与数据

| 区域 | 页面 |
| --- | --- |
| 现场 | `index.html`、`devices.html`、`monitor.html`、`issues.html` |
| 设备子页 | `devices.html#ipam`、`topology.html#live`、`topology.html#ipam` |
| 设置 | `network.html`、`collection.html`、`audit.html` |
| 更多 → 科研实验 | `experiments.html`、`evidence.html`、`assistant.html` |

旧的 `devices.html#live` 进入采集管理。带 `trial_id` 的监测旧书签进入证据查询。回放页继续支持 `trial_id`、`start_s`、`end_s`，保留三路回放、锚点、遮蔽、补查、诊断、复核与结果导出。启动科研服务见[实验手册](../research/EXPERIMENTS.md)。基础活动和规划不依赖 Python 服务。

活动台账与 `-settings` 文件位于同一目录。每场操作日志为 `operations-<activity_id>.jsonl`，本机全局记录为 `operations-global.jsonl`。请一起备份。界面显示最近 50 条节目检查与处理记录，运行记录支持按时间和操作分页查询。

## 回归测试

在仓库根目录运行下列命令。浏览器测试需要 Node 20+、Playwright 和本机 Chrome，使用临时台账与随机回环端口。

```sh
go test -race ./network-agent/...
go vet ./network-agent/...
node --test frontend/test/*.test.cjs
node --test frontend/test/*.browser.cjs
```
