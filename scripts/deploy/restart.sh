#!/bin/bash
# 重启 gateway，看门狗保持运行。不需要 root。
# 看门狗没在跑时会先拉起。不重复改 crontab；run/enabled 会写上，开机任务若已安装则继续有效。

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/gw-common.sh"

usage() {
    sed -n '2,4p' "$0" | sed 's/^# \{0,1\}//'
}

is_old_pid() {
    local pid=$1 old
    [[ -n "${old_pids:-}" ]] || return 1
    while read -r old; do
        [[ "$old" == "$pid" ]] && return 0
    done <<< "$old_pids"
    return 1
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
require_bin
touch "$ENABLED"

# 先记下旧进程。看门狗拉起新进程之后，只能等新 pid，不能把新的也杀掉。
old_pids=$(find_gateway_pids || true)

if ! watch_running; then
    if command -v setsid >/dev/null 2>&1; then
        setsid /bin/bash "$WATCH_SH" >>"$WATCH_LOG" 2>&1 < /dev/null &
    else
        nohup /bin/bash "$WATCH_SH" >>"$WATCH_LOG" 2>&1 < /dev/null &
    fi
    for ((i = 0; i < 25; i++)); do
        watch_running && break
        sleep 0.2
    done
    watch_running || die "看门狗没有起来，请查看 $WATCH_LOG"
fi

if [[ -n "$old_pids" ]]; then
    # 让看门狗跳过退避。文件要在发信号之前写好。
    touch "$RESTART_NOW"
    while read -r pid; do
        [[ -n "$pid" ]] || continue
        kill -TERM "$pid" 2>/dev/null || true
    done <<< "$old_pids"
    wpid=$(watch_pid || true)
    [[ -n "$wpid" ]] && kill -USR1 "$wpid" 2>/dev/null || true
fi

for ((i = 0; i < 90; i++)); do
    found=$(find_gateway_pids || true)
    new_pid=""
    if [[ -n "$found" ]]; then
        while read -r pid; do
            [[ -n "$pid" ]] || continue
            if ! is_old_pid "$pid"; then
                new_pid=$pid
                break
            fi
        done <<< "$found"
    fi
    if [[ -n "$new_pid" ]]; then
        rm -f "$RESTART_NOW"
        info "gateway 已重启 (pid ${new_pid})"
        exit 0
    fi
    # 优雅退出超过 30 秒仍是旧进程，强制结束后交给看门狗拉起。
    if (( i == 30 )) && [[ -n "$old_pids" ]]; then
        while read -r pid; do
            [[ -n "$pid" ]] && is_gateway_pid "$pid" && kill -KILL "$pid" 2>/dev/null || true
        done <<< "$old_pids"
        wpid=$(watch_pid || true)
        [[ -n "$wpid" ]] && kill -USR1 "$wpid" 2>/dev/null || true
    fi
    sleep 1
done

die "重启超时，请查看 $WATCH_LOG"
