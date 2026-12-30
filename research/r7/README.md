# LiveAssist-RCA　8306 数据集建设入口

**当前为第2周，协议 r7.1，实验计划 v2.1。** 这是可执行的建设版本。尚未接收经过核验的真实事件，不能据此统计8306现场准确率。研究工具位于 research/r7，不改变线上程序、旧排程和模拟评分器。

| 要处理的事情 | 从这里开始 |
|---|---|
| 当天先导与不可补采字段 | [现场执行单、事件矩阵和数据字典](FIELD.md) · [空表](templates/) |
| 先读哪些论文 | [10篇精读路线、原文与采集改法](READING.md) |
| 直播 AI 诊断 | [工业与研究参照、三任务交叉检验、只读方案](AGENT.md) |
| 手动合码 | [本地合入脚本](merge-r7.sh)，使用方法见下文 |
| 研究安排与系统缺口 | [剩余七周计划](PLAN.md) |
| 哪些内容能采、谁能看 | [授权、隔离与发布](ACCESS.md) |
| 同类研究及发表边界 | [专项审查与相关工作](REVIEW.md) · [对照表](evidence/matrix.tsv) · [增量文献](evidence/increment.ris) |
| 追溯检索 | [源文件指纹](working/sources.tsv) · [重点复核](working/checks.tsv) · [请求日志](evidence/log.tsv) · [重排候选](evidence/queue.tsv) · [缺题名](evidence/missing.tsv) · [版本提示](working/overlap.tsv) |
| 看数据形态 | [模拟登记](examples/register/T9107.json) · [模拟真值](examples/private/T9107.json) · [预期质检](examples/expected_qc.json) |

## 从独立任务分支手动合入

在开发仓库根目录执行。只从 archive 内的独立任务副本运行脚本。默认对 feat_subnet_planning 预检，不合并。核对输出中的源、目标和提交号，确认和交付记录一致后才执行第二步。以下命令适用于当前 macOS 目录结构，需 Bash、Git 和 Python 3.11+。

```sh
r7="$PWD/archive/LiveAssistant-RCA-R7/research/r7/merge-r7.sh"
tip=$(git -C "$(dirname "$r7")" rev-parse HEAD)
bash "$r7" --check --expect "$tip"
```

第二步在同一终端执行。

```sh
bash "$r7" --apply --expect "$tip"
```

脚本只从本地任务仓库取指定提交，先留 backup/before-rca-r7- 开头的开发提交分支，再按历史快进或创建合并提交。备份只指向原提交，不含未提交文件。不推送、不清理、不自动暂存。暂存区非空、其他受跟踪改动（已有 Agent 二进制除外）、目标目录冲突或分支不符时停止。若异常先读 Git 状态，不做强制覆盖。执行成功后再次运行会提示已包含该提交。开发副本中合入后的脚本不再作为合入入口。

## 十分钟内离线演练

从任务副本根目录开始，使用 Python 3.11+ 标准库。以下命令不启动服务器、不接设备、不需要模型。临时目录只用于模拟，真实资料另用受控存储。模拟样例通过原 demo.trial 与 study.Writer 生成，其标签、时间和观测均由脚本设定。

```sh
cd research/r7
umask 077
work=$(mktemp -d)
python3 -B -m unittest -v
PYTHONHASHSEED=0 python3 -B make_example.py "$work/demo"
python3 -B event_qc.py receipt "$work/demo/archive"
python3 -B event_qc.py split "$work/demo/register"
python3 -B event_qc.py check "$work/demo/archive" "$work/demo/register" "$work/demo/private" > "$work/qc.json" || test "$?" = 2
diff -u examples/expected_qc.json "$work/qc.json"
python3 -B ../protocol.py plan "$work/neutral" "$work/operator"
python3 -B event_qc.py init "$work/neutral/schedule.json" "$work/registration" "$work/adjudication"
```

最后两步演示默认计划，生成20轮先导和72轮正式占位。**占位不代表已采集。** 正式工作中先检查已有排程，不覆盖、不重新抽签。若先导后缩减范围，将未执行轮保留在流转台账。重新运行示例需新目录。示例摘要取决于实际生成文件，使用本次生成的登记，不把仓库样例摘要复制到其他版本。

## 真实事件的操作顺序

1. 首先按 [FIELD](FIELD.md) 填好权限、路由和意图。保管人用既有中性排程初始化两套受控旁表，分别发放允许填写的部分。init 拒绝覆盖已有目录。采集和操作人员使用不同身份，真实签字凭证在另一授权区。
2. 按 [原采集手册](../EXPERIMENTS.md) 采录，区分设备端和媒体端原件。用 [assemble.py](../assemble.py) 在独立新目录归档。不得把新旁表塞回原 study.json 或作为 assemble 的 review，也不向现有真值表强塞新枚举。先导和正式事件不使用相同的归档目录。
3. 保管人在授权环境设置 SCHEDULE 为中性排程文件、REG 为受限登记目录、TRUTH 为另一受限裁决目录、ARCH 为某一轮已归档目录。按照下面的命令分阶段运行。receipt 校验各文件并给出 checksums.json 的摘要。第一次接收时与各节点原件清单交叉核查，独立签收后把摘要填入对应登记。复核时不得用重算结果覆盖原回执。
4. 复核员和保管人按 trial_id 填写实际数据。填好 material_group 与 lineage_id 后做 split。标注员分开填 observations.tsv，汇总后以 MARKS 指向该表。以相同 trial、点、指标与内容区间配对，first_pass 为1，裁决为0。相同标注人重复填同一首轮区间会报错。

```sh
python3 -B event_qc.py init "$SCHEDULE" "$REG" "$TRUTH"
python3 -B event_qc.py receipt "$ARCH"
python3 -B event_qc.py check "$ARCH" "$REG" "$TRUTH"
python3 -B event_qc.py split "$REG"
python3 -B agreement.py "$MARKS"
```

**返回值**　check 返回2表示有待核项或该轮属于模拟、先导、自然等独立组，不能自动纳入正式主表。结构损坏、外来文件、摘要不符或其他异常返回非零并报错。正常返回0仅表示已实现的检查通过。每轮均需人工验收，release_authorized 恒为 false。无归档的失败轮只填 flow 与裁决，不伪造空归档。受限日志不得回传推断端。

**工具边界**　check 面向完整取点标准，部分可用点、掉帧或缺少校准会提示保守复核。它检查归档内文件、部分真值键、主媒体声明、摘要和分组，不能代替媒体复听、节目意图、工单、隐私复核或逐段误差测量。truth 与 register 都不能直接提供给算法。split 按人工填写的同源组检查，无法自动识别改名素材。agreement 按标注人组合输出混淆矩阵，行列顺序见 annotators 和 labels。仅检查已提交窗口，双方都漏标需对照计划窗口清单。时间连续量另算误差。根因未决、被保护、未采和补采由保管人按任务选择可评价子集。

## 验收记录

2026-12-30，以开发提交 571871c 为基线。新增11项离线单元测试通过，覆盖模拟误入、摘要变更、混轮、目录越界、已知标签键、分组、时窗、声明边界、授权过期、独立复核和标注一致性。原40项科研测试通过，包括实际构建的 Go 媒体程序与 FFmpeg 测试图，均属软件验证。原测试曾提示未关闭 SQLite 连接的 ResourceWarning，未改动既有代码。现场设备、双机真实校时、浏览器、真实E1自动评分及发布授权均另验。
