# ADR-0017: A API serve os descontos por um arquivo no disco, em um documento só, com cache de borda

## Status

Proposta (2026-11-30). As escolhas são do criador, feitas na conversa de 2026-11-29 e 2026-11-30; o status passa a Aceita quando ele revisar este texto. Desta vez a implementação em Go foi delegada ao assistente (exceção pontual ao modo de ensino do `AGENTS.md`).

Esta ADR **substitui só estes itens**:

- da [ADR-0014](./0014-leitura-dos-descontos-pela-api-go.md): _Como a API lê_ (o instantâneo em memória, a atualização a cada 10 minutos e a carga no início);
- da [ADR-0015](./0015-formato-do-item-de-desconto.md): _O contrato da API_ (a paginação por `limit` e `cursor`, o instantâneo de 500 itens em memória) e a linha "Instantâneo na API" da tabela de armazenamento.

Seguem valendo: a **credencial** da ADR-0014 (principal de serviço do Entra com certificado, papel _Data Reader_ no contêiner), o **formato do documento do item** da ADR-0015 e tudo da [ADR-0016](./0016-terraform-na-azure.md).

## Contexto

A rota `GET /api/vouchers` lê do Cosmos DB, que fica em outra cloud. A ADR-0014 decidiu guardar um instantâneo dos itens na **memória** da API, atualizado em segundo plano, para a requisição nunca esperar o banco. Quatro fatos pesaram contra esse desenho:

- **As VMs têm 1 GB de RAM e nenhum swap.** O instantâneo em si é pequeno (da ordem de 1 MB), mas guardá-lo em memória traz **código de gerência**: uma estrutura compartilhada entre a rotina de atualização e as requisições, o estado "ainda não carregou" e o que fazer quando a atualização falha. Esse código, não a RAM, é o custo.
- **A memória some a cada reinício.** Num deploy a rota responde `503` até a primeira carga terminar. E cada VM tem o seu instantâneo, então as duas divergem por alguns minutos.
- **A paginação por cursor não combina com cache.** O site busca todas as páginas em sequência (lotes de 50) e a Home pede outra URL (`limit=20`). Com cache na frente, a página 1 pode vir de uma versão dos dados e a página 2 de outra, e o cursor deixa de bater.
- **A API já passa pela Cloudflare** (`api.probekit.cc` com proxy), que pode guardar a resposta sem nenhum código na API.

Outros fatos: o coletor roda de hora em hora (`0 * * * *`, em UTC) e a primeira execução real levou cerca de 2 minutos; cerca de 44 itens por dia passam no filtro de palavras-chave (ADR-0015), e o volume é de alguns megabytes por ano; o documento `last_run` do Cosmos é sobrescrito a cada execução e a leitura por chave e id custa cerca de 1 RU.

Também se descobriu que o `/` da API respondia `200` com o JSON da versão a **qualquer** caminho sem rota. Isso foi corrigido em 2026-11-30, porque um cache na frente guardaria esses `200` como se fossem respostas válidas.

## Decisão

### (a) Um documento só

`GET /api/vouchers` não tem parâmetros e devolve **todos** os itens admitidos (no máximo 500, os mais recentes por `sort_at`) em um único documento:

```json
{
  "last_collected_at": "2026-11-30T14:00:12Z",
  "generated_at": "2026-11-30T14:05:00Z",
  "items": [ ... ]
}
```

Cada item tem os campos que a ADR-0015 define (sem `snippet`, `reason`, `confidence`, `registration_url`, `keyword_score` nem dados de depuração). A ordem é `sort_at` decrescente, com desempate pelo `id`. `last_collected_at` é o `finished_at` do `last_run`. Não há `limit`, `cursor` nem `next_cursor`: **a query string é ignorada**. A Home e a página `/voucher` leem a mesma URL e o filtro de itens ativos continua no navegador.

### (b) A resposta fica pronta num arquivo no disco

A rotina de atualização grava a resposta **já montada** em `vouchers.json`, dentro da pasta de estado do serviço, e a rota apenas a serve (`http.ServeContent`, que trata `If-Modified-Since` e devolve `304`). A pasta é a **pasta de estado do serviço**, criada pela diretiva `StateDirectory` da unidade do systemd com o dono certo, e **não** um sistema de arquivos em memória (`/run`, `/dev/shm`). O systemd informa a pasta ao processo pela variável `STATE_DIRECTORY`, e a API deriva o arquivo dela; `VOUCHERS_FILE`, se definida, sobrescreve (desenvolvimento e testes). Assim o caminho não está escrito em nenhum arquivo do repositório.

- A gravação é **atômica**: escreve num arquivo temporário na mesma pasta e troca o nome (`os.Rename`). Quem lê vê o arquivo antigo inteiro ou o novo inteiro, nunca um pedaço, e não há trava no código.
- Nada do conteúdo fica em estrutura de memória do processo. Quem mantém os arquivos mais lidos na RAM é o cache de páginas do Linux, que os descarta sozinho se a memória faltar.
- O arquivo **sobrevive a um reinício ou deploy**: a API sobe servindo o último resultado. Sem arquivo ainda (primeira instalação), a rota responde `503` com o código `vouchers_unavailable`.

### (c) Quando o arquivo é regravado

A cada 5 minutos a API lê o documento `last_run` (uma leitura por chave, ~1 RU) e compara o `finished_at` com o do arquivo atual. Só se mudou, e **só se o `status` do `last_run` não for `failed`**, faz a consulta completa dos itens, aplica a regra de admissão, monta o documento e o grava. Se o `last_run` falhou, ou se o Cosmos der erro em qualquer passo, o arquivo anterior **permanece**, o erro vai para o log e a próxima rodada tenta de novo. Ao subir, a API lê o `last_collected_at` do arquivo que já existe, para não regravar à toa.

### (d) Quem limpa e quem admite

Cada regra mora em um lugar só:

| Quem | Quando | O que faz |
|---|---|---|
| **Coletor (Python)** | na escrita | **Limpa.** Código, link, tipo, confiança e HTML (já feito); passa a **validar `start_date` e `end_date` como datas de calendário** (senão `None`), **limitar o tamanho** dos textos do LLM e **restringir `vendor` a um conjunto fechado** (o resto vira `other`) |
| **API (Go)** | na leitura | **Admite.** Aplica a regra de admissão e **descarta** o item que não tiver o formato esperado. Não conserta nada |

### (e) A regra de admissão

Entra no documento o item com **todas** estas condições: `hidden` falso, `analysis.status` igual a `done`, `is_voucher` verdadeiro, `confidence` de pelo menos 0,5 (valor inicial, ajustado com dados reais), `vendor` preenchido e **`discount_text` preenchido**. A regra é a de um **desconto**: promoções sem texto de desconto (um exame beta, um exame gratuito sem percentual) ficam fora da primeira versão, como a Home já exigia. Se a lista ficar curta demais, afrouxa-se com dado real.

### (f) Cache de borda na Cloudflare

A resposta vai com `Cache-Control: public, max-age=60, s-maxage=<N>, stale-if-error=86400`, onde `N` vale 300 por padrão e se ajusta por variável de ambiente. A Cloudflare guarda a resposta no ponto de presença mais próximo, e o navegador a reaproveita por 60 segundos.

Uma regra de cache no Terraform (`infra/terraform/cloudflare`) faz três coisas, só para o caminho `/api/vouchers` do host da API: marca a resposta como **elegível para cache** (a Cloudflare não guarda JSON por padrão); usa o TTL do `Cache-Control` da origem; e **ignora a query string** na chave do cache, para ninguém esvaziá-lo com `?x=1`.

O pior atraso entre o dado chegar ao Cosmos e aparecer no site é de cerca de 10 minutos: até 5 para a API perceber e até 5 para o cache de borda expirar.

**O CORS entra na conta, e por isso esta rota responde `Access-Control-Allow-Origin: *`.** O resto da API responde com a própria origem do pedido, só quando ela está na lista, e manda `Vary: Origin`. Numa resposta cacheada isso é um risco: se a Cloudflare não separar as cópias por origem, a primeira resposta guardada vale para todos, e o `WithCORS` nem manda o `Vary` quando o pedido não traz `Origin`, então o CORS quebraria só para alguns visitantes. Como o dado é público e a rota é só de leitura, ela responde `*` (inclusive nos erros), e a mesma cópia em cache vale para qualquer origem, sem depender de como a Cloudflare trata o `Vary`. O CORS das outras rotas não muda, e a rota tem teste para origem permitida, não permitida e sem `Origin`, como o `AGENTS.md` exige.

**Dois cenários, decididos por um experimento** (ver _Validação_):

- **A, o `s-maxage` curto é respeitado no plano grátis:** nada a mais. O valor constante de 300 s não precisa de alinhamento com a hora cheia, e um TTL calculado até um horário fixo seria frágil se uma coleta atrasasse.
- **B, o piso de 2 horas do plano grátis vale também para o que a origem manda:** o TTL não ajuda, e o cache é invalidado **por evento**. O caminho sem credencial nova é a **versão na URL**: uma rota minúscula devolve só a hora da última coleta, sem cache, e o site pede `/api/vouchers?v=<hora>`. Limpar o cache por URL depois de cada regravação exigiria um token da Cloudflare nas VMs, e fica como alternativa.

### Fora desta ADR

O app registration do Entra, o certificado e a entrega dele às VMs (decididos na ADR-0014, feitos pelo criador). O limitador de requisições por IP, que nunca esquece IPs antigos, segue em issue própria.

## Alternativas consideradas

### O instantâneo em memória (ADR-0014)

**Motivo da não escolha:** o custo é o código de gerência, mais o `503` a cada deploy e a divergência entre as VMs. O arquivo no disco entrega o mesmo efeito (a requisição não espera o banco) com menos código e sem perder o dado num reinício.

### Consultar o Cosmos a cada requisição, só com o cache da Cloudflare

**Motivo da não escolha:** sem cache na borda, a carga no banco passa a depender do tráfego, e a API fica sem o último resultado quando o Cosmos cai ou devolve `429`. Aqui o cache de borda é um **reforço** de um arquivo que já existe, e não a única defesa.

### Redis (Upstash, OCI Cache ou na própria VM)

**Motivo da não escolha:** é demais para um dado de cerca de 1 MB que muda uma vez por hora. O OCI Cache sai por cerca de US$ 28 por mês no tamanho mínimo (conta feita com o preço por GB-hora, não confirmada no estimador da Oracle). O Upstash tem plano grátis, mas é um fornecedor, uma credencial e um salto de rede a cada requisição. Redis dentro da VM gasta justamente a RAM que se quer poupar e não é compartilhado entre as duas VMs.

### O coletor publica o resultado (Cloudflare R2 ou KV) e a API o lê

É o plano C da ADR-0014. Tira o SDK do Cosmos e o certificado do Entra da API Go.

**Motivo da não escolha (por ora):** exige uma credencial nova, de escrita, no job, e tira da API a leitura do Cosmos, que era parte do objetivo. Continua como alternativa se a leitura por Entra a partir da OCI não funcionar.

### Um arquivo estático publicado junto com o site

O padrão do `stats.json` (ADR-0011): um workflow lê o Cosmos e publica `vouchers.json` com o site.

**Motivo da não escolha:** o dado novo só aparece depois do próximo deploy, e a rota da API Go deixaria de existir.

### Mover a API para uma máquina com mais memória

**Motivo da não escolha:** é um recurso novo e uma migração, e a RAM não é o gargalo medido (ver _Validação_).

## Consequências

### Positivas

- O código de gerência de cache em memória desaparece: sem estrutura compartilhada, sem trava, sem estado de carga. Restam uma rotina de atualização, uma função que grava o arquivo e uma rota que o serve.
- A API sobe servindo o último resultado, em vez de `503` a cada deploy.
- Com um documento só, não existe mais mistura de páginas de versões diferentes, e a Home e a página usam uma só URL no cache.
- Nenhum recurso novo na nuvem: só uma regra de cache na Cloudflare e uma diretiva no systemd.
- O banco recebe um número fixo e pequeno de leituras (a cada 5 minutos, ~1 RU, e a consulta completa só quando há coleta nova).

### Negativas

- Cada VM tem o seu arquivo, e os dois podem diferir por até uns 5 minutos.
- A rota depende de a pasta de estado existir e de ser gravável (a diretiva `StateDirectory`), e isso muda a unidade do systemd e o teste do script de deploy.
- O cache de borda traz o risco da chave de cache, e o plano grátis pode impor um piso de 2 horas de TTL (cenário B). Responder `*` abre a leitura a qualquer origem, o que é aceitável para um dado público e só de leitura.
- O contrato muda (some `limit`, `cursor` e `next_cursor`), então o cliente do site, os testes e o mock de desenvolvimento mudam juntos.
- Uma regra de admissão estrita pode deixar a lista curta no começo.
- Um erro silencioso (certificado expirado, Cosmos fora do ar) deixa o arquivo envelhecer, e o visitante só vê o `last_collected_at` ficar velho; o erro aparece no log.

## Validação

Verificado em 2026-11-30:

- **Gravação atômica.** Um programa de teste com 4 leitores simultâneos e 500 gravações mostrou 211 leituras quebradas em 1 091 com o `os.WriteFile` direto, e **0 em 869** com arquivo temporário e `os.Rename`.
- **O `/` respondia `200` a qualquer caminho.** Foi medido na API em produção e corrigido, com teste, em 2026-11-30.
- **Cloudflare (documentação oficial):** JSON não é cacheado por padrão e exige uma regra "elegível para cache"; `s-maxage` vale só para caches compartilhados, e os navegadores o ignoram; `stale-if-error` é aceito; o `Vary` em regras de cache existe em todos os planos, mas é opcional por regra; a limpeza por URL é permitida no plano grátis; o **TTL mínimo de borda do plano grátis é de 2 horas**.
- **RAM.** Estimativa (não medida na VM): o processo da API deve ficar bem abaixo de 100 MB. O único crescimento sem teto é o do limitador por IP, tratado em issue própria.

Verificado em 2026-12-01, em produção (API na versão 1.7.1, nas duas VMs):

- **O arquivo é gravado e servido.** Cada VM registrou `vouchers: arquivo regravado` e passou a ter o arquivo na pasta de estado do serviço (`StateDirectory`); a rota respondeu `200` na origem das duas, e `503` enquanto o arquivo não existia, como a decisão prevê.
- **O erro de autenticação foi para o log e não derrubou a API.** Entre 2026-11-30 e 2026-12-01, com o secret errado, o log trazia uma linha a cada 5 minutos e a rota seguiu em `503`. Como a pasta ainda estava vazia, não havia arquivo antigo para preservar: o comportamento "o arquivo anterior permanece" ainda não foi exercitado.
- **A resposta pública** de `https://api.probekit.cc/api/vouchers` veio com `200`, `Cache-Control: public, max-age=14400, s-maxage=300, stale-if-error=86400`, `Access-Control-Allow-Origin: *` e `cf-cache-status: HIT`.
- **O site foi publicado com a variável ligada.** O _Deploy Frontend_ terminou com sucesso, e o código do site publicado contém a chamada a `/api/vouchers`. A página não foi aberta num navegador.

**Falta confirmar:**

- **O experimento da Cloudflare:** se o `s-maxage` abaixo de 2 horas é respeitado no plano grátis (cenário A) ou não (cenário B), e se a opção de ignorar a query string existe no plano grátis. A documentação não responde a nenhuma das duas. (Se `Vary: Origin` separa as cópias por origem deixou de importar para esta rota, que responde `*`.)
- O custo em RU e o tamanho real da consulta completa dos itens, no Data Explorer.
- Como o `ORDER BY` do Cosmos trata um documento sem `sort_at` (pendência já registrada na ADR-0015).
- O que acontece quando o certificado do Entra expira (o formato PEM já foi confirmado em 2026-12-01, ver ADR-0014).
- Se o teto de 500 itens é o certo para uma página sobre promoções vigentes.

## Referências

- [ADR-0014: leitura dos descontos pela API Go](./0014-leitura-dos-descontos-pela-api-go.md)
- [ADR-0015: formato do item de desconto](./0015-formato-do-item-de-desconto.md)
- [ADR-0016: Terraform na Azure](./0016-terraform-na-azure.md)
- [ADR-0011: último commit e deploys em arquivo estático](./0011-ultimo-commit-e-deploys-em-arquivo-estatico.md)
- [Cloudflare: comportamento padrão do cache](https://developers.cloudflare.com/cache/concepts/default-cache-behavior/)
- [Cloudflare: Edge Cache TTL e TTL mínimo por plano](https://developers.cloudflare.com/cache/how-to/edge-browser-cache-ttl/)
- [Cloudflare: diretivas Cache-Control](https://developers.cloudflare.com/cache/concepts/cache-control/)
- [Cloudflare: Vary](https://developers.cloudflare.com/cache/concepts/vary/)
- [Cloudflare: purge de cache](https://developers.cloudflare.com/cache/how-to/purge-cache/)
