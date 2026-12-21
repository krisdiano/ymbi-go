#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
# A source checkout supplies the native build directory. An unpacked release is self-contained.
artifacts=${1:-.}
ORIGIN=${2:-${ORIGIN:-}}
[[ "$EUID" == 0 ]] || { echo '请使用 sudo make deploy'; exit 1; }
[[ "$(uname -s)" == 'Linux' ]] || { echo '需要 Linux 和 systemd'; exit 1; }
user=ymbjyx
group=$(id -gn "$user")
base=/opt/bi/ymbi-go
etc=/etc/ymbi-go
data=/var/lib/ymbi-go
unit=/etc/systemd/system/ymbi-go.service
for cmd in curl systemctl runuser flock openssl; do command -v "$cmd" >/dev/null; done
exec 9>/run/ymbi-go-deploy.lock
flock -n 9 || { echo '已有部署任务正在运行'; exit 1; }
install -d -m 755 "$base"
install -d -o root -g "$group" -m 750 "$etc"
install -d -o "$user" -g "$group" -m 700 "$data"
if [[ ! -e "$etc/config.yaml" ]]; then
  if [[ -n "${ORIGIN:-}" ]]; then
    [[ "$ORIGIN" =~ ^https?://[A-Za-z0-9.-]+(:[0-9]+)?$ ]] || { echo 'ORIGIN 需要包含协议和主机，不带路径';exit 1; }
    config=$(mktemp "$etc/.config.XXXXXX")
    awk -v origin="$ORIGIN" '{print} $1=="allowed_origins:" {print "    - " origin}' "$artifacts/config.example.yaml" > "$config"
    install -o root -g "$group" -m 640 "$config" "$etc/config.yaml"
    rm -f "$config"
  else
    install -o root -g "$group" -m 640 "$artifacts/config.example.yaml" "$etc/config.yaml"
  fi
fi
# Fill only an absent salt or the empty template, never rotate an existing one.
config_path="$etc/config.yaml"
pending=""
if ! grep -Eq '^[[:space:]]+salt:' "$config_path" || grep -Eq '^  salt: ""$' "$config_path"; then
  pending=$(mktemp "$etc/.new-config.XXXXXX")
  chmod 640 "$pending"
  chgrp "$group" "$pending"
  openssl rand -hex 32 | awk '
    NR==FNR {salt=$0; next}
    /^  salt: ""$/ {next}
    {print}
    /^auth:[[:space:]]*$/ {printf "  salt: %c%s%c\n",34,salt,34}
  ' - "$config_path" > "$pending"
  config_path="$pending"
fi
if [[ ! -e "$etc/accounts.yaml" && ! -e "$data/sales.duckdb.auth.duckdb" ]]; then
  umask 077
  credentials=$(mktemp "$etc/.accounts.XXXXXX")
  trap 'rm -f "$credentials"' EXIT
  operator_pw=$(openssl rand -hex 18)
  super_pw=$(openssl rand -hex 18)
  for name in operator super; do
    pw=$operator_pw
    if [[ "$name" == super ]]; then pw=$super_pw; fi
    if [[ "$name" == operator ]]; then echo 'accounts:'; fi
    printf '  - username: %s\n    password: "%s"\n    role: %s\n' "$name" "$pw" "$name"
  done > "$credentials"
  install -o root -g "$group" -m 640 "$credentials" "$etc/accounts.yaml"
  echo "已生成随机账号密码，保存在 $etc/accounts.yaml"
fi
install -m 755 "$artifacts/ymbi-go" "$base/ymbi-go.new"
runuser -u "$user" -- "$base/ymbi-go.new" --config "$config_path" --check-config
port=$(runuser -u "$user" -- "$base/ymbi-go.new" --config "$config_path" --print-port)
if ! systemctl is-active --quiet ymbi-go.service && curl -s -o /dev/null --max-time 2 "http://127.0.0.1:$port/api/auth/session"; then
  echo "端口 $port 已被占用，请先确认旧服务已停止";exit 1
fi
backup=$(mktemp -d "$base/previous.XXXXXX")
if [[ -f "$base/ymbi-go" ]]; then cp -p "$base/ymbi-go" "$backup/";fi
if [[ -f "$unit" ]]; then cp -p "$unit" "$backup/";fi
rollback() {
  trap - ERR
  echo "部署失败，检查 journalctl -u ymbi-go.service"
  systemctl stop ymbi-go.service || true
  if [[ -f "$backup/config.yaml" ]]; then
    cp -p "$etc/config.yaml" "$backup/config-with-salt.yaml"
    cp -p "$backup/config.yaml" "$etc/config.yaml"
  fi
  if [[ -f "$backup/ymbi-go" && -f "$backup/ymbi-go.service" ]]; then
    install -m 755 "$backup/ymbi-go" "$base/ymbi-go"
    install -m 644 "$backup/ymbi-go.service" "$unit"
    systemctl daemon-reload
    systemctl restart ymbi-go.service
    echo "已恢复上一版本"
  fi
  exit 1
}
if [[ -n "$pending" ]]; then
  cp -p "$etc/config.yaml" "$backup/config.yaml"
  mv -f "$pending" "$etc/config.yaml"
fi
trap rollback ERR
mv -f "$base/ymbi-go.new" "$base/ymbi-go"
install -m 644 ymbi-go.service "$unit"
systemctl daemon-reload
systemctl restart ymbi-go.service
for attempt in {1..30}; do
  code=$(curl --max-time 2 -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/api/auth/session" || true)
  if [[ "$code" == 401 ]] && systemctl is-active --quiet ymbi-go.service; then
    systemctl enable ymbi-go.service
    echo "部署完成，服务监听端口 $port"
    exit 0
  fi
  sleep 1
done
rollback
