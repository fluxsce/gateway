#!/bin/bash
# 后台启动 gateway，并拉起看门狗。不需要 root。
#
# 看门狗负责两件事：进程退出或探活连续失败后再拉起；机器重启后由当前用户的
# crontab @reboot 把看门狗再拉起来。只 nohup 的话，服务器重启后看门狗不在，
# 应用挂了没有人发现。
#
# logs/watch.log 和 logs/stdout.log 默认各保留 20MB，超出只留末尾到对应的 .1 再截断原文件。
# 环境变量 GATEWAY_LOG_MAX_BYTES 可改这个上限。应用自己的 gateway.log 等仍由 logger.yaml 轮转。
#
# 用法:
#   start.sh                 启动，并写入当前用户 crontab（开机拉起）
#   start.sh --no-boot       只启动，不改 crontab
#   start.sh --from-boot     开机任务调用。没有 run/enabled 则什么都不做
#   start.sh --uninstall-boot  删掉本安装目录的开机任务，不停止进程

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/gw-common.sh"

launch_watch() {
    if watch_running; then
        info "看门狗已在运行 (pid $(watch_pid))"
        return 0
    fi
    require_bin
    ensure_dirs
    # setsid 使看门狗脱离当前终端会话，退出 SSH 后不会跟着被挂断。
    if command -v setsid >/dev/null 2>&1; then
        setsid /bin/bash "$WATCH_SH" >>"$WATCH_LOG" 2>&1 < /dev/null &
    else
        nohup /bin/bash "$WATCH_SH" >>"$WATCH_LOG" 2>&1 < /dev/null &
    fi
    local i
    for ((i = 0; i < 25; i++)); do
        if watch_running; then
            info "看门狗已启动 (pid $(watch_pid))"
            return 0
        fi
        sleep 0.2
    done
    die "看门狗没有起来，请查看 $WATCH_LOG"
}

install_boot_or_warn() {
    if install_boot; then
        info "已写入当前用户 crontab，机器重启后会拉起看门狗"
        return 0
    fi
    info "警告: 未能写入 crontab。机器重启后看门狗不会起来，应用挂了将无人发现"
    info "可手动添加: ${BOOT_LINE}"
    return 0
}

usage() {
    sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
}

require_linux

case "${1:-}" in
    -h|--help)
        usage
        exit 0
        ;;
    --uninstall-boot)
        remove_boot
        info "已删除本目录的开机任务（进程未停止）"
        exit 0
        ;;
    --from-boot)
        export GATEWAY_QUIET=1
        [[ -f "$ENABLED" ]] || {
            log_watch "开机检查：未启用（没有 run/enabled），不启动"
            exit 0
        }
        ensure_dirs
        launch_watch
        exit 0
        ;;
    --no-boot)
        ensure_dirs
        touch "$ENABLED"
        launch_watch
        ;;
    "")
        ensure_dirs
        touch "$ENABLED"
        install_boot_or_warn
        launch_watch
        ;;
    *)
        usage >&2
        exit 1
        ;;
esac

resolve_health_url
gpid=$(gateway_pid || true)
if [[ -n "$gpid" ]]; then
    info "gateway 已在运行 (pid ${gpid})，探活 ${HEALTH_URL}"
else
    info "gateway 由看门狗拉起中，探活 ${HEALTH_URL}，日志 $LOG_DIR"
fi
