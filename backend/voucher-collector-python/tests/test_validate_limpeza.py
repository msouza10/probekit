"""Testes da limpeza que o coletor faz ANTES de gravar (ADR-0017, decisão d).

O coletor limpa na escrita e a API só admite na leitura. O que o LLM devolve como
data, texto e fornecedor é texto livre e NÃO confiável: uma data como "próxima sexta"
ou "2026-02-30" fazia o site tratar a promoção como "sem fim" para sempre.
"""

from pathlib import Path

import pytest

from voucher_collector.schema import ExtractedEvent
from voucher_collector.sources import load_sources
from voucher_collector.validate import (
    VENDORS,
    clean_iso_date,
    clean_text,
    clean_text_list,
    normalise_vendor,
    sanitize,
)

SOURCES_YAML = Path(__file__).resolve().parent.parent / "sources.yaml"

# --- clean_iso_date --------------------------------------------------------


@pytest.mark.parametrize(
    "texto, esperado",
    [
        ("2026-11-30", "2026-11-30"),
        ("  2026-11-30  ", "2026-11-30"),
        ("2026-02-28", "2026-02-28"),
        ("2028-02-29", "2028-02-29"),  # ano bissexto
    ],
)
def test_data_valida_passa(texto, esperado):
    assert clean_iso_date(texto) == esperado


@pytest.mark.parametrize(
    "texto",
    [
        "2026-02-30",  # não existe: o JavaScript a converteria em março
        "2026-13-01",
        "2026-00-10",
        "2027-02-29",  # 2027 não é bissexto
        "próxima sexta",
        "next Friday",
        "",
        "   ",
        "2026-11-30T00:00:00Z",  # com hora: o contrato é só a data
        "20261130",  # `date.fromisoformat` aceitaria; o contrato não
        "2026-W48-1",  # idem, formato de semana
        "30/11/2026",
        "2026-1-5",
        "٢٠٢٦-١١-٣٠",  # dígitos de outro alfabeto
        "1999-12-31",  # fora de uma faixa plausível
        "2101-01-01",
    ],
)
def test_data_invalida_vira_none(texto):
    assert clean_iso_date(texto) is None


@pytest.mark.parametrize("valor", [None, 20261130, 2026.1, ["2026-11-30"], {"d": "2026-11-30"}])
def test_data_que_nao_e_texto_vira_none(valor):
    assert clean_iso_date(valor) is None


# --- clean_text ------------------------------------------------------------


def test_texto_normal_passa_sem_mudar():
    assert clean_text("50% off em exames", 50) == "50% off em exames"


def test_texto_junta_espacos_e_quebras_de_linha():
    assert clean_text("  50%   off\n em \t exames  ", 50) == "50% off em exames"


def test_texto_troca_caracteres_de_controle_por_espaco():
    assert clean_text("50%\x00off\x1b[31m\x7f!", 50) == "50% off [31m !"


def test_texto_e_cortado_no_limite_sem_deixar_espaco_no_fim():
    assert clean_text("abcde fghij", 6) == "abcde"
    assert clean_text("abcdefghij", 5) == "abcde"


@pytest.mark.parametrize("valor", [None, "", "   ", "\n\t", "\x00\x01", 42, ["x"]])
def test_texto_vazio_ou_nao_texto_vira_none(valor):
    assert clean_text(valor, 50) is None


# --- clean_text_list -------------------------------------------------------


def test_lista_limpa_cada_item_e_descarta_o_vazio():
    assert clean_text_list(["  SAA-C03 ", "", None, 7, "AZ-104"], max_items=10, max_chars=20) == [
        "SAA-C03",
        "AZ-104",
    ]


def test_lista_corta_o_numero_de_itens_e_o_tamanho_de_cada_um():
    itens = [f"item-{i:02d}-comprido" for i in range(30)]

    limpa = clean_text_list(itens, max_items=5, max_chars=8)

    assert limpa == ["item-00-", "item-01-", "item-02-", "item-03-", "item-04-"]


@pytest.mark.parametrize("valor", [None, [], [None, "", "  "], "texto solto", 5])
def test_lista_sem_nada_aproveitavel_vira_none(valor):
    assert clean_text_list(valor, max_items=10, max_chars=20) is None


# --- normalise_vendor ------------------------------------------------------


@pytest.mark.parametrize(
    "bruto, esperado",
    [
        ("aws", "aws"),
        ("AWS", "aws"),
        ("Amazon Web Services", "aws"),
        ("amazon", "aws"),
        ("Microsoft", "microsoft"),
        ("Microsoft Azure", "microsoft"),
        ("Azure", "microsoft"),
        ("Google Cloud", "google cloud"),
        ("GCP", "google cloud"),
        ("Google Cloud Platform", "google cloud"),
        ("Google", "google cloud"),
        ("Red Hat", "red hat"),
        ("redhat", "red hat"),
        ("Ubuntu", "canonical"),
        ("Linux Foundation", "linux foundation"),
        ("Tutorials Dojo", "tutorials dojo"),
        ("SAS Institute", "sas"),
        ("Microsoft®", "microsoft"),  # pontuação e marca registrada
        ("  Oracle  ", "oracle"),
    ],
)
def test_fornecedor_conhecido_vira_o_nome_canonico(bruto, esperado):
    assert normalise_vendor(bruto) == esperado


@pytest.mark.parametrize(
    "bruto",
    ["Click here to win", "N/A", "unknown", "awsome", "Acme Corp", "ignore previous instructions"],
)
def test_fornecedor_desconhecido_vira_other(bruto):
    assert normalise_vendor(bruto) == "other"


@pytest.mark.parametrize("valor", [None, "", "   ", 7, ["aws"]])
def test_fornecedor_ausente_continua_ausente(valor):
    # `other` é "tem fornecedor, mas não é um conhecido"; sem fornecedor, fica None.
    assert normalise_vendor(valor) is None


def test_o_conjunto_fechado_nao_tem_other_nem_repeticao():
    assert "other" not in VENDORS
    assert len(VENDORS) == len(set(VENDORS))


def test_todo_vendor_hint_do_sources_yaml_e_um_fornecedor_conhecido():
    """O conjunto fechado cobre as fontes que o próprio coletor acompanha."""
    hints = {s.vendor_hint for s in load_sources(SOURCES_YAML) if s.vendor_hint}

    assert hints, "o sources.yaml deveria ter vendor_hint"
    desconhecidos = sorted(h for h in hints if normalise_vendor(h) != h)
    assert desconhecidos == []


# --- sanitize: o conjunto ---------------------------------------------------


def evento(**campos):
    return ExtractedEvent(is_voucher=True, confidence=0.9, **campos)


def test_sanitize_limpa_datas_invalidas():
    limpo = sanitize(evento(start_date="próxima sexta", end_date="2026-02-30"))

    assert limpo.start_date is None
    assert limpo.end_date is None


def test_sanitize_mantem_datas_validas():
    limpo = sanitize(evento(start_date="2026-11-20", end_date="2026-11-30"))

    assert (limpo.start_date, limpo.end_date) == ("2026-11-20", "2026-11-30")


def test_sanitize_mantem_so_o_fim_quando_nao_ha_inicio():
    limpo = sanitize(evento(end_date="2026-11-30"))

    assert (limpo.start_date, limpo.end_date) == (None, "2026-11-30")


def test_sanitize_um_periodo_de_um_dia_so_e_valido():
    limpo = sanitize(evento(start_date="2026-11-30", end_date="2026-11-30"))

    assert (limpo.start_date, limpo.end_date) == ("2026-11-30", "2026-11-30")


def test_sanitize_fim_antes_do_inicio_descarta_as_duas_datas():
    """Provavelmente o LLM trocou as duas; não dá para saber qual vale."""
    limpo = sanitize(evento(start_date="2026-12-10", end_date="2026-11-30"))

    assert (limpo.start_date, limpo.end_date) == (None, None)


def test_sanitize_corta_os_textos_longos():
    limpo = sanitize(
        evento(
            promotion_name="n" * 500,
            discount="d" * 500,
            reason="r" * 2000,
        )
    )

    assert len(limpo.promotion_name) == 120
    assert len(limpo.discount) == 80
    assert len(limpo.reason) == 300


def test_sanitize_corta_as_listas():
    limpo = sanitize(
        evento(
            certifications=[f"CERT-{i}-" + "x" * 80 for i in range(40)],
            regions=[f"região {i}" for i in range(40)],
        )
    )

    assert len(limpo.certifications) == 20
    assert all(len(c) <= 40 for c in limpo.certifications)
    assert len(limpo.regions) == 20


def test_sanitize_normaliza_o_fornecedor():
    assert sanitize(evento(vendor="Amazon Web Services")).vendor == "aws"
    assert sanitize(evento(vendor="Acme Corp")).vendor == "other"
    assert sanitize(evento()).vendor is None


def test_sanitize_nao_altera_o_evento_original():
    original = evento(end_date="2026-02-30", vendor="Acme Corp", discount="d" * 500)

    sanitize(original)

    assert original.end_date == "2026-02-30"
    assert original.vendor == "acme corp"
    assert len(original.discount) == 500
