"""Testes de `llm_keys`: de onde vêm as chaves do LLM quando o job roda na Azure.

O job (Container Apps Job) liga a cada hora e precisa de GROQ_API_KEY e
GEMINI_API_KEY. A ordem é:

  1. as variáveis de ambiente, se existirem (desenvolvimento local, ou chaves
     injetadas por outro meio, como uma referência ao Key Vault);
  2. senão, o Infisical: o job pede um token à sua identidade gerenciada da Azure,
     troca esse token por acesso ao Infisical (Azure Auth) e lê os segredos.

Os testes usam um servidor falso (`httpx.MockTransport`): nenhuma rede, nenhum
segredo de verdade. O formato das chamadas segue a documentação do Infisical
(POST /api/v1/auth/azure-auth/login com `identityId` e `jwt`; GET /api/v4/secrets
com `projectId`, `environment` e `secretPath`) e a da Azure (token pelo
IDENTITY_ENDPOINT com o cabeçalho X-IDENTITY-HEADER). Nada disso foi testado
contra o Infisical real: isso é o teste de validação do criador.
"""

import asyncio
import json
import logging

import httpx
import pytest

from voucher_collector.llm_keys import KeysUnavailable, load_llm_keys

JWT_AZURE = "jwt-da-azure-secreto"
TOKEN_INFISICAL = "token-do-infisical-secreto"
VALOR_GROQ = "valor-groq-secreto"
VALOR_GEMINI = "valor-gemini-secreto"

AMBIENTE_AZURE = {
    "IDENTITY_ENDPOINT": "http://127.0.0.1:42356/msi/token",
    "IDENTITY_HEADER": "cabecalho-rotativo",
    "INFISICAL_IDENTITY_ID": "id-da-identidade",
    "INFISICAL_PROJECT_ID": "id-do-projeto",
    "INFISICAL_ENVIRONMENT": "coletor",
}


class ServidorFalso:
    """Responde às três chamadas do fluxo e guarda cada requisição."""

    def __init__(self, *, login_status=200, segredos=None, segredos_status=200, falha=None):
        self.requisicoes: list[httpx.Request] = []
        self.login_status = login_status
        self.segredos_status = segredos_status
        self.falha = falha
        self.segredos = (
            segredos
            if segredos is not None
            else [
                {"secretKey": "GROQ_API_KEY", "secretValue": VALOR_GROQ},
                {"secretKey": "GEMINI_API_KEY", "secretValue": VALOR_GEMINI},
                {"secretKey": "OUTRO_SEGREDO", "secretValue": "nao-e-do-coletor"},
            ]
        )

    def __call__(self, request: httpx.Request) -> httpx.Response:
        self.requisicoes.append(request)
        if self.falha is not None:
            raise self.falha
        if request.url.path == "/msi/token":
            return httpx.Response(200, json={"access_token": JWT_AZURE, "token_type": "Bearer"})
        if request.url.path == "/api/v1/auth/azure-auth/login":
            if self.login_status != 200:
                return httpx.Response(self.login_status, json={"message": f"negado {JWT_AZURE}"})
            return httpx.Response(
                200,
                json={
                    "accessToken": TOKEN_INFISICAL,
                    "expiresIn": 7200,
                    "accessTokenMaxTTL": 7200,
                    "tokenType": "Bearer",
                },
            )
        if request.url.path == "/api/v4/secrets":
            if self.segredos_status != 200:
                return httpx.Response(self.segredos_status, json={"message": "erro"})
            return httpx.Response(200, json={"secrets": self.segredos, "imports": []})
        return httpx.Response(404)

    def cliente(self) -> httpx.AsyncClient:
        return httpx.AsyncClient(transport=httpx.MockTransport(self))

    def pedido(self, caminho: str) -> httpx.Request:
        return next(r for r in self.requisicoes if r.url.path == caminho)


def carregar(env, servidor: ServidorFalso):
    async def tudo():
        async with servidor.cliente() as cliente:
            return await load_llm_keys(env, client=cliente)

    return asyncio.run(tudo())


# --- 1. variáveis de ambiente ---------------------------------------------------


def test_as_variaveis_de_ambiente_valem_e_nao_chamam_ninguem():
    servidor = ServidorFalso()

    chaves = carregar({"GROQ_API_KEY": "do-ambiente", **AMBIENTE_AZURE}, servidor)

    assert chaves == {"GROQ_API_KEY": "do-ambiente"}
    assert servidor.requisicoes == []


def test_so_uma_chave_no_ambiente_ja_basta():
    assert carregar({"GEMINI_API_KEY": "g"}, ServidorFalso()) == {"GEMINI_API_KEY": "g"}


def test_variavel_vazia_conta_como_ausente():
    with pytest.raises(KeysUnavailable):
        carregar({"GROQ_API_KEY": "", "GEMINI_API_KEY": ""}, ServidorFalso())


# --- 2. nem ambiente nem Infisical configurado ------------------------------------


def test_sem_chave_e_sem_infisical_diz_o_que_falta_so_pelos_nomes():
    with pytest.raises(KeysUnavailable) as erro:
        carregar({}, ServidorFalso())

    texto = str(erro.value)
    for nome in ("INFISICAL_IDENTITY_ID", "INFISICAL_PROJECT_ID", "INFISICAL_ENVIRONMENT"):
        assert nome in texto


def test_infisical_pela_metade_diz_so_o_que_falta():
    parcial = {"INFISICAL_IDENTITY_ID": "x", "INFISICAL_PROJECT_ID": "y"}

    with pytest.raises(KeysUnavailable) as erro:
        carregar(parcial, ServidorFalso())

    assert "INFISICAL_ENVIRONMENT" in str(erro.value)
    assert "INFISICAL_IDENTITY_ID" not in str(erro.value)


# --- 3. o fluxo do Infisical -----------------------------------------------------


def test_busca_as_duas_chaves_no_infisical_e_ignora_os_outros_segredos():
    servidor = ServidorFalso()

    chaves = carregar(AMBIENTE_AZURE, servidor)

    assert chaves == {"GROQ_API_KEY": VALOR_GROQ, "GEMINI_API_KEY": VALOR_GEMINI}


def test_pede_o_token_da_identidade_com_o_cabecalho_e_a_audiencia_padrao():
    servidor = ServidorFalso()

    carregar(AMBIENTE_AZURE, servidor)

    pedido = servidor.pedido("/msi/token")
    assert pedido.method == "GET"
    assert pedido.headers["X-IDENTITY-HEADER"] == "cabecalho-rotativo"
    assert pedido.url.params["resource"] == "https://management.azure.com/"
    assert pedido.url.params["api-version"] == "2019-08-01"
    assert "client_id" not in pedido.url.params


def test_identidade_de_usuario_manda_o_client_id():
    servidor = ServidorFalso()

    carregar({**AMBIENTE_AZURE, "AZURE_CLIENT_ID": "id-do-cliente"}, servidor)

    assert servidor.pedido("/msi/token").url.params["client_id"] == "id-do-cliente"


def test_a_audiencia_pode_ser_trocada():
    servidor = ServidorFalso()

    carregar({**AMBIENTE_AZURE, "INFISICAL_AZURE_RESOURCE": "https://outra/"}, servidor)

    assert servidor.pedido("/msi/token").url.params["resource"] == "https://outra/"


def test_o_login_manda_json_com_so_identityId_e_jwt():
    servidor = ServidorFalso()

    carregar(AMBIENTE_AZURE, servidor)

    pedido = servidor.pedido("/api/v1/auth/azure-auth/login")
    assert pedido.method == "POST"
    assert pedido.headers["content-type"].startswith("application/json")
    # A API recusa campos a mais (additionalProperties: false).
    assert json.loads(pedido.content) == {"identityId": "id-da-identidade", "jwt": JWT_AZURE}


def test_le_os_segredos_do_ambiente_e_da_pasta_certos_com_o_token_do_infisical():
    servidor = ServidorFalso()

    carregar({**AMBIENTE_AZURE, "INFISICAL_SECRET_PATH": "/coletor"}, servidor)

    pedido = servidor.pedido("/api/v4/secrets")
    assert pedido.method == "GET"
    assert pedido.headers["Authorization"] == f"Bearer {TOKEN_INFISICAL}"
    assert pedido.url.params["projectId"] == "id-do-projeto"
    assert pedido.url.params["environment"] == "coletor"
    assert pedido.url.params["secretPath"] == "/coletor"


def test_pasta_padrao_e_a_raiz_e_o_servidor_padrao_e_o_da_nuvem_do_infisical():
    servidor = ServidorFalso()

    carregar(AMBIENTE_AZURE, servidor)

    pedido = servidor.pedido("/api/v4/secrets")
    assert pedido.url.params["secretPath"] == "/"
    assert pedido.url.host == "app.infisical.com"


def test_um_servidor_proprio_do_infisical_pode_ser_configurado():
    servidor = ServidorFalso()

    carregar({**AMBIENTE_AZURE, "INFISICAL_URL": "https://infisical.exemplo.org/"}, servidor)

    assert servidor.pedido("/api/v4/secrets").url.host == "infisical.exemplo.org"


def test_so_uma_das_chaves_no_infisical_basta_para_o_job():
    servidor = ServidorFalso(segredos=[{"secretKey": "GEMINI_API_KEY", "secretValue": VALOR_GEMINI}])

    assert carregar(AMBIENTE_AZURE, servidor) == {"GEMINI_API_KEY": VALOR_GEMINI}


# --- 4. falhas: dizem o que deu errado, nunca o segredo ---------------------------


def test_fora_da_azure_diz_que_falta_a_identidade_gerenciada():
    sem_azure = {k: v for k, v in AMBIENTE_AZURE.items() if not k.startswith("IDENTITY_")}

    with pytest.raises(KeysUnavailable) as erro:
        carregar(sem_azure, ServidorFalso())

    assert "IDENTITY_ENDPOINT" in str(erro.value)


def test_login_negado_diz_o_passo_e_o_status_sem_vazar_o_token_da_azure():
    servidor = ServidorFalso(login_status=401)

    with pytest.raises(KeysUnavailable) as erro:
        carregar(AMBIENTE_AZURE, servidor)

    texto = str(erro.value)
    assert "401" in texto and "login" in texto.lower()
    assert JWT_AZURE not in texto  # o corpo da resposta repetia o JWT: não pode vazar


def test_erro_ao_ler_os_segredos_diz_o_status_sem_vazar_o_token():
    servidor = ServidorFalso(segredos_status=403)

    with pytest.raises(KeysUnavailable) as erro:
        carregar(AMBIENTE_AZURE, servidor)

    assert "403" in str(erro.value)
    assert TOKEN_INFISICAL not in str(erro.value)


def test_sem_nenhuma_das_chaves_no_ambiente_do_infisical_diz_os_nomes_que_faltam():
    servidor = ServidorFalso(segredos=[{"secretKey": "OUTRO", "secretValue": "x"}])

    with pytest.raises(KeysUnavailable) as erro:
        carregar(AMBIENTE_AZURE, servidor)

    assert "GROQ_API_KEY" in str(erro.value) and "GEMINI_API_KEY" in str(erro.value)
    assert "x" != str(erro.value)


def test_segredo_com_valor_vazio_nao_conta():
    servidor = ServidorFalso(segredos=[{"secretKey": "GROQ_API_KEY", "secretValue": ""}])

    with pytest.raises(KeysUnavailable):
        carregar(AMBIENTE_AZURE, servidor)


def test_erro_de_rede_vira_keysunavailable_so_com_o_tipo_do_erro():
    servidor = ServidorFalso(falha=httpx.ConnectError(f"sem rede {JWT_AZURE}"))

    with pytest.raises(KeysUnavailable) as erro:
        carregar(AMBIENTE_AZURE, servidor)

    assert "ConnectError" in str(erro.value)
    assert JWT_AZURE not in str(erro.value)


def test_resposta_que_nao_e_json_vira_keysunavailable():
    def lixo(request: httpx.Request) -> httpx.Response:
        return httpx.Response(200, text="<html>502</html>")

    async def tudo():
        async with httpx.AsyncClient(transport=httpx.MockTransport(lixo)) as cliente:
            return await load_llm_keys(AMBIENTE_AZURE, client=cliente)

    with pytest.raises(KeysUnavailable):
        asyncio.run(tudo())


def test_nenhum_valor_nem_token_aparece_no_log(caplog):
    servidor = ServidorFalso()
    caplog.set_level(logging.DEBUG)

    carregar(AMBIENTE_AZURE, servidor)

    registro = caplog.text
    for segredo in (JWT_AZURE, TOKEN_INFISICAL, VALOR_GROQ, VALOR_GEMINI):
        assert segredo not in registro
