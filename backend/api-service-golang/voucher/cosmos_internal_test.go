package voucher

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// A fonte do Cosmos (ADR-0014 para a credencial, ADR-0017 para o uso).
//
// O que dá para testar sem o Azure: o texto da consulta, e a decodificação do que
// ela devolve. A leitura de verdade (token do Entra, rede, Cosmos) só se verifica
// no ambiente real, e fica na validação do ADR-0017.

func TestItemsQueryAsksOnlyForWhatTheAPINeeds(t *testing.T) {
	for _, must := range []string{
		"SELECT TOP @limit VALUE",
		"c.type = 'item'",
		"c.hidden = false", // um item sem o campo não aparece (o coletor sempre o grava)
		"c.analysis.status = 'done'",
		"c.analysis.result.is_voucher = true",
		"ORDER BY c.sort_at DESC",
		`"sort_at": c.sort_at`,
		`"hidden": c.hidden`,
		`"discount_percent": c.discount_percent`,
	} {
		if !strings.Contains(ItemsQuery, must) {
			t.Errorf("a consulta precisa conter %q", must)
		}
	}
}

func TestItemsQueryDoesNotPullHeavyFields(t *testing.T) {
	// Cada campo a mais sai da Azure para a OCI a cada consulta completa.
	for _, mustNot := range []string{"SELECT *", "snippet", "keyword_score", "matched_keywords", "content_hash", "seen_in"} {
		if strings.Contains(ItemsQuery, mustNot) {
			t.Errorf("a consulta não pode conter %q", mustNot)
		}
	}
}

// O formato que a consulta devolve (a projeção em VALUE { ... }) tem que virar
// um Doc que o Build admite: se a projeção e as tags de Doc divergirem, a rota
// serviria uma lista vazia sem nenhum erro.
func TestDecodeDocsRoundTripsTheShapeTheQueryReturns(t *testing.T) {
	projected := `{
	  "id": "a1", "type": "item", "url": "https://exemplo.com/post", "title": "Exame com 50% de desconto",
	  "published_at": "2026-11-20T14:02:00Z", "sort_at": "2026-11-20T14:02:00Z",
	  "source": {"name": "Fonte"},
	  "analysis": {"status": "done", "result": {
	    "is_voucher": true, "confidence": 0.9, "vendor": "aws", "promotion_name": "Nome",
	    "promotion_type": "discount", "certifications": ["SAA-C03"], "voucher_code": null,
	    "discount": "50% off", "start_date": "2026-11-20", "end_date": "2026-11-30", "regions": ["Global"]}},
	  "discount_percent": 50, "hidden": false
	}`

	docs, skipped := decodeDocs([][]byte{[]byte(projected)})

	if skipped != 0 || len(docs) != 1 {
		t.Fatalf("docs = %d, skipped = %d, want 1 e 0", len(docs), skipped)
	}
	raw, err := Build(docs, Run{FinishedAt: "2026-11-30T14:00:12Z", Status: "ok"}, time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC), 500)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Items) != 1 || out.Items[0]["vendor"] != "aws" || out.Items[0]["discount_text"] != "50% off" {
		t.Errorf("o item da consulta não virou um item da resposta: %s", raw)
	}
}

func TestDecodeDocsSkipsWhatItCannotDecodeWithoutLosingTheRest(t *testing.T) {
	good := []byte(`{"id":"a","type":"item","title":"t","url":"https://e.com","sort_at":"2026-11-20T14:02:00Z","hidden":false}`)
	broken := []byte(`{isso não é json`)

	docs, skipped := decodeDocs([][]byte{good, broken, good})

	if len(docs) != 2 || skipped != 1 {
		t.Errorf("docs = %d, skipped = %d, want 2 e 1", len(docs), skipped)
	}
}

func TestDecodeDocsOfNothingIsEmpty(t *testing.T) {
	docs, skipped := decodeDocs(nil)

	if len(docs) != 0 || skipped != 0 {
		t.Errorf("docs = %d, skipped = %d, want 0 e 0", len(docs), skipped)
	}
}

func TestDecodeRun(t *testing.T) {
	run, err := decodeRun([]byte(`{"id":"last_run","type":"run","pk":"v1","status":"ok","finished_at":"2026-11-30T14:00:12Z","feeds_total":38}`))

	if err != nil || run.FinishedAt != "2026-11-30T14:00:12Z" || run.Status != "ok" {
		t.Errorf("run = %+v, err = %v", run, err)
	}

	if _, err := decodeRun([]byte(`{isso não é json`)); err == nil {
		t.Error("JSON quebrado deveria dar erro")
	}
}
