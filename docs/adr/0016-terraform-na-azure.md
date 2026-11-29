# ADR-0016: Terraform na Azure, autenticação do workflow, imagem do job e chaves do LLM

## Status

Proposta (2026-11-29). As escolhas de (a), (b), (d) e (e) são do criador, feitas na conversa de 2026-11-29; o status passa a Aceita quando ele revisar este texto. Os itens (c) e (f) ficam fora desta ADR (ver _Fora desta ADR_). Contexto e desenho no [spec dos descontos de certificações](../superpowers/specs/2026-11-24-probekit-descontos-certificacoes-design.md). O que falta confirmar está em _Validação_.

Atualização (2026-11-29, antes da aceitação): a decisão (b) é a **raiz própria**. O criador chegou a escolher o módulo da raiz atual (o padrão do projeto), mas voltou à raiz própria no mesmo dia porque quer pipelines de deploy separados: um módulo compartilha o estado e o `apply` com a OCI e a Cloudflare, então dois workflows sobre ele planejariam os três.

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

### (b) Uma raiz de Terraform própria: `infra/terraform/azure`

O Terraform da Azure fica em `infra/terraform/azure`, com **provedor, backend e estado próprios** (a mesma conta de armazenamento do estado da OCI, com outra chave), separado da raiz atual, e com um workflow próprio, o `deploy-collector-python.yml`. Os motivos:

- O criador quer pipelines de deploy separados. Com o mesmo estado, qualquer workflow na raiz planeja e aplica os três provedores; só um estado próprio separa de verdade.
- O free tier do Cosmos só vale na criação, e um erro de ordem nessa conta é caro de desfazer. Isolar o estado evita que um `plan` da OCI toque nela.
- O "Deploy API" atual faz SSH nas VMs. Um `plan` da Azure no mesmo fluxo misturaria duas infraestruturas com ritmos e riscos diferentes.
- O revisor de um `apply` olha uma coisa de cada vez.

### (d) A tag nova da imagem chega ao job por uma variável do ambiente `plan` do GitHub

A imagem do coletor é referenciada **pelo SHA**, numa variável do Terraform (`collector_image`) que o workflow preenche a partir da variável `COLLECTOR_IMAGE` do ambiente `plan` do GitHub. O Terraform recusa qualquer valor que não termine no SHA de 40 caracteres (nunca `latest`). Uma versão nova é: quem aprova edita a variável com o SHA novo e dispara o `deploy-collector-python.yml`; o `plan` mostra a troca, um revisor aprova no ambiente `production` e o `apply` a aplica. O estado declarado e o estado real do job nunca divergem.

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

### Um módulo da raiz atual (para b)

Os recursos da Azure como mais um módulo do `main.tf` de `infra/terraform`, como `oci/` e `cloudflare/`, no mesmo estado e no mesmo workflow.

**Motivo da não escolha:** segue o padrão do projeto e é mais simples de começar, mas acopla os estados e os fluxos de `apply`: o criador quer o deploy da Azure separado do da API, e dois workflows sobre a mesma raiz planejariam os três provedores (separar com `-target` é desaconselhado pelo Terraform). A conta do Cosmos também merece um `plan` isolado.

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
- O estado da Azure é isolado do da OCI, e o deploy da Azure é separado do da API: um erro de um lado não trava o outro.

### Negativas

- **Mais um workflow e mais um estado para manter**, com o mesmo desenho do "Deploy API" (`plan` no ambiente `plan`, plano criptografado, `apply` no `production`).
- O padrão do projeto (cada serviço como módulo da raiz) não vale para a Azure, que passa a ter provedor e backend próprios.
- **O job depende do Infisical a cada hora.** Se ele estiver fora do ar, a coleta daquela hora não roda (a execução seguinte tenta de novo, e o plano do Infisical é externo ao projeto).
- **A forma de autenticar não foi confirmada num Container Apps Job** (ver _Validação_). Se falhar, o plano B acrescenta o Key Vault.
- Uma versão nova do coletor exige editar a variável, um `plan` e um `apply` revisados, mais cerimônia do que atualizar o job direto.
- A troca do SHA numa variável do GitHub **não fica registrada no Git**, ao contrário de um PR: o histórico está só nas execuções do workflow. Quem edita a variável precisa ter acesso de administrador ao repositório.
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

Verificado em 2026-11-29, numa cópia limpa: `terraform fmt -check`, `terraform init -backend=false` e `terraform validate` passam na raiz `infra/terraform/azure` (com o `azurerm` 5.15.0) e na raiz `infra/terraform`.

Verificado em 2026-11-29, no primeiro `plan` e `apply` pelo `deploy-collector-python.yml` e na primeira execução do job:

- **Login do workflow por OIDC:** o `plan` e o `apply` entraram na Azure pela credencial federada dos ambientes `plan` e `production`, sem segredo guardado. O papel _Contributor_ na assinatura bastou para criar os 10 recursos, inclusive a atribuição de papel do Cosmos (que é do próprio Cosmos, não da Azure RBAC). O `apply` precisou de duas rodadas: a primeira criou 6 recursos e parou em dois erros (o `azurerm` 5 exige `logs_destination = "log-analytics"` no ambiente do Container Apps, e o provedor `Microsoft.ManagedIdentity` não estava registrado na assinatura); a segunda criou os 4 que faltavam, sem recriar nenhum.
- **Imagem pública do GHCR:** o job baixou a imagem sem credencial.
- **Identidade gerenciada em um job:** um Container Apps **Job** expõe `IDENTITY_ENDPOINT` e `IDENTITY_HEADER`. O SDK da Azure obteve o token no endereço local `/msi/token`, com a identidade de usuário indicada por `AZURE_CLIENT_ID`.
- **Azure Auth do Infisical em um job:** o login foi aceito (a identidade registrou o último login por Azure Auth). A primeira leitura dos segredos falhou com `HTTP 404`, porque o job pedia `environment=development` e o **slug** do ambiente é `dev` (a API usa o slug, não o nome de exibição). Com o valor corrigido, o job leu as chaves.
- **Cosmos pela identidade gerenciada:** o Cosmos respondeu `200` às chamadas com o token da identidade (papel de dados com escopo no contêiner). A execução terminou com código de saída 0, e o criador confirmou os itens gravados no banco.

**Falta confirmar:**

- Que a execução agendada seguinte (o cron de hora em hora) termina sem intervenção. A primeira execução agendada, anterior à correção do slug, falhou, como esperado.
- Que a identidade de máquina do Infisical tem acesso restrito só ao ambiente do coletor. O ADR pede esse isolamento, e ele ainda precisa ser aplicado e conferido.
- A página do Azure Auth do Infisical traz erros de cópia (um exemplo aponta para a rota do Google) e dois prazos de validade do token diferentes (2 horas e 30 dias). A API de referência é a fonte usada aqui.
- Quantas identidades de máquina o plano atual do Infisical já usa, e o limite vigente.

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
