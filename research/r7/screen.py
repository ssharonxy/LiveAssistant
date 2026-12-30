"""Run from research/r7 with the v6 directory as argument. No external requests."""
import csv
import re
import sys
from pathlib import Path
from collections import Counter

root=Path(sys.argv[1])
out=Path(sys.argv[2])
out.mkdir(exist_ok=True, parents=True)


def read(name):
    with (root/name).open(encoding="utf-8-sig") as f:
        return list(csv.reader(f,delimiter="\t"))[1:]


entries=read("筛选分层.tsv")
abstracts={row[0]:row[-1] for row in read("去重候选.tsv")}
assert len(entries)==len(abstracts)==2229
with (Path(__file__).parent/"working/overlap.tsv").open() as f:
    seen={r["归并键"]:r["合并库ID"] for r in csv.DictReader(f,delimiter="\t")}

media=r"演播|直播|播出|音频链路|调音|电视台|音视频|广电|广播电视|多机位|broadcast|live.stream|live video|studio|media over ip|st 2110|video stream"
fault=r"异常|故障|告警|声源|音频监测|预警|冗余|应急|监控|失锁|漏播|错播|fault|outage|failure|impairment|diagnos|alarm|root cause|anomal"
resource=r"数据集|样本|注入|标注|实测|真实|实机|工单|时序|多源|多点|基准|现场|dataset|corpus|benchmark|injection|ground.truth|testbed|multi.point|monitoring point"
known={"一种演播室视景智能控制播出系统及方法":"R711","10.16311/j.audioe.2026.07.052":"R712",
       "10.12071/ccatv.2022-08-006":"R713","基于数据融合的电视监测平台构建":"R714",
       "10.5281/zenodo.7124889":"R715","10.5281/zenodo.7124890":"R715",
       "10.5281/zenodo.7124944":"R716","10.5281/zenodo.7124945":"R716",
       "10.3390/app11020669":"R702","10.1145/2037296.2037320":"R701",
       "10.16280/j.videoe.2026.08.005":"R703","10.16280/j.videoe.2026.05.067":"R704",
       "构建演播室监控系统的技术策略":"R705"}
rows=[]
for group,code,title,year,key,pos,url in entries:
    x=title+" "+abstracts[key]
    hits=[name for name,pattern in (("领域",media),("故障",fault),("证据",resource)) if re.search(pattern,x,re.I)]
    if code:
        action="已入重点"
    elif key in seen:
        action="核对版本"
    elif key in known:
        action="本轮判读"
    elif not title:
        action="缺题名单列"
    elif "领域" in hits and "故障" in hits:
        action="优先取全文" if "证据" in hits else "补摘要"
    elif group.startswith("交叉") or len(hits)>=2:
        action="保留相邻"
    else:
        action="一般待抽查"
    rows.append([action,group,code or seen.get(key) or known.get(key),"+".join(hits),title,key,pos,url])
print(Counter(x[0] for x in rows))
with (out/"queue.tsv").open("w",encoding="utf8") as f:
    writer=csv.writer(f,delimiter="\t",lineterminator="\n")
    writer.writerow("处置 原层 编号 匹配词组 题名 归并键 原位置 入口".split())
    writer.writerows(sorted(rows,key=lambda r:(r[0],r[4])))
