#!/bin/bash

set -euo pipefail

REPO="msouza10/probekit"
APP_DIR="/opt/probekit"
APP_USER="probekit"
ASSET="probekit-linux-amd64-api-go"
BIN_PATH="$APP_DIR/api-service-golang"
VERSION_FILE="$APP_DIR/VERSION"
BAD_VERSION_FILE="$APP_DIR/BAD_VERSION"
UPDATER_PATH="/usr/local/sbin/autodeploy-api-go.sh"
SERVICE_FILE="/etc/systemd/system/probekit.service"
TLS_CERT_FILE="/etc/probekit/origin-ca.pem"
TLS_KEY_FILE="/etc/probekit/origin-ca-key.pem"
CORS_ALLOWED_ORIGINS="https://probekit.cc,https://www.probekit.cc"
# O arquivo dos vouchers mora na pasta de estado do servico (StateDirectory do systemd),
# nunca em memoria (ADR-0017). O systemd informa a pasta ao processo em STATE_DIRECTORY e a
# API deriva o arquivo dela, entao o caminho nao fica escrito aqui.
STATE_DIR_NAME="probekit"
# Configuracao do Cosmos e certificado do Entra: chegam em /tmp pelo workflow e ficam ao lado
# do certificado TLS, na mesma pasta.
VOUCHERS_ENV_FILE="$(dirname "$TLS_CERT_FILE")/vouchers.env"
ENTRA_CLIENT_CERT_FILE="$(dirname "$TLS_CERT_FILE")/entra-client.pem"
METADATA_ADDRESS="http://169.254.169.254"


TMP_DIR=""

log() {
    echo "[$(date +%H:%M:%S)] $*"
}

acquire_lock() {
    exec 9>/var/lock/probekit-deploy.lock
    if ! flock -n 9; then
        log "outro deploy em andamento, saindo"
        exit 0
    fi
}

get_instance_metadata() {
    local field="$1"
    curl -H "Authorization: Bearer Oracle" -fsSL \
        --retry 3 --max-time 5 \
        "$METADATA_ADDRESS/opc/v2/instance/$field" 2>/dev/null || true
}

calculate_gid() {
    local gid
    gid=$(id -g "$APP_USER")

    if [ -z "$gid" ]; then
        log "nao foi possivel calcular o gid do usuario $APP_USER" >&2
        exit 1
    fi

    echo "$gid"
}

allow_icmp() {
    local gid
    gid=$(calculate_gid)

    echo "net.ipv4.ping_group_range=$gid $gid" > /etc/sysctl.d/99-probekit-ping.conf
    sysctl -p "/etc/sysctl.d/99-probekit-ping.conf"
}

check_tls_files() {
    if [ -f "$TLS_CERT_FILE" ] && [ -f "$TLS_KEY_FILE" ]; then
        return 0
    fi

    log "arquivo de certificado ou chave nao encontrado" >&2
    exit 1
}

install_tls_files() {
    install -D -o "$APP_USER" -g "$APP_USER" -m 0644 "/tmp/origin-ca.pem" "$TLS_CERT_FILE"
    install -D -o "$APP_USER" -g "$APP_USER" -m 0600 "/tmp/origin-ca-key.pem" "$TLS_KEY_FILE"

    if [ -f "$TLS_CERT_FILE" ] && [ -f "$TLS_KEY_FILE" ]; then
        log "arquivo de certificado ou chave movido para" "$TLS_CERT_FILE" "$TLS_KEY_FILE"

        rm -f "/tmp/origin-ca.pem" "/tmp/origin-ca-key.pem"
        return 0
    fi

    log "arquivo de certificado ou chave nao movido para" "$TLS_CERT_FILE" "$TLS_KEY_FILE" >&2
    exit 1
}

# Instala, se chegaram, a configuracao do Cosmos e o certificado do Entra. Cada um e
# independente e opcional: sem arquivo novo em /tmp, o que ja esta instalado nao muda.
# Ambos com permissao 0600 e dono o usuario do servico; nada disso vai para a unidade.
install_vouchers_files() {
    if [ -f "/tmp/vouchers.env" ]; then
        install -D -o "$APP_USER" -g "$APP_USER" -m 0600 "/tmp/vouchers.env" "$VOUCHERS_ENV_FILE"
        # O caminho do certificado e do conhecimento desta VM: o script o acrescenta, e o
        # workflow nao precisa escrever caminho nenhum.
        printf 'AZURE_CLIENT_CERTIFICATE_PATH=%s\n' "$ENTRA_CLIENT_CERT_FILE" >>"$VOUCHERS_ENV_FILE"
        rm -f "/tmp/vouchers.env"
        log "configuracao dos vouchers instalada em" "$VOUCHERS_ENV_FILE"
    fi

    if [ -f "/tmp/entra-client.pem" ]; then
        install -D -o "$APP_USER" -g "$APP_USER" -m 0600 "/tmp/entra-client.pem" "$ENTRA_CLIENT_CERT_FILE"
        rm -f "/tmp/entra-client.pem"
        log "certificado do Entra instalado em" "$ENTRA_CLIENT_CERT_FILE"
    fi
}

# Impressao digital do que o processo da API le ao iniciar: a unidade do systemd, o arquivo
# de ambiente e o certificado do Entra. Um processo so enxerga isso quando nasce; se a
# impressao mudou entre o inicio e o fim da rodada, o servico precisa reiniciar.
service_fingerprint() {
    local file
    for file in "$SERVICE_FILE" "$VOUCHERS_ENV_FILE" "$ENTRA_CLIENT_CERT_FILE"; do
        if [ -f "$file" ]; then
            sha256sum "$file"
        else
            echo "ausente $file"
        fi
    done | sha256sum | cut -d' ' -f1
}

install_dependencies() {
    if command -v jq >/dev/null 2>&1; then
        return 0
    fi

    # shellcheck disable=SC1091  # arquivo do sistema da VM, nao existe no repo
    . /etc/os-release
    if [ "$ID" != "ubuntu" ]; then
        log "SO nao suportado: $ID"
        exit 1
    fi

    export DEBIAN_FRONTEND=noninteractive
    apt-get update
    apt-get install -y jq
}

free_ports() {
    for port in "$@"; do
        iptables -C INPUT -p tcp --dport "$port" -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p tcp --dport "$port" -j ACCEPT
        ip6tables -C INPUT -p tcp --dport "$port" -j ACCEPT 2>/dev/null || ip6tables -I INPUT 1 -p tcp --dport "$port" -j ACCEPT || log "ip6tables falhou na porta $port (ignorando)"
    done

    if command -v netfilter-persistent >/dev/null 2>&1; then
        netfilter-persistent save || log "netfilter-persistent save falhou (ignorando)"
    fi
}

ensure_user_and_dir() {
    id -u "$APP_USER" >/dev/null 2>&1 || useradd -m "$APP_USER"
    mkdir -p "$APP_DIR"
}

get_latest_tag() {
    local tag
    tag=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" | jq -r '.tag_name')

    if [ -z "$tag" ] || [ "$tag" = "null" ]; then
        log "nenhuma release encontrada" >&2
        exit 1
    fi

    echo "$tag"
}

install_binary() {
    local tag="$1"
    local base="https://github.com/$REPO/releases/download/$tag"

    log "baixando $tag"
    curl -fsSL -o "$TMP_DIR/$ASSET" "$base/$ASSET"
    curl -fsSL -o "$TMP_DIR/SHA256SUMS" "$base/SHA256SUMS"

    (cd "$TMP_DIR" && sha256sum -c SHA256SUMS)

    rm -f "$BIN_PATH.prev"
    if [ -f "$BIN_PATH" ]; then
        cp -p "$BIN_PATH" "$BIN_PATH.prev"
    fi

    install -o root -g root -m 0755 "$TMP_DIR/$ASSET" "$BIN_PATH.new"
    mv "$BIN_PATH.new" "$BIN_PATH"
}

write_api_service() {
    cat << EOF > "$SERVICE_FILE"
[Unit]
Description=Probekit API
After=network.target

[Service]
User=$APP_USER
WorkingDirectory=$APP_DIR
Environment="TLS_CERT_FILE=$TLS_CERT_FILE"
Environment="TLS_KEY_FILE=$TLS_KEY_FILE"
Environment="CORS_ALLOWED_ORIGINS=$CORS_ALLOWED_ORIGINS"
Environment="ORIGIN_REGION=$ORIGIN_REGION"
StateDirectory=$STATE_DIR_NAME
EnvironmentFile=-$VOUCHERS_ENV_FILE
Environment="ORIGIN_HOSTNAME=$ORIGIN_HOSTNAME"
Environment="ORIGIN_DISPLAY_NAME=$ORIGIN_DISPLAY_NAME"
ExecStart=$BIN_PATH
Restart=always
AmbientCapabilities=CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_RAW

[Install]
WantedBy=multi-user.target
EOF

    systemctl daemon-reload
    systemctl enable probekit
}

install_updater() {
    local tag="$1"

    curl -fsSL -o "$TMP_DIR/updater.sh" \
        "https://raw.githubusercontent.com/$REPO/$tag/infra/shellscript/deploy-api-go.sh"

    install -o root -g root -m 0750 "$TMP_DIR/updater.sh" "$UPDATER_PATH.new"
    mv "$UPDATER_PATH.new" "$UPDATER_PATH"
}

write_autodeploy_units() {
    cat << EOF > /etc/systemd/system/autodeploy-api-go.service
[Unit]
Description=Autodeploy API Go (atualiza a API se houver release nova)
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart=$UPDATER_PATH
EOF

    cat << EOF > /etc/systemd/system/autodeploy-api-go.timer
[Unit]
Description=Autodeploy API Go Timer

[Timer]
OnBootSec=2min
OnUnitActiveSec=5min
RandomizedDelaySec=30

[Install]
WantedBy=timers.target
EOF

    systemctl daemon-reload
    systemctl enable --now autodeploy-api-go.timer
}

validate_api() {
    for _ in $(seq 1 15); do
        if curl -fsS -k https://localhost:443/ -H "Host: api.probekit.cc" 2>/dev/null | grep -q "OK"; then
            log "API respondendo"
            return 0
        fi
        sleep 2
    done

    log "API nao respondeu"
    journalctl -u probekit -n 20 --no-pager || true
    return 1
}

is_bad_version() {
    [ -f "$BAD_VERSION_FILE" ] && [ "$(cat "$BAD_VERSION_FILE")" = "$1" ]
}

rollback() {
    if [ ! -f "$BIN_PATH.prev" ]; then
        log "nao ha binario anterior para restaurar" >&2
        return 1
    fi

    mv "$BIN_PATH.prev" "$BIN_PATH"
    log "binario revertido para o anterior"
    systemctl restart probekit
    validate_api
}

main() {
    acquire_lock

    TMP_DIR=$(mktemp -d)
    trap 'rm -rf "$TMP_DIR"' EXIT

    local fingerprint_before fingerprint_after
    fingerprint_before=$(service_fingerprint)

    ensure_user_and_dir
    if [ -f "/tmp/origin-ca.pem" ] && [ -f "/tmp/origin-ca-key.pem" ]; then
        install_tls_files
    fi
    check_tls_files
    install_vouchers_files

    install_dependencies
    allow_icmp

    ORIGIN_REGION=$(get_instance_metadata region)
    ORIGIN_HOSTNAME=$(get_instance_metadata hostname)
    ORIGIN_DISPLAY_NAME=$(get_instance_metadata displayName)
    log "origem: region='${ORIGIN_REGION:-vazio}'"

    free_ports 22 443

    local latest installed="" changed=false
    latest=$(get_latest_tag)
    if [ -f "$VERSION_FILE" ]; then
        installed=$(cat "$VERSION_FILE")
    fi

    if [ "$latest" = "$installed" ]; then
        log "ja esta na versao $latest"
    elif is_bad_version "$latest"; then
        log "a versao $latest esta marcada como ruim, ignorando"
    else
        install_binary "$latest"
        changed=true
    fi

    write_api_service

    if [ "$changed" = true ] || [ ! -f "$UPDATER_PATH" ]; then
        install_updater "$latest"
    fi
    write_autodeploy_units

    fingerprint_after=$(service_fingerprint)
    if [ "$fingerprint_before" != "$fingerprint_after" ]; then
        log "a unidade, o ambiente ou o certificado do Entra mudaram; reiniciando para ler de novo"
    fi

    if [ "$changed" = true ] || [ "$fingerprint_before" != "$fingerprint_after" ] || ! systemctl is-active --quiet probekit; then
        systemctl restart probekit
    fi

    if validate_api; then
        if [ "$changed" = true ]; then
            echo "$latest" > "$VERSION_FILE"
        fi
    else
        if [ "$changed" = true ]; then
            if rollback; then
                echo "$latest" > "$BAD_VERSION_FILE"
                log "a release $latest falhou, voltei para $installed"
                exit 0
            else
                log "rollback falhou"
            fi
        fi
        exit 1
    fi
}

main "$@"
exit 0
