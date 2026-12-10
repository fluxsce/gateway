#!/bin/bash
# 停止看门狗和 gateway。不需要 root。
#
# 先删 run/enabled，再停看门狗。顺序不能反：看门狗还在时，只杀 gateway 会被立刻拉起。
# 开机 crontab 保留。没有 enabled 时，机器重启后的 --from-boot 不会把进程再拉起来。
# 连开机任务一起删掉：start.sh --uninstall-boot

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/gw-common.sh"

usage() {
    sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'
}

require_linux

case "${1:-}" in
    -h|--help)
        usage
        exit 0
        ;;
    "")
        ;;
    *)
        usage >&2
        exit 1
        ;;
esac

ensure_dirs
rm -f "$ENABLED" "$RESTART_NOW"

wpid=$(watch_pid || true)
if [[ -n "$wpid" ]]; then
    kill -TERM "$wpid" 2>/dev/null || true
    for ((i = 0; i < 40; i++)); do
        is_watch_pid "$wpid" || break
        sleep 1
    done
    if is_watch_pid "$wpid"; then
        kill -KILL "$wpid" 2>/dev/null || true
    fi
fi

# 看门狗若是被 kill -9 打掉的，gateway 会变成孤儿，这里按安装目录里的二进制清掉。
kill_all_gateway

rm -f "$WATCH_PIDFILE" "$GATEWAY_PIDFILE"
if [[ -d "$RUN_DIR/watch.lock.d" ]]; then
    rm -rf "$RUN_DIR/watch.lock.d"
fi

info "gateway 已停止。开机任务仍在；下次开机不会启动，直到再次执行 start.sh"
