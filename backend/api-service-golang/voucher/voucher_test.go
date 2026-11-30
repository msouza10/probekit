package voucher_test

import (
	"encoding/json"
	"fmt"
	"sort"
	"testing"
	"time"

	"api-service-golang/voucher"
)

// Contrato da montagem do documento (ADR-0017, decisões a, d e e).
//
// voucher.Build(docs, run, now, max) devolve o JSON do documento único que a
// rota serve: {last_collected_at, generated_at, items}. É uma função pura: recebe
// os itens como estão no Cosmos (voucher.Doc) e devolve bytes, sem arquivo nem rede.
//
// O Go ADMITE, não conserta: um item que não tem o formato esperado é descartado.
// (Quem limpa é o coletor, na escrita.)
//
// Os testes criam cada Doc por json.Unmarshal de um documento como o do Cosmos
// (ADR-0015), então o que vale aqui é o nome do campo JSON.

var now = time.Date(2026, 11, 30, 14, 5, 0, 0, time.UTC)

var run = voucher.Run{FinishedAt: "2026-11-30T14:00:12Z", Status: "ok"}

// baseDoc é um item que passa em tudo; cada teste estraga um pedaço dele.
func baseDoc() map[string]any {
	return map[string]any{
		"id":               "a1",
		"pk":               "v1",
		"type":             "item",
		"url":              "https://exemplo.com/post",
		"title":            "Exame com 50% de desconto",
		"snippet":          "texto do post que não pode sair na API",
		"published_at":     "2026-11-20T14:02:00Z",
		"sort_at":          "2026-11-20T14:02:00Z",
		"keyword_score":    5,
		"source":           map[string]any{"id": "s1", "name": "Fonte", "kind": "rss", "vendor_hint": "aws"},
		"discount_percent": 50,
		"hidden":           false,
		"analysis": map[string]any{
			"status":   "done",
			"attempts": 1,
			"model":    "modelo",
			"result": map[string]any{
				"is_voucher":       true,
				"confidence":       0.9,
				"vendor":           "aws",
				"promotion_name":   "Nome da promoção",
				"promotion_type":   "discount",
				"certifications":   []string{"SAA-C03"},
				"voucher_code":     nil,
				"discount":         "50% off",
				"registration_url": "https://exemplo.com/registrar",
				"start_date":       "2026-11-20",
				"end_date":         "2026-11-30",
				"regions":          []string{"Global"},
				"reason":           "motivo interno que não pode sair na API",
			},
		},
	}
}

func result(m map[string]any) map[string]any {
	return m["analysis"].(map[string]any)["result"].(map[string]any)
}

func analysis(m map[string]any) map[string]any { return m["analysis"].(map[string]any) }

// toDoc passa o mapa por JSON, como o SDK do Cosmos faria.
func toDoc(t *testing.T, m map[string]any) voucher.Doc {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var d voucher.Doc
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatalf("o documento do Cosmos não virou voucher.Doc: %v\n%s", err, raw)
	}
	return d
}

type built struct {
	LastCollectedAt string           `json:"last_collected_at"`
	GeneratedAt     string           `json:"generated_at"`
	Items           []map[string]any `json:"items"`
}

func build(t *testing.T, max int, docs ...map[string]any) built {
	t.Helper()
	list := make([]voucher.Doc, 0, len(docs))
	for _, m := range docs {
		list = append(list, toDoc(t, m))
	}
	raw, err := voucher.Build(list, run, now, max)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var out built
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("a saída não é JSON: %v\n%s", err, raw)
	}
	return out
}

// --- o documento --------------------------------------------------------------

func TestBuildShapeOfTheDocument(t *testing.T) {
	out := build(t, 500, baseDoc())

	if out.LastCollectedAt != "2026-11-30T14:00:12Z" {
		t.Errorf("last_collected_at = %q, want o finished_at do last_run", out.LastCollectedAt)
	}
	if out.GeneratedAt != "2026-11-30T14:05:00Z" {
		t.Errorf("generated_at = %q, want a hora de montagem em UTC com segundos e Z", out.GeneratedAt)
	}
	if len(out.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(out.Items))
	}
}

func TestBuildTopLevelHasOnlyTheContractKeys(t *testing.T) {
	list := []voucher.Doc{toDoc(t, baseDoc())}
	raw, err := voucher.Build(list, run, now, 500)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	_ = json.Unmarshal(raw, &top)

	keys := keysOf(top)
	want := []string{"generated_at", "items", "last_collected_at"}
	if fmt.Sprint(keys) != fmt.Sprint(want) {
		t.Errorf("chaves do documento = %v, want %v (sem next_cursor, limit nem outras)", keys, want)
	}
}

func TestBuildItemHasExactlyTheContractKeysAndValues(t *testing.T) {
	out := build(t, 500, baseDoc())
	item := out.Items[0]

	wantKeys := []string{
		"certifications", "discount_percent", "discount_text", "end_date", "id", "promotion_name",
		"promotion_type", "published_at", "regions", "source_name", "start_date", "title", "url",
		"vendor", "voucher_code",
	}
	if got := keysOf(item); fmt.Sprint(got) != fmt.Sprint(wantKeys) {
		t.Errorf("chaves do item = %v\nwant %v", got, wantKeys)
	}

	checks := map[string]any{
		"id":               "a1",
		"url":              "https://exemplo.com/post",
		"title":            "Exame com 50% de desconto",
		"vendor":           "aws",
		"promotion_name":   "Nome da promoção",
		"promotion_type":   "discount",
		"discount_text":    "50% off",
		"discount_percent": float64(50),
		"voucher_code":     nil,
		"start_date":       "2026-11-20",
		"end_date":         "2026-11-30",
		"published_at":     "2026-11-20T14:02:00Z",
		"source_name":      "Fonte",
	}
	for k, want := range checks {
		if item[k] != want {
			t.Errorf("%s = %v, want %v", k, item[k], want)
		}
	}
	if fmt.Sprint(item["certifications"]) != "[SAA-C03]" || fmt.Sprint(item["regions"]) != "[Global]" {
		t.Errorf("certifications = %v, regions = %v", item["certifications"], item["regions"])
	}
}

func TestBuildNeverLeaksInternalFields(t *testing.T) {
	out := build(t, 500, baseDoc())

	for _, forbidden := range []string{
		"snippet", "reason", "confidence", "registration_url", "keyword_score", "analysis", "hidden",
		"sort_at", "pk", "type", "source", "model", "attempts",
	} {
		if _, ok := out.Items[0][forbidden]; ok {
			t.Errorf("o item não pode ter %q", forbidden)
		}
	}
}

func TestBuildEmptyIsAnEmptyArrayNotNull(t *testing.T) {
	raw, err := voucher.Build(nil, run, now, 500)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	_ = json.Unmarshal(raw, &top)
	if string(top["items"]) != "[]" {
		t.Errorf("items = %s, want [] (o site faz items.map)", top["items"])
	}
}

func TestBuildNullListsBecomeEmptyArrays(t *testing.T) {
	d := baseDoc()
	result(d)["certifications"] = nil
	delete(result(d), "regions")

	item := build(t, 500, d).Items[0]

	if fmt.Sprint(item["certifications"]) != "[]" || fmt.Sprint(item["regions"]) != "[]" {
		t.Errorf("certifications = %v, regions = %v, want listas vazias", item["certifications"], item["regions"])
	}
}

func TestBuildMissingPromotionTypeIsOther(t *testing.T) {
	d := baseDoc()
	delete(result(d), "promotion_type")

	if got := build(t, 500, d).Items[0]["promotion_type"]; got != "other" {
		t.Errorf("promotion_type = %v, want other", got)
	}
}

func TestBuildErrorsWithoutAValidFinishedAt(t *testing.T) {
	for _, finished := range []string{"", "ontem", "2026-11-30"} {
		_, err := voucher.Build(nil, voucher.Run{FinishedAt: finished, Status: "ok"}, now, 500)
		if err == nil {
			t.Errorf("finished_at %q: Build deveria falhar (sem last_collected_at não há documento)", finished)
		}
	}
}

// --- a regra de admissão -----------------------------------------------------------

func TestBuildAdmission(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(m map[string]any)
		admit  bool
	}{
		{"o item base é admitido", func(m map[string]any) {}, true},
		{"confiança exatamente 0,5 é admitida", func(m map[string]any) { result(m)["confidence"] = 0.5 }, true},
		{"fornecedor 'other' é admitido (tem fornecedor)", func(m map[string]any) { result(m)["vendor"] = "other" }, true},
		{"sem datas é admitido", func(m map[string]any) { result(m)["start_date"] = nil; result(m)["end_date"] = nil }, true},
		{"sem published_at é admitido", func(m map[string]any) { m["published_at"] = nil }, true},

		{"hidden verdadeiro", func(m map[string]any) { m["hidden"] = true }, false},
		{"hidden ausente (o coletor sempre grava)", func(m map[string]any) { delete(m, "hidden") }, false},
		{"hidden nulo", func(m map[string]any) { m["hidden"] = nil }, false},
		{"análise pendente", func(m map[string]any) { analysis(m)["status"] = "pending" }, false},
		{"análise com falha", func(m map[string]any) { analysis(m)["status"] = "failed" }, false},
		{"sem resultado da análise", func(m map[string]any) { delete(analysis(m), "result") }, false},
		{"não é voucher", func(m map[string]any) { result(m)["is_voucher"] = false }, false},
		{"confiança abaixo de 0,5", func(m map[string]any) { result(m)["confidence"] = 0.49 }, false},
		{"sem confiança", func(m map[string]any) { delete(result(m), "confidence") }, false},
		{"sem fornecedor", func(m map[string]any) { result(m)["vendor"] = nil }, false},
		{"fornecedor vazio", func(m map[string]any) { result(m)["vendor"] = "" }, false},
		{"fornecedor só com espaços", func(m map[string]any) { result(m)["vendor"] = "   " }, false},
		{"sem texto de desconto", func(m map[string]any) { result(m)["discount"] = nil }, false},
		{"texto de desconto vazio", func(m map[string]any) { result(m)["discount"] = "" }, false},
		{"texto de desconto só com espaços", func(m map[string]any) { result(m)["discount"] = "  " }, false},
		{"tipo de documento diferente de item", func(m map[string]any) { m["type"] = "run" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := baseDoc()
			tc.mutate(d)

			got := len(build(t, 500, d).Items) == 1
			if got != tc.admit {
				t.Errorf("admitido = %v, want %v", got, tc.admit)
			}
		})
	}
}

// O Go não conserta: o que não tem o formato esperado é descartado inteiro.
func TestBuildDiscardsMalformedItems(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(m map[string]any)
	}{
		{"id vazio", func(m map[string]any) { m["id"] = "" }},
		{"título vazio", func(m map[string]any) { m["title"] = "" }},
		{"url vazia", func(m map[string]any) { m["url"] = "" }},
		{"url javascript:", func(m map[string]any) { m["url"] = "javascript:alert(1)" }},
		{"url ftp", func(m map[string]any) { m["url"] = "ftp://exemplo.com/x" }},
		{"url sem esquema", func(m map[string]any) { m["url"] = "//exemplo.com/x" }},
		{"url sem servidor", func(m map[string]any) { m["url"] = "https://" }},
		{"url com caractere de controle", func(m map[string]any) { m["url"] = "https://exemplo.com/\x01x" }},
		{"sort_at ausente", func(m map[string]any) { delete(m, "sort_at") }},
		{"sort_at inválido", func(m map[string]any) { m["sort_at"] = "ontem" }},
		{"published_at inválido", func(m map[string]any) { m["published_at"] = "ontem" }},
		{"start_date que não é data", func(m map[string]any) { result(m)["start_date"] = "próxima sexta" }},
		{"end_date que não existe no calendário", func(m map[string]any) { result(m)["end_date"] = "2026-02-30" }},
		{"end_date com hora", func(m map[string]any) { result(m)["end_date"] = "2026-11-30T00:00:00Z" }},
		{"end_date com mês de um dígito", func(m map[string]any) { result(m)["end_date"] = "2026-1-5" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := baseDoc()
			tc.mutate(d)

			if n := len(build(t, 500, d).Items); n != 0 {
				t.Errorf("o item malformado foi admitido (%d itens); o Go descarta, não conserta", n)
			}
		})
	}
}

func TestBuildOneBadItemDoesNotAffectTheOthers(t *testing.T) {
	ruim := baseDoc()
	ruim["id"] = "ruim"
	ruim["url"] = "javascript:alert(1)"
	bom := baseDoc()
	bom["id"] = "bom"

	out := build(t, 500, ruim, bom)

	if len(out.Items) != 1 || out.Items[0]["id"] != "bom" {
		t.Errorf("items = %v, want só o 'bom'", out.Items)
	}
}

// --- ordem e teto ------------------------------------------------------------------

func docAt(id, sortAt string) map[string]any {
	d := baseDoc()
	d["id"] = id
	d["sort_at"] = sortAt
	d["published_at"] = sortAt
	return d
}

func ids(items []map[string]any) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it["id"].(string))
	}
	return out
}

func TestBuildOrdersBySortAtDescendingThenByID(t *testing.T) {
	out := build(t, 500,
		docAt("b", "2026-11-20T10:00:00Z"),
		docAt("c", "2026-11-22T10:00:00Z"),
		docAt("a", "2026-11-20T10:00:00Z"), // empata com "b": desempate pelo id
		docAt("d", "2026-11-21T10:00:00Z"),
	)

	if got := fmt.Sprint(ids(out.Items)); got != "[c d a b]" {
		t.Errorf("ordem = %s, want [c d a b]", got)
	}
}

func TestBuildOrdersByTheInstantNotByTheText(t *testing.T) {
	// 12:00-03:00 é 15:00Z, depois de 14:00Z, ainda que o texto "12..." venha antes de "14...".
	out := build(t, 500,
		docAt("utc", "2026-11-20T14:00:00Z"),
		docAt("brt", "2026-11-20T12:00:00-03:00"),
	)

	if got := fmt.Sprint(ids(out.Items)); got != "[brt utc]" {
		t.Errorf("ordem = %s, want [brt utc]", got)
	}
}

func TestBuildCapsAtMaxKeepingTheNewest(t *testing.T) {
	var docs []map[string]any
	for i := 0; i < 10; i++ {
		docs = append(docs, docAt(fmt.Sprintf("i%02d", i), fmt.Sprintf("2026-11-%02dT10:00:00Z", 10+i)))
	}

	out := build(t, 3, docs...)

	got := ids(out.Items)
	sort.Strings(got)
	if fmt.Sprint(got) != "[i07 i08 i09]" || len(out.Items) != 3 {
		t.Errorf("ids = %v, want os 3 mais recentes (i07 i08 i09)", got)
	}
}

func TestBuildAppliesTheCapAfterAdmission(t *testing.T) {
	// Os mais recentes são rejeitados: o teto vale para os admitidos, não para a entrada.
	ruim1 := docAt("ruim1", "2026-11-25T10:00:00Z")
	ruim1["hidden"] = true
	ruim2 := docAt("ruim2", "2026-11-24T10:00:00Z")
	ruim2["hidden"] = true

	out := build(t, 2, ruim1, ruim2, docAt("ok1", "2026-11-23T10:00:00Z"), docAt("ok2", "2026-11-22T10:00:00Z"), docAt("ok3", "2026-11-21T10:00:00Z"))

	if got := fmt.Sprint(ids(out.Items)); got != "[ok1 ok2]" {
		t.Errorf("ids = %s, want [ok1 ok2]", got)
	}
}

func TestBuildZeroMaxUsesTheDefaultCap(t *testing.T) {
	if voucher.DefaultMax != 500 {
		t.Fatalf("DefaultMax = %d, want 500 (ADR-0015)", voucher.DefaultMax)
	}
	out := build(t, 0, docAt("a", "2026-11-22T10:00:00Z"), docAt("b", "2026-11-21T10:00:00Z"))

	if len(out.Items) != 2 {
		t.Errorf("items = %d, want 2 (max 0 significa o teto padrão)", len(out.Items))
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
