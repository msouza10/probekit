# Runbook dos vouchers

Como ligar, verificar e diagnosticar a página de vouchers (descontos de certificações). O desenho e o porquê estão no [ADR-0017](./adr/0017-api-serve-os-descontos-por-arquivo-e-cache-de-borda.md), na [ADR-0014](./adr/0014-leitura-dos-descontos-pela-api-go.md) (a credencial) e no [ADR-0016](./adr/0016-terraform-na-azure.md) (a Azure). O estado das tarefas está nas issues e no Project, não aqui.

> O repositório é público. Aqui só aparecem **nomes** de variáveis e secrets, nunca valores, e nada de caminho interno das VMs.

## 1. Como os dados andam

```
coletor (Azure, de hora em hora) ──▶ Cosmos DB ──▶ API Go (OCI, a cada 5 min) ──▶ arquivo na VM
                                                                                      │
 navegador ◀── Cloudflare (cache de borda) ◀── GET /api/vouchers ◀── serve o arquivo ┘
```

- O **coletor** grava os itens já limpos (datas, textos e fornecedor) e sobrescreve o documento `last_run` a cada execução.
- A **API** lê só o `last_run` a cada 5 minutos (~1 RU). Só se o `finished_at` mudou, e a coleta não falhou, ela consulta os itens, aplica a regra de admissão e **regrava o arquivo** de forma atômica.
- A **rota** serve o arquivo. Sem o arquivo, responde `503` com `vouchers_unavailable`.
- A **Cloudflare** guarda a resposta pelo `s-maxage` (padrão 300 s). O pior atraso entre o dado chegar ao Cosmos e aparecer no site é de cerca de 10 minutos.

## 2. Ligar a feature, em ordem

Cada passo diz de quem é. Os que mexem em credencial ou em produção são do criador.

1. **O coletor roda** e há itens no Cosmos (Data Explorer → `vouchers` → Items). Se os itens são de antes da limpeza de datas e fornecedor, apague-os no Data Explorer: a próxima execução recoleta já limpos.
2. **A release da API com a rota está instalada nas VMs.** A rota só existe quando a API sabe onde fica o arquivo: o script de deploy dá ao serviço uma pasta de estado (`StateDirectory`), e a API deriva o arquivo de `STATE_DIRECTORY`, que o systemd define; `VOUCHERS_FILE` só sobrescreve. Sem a leitura do Cosmos ainda, a rota responde `503`.
3. **O app do Entra para a API ler o banco** (criador):
   - registre um app (por exemplo `probekit-api-reader`) e gere um certificado: `openssl req -x509 -newkey rsa:2048 -nodes -days 365 -keyout chave.pem -out cert.pem -subj "/CN=probekit-api-reader"`;
   - cadastre só o `cert.pem` (a parte pública) no app, em _Certificates & secrets_;
   - junte `cert.pem` e `chave.pem` num único arquivo PEM (é o que a API lê) e **não commite nada disso**;
   - dê ao principal de serviço o papel _Cosmos DB Built-in Data Reader_ com escopo **só no contêiner**: a variável `api_reader_principal_id` do Terraform da Azure faz essa atribuição, e o valor é o _Object ID_ do principal de serviço, não o _Application ID_.
4. **Cadastre no ambiente `production` do GitHub** (nomes, não valores):
   - Secrets: `API_ENTRA_CLIENT_CERT` (o PEM com certificado e chave), `API_ENTRA_CLIENT_ID`, `COSMOS_ENDPOINT` e `AZURE_TENANT_ID` (este já existe).
   - Variables: `COSMOS_DATABASE` e `COSMOS_CONTAINER`.
5. **Rode o "Deploy API".** O passo "Write voucher settings and Entra certificate to VMs" envia os dois arquivos às VMs; se faltar algum dos valores, ele diz qual e sai sem erro. O script instala a configuração e o certificado com permissão `0600` e acrescenta à configuração o caminho do certificado.
6. **Confira** (seção 3). Na primeira rodada, o arquivo aparece em até 5 minutos.
7. **Cloudflare:** rode o experimento do `s-maxage` (ADR-0017, _Validação_). A regra de cache definitiva já está no repositório (`infra/terraform/cloudflare/cache.tf`) e só passa a valer no `apply`: a zona aceita um ruleset por fase, então apague as regras de teste feitas à mão no painel **imediatamente antes** do `apply`, e só confira o `MISS` seguido de `HIT` depois dele. O token da Cloudflare do Terraform precisa da permissão de editar regras de cache da zona.
8. **Ligue o site:** crie a variável do repositório `VITE_ENABLE_VOUCHERS` com o valor `true` e rode o _Deploy Frontend_ (o próximo agendado também a lê). Só então a página, o item do menu e o destaque da Home vão ao ar.
9. **Atualize** `docs/architecture/arch.md` e a página de arquitetura do site, que descrevem o que está no ar hoje, e registre a data e a evidência na _Validação_ do ADR-0017.

## 3. Verificar

| O que olhar | Como | Resultado esperado |
|---|---|---|
| A rota responde | `curl -s -D - https://api.probekit.cc/api/vouchers -o /dev/null` | `HTTP/2 200`, `content-type: application/json`, `cache-control: public, max-age=60, s-maxage=300, stale-if-error=86400`, `access-control-allow-origin: *` |
| O documento é o esperado | `curl -s https://api.probekit.cc/api/vouchers` | `last_collected_at`, `generated_at` e `items`; nada de `next_cursor` |
| A coleta é recente | `last_collected_at` do documento | no máximo ~1 hora atrás, com margem dos 10 minutos |
| O cache de borda funciona | repita o `curl -D -` e olhe `cf-cache-status` e `age` | `MISS` e depois `HIT`, com `age` crescendo |
| Uma regravação aparece | espere uma coleta nova | `last_collected_at` muda sem reiniciar a API |
| A API leu o Cosmos | log da API (`journalctl -u probekit`) | linha `vouchers: arquivo regravado` |

## 4. Quando algo não bate

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| `503` com `vouchers_unavailable` | o arquivo ainda não foi gravado | veja o log da API: `COSMOS_* ausentes` ou `credencial do Entra inválida` apontam a configuração; `não consegui atualizar o arquivo` aponta o Cosmos ou o login |
| `last_collected_at` fica velho | o coletor falhou (a API mantém o arquivo antigo de propósito), ou a leitura do Cosmos está falhando (certificado expirado, rede) | veja o `last_run` no Data Explorer (`status`, `finished_at`) e o log da API |
| A lista é curta ou vazia | a regra de admissão é estrita: precisa de `vendor` e `discount_text` | confira no Data Explorer um item com `analysis.status = done`; afrouxar a regra é decisão do criador, com dado real |
| Um item sumiu | `hidden` verdadeiro, confiança abaixo de 0,5 ou um campo malformado (o Go descarta, não conserta) | veja o item no Data Explorer; o coletor limpa datas e links, então um item novo não deveria ter isso |
| `429` com `rate_limited` | mais de 50 pedidos em 5 minutos do mesmo IP à rota | a rota tem limite próprio; com o cache de borda quase nada chega à VM |
| `cf-cache-status` sempre `MISS` ou `DYNAMIC` | falta a regra de cache, ou a resposta não tem `Cache-Control` | confira a regra no painel ou no Terraform e o cabeçalho da origem |
| O `age` passa muito de `s-maxage` | o plano grátis impõe o piso de 2 horas de TTL de borda | é o cenário B do ADR-0017: versão na URL ou limpeza por evento |
| A página mostra o estado de erro | a rota respondeu erro, ou algo que não é a lista (o cliente recusa um `200` sem `items`) | veja a seção 3 e o log da API |

## 5. O certificado do Entra expira

- Anote a validade ao gerar o certificado, no calendário do criador. Se expirar, a API **continua servindo o último arquivo** e o erro aparece só no log: o visitante vê o `last_collected_at` envelhecer.
- Para renovar: gere um certificado novo, cadastre a parte pública no app (pode haver dois ao mesmo tempo), troque o secret `API_ENTRA_CLIENT_CERT`, rode o "Deploy API" e só depois remova o antigo do app.
- Nunca guarde a chave privada no repositório, num issue ou no chat.

## 6. Desligar e reverter

- **Esconder o site:** apague a variável `VITE_ENABLE_VOUCHERS` e publique de novo.
- **Parar de ler o Cosmos:** remova os valores do ambiente `production` e rode o "Deploy API" (o passo diz que a leitura fica desligada). A API segue servindo o arquivo que existir.
- **Tirar a rota:** a rota só existe com `STATE_DIRECTORY` (o systemd) ou `VOUCHERS_FILE`; sem as duas, `/api/vouchers` responde `404`.
- **Tirar o cache de borda:** apague a regra de cache ou apague `cache.tf` e aplique.
