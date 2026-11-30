#!/usr/bin/env bash
# Cenarios do updater. Cada funcao sNN_* e um cenario, e o nome diz o que se espera.

s01_first_install_good_release() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    run_updater
    check "versao gravada" "v1.0.0" "$(installed_version)"
    check "binario instalado" "GOOD v1.0.0" "$(binary_id)"
    check "servico saudavel" "healthy" "$(service_state)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s02_update_to_good_release() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.1.0 good
    set_latest v1.1.0
    run_updater
    check "versao gravada" "v1.1.0" "$(installed_version)"
    check "binario novo" "GOOD v1.1.0" "$(binary_id)"
    check "servico saudavel" "healthy" "$(service_state)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s03_update_to_bad_release_rolls_back() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.1.0 bad
    set_latest v1.1.0
    run_updater
    check "binario anterior restaurado" "GOOD v1.0.0" "$(binary_id)"
    check "versao gravada continua a anterior" "v1.0.0" "$(installed_version)"
    check "servico volta a responder" "healthy" "$(service_state)"
    check "rollback que deu certo termina sem erro" "zero" "$(exit_kind)"
}

s04_no_new_release_changes_nothing() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.0.0 good
    set_latest v1.0.0
    # Primeira rodada: deixa a VM configurada (grava a unidade, o que reinicia uma vez).
    # O que o cenario mede e a rodada seguinte, com a VM ja pronta e sem release nova.
    run_updater
    run_updater
    check "nenhum download" "0" "$(download_count v1.0.0)"
    check "nenhum restart" "0" "$(restart_count)"
    check "versao intacta" "v1.0.0" "$(installed_version)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s05_tampered_checksum_aborts_without_changes() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.1.0 good
    tamper_release v1.1.0
    set_latest v1.1.0
    run_updater
    check "versao intacta" "v1.0.0" "$(installed_version)"
    check "binario intacto" "GOOD v1.0.0" "$(binary_id)"
    check "nenhum restart" "0" "$(restart_count)"
    check "terminou com erro" "erro" "$(exit_kind)"
}

s06_bad_release_is_not_retried_in_a_loop() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.1.0 bad
    set_latest v1.1.0
    run_updater
    run_updater
    check "2a execucao nao baixa a versao ruim" "0" "$(download_count v1.1.0)"
    check "2a execucao nao reinicia" "0" "$(restart_count)"
    check "continua no binario anterior" "GOOD v1.0.0" "$(binary_id)"
    check "servico saudavel" "healthy" "$(service_state)"
}

s07_newer_release_after_a_bad_one_is_installed() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.1.0 bad
    set_latest v1.1.0
    run_updater
    make_release v1.2.0 good
    set_latest v1.2.0
    run_updater
    check "baixou a release nova" "1" "$(download_count v1.2.0)"
    check "versao gravada" "v1.2.0" "$(installed_version)"
    check "binario novo" "GOOD v1.2.0" "$(binary_id)"
    check "servico saudavel" "healthy" "$(service_state)"
}

s09_unrelated_failure_does_not_downgrade_a_good_binary() {
    reset_world
    seed_installed v1.0.0 good
    printf 'GOOD v0.9.0\n' >"$BIN.prev"        # sobra de uma atualizacao antiga
    make_release v1.0.0 good
    set_latest v1.0.0
    echo crashed >"$WORLD/state/service"      # o servico esta fora do ar...
    : >"$WORLD/state/force_unhealthy"         # ...por um motivo que nao e o binario
    run_updater
    check "binario atual nao foi rebaixado" "GOOD v1.0.0" "$(binary_id)"
    check "versao gravada intacta" "v1.0.0" "$(installed_version)"
    check "falha sem troca de versao termina com erro" "erro" "$(exit_kind)"
}

s08_first_install_bad_release_is_not_recorded() {
    reset_world
    make_release v1.0.0 bad
    set_latest v1.0.0
    run_updater
    check "nenhuma versao gravada" "(nenhuma)" "$(installed_version)"
    check "terminou com erro" "erro" "$(exit_kind)"
}

# --- vouchers (ADR-0017): a pasta de estado e a configuracao na VM ---
# CONFIG_DIR vem do lib.sh (a pasta do certificado TLS, onde o script instala a configuracao).
# shellcheck disable=SC2154

UNIT=/etc/systemd/system/probekit.service

s10_unit_has_the_state_directory_and_no_voucher_path() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    run_updater
    check "a unidade pede a pasta de estado ao systemd" "1" "$(grep -c '^StateDirectory=probekit$' "$UNIT")"
    check "a configuracao opcional vem de um EnvironmentFile com o '-'" "1" "$(grep -c "^EnvironmentFile=-$CONFIG_DIR/vouchers.env\$" "$UNIT")"
    check "o caminho do arquivo dos vouchers nao esta escrito na unidade (a API o deriva do STATE_DIRECTORY)" "0" "$(grep -c 'VOUCHERS_FILE\|/var/lib' "$UNIT")"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s11_voucher_files_from_tmp_are_installed_with_safe_permissions() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    printf 'COSMOS_ENDPOINT=https://exemplo.invalid\n' >/tmp/vouchers.env
    printf -- '-----BEGIN PRIVATE KEY-----\nsegredo-de-teste\n' >/tmp/entra-client.pem
    run_updater
    check "configuracao instalada (primeira linha)" "COSMOS_ENDPOINT=https://exemplo.invalid" "$(head -n1 "$CONFIG_DIR/vouchers.env")"
    check "o script acrescenta o caminho do certificado (o workflow nao escreve caminho nenhum)" "AZURE_CLIENT_CERTIFICATE_PATH=$CONFIG_DIR/entra-client.pem" "$(tail -n1 "$CONFIG_DIR/vouchers.env")"
    check "certificado instalado" "-----BEGIN PRIVATE KEY-----" "$(head -n1 "$CONFIG_DIR/entra-client.pem")"
    check "permissao da configuracao" "600" "$(stat -c %a "$CONFIG_DIR/vouchers.env")"
    check "permissao do certificado" "600" "$(stat -c %a "$CONFIG_DIR/entra-client.pem")"
    check "dono do certificado" "probekit" "$(stat -c %U "$CONFIG_DIR/entra-client.pem")"
    check "dono da configuracao" "probekit" "$(stat -c %U "$CONFIG_DIR/vouchers.env")"
    check "os temporarios foram apagados" "0" "$(find /tmp -maxdepth 1 \( -name vouchers.env -o -name entra-client.pem \) | wc -l)"
    check "o conteudo do certificado nao vai para a unidade do systemd" "0" "$(grep -c 'PRIVATE KEY\|segredo-de-teste' "$UNIT")"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s12_without_voucher_files_in_tmp_the_installed_ones_are_untouched() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "ja existia" >"$CONFIG_DIR/vouchers.env"
    run_updater
    check "configuracao anterior intacta" "ja existia" "$(cat "$CONFIG_DIR/vouchers.env")"
    check "sem certificado no tmp, nenhum e criado" "0" "$(find "$CONFIG_DIR" -name entra-client.pem | wc -l)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s13_a_new_voucher_config_replaces_the_old_one() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "antiga" >"$CONFIG_DIR/vouchers.env"
    echo "nova" >/tmp/vouchers.env
    run_updater
    check "a configuracao nova vale" "nova" "$(head -n1 "$CONFIG_DIR/vouchers.env")"
    check "a linha do caminho do certificado aparece uma vez so" "1" "$(grep -c '^AZURE_CLIENT_CERTIFICATE_PATH=' "$CONFIG_DIR/vouchers.env")"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s14_only_the_voucher_file_that_arrived_is_installed() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "so-o-certificado" >/tmp/entra-client.pem
    run_updater
    check "o certificado foi instalado" "so-o-certificado" "$(cat "$CONFIG_DIR/entra-client.pem")"
    check "a configuracao nao foi criada do nada" "0" "$(find "$CONFIG_DIR" -name vouchers.env | wc -l)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s15_voucher_files_are_installed_even_when_the_release_is_already_current() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "chegou" >/tmp/vouchers.env
    run_updater
    check "nenhum download" "0" "$(download_count v1.0.0)"
    check "a configuracao chegou mesmo sem versao nova" "chegou" "$(head -n1 "$CONFIG_DIR/vouchers.env")"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

# --- reinicio quando a configuracao do servico muda (o processo so le o ambiente ao iniciar) ---

s16_a_changed_unit_restarts_the_service_even_with_the_release_already_current() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.0.0 good
    set_latest v1.0.0
    # a unidade que o updater antigo deixou: sem StateDirectory e sem EnvironmentFile
    printf '[Service]\nExecStart=/opt/probekit/api-service-golang\n' >"$UNIT"
    run_updater
    check "nenhum download (a versao ja era a atual)" "0" "$(download_count v1.0.0)"
    check "a unidade nova foi gravada" "1" "$(grep -c '^StateDirectory=probekit$' "$UNIT")"
    check "o servico foi reiniciado para ler a unidade nova" "1" "$(restart_count)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s17_nothing_changed_means_no_restart() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.0.0 good
    set_latest v1.0.0
    run_updater
    run_updater
    check "na segunda rodada, com tudo igual, nao reinicia" "0" "$(restart_count)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s18_a_new_entra_certificate_restarts_the_service() {
    reset_world
    seed_installed v1.0.0 good
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "certificado-antigo" >/tmp/entra-client.pem
    run_updater
    echo "certificado-novo" >/tmp/entra-client.pem
    run_updater
    check "o certificado novo foi instalado" "certificado-novo" "$(head -n1 "$CONFIG_DIR/entra-client.pem")"
    check "o servico foi reiniciado para carregar o certificado novo" "1" "$(restart_count)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}
