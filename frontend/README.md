LiveAssistant 轻量级直播助手 AI Agent - HTML 原型

页面：
1. index.html   系统总览：当前直播任务、设备在线概况、关键流状态、最近告警
2. devices.html 设备管理：设备清单、IP/MAC、型号、角色、接口状态、最后采集时间、操作入口
3. topology.html 链路拓扑：信号/网络设备关系示意，区分人工确认与待验证推测关系，标注异常节点
4. monitor.html  流媒体监测：码率、帧率、分辨率、丢帧率、关键帧间隔、连接状态及趋势示意
5. assistant.html 诊断中心：Agent 执行步骤、工具调用、证据引用、候选区间、证据限制、建议操作
6. audit.html    审计记录：任务、用户确认、工具调用参数、配置变更占位及执行结果

7. network.html  网络接入、实际出口、接口选择、路由和授权检测

[设备管理 → 子网规划](http://127.0.0.1:17890/devices.html#ipam) 默认进入新手版，选择活动后可用自定义用途和数量一键规划。专家版可编辑地址、管理接口和版本。[网络拓扑 → 按子网查看](http://127.0.0.1:17890/topology.html#ipam) 可按规划分组回查接口。详见[使用说明和导入示例](../network-agent/ipam/README.md)。

在仓库根目录执行 `go run ./network-agent`，打开 http://127.0.0.1:17890/network.html 。使用 `-record` 启用采集任务，详见 [Agent A 使用说明](../network-agent/README.md)。

设备、拓扑、直播监测与网络接入页面从同源 Go 服务读取状态。直播监测还可查询本机 Python 索引。页面区分模拟记录、现场记录和归档回放，原型示例单独折叠。总览的活动名单与规划页共用，其余总览和审计内容仍为演示数据。诊断中心支持选取试验、三路预览、锚点对齐、遮蔽、补查和复核，启动方法见[实验手册](../research/EXPERIMENTS.md)。直接打开 HTML 文件无法接入 API。
