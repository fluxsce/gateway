# Installation & Deployment

Run official packages on a host. Containers: [Containerized Deployment](./04-container-deployment.md). Source builds: [Development Guide](./02-quick-start.md).

Examples use **3.5.9** and `/opt/gateway`.

---

## Requirements

| Item | Minimum | Suggested |
|------|---------|-----------|
| OS | Linux / Windows / macOS | 64-bit |
| CPU / RAM / disk | 1 core / 256MB / 10GB | 2+ / 512MB+ / 20GB+ |
| Database | SQLite (default) | MySQL 5.7+/8.0 or Oracle 11g+ in production |

Standard packages already link SQLite/MySQL/ClickHouse — no gcc on the target. `*oracle*` packages need Instant Client installed by you. Go 1.24 needs Linux kernel ≥ 3.17 (CentOS 7 default 3.10 may fail; use Docker instead).

---

## Download

Assets on [Releases](https://github.com/fluxsce/gateway/releases):

| File | Notes |
|------|-------|
| `gateway-linux-amd64-{version}.tar.gz` | Linux amd64, no Oracle |
| `gateway-linux-arm64-{version}.tar.gz` | Linux arm64, no Oracle |
| `gateway-linux-amd64-oracle-{version}.tar.gz` | Linux amd64 + Oracle, no Instant Client inside |
| `gateway-windows-amd64-{version}.zip` | Windows amd64, no Oracle |
| `gateway-windows-amd64-oracle-{version}.zip` | Windows amd64 + Oracle |

No arm64 Oracle or Windows arm64 packages. Archive root is `gateway/`.

```bash
wget https://github.com/fluxsce/gateway/releases/download/v3.5.9/gateway-linux-amd64-3.5.9.tar.gz
sudo tar -xzf gateway-linux-amd64-3.5.9.tar.gz -C /opt
cd /opt/gateway
```

Do not use unversioned names like `gateway-linux-amd64.tar.gz` or old `v2.0.1` URLs.

---

## Layout

```
gateway/
├── gateway                 # gateway.exe on Windows
├── configs/                # app, database, gateway, logger, web
├── web/static/
├── web/frontend/dist/
├── scripts/db/
└── scripts/deploy/
```

SQLite file: `scripts/data/gateway.db`. Startup initializes schema when `enable_script_initialization` is true.

---

## Configure

SQLite works out of the box. To change engines, edit `configs/database.yaml`: set `database.default`, enable the matching `connections.*` block. Do **not** use a top-level `type`/`host` schema — that is obsolete.

Harden before production: `jwt_secret`, `encryption_key`, and the `admin` / `123456` login.

---

## Start

```bash
cd /opt/gateway
./gateway --config ./configs
```

Non-root background (watchdog): run `scripts/deploy/start.sh` from an install directory the user can write. The watchdog restarts the process when it exits or the console health check keeps failing, and `start.sh` adds a user crontab `@reboot` line so the watchdog itself comes back after a reboot. `stop.sh` clears `run/enabled` first, so a later reboot does not start a service that was stopped. `status.sh` and `restart.sh` are next to it. Health uses the console port in `configs/web.yaml` (default `12003` `/health`). `logs/watch.log` and `logs/stdout.log` each stop at 20MB (`GATEWAY_LOG_MAX_BYTES`): the tail is kept in the `.1` file and the original is truncated in place. Application logs still rotate through `max_size`, `max_backups`, and `max_age` in `configs/logger.yaml`.

Linux service:

```bash
sudo scripts/deploy/install-service-linux.sh
sudo systemctl start gateway
```

Windows: `scripts\deploy\install-service.cmd` then `sc start Gateway`.

---

## Verify

```bash
curl http://localhost:12003/health
```

Console: http://localhost:12003/gatewayweb  
Gateway: http://localhost:8080  

Health is only on **12003**.

---

## Upgrade

### Recommended: upgrade script (systemd / watchdog)

For non-container Linux installs, use `scripts/deploy/upgrade-service-linux.sh`. It stops the process, backs up and restores `configs/`, extracts the archive, fixes ownership, then starts again.

```bash
sudo bash /opt/gateway/scripts/deploy/upgrade-service-linux.sh \
  /path/to/gateway-linux-amd64-3.5.9.tar.gz

# If the installed tree does not have the script yet:
tar -xzf gateway-linux-amd64-3.5.9.tar.gz gateway/scripts/deploy/upgrade-service-linux.sh
sudo bash gateway/scripts/deploy/upgrade-service-linux.sh \
  gateway-linux-amd64-3.5.9.tar.gz
```

Useful flags: `-d /opt/gateway`, `-y`, `--no-start`. Config backups land in `backup/upgrade-configs-*.tar.gz`.

### Manual steps

```bash
sudo systemctl stop gateway
sudo cp -a /opt/gateway/configs /tmp/gateway-configs.bak
sudo tar -xzf gateway-linux-amd64-*.tar.gz -C /opt
sudo cp -a /tmp/gateway-configs.bak/. /opt/gateway/configs/
sudo chown -R gateway:gateway /opt/gateway
sudo systemctl start gateway
```

Apply `scripts/db/*/patch_*.sql` when [CHANGELOG.md](../../CHANGELOG.md) says so. For containers, see [Containers](./04-container-deployment.md).

---

## Compile yourself

```bash
./scripts/build/build-centos7.sh --version=3.5.9
chmod +x dist/gateway/gateway
```

Copy `dist/gateway/` to `/opt/gateway`. `chmod +x` the binary, not the directory.

**[Index](./README.md) · [Previous: Development](./02-quick-start.md) · [Next: Containers](./04-container-deployment.md)**
