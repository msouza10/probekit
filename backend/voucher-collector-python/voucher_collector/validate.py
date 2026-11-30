"""Validação do que o LLM devolve: a última barreira antes do banco e do site.

A resposta do LLM é dado NÃO confiável: um post pode tentar instruí-lo a devolver
um código com HTML, um link de golpe ou um percentual absurdo. Cada função aqui
LIMPA o valor e o devolve, ou devolve `None` quando ele não serve. Nenhuma levanta
exceção por causa de um valor ruim.

As regras vêm da ADR-0015 (docs/adr/0015-formato-do-item-de-desconto.md).
"""

import re
import unicodedata
from datetime import date
from urllib.parse import urlparse

from voucher_collector.schema import ExtractedEvent

# Conjunto fechado de tipos de promoção. O prompt pede ao LLM um destes valores;
# qualquer outra coisa vira "other".
PROMOTION_TYPES = frozenset({"voucher", "discount", "free_exam", "beta_exam", "other"})

# Um percentual inteiro de 1 a 3 dígitos. Não pode vir colado em outro dígito nem num
# ponto decimal ("1500%" e "12.5%" não são "500%" nem "5%"). `[0-9]` e não `\d`, que
# também casa dígitos de outros alfabetos.
_PERCENT = re.compile(r"(?<![0-9.])([0-9]{1,3})\s*%")

# 3 a 40 caracteres, só ASCII: letras maiúsculas, dígitos, hífen e sublinhado.
_VOUCHER_CODE = re.compile(r"[A-Z0-9_-]{3,40}")

_SEPARATORS = re.compile(r"[\s-]+")


def parse_discount_percent(text: str | None) -> int | None:
    """O percentual de um texto de desconto ("50% off" -> 50), de 1 a 100; senão None."""
    if not isinstance(text, str):
        return None
    found = _PERCENT.search(text)
    if found is None:
        return None
    percent = int(found.group(1))
    return percent if 1 <= percent <= 100 else None


def clean_voucher_code(code: str | None) -> str | None:
    """O código em maiúsculas, se tiver 3 a 40 caracteres de A-Z, 0-9, - e _; senão None."""
    if not isinstance(code, str):
        return None
    cleaned = code.strip().upper()
    return cleaned if _VOUCHER_CODE.fullmatch(cleaned) else None


def safe_http_url(url: str | None) -> str | None:
    """O endereço, se for http ou https e tiver servidor; senão None."""
    if not isinstance(url, str):
        return None
    cleaned = url.strip()
    parts = urlparse(cleaned)
    if parts.scheme.lower() in ("http", "https") and parts.netloc:
        return cleaned
    return None


def normalise_promotion_type(raw: str | None) -> str:
    """O tipo de promoção dentro do conjunto fechado ("Free Exam" -> "free_exam")."""
    if not isinstance(raw, str):
        return "other"
    normalised = _SEPARATORS.sub("_", raw.strip().lower())
    return normalised if normalised in PROMOTION_TYPES else "other"


# --- datas, textos e fornecedor (ADR-0017, decisão d) -----------------------
#
# O coletor LIMPA na escrita; a API só ADMITE na leitura e não conserta nada. Estas
# funções valem para o que o LLM devolve como texto livre.

# Uma data do contrato: AAAA-MM-DD com dígitos ASCII. Não se usa `date.fromisoformat`
# sozinho porque ele também aceita "20261130" e "2026-W48-1".
_ISO_DATE = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")
MIN_YEAR, MAX_YEAR = 2000, 2100

_CONTROL_CHARS = re.compile(r"[\x00-\x1f\x7f-\x9f]")
_WHITESPACE = re.compile(r"\s+")

PROMOTION_NAME_MAX_CHARS = 120
DISCOUNT_MAX_CHARS = 80
REASON_MAX_CHARS = 300
LIST_MAX_ITEMS = 20
LIST_ITEM_MAX_CHARS = 40

# O conjunto fechado de fornecedores: os do site (`frontend/src/lib/providers.ts`) mais os
# `vendor_hint` do `sources.yaml`. Cada linha é (nome canônico, apelidos); os apelidos já
# estão em palavras minúsculas sem acento nem pontuação, e só casam como palavra inteira.
_VENDOR_ALIASES: tuple[tuple[str, tuple[str, ...]], ...] = (
    ("aws", ("aws", "amazon web services", "amazon")),
    ("microsoft", ("microsoft", "azure")),
    ("google cloud", ("google cloud", "google", "gcp")),
    ("cisco", ("cisco",)),
    ("comptia", ("comptia",)),
    ("hashicorp", ("hashicorp",)),
    ("linux foundation", ("linux foundation",)),
    ("red hat", ("red hat", "redhat")),
    ("vmware", ("vmware",)),
    ("canonical", ("canonical", "ubuntu")),
    ("oracle", ("oracle",)),
    ("docker", ("docker",)),
    ("elastic", ("elastic", "elasticsearch")),
    ("databricks", ("databricks",)),
    ("neo4j", ("neo4j",)),
    ("tutorials dojo", ("tutorials dojo",)),
    ("sas", ("sas",)),
    ("petri it", ("petri it", "petri")),
    ("packet pilot", ("packet pilot",)),
    ("infoq", ("infoq",)),
    ("confluent", ("confluent",)),
    ("certiport", ("certiport",)),
)
VENDORS = frozenset(name for name, _ in _VENDOR_ALIASES)


def clean_iso_date(value: str | None) -> str | None:
    """A data como AAAA-MM-DD, se for uma data de calendário real de 2000 a 2100; senão None."""
    if not isinstance(value, str):
        return None
    text = value.strip()
    if not _ISO_DATE.fullmatch(text):
        return None
    try:
        day = date(int(text[0:4]), int(text[5:7]), int(text[8:10]))
    except ValueError:  # "2026-02-30"
        return None
    return text if MIN_YEAR <= day.year <= MAX_YEAR else None


def clean_text(value: str | None, max_chars: int) -> str | None:
    """O texto sem caracteres de controle, com os espaços juntos e cortado em `max_chars`."""
    if not isinstance(value, str):
        return None
    cleaned = _WHITESPACE.sub(" ", _CONTROL_CHARS.sub(" ", value)).strip()
    if not cleaned:
        return None
    return cleaned[:max_chars].rstrip()


def clean_text_list(values: list[str] | None, max_items: int, max_chars: int) -> list[str] | None:
    """A lista com cada item limpo, os vazios descartados e no máximo `max_items`; senão None."""
    if not isinstance(values, list):
        return None
    cleaned: list[str] = []
    for value in values:
        text = clean_text(value, max_chars)
        if text is not None:
            cleaned.append(text)
        if len(cleaned) >= max_items:
            break
    return cleaned or None


def _vendor_words(text: str) -> str:
    """Minúsculas, sem acento nem pontuação, espaços únicos: "Microsoft®" -> "microsoft"."""
    decomposed = unicodedata.normalize("NFKD", text)
    unaccented = "".join(c for c in decomposed if not unicodedata.combining(c))
    return " ".join(re.sub(r"[^a-z0-9]+", " ", unaccented.lower()).split())


def normalise_vendor(raw: str | None) -> str | None:
    """O nome canônico do fornecedor ("Amazon Web Services" -> "aws"), `other` se não for um
    conhecido, e None se não veio fornecedor."""
    if not isinstance(raw, str):
        return None
    words = _vendor_words(raw)
    if not words:
        return None
    padded = f" {words} "
    for name, aliases in _VENDOR_ALIASES:
        if any(f" {alias} " in padded for alias in aliases):
            return name
    return "other"


def sanitize(event: ExtractedEvent) -> ExtractedEvent:
    """Uma CÓPIA do evento com tudo que o LLM devolve já limpo: código, URL, tipo, confiança,
    datas, textos e fornecedor."""
    start = clean_iso_date(event.start_date)
    end = clean_iso_date(event.end_date)
    # As datas ISO ordenam como texto. Um fim antes do início é, quase certo, as duas trocadas
    # pelo LLM, e não dá para saber qual vale: descartam-se as duas.
    if start is not None and end is not None and end < start:
        start = end = None

    return event.model_copy(
        update={
            "voucher_code": clean_voucher_code(event.voucher_code),
            "registration_url": safe_http_url(event.registration_url),
            "promotion_type": normalise_promotion_type(event.promotion_type),
            # O pydantic já limita a confiança ao criar o evento, mas `model_copy` e
            # `model_construct` não validam: aqui não se confia que alguém já limpou.
            "confidence": max(0.0, min(1.0, event.confidence)),
            "vendor": normalise_vendor(event.vendor),
            "promotion_name": clean_text(event.promotion_name, PROMOTION_NAME_MAX_CHARS),
            "discount": clean_text(event.discount, DISCOUNT_MAX_CHARS),
            "reason": clean_text(event.reason, REASON_MAX_CHARS),
            "certifications": clean_text_list(event.certifications, LIST_MAX_ITEMS, LIST_ITEM_MAX_CHARS),
            "regions": clean_text_list(event.regions, LIST_MAX_ITEMS, LIST_ITEM_MAX_CHARS),
            "start_date": start,
            "end_date": end,
        }
    )
