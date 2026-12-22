#!/bin/bash
# Gateway Linux 非容器化升级脚本
# 停服 → 备份 configs → 解压覆盖 → 还原 configs → 修正属主 → 启服
# 支持 systemd（install-service-linux.sh）与看门狗（start.sh / stop.sh）两种部署。
#
# 用法:
#   sudo bash upgrade-service-linux.sh /path/to/gateway-linux-amd64-x.y.z.tar.gz
#   sudo bash upgrade-service-linux.sh -d /opt/gateway package.tar.gz
#
# 首次从旧版本升级、本机还没有本脚本时，可先从新包抽出再执行:
#   tar -xzf gateway-linux-amd64-x.y.z.tar.gz gateway/scripts/deploy/upgrade-service-linux.sh
#   sudo bash gateway/scripts/deploy/upgrade-service-linux.sh gateway-linux-amd64-x.y.z.tar.gz

set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

SERVICE_NAME="gateway"
SERVICE_USER="gateway"
SERVICE_GROUP="gateway"
INSTALL_DIR="/opt/gateway"
ARCHIVE=""
NO_START=false
ASSUME_YES=false
RESTORE_CONFIGS=true
RUNTIME_MODE="" # systemd | watchdog | none

log_info()  { echo -e "${GREEN}[INFO]${NC} $1"; }
log_warn()  { echo -e "${YELLOW}[WARN]${NC} $1"; }
log_error() { echo -e "${RED}[ERROR]${NC} $1" >&2; }

die() {
    log_error "$*"
    exit 1
}

show_help() {
    cat <<'EOF'
Gateway Linux 非容器化升级脚本

用法:
  sudo bash upgrade-service-linux.sh [选项] <安装包.tar.gz>

选项:
  -d, --dir DIR       安装目录，默认 /opt/gateway
  -u, --user USER     运行用户，默认 gateway
  -g, --group GROUP   运行组，默认 gateway
  -s, --service NAME  systemd 服务名，默认 gateway
      --no-start      升级后不自动启动
      --keep-package-configs  不还原升级前的 configs（使用包内默认配置）
  -y, --yes           跳过确认
  -h, --help          显示帮助

说明:
  - 安装包会覆盖 configs/；默认先整目录备份再还原，避免 database.yaml 等被盖掉。
  - logs/、scripts/data/、run/ 等不在包内的本地文件一般会保留；仍建议升级前自行备份重要数据。
  - 库表变更以 CHANGELOG 为准，已有库可能需要执行 scripts/db/*/patch_*.sql。
EOF
}

require_root() {
    if [[ "$(id -u)" -ne 0 ]]; then
        die "请使用 root 运行（sudo）"
    fi
}

parse_args() {
    while [[ $# -gt 0 ]]; do
        case "$1" in
            -d|--dir)
                [[ $# -ge 2 ]] || die "选项 $1 需要参数"
                INSTALL_DIR="$2"
                shift 2
                ;;
            -u|--user)
                [[ $# -ge 2 ]] || die "选项 $1 需要参数"
                SERVICE_USER="$2"
                shift 2
                ;;
            -g|--group)
                [[ $# -ge 2 ]] || die "选项 $1 需要参数"
                SERVICE_GROUP="$2"
                shift 2
                ;;
            -s|--service)
                [[ $# -ge 2 ]] || die "选项 $1 需要参数"
                SERVICE_NAME="$2"
                shift 2
                ;;
            --no-start)
                NO_START=true
                shift
                ;;
            --keep-package-configs)
                RESTORE_CONFIGS=false
                shift
                ;;
            -y|--yes)
                ASSUME_YES=true
                shift
                ;;
            -h|--help)
                show_help
                exit 0
                ;;
            -*)
                die "未知选项: $1"
                ;;
            *)
                if [[ -n "$ARCHIVE" ]]; then
                    die "只能指定一个安装包，多余参数: $1"
                fi
                ARCHIVE="$1"
                shift
                ;;
        esac
    done

    [[ -n "$ARCHIVE" ]] || die "请指定安装包路径。见 --help"
}

resolve_paths() {
    # 去掉末尾斜杠，便于拼路径
    INSTALL_DIR="${INSTALL_DIR%/}"
    if [[ ! -d "$INSTALL_DIR" ]]; then
        die "安装目录不存在: $INSTALL_DIR（请先按文档完成首次安装）"
    fi

    PARENT_DIR="$(dirname "$INSTALL_DIR")"
    INSTALL_BASENAME="$(basename "$INSTALL_DIR")"
    if [[ "$INSTALL_BASENAME" != "gateway" ]]; then
        die "安装目录名须为 gateway（当前: $INSTALL_DIR）。官方包解压根目录是 gateway/"
    fi

    if [[ ! -f "$ARCHIVE" ]]; then
        die "安装包不存在: $ARCHIVE"
    fi
    case "$ARCHIVE" in
        *.tar.gz|*.tgz) ;;
        *) die "仅支持 .tar.gz / .tgz 安装包: $ARCHIVE" ;;
    esac

    # 转为绝对路径，避免之后 cd 影响相对路径
    ARCHIVE="$(cd "$(dirname "$ARCHIVE")" && pwd)/$(basename "$ARCHIVE")"
    CONFIG_DIR="$INSTALL_DIR/configs"
    BACKUP_ROOT="$INSTALL_DIR/backup"
}

detect_runtime() {
    if [[ -f "/etc/systemd/system/${SERVICE_NAME}.service" ]] \
        || [[ -f "/lib/systemd/system/${SERVICE_NAME}.service" ]] \
        || [[ -f "/usr/lib/systemd/system/${SERVICE_NAME}.service" ]]; then
        RUNTIME_MODE="systemd"
        return
    fi
    if command -v systemctl >/dev/null 2>&1; then
        if systemctl cat "${SERVICE_NAME}.service" >/dev/null 2>&1; then
            RUNTIME_MODE="systemd"
            return
        fi
    fi
    if [[ -x "$INSTALL_DIR/scripts/deploy/stop.sh" ]]; then
        RUNTIME_MODE="watchdog"
        return
    fi
    RUNTIME_MODE="none"
}

confirm() {
    echo ""
    echo "============================================"
    echo "  Gateway Linux 升级"
    echo "============================================"
    echo "安装包:   $ARCHIVE"
    echo "安装目录: $INSTALL_DIR"
    echo "运行用户: $SERVICE_USER:$SERVICE_GROUP"
    echo "启停方式: $RUNTIME_MODE"
    echo "还原配置: $RESTORE_CONFIGS"
    echo "升级后启动: $([[ "$NO_START" == true ]] && echo no || echo yes)"
    echo ""
    if [[ "$ASSUME_YES" == true ]]; then
        return
    fi
    read -r -p "是否继续升级？(Y/n): " ans
    if [[ "$ans" == "n" || "$ans" == "N" ]]; then
        log_info "已取消"
        exit 0
    fi
}

verify_archive() {
    log_info "检查安装包内容..."
    if ! tar -tzf "$ARCHIVE" >/dev/null 2>&1; then
        die "无法读取安装包（损坏或不是 gzip tar）: $ARCHIVE"
    fi
    if ! tar -tzf "$ARCHIVE" | grep -qE '^gateway/gateway$|^gateway/gateway\.exe$'; then
        die "安装包内未找到 gateway/gateway，请确认是官方 Linux 安装包"
    fi
}

backup_configs() {
    CONFIG_BACKUP=""
    if [[ "$RESTORE_CONFIGS" != true ]]; then
        log_warn "已指定 --keep-package-configs，跳过配置备份"
        return
    fi
    if [[ ! -d "$CONFIG_DIR" ]]; then
        log_warn "配置目录不存在，跳过备份: $CONFIG_DIR"
        return
    fi
    mkdir -p "$BACKUP_ROOT"
    local stamp
    stamp="$(date +%Y%m%d%H%M%S)"
    CONFIG_BACKUP="$BACKUP_ROOT/upgrade-configs-${stamp}.tar.gz"
    log_info "备份 configs → $CONFIG_BACKUP"
    tar -czf "$CONFIG_BACKUP" -C "$INSTALL_DIR" configs
}

stop_gateway() {
    case "$RUNTIME_MODE" in
        systemd)
            if systemctl is-active --quiet "$SERVICE_NAME" 2>/dev/null; then
                log_info "停止 systemd 服务: $SERVICE_NAME"
                systemctl stop "$SERVICE_NAME"
            else
                log_info "systemd 服务未在运行: $SERVICE_NAME"
            fi
            ;;
        watchdog)
            log_info "通过看门狗脚本停止..."
            if id "$SERVICE_USER" >/dev/null 2>&1 \
                && [[ "$(stat -c '%U' "$INSTALL_DIR" 2>/dev/null || true)" == "$SERVICE_USER" ]]; then
                sudo -u "$SERVICE_USER" /bin/bash "$INSTALL_DIR/scripts/deploy/stop.sh" \
                    || log_warn "stop.sh 返回非 0，继续升级"
            else
                /bin/bash "$INSTALL_DIR/scripts/deploy/stop.sh" \
                    || log_warn "stop.sh 返回非 0，继续升级"
            fi
            ;;
        none)
            log_warn "未检测到 systemd 或看门狗，请确认进程已停止后再覆盖二进制"
            ;;
    esac
}

extract_package() {
    log_info "解压覆盖到 $PARENT_DIR ..."
    tar -xzf "$ARCHIVE" -C "$PARENT_DIR"
    if [[ ! -x "$INSTALL_DIR/gateway" ]]; then
        chmod 755 "$INSTALL_DIR/gateway" 2>/dev/null || true
    fi
    if [[ -f "$INSTALL_DIR/password_plugin" ]]; then
        chmod 755 "$INSTALL_DIR/password_plugin" 2>/dev/null || true
    fi
    if [[ -d "$INSTALL_DIR/scripts" ]]; then
        find "$INSTALL_DIR/scripts" -type f -name '*.sh' -exec chmod 755 {} +
    fi
}

restore_configs() {
    if [[ "$RESTORE_CONFIGS" != true ]]; then
        return
    fi
    if [[ -z "${CONFIG_BACKUP:-}" || ! -f "$CONFIG_BACKUP" ]]; then
        log_warn "没有可用的配置备份，保留包内 configs"
        return
    fi
    log_info "还原 configs（现场文件覆盖包内同名文件；包内新增配置文件会保留）..."
    local tmp
    tmp="$(mktemp -d)"
    tar -xzf "$CONFIG_BACKUP" -C "$tmp"
    mkdir -p "$CONFIG_DIR"
    cp -a "$tmp/configs/." "$CONFIG_DIR/"
    rm -rf "$tmp"
}

fix_ownership() {
    if ! id "$SERVICE_USER" >/dev/null 2>&1; then
        log_warn "用户 $SERVICE_USER 不存在，跳过 chown（若用 systemd 安装，请先跑 install-service-linux.sh）"
        return
    fi
    log_info "修正属主: $SERVICE_USER:$SERVICE_GROUP → $INSTALL_DIR"
    chown -R "$SERVICE_USER:$SERVICE_GROUP" "$INSTALL_DIR"
}

start_gateway() {
    if [[ "$NO_START" == true ]]; then
        log_info "已指定 --no-start，跳过启动"
        return
    fi
    case "$RUNTIME_MODE" in
        systemd)
            log_info "启动 systemd 服务: $SERVICE_NAME"
            systemctl start "$SERVICE_NAME"
            sleep 2
            if systemctl is-active --quiet "$SERVICE_NAME"; then
                log_info "服务已启动"
            else
                log_error "服务启动失败，请检查: journalctl -u $SERVICE_NAME -n 50 --no-pager"
                systemctl status "$SERVICE_NAME" --no-pager || true
                exit 1
            fi
            ;;
        watchdog)
            log_info "通过看门狗脚本启动..."
            if id "$SERVICE_USER" >/dev/null 2>&1; then
                sudo -u "$SERVICE_USER" /bin/bash "$INSTALL_DIR/scripts/deploy/start.sh"
            else
                /bin/bash "$INSTALL_DIR/scripts/deploy/start.sh"
            fi
            ;;
        none)
            log_warn "请手动启动网关进程"
            ;;
    esac
}

print_done() {
    echo ""
    log_info "升级完成"
    echo "============================================"
    echo "安装目录: $INSTALL_DIR"
    if [[ -n "${CONFIG_BACKUP:-}" && -f "${CONFIG_BACKUP:-}" ]]; then
        echo "配置备份: $CONFIG_BACKUP"
    fi
    echo ""
    echo "请核对该版本 CHANGELOG，已有库可能需要执行 scripts/db/*/patch_*.sql"
    if [[ "$RUNTIME_MODE" == "systemd" ]]; then
        echo "查看状态: sudo systemctl status $SERVICE_NAME"
        echo "查看日志: sudo journalctl -u $SERVICE_NAME -f"
    elif [[ "$RUNTIME_MODE" == "watchdog" ]]; then
        echo "查看状态: $INSTALL_DIR/scripts/deploy/status.sh"
    fi
    echo "============================================"
}

main() {
    echo "Gateway Linux 升级脚本"
    echo "======================"
    parse_args "$@"
    require_root
    resolve_paths
    detect_runtime
    verify_archive
    confirm
    backup_configs
    stop_gateway
    extract_package
    restore_configs
    fix_ownership
    start_gateway
    print_done
}

main "$@"
