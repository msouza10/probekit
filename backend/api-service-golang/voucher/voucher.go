// Package voucher monta o documento de descontos que a API serve (ADR-0017).
//
// O coletor grava os itens no Cosmos já limpos (datas, textos, fornecedor). Aqui
// o Go só ADMITE: aplica a regra de admissão, ordena, aplica o teto e monta o
// JSON da resposta. Um item que não tem o formato esperado é descartado, nunca
// consertado.
package voucher

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	// DefaultMax é o teto de itens do documento (ADR-0015).
	DefaultMax = 500

	// MinConfidence é a confiança mínima para um item aparecer (valor inicial da
	// ADR-0015, ajustado depois com dados reais).
	MinConfidence = 0.5

	// timeLayout é o formato de data e hora do contrato: UTC, com segundos e Z.
	timeLayout = "2006-01-02T15:04:05Z"

	// dateLayout é o formato de uma data sem hora: AAAA-MM-DD.
	dateLayout = "2006-01-02"
)

// Run é o documento `last_run` do Cosmos: o resumo da última execução do coletor.
type Run struct {
	FinishedAt string `json:"finished_at"`
	Status     string `json:"status"`
}

// Doc é o item como está no Cosmos (ADR-0015): só os campos que a API usa.
// `Hidden` é ponteiro de propósito: um item sem o campo não aparece, e o
// coletor sempre o grava.
type Doc struct {
	ID              string     `json:"id"`
	Type            string     `json:"type"`
	URL             string     `json:"url"`
	Title           string     `json:"title"`
	PublishedAt     *string    `json:"published_at"`
	SortAt          string     `json:"sort_at"`
	Source          PostSource `json:"source"`
	Analysis        Analysis   `json:"analysis"`
	DiscountPercent *int       `json:"discount_percent"`
	Hidden          *bool      `json:"hidden"`
}

// PostSource é a fonte (o feed) de onde o post veio.
type PostSource struct {
	Name string `json:"name"`
}

// Analysis é o ciclo da análise do LLM.
type Analysis struct {
	Status string  `json:"status"`
	Result *Result `json:"result"`
}

// Result é a resposta do LLM, já limpa pelo coletor.
type Result struct {
	IsVoucher      bool     `json:"is_voucher"`
	Confidence     float64  `json:"confidence"`
	Vendor         *string  `json:"vendor"`
	PromotionName  *string  `json:"promotion_name"`
	PromotionType  *string  `json:"promotion_type"`
	Certifications []string `json:"certifications"`
	VoucherCode    *string  `json:"voucher_code"`
	Discount       *string  `json:"discount"`
	StartDate      *string  `json:"start_date"`
	EndDate        *string  `json:"end_date"`
	Regions        []string `json:"regions"`
}

// Item é o que a API devolve: os campos do contrato da ADR-0015, e nada mais.
type Item struct {
	ID              string   `json:"id"`
	URL             string   `json:"url"`
	Title           string   `json:"title"`
	Vendor          string   `json:"vendor"`
	PromotionName   *string  `json:"promotion_name"`
	PromotionType   string   `json:"promotion_type"`
	DiscountText    string   `json:"discount_text"`
	DiscountPercent *int     `json:"discount_percent"`
	Certifications  []string `json:"certifications"`
	VoucherCode     *string  `json:"voucher_code"`
	StartDate       *string  `json:"start_date"`
	EndDate         *string  `json:"end_date"`
	Regions         []string `json:"regions"`
	PublishedAt     *string  `json:"published_at"`
	SourceName      string   `json:"source_name"`
}

// Document é a resposta de GET /api/vouchers.
type Document struct {
	LastCollectedAt string `json:"last_collected_at"`
	GeneratedAt     string `json:"generated_at"`
	Items           []Item `json:"items"`
}

// Build monta o JSON do documento: admite os itens, ordena por `sort_at`
// decrescente (desempate pelo `id`) e fica com os `max` primeiros (DefaultMax se
// `max` não for positivo). Devolve erro se o `run` não trouxer um `finished_at`
// válido, porque sem `last_collected_at` não há documento.
func Build(docs []Doc, run Run, now time.Time, max int) ([]byte, error) {
	if _, err := time.Parse(time.RFC3339, run.FinishedAt); err != nil {
		return nil, fmt.Errorf("last_run sem finished_at válido (%q): %w", run.FinishedAt, err)
	}
	if max <= 0 {
		max = DefaultMax
	}

	type entry struct {
		item Item
		at   time.Time
	}
	admitted := make([]entry, 0, len(docs))
	for _, d := range docs {
		item, at, ok := admit(d)
		if ok {
			admitted = append(admitted, entry{item: item, at: at})
		}
	}

	sort.SliceStable(admitted, func(i, j int) bool {
		if !admitted[i].at.Equal(admitted[j].at) {
			return admitted[i].at.After(admitted[j].at)
		}
		return admitted[i].item.ID < admitted[j].item.ID
	})
	if len(admitted) > max {
		admitted = admitted[:max]
	}

	items := make([]Item, 0, len(admitted))
	for _, e := range admitted {
		items = append(items, e.item)
	}
	return json.Marshal(Document{
		LastCollectedAt: run.FinishedAt,
		GeneratedAt:     now.UTC().Format(timeLayout),
		Items:           items,
	})
}

// admit aplica a regra de admissão (ADR-0017, decisão e) e o formato esperado.
// Devolve o item de resposta, o instante de ordenação e se o item entra.
func admit(d Doc) (Item, time.Time, bool) {
	// O formato esperado: o que o coletor sempre grava. Fora disso, descarta.
	if d.Type != "item" || d.ID == "" || strings.TrimSpace(d.Title) == "" || !safeHTTPURL(d.URL) {
		return Item{}, time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, d.SortAt)
	if err != nil {
		return Item{}, time.Time{}, false
	}
	if d.PublishedAt != nil && *d.PublishedAt != "" {
		if _, err := time.Parse(time.RFC3339, *d.PublishedAt); err != nil {
			return Item{}, time.Time{}, false
		}
	}

	// A regra de admissão: um desconto confirmado, de um fornecedor conhecido.
	if d.Hidden == nil || *d.Hidden {
		return Item{}, time.Time{}, false
	}
	if d.Analysis.Status != "done" || d.Analysis.Result == nil {
		return Item{}, time.Time{}, false
	}
	r := d.Analysis.Result
	if !r.IsVoucher || r.Confidence < MinConfidence {
		return Item{}, time.Time{}, false
	}
	vendor := strings.TrimSpace(deref(r.Vendor))
	discount := strings.TrimSpace(deref(r.Discount))
	if vendor == "" || discount == "" {
		return Item{}, time.Time{}, false
	}

	start, ok := optionalDate(r.StartDate)
	if !ok {
		return Item{}, time.Time{}, false
	}
	end, ok := optionalDate(r.EndDate)
	if !ok {
		return Item{}, time.Time{}, false
	}

	promotionType := strings.TrimSpace(deref(r.PromotionType))
	if promotionType == "" {
		promotionType = "other"
	}

	return Item{
		ID:              d.ID,
		URL:             d.URL,
		Title:           d.Title,
		Vendor:          vendor,
		PromotionName:   nonEmpty(r.PromotionName),
		PromotionType:   promotionType,
		DiscountText:    discount,
		DiscountPercent: d.DiscountPercent,
		Certifications:  nonNilList(r.Certifications),
		VoucherCode:     nonEmpty(r.VoucherCode),
		StartDate:       start,
		EndDate:         end,
		Regions:         nonNilList(r.Regions),
		PublishedAt:     nonEmpty(d.PublishedAt),
		SourceName:      d.Source.Name,
	}, at, true
}

// optionalDate aceita um valor ausente ou vazio (devolve nil) e uma data real
// AAAA-MM-DD; qualquer outra coisa é um item malformado (ok = false).
func optionalDate(s *string) (*string, bool) {
	v := nonEmpty(s)
	if v == nil {
		return nil, true
	}
	if _, err := time.Parse(dateLayout, *v); err != nil {
		return nil, false
	}
	return v, true
}

// safeHTTPURL é verdadeira para um endereço http ou https, com servidor e sem
// caracteres de controle.
func safeHTTPURL(raw string) bool {
	if raw == "" {
		return false
	}
	for _, c := range raw {
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// nonEmpty devolve nil para um valor ausente ou só com espaços.
func nonEmpty(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

// nonNilList devolve uma lista vazia no lugar de nil, para o JSON ser [] e não null.
func nonNilList(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
