package main

import (
	"api-service-golang/handler"
	"api-service-golang/utils"
	"api-service-golang/voucher"
	"context"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
)

var version = "dev"

func main() {
	originRegion := os.Getenv("ORIGIN_REGION")
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// O padrão "/" casa com qualquer caminho que nenhuma rota atenda. Só o
		// caminho exato é o health check; o resto é 404, para uma rota que ainda
		// não existe não parecer uma resposta válida.
		if r.URL.Path != "/" {
			utils.SetJSON(w, http.StatusNotFound, utils.ErrorResponse{
				Error: "Not found",
				Code:  "not_found",
			})
			return
		}

		if r.Method != http.MethodGet {
			utils.SetJSON(w, http.StatusMethodNotAllowed, utils.ErrorResponse{
				Error: "Method not allowed",
				Code:  "invalid_method",
			})
			return
		}

		res := utils.Response{
			Message:      "OK",
			Version:      version,
			OriginRegion: originRegion,
		}

		utils.SetJSON(w, http.StatusOK, res)
	})

	cloudflareCIDRs, err := utils.TrustedProxyCIDRs()
	if err != nil {
		log.Printf("Error getting cloudflare cidrs: %s", err)
	}

	parsedCIDRs := make([]*net.IPNet, 0, len(cloudflareCIDRs))
	for _, cidr := range cloudflareCIDRs {
		_, ipNet, err := net.ParseCIDR(cidr)
		if err != nil {
			log.Printf("Invalid cidr - %s: %v", cidr, err)
			continue
		}
		parsedCIDRs = append(parsedCIDRs, ipNet)
	}

	log.Printf("Cloudflare trusted ranges loaded: %d", len(parsedCIDRs))

	// Cada grupo de rotas tem o seu limitador: o contador de uma rota não gasta o da outra.
	rateLimited := func(rl *utils.RateLimiter) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ip := utils.RealIP(r, parsedCIDRs)
				if !rl.Allow(ip) {
					// Um 429 guardado na borda bloquearia todo mundo.
					w.Header().Set("Cache-Control", "no-store")
					utils.SetJSON(w, http.StatusTooManyRequests, utils.ErrorResponse{
						Error: "Too many requests, try again later",
						Code:  "rate_limited",
					})
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}

	WithRateLimit := rateLimited(utils.NewRateLimiter())

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":443"
	}

	log.Printf("Server running (HTTPS) on %s", addr)
	log.Printf("Version: %s", version)

	log.Println("root endpoint - /")

	http.Handle("/api/ping", WithRateLimit(handler.Ping(originRegion)))
	log.Println("ping endpoint - /api/ping?target=<target>&count=<count>&timeout=<timeout>")

	http.Handle("/api/dns-lookup", WithRateLimit(handler.Lookup(originRegion)))
	log.Println("dns-lookup endpoint - /api/dns-lookup?domain=<domain>")

	// A rota dos vouchers só existe quando VOUCHERS_FILE aponta o arquivo que a rotina
	// de atualização grava (ADR-0017). Tem limitador próprio e cache de borda.
	if voucherFile := voucherFilePath(); voucherFile != "" {
		sMaxAge := voucherSMaxAge(os.Getenv("VOUCHERS_SMAXAGE_SECONDS"))
		// O CORS público fica por fora do limitador, para o `429` também levá-lo.
		http.Handle("/api/vouchers", handler.PublicCORS(rateLimited(utils.NewRateLimiter())(handler.Vouchers(voucherFile, sMaxAge))))
		log.Printf("vouchers endpoint - /api/vouchers (s-maxage %s)", sMaxAge)
		startVoucherRefresher(voucherFile)
	} else {
		log.Println("vouchers endpoint desligado: sem VOUCHERS_FILE nem STATE_DIRECTORY")
	}

	certFile, keyFile, err := utils.TLSFilesFromEnv()
	if err != nil {
		log.Fatal(err)
	}

	log.Printf("Origin region: %s", originRegion)

	origins := utils.OriginsFromEnv()
	log.Printf("CORS allowed origins: %v", origins)

	cors := utils.WithCORS(origins, http.DefaultServeMux)

	if err := http.ListenAndServeTLS(addr, certFile, keyFile, cors); err != nil {
		log.Fatal(err)
	}
}

// startVoucherRefresher inicia a rotina que mantém o arquivo dos vouchers em dia, se o
// Cosmos estiver configurado (ADR-0017): a cada 5 minutos lê o `last_run` e só regrava
// o arquivo quando há coleta nova. A credencial é um principal de serviço do Entra com
// certificado (ADR-0014), lida do ambiente: AZURE_TENANT_ID, AZURE_CLIENT_ID e
// AZURE_CLIENT_CERTIFICATE_PATH. Sem a configuração, ou com uma credencial que não
// funciona, a API segue de pé e a rota serve o arquivo que houver.
func startVoucherRefresher(path string) {
	endpoint := os.Getenv("COSMOS_ENDPOINT")
	database := os.Getenv("COSMOS_DATABASE")
	container := os.Getenv("COSMOS_CONTAINER")
	if endpoint == "" || database == "" || container == "" {
		log.Println("vouchers: COSMOS_ENDPOINT, COSMOS_DATABASE e COSMOS_CONTAINER ausentes; sem atualização, a rota serve só o arquivo que existir")
		return
	}

	cred, err := azidentity.NewEnvironmentCredential(nil)
	if err != nil {
		log.Printf("vouchers: credencial do Entra inválida (%v); sem atualização", err)
		return
	}
	source, err := voucher.NewCosmosSource(endpoint, database, container, cred)
	if err != nil {
		log.Printf("vouchers: não consegui abrir o Cosmos (%v); sem atualização", err)
		return
	}

	refresher := &voucher.Refresher{Source: source, Path: path, Max: voucher.DefaultMax}
	go refresher.Run(context.Background(), 5*time.Minute)
	log.Println("vouchers: atualização do arquivo a cada 5 minutos")
}

// voucherFilePath diz onde está o arquivo do documento de vouchers: VOUCHERS_FILE, se
// estiver definida (uma sobrescrita explícita), ou `vouchers.json` dentro de
// STATE_DIRECTORY, que o systemd define sozinho para um serviço com `StateDirectory=`.
// Assim o caminho não precisa estar escrito em nenhum arquivo do repositório. Vazio
// significa que a rota não existe.
func voucherFilePath() string {
	if path := os.Getenv("VOUCHERS_FILE"); path != "" {
		return path
	}
	if dir := os.Getenv("STATE_DIRECTORY"); dir != "" {
		return filepath.Join(dir, "vouchers.json")
	}
	return ""
}

// voucherSMaxAge lê VOUCHERS_SMAXAGE_SECONDS: por quanto tempo a Cloudflare pode
// reaproveitar a resposta dos vouchers. Vazio, inválido ou não positivo volta ao
// padrão de 300 segundos.
func voucherSMaxAge(raw string) time.Duration {
	const standard = 300 * time.Second
	if raw == "" {
		return standard
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds <= 0 {
		log.Printf("VOUCHERS_SMAXAGE_SECONDS inválido (%q); usando %s", raw, standard)
		return standard
	}
	return time.Duration(seconds) * time.Second
}
