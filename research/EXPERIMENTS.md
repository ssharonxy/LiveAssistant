# LiveAssist-RCA v1 实验操作手册

适用于 `feat_network_agent`。在仓库根目录执行命令。Agent A 的设备、网关和编码器配置参见[采集说明](../network-agent/README.md)。运行环境为 Go 1.27、gorilla/websocket 1.5.3、Python 3.11+、支持 JSON 的 SQLite、FFmpeg 和 ffprobe。预览和模拟测试图使用 libx264。浏览器建议使用支持 H.264/AAC 的 Chrome。除可选模型外，Python 流程只依赖标准库。

## 先跑通模拟演示

```sh
work=$(mktemp -d)
sh research/reproduce.sh "$work/demo" --serve
```

脚本在新目录生成 72 轮 MOCK、冻结盲测协议、运行各方法并评分，然后在 127.0.0.1 启动两个服务。只做命令行复现时去掉 `--serve`。脚本关闭本机模型选项，输出目录不得已存在。模拟指标来自脚本，只有 T1031 附带三路静音测试图预览。不同方法的计时、日志摘要可能随环境变化。按 Ctrl+C 结束服务。

1. 打开 [T1031 的 30 至 40 秒](http://127.0.0.1:17890/assistant.html?trial_id=T1031&start_s=30&end_s=40)，选择 E1 并运行。核对 A1 → A2、两次补查与证据编号。切换同内容对齐，播放、暂停并点击证据查看原始观测。遮蔽 A2 后应扩大至 A1 → A3。
2. 用 T1023 同一窗口运行 E2，查看 V2 → P2。用 T1022 的 0 至 75 秒运行 E3，对照 d12、d23、d13。遮蔽 P2 后只保留端到端判断。T1021 与 T1030 可用于正常对照。
3. 选择确认、否认或待复测，填写复核员编号，导出 JSON。界面复核写入单独日志。研究真值只由独立评测流程使用。
4. 查看 `$work/demo/report/report.md`、`dataset.md`、`comparison.svg`、`metrics.csv`、`events.csv`、`errors.csv` 和 `inventory.json`。样本量按试验和场次报告。全量参考、模型回退与失败运行需分别说明。

## 第 1 周 · 接入与隔离

先核实 8306 接线、设备版本、物理端口、采集同意、许可范围、回放期限、时钟误差、测试网络隔离和存储空间。命令中的绝对路径为本地替换示例。原件、模型、数据库、密钥和复核文件放在仓库及 Web 静态目录以外。正式实验使用独立系统账号或主机隔离操作员、阅片人、诊断和评测。目录分开不会撤销同一用户的文件访问权限。

```sh
umask 077
R=/replace/private
T=/replace/operator-only
mkdir -p "$R"
go build -o "$R/agent" ./network-agent
go build -o "$R/media-agent" ./network-agent/cmd/media-agent
python3 research/protocol.py plan "$R/public" "$T"
python3 research/protocol.py preflight "$R/public/inventory.json"
```

在授权的排程主机执行 plan。`public/schedule.json` 仅含场次、试验、素材、场景和分组，`operators.json` 含条件与随机种子，留在独立根目录。将 inventory.json 中各点的主机、接口、取点边界与许可据实填写。P3 应有独立终端。P2 不可核实会阻止三点验收，仍可保留降级的 P1–P3 数据。缺少 A2 时保留未知范围。

从 [Agent A 配置](../network-agent/config/live.example.json)、[Agent B 配置](../network-agent/config/media.example.json) 和 [归档配置](examples/study.json) 复制本轮配置。模板使用失效授权或未知值，须替换为实测值。A 还要填入 `trial_start_utc`。所有实例使用同一 session_id、trial_id、graph_rev、stream_session_id、mode 和 UTC 起点，各自使用不同 collector_id。记录实际路由与素材，核实后才置 verified。Agent A 的 edges 表示设备连线，study 的 paths 表示本轮有序的节目观测路径。不存在的可选点可从路径中删除，暂时缺测的点保留。

|点位|Agent B 所需取点|限制|
|---|---|---|
|P1|pgm|真实导播节目输出|
|P2|receiver 或 sender_copy|必须确认 same_session。D1、预览和另一路重编码均不能代替|
|P3|playback|独立播放端，确认 independent，采集实际系统音频|
|A1 / A2 / A3|pre_mute / physical_output / switcher_input|内部总线电平只作为 A 的状态证据|
|V0 / V1 / V2|reference / switcher_input / encoder_input|V0 为独立预期源，确认 independent|

文件适配器读取已完成的 MKV、MOV、MP4、WAV、FLV、TS 或 WebM，offset_s 是首个媒体时刻相对试验起点的实测秒数。不同点位应预先准备对应轨道，保留原始多轨文件与通道映射。采集卡使用 macOS AVFoundation，按本机核实的设备号、格式、帧率填写。P2 的 relay 只读取授权 RTMP/RTMPS 会话并复制码流。地址由 endpoint_env 指定的环境变量提供，FFmpeg 子进程参数可能对本机其他特权用户可见。不要把敏感地址写入配置或发布日志。

## 第 2 周 · 先导与压测

先导最多 10 个条件各两轮。保存正常基线、独立操作、实际效果及恢复过程。故障操作由实验人员在隔离环境完成。软件没有注入或设备写控制。以第一轮为例，按实际时间记录，不能复用示例秒数作为真值。

```sh
python3 research/protocol.py mark "$T" T1001 op01 attempt 30
python3 research/protocol.py mark "$T" T1001 op01 effective 31
python3 research/protocol.py mark "$T" T1001 op01 restored 41
python3 research/protocol.py verify "$T" "$T/review.json"
python3 research/protocol.py pilot-report "$T"
```

独立复核员按 [review.example.json](examples/review.example.json) 提交一轮一条记录。group 为 E1、E2、E3 或 control。outcome 为 triggered、normal、failed、other 或 uncertain。失败操作可用 mark 的 failed。明确注明引用、置信等级、复核者、是否恢复、是否可辨识。interval_s 为观众侧实际效果对应的内容时间，bounds 为有依据的起止观测点。E3 可追加独立测量的 slope、growth_s 和 `delay_checks`，例如 `[{"pair":"d13","content_s":20,"delay_s":3.1}]`。检查点须独立于对齐用锚点。有效故障要求有操作、生效和恢复日志。先导结果只用于决定接入能力、阈值与保留条件。计划前已知不可执行的条件可通过 plan 的 `--exclude` 排除。计划后未执行的保留为缺测。

对每阶段单独用 A 执行负载记录。baseline 空载 5 分钟，agent 仅 A、single 加 P1、double 加 P2、triple 再加 P3 各 15 分钟，steady 最坏负载至少 30 分钟。为启动和封存预留时间。P3 独立部署时也要复测。压测汇总读取 A 的资源与网络样本，检查 B 的片段、缺口与失败。持续写入能力按实测字节每秒填入，接口能力按位每秒填入。另存主机型号、USB/雷雳总线、热状态及设备端掉帧观察，去掉序列号。

```sh
python3 research/protocol.py preflight "$R/public/inventory.json" --stage steady \
  --bundle "$A" --media "$B" --media "$RETURN" \
  --sustained-Bps "$DISK_BPS" --interface-bps "$LINK_BPS"
```

A、B、RETURN 分别为本轮已封存的采集实例目录。预检采用约 70% 整机平均 CPU、绿色内存压力、无 Swap 净增加、峰值负载不超实测容量 80% 的保守筛查。ready_for_review 仅供人工验收，必须核查采集器本身积压与缺口。

## 第 3、4 周 · 分组记录与归档

正式轮次按六场独立素材分组，三场开发、三场盲测。各场随机化 E1 五条件、E2 三条件、E3 两条件和两个困难对照。计划 30 + 18 + 12 + 12 轮。保留失败、未传播与未知，不能把这些轮次改成正常对照。E1 首期使用连续人声、无音乐的授权节目。保存正常段、实效段和至少 30 秒稳定恢复段。E3 按实测传播和恢复延长采集。

```sh
"$R/media-agent" -config "$R/media.local.json" -check
"$R/agent" -record "$R/agent.local.json" -headless
# 在其他终端分别启动各媒体实例，实时采集完成后用 Ctrl+C 封存
"$R/media-agent" -config "$R/media.local.json"
```

同轮原始目录为 `output_dir/LIVE/S001/T1001/collector_id`。文件导入与现场采集可以分实例，收齐后再归档。检查 media.json 各点状态与校验值。未核实来源不会尝试访问。未经授权的预览保持 preview=false。

## 第 5 周 · 特征、复听与索引

```sh
python3 research/assemble.py "$R/archives/T1001" "$R/study.json" \
    --agent-a "$A" --agent-b "$B" --agent-b "$RETURN" --review "$R/observations.json"
python3 research/evidence.py "$R/replay.db" --import-dir "$R/archives/T1001"
python3 research/evidence.py "$R/replay.db"
```

可重复传 --agent-a 和 --agent-b。归档目录必须为新目录。同库重复导入相同内容返回 unchanged。同号不同内容、混合 MOCK/REPLAY 和摘要不符会失败。重建时使用新数据库逐个导入原归档。先导检查可在临时目录先省略 --review 运行特征提取，正式归档时使用独立目标目录。

- 原件保留媒体 PTS、包信息、声道、采集起点和误差。派生记录的 mono_ns 由试验偏移折算，原始采集器时钟保存在 media.json 与 A 原始行。context.json 记录来源映射。试验时钟与媒体到达需独立标定，进程启动时刻包含缓冲与启动误差。未核实时保持 timing_verified=false，禁止使用此类记录估算延时增长。
- 按秒提取各声道 RMS、峰值、削波比例和 20 ms 包络。可选安装 numpy、onnxruntime，并在 study 配置中用 vad_model 指向本地 Silero VAD v5/v6 ONNX 文件，需兼容 input、state、sr 接口。记录模型文件摘要。VAD 不能识别目标说话人。
- 自动对齐使用视频 dHash、亮度和第一声道包络相似度。重复、冲突或缺测不强行连线。人工 anchors 优先并整体替换自动结果。按 [observations.json](examples/observations.json) 填写同一节目内容在各原件的出现时间、分段、置信度和误差，按秒评阅完整窗口。例子只演示格式。真实 E1 使用复听确认的 target_speech；电平、语音概率不能代替它。E2 比较同段独立 V0，错画面无法自动匹配时需要独立声音或人工锚点。E3 仅比较同内容的 d12、d23、d13。
- 主点预览使用每段 MP4，单段上限 256 MiB。预览按分段偏移定位。大文件宜先按原时间轴无损分段归档。诊断、延时和正式复核以原件为准。

## 第 6 周 · 本机工作台

在另一终端运行 Go，保持上一节只读服务在线。

```sh
"$R/agent" -static frontend/src -archives "$R/archives" -reviews "$R/reviews.jsonl"
```

按需附加 `-lab "$R/lab.json"`，参考 [lab.example.json](examples/lab.example.json)。所有路径用绝对路径，index 和研究目录须与正在运行的证据服务一致。不能同时传 -record。预置任务按中性试验号创建。采集任务封存后导入，已有归档仅需 trial_id。当前台未启用时可直接使用命令行。文件引用只能由本地配置提供，导入使用系统 python3。不要将本地配置、复核日志和真值放到静态目录。

在 127.0.0.1:17890 打开 monitor.html 或 assistant.html。先 GET /api/v1/session，其他接口带 X-LiveAssistant-Token。下表均省略 /api/v1。Python 只读端口 17891 仅供本机受信任进程访问。

|接口|用途|
|---|---|
|GET /agents、/devices、/topology、/resources、/tasks|A/B 状态、已登记连线、主机资源和任务|
|POST /trials、/trials/{id}/start、/stop、/import|按本地配置创建、开始、停止和异步导入。创建体为 `{"trial_id":"T1001"}`|
|GET /trials、/trials/{id}|列表支持 session、mode、cursor、limit。详情含点位和有效样本数|
|GET /trials/{id}/evidence、/timeline|points、metric、start_s、end_s、limit、cursor、evidence_id。timeline 优先内容时间，content_s 为空时保留采集时间|
|GET /trials/{id}/alignments|片段、锚点、质量、路径。分析窗口最多 600 秒|
|GET /media/{sha256}/clip?trial_id=T1001|授权预览，验证目录和文件摘要，支持 Range|
|POST /diagnoses|trial_id、start_s、end_s、kind、question、method、query_budget、hide。省略 kind 时从中文关键词推断|
|GET /diagnoses/{run_id}、POST /diagnoses/{run_id}/review|任务结果、证据、耗时，人工复核填 operator、decision 和 note。decision 可为 confirm、reject、retest|

手动报告缓存在 Go 进程内，约 30 分钟过期，最多 128 项。导出或配置 -reviews 留档。本机模型按需设置 LIVEASSISTANT_LOCAL_MODEL 与 LIVEASSISTANT_MODEL_PORT，默认端口 11434，要求本机兼容 /v1/chat/completions。只传结构化观测和允许选项。模型只能建议补查、认可证据允许的区间或拒判，无法写设备。无法调用时界面标注回退。

## 第 7 周 · 封存与独立评分

先导完成后固定阈值、素材分组、图版本、对齐方案、掩码、模型版本和预算。将冻结文件摘要另存到独立只读记录。使用只读推理账号运行前两条命令。只有独立评分账号读取真值及最后一条命令的结果。

```sh
python3 research/benchmark.py freeze "$R/replay.db" "$R/public/schedule.json" "$R/frozen.json" \
  --split blind --budget 3 --masks all no_P1 no_P2 no_P3 no_aux no_A2 no_V2 \
  --ablations none no_alignment no_route no_aux fixed no_abstention
python3 research/benchmark.py run "$R/replay.db" "$R/frozen.json" "$R/results"
python3 research/evaluate.py "$R/results" "$T/labels.jsonl" "$R/report"
```

同一试验统一运行三种检测，评分时才根据复核类别配对。B0 只读返看，B1 读三主点，B2 按固定顺序补查，B3 对固定证据做本机模型复核，B4 按候选范围选择查询。adaptive 使用确定性规则，agent 可由本机模型选点，full 为不受同等预算限制的参考。默认每次补查成本为 1。no_aux 遮蔽辅助观测，V0 为 E2 的预期节目参照。no_alignment 用原始偏移，E3 失去同内容依据后不可测。no_route 放弃区间定位，fixed 改固定顺序，no_abstention 强制给出对照猜测。模型失败和回退单列。

## 第 8 周 · 复现与论文材料

用[论文方法稿](MANUSCRIPT.md)配套 dataset.md 与 report.md。样本量、失败分布、设备实测、盲测图表和真实结论在独立验收后填写。报告含真值派生统计，仅保留于评测环境。演示按本手册第一节进行。

```sh
go test -race ./network-agent/...
go vet ./network-agent/...
go test -race -tags integration ./network-agent/collector
go build -o "$work/media-agent" ./network-agent/cmd/media-agent
(cd research && TEST_MEDIA_AGENT="$work/media-agent" python3 -B -m unittest)
```

集成测试使用本机回环、模拟 OBS、静音技术测试图和临时目录。现场接线、设备采集、独立回看、真实音频复听、多路稳态容量和模型表现需要分别验收。
