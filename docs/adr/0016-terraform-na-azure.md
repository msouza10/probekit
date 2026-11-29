# ADR-0016: Terraform na Azure, autenticação do workflow, imagem do job e chaves do LLM

## Status

Proposta (2026-11-29). As escolhas de (a), (b), (d) e (e) são do criador, feitas na conversa de 2026-11-29; o status passa a Aceita quando ele revisar este texto. Os itens (c) e (f) ficam fora desta ADR (ver _Fora desta ADR_). Contexto e desenho no [spec dos descontos de certificações](../superpowers/specs/2026-11-24-probekit-descontos-certificacoes-design.md). O que falta confirmar está em _Validação_.

Atualização (2026-11-29, antes da aceitação): a decisão (b) foi trocada. A recomendação inicial era uma raiz de Terraform própria; o criador escolheu o padrão que o projeto já usa, o **módulo da raiz atual**. A raiz própria passou para as _Alternativas_.

Esta ADR **substitui um item da [ADR-0012](./0012-coletor-de-descontos-em-container-apps-job.md)**: o item _Segredos_ (chaves do Groq e do Gemini como _secrets_ do job, lidos por `secretref`). As demais decisões da 0012 seguem valendo.

## Contexto

O coletor roda como Azure Container Apps Job, e o banco é um Cosmos DB, os dois na Azure ([ADR-0012](./0012-coletor-de-descontos-em-container-apps-job.md) e [ADR-0013](./0013-banco-de-descontos-no-cosmos-db.md)). Hoje o Terraform do projeto só cria recursos na OCI, e o workflow "Deploy API" também faz SSH nas VMs. A [ADR-0014](./0014-leitura-dos-descontos-pela-api-go.md) deixou em aberto como o Terraform na Azure se autentica.

Quatro perguntas dependiam disto:

- Como o workflow do GitHub entra na Azure para rodar o Terraform, sem guardar um segredo num repositório público.
- Se o Terraform da Azure fica na mesma raiz do da OCI ou numa raiz própria.
- Como a tag nova da imagem do coletor chega ao job.
- Como as chaves do Groq e do Gemini chegam ao job, que roda dentro da Azure e **não passa pelo GitHub**.

O que as ADRs anteriores já estabelecem e pesa aqui:

- O Infisical é a fonte dos segredos do projeto, lido pelos workflows por OIDC ([ADR-0007](./0007-gestao-de-segredos-com-infisical.md)).
- O login do workflow no Infisical exporta **todos** os segredos do ambiente `prod` para o job, inclusive os que ele não usa ([ADR-0007](./0007-gestao-de-segredos-com-infisical.md) e [ADR-0008](./0008-deploy-do-site-pelo-github-actions.md)). Por isso o token da Cloudflare ficou fora do Infisical.
- O `apply` roda no ambiente `production`, que exige um revisor, e aplica o plano que o `plan` gerou e foi revisado.
- Um Cosmos DB só aceita o free tier **na criação** da conta ([ADR-0013](./0013-banco-de-descontos-no-cosmos-db.md)).

## Decisão

### (a) O workflow entra na Azure por OIDC

O workflow do GitHub se autentica na Azure por **federação OIDC**, sem segredo guardado. O repositório cita só os **identificadores** (cliente, tenant e assinatura), que não são segredos e ficam em variáveis do ambiente do GitHub. A credencial federada vale só para este repositório e para os ambientes do workflow (o `plan`, sem aprovação, e o `production`, com revisor), como no _Deploy_ da OCI.

### (b) Um módulo da raiz atual: `infra/terraform/azure`

Os recursos da Azure ficam em `infra/terraform/azure`, chamados pelo `main.tf` de `infra/terraform` por `module "azure"`, como já acontece com `oci/` e `cloudflare/`. O provedor `azurerm` (versão fixada), o `provider` e o backend ficam na raiz, e o **estado é o mesmo** da OCI e da Cloudflare. O módulo tem só recursos, variáveis e saídas. Os motivos:

- Segue o padrão que o projeto já usa: cada serviço é um módulo, e provedores, variáveis e saídas ficam num lugar só.
- Um só `plan` e um só `apply`. O workflow "Deploy API" já tem o `plan` no ambiente `plan`, o plano criptografado, o `apply` no `production` com revisor e o login por OIDC (`id-token: write`).
- Um só estado para proteger e conferir.

O que isso custa está em _Consequências_.

### (d) A tag nova da imagem chega ao job por variável do Terraform, alterada em PR

A imagem do coletor é referenciada **pelo SHA**, numa variável do Terraform. Uma versão nova é um PR que muda essa variável: o `plan` mostra a troca, um revisor aprova no ambiente `production` e o `apply` a aplica. O estado declarado e o estado real do job nunca divergem.

### (e) As chaves do LLM ficam no Infisical e o job as lê ao iniciar

- As chaves (`GROQ_API_KEY` e `GEMINI_API_KEY`) ficam no Infisical, num **ambiente ou pasta só do coletor**. Não entram no ambiente `prod` atual, pelo motivo da ADR-0008: os workflows de infraestrutura leem aquele ambiente inteiro.
- Uma **identidade de máquina** do Infisical, restrita a esse ambiente ou pasta, autentica por **Azure Auth**: o job pede um token à sua **identidade gerenciada** da Azure e o troca por acesso ao Infisical. Não existe segredo para guardar.
- O coletor lê as duas chaves **ao iniciar**, em `voucher_collector/llm_keys.py`. As variáveis de ambiente `GROQ_API_KEY` e `GEMINI_API_KEY`, se existirem, têm prioridade (desenvolvimento local, ou chaves injetadas por outro meio).
- **Nenhuma chave passa pelo Terraform, pelo estado dele ou pelo GitHub.** O job recebe só configuração, sem valor secreto: `INFISICAL_IDENTITY_ID`, `INFISICAL_PROJECT_ID` e `INFISICAL_ENVIRONMENT`, e opcionalmente a URL, a pasta e a audiência do token. O repositório cita só os nomes.

### Fora desta ADR

- **(c) Assinatura, grupo de recursos e alerta de orçamento.** A ADR-0012 já decidiu assinatura pay-as-you-go com alerta de orçamento. Os nomes e o valor do alerta são parâmetros do Terraform, sem segredo, e o criador os define ao escrever o código.
- **(f) O certificado do Entra da API Go nas VMs.** Só importa quando a rota real da API existir e fica para a decisão dessa tarefa.

## Alternativas consideradas

### Segredo de service principal guardado no GitHub (para a)

Um _client secret_ do Entra como secret do ambiente do GitHub.

**Motivo da não escolha:** é um segredo que expira, precisa de rotação e fica num repositório público. A federação OIDC elimina o segredo.

### Uma raiz própria, com provedor, backend e estado próprios (para b)

`infra/terraform/azure` como uma raiz independente, com um `deploy-azure.yml` só para ela. Era a recomendação inicial.

**Motivo da não escolha:** o criador prefere o padrão do projeto, em que cada serviço é um módulo da raiz. O que a raiz própria daria é isolamento: um `plan` da Azure sem tocar a OCI, um revisor olhando uma coisa de cada vez e a conta do Cosmos (free tier só na criação) num estado separado. Como esse risco fica, a conta tem `prevent_destroy` no código.

### `az containerapp job update` direto do build (para d)

O workflow que constrói a imagem atualiza o job.

**Motivo da não escolha:** o estado real passa a divergir do Terraform, que precisaria de `ignore_changes` na imagem. A troca de versão não passa por um `plan` revisado.

### O build disparando o `apply` (para d)

**Motivo da não escolha:** quebra a regra de que um revisor aprova o plano no ambiente `production` antes de ele ser aplicado.

### Chaves como variável do Terraform, _secrets_ do job por `secretref` (para e)

Era o que a ADR-0012 previa.

**Motivo da não escolha:** o valor da chave entra no **estado** do Terraform, então o bucket do estado passaria a ser o lugar mais sensível do projeto.

### Infisical sincronizado com um Key Vault, referenciado pelo job (para e)

O Infisical copia os segredos para um Azure Key Vault, e o job os lê por referência, com a identidade gerenciada.

**Motivo da não escolha (por ora):** acrescenta um recurso (o Key Vault), uma integração com uma credencial para o Infisical escrever nele e custo por operação. É o **plano B**: se o Azure Auth do Infisical não funcionar dentro de um Container Apps Job, o coletor continua o mesmo, porque já aceita as chaves por variável de ambiente.

### Injeção das chaves no deploy, pelo workflow (para e)

O workflow lê o Infisical e grava o segredo no job com `az containerapp job secret set`.

**Motivo da não escolha:** o login do workflow exporta o ambiente inteiro (ADR-0007 e ADR-0008), e o Terraform precisaria ignorar o valor do segredo, divergindo do estado declarado.

## Consequências

### Positivas

- Nenhum segredo de credencial no repositório nem no GitHub: o workflow usa OIDC, e o job usa a sua identidade gerenciada.
- As chaves do LLM existem em um único lugar, o Infisical. Trocar uma chave é mudar nele, sem `apply` nem PR.
- O `apply` continua revisado e aprovado no `production`, e o estado declarado do job é o real.
- Um padrão só para os três provedores: um `plan` e um `apply` revisados, e um estado.

### Negativas

- **O estado e o `apply` são compartilhados com a OCI e a Cloudflare.** O revisor lê os três no mesmo `plan`, e um erro de OCI ou de Cloudflare no plano trava também uma mudança do coletor. Para a conta do Cosmos (free tier só na criação), o `prevent_destroy` faz um `plan` que a recriaria falhar em vez de apagar o histórico.
- O `apply` do "Deploy API" é seguido dos passos de SSH nas VMs. Uma mudança só da Azure também passa por eles (a conferir no workflow).
- O `plan` passa a precisar da credencial da Azure e das variáveis do módulo (`cosmos_account_name`, `budget_alert_email`, `collector_image`, `infisical_identity_id` e `infisical_project_id`), como variáveis do ambiente do GitHub.
- **O job depende do Infisical a cada hora.** Se ele estiver fora do ar, a coleta daquela hora não roda (a execução seguinte tenta de novo, e o plano do Infisical é externo ao projeto).
- **A forma de autenticar não foi confirmada num Container Apps Job** (ver _Validação_). Se falhar, o plano B acrescenta o Key Vault.
- Uma versão nova do coletor exige um PR e um `apply` revisados, mais cerimônia do que atualizar o job direto.
- Uma identidade de máquina a mais no Infisical, e o plano gratuito limita o número de identidades (as fontes consultadas divergem sobre o limite).
- O estado da Azure pode conter atributos sensíveis das contas (por exemplo, as chaves do Cosmos enquanto estiverem ligadas). O bucket do estado precisa de acesso restrito e criptografia, como já exige o estado da OCI.

## Validação

Verificado em 2026-11-29, na documentação do Infisical e da Microsoft Learn:

- **Azure Auth do Infisical:** login por `POST /api/v1/auth/azure-auth/login`, com corpo JSON de **só dois campos**, `identityId` e `jwt` (a API recusa campos a mais). A resposta traz `accessToken`, `expiresIn`, `accessTokenMaxTTL` e `tokenType`. A audiência do token da Azure é configurada na identidade e vale `https://management.azure.com/` por padrão.
- **Leitura dos segredos:** `GET /api/v4/secrets`, com `projectId`, `environment` e `secretPath`, e o token do Infisical como _bearer_. A rota antiga de listagem está marcada como obsoleta.
- **SDK de Python do Infisical:** a página dele **não documenta** o Azure Auth (só universal, AWS, OIDC, LDAP e token). Por isso o coletor chama a API HTTP diretamente.
- **Identidade gerenciada no Container Apps:** o código obtém o token pelas variáveis `IDENTITY_ENDPOINT` e `IDENTITY_HEADER` (cabeçalho `X-IDENTITY-HEADER`), com `api-version` 2019-08-01 ou mais nova. A documentação descreve **aplicativos**.
- **Plano B:** o esquema do recurso de _job_ aceita _secrets_ com `keyVaultUrl` e `identity` (referência ao Key Vault por identidade gerenciada).
- **Plano gratuito do Infisical:** o próprio Infisical diz que ele inclui as integrações, para até 5 identidades. As fontes divergem nos valores dos planos pagos.

Verificado em 2026-11-29, numa cópia limpa de `infra/terraform`: `terraform fmt -check`, `terraform init -backend=false` e `terraform validate` passam com o módulo `azure` chamado pela raiz e o `azurerm` 5.15.0. Não houve `plan`, porque falta a credencial da Azure.

**Falta confirmar:**

- Que o Azure Auth do Infisical funciona dentro de um **Container Apps Job**. A página do Infisical lista VMs, App Service, Functions e AKS, e não cita Container Apps. É o teste do criador: um comando que imprime só os **nomes** das chaves que o job conseguiu ler, nunca os valores. Se falhar, a mensagem diz em qual passo (token da Azure, login ou leitura).
- Que um **job** (e não só um aplicativo) expõe `IDENTITY_ENDPOINT` e `IDENTITY_HEADER`. A página da Microsoft não diz.
- A página do Azure Auth do Infisical traz erros de cópia (um exemplo aponta para a rota do Google) e dois prazos de validade do token diferentes (2 horas e 30 dias). A API de referência é a fonte usada aqui.
- Quantas identidades de máquina o plano atual do Infisical já usa, e o limite vigente.
- Os detalhes da credencial federada por OIDC (assunto por ambiente, papéis mínimos, inclusive o de atribuir papéis ao job) serão verificados ao escrever o workflow de `plan` e `apply`.

## Referências

- [ADR-0007: gestão de segredos com Infisical](./0007-gestao-de-segredos-com-infisical.md)
- [ADR-0008: deploy do site pelo GitHub Actions](./0008-deploy-do-site-pelo-github-actions.md)
- [ADR-0012: coletor em Container Apps Job](./0012-coletor-de-descontos-em-container-apps-job.md)
- [ADR-0013: banco no Cosmos DB](./0013-banco-de-descontos-no-cosmos-db.md)
- [ADR-0014: leitura dos descontos pela API Go](./0014-leitura-dos-descontos-pela-api-go.md)
- [Infisical: Azure Auth](https://infisical.com/docs/documentation/platform/identities/azure-auth)
- [Infisical: API de login do Azure Auth](https://infisical.com/docs/api-reference/endpoints/azure-auth/login.md)
- [Infisical: listar segredos](https://infisical.com/docs/api-reference/endpoints/secrets/list.md)
- [Microsoft Learn: identidade gerenciada no Azure Container Apps](https://learn.microsoft.com/azure/container-apps/managed-identity)
- [Microsoft Learn: segredos no Azure Container Apps](https://learn.microsoft.com/azure/container-apps/manage-secrets)
- [Microsoft Learn: recurso `Microsoft.App/jobs`](https://learn.microsoft.com/en-us/azure/templates/microsoft.app/2025-01-01/jobs)
