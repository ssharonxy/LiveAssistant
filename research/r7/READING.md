# 8306 精读路线与数据设计决策

2026-12-30 · 以近五年为范围，选出能改变现场采什么、如何标、怎样评的10篇。优先原始研究与可定位的方法，按实际用途排序。前九篇为会议或期刊成果，第10篇已核预印本正文与附录，尚未验证公用数据包。以下所有8306改法均为本项目建议，原论文没有验证这套直播链。旧库沿用原编号，本次补录 R717–R719。

## 开采前先读前三篇

| 顺序与文献 | 精读位置、证据层级 | 读完应改进的实验设计 | 不能据此推断 |
|---|---|---|---|
| 1 · R717 [NOTSOFAR-1 Challenge: New Datasets, Baseline, and Tasks for Distant Meeting Transcription](https://www.isca-archive.org/interspeech_2024/vinnikov24_interspeech.html) · Vinnikov 等，Interspeech 2024 | [论文](https://www.isca-archive.org/interspeech_2024/vinnikov24_interspeech.pdf)首页、[挑战赛任务与数据](https://www.chimechallenge.org/challenges/chime8/task2/)及[作者仓库](https://github.com/microsoft/NOTSOFAR1-Challenge)。实录会议与模拟训练资源分开，多人校核，另有近讲记录 | 同一主持人另留获准的独立近讲参考，写明它绕开哪些制作设备。区分“应该发言”“实际发言”“信号送达”。多人重叠、他人代说、背景声单记 | 近讲能说明发声，不能证明后续路由，也不应让评测端参考直接成为推断输入 |
| 2 · N10 [RCAEval: A Benchmark for Root Cause Analysis of Microservice Systems with Telemetry Data](https://doi.org/10.1145/3701716.3715290) · Pham 等，WWW Companion 2025 | 本地论文第2–3页图1–2、§3.2–3.3，[代码](https://github.com/phamquiluan/RCAEval)与[实际索引行](https://huggingface.co/datasets/phamquiluan/RCAEval)。核对故障、重复与遥测组织 | 用 trial_id 关联媒体、日志、质量和独立答案。导出时改写文件名，隔离操作时刻、设备故障码和根因标签。保留失败与重试 | 不能沿用含答案的目录，不能将微服务故障当作音频原因。不同载体许可分开核实 |
| 3 · D21 [Real-Time Uplink Video Streaming over 4G and 5G: QoE and Network Metrics Dataset](https://doi.org/10.1109/AIEEE62837.2024.10586711) · Chmieliauskas、Paulikas，AIEEE 2024 | [公开全文](https://www.researchgate.net/publication/382160783_Real-Time_Uplink_Video_Streaming_over_4G_and_5G_QoE_and_Network_Metrics_Dataset)§IV、图3–4，观察本地与上行版本、帧时长和 PTS 波动 | 保存同会话身份、发送/接收边界、原始 PTS 与时基、接收时刻、首末校时误差、重连分段。独立标记只留作校验 | 无线网络指标不能代替实际播放，跨时钟域直接相减无效 |

## 技术路线和评测

| 顺序与文献 | 精读位置、证据层级 | 对8306的直接用途 | 限制 |
|---|---|---|---|
| 4 · C54 [Automated, Cross-Layer Root Cause Analysis of 5G Video-Conferencing Quality Degradation](https://doi.org/10.1145/3730567.3764434) · Yi 等，IMC 2025 | [课题组说明](https://paws.princeton.edu/publications/automated-cross-layer-root-cause-analysis-5g-video-conferencing-quality-degradation)及[Domino实验脚本](https://github.com/PrincetonUniversity/Domino-IMC)的采集、帧号和包级记录。本轮核到作者介绍和仓库 | 将 E3 的编码积压、出口排队、到达、播放拆成时间有序的可检验关系。单独保留反例，例如重连和缓冲重建 | 5G 事件规则不能直接用于8306有线网络 |
| 5 · C59 [Enhancing Real-World Active Speaker Detection With Multi-Modal Extraction Pre-Training](https://doi.org/10.1109/TMM.2024.3521791) · Tao 等，IEEE TMM 2025 | [作者版](https://arxiv.org/abs/2404.00861)第6–7页表I、III、IV，MuSED 的预训练与噪声场景 | 增加人脸可见、画外讲话、配音、重叠发言和不同步标记。对可见且同步子集单独比较视听检测与纯音频 | 嘴动不能证明观众听到了目标人物，离画不能自动标静默 |
| 6 · F20 [AFABench: A Generic Framework for Benchmarking Active Feature Acquisition](https://doi.org/10.1145/3770855.3817493) · Schütz 等，KDD 2026 | [作者版](https://arxiv.org/abs/2508.14734)第3–8页图1、3、5–7与[实现](https://github.com/MachineLearning-DecisionMaking/AFABench)。重点看外部分类器与硬预算 | 同一个冻结诊断器接收不同策略选出的两点，比较最强固定点对、A2 分支树、贪心和前瞻。失读仍计一次 | 读取成本与现场采集成本分别报告。三个辅助点可穷举，当前无需用小样本训练强化学习策略 |
| 7 · R719 [The 2023 video similarity dataset and challenge](https://doi.org/10.1016/j.cviu.2024.103997) · Pizzi 等，CVIU 2024 | [出版社条目与方法节选](https://www.sciencedirect.com/science/article/pii/S107731422400078X)、[作者基线与评测](https://github.com/facebookresearch/vsc2022)。区分共享内容检出和在两段视频中分别定位，关注干扰项与 SSCD 基线 | E2 用 V0 和候选源检索返看对应片段，再核时序与合法切换。用同台标异源、同模板不同页、叠加字幕检验 dHash 和学习特征 | 自动构造的复制片段不能证明演播室物理路由。两台设备内容相同时只能判内容一致，不能判设备。代码、权重和媒体许可分查 |

**评测指标延伸**　F14 [Overcoming Common Flaws in the Evaluation of Selective Classification Systems](https://proceedings.neurips.cc/paper_files/paper/2024/hash/047c84ec50bd8ea29349b996fc64af4b-Abstract-Conference.html) · NeurIPS 2024。正式摘要及指标定义线索。论文提出广义风险覆盖曲线下面积 AUGRC。同时给出实际覆盖、同覆盖条件错误率、漏真因和候选数，比较双方共同单判的事件。本项目主指标仍为给定覆盖下的条件错误率，不能与广义风险混称。盲测12例时列原始计数。

## 开发智能体前精读

| 顺序与文献 | 精读位置、证据层级 | 对8306的直接用途 | 限制 |
|---|---|---|---|
| 8 · N17 [AIOpsLab: A Holistic Framework to Evaluate AI Agents for Enabling Autonomous Clouds](https://mlsys.org/2025/papers/b1580a47-5c60-5afd-8f89-6e442519c37b) · Chen 等，MLSys 2025 | [作者版](https://arxiv.org/abs/2501.06706)第3–5页图2、任务与执行接口，[代码](https://github.com/microsoft/AIOpsLab) | 分离任务生成、只读取证、预测封存和独立评分。各智能体在同样的事件、权限与预算下复跑 | 云系统自动注入和修复接口不能照搬进直播现场 |
| 9 · N38 [RCAFlow: A Workflow-Informed Hierarchical Planning Multi-Agent System for Root Cause Analysis](https://doi.org/10.1609/aaai.v40i1.36991) · Gao 等，AAAI 2026 | [官方全文](https://ojs.aaai.org/index.php/AAAI/article/download/36991/40953)第5–7页表1–3，工作流、消融和初始流程敏感性 | 先将导播、音频和网络的处置清单写成有前提和终止条件的步骤。固定模型，逐项关闭流程检索、规划或动态选点 | 不能将更大的查询预算和更多工具带来的收益记为多智能体收益 |
| 10 · R718 [OpenRCA 2.0: From Outcome Labels to Causal Process Supervision](https://arxiv.org/abs/2606.27154) · Fang 等，2026年6月预印本 | 预印本 §2、§3、附录 A.6、D、E、G。PAVE 从已知干预出发，按拓扑与基线筛选传播链，抽样双人复核。A.6 称完整包待接收后公开，未核下载与复现 | 从每个已独立核实的操作出发，逐段检查节目是否变化、何处被保护，记录断证位置。评分时把猜中设备与路径获证分开 | 同一时间顺序不能单独证明因果，操作信息只给保管人。已有类似方法，不能把过程标注本身称为首创 |

**中文查重优先项**　C43 [陈杰，基于声学识别的电视播出系统音频链路故障预警技术](https://doi.org/10.16311/j.audioe.2026.08.068)与 D30 [王娴婷，广播电视演播室网络化音频系统可靠性优化研究](https://doi.org/10.16280/j.videoe.2026.10.060)。这两项为原库追核项，未计入上表10篇。现有证据限于第六轮维普摘要。先确认前者是否区分相邻取点异常和探针误读，后者是否保留切备时刻、原音频和独立监听。论文引用时不得补写未核查的试验细节。

## 把论文转换成一轮可用的样本

以 A02、A03 为例。拟在两轮隔离彩排中使用同一授权短句和相同底声条件，顺序随机，保持独立参考与声道路由固定。可以在同一场内使用同源短句，跨开发与封存组更换母素材。不给推断端同一对的关联、条件或正确答案。

| 独立记录 | A02 理想情况 | A03 理想情况 | 哪个观察会推翻解释 |
|---|---|---|---|
| 节目提示与独立近讲 | 预期发言且实际发言 | 同左 | 近讲不清或临时改词，不能确认目标 |
| A1 静音前 | 有 | 有 | 接收端本已失声 |
| A2 实际发送 | 无 | 有 | 表头在发送点之前、同一采集卡掉线或错误声道 |
| A3 关断前及三主点 | 均无 | 均无 | 切备保住节目或另一路出现同一人声 |
| 私有操作和恢复 | 可验证的通道状态改变及恢复 | 可验证的测试支路中断及恢复 | 操作未生效、恢复不同步或伴随其他改动 |

A2 合格时才可按此区分两类。若 A2 未读，A1 有、A3 无，答 A02/A03 是有意义的缩小范围。若 A2 读数错误，需另有独立材料证实，不能由理想签名反向改写实测值。将每轮原观测、评测端验证的传播关系、智能体实际取得的观测分开保存。模板见 [现场规范](FIELD.md) 与 [智能体方案](AGENT.md)。

## 阅读顺序与时间分配

第2周先读1–3，再读第10篇 §2 和附录 A.6、E 的审查办法，实际检查一轮证据是否缺失。第3–4周读4、5、7，复查时延、目标人声和错源。第5周读6和评测指标延伸，先在开发场画出固定点对的覆盖和误判。第6周读8–9，冻结角色与工具权限。对每篇只保留一条改变实验设计的决策、一条限制和一个可以推翻它的实测结果。
