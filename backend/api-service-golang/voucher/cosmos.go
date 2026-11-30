package voucher

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/data/azcosmos"
)

const (
	// partitionKey e lastRunID são os valores fixos do coletor (ADR-0015): um
	// contêiner, uma partição, e o documento `last_run` sobrescrito a cada execução.
	partitionKey = "v1"
	lastRunID    = "last_run"
)

// ItemsQuery pede os itens candidatos, os mais recentes primeiro, e SÓ os campos
// que o documento da resposta usa: nada de `snippet`, palavras-chave nem hashes,
// que sairiam da Azure para a OCI a cada consulta completa. O filtro já tira o que
// a regra de admissão nunca aceitaria (escondidos, não analisados, não promoção);
// o resto da regra (confiança, fornecedor, texto de desconto) é do Build.
//
// `c.hidden = false` não acha um item sem o campo: de propósito, o coletor sempre
// o grava, e um item sem ele não pode aparecer.
const ItemsQuery = `SELECT TOP @limit VALUE {
  "id": c.id,
  "type": c.type,
  "url": c.url,
  "title": c.title,
  "published_at": c.published_at,
  "sort_at": c.sort_at,
  "source": { "name": c.source.name },
  "analysis": { "status": c.analysis.status, "result": c.analysis.result },
  "discount_percent": c.discount_percent,
  "hidden": c.hidden
} FROM c
WHERE c.type = 'item'
  AND c.hidden = false
  AND c.analysis.status = 'done'
  AND c.analysis.result.is_voucher = true
ORDER BY c.sort_at DESC`

// CosmosSource lê do Cosmos DB for NoSQL: o `last_run` por chave e id (a leitura
// mais barata, ~1 RU) e a lista de itens por consulta. Implementa Source.
type CosmosSource struct {
	container *azcosmos.ContainerClient
}

// NewCosmosSource abre o contêiner. A credencial vem de fora (um principal de
// serviço do Entra com certificado, na OCI; ADR-0014), e quem chama decide como
// montá-la.
func NewCosmosSource(endpoint, database, container string, cred azcore.TokenCredential) (*CosmosSource, error) {
	client, err := azcosmos.NewClient(endpoint, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("criando o cliente do Cosmos: %w", err)
	}
	c, err := client.NewContainer(database, container)
	if err != nil {
		return nil, fmt.Errorf("abrindo o contêiner do Cosmos: %w", err)
	}
	return &CosmosSource{container: c}, nil
}

// LastRun lê o documento `last_run`.
func (s *CosmosSource) LastRun(ctx context.Context) (Run, error) {
	res, err := s.container.ReadItem(ctx, azcosmos.NewPartitionKeyString(partitionKey), lastRunID, nil)
	if err != nil {
		return Run{}, err
	}
	return decodeRun(res.Value)
}

// Items devolve até `limit` itens candidatos, os mais recentes primeiro.
func (s *CosmosSource) Items(ctx context.Context, limit int) ([]Doc, error) {
	pager := s.container.NewQueryItemsPager(
		ItemsQuery,
		azcosmos.NewPartitionKeyString(partitionKey),
		&azcosmos.QueryOptions{
			QueryParameters: []azcosmos.QueryParameter{{Name: "@limit", Value: limit}},
		},
	)

	var raw [][]byte
	for pager.More() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		raw = append(raw, page.Items...)
	}

	docs, skipped := decodeDocs(raw)
	if skipped > 0 {
		log.Printf("vouchers: %d item(ns) do Cosmos não puderam ser lidos e foram descartados", skipped)
	}
	return docs, nil
}

// decodeRun lê o JSON do documento `last_run`.
func decodeRun(raw []byte) (Run, error) {
	var run Run
	if err := json.Unmarshal(raw, &run); err != nil {
		return Run{}, fmt.Errorf("lendo o last_run: %w", err)
	}
	return run, nil
}

// decodeDocs lê os itens que a consulta devolveu. Um item que não decodifica é
// descartado (e contado), sem perder os outros.
func decodeDocs(raw [][]byte) (docs []Doc, skipped int) {
	docs = make([]Doc, 0, len(raw))
	for _, r := range raw {
		var d Doc
		if err := json.Unmarshal(r, &d); err != nil {
			skipped++
			continue
		}
		docs = append(docs, d)
	}
	return docs, skipped
}
