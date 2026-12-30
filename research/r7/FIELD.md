# 8306 现场执行单与数据字典　r7.1

**适用范围**　单场、单轮、单一计划操作。正式直播仅旁路观察。只在批准的隔离彩排中实施可恢复操作。拿不到原件的点必须标缺测。所有真实数据、设备表、授权凭证与真值放入仓库外的受控存储。模板是空表，示例是脚本生成，均不证明已采集。

## 1　先导第一天

1. 保管人核对第1周的实际接线表、现场授权、校时报告、全点负载、回滚清单。逐格登记已有凭证，缺什么补什么。无测试边界或恢复权限，不注入。明确谁能停止、谁验收恢复。
2. 采集员沿话筒→调音→导播→编码→播放走线。填 route.tsv，分别描述主、备、旁路、采集分支，拍摄获准的取点证据并登记摘要。核对 A1 在静音前、A2 在实际发送、A3 在导播关断前。内部发送表头只作旁证。
3. 逐点试录唯一编号图案及同步声响，检查 P1 节目输出、P2 同一次会话、P3 独立设备的播放画面和系统伴音。P2 发送副本与接收副本分层，禁止拿独立录像补位。逐点解码、复听、核声道，记录首末时标。压测沿用 EXPERIMENTS.md 的分级流程，空载5分钟，设备、单路、双路、三路各15分钟，稳态至少30分钟。完整串行约95分钟，另留启停时间。已有合格同配置记录可以复用。
4. 使用自录且授权的连续语料，收清洁登记片段、说话人匿名组、节目提示。先做正常基线。优先在可隔离且可回滚的测试支路复核 A02 与 A03。许可或接线不足时改选已核实的另外一对，记录替代原因。不能因两类可分而宣布四类可分。先导每个计划故障最多两次，共不超过20次。正常段不增加故障样本数。
5. 操作员私记尝试、实际动作、生效、保护及恢复。采集员只录信号和质量。复核员先看去条件的节目、旁证和锚点，独立给出观测结论，再核对受限操作记录。记录分歧和裁决。任何越界、过载或恢复失败立即停试，按已批准方案回滚，确认 P3 和设备状态恢复后再登记。
6. 保管人当场清点各主机，登记流转与摘要。完成一次“原件→归档→独立标注→受限回放→封存预测→人工独立评分”并反查原件。工作台或模型失败可先用冻结的固定点对手工判读，单列手工评测，禁止冒充自动盲测。

### 每轮执行矩阵

| 条件 | 核心证据和时长 | 保留与降级 |
|---|---|---|
| A01 接收端无输出、A02 通道静音、A03 发送后支路中断、A04 导播关断 | 正常30秒、操作约10秒、恢复后至少30秒并等 P3 稳定。六点同录，A1/A2/A3 预期 000、100、110、111，P1/P2/P3 均预期 000。1 为目标存在 | 预期签名只用于先导反证。A2 不可核时 A02/A03 允许并列。A01 要有独立上游证据，不能因 A1 无声而直接裁定 |
| A05 编码端关音 | 同上，预期 111／100，保留编码配置及媒体轨信息 | 单列跨主点差异，不入四类同症主比较 |
| V01 导播误选、V02 编码前替换、V03 编码器内部选源 | 保存 V0 预期参考媒体、独立节目指令和生效时刻、V1 实际预期源、V2 编码输入及三主点，标切换过渡区 | 无节目意图只评差异。无 V2 不强分 V02/V03。静帧、正常切换入对照 |
| L01 编码资源受限、L02 测试出口受限 | 基线60秒、单因素60–120秒、恢复至少60秒。采三主点、D1、N1、同步校验序列 | 达到批准上限或重连即停止。标稳定高延时、阶跃、持续增长、重连、降码率。缺 P2 只看端到端，缺队列旁证不指认机制 |
| C0 对应旧排程 N01，C1 对应 N02 | C0 合法切换、计划静默或他人发言，标适用任务。C1 稳定高延时或一次阶跃后稳定 | 按适用任务计算误报。没有触发的注入不是正常负例 |
| 自然事故、故障被保护、探针失效 | 保存事件前后原件、工单或独立监听、切备证据、处置和恢复 | 不并入随机注入分母。自然事件无计划码，不倒填操作。保护成功时 impact=no，探针失效不能记节目失声 |

## 2　正式采集前冻结的字段

以下文件在 templates 下。JSON 的 null 表示尚无证据，TSV 空格留空值，必须在相应状态或原因中解释。时间用含时区 ISO 8601，偏移为秒，误差为毫秒，区间左闭右开。ID 使用中性字母数字及 . _ -，最长80字符，兼容旧配置时遵循原64字符上限。各类 ref 为受控索引键，反查 custody.tsv 的 asset_ref 或专门台账。绝对路径、人员身份、设备凭据不进推断目录。

| 文件与主键 | 开采前或当轮必填 | 来源、责任与用途 |
|---|---|---|
| register.json 每轮 session_id + trial_id | version、split、scene、material_id、material_group、speaker_group、lineage_id | 中性排程预填。实际同源素材、说话人及派生关系由保管人登记。原件、切片、重跑及扰动共享 lineage_id，真实补采另起 trial_id 并在 flow 关联 |
| register 来源 | acquisition 为 rehearsal、production、offline、mock。fault_origin 为 injected、natural、synthetic、control、unknown。real_device、real_route 只能据证填布尔 | 四项独立，另以真值表证明原因。真实素材离线造故障写 offline + synthetic。REPLAY 只说明回放模式 |
| route.tsv 每版每边 | graph_rev、path_id、branch、edge_order、两端设备与端口、线缆或流、取点前后、声道映射、共享记录器和时钟域 | 技术员现场签认。改变接线、支路或主备切换要记生效区间和新版本，单轮不可跨未标明的路由 |
| register 路由 | graph_rev、route_ref、stream_session_id、same_session_ref、independent_playback_ref | 对照归档与现场旁证。P2 要求 receiver 或 sender_copy，同一会话指纹或经过核实的接收记录。P3 另机并保存系统伴音确认凭证 |
| register.points 每点 | A1 A2 A3 P1 P2 P3 V0 V1 V2 D1 N1 均留行。status 为 valid、partial、unavailable、not_planned、unknown，非 valid 必须有 reason | 采集员填 boundary、collector_id、source_id、recorder_group、channel、boundary_ref。原因建议 no_source、capture_error、unverified、expired、not_authorized、not_planned、clock_jump。明确区分计划不采、真实失读及实验遮蔽 |
| sync.tsv 每点每段每锚 | clock_ref、sync_method、sync_domain、probe_utc、host_minus_ref_ms、uncertainty_ms、latency_ms、mono_ns、pts、time_base、content_s、arrival_s、usage、discontinuity | 自动原件加独立校准记录。usage 为 align 或 holdout，后者由评测端保管。register 记 sync_ref、offset_start_ms、offset_end_ms、uncertainty_ms。不同主机单调时间不能相减 |
| quality.tsv 每点每段 | 计划与有效始末、gap_s、drops、duplicates、resample、clip_fraction、signal_lock、status、reason、独立旁证、sha256 | 来源为原媒体、媒体清单、主机质量记录和人工复听。register 记 drops 与 quality_ref。0 表示实测无掉帧，未知用 null。区分同采集卡或同总线关联失效 |
| intent.tsv 每条提示 | cue_id、版本、签发人、签发时刻、内容生效区间、预计说话人和画面、合法静默与切换、临时变更凭证 | 导播或节目方在动作前记录，register 关联 speech_cue_ref、speaker_ref、intent_ref。独立保留应发言事实和登记片段，推断版仅开放任务许可的信息 |
| observations.tsv 每标注人每段每点 | metric、label、confidence、content_start_s、content_end_s、first_pass、evidence_ref、anchor_segment、error_s、adjudication_ref | 盲标员独立填。target_speech、picture_match 为 present/absent/unknown 或 match/mismatch/unknown。arrival_s 为秒。旧 marks 仅写可判布尔，未知留在本表，绝不转 false |
| operation.tsv 每个动作 | action、动作 UTC、trial_offset_s、actor、device_ref、channel、实际参数凭证、生效后果、保护动作和证据 | 独立操作员。action 取 attempt、applied、effective、protected、restored、failed。旧 mark 只接收其中支持的动作，不能丢弃其余旁证 |
| truth.json 每轮私有 | planned、actual_action_ref、operator、reviewer、attempt_s、effective_s、restored_s、recovery_ref、protection、protection_ref、impact、symptom_content_s、stable_content_s | 操作偏移与内容时间分别记录。protection 为 none、activated、not_applicable、unknown，impact 为 yes、no、unknown。受控 E1 四类取已生效的5秒稳定窗口，无法取得则留空并注明原因 |
| truth.json 裁决 | root_cause、cause_ref、symptom_ref、adjudication、disagreement_ref、disposition、reason | 确认原因写 A01–A05、V01–V03、L01–L02 或有证据的自然事件分类。待决用 null。裁决 pending、confirmed、unresolved。去向 triggered、normal、protected、failed、other、unresolved、not_collected。症状与根因必须有独立证据，裁决保留首轮分歧 |
| rights.tsv 每授权每资产类 | grant_ref、asset_group、目的、依据、期限、说话人匹配权限、研究回放、媒体/特征/标签分别许可、第三方权利、告知版本与撤回编号 | 保管人维护，register.rights 为该轮相关资产许可交集。expires_utc 取最早截止。capture 和 research 分别授权，release 三项默认 false |
| custody.tsv 每份原件与版本 | receipt_id、asset_ref、相对路径、sha256、字节数、创建与复制时间、校验人、保管人、密级、期限、许可、前版本 | 各主机先算原件摘要，场后复算。register.receipt_sha256 为归档 checksums.json 本身的摘要，另存只读回执。修改派生件须另建版本 |
| flow.tsv 每次尝试 | 原事件、场次、分组、计划、尝试、采到、归档、复核、被保护、分任务可用、排除及补采关联 | 保管人按实际流转填写。未采也留行。盲测清单封存后不得按结果替换 |
| predictions.tsv 每次调用每步 | window_ref、方法与检测器版本、协议摘要、遮蔽版本、请求点、状态、费用、证据ID、候选、分数、拒判、回退、耗时、封存摘要 | 第6–7周，推断侧只写预测。被遮蔽跳过不计费，尝试后无信号仍计费。费用指回放查询 |
| release.tsv 每发布对象 | 版本、用途、父子摘要、授权、许可、限制、隐私及技术审核、截止及撤回记录 | 第8周按资产逐项决定。授权不明一律内部留存或按期限删除 |

## 3　校时、判读和质量验收

- 每台主机在开头和结束至少各做一次独立标记，中途换钟、失锁、重连就分段复测。定义偏差为主机时刻减参考时刻。稳定段内可按两端线性插值，校正到 UTC 时减去该偏差。保留原时刻、偏差不确定度和采集路径延迟。媒体 PTS 乘时基得到媒体秒，不能直接视作 UTC。禁止将派生 mono_ns 当作硬件测量。
- 同内容下再计算 d12、d23、d13，报告每段匹配覆盖及保留校准点的中位、P95、最大绝对误差和个数。delay_check_ref 指向独立留出序列，不能与对齐拟合锚共用。跨钟跳、重复画面、声画冲突或误差足以改变判定时降为未知。E3 沿用 v2.0 的30秒窗、至少24个有效秒、首末5秒中位数增长至少3秒及三个10秒段递增作为先导条件。单次大跳的排除规则要在开发场验证并冻结。
- 每个 E1 主事件双人独立复听全六点，标相同5秒窗内每秒的目标人声，另留原始长段。由独立节目提示判定应发言，VAD、声级和其他人发言不能代替。三态均保留。先锁首轮结果后仲裁。对每点报告双人原始一致率、三态混淆表、可算时的 Cohen κ 和裁决比例。类别单一时 κ 未定义。E2 双人核 V0、切换时间和实际源，E3 复核独立时标差。
- 标注参考和待评探针不得来自同一损坏副本。没有独立参考，就只能报告可用性，不估计该点错读率。时间邻近窗口只作同一事件的重复测量。
- 逐任务分级。完整证据且独立真值通过才可进入对应主分析。点位不足但有可验证区间，进入降级组。失败、被保护、自然、真实补采、纯合成和未裁决各自列账。数据完整率分母为计划采集点数，时间覆盖率按有效区间并集与计划窗口交集计算。未知、未计划、未授权分别列数。
- 先导放行要求至少两类同症原因可复现且可分，一轮全流程可反查，无未解决的授权或真值泄漏。未通过时优先修复取点。四类主比较还须逐类验证可控和可区分。缺 A2 时取消依赖它的优越性结论，保留 A02/A03 不可分案例。
