package main

import (
	"api-service-golang/handler"
	"api-service-golang/utils"
	"log"
	"net"
	"net/http"
	"os"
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

	rl := utils.NewRateLimiter()

	WithRateLimit := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := utils.RealIP(r, parsedCIDRs)
			if !rl.Allow(ip) {
				utils.SetJSON(w, http.StatusTooManyRequests, utils.ErrorResponse{
					Error: "Too many requests, try again later",
					Code:  "rate_limited",
				})
				return
			}
			next.ServeHTTP(w, r)
		})
	}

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
