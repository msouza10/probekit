package utils

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// rateLimitWindow é a janela de contagem: depois dela, o IP começa do zero.
const rateLimitWindow = 5 * time.Minute

type RateLimiter struct {
	requests  map[string]int
	lastSeen  map[string]time.Time // início da janela de cada IP
	lastSweep time.Time
	now       func() time.Time
	mu        sync.Mutex
}

type cloudflareCIDRs struct {
	Success bool `json:"success"`
	Result  struct {
		IPv4CIDRs []string `json:"ipv4_cidrs"`
		IPv6CIDRs []string `json:"ipv6_cidrs"`
	} `json:"result"`
}

func NewRateLimiter() *RateLimiter {
	return NewRateLimiterWithClock(time.Now)
}

// NewRateLimiterWithClock deixa o teste mover o tempo sem esperar 5 minutos de verdade.
func NewRateLimiterWithClock(now func() time.Time) *RateLimiter {
	return &RateLimiter{
		requests:  make(map[string]int),
		lastSeen:  make(map[string]time.Time),
		lastSweep: now(),
		now:       now,
	}
}

// Len diz quantos IPs o limitador guarda na memória agora.
func (rl *RateLimiter) Len() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.lastSeen)
}

// sweep remove os IPs cuja janela já acabou. Precisa ser chamado com rl.mu travado.
// Não muda o comportamento: um IP com janela vencida já seria zerado no próximo
// Allow, então apagá-lo antes dá o mesmo resultado, só que sem ocupar memória.
func (rl *RateLimiter) sweep(now time.Time) {
	for ip, start := range rl.lastSeen {
		if now.Sub(start) > rateLimitWindow {
			delete(rl.lastSeen, ip)
			delete(rl.requests, ip)
		}
	}
	rl.lastSweep = now
}

func TrustedProxyCIDRs() ([]string, error) {
	// url to get cloudflare ips
	// https://api.cloudflare.com/client/v4/ips
	// I need build request to get cloudflare ips
	// and return the list of cidrs

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	url := "https://api.cloudflare.com/client/v4/ips"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request to Cloudflare CIDRs: %w", err)
	}

	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error making request to Cloudflare CIDRs: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Cloudflare CIDRs returned non-200 status: %d", resp.StatusCode)
	}
	data := cloudflareCIDRs{}

	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("decoding Cloudflare CIDRs: %w", err)
	}

	if !data.Success {
		return nil, fmt.Errorf("Cloudflare CIDRs request failed")
	}

	results := append(data.Result.IPv4CIDRs, data.Result.IPv6CIDRs...)
	if len(results) == 0 {
		return nil, fmt.Errorf("no CIDRs found")
	}

	return results, nil
}

func (rl *RateLimiter) Allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	// Uma varredura por janela: o custo é proporcional ao número de IPs, e roda
	// no máximo uma vez a cada 5 minutos, dentro do próprio Allow (sem goroutine).
	if now.Sub(rl.lastSweep) > rateLimitWindow {
		rl.sweep(now)
	}
	if lastSeen, ok := rl.lastSeen[ip]; ok {
		if now.Sub(lastSeen) > rateLimitWindow {
			rl.requests[ip] = 0
			rl.lastSeen[ip] = now
		}
	} else {
		rl.lastSeen[ip] = now
	}

	if rl.requests[ip] >= 50 {
		return false
	}

	rl.requests[ip]++
	return true
}
