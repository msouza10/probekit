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

# --- vouchers (ADR-0017): a pasta de estado, o arquivo e a configuracao na VM ---

UNIT=/etc/systemd/system/probekit.service

s10_unit_has_the_state_directory_and_the_voucher_settings() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    run_updater
    check "a unidade pede a pasta de estado ao systemd" "1" "$(grep -c '^StateDirectory=probekit$' "$UNIT")"
    check "a unidade aponta o arquivo dos vouchers" "1" "$(grep -c '^Environment="VOUCHERS_FILE=/var/lib/probekit/vouchers.json"$' "$UNIT")"
    check "a configuracao opcional vem de um EnvironmentFile com o '-'" "1" "$(grep -c '^EnvironmentFile=-/etc/probekit/vouchers.env$' "$UNIT")"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s11_voucher_files_from_tmp_are_installed_with_safe_permissions() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    printf 'COSMOS_ENDPOINT=https://exemplo.invalid\n' >/tmp/vouchers.env
    printf -- '-----BEGIN PRIVATE KEY-----\nsegredo-de-teste\n' >/tmp/entra-client.pem
    run_updater
    check "configuracao instalada" "COSMOS_ENDPOINT=https://exemplo.invalid" "$(cat /etc/probekit/vouchers.env)"
    check "certificado instalado" "-----BEGIN PRIVATE KEY-----" "$(head -n1 /etc/probekit/entra-client.pem)"
    check "permissao da configuracao" "600" "$(stat -c %a /etc/probekit/vouchers.env)"
    check "permissao do certificado" "600" "$(stat -c %a /etc/probekit/entra-client.pem)"
    check "dono do certificado" "probekit" "$(stat -c %U /etc/probekit/entra-client.pem)"
    check "dono da configuracao" "probekit" "$(stat -c %U /etc/probekit/vouchers.env)"
    check "os temporarios foram apagados" "0" "$(find /tmp -maxdepth 1 \( -name vouchers.env -o -name entra-client.pem \) | wc -l)"
    check "o conteudo do certificado nao vai para a unidade do systemd" "0" "$(grep -c 'PRIVATE KEY\|segredo-de-teste' "$UNIT")"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s12_without_voucher_files_in_tmp_the_installed_ones_are_untouched() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "ja existia" >/etc/probekit/vouchers.env
    run_updater
    check "configuracao anterior intacta" "ja existia" "$(cat /etc/probekit/vouchers.env)"
    check "sem certificado no tmp, nenhum e criado" "0" "$(find /etc/probekit -name entra-client.pem | wc -l)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s13_a_new_voucher_config_replaces_the_old_one() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "antiga" >/etc/probekit/vouchers.env
    echo "nova" >/tmp/vouchers.env
    run_updater
    check "a configuracao nova vale" "nova" "$(cat /etc/probekit/vouchers.env)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}

s14_only_the_voucher_file_that_arrived_is_installed() {
    reset_world
    make_release v1.0.0 good
    set_latest v1.0.0
    echo "so-o-certificado" >/tmp/entra-client.pem
    run_updater
    check "o certificado foi instalado" "so-o-certificado" "$(cat /etc/probekit/entra-client.pem)"
    check "a configuracao nao foi criada do nada" "0" "$(find /etc/probekit -name vouchers.env | wc -l)"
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
    check "a configuracao chegou mesmo sem versao nova" "chegou" "$(cat /etc/probekit/vouchers.env)"
    check "terminou sem erro" "zero" "$(exit_kind)"
}
