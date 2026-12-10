#!/bin/bash
# 看门狗。不要直接拿它当启停命令，用同目录的 start.sh / stop.sh / restart.sh。
#
# 两件事：
# 1. gateway 进程退出，或控制台探活连续失败，就再拉起。
# 2. 自己挂了或机器重启后，要靠 start.sh 写入的用户 crontab @reboot 再把本脚本拉起来。
#    只靠 nohup 的话，服务器一重启看门狗就不在了，应用挂了没有人发现。
# stop.sh 会删掉 run/enabled。开机时没有这个文件就不要把已经停掉的进程再拉起来。

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/gw-common.sh"

stopping=0
SLEEP_PID=
GWPID=
delay="${GATEWAY_RESTART_DELAY:-3}"
max_delay="${GATEWAY_RESTART_DELAY_MAX:-60}"
grace="${GATEWAY_HEALTH_GRACE:-45}"
interval="${GATEWAY_HEALTH_INTERVAL:-5}"
fail_limit="${GATEWAY_HEALTH_FAILS:-6}"
is_number "$delay" || delay=3
is_number "$max_delay" || max_delay=60
is_number "$grace" || grace=45
is_number "$interval" || interval=5
is_number "$fail_limit" || fail_limit=6
(( fail_limit < 1 )) && fail_limit=1
(( interval < 1 )) && interval=1

LOCK_MODE=""

release_lock() {
    if [[ "$LOCK_MODE" == "mkdir" ]]; then
        rm -rf "$RUN_DIR/watch.lock.d"
    fi
}

acquire_lock() {
    ensure_dirs
    if command -v flock >/dev/null 2>&1; then
        exec 9>"$RUN_DIR/watch.lock"
        if ! flock -n 9; then
            log_watch "看门狗已在运行，本次退出"
            exit 0
        fi
        LOCK_MODE="flock"
        return 0
    fi
    if ! mkdir "$RUN_DIR/watch.lock.d" 2>/dev/null; then
        local other
        other=$(tr -d '[:space:]' < "$RUN_DIR/watch.lock.d/pid" 2>/dev/null || true)
        if is_watch_pid "$other"; then
            log_watch "看门狗已在运行 pid=$other，本次退出"
            exit 0
        fi
        rm -rf "$RUN_DIR/watch.lock.d"
        mkdir "$RUN_DIR/watch.lock.d" || exit 1
    fi
    echo $$ > "$RUN_DIR/watch.lock.d/pid"
    LOCK_MODE="mkdir"
}

sleep_interruptible() {
    local sec=$1 left rc
    is_number "$sec" || return 0
    (( sec <= 0 )) && return 0
    left=$sec
    # 按秒醒来截断捕获日志。一次睡满整个退避周期的话，stderr 狂打会在醒来前写满磁盘。
    while (( left > 0 && stopping == 0 )); do
        cap_captured_logs
        sleep 1 &
        SLEEP_PID=$!
        wait "$SLEEP_PID" 2>/dev/null
        rc=$?
        SLEEP_PID=
        (( rc != 0 )) && return 0
        left=$((left - 1))
    done
}

stop_child() {
    [[ -n "${GWPID:-}" ]] && kill_gateway_pid "$GWPID"
    GWPID=
}

on_term() {
    stopping=1
    [[ -n "${SLEEP_PID:-}" ]] && kill "$SLEEP_PID" 2>/dev/null || true
    log_watch "看门狗收到停止信号"
    stop_child
    rm -f "$WATCH_PIDFILE" "$GATEWAY_PIDFILE"
    release_lock
    exit 0
}

# restart.sh 用 USR1 打断退避睡眠，避免重启要等满一个退避周期。
on_usr1() {
    [[ -n "${SLEEP_PID:-}" ]] && kill "$SLEEP_PID" 2>/dev/null || true
}

trap on_term TERM INT
trap on_usr1 USR1

acquire_lock
ensure_dirs
resolve_health_url
echo $$ > "$WATCH_PIDFILE"
cap_captured_logs
log_watch "看门狗启动 pid=$$ health=${HEALTH_URL}"
if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
    log_watch "未找到 curl 或 wget，只按进程是否还在看护，探活失败发现不了"
fi

# 上一轮退出的子进程如果还没 wait，会占着 pid 表项。先收回再决定要不要新拉起。
reap_zombies() {
    local cfile="/proc/$$/task/$$/children" pid state
    [[ -r "$cfile" ]] || return 0
    for pid in $(<"$cfile"); do
        state=$(pid_state "$pid" || true)
        if [[ "$state" == "Z" ]]; then
            wait "$pid" 2>/dev/null || true
        fi
    done
}

start_child() {
    cd "$APP_DIR" || return 1
    # 在当前 shell 里后台启动，看门狗才是父进程，wait 才能收回退出状态。
    # 不能放进 $(...) ：子 shell 一结束，gateway 会被过继，退出码就丢了。
    # 工作目录必须是安装根，配置里的 ./logs、./scripts/data 都相对这里。
    nohup "$BIN" --service --config="$CONFIG_DIR" >>"$STDOUT_LOG" 2>&1 < /dev/null &
}

# 进程还在但探活连续失败时杀掉，让外层循环重新拉起。
# 刚启动的一段不计入失败，避免控制台还没听上就被杀掉。
monitor_child() {
    local pid=$1 started=$2 fail=0 now elapsed rc
    while is_gateway_pid "$pid"; do
        (( stopping )) && return 0
        [[ -f "$ENABLED" ]] || return 0
        sleep_interruptible "$interval"
        (( stopping )) && return 0
        is_gateway_pid "$pid" || return 0
        [[ -f "$ENABLED" ]] || return 0
        now=$(date +%s)
        elapsed=$((now - started))
        (( elapsed < grace )) && continue
        health_ok
        rc=$?
        if (( rc == 2 )); then
            continue
        fi
        if (( rc == 0 )); then
            fail=0
            if (( elapsed > 60 )); then
                delay="${GATEWAY_RESTART_DELAY:-3}"
                is_number "$delay" || delay=3
            fi
            continue
        fi
        fail=$((fail + 1))
        log_watch "探活失败 ${fail}/${fail_limit} ${HEALTH_URL}"
        if (( fail >= fail_limit )); then
            log_watch "探活连续失败，结束进程 ${pid} 后重新拉起"
            kill_gateway_pid "$pid"
            return 0
        fi
    done
}

while [[ -f "$ENABLED" && "$stopping" -eq 0 ]]; do
    reap_zombies
    born=$(date +%s)
    GWPID=$(find_gateway_pids | head -n 1 || true)
    if [[ -z "$GWPID" ]]; then
        [[ -x "$BIN" ]] || {
            log_watch "找不到可执行文件 $BIN，${delay}s 后重试"
            sleep_interruptible "$delay"
            continue
        }
        start_child || {
            log_watch "启动 gateway 失败，${delay}s 后重试"
            sleep_interruptible "$delay"
            continue
        }
        GWPID=$!
        log_watch "启动 gateway pid=${GWPID}"
    else
        extra=$(find_gateway_pids | wc -l | tr -d ' ')
        if [[ "${extra:-1}" != "1" ]]; then
            log_watch "发现多个 gateway 进程，只看护 pid=${GWPID}"
        else
            log_watch "接管已在运行的 gateway pid=${GWPID}"
        fi
    fi
    echo "$GWPID" > "$GATEWAY_PIDFILE"
    monitor_child "$GWPID" "$born"
    # 进程还活着时不能 wait，否则 stop 去掉 enabled 后会卡在这里。
    if is_gateway_pid "$GWPID"; then
        code=0
    else
        wait "$GWPID" 2>/dev/null
        code=$?
    fi
    rm -f "$GATEWAY_PIDFILE"
    [[ -f "$ENABLED" && "$stopping" -eq 0 ]] || break
    if [[ -f "$RESTART_NOW" ]]; then
        rm -f "$RESTART_NOW"
        log_watch "gateway pid=${GWPID} 退出(code=${code})，按重启请求立即拉起"
        delay="${GATEWAY_RESTART_DELAY:-3}"
        is_number "$delay" || delay=3
        continue
    fi
    ran=$(( $(date +%s) - born ))
    if (( ran < 60 )); then
        delay=$((delay * 2))
        (( delay > max_delay )) && delay=$max_delay
    else
        delay="${GATEWAY_RESTART_DELAY:-3}"
        is_number "$delay" || delay=3
    fi
    log_watch "gateway pid=${GWPID} 退出(code=${code})，${delay}s 后拉起"
    sleep_interruptible "$delay"
done

if [[ ! -f "$ENABLED" ]]; then
    log_watch "启用标记已去掉，停止 gateway"
    kill_all_gateway
fi
log_watch "看门狗退出"
rm -f "$WATCH_PIDFILE" "$GATEWAY_PIDFILE"
release_lock
exit 0
