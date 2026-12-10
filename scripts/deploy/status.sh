#!/bin/bash
# 查看看门狗、gateway 进程和开机任务。不需要 root。

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/gw-common.sh"

require_linux
resolve_health_url

if [[ -f "$ENABLED" ]]; then
    printf '启用标记: 有 (%s)\n' "$ENABLED"
else
    printf '启用标记: 无（已停止；机器重启后也不会自动启动）\n'
fi

wpid=$(watch_pid || true)
if [[ -n "$wpid" ]]; then
    printf '看门狗: 运行中 pid=%s\n' "$wpid"
else
    printf '看门狗: 未运行（应用若此时挂了，要等下次 start.sh 或开机任务）\n'
fi

gpid=$(gateway_pid || true)
if [[ -n "$gpid" ]]; then
    printf 'gateway: 运行中 pid=%s\n' "$gpid"
else
    printf 'gateway: 未运行\n'
fi

if [[ "${GATEWAY_HEALTH:-1}" == "0" ]]; then
    printf '探活: 已关闭\n'
elif [[ -n "$gpid" ]]; then
    if health_ok; then
        printf '探活: 通过 %s\n' "$HEALTH_URL"
    else
        rc=$?
        if (( rc == 2 )); then
            printf '探活: 无 curl/wget，未检查 %s\n' "$HEALTH_URL"
        else
            printf '探活: 失败 %s\n' "$HEALTH_URL"
        fi
    fi
else
    printf '探活: 未检查（进程未运行）地址 %s\n' "$HEALTH_URL"
fi

if boot_installed; then
    printf '开机拉起: 已写入当前用户 crontab\n'
else
    printf '开机拉起: 未安装。执行 start.sh 会写入；否则服务器重启后看门狗不会起来\n'
fi

if [[ -f "$WATCH_LOG" ]]; then
    printf '最近看门日志 (%s):\n' "$WATCH_LOG"
    tail -n 5 "$WATCH_LOG"
fi
