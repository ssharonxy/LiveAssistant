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
| content_pair.tsv 每轮每窗每点对每轨 | 两侧时间区间、分段、变换、重复、方向、用途及证据 | E2/E3 留存同内容核验与独立校验，见第5节 |
| speech_reference.tsv 每轮每窗每参考 | 提示、旁路参考、实际发声、独立性、同步、质量、背景和授权 | 采集时登记，评测区复听，见第4节 |
| propagation.tsv 每轮每窗每段每版 | 路由、两端、关系、两端证据、独立旁证、状态、反例和复核人 | 评测端私有，不得用于生成预测 |
| claims.tsv 每次运行每条陈述 | 步号、点对、粒度、关系、已读证据与保留意见 | 随预测封存，不准事后补写 |
| release.tsv 每发布对象 | 版本、用途、父子摘要、授权、许可、限制、隐私及技术审核、截止及撤回记录 | 第8周按资产逐项决定。授权不明一律内部留存或按期限删除 |

## 3　校时、判读和质量验收

- 每台主机在开头和结束至少各做一次独立标记，中途换钟、失锁、重连就分段复测。定义偏差为主机时刻减参考时刻。稳定段内可按两端线性插值，校正到 UTC 时减去该偏差。保留原时刻、偏差不确定度和采集路径延迟。媒体 PTS 乘时基得到媒体秒，不能直接视作 UTC。禁止将派生 mono_ns 当作硬件测量。
- 同内容下再计算 d12、d23、d13，报告每段匹配覆盖及保留校准点的中位、P95、最大绝对误差和个数。delay_check_ref 指向独立留出序列，不能与对齐拟合锚共用。跨钟跳、重复画面、声画冲突或误差足以改变判定时降为未知。E3 沿用 v2.0 的30秒窗、至少24个有效秒、首末5秒中位数增长至少3秒及三个10秒段递增作为先导条件。单次大跳的排除规则要在开发场验证并冻结。
- 每个 E1 主事件双人独立复听全六点，标相同5秒窗内每秒的目标人声，另留原始长段。由独立节目提示判定应发言，VAD、声级和其他人发言不能代替。三态均保留。先锁首轮结果后仲裁。对每点报告双人原始一致率、三态混淆表、可算时的 Cohen κ 和裁决比例。类别单一时 κ 未定义。E2 双人核 V0、切换时间和实际源，E3 复核独立时标差。
- 标注参考和待评探针不得来自同一损坏副本。没有独立参考，就只能报告可用性，不估计该点错读率。时间邻近窗口只作同一事件的重复测量。
- 逐任务分级。完整证据且独立真值通过才可进入对应主分析。点位不足但有可验证区间，进入降级组。失败、被保护、自然、真实补采、纯合成和未裁决各自列账。数据完整率分母为计划采集点数，时间覆盖率按有效区间并集与计划窗口交集计算。未知、未计划、未授权分别列数。
- 先导放行要求至少两类同症原因可复现且可分，一轮全流程可反查，无未解决的授权或真值泄漏。未通过时优先修复取点。四类主比较还须逐类验证可控和可区分。缺 A2 时取消依赖它的优越性结论，保留 A02/A03 不可分案例。

## 4　E1 的发言参考和逐段核验

本节增加三张独立 TSV。JSON 仍用 r7.1。由保管人在采前分配中性 window_ref，三表以 trial_id、window_ref 关联到同一对齐窗。表格暂由两人手工交叉核对，event_qc.py 和 agreement.py 不检查这些新表。历史轮缺项记 unknown 和原因，绝不按计划签名补标签。观察窗不增加独立事件数。

### 采录时分清三件事

- **节目要求**来自 intent.tsv 与 speech_cue_ref。**目标身份登记**来自 speaker_ref。**该时刻是否真的发言**来自 [speech_reference.tsv](templates/speech_reference.tsv)。有效的说话人登记片段不能证明当时有发言。即使有实际发言，也需要另查制作链和观众端是否收到。
- 只在获准并必要时另设近讲记录。reference_kind 取 close_talk、independent_witness、none。记录实际绕开的设备、共享记录器、校时段、误差秒、参考原件与许可索引。现场独立见证须附当时的记录与观察范围，单列证据等级，不能冒充声学参考。拒绝采集时仅记状态和原因，不留原声。共用故障路径、内容未对齐或旁人串入无法辨认时保留 unknown。
- quality 取 valid、partial、unavailable、unknown。target_spoke、overlap、other_speech、background、face_visible 各为 yes、no、unknown。临时改词、画外音、串音、配音或音画失步写 reason。无独立发声证据时，保留有独立操作凭证的故障事件，退出要求确认目标发声的子任务。对照至少检查正常静默、合法切换、背景仍在但目标消失和保护成功，标明实测与未覆盖。

### 评分时分清三份记录

1. **逐点观测**留在 observations.tsv，原读数与裁决分列。**私有复核**在 [propagation.tsv](templates/propagation.tsv) 进行。独立操作及生效凭证核实后，按当轮 graph_rev、path_id 列出实际相邻观测边。边跨越多台设备时只定位到区间。先冻结盲标，再按相同内容窗比对两端，记录独立旁证及替代解释。独立旁证可来自另录的发送端、独立监听或切备回执，操作日志本身不证明下游输出。A01 上游不可见时不虚构观察边。自然故障没有受控干预时保留来源与证据等级，另表分析。
2. **复核口径**以目标人声为例。relation 为 loss（有到无）、retained（有到有）、still_absent（无到无）、return（无到有）或 unknown。state 为 supported（独立核验支持）、contradicted（原判断被旁证否定）、protected（有切备凭证且输出得到保护）、unknown（缺证）。保存被否定的原判断和理由，修订追加 revision，不能覆盖。连续两点缺声不证明起因。只有动作、路径、时序和独立旁证都适用时，才讨论传播。同步误差足以改变先后时保留未决。
3. **预测陈述**另填 [claims.tsv](templates/claims.tsv)。step 对应 predictions.tsv 的调用步，scope 取 adjacent 或 interval，relation 同上，evidence_ids 用逗号列出到该步实际可见的中性凭证。可核对的陈述才写入表，不记录模型内部推理。保管人封存预测和陈述两份文件的摘要。预测端不可看到私有索引、未读点、裁决或逐例得分。

**人工核对示例，纯假设**　保持底声，主持人确实在说话。两轮的 A1 有目标、A3 无目标，P1–P3 均无目标。已核实 A2 位于实际发送边界。A02 若 A2 无，A1→A2 为 loss，A2→A3 为 still_absent。A03 若 A2 有，则为 retained 和 loss。两轮皆需另有动作生效和恢复证据。只读 A1、A3 可提交 interval 的 loss，不能声称已经读到 A2。若备路保持节目，单独记保护结果，不计为观众缺声成功样本。

**报告分母**　按运行和窗口去重，同一边冲突陈述列为冲突。先统计全部陈述中引用越权、缺失或时序错误的条数。有效引用中的相邻段按独立核验支持、冲突、保护、未知分别计数。支持比例为匹配段数除以可明确核验的已断言相邻段数，覆盖比例为命中段数除以预先划定且独立可核验的全部目标相邻段数。未知、保护、跨点区间单列，零分母留空。覆盖另报实际已读两端的子集。根因与路径分别列出，特别标出根因碰巧正确却引用未读点的轮次。

## 5　E2 与 E3 共用的跨点内容对应

[content_pair.tsv](templates/content_pair.tsv) 由评测方保管，沿用中性 window_ref。第2周先确认各机能保存两侧原始媒体、原始时间基、会话和独立校准序列，第3周起逐场核对。保留同一事件中的不同轨道与不同配对，不能将同一帧的多次比对当多次故障。

- 每行指定 task、有效图版本、轨道 audio 或 video、左右两端原件和各自连续时钟段。左右起止均为各自原件的媒体秒，采用 PTS 乘时基，左闭右开。通过 sync.tsv 单独换算到达时间，不能直接相减。记入误差上界或无法估计的理由。跨重连分行，缺一侧不得编造区间。
- E2 关联当时的 cue_id 和允许切换，记下转场、字幕、画中画、同模板不同页或两个候选源内容相同的情况。实际存在的候选轨道分别留索引。辨别不了物理来源就记录内容关系。错源时视频可能根本无法对齐，可用另一路同步声音或独立时标，注明依据。参考片与目标片分别保存匹配区间。
- E3 先核 P1/P2、P2/P3、P1/P3 是否同内容。重复画面可用独立音频校验，音画冲突分行保留。另留编码负载、队列、丢包、码率变化、播放器重缓冲与独立计时证据，缺失按点标记。区分某时段延迟增加、一次跳变和持续增长。
- relation 用 same、different、ambiguous、unknown，quality 用 valid、partial、unavailable、unknown。expected_change 与 repeated 用 yes、no、unknown。usage 取 align 或 holdout，拟合与留出不可共用同一标记。表内人工结论、独立留出、授权外的素材和实际故障信息不能送进模型。以保管人白名单单独导出获准的参考轨道。该表仍需人工复核。
