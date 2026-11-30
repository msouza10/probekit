package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"api-service-golang/handler"
	"api-service-golang/voucher"
)

// Contrato da rota GET /api/vouchers (ADR-0017, decisões b e f).
//
// handler.Vouchers(path, sMaxAge) apenas SERVE o arquivo que a rotina de atualização
// grava: nada do conteúdo fica em memória, e a rota enxerga uma regravação sem
// reiniciar. O arquivo é público e só de leitura, então a resposta traz
// `Access-Control-Allow-Origin: *`: assim a cópia que a Cloudflare guarda vale para
// qualquer origem, e o cache não precisa separar cópias por `Origin`.
//
// Sem o arquivo, a rota responde 503 `vouchers_unavailable`; erros nunca são cacheados.

const doc = `{"last_collected_at":"2026-11-30T14:00:12Z","generated_at":"2026-11-30T14:05:00Z","items":[]}`

const wantCacheControl = "public, max-age=60, s-maxage=300, stale-if-error=86400"

func fileWith(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "vouchers.json")
	if err := voucher.WriteAtomic(path, []byte(content)); err != nil {
		t.Fatal(err)
	}
	return path
}

func serve(h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) apiError {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("o corpo do erro não é JSON: %v\n%s", err, rec.Body.String())
	}
	if len(raw) != 2 {
		t.Errorf("o corpo do erro precisa ter só {error, code}, veio %v", raw)
	}
	var e apiError
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	return e
}

func TestVouchersServesTheFile(t *testing.T) {
	h := handler.Vouchers(fileWith(t, doc), 300*time.Second)

	rec := serve(h, http.MethodGet, "/api/vouchers", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != doc {
		t.Errorf("corpo = %q, want o conteúdo do arquivo", rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != wantCacheControl {
		t.Errorf("Cache-Control = %q, want %q", got, wantCacheControl)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want * (dado público: o cache vale para qualquer origem)", got)
	}
	if rec.Header().Get("ETag") == "" || rec.Header().Get("Last-Modified") == "" {
		t.Errorf("ETag = %q, Last-Modified = %q, want os dois preenchidos", rec.Header().Get("ETag"), rec.Header().Get("Last-Modified"))
	}
}

func TestVouchersUsesTheConfiguredSMaxAge(t *testing.T) {
	h := handler.Vouchers(fileWith(t, doc), 120*time.Second)

	got := serve(h, http.MethodGet, "/api/vouchers", nil).Header().Get("Cache-Control")

	if want := "public, max-age=60, s-maxage=120, stale-if-error=86400"; got != want {
		t.Errorf("Cache-Control = %q, want %q", got, want)
	}
}

func TestVouchersConditionalRequestsAnswer304WithoutABody(t *testing.T) {
	h := handler.Vouchers(fileWith(t, doc), 300*time.Second)
	first := serve(h, http.MethodGet, "/api/vouchers", nil)
	etag, lastModified := first.Header().Get("ETag"), first.Header().Get("Last-Modified")

	byETag := serve(h, http.MethodGet, "/api/vouchers", map[string]string{"If-None-Match": etag})
	byDate := serve(h, http.MethodGet, "/api/vouchers", map[string]string{"If-Modified-Since": lastModified})
	other := serve(h, http.MethodGet, "/api/vouchers", map[string]string{"If-None-Match": `"outro"`})

	for name, rec := range map[string]*httptest.ResponseRecorder{"If-None-Match": byETag, "If-Modified-Since": byDate} {
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Errorf("%s: status = %d, corpo = %d bytes, want 304 sem corpo", name, rec.Code, rec.Body.Len())
		}
	}
	if other.Code != http.StatusOK || other.Body.String() != doc {
		t.Errorf("ETag diferente: status = %d, want 200 com o corpo", other.Code)
	}
}

func TestVouchersSeesTheNewFileWithoutARestart(t *testing.T) {
	path := fileWith(t, doc)
	h := handler.Vouchers(path, 300*time.Second)
	first := serve(h, http.MethodGet, "/api/vouchers", nil)

	novo := `{"last_collected_at":"2026-11-30T15:00:09Z","generated_at":"2026-11-30T15:05:00Z","items":[{"id":"a1"}]}`
	if err := voucher.WriteAtomic(path, []byte(novo)); err != nil {
		t.Fatal(err)
	}
	second := serve(h, http.MethodGet, "/api/vouchers", nil)

	if second.Body.String() != novo {
		t.Errorf("corpo = %q, want o arquivo novo (a rota não pode guardar o conteúdo em memória)", second.Body.String())
	}
	if first.Header().Get("ETag") == second.Header().Get("ETag") {
		t.Error("o ETag não mudou com o arquivo")
	}
}

func TestVouchersAnswersHEADWithHeadersAndNoBody(t *testing.T) {
	h := handler.Vouchers(fileWith(t, doc), 300*time.Second)

	rec := serve(h, http.MethodHead, "/api/vouchers", nil)

	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD: status = %d, corpo = %d bytes, want 200 sem corpo", rec.Code, rec.Body.Len())
	}
	if got := rec.Header().Get("Cache-Control"); got != wantCacheControl {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestVouchersIgnoresTheQueryString(t *testing.T) {
	h := handler.Vouchers(fileWith(t, doc), 300*time.Second)

	for _, target := range []string{
		"/api/vouchers?limit=5",
		"/api/vouchers?cursor=abc&limit=100",
		"/api/vouchers?x=1",
	} {
		rec := serve(h, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK || rec.Body.String() != doc {
			t.Errorf("%s: status = %d, want 200 com o mesmo documento (sem limit nem cursor)", target, rec.Code)
		}
	}
}

func TestVouchersWithoutTheFileAnswers503AndIsNeverCached(t *testing.T) {
	h := handler.Vouchers(filepath.Join(t.TempDir(), "ainda-nao-existe.json"), 300*time.Second)

	rec := serve(h, http.MethodGet, "/api/vouchers", nil)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if e := decodeError(t, rec); e.Code != "vouchers_unavailable" || e.Error == "" {
		t.Errorf("erro = %+v, want code vouchers_unavailable e uma mensagem", e)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control do erro = %q, want no-store (um 503 nunca pode ser guardado)", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin do erro = %q, want * (o site precisa ler o código do erro)", got)
	}
}

func TestVouchersRefusesOtherMethods(t *testing.T) {
	h := handler.Vouchers(fileWith(t, doc), 300*time.Second)

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := serve(h, method, "/api/vouchers", nil)

		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: status = %d, want 405", method, rec.Code)
			continue
		}
		if e := decodeError(t, rec); e.Code != "invalid_method" {
			t.Errorf("%s: code = %q, want invalid_method", method, e.Code)
		}
		if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
			t.Errorf("%s: Allow = %q, want %q", method, got, "GET, HEAD")
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", method, got)
		}
	}
}

func TestVouchersPathThatIsNotAFileAnswers500AndIsNeverCached(t *testing.T) {
	h := handler.Vouchers(t.TempDir(), 300*time.Second) // um diretório no lugar do arquivo

	rec := serve(h, http.MethodGet, "/api/vouchers", nil)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if e := decodeError(t, rec); e.Code != "vouchers_read_failed" {
		t.Errorf("code = %q, want vouchers_read_failed", e.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

// A política pública fica por fora do limitador: mesmo quando quem responde é o
// limitador (um 429) e o handler de vouchers nem chega a rodar, o cabeçalho sai.
func TestPublicCORSMarksTheResponseEvenWhenTheInnerHandlerRefuses(t *testing.T) {
	refuses := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})

	rec := serve(handler.PublicCORS(refuses), http.MethodGet, "/api/vouchers", map[string]string{
		"Origin": "https://outro-site.example",
	})

	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429 (o PublicCORS não pode mudar a resposta)", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("Access-Control-Allow-Origin = %q, want *", got)
	}
}

func TestVouchersDoesNotLeakThePathInErrors(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "segredo-interno", "vouchers.json")
	h := handler.Vouchers(caminho, 300*time.Second)

	rec := serve(h, http.MethodGet, "/api/vouchers", nil)

	if strings.Contains(rec.Body.String(), "segredo-interno") || strings.Contains(rec.Body.String(), os.TempDir()) {
		t.Errorf("o erro vazou o caminho do arquivo: %s", rec.Body.String())
	}
}
