#!/bin/bash
# Run from the independent task checkout. The default only checks.
set -euo pipefail
fail() { printf '停止：%s\n' "$*" >&2; exit 1; }
usage() {
  echo '用法：bash merge-r7.sh [--check|--apply] [--target 开发仓库根目录] [--expect 任务提交号]'
}
mode=check
expect=
source_root=$(cd "$(dirname "$0")/../.." && pwd -P)
target_path="$source_root/../.."
while [ "$#" -gt 0 ]; do
  case "$1" in
    --check) mode=check ;;
    --apply) mode=apply ;;
    --target) [ "$#" -ge 2 ] || fail '缺少目标目录'; target_path=$2; shift ;;
    --expect) [ "$#" -ge 2 ] || fail '缺少提交号'; expect=$2; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
  shift
done
for var in GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY; do
  [ -z "${!var:-}" ] || fail "请先退出设置了 $var 的 Git 环境"
done
target_root=$(cd "$target_path" && pwd -P) || fail '开发目录不可访问'
[ "$source_root" != "$target_root" ] || fail '源和目标必须是两个 Git 副本'
src() { git --no-optional-locks -C "$source_root" "$@"; }
dst() { git --no-optional-locks -C "$target_root" "$@"; }
base=571871c36af640cbb08321de7e4b1330031ea25d
branch=research/liveassist-rca-r7
target_branch=feat_subnet_planning
[ "$(src rev-parse --show-toplevel)" = "$source_root" ] || fail '请使用任务仓库中的脚本'
[ "$(dst rev-parse --show-toplevel)" = "$target_root" ] || fail '目标须为开发仓库根目录'
[ "$(src branch --show-current)" = "$branch" ] || fail "源分支应为 $branch"
[ "$(dst branch --show-current)" = "$target_branch" ] || fail "请先核对目标分支，应为 $target_branch"
tip=$(src rev-parse --verify HEAD)
start=$(dst rev-parse --verify HEAD)
if [ -n "$expect" ]; then
  [[ "$expect" =~ ^[0-9a-f]{7,40}$ ]] && [[ "$tip" == "$expect"* ]] || fail '任务分支与指定提交号不符'
fi
printf '任务 %s  %s\n开发 %s  %s\n' "$source_root" "$tip" "$target_root" "$start"
src merge-base --is-ancestor "$base" "$tip" || fail '源分支未继承指定基线'
dst merge-base --is-ancestor "$base" "$start" || fail '目标缺少 571871c 基线，请先核实开发历史'
if dst cat-file -e "$tip^{commit}" 2>/dev/null && dst merge-base --is-ancestor "$tip" "$start"; then
  echo '目标已包含任务提交，无需重复合入。'; exit 0
fi
[ "$tip" != "$base" ] || fail '没有新增提交'
state=$(src status --porcelain --untracked-files=normal)
[ -z "$state" ] || fail '任务仓库有未提交文件'
src diff --check "$base" "$tip"
src diff --quiet "$base" "$tip" -- . ':(exclude)research/r7/**' || fail '发现 research/r7 之外的改动'
src cat-file -e "$tip:research/r7/merge-r7.sh" || fail '任务提交缺少合入脚本'
[ -z "$(src rev-list --merges "$base..$tip")" ] || fail '源分支含未审查的合并历史'
for rev in $(src rev-list "$base..$tip"); do
  src diff --quiet "$rev^" "$rev" -- . ':(exclude)research/r7/**' || fail "$rev 含范围外改动"
done
check_target() {
  [ "$(dst branch --show-current)" = "$target_branch" ] && [ "$(dst rev-parse HEAD)" = "$start" ] || fail '检查期间目标分支发生变动'
  for marker in MERGE_HEAD CHERRY_PICK_HEAD REVERT_HEAD rebase-merge rebase-apply sequencer BISECT_START; do
    [ ! -e "$(dst rev-parse --path-format=absolute --git-path "$marker")" ] || fail "目标存在未完成操作 $marker"
  done
  dst diff --cached --quiet || fail '暂存区有改动，请先自行处理'
  dst diff --quiet -- . ':(exclude)network-agent/dist/LiveAssistantAgent' || fail '存在其他未提交的跟踪文件改动'
  [ ! -L "$target_root/research" ] && [ ! -e "$target_root/research/r7" ] && [ ! -L "$target_root/research/r7" ] || fail '目标 research/r7 已存在或为链接，请先核对'
  dst diff --quiet "$base" HEAD -- research/r7 || fail '目标已独立改动 research/r7'
}
check_target
echo '开发副本现有改动（不会自动清理、暂存或提交）：'
dst status -sb
src diff --stat "$base" "$tip" | tail -n 1
(cd "$source_root/research/r7" && python3 -B -c 'import sys; sys.exit(sys.version_info < (3,11))' && python3 -B -m unittest) || fail '需要 Python 3.11+，且任务测试必须通过'
if [ "$mode" != apply ]; then
  echo '预检通过，未合入。确认上面的任务提交号后加 --apply 执行。'; exit 0
fi
[ "$(src rev-parse HEAD)" = "$tip" ] || fail '源分支已变动'
dst fetch --no-tags --no-write-fetch-head --no-recurse-submodules "$source_root" "$tip"
check_target
backup="backup/before-rca-r7-$(date +%Y%m%d-%H%M%S)-${start:0:8}"
dst branch "$backup" "$start"
echo "已保留原提交分支 ${backup}（不包含未提交内容）"
if dst merge-base --is-ancestor "$start" "$tip"; then
  dst merge --ff-only "$tip"
else
  dst merge --no-ff --no-edit -m "合入 LiveAssist-RCA 第七轮数据建设与调研 $tip" "$tip"
fi
dst merge-base --is-ancestor "$tip" HEAD || fail '合入历史核验失败'
dst diff --quiet "$tip" HEAD -- research/r7 || fail '合入后任务内容不一致'
dst diff --quiet "$start" HEAD -- . ':(exclude)research/r7/**' || fail '合入后发现范围外改动'
dst status -sb
echo "本地合入成功，未推送。合入后提交 $(dst rev-parse HEAD)"
