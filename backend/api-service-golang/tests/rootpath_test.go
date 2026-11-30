package tests

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// Contrato: só o caminho exato "/" é o health check. Qualquer outro caminho
// que nenhuma rota registrada atenda responde 404 no contrato padrão
// {error, code}, e não 200 com o JSON da versão.
//
// Por que importa: com 200, uma rota que ainda não existe (como
// /api/vouchers) parece uma resposta válida para o site e para qualquer cache
// na frente da API, que a guardaria.
//
// Os caminhos das rotas registradas (/api/ping, /api/dns-lookup) e o health
// check (GET /, que o validate_api do updater lê procurando "OK") não mudam.
func TestUnknownPathsAreNotFound(t *testing.T) {
	bin := buildServerWithVersion(t, "")
	certPath, keyPath, cert := writeSelfSigned(t)
	addr := freeAddr(t)
	startServer(t, bin, addr,
		"ADDR="+addr,
		"TLS_CERT_FILE="+certPath,
		"TLS_KEY_FILE="+keyPath,
	)

	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
	}

	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantCode   string // vazio: o corpo não é um erro
	}{
		{"unknown path under /api", http.MethodGet, "/api/vouchers", http.StatusNotFound, "not_found"},
		{"unknown top-level path", http.MethodGet, "/qualquer-coisa", http.StatusNotFound, "not_found"},
		{"extra segment after a registered route", http.MethodGet, "/api/ping/extra", http.StatusNotFound, "not_found"},
		{"unknown path with a query string", http.MethodGet, "/api/vouchers?limit=50", http.StatusNotFound, "not_found"},
		{"unknown path is 404 even for a method the root would refuse", http.MethodPost, "/api/vouchers", http.StatusNotFound, "not_found"},
		{"the root still answers the health check", http.MethodGet, "/", http.StatusOK, ""},
		{"the root still refuses other methods", http.MethodPost, "/", http.StatusMethodNotAllowed, "invalid_method"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, "https://"+addr+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := client.Do(req)
			if err != nil {
				t.Fatalf("%s %s: %v", tc.method, tc.path, err)
			}
			defer res.Body.Close()

			if res.StatusCode != tc.wantStatus {
				t.Errorf("status = %d, want %d", res.StatusCode, tc.wantStatus)
			}

			var body map[string]any
			if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatalf("o corpo não é JSON: %v", err)
			}

			if tc.wantCode == "" {
				if body["message"] != "OK" {
					t.Errorf("message = %v, want %q", body["message"], "OK")
				}
				return
			}
			if body["code"] != tc.wantCode {
				t.Errorf("code = %v, want %q", body["code"], tc.wantCode)
			}
			if _, ok := body["error"].(string); !ok {
				t.Errorf("o corpo precisa de {error, code}, veio %v", body)
			}
			if _, leaked := body["version"]; leaked {
				t.Errorf("um 404 não pode devolver a versão da API: %v", body)
			}
		})
	}
}
