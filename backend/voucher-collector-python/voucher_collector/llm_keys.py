"""De onde vêm as chaves do LLM (GROQ_API_KEY e GEMINI_API_KEY).

O job roda no Azure Container Apps e liga a cada hora. A ordem é:

1. As variáveis de ambiente, se existirem: desenvolvimento local, ou chaves
   injetadas por outro meio (por exemplo, uma referência ao Key Vault).
2. Senão, o Infisical. O job pede um token à sua identidade gerenciada da Azure,
   troca esse token por acesso ao Infisical (Azure Auth) e lê os segredos do
   ambiente e da pasta configurados. Assim nenhuma chave passa pelo Terraform,
   pelo estado dele nem pelo GitHub.

Configuração do Infisical (nada disso é segredo): INFISICAL_IDENTITY_ID,
INFISICAL_PROJECT_ID, INFISICAL_ENVIRONMENT; opcionais INFISICAL_URL (padrão: a
nuvem do Infisical), INFISICAL_SECRET_PATH (padrão "/"), INFISICAL_AZURE_RESOURCE
(a audiência do token, padrão "https://management.azure.com/") e AZURE_CLIENT_ID
(só se a identidade for "de usuário").

As mensagens de erro dizem só o passo que falhou, nomes de variáveis e o status
HTTP: nunca o corpo de uma resposta, um token ou um valor.

O formato das chamadas segue a documentação do Infisical e da Azure, mas ainda
não foi confirmado contra o Infisical real dentro de um Container Apps Job: a
documentação do Infisical não cita Container Apps. Esse é o teste de validação.
"""

from __future__ import annotations

import logging
from collections.abc import Mapping
from typing import Any, Final

import httpx

logger = logging.getLogger(__name__)

# As chaves que o coletor usa. O job precisa de pelo menos uma.
WANTED_KEYS: Final = ("GROQ_API_KEY", "GEMINI_API_KEY")

_REQUIRED_INFISICAL: Final = ("INFISICAL_IDENTITY_ID", "INFISICAL_PROJECT_ID", "INFISICAL_ENVIRONMENT")
_DEFAULT_URL: Final = "https://app.infisical.com"
_DEFAULT_RESOURCE: Final = "https://management.azure.com/"
_IDENTITY_API_VERSION: Final = "2019-08-01"
_TIMEOUT_SECONDS: Final = 20.0


class KeysUnavailable(Exception):
    """Não foi possível obter as chaves. A mensagem é segura para imprimir."""


async def load_llm_keys(
    env: Mapping[str, str], *, client: httpx.AsyncClient | None = None
) -> dict[str, str]:
    """As chaves do LLM que existirem, por nome. Levanta `KeysUnavailable` se não houver nenhuma."""
    from_env = {name: env[name] for name in WANTED_KEYS if env.get(name)}
    if from_env:
        return from_env

    missing = [name for name in _REQUIRED_INFISICAL if not env.get(name)]
    if missing:
        raise KeysUnavailable(
            "sem GROQ_API_KEY nem GEMINI_API_KEY no ambiente e sem a configuração do Infisical: "
            "faltam " + ", ".join(missing)
        )

    if client is not None:
        return await _from_infisical(env, client)
    async with httpx.AsyncClient(timeout=_TIMEOUT_SECONDS) as own_client:
        return await _from_infisical(env, own_client)


async def _from_infisical(env: Mapping[str, str], client: httpx.AsyncClient) -> dict[str, str]:
    azure_token = await _azure_identity_token(env, client)
    infisical_token = await _infisical_login(env, client, azure_token)
    keys = await _read_keys(env, client, infisical_token)
    logger.info("chaves do LLM: %d vinda(s) do Infisical", len(keys))
    return keys


async def _azure_identity_token(env: Mapping[str, str], client: httpx.AsyncClient) -> str:
    endpoint, header = env.get("IDENTITY_ENDPOINT"), env.get("IDENTITY_HEADER")
    if not endpoint or not header:
        raise KeysUnavailable(
            "identidade gerenciada da Azure indisponível: faltam IDENTITY_ENDPOINT e IDENTITY_HEADER "
            "(o job precisa rodar no Container Apps com a identidade habilitada)"
        )
    params = {
        "resource": env.get("INFISICAL_AZURE_RESOURCE") or _DEFAULT_RESOURCE,
        "api-version": _IDENTITY_API_VERSION,
    }
    if env.get("AZURE_CLIENT_ID"):
        params["client_id"] = env["AZURE_CLIENT_ID"]
    data = await _json(
        client, "token da identidade da Azure", "GET", endpoint, params=params,
        headers={"X-IDENTITY-HEADER": header},
    )
    return _field(data, "access_token", "token da identidade da Azure")


async def _infisical_login(env: Mapping[str, str], client: httpx.AsyncClient, azure_token: str) -> str:
    # A API recusa campos além destes dois (additionalProperties: false).
    data = await _json(
        client, "login no Infisical", "POST", f"{_base_url(env)}/api/v1/auth/azure-auth/login",
        json={"identityId": env["INFISICAL_IDENTITY_ID"], "jwt": azure_token},
    )
    return _field(data, "accessToken", "login no Infisical")


async def _read_keys(env: Mapping[str, str], client: httpx.AsyncClient, token: str) -> dict[str, str]:
    data = await _json(
        client, "leitura dos segredos no Infisical", "GET", f"{_base_url(env)}/api/v4/secrets",
        params={
            "projectId": env["INFISICAL_PROJECT_ID"],
            "environment": env["INFISICAL_ENVIRONMENT"],
            "secretPath": env.get("INFISICAL_SECRET_PATH") or "/",
        },
        headers={"Authorization": f"Bearer {token}"},
    )
    secrets = data.get("secrets") if isinstance(data, dict) else None
    if not isinstance(secrets, list):
        raise KeysUnavailable("leitura dos segredos no Infisical: resposta sem a lista de segredos")
    found = {
        item["secretKey"]: item["secretValue"]
        for item in secrets
        if isinstance(item, dict)
        and item.get("secretKey") in WANTED_KEYS
        and isinstance(item.get("secretValue"), str)
        and item["secretValue"]
    }
    if not found:
        raise KeysUnavailable(
            "o Infisical não tem " + " nem ".join(WANTED_KEYS) + " nesse ambiente e pasta"
        )
    return found


def _base_url(env: Mapping[str, str]) -> str:
    return (env.get("INFISICAL_URL") or _DEFAULT_URL).rstrip("/")


def _field(data: Any, name: str, step: str) -> str:
    value = data.get(name) if isinstance(data, dict) else None
    if not isinstance(value, str) or not value:
        raise KeysUnavailable(f"{step}: a resposta veio sem {name}")
    return value


async def _json(client: httpx.AsyncClient, step: str, method: str, url: str, **kwargs: Any) -> Any:
    try:
        response = await client.request(method, url, **kwargs)
    except httpx.HTTPError as exc:
        # Só o tipo do erro: a mensagem de um erro de rede pode trazer o endereço ou um token.
        raise KeysUnavailable(f"{step}: {type(exc).__name__}") from None
    if response.status_code != 200:
        # Nunca o corpo: um erro pode repetir o token enviado.
        raise KeysUnavailable(f"{step}: HTTP {response.status_code}")
    try:
        return response.json()
    except ValueError:
        raise KeysUnavailable(f"{step}: a resposta não é JSON") from None
