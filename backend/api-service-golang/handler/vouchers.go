package handler

import (
	"api-service-golang/utils"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"
)

// Vouchers serve GET /api/vouchers: o arquivo que a rotina de atualização grava
// (ADR-0017). Nada do conteúdo fica em memória; o que o sistema operacional
// guarda no cache de páginas ele mesmo descarta se a RAM faltar.
//
// A resposta é pública e só de leitura, então traz `Access-Control-Allow-Origin: *`:
// assim a cópia que a Cloudflare guarda vale para qualquer origem. A query string é
// ignorada. Erros nunca são cacheados (`Cache-Control: no-store`).
//
// `sMaxAge` é por quanto tempo os caches compartilhados (a Cloudflare) podem
// reaproveitar a resposta; o navegador a reaproveita por 60 segundos.
func Vouchers(path string, sMaxAge time.Duration) http.Handler {
	cacheControl := fmt.Sprintf("public, max-age=60, s-maxage=%d, stale-if-error=86400", int(sMaxAge.Seconds()))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Dado público e só de leitura: qualquer origem pode ler, inclusive o erro.
		w.Header().Set("Access-Control-Allow-Origin", "*")

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			voucherError(w, http.StatusMethodNotAllowed, "Method not allowed", "invalid_method")
			return
		}

		f, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				voucherError(w, http.StatusServiceUnavailable, "Vouchers are not available yet", "vouchers_unavailable")
				return
			}
			voucherError(w, http.StatusInternalServerError, "Could not read the vouchers", "vouchers_read_failed")
			return
		}
		defer f.Close()

		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			voucherError(w, http.StatusInternalServerError, "Could not read the vouchers", "vouchers_read_failed")
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", cacheControl)
		// O ETag vem do instante de modificação e do tamanho: muda a cada regravação.
		w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
		// ServeContent trata If-None-Match, If-Modified-Since, HEAD e Range.
		http.ServeContent(w, r, "", info.ModTime(), f)
	})
}

// PublicCORS marca todas as respostas de `next` com `Access-Control-Allow-Origin: *`.
// Serve para pôr a política de CORS público POR FORA do limitador de requisições:
// um `429` sai antes de `Vouchers`, e sem isso o navegador de uma origem fora da lista
// não conseguiria ler o erro `rate_limited`. O CORS das outras rotas não passa por aqui.
func PublicCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

// voucherError escreve um erro no contrato padrão {error, code}, sem cache.
func voucherError(w http.ResponseWriter, status int, message, code string) {
	w.Header().Set("Cache-Control", "no-store")
	utils.SetJSON(w, status, utils.ErrorResponse{Error: message, Code: code})
}
