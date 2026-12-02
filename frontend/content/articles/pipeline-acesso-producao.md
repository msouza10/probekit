---
title: "Do commit à produção: os bastidores da automação de deploy do ProbeKit"
seoTitle: "Do commit à produção: bastidores do deploy"
description: "Quantos arquivos YAML são necessários para parar de fazer deploy por SSH? No ProbeKit, a brincadeira virou um pipeline com aprovação."
date: 2026-12-02
---

![Toda a infraestrutura do ProbeKit é uma pilha de blocos apoiada numa peça fina, marcada como “Horas de trabalho para evitar cinco minutos de trabalho”.](/articles/pipeline-acesso-producao-meme.webp)

Antes mesmo de fazer o primeiro deploy do ProbeKit, já me dava preguiça de pensar em entrar por SSH nas duas VMs da Oracle Cloud toda vez que eu mudasse a API Go. Em alguns lugares meu nick é lazytux, então fiz jus ao nome e fui procurar um jeito de automatizar esse trabalho.

O primeiro deploy já saiu pelo GitHub Actions. Na hora de montar o workflow, parecia simples. Afinal, quantos arquivos YAML seriam necessários para colocar o mesmo binário em duas máquinas?

Bom, aparentemente mais do que eu imaginava.

Uma das perguntas que eu queria responder era: **como levo o código de um repositório público até a produção sem sofrer com senhas, sem descuidar da segurança e sem pagar para rodar os jobs?**

No ProbeKit, consegui rodar os jobs sem pagar pela execução dos runners. Na hora do deploy, o GitHub Actions usa um token temporário para acessar o Infisical e buscar as variáveis e os segredos que guardei lá.

O código é aberto. O `.env` não precisa entrar no espírito da coisa.

A Oracle Cloud, o SSH e o Cloudflare Workers ainda exigiam suas próprias credenciais. Foi na hora de decidir quem precisava de cada uma que o exercício ficou interessante.

_O artigo acompanha o deploy da API no recorte de 26 de novembro de 2026, commit [`5758bc7`](https://github.com/msouza10/probekit/commit/5758bc74fd173a0c983a46e1b2324ee0d620659e)._

## O GitHub roda o pipeline, as VMs rodam a API

No [primeiro workflow de deploy](https://github.com/msouza10/probekit/commit/cd73d77d064a6f97dc649bb028577a14cd477893), o GitHub Actions rodava o Terraform, pegava os endereços das VMs e esperava a inicialização terminar antes de instalar a API por SSH.

As máquinas que fazem esse trabalho durante o deploy são os runners do GitHub. As duas VMs na Oracle ficam com a aplicação depois que o job acaba.

Usei `ubuntu-latest`, um runner padrão hospedado pelo GitHub. Como o repositório é público, a execução nesse tipo de runner é gratuita. Se eu levasse o mesmo YAML para um repositório privado, o tempo de execução passaria a contar na franquia do plano. [Cobrança do GitHub Actions](https://docs.github.com/en/billing/concepts/product-billing/github-actions).

A conta de rodar os jobs e a conta de manter a aplicação no ar são duas coisas diferentes. No [primeiro artigo do ProbeKit](/artigos/hello-world), contei como montei a infraestrutura com os recursos gratuitos que encontrei.

O cofre também entra nessa conta. O [plano gratuito do Infisical Cloud](https://infisical.com/pricing) inclui a integração com o GitHub Actions e permite até cinco identidades, contando pessoas e serviços. No ProbeKit, os jobs de planejamento e deploy usam a mesma identidade de máquina para buscar os segredos.

## Para buscar os segredos, o job apresenta a própria identidade

O Terraform precisava de configurações da OCI (Oracle Cloud Infrastructure) e o deploy precisava de chaves. Se eu guardasse uma senha fixa no GitHub só para entrar no cofre, teria criado mais uma credencial para cuidar: uma senha cuja função seria justamente me dar acesso às outras.

Foi aí que entrou o OIDC (OpenID Connect). No workflow, `id-token: write` permite que o job solicite ao GitHub um token de identidade temporário. O Infisical valida esse token e confere as informações que ele carrega, chamadas _claims_. Se a identidade for aceita, o job ganha acesso ao cofre sem precisar de uma senha fixa para fazer login.

No ProbeKit, a identidade foi configurada para aceitar os jobs deste repositório nos ambientes `plan` e `production`. Assim, o job consegue buscar as variáveis do Terraform e a senha que cifra o plano. Posso ajustar as condições de aceitação no Infisical sem republicar o workflow. [Workflow de deploy](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/.github/workflows/deploy-api-golang.yml), [ADR de gestão de segredos](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/docs/adr/0007-gestao-de-segredos-com-infisical.md).

No histórico, tem um [commit só para corrigir a identidade](https://github.com/msouza10/probekit/commit/d0b6dc2) usada pelo workflow. Mais tarde, na validação dos dois jobs, precisei corrigir uma linha de claim em branco no Infisical antes de o login passar. São dois lugares para olhar quando esse acesso falha: a identidade que o workflow escolhe e as condições que o cofre usa para aceitar o token. [Validação registrada na ADR](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/docs/adr/0007-gestao-de-segredos-com-infisical.md#valida%C3%A7%C3%A3o).

## Eu queria ler o plano antes de deixar o Terraform aplicar

No primeiro desenho, bastava disparar o workflow para o Terraform montar o plano e aplicar as mudanças em sequência. Eu só conseguia decidir se o deploy devia rodar antes de saber o que ele ia mudar.

Separei os jobs para tomar essa decisão com o plano em mãos. O primeiro mostra no log o que o Terraform pretende criar, alterar ou destruir. Depois que eu aprovo, o segundo recebe as credenciais do ambiente `production` e aplica o mesmo plano que eu revisei. [Plano de CI/CD](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/docs/superpowers/plans/2026-10-19-probekit-pipeline-ci-cd.md), [issue #17](https://github.com/msouza10/probekit/issues/17), [commit da separação](https://github.com/msouza10/probekit/commit/d13d8fd0b7853a5daa16b5e88e983786d5173dad).

Resolvi o problema da aprovação e ganhei um de logística. O segundo job precisava receber o arquivo do primeiro. Até aí, era só passar o arquivo adiante. O detalhe é que o [plano salvo do Terraform pode carregar valores sensíveis](https://developer.hashicorp.com/terraform/cli/commands/plan).

O fluxo ficou assim:

::diagram{name="acesso-deploy"}

Agora dá para ver por que os dois jobs precisam entrar no cofre. Já as chaves da OCI e do SSH e o material TLS ficam nos secrets dos ambientes do GitHub. O planejamento precisa consultar a OCI antes da aprovação; a chave SSH e o material TLS só entram no job de produção. O frontend segue sua própria rota, com um token da Cloudflare usado pelo Wrangler. [Runbook de deploy](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/docs/runbook-deploy.md), [workflow do frontend](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/.github/workflows/deploy-frontend.yml).

Na prática, ganhei um jeito de distribuir os acessos conforme o trabalho de cada job. Também passei a manter dois lugares para guardar segredos.

Se o Infisical estiver fora do ar, o deploy fica sem as configurações. E, embora o cofre confira de onde veio o token, a integração exporta para o job todos os valores do ambiente do Infisical selecionado, inclusive os que ele pode não usar. A identidade temporária resolveu a entrada no cofre. A escolha do que liberar lá dentro continuou sendo minha. [Consequências registradas na ADR](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/docs/adr/0007-gestao-de-segredos-com-infisical.md#consequ%C3%AAncias).

## O teste que fechou a issue

Em 20 de outubro, rodei um deploy sem mudança de infraestrutura. O plano apareceu antes da aprovação, o artefato foi enviado cifrado e o `apply` terminou com zero recursos alterados.

Ainda faltava conferir o que aconteceria se eu disparasse outro deploy enquanto o primeiro esperava pela aprovação. Na segunda rodada, o primeiro ficou parado para aprovação e o segundo ficou pendente. Só depois que o primeiro terminou é que o segundo começou a montar seu plano.

Foi essa verificação que fechou a issue. [Registro do primeiro teste](https://github.com/msouza10/probekit/issues/17#issuecomment-6297494795), [comentário de fechamento](https://github.com/msouza10/probekit/issues/17#issuecomment-6303278772).

## O que eu faria de novo

Se eu fosse montar esse pipeline de novo, começaria pelo papel de cada etapa. O job que monta o plano precisa consultar a infraestrutura. O job que aplica precisa receber o plano e as credenciais para executar a mudança. E a VM que vai instalar uma versão nova só precisa conseguir baixar a release e conferir o que recebeu.

Foi separando esse trabalho que consegui usar os runners gratuitos do GitHub, entrar no cofre sem uma senha fixa de acesso e reservar os segredos de produção para a hora em que seriam usados.

Nas versões seguintes da API, a release pública já permite que cada VM vá buscar o binário por conta própria, confira o checksum e teste se a aplicação responde depois do restart. O SSH ficou no caminho da instalação inicial. [ADR de atualização das VMs](https://github.com/msouza10/probekit/blob/5758bc74fd173a0c983a46e1b2324ee0d620659e/docs/adr/0005-atualizacao-das-vms-e-deploy-inicial.md).

Hoje, publicar uma nova versão da API já não depende de eu lembrar qual comando precisava executar em cada VM.

Ainda ficou uma pergunta: como saber se as duas voltaram para a versão certa depois de um rollback?

Isso fica para outro artigo.

## Referências

- [Infisical: integração com GitHub Actions e autenticação por OIDC](https://infisical.com/docs/integrations/cicd/githubactions)
- [Infisical: planos e limites de identidades](https://infisical.com/pricing)
- [GitHub Actions: referência de OIDC, claims e permissões](https://docs.github.com/en/actions/reference/security/oidc)
- [GitHub Actions: ambientes de deploy, aprovações e segredos](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)
- [GitHub Actions: cobrança e execução em runners padrão](https://docs.github.com/en/billing/concepts/product-billing/github-actions)
- [Terraform: planos salvos e dados sensíveis](https://developer.hashicorp.com/terraform/cli/commands/plan)
- [Cloudflare Workers: deploy e autenticação do Wrangler no GitHub Actions](https://developers.cloudflare.com/workers/ci-cd/external-cicd/github-actions/)
