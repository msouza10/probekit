package tests

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Contrato da rota GET /api/vouchers no binário (ADR-0017).
//
// A rota só existe quando VOUCHERS_FILE está definida. Ela serve o arquivo, com
// limite de requisições PRÓPRIO (50 chamadas dela não bloqueiam /api/ping) e com
// `Access-Control-Allow-Origin: *` (dado público; o cache de borda vale para
// qualquer origem). O CORS das outras rotas não muda: origem fora da lista continua
// sem o cabeçalho.
//
// Os testes usam o binário de verdade, como o tls_test.go e o version_test.go.

const voucherDoc = `{"last_collected_at":"2026-11-30T14:00:12Z","generated_at":"2026-11-30T14:05:00Z","items":[]}`

const allowedOrigin = "https://probekit.cc"

// vouchersServer sobe o binário com as variáveis extras e devolve um cliente
// que confia no certificado de teste, mais o endereço.
func vouchersServer(t *testing.T, env ...string) (*http.Client, string) {
	t.Helper()
	bin := buildServerWithVersion(t, "")
	certPath, keyPath, cert := writeSelfSigned(t)
	addr := freeAddr(t)

	all := append([]string{
		"ADDR=" + addr,
		"TLS_CERT_FILE=" + certPath,
		"TLS_KEY_FILE=" + keyPath,
	}, env...)
	startServer(t, bin, addr, all...)

	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
	}
	return client, addr
}

func getVouchers(t *testing.T, client *http.Client, addr, path string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, "https://"+addr+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func errorCode(t *testing.T, body string) string {
	t.Helper()
	var e struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("o corpo não é JSON: %v\n%s", err, body)
	}
	return e.Code
}

func TestVouchersRouteIsOffWithoutTheFileVariable(t *testing.T) {
	client, addr := vouchersServer(t) // sem VOUCHERS_FILE

	res, body := getVouchers(t, client, addr, "/api/vouchers", nil)

	if res.StatusCode != http.StatusNotFound || errorCode(t, body) != "not_found" {
		t.Errorf("status = %d, corpo = %s, want 404 not_found (a rota não existe sem VOUCHERS_FILE)", res.StatusCode, body)
	}
}

// O systemd define STATE_DIRECTORY sozinho para um serviço com StateDirectory=. A API
// deriva o arquivo de lá, então o caminho não precisa estar escrito em nenhum arquivo do
// repositório; VOUCHERS_FILE continua valendo como sobrescrita.
func TestVouchersRouteUsesTheSystemdStateDirectoryWhenThereIsNoFileVariable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "vouchers.json"), []byte(voucherDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	client, addr := vouchersServer(t, "STATE_DIRECTORY="+dir) // sem VOUCHERS_FILE

	res, body := getVouchers(t, client, addr, "/api/vouchers", nil)

	if res.StatusCode != http.StatusOK || body != voucherDoc {
		t.Errorf("status = %d, corpo = %s, want 200 com o vouchers.json da pasta de estado", res.StatusCode, body)
	}
}

func TestVouchersRouteStateDirectoryWithoutTheFileAnswers503(t *testing.T) {
	client, addr := vouchersServer(t, "STATE_DIRECTORY="+t.TempDir())

	res, body := getVouchers(t, client, addr, "/api/vouchers", nil)

	if res.StatusCode != http.StatusServiceUnavailable || errorCode(t, body) != "vouchers_unavailable" {
		t.Errorf("status = %d, corpo = %s, want 503 vouchers_unavailable (a rota existe, o arquivo ainda não)", res.StatusCode, body)
	}
}

func TestVouchersFileVariableWinsOverTheStateDirectory(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "vouchers.json"), []byte(`{"origem":"pasta-de-estado"}`), 0o644)
	explicit := filepath.Join(t.TempDir(), "explicito.json")
	_ = os.WriteFile(explicit, []byte(voucherDoc), 0o644)
	client, addr := vouchersServer(t, "STATE_DIRECTORY="+dir, "VOUCHERS_FILE="+explicit)

	_, body := getVouchers(t, client, addr, "/api/vouchers", nil)

	if body != voucherDoc {
		t.Errorf("corpo = %s, want o arquivo de VOUCHERS_FILE (a sobrescrita explícita vale)", body)
	}
}

func TestVouchersRouteAnswers503UntilTheFileExistsThenServesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vouchers.json")
	client, addr := vouchersServer(t, "VOUCHERS_FILE="+path)

	res, body := getVouchers(t, client, addr, "/api/vouchers", nil)
	if res.StatusCode != http.StatusServiceUnavailable || errorCode(t, body) != "vouchers_unavailable" {
		t.Fatalf("sem o arquivo: status = %d, corpo = %s, want 503 vouchers_unavailable", res.StatusCode, body)
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control do 503 = %q, want no-store", got)
	}

	// O arquivo aparece com o servidor no ar: a rota o enxerga sem reiniciar.
	if err := os.WriteFile(path, []byte(voucherDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	res, body = getVouchers(t, client, addr, "/api/vouchers", nil)
	if res.StatusCode != http.StatusOK || body != voucherDoc {
		t.Errorf("com o arquivo: status = %d, corpo = %s, want 200 com o documento", res.StatusCode, body)
	}
	if got := res.Header.Get("Cache-Control"); got != "public, max-age=60, s-maxage=300, stale-if-error=86400" {
		t.Errorf("Cache-Control = %q, want o padrão de 300 s", got)
	}
}

// A rotina de atualização nunca derruba a API: sem a configuração do Cosmos, ou com
// uma credencial que não funciona, a rota segue servindo o arquivo que existir.
func TestVouchersRouteSurvivesAMissingOrBrokenCosmosSetup(t *testing.T) {
	certPath, keyPath, _ := writeSelfSigned(t)
	cert, _ := os.ReadFile(certPath)
	key, _ := os.ReadFile(keyPath)
	pem := filepath.Join(t.TempDir(), "entra.pem")
	_ = os.WriteFile(pem, append(cert, key...), 0o600)

	cases := []struct {
		name string
		env  []string
	}{
		{"sem nenhuma variável do Cosmos", nil},
		{"configuração do Cosmos incompleta (só o endereço)", []string{"COSMOS_ENDPOINT=https://127.0.0.1:1"}},
		{"Cosmos configurado, mas sem credencial do Entra", []string{
			"COSMOS_ENDPOINT=https://127.0.0.1:1", "COSMOS_DATABASE=vouchers", "COSMOS_CONTAINER=vouchers",
		}},
		{"credencial apontando para um certificado que não existe", []string{
			"COSMOS_ENDPOINT=https://127.0.0.1:1", "COSMOS_DATABASE=vouchers", "COSMOS_CONTAINER=vouchers",
			"AZURE_TENANT_ID=00000000-0000-0000-0000-000000000000", "AZURE_CLIENT_ID=00000000-0000-0000-0000-000000000001",
			"AZURE_CLIENT_CERTIFICATE_PATH=" + filepath.Join(t.TempDir(), "nao-existe.pem"),
		}},
		{"tudo configurado, mas o Cosmos e o login do Entra não respondem (endereços locais)", []string{
			"COSMOS_ENDPOINT=https://127.0.0.1:1", "COSMOS_DATABASE=vouchers", "COSMOS_CONTAINER=vouchers",
			"AZURE_TENANT_ID=00000000-0000-0000-0000-000000000000", "AZURE_CLIENT_ID=00000000-0000-0000-0000-000000000001",
			"AZURE_CLIENT_CERTIFICATE_PATH=" + pem, "AZURE_AUTHORITY_HOST=https://127.0.0.1:1",
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vouchers.json")
			_ = os.WriteFile(path, []byte(voucherDoc), 0o644)
			client, addr := vouchersServer(t, append([]string{"VOUCHERS_FILE=" + path}, tc.env...)...)

			res, body := getVouchers(t, client, addr, "/api/vouchers", nil)

			if res.StatusCode != http.StatusOK || body != voucherDoc {
				t.Errorf("status = %d, corpo = %s, want 200 com o arquivo que já existia", res.StatusCode, body)
			}
		})
	}
}

func TestVouchersRouteReadsTheSMaxAgeFromTheEnvironment(t *testing.T) {
	cases := []struct {
		name string
		env  string
		want string
	}{
		{"valor válido", "VOUCHERS_SMAXAGE_SECONDS=120", "public, max-age=60, s-maxage=120, stale-if-error=86400"},
		{"texto inválido volta ao padrão", "VOUCHERS_SMAXAGE_SECONDS=abc", "public, max-age=60, s-maxage=300, stale-if-error=86400"},
		{"zero volta ao padrão", "VOUCHERS_SMAXAGE_SECONDS=0", "public, max-age=60, s-maxage=300, stale-if-error=86400"},
		{"negativo volta ao padrão", "VOUCHERS_SMAXAGE_SECONDS=-5", "public, max-age=60, s-maxage=300, stale-if-error=86400"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vouchers.json")
			_ = os.WriteFile(path, []byte(voucherDoc), 0o644)
			client, addr := vouchersServer(t, "VOUCHERS_FILE="+path, tc.env)

			res, _ := getVouchers(t, client, addr, "/api/vouchers", nil)

			if got := res.Header.Get("Cache-Control"); got != tc.want {
				t.Errorf("Cache-Control = %q, want %q", got, tc.want)
			}
		})
	}
}

// CORS (AGENTS.md: mudança em CORS precisa de teste que exercite o caminho).
func TestVouchersRouteCORS(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vouchers.json")
	_ = os.WriteFile(path, []byte(voucherDoc), 0o644)
	client, addr := vouchersServer(t, "VOUCHERS_FILE="+path, "CORS_ALLOWED_ORIGINS="+allowedOrigin)

	t.Run("a rota responde * para a origem permitida, para a não permitida e para quem não manda Origin", func(t *testing.T) {
		for name, headers := range map[string]map[string]string{
			"origem permitida":     {"Origin": allowedOrigin},
			"origem não permitida": {"Origin": "https://outro-site.example"},
			"sem Origin":           nil,
		} {
			res, body := getVouchers(t, client, addr, "/api/vouchers", headers)

			if res.StatusCode != http.StatusOK || body != voucherDoc {
				t.Errorf("%s: status = %d, want 200 com o documento", name, res.StatusCode)
			}
			if got := res.Header.Get("Access-Control-Allow-Origin"); got != "*" {
				t.Errorf("%s: Access-Control-Allow-Origin = %q, want * (a mesma cópia em cache vale para todas)", name, got)
			}
		}
	})

	t.Run("o CORS das outras rotas não mudou: origem fora da lista continua sem o cabeçalho", func(t *testing.T) {
		res, _ := getVouchers(t, client, addr, "/api/ping?target=10.0.0.1", map[string]string{"Origin": "https://outro-site.example"})

		if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("/api/ping: Access-Control-Allow-Origin = %q, want vazio para origem não permitida", got)
		}
	})

	t.Run("o preflight de uma origem não permitida continua recusado", func(t *testing.T) {
		req, _ := http.NewRequest(http.MethodOptions, "https://"+addr+"/api/vouchers", nil)
		req.Header.Set("Origin", "https://outro-site.example")
		req.Header.Set("Access-Control-Request-Method", "GET")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()

		if res.StatusCode != http.StatusForbidden {
			t.Errorf("preflight não permitido: status = %d, want 403", res.StatusCode)
		}
	})
}

// Limite próprio (plano, Task 15): 50 chamadas a /api/vouchers do mesmo IP não
// bloqueiam a 51ª chamada a /api/ping desse IP.
func TestVouchersRouteHasItsOwnRateLimiter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vouchers.json")
	_ = os.WriteFile(path, []byte(voucherDoc), 0o644)
	client, addr := vouchersServer(t, "VOUCHERS_FILE="+path, "CORS_ALLOWED_ORIGINS="+allowedOrigin)

	// Uma origem fora da lista: o `WithCORS` externo não a autoriza, e mesmo assim o
	// navegador dela precisa conseguir ler o erro `rate_limited`.
	foreign := map[string]string{"Origin": "https://outro-site.example"}

	var lastOK, firstBlocked int
	for i := 1; i <= 55; i++ {
		res, body := getVouchers(t, client, addr, "/api/vouchers", foreign)
		if res.StatusCode == http.StatusOK {
			lastOK = i
			continue
		}
		if firstBlocked == 0 {
			firstBlocked = i
			if res.StatusCode != http.StatusTooManyRequests || errorCode(t, body) != "rate_limited" {
				t.Errorf("chamada %d: status = %d, corpo = %s, want 429 rate_limited", i, res.StatusCode, body)
			}
			if got := res.Header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control do 429 = %q, want no-store (um 429 guardado na borda bloquearia todo mundo)", got)
			}
			if got := res.Header.Get("Access-Control-Allow-Origin"); got != "*" {
				t.Errorf("Access-Control-Allow-Origin do 429 = %q, want * (o navegador de qualquer origem precisa ler rate_limited)", got)
			}
		}
	}
	if lastOK != 50 || firstBlocked != 51 {
		t.Errorf("50 chamadas deviam passar e a 51ª ser bloqueada: última ok = %d, primeira bloqueada = %d", lastOK, firstBlocked)
	}

	// O IP já estourou o limite da rota de vouchers, mas o do ping é outro contador.
	res, body := getVouchers(t, client, addr, "/api/ping?target=10.0.0.1", nil)
	if res.StatusCode == http.StatusTooManyRequests {
		t.Errorf("/api/ping foi bloqueado pelo limite dos vouchers (corpo %s): os limites precisam ser separados", body)
	}
}
