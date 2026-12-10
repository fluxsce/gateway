#!/bin/bash
# 启停脚本共用函数。由 start.sh / stop.sh / restart.sh / status.sh / watch.sh source。
# 运行状态放在安装目录的 run/，不写 /var/run，因此不需要 root。

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    echo "请运行 start.sh、stop.sh、restart.sh 或 status.sh" >&2
    exit 1
fi

export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:${PATH:-}"

_GW_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
APP_DIR=$(cd "$_GW_DIR/../.." && pwd)
BIN="$APP_DIR/gateway"
CONFIG_DIR="${GATEWAY_CONFIG_DIR:-$APP_DIR/configs}"
RUN_DIR="$APP_DIR/run"
LOG_DIR="$APP_DIR/logs"
WATCH_LOG="$LOG_DIR/watch.log"
STDOUT_LOG="$LOG_DIR/stdout.log"
ENABLED="$RUN_DIR/enabled"
WATCH_PIDFILE="$RUN_DIR/watch.pid"
GATEWAY_PIDFILE="$RUN_DIR/gateway.pid"
RESTART_NOW="$RUN_DIR/restart-now"
WATCH_SH="$_GW_DIR/watch.sh"
START_SH="$_GW_DIR/start.sh"
# 写在 crontab 行尾。按安装目录区分，避免同一用户多套目录互相覆盖。
BOOT_MARKER="# gateway-boot:${APP_DIR}"
BOOT_LINE="@reboot /bin/bash $(printf '%q' "$START_SH") --from-boot ${BOOT_MARKER}"

HEALTH_URL=""
HEALTH_SCHEME="http"

ensure_dirs() {
    mkdir -p "$RUN_DIR" "$LOG_DIR" "$APP_DIR/scripts/data"
}

# 看门狗自己写的两份捕获日志上限。应用的 gateway.log 等由 logger.yaml 轮转，不在这里管。
LOG_MAX_BYTES="${GATEWAY_LOG_MAX_BYTES:-20971520}"
[[ "$LOG_MAX_BYTES" =~ ^[0-9]+$ ]] || LOG_MAX_BYTES=20971520

# gateway 和看门狗都用 >> 按追加打开。改名后旧描述符仍往原来的 inode 写，磁盘会继续涨。
# 只保留末尾一段再把原文件截成 0，已打开的 O_APPEND 下次写从新末尾开始。
cap_log_file() {
    local file=$1 max=${2:-$LOG_MAX_BYTES} sz tmp
    [[ -n "$file" && -f "$file" ]] || return 0
    is_number "$max" || max=20971520
    sz=$(wc -c < "$file" 2>/dev/null | tr -d ' ')
    is_number "$sz" || return 0
    (( sz <= max )) && return 0
    tmp="${file}.1.tmp"
    if tail -c "$max" "$file" > "$tmp" 2>/dev/null; then
        mv -f "$tmp" "${file}.1" 2>/dev/null || rm -f "$tmp"
    else
        rm -f "$tmp"
    fi
    : > "$file"
}

cap_captured_logs() {
    cap_log_file "$WATCH_LOG"
    cap_log_file "$STDOUT_LOG"
}

log_watch() {
    ensure_dirs
    cap_log_file "$WATCH_LOG"
    printf '%s %s\n' "$(date '+%Y-%m-%dT%H:%M:%S%z')" "$*" >> "$WATCH_LOG"
}

info() {
    log_watch "$*"
    if [[ "${GATEWAY_QUIET:-0}" != "1" ]]; then
        printf '%s\n' "$*"
    fi
}

die() {
    log_watch "错误: $*"
    printf '错误: %s\n' "$*" >&2
    exit 1
}

is_number() {
    [[ "${1:-}" =~ ^[0-9]+$ ]]
}

# stat 里进程名可能含空格，状态是 ") " 之后的第一个字段。Z 表示已退出还没被回收。
pid_state() {
    local line
    line=$(tr -d '\n' < "/proc/$1/stat" 2>/dev/null || true)
    [[ -n "$line" ]] || return 1
    line=${line##*) }
    printf '%s\n' "${line%% *}"
}

is_pid_alive() {
    local pid=$1 state
    is_number "$pid" || return 1
    kill -0 "$pid" 2>/dev/null || return 1
    state=$(pid_state "$pid" || true)
    # 僵尸进程 kill -0 仍会成功，但不能当作还在服务。
    [[ "$state" != "Z" ]]
}

bin_real() {
    if [[ -e "$BIN" ]]; then
        readlink -f "$BIN" 2>/dev/null || printf '%s\n' "$BIN"
    else
        printf '%s\n' "$BIN"
    fi
}

# /proc/pid/exe 在二进制被覆盖后会带 " (deleted)"，升级前没停掉的旧进程也要认出来。
is_gateway_pid() {
    local pid=$1 exe real
    is_pid_alive "$pid" || return 1
    exe=$(readlink -f "/proc/$pid/exe" 2>/dev/null || true)
    exe=${exe% (deleted)}
    [[ -n "$exe" ]] || return 1
    real=$(bin_real)
    [[ "$exe" == "$real" || "$exe" == "$BIN" ]]
}

is_watch_pid() {
    local pid=$1 cmd
    is_pid_alive "$pid" || return 1
    cmd=$(tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null || true)
    [[ "$cmd" == *"$WATCH_SH"* ]]
}

find_gateway_pids() {
    local d pid exe real
    real=$(bin_real)
    for d in /proc/[0-9]*; do
        [[ -d "$d" ]] || continue
        pid=${d##*/}
        exe=$(readlink -f "$d/exe" 2>/dev/null || true)
        exe=${exe% (deleted)}
        if [[ -n "$exe" && ( "$exe" == "$real" || "$exe" == "$BIN" ) ]]; then
            printf '%s\n' "$pid"
        fi
    done
}

watch_pid() {
    local pid=""
    if [[ -f "$WATCH_PIDFILE" ]]; then
        pid=$(tr -d '[:space:]' < "$WATCH_PIDFILE" 2>/dev/null || true)
        if is_watch_pid "$pid"; then
            printf '%s\n' "$pid"
            return 0
        fi
    fi
    local d cmd
    for d in /proc/[0-9]*; do
        [[ -d "$d" ]] || continue
        pid=${d##*/}
        cmd=$(tr '\0' ' ' < "$d/cmdline" 2>/dev/null || true)
        if [[ "$cmd" == *"$WATCH_SH"* ]]; then
            printf '%s\n' "$pid"
            return 0
        fi
    done
    return 1
}

watch_running() {
    watch_pid >/dev/null 2>&1
}

gateway_pid() {
    local pid=""
    if [[ -f "$GATEWAY_PIDFILE" ]]; then
        pid=$(tr -d '[:space:]' < "$GATEWAY_PIDFILE" 2>/dev/null || true)
        if is_gateway_pid "$pid"; then
            printf '%s\n' "$pid"
            return 0
        fi
    fi
    find_gateway_pids | head -n 1
}

# 只杀确认仍是本安装目录 gateway 的进程，避免 pid 被系统复用后误杀。
kill_gateway_pid() {
    local pid=$1 i
    is_gateway_pid "$pid" || return 0
    kill -TERM "$pid" 2>/dev/null || true
    for ((i = 0; i < 30; i++)); do
        is_gateway_pid "$pid" || return 0
        sleep 1
    done
    if is_gateway_pid "$pid"; then
        kill -KILL "$pid" 2>/dev/null || true
    fi
}

kill_all_gateway() {
    local pid
    while read -r pid; do
        [[ -n "$pid" ]] || continue
        kill_gateway_pid "$pid"
    done < <(find_gateway_pids)
}

# 从 configs/web.yaml 读控制台端口。探活打在控制面，不依赖网关实例是否听上。
resolve_health_url() {
    if [[ -n "${GATEWAY_HEALTH_URL:-}" ]]; then
        HEALTH_URL="$GATEWAY_HEALTH_URL"
        case "$HEALTH_URL" in
            https://*) HEALTH_SCHEME="https" ;;
            *) HEALTH_SCHEME="http" ;;
        esac
        return 0
    fi
    local port="12003" path="/health" https="false" file="$CONFIG_DIR/web.yaml"
    if [[ -f "$file" ]]; then
        port=$(awk '
            /^web:[[:space:]]*(#.*)?$/ { web=1; next }
            web && /^[^[:space:]#]/ { exit }
            web && /^[[:space:]]+port:[[:space:]]*/ {
                line=$0
                sub(/#.*/, "", line)
                sub(/^[[:space:]]+port:[[:space:]]*/, "", line)
                gsub(/[[:space:]"]/, "", line)
                print line
                exit
            }
        ' "$file")
        https=$(awk '
            /^web:[[:space:]]*(#.*)?$/ { web=1; next }
            web && /^[^[:space:]#]/ { exit }
            web && /^[[:space:]]+enable_https:[[:space:]]*/ {
                line=$0
                sub(/#.*/, "", line)
                sub(/^[[:space:]]+enable_https:[[:space:]]*/, "", line)
                gsub(/[[:space:]"]/, "", line)
                print line
                exit
            }
        ' "$file")
        path=$(awk '
            /^web:[[:space:]]*(#.*)?$/ { web=1; next }
            web && /^[^[:space:]#]/ { exit }
            web && /^[[:space:]]+health:[[:space:]]*(#.*)?$/ { health=1; next }
            web && health && /^[[:space:]]+path:[[:space:]]*/ {
                line=$0
                sub(/#.*/, "", line)
                sub(/^[[:space:]]+path:[[:space:]]*/, "", line)
                gsub(/[[:space:]"]/, "", line)
                print line
                exit
            }
            web && health && /^  [^ ]/ { exit }
        ' "$file")
    fi
    [[ -n "$port" ]] || port="12003"
    [[ -n "$path" ]] || path="/health"
    [[ "$path" == /* ]] || path="/$path"
    if [[ "$https" == "true" || "$https" == "yes" ]]; then
        HEALTH_SCHEME="https"
    else
        HEALTH_SCHEME="http"
    fi
    HEALTH_URL="${HEALTH_SCHEME}://127.0.0.1:${port}${path}"
}

# 0 通，1 失败，2 没有 curl/wget 或调用方关闭了探活。
health_ok() {
    [[ "${GATEWAY_HEALTH:-1}" == "0" ]] && return 2
    [[ -n "$HEALTH_URL" ]] || resolve_health_url
    if command -v curl >/dev/null 2>&1; then
        if [[ "$HEALTH_SCHEME" == "https" ]]; then
            # 本机探活，证书常常是自签的，校验失败不代表进程挂了。
            curl -fsS -k --max-time 3 "$HEALTH_URL" >/dev/null 2>&1
        else
            curl -fsS --max-time 3 "$HEALTH_URL" >/dev/null 2>&1
        fi
        return $?
    fi
    if command -v wget >/dev/null 2>&1; then
        if [[ "$HEALTH_SCHEME" == "https" ]]; then
            wget -q -O /dev/null -T 3 --no-check-certificate "$HEALTH_URL"
        else
            wget -q -O /dev/null -T 3 "$HEALTH_URL"
        fi
        return $?
    fi
    return 2
}

install_boot() {
    command -v crontab >/dev/null 2>&1 || return 1
    local current filtered
    current=$(crontab -l 2>/dev/null || true)
    filtered=$(printf '%s\n' "$current" | grep -v -F "$BOOT_MARKER" | grep -v '^[[:space:]]*$' || true)
    {
        [[ -n "$filtered" ]] && printf '%s\n' "$filtered"
        printf '%s\n' "$BOOT_LINE"
    } | crontab -
}

remove_boot() {
    command -v crontab >/dev/null 2>&1 || return 0
    local current filtered
    current=$(crontab -l 2>/dev/null || true)
    if ! printf '%s\n' "$current" | grep -F "$BOOT_MARKER" >/dev/null 2>&1; then
        return 0
    fi
    filtered=$(printf '%s\n' "$current" | grep -v -F "$BOOT_MARKER" | grep -v '^[[:space:]]*$' || true)
    if [[ -n "$filtered" ]]; then
        printf '%s\n' "$filtered" | crontab -
    else
        crontab -r 2>/dev/null || true
    fi
}

boot_installed() {
    command -v crontab >/dev/null 2>&1 || return 1
    crontab -l 2>/dev/null | grep -F "$BOOT_MARKER" >/dev/null 2>&1
}

require_linux() {
    [[ "$(uname -s 2>/dev/null)" == "Linux" ]] || die "这组脚本只适用于 Linux。Windows 请用 scripts/deploy/install-service.cmd"
}

require_bin() {
    [[ -f "$BIN" ]] || die "找不到 $BIN 。请在已解压的安装目录里运行，或先编译出 gateway"
    [[ -x "$BIN" ]] || die "没有执行权限: $BIN （chmod +x '$BIN'）"
}
