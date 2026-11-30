package tests

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"api-service-golang/utils"
)

// fakeClock é um relógio que o teste move à mão. Tem mutex porque o teste de
// concorrência lê e avança o tempo de goroutines diferentes.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// window é a janela de contagem do limitador (5 minutos, fixa em Allow).
const window = 5 * time.Minute

// Issue #135: o limitador só acrescentava entradas, então IPs que não voltam
// ficavam na memória até o deploy seguinte. Estes testes fixam a limpeza sem
// mexer no limite (50 requisições por IP por janela).
func TestRateLimiterCleanup(t *testing.T) {
	t.Run("removes the entry of an IP idle for more than the window", func(t *testing.T) {
		clock := newFakeClock()
		rl := utils.NewRateLimiterWithClock(clock.Now)

		rl.Allow("203.0.113.1")
		if got := rl.Len(); got != 1 {
			t.Fatalf("antes do prazo: want 1 entry, got %d", got)
		}

		clock.Advance(window + time.Second)
		rl.Allow("203.0.113.2") // qualquer requisição dispara a limpeza

		if got := rl.Len(); got != 1 {
			t.Errorf("depois do prazo: want 1 entry (só o IP novo), got %d", got)
		}
	})

	t.Run("keeps the count of an active IP before the window ends", func(t *testing.T) {
		clock := newFakeClock()
		rl := utils.NewRateLimiterWithClock(clock.Now)
		ip := "203.0.113.10"

		for i := 1; i <= 50; i++ {
			rl.Allow(ip)
		}

		clock.Advance(window - time.Minute)
		rl.Allow("203.0.113.11") // outro IP faz requisição: nada deve ser limpo ainda

		if rl.Allow(ip) {
			t.Error("IP ativo antes do prazo: want blocked, got allowed (a contagem foi perdida)")
		}
	})

	t.Run("lets a blocked IP back in once its window has passed", func(t *testing.T) {
		clock := newFakeClock()
		rl := utils.NewRateLimiterWithClock(clock.Now)
		ip := "203.0.113.20"

		for i := 1; i <= 50; i++ {
			rl.Allow(ip)
		}
		if rl.Allow(ip) {
			t.Fatal("request 51: want blocked, got allowed")
		}

		clock.Advance(window + time.Second)

		if !rl.Allow(ip) {
			t.Error("depois da janela: want allowed (contagem nova), got blocked")
		}
	})

	t.Run("different IPs keep independent limits after a cleanup", func(t *testing.T) {
		clock := newFakeClock()
		rl := utils.NewRateLimiterWithClock(clock.Now)
		ipA := "203.0.113.30"
		ipB := "203.0.113.31"

		for i := 1; i <= 50; i++ {
			rl.Allow(ipA) // A esgota a janela agora
		}
		clock.Advance(4 * time.Minute)
		for i := 1; i <= 10; i++ {
			rl.Allow(ipB) // B começa a janela 4 minutos depois
		}
		clock.Advance(2 * time.Minute) // A passou do prazo (6 min), B não (2 min)

		if !rl.Allow(ipA) { // dispara a limpeza: A sai, B fica
			t.Error("ipA: want allowed depois da janela, got blocked")
		}
		// B já gastou 10 e a limpeza não pode ter zerado isso: sobram 40.
		for i := 1; i <= 40; i++ {
			if !rl.Allow(ipB) {
				t.Fatalf("ipB request %d: want allowed, got blocked", i)
			}
		}
		if rl.Allow(ipB) {
			t.Error("ipB: want blocked depois de 50, got allowed (a limpeza zerou a contagem de B)")
		}
	})

	t.Run("shrinks to almost nothing after 100k distinct IPs go quiet", func(t *testing.T) {
		clock := newFakeClock()
		rl := utils.NewRateLimiterWithClock(clock.Now)

		for i := 0; i < 100_000; i++ {
			rl.Allow(fmt.Sprintf("10.%d.%d.%d", i>>16&0xff, i>>8&0xff, i&0xff))
		}
		if got := rl.Len(); got != 100_000 {
			t.Fatalf("antes do prazo: want 100000 entries, got %d", got)
		}

		clock.Advance(window + time.Second)
		rl.Allow("203.0.113.99")

		if got := rl.Len(); got != 1 {
			t.Errorf("depois do prazo: want 1 entry, got %d", got)
		}
	})

	t.Run("is safe with cleanup running alongside requests", func(t *testing.T) {
		// Vale com `go test -race`: a limpeza e o Allow usam o mesmo mutex.
		clock := newFakeClock()
		rl := utils.NewRateLimiterWithClock(clock.Now)

		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(g int) {
				defer wg.Done()
				for i := 0; i < 2_000; i++ {
					rl.Allow(fmt.Sprintf("198.51.100.%d", (g*2_000+i)%250))
					if i%100 == 0 {
						clock.Advance(window + time.Second) // força varreduras no meio do tráfego
					}
					_ = rl.Len()
				}
			}(g)
		}
		wg.Wait()
	})
}
