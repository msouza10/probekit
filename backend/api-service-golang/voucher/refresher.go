package voucher

import (
	"context"
	"fmt"
	"log"
	"time"
)

// Source é de onde a rotina lê: o documento `last_run` e os itens candidatos.
// A implementação real fala com o Cosmos; os testes usam uma fonte falsa.
type Source interface {
	// LastRun devolve o resumo da última execução do coletor.
	LastRun(ctx context.Context) (Run, error)
	// Items devolve até `limit` itens candidatos, os mais recentes primeiro. A fonte
	// pode pré-filtrar; a regra de admissão final é do Build.
	Items(ctx context.Context, limit int) ([]Doc, error)
}

// Refresher mantém o arquivo do documento em dia (ADR-0017, decisão c).
//
// Cada rodada lê o `last_run` (uma leitura por chave, ~1 RU) e só regrava o
// arquivo quando o `finished_at` mudou e a coleta não falhou. Se qualquer passo
// dá erro, o arquivo anterior permanece e a rodada seguinte tenta de novo.
//
// Não há estado compartilhado: só a goroutine de Run chama Refresh, então
// `lastSeen` não precisa de trava.
type Refresher struct {
	Source Source
	Path   string
	// Max é o teto de itens do documento (DefaultMax se não for positivo).
	Max int
	// Limit é quantos candidatos pedir à fonte (2 x Max se não for positivo): a
	// admissão descarta uma parte deles, e o teto vale depois dela.
	Limit int
	// Now e Logf existem para os testes; os padrões são time.Now e log.Printf.
	Now  func() time.Time
	Logf func(format string, args ...any)

	// lastSeen é o `finished_at` do documento que está no arquivo.
	lastSeen string
	started  bool
}

func (r *Refresher) max() int {
	if r.Max <= 0 {
		return DefaultMax
	}
	return r.Max
}

func (r *Refresher) limit() int {
	if r.Limit > 0 {
		return r.Limit
	}
	return 2 * r.max()
}

func (r *Refresher) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Refresher) logf(format string, args ...any) {
	if r.Logf != nil {
		r.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// Refresh faz uma rodada e diz se regravou o arquivo.
func (r *Refresher) Refresh(ctx context.Context) (bool, error) {
	// Ao começar, parte do `last_collected_at` do arquivo que já existe, para não
	// regravar à toa depois de um reinício. Um arquivo ausente ou quebrado só
	// significa "não sei ainda".
	if !r.started {
		r.started = true
		if at, err := CollectedAt(r.Path); err == nil {
			r.lastSeen = at
		}
	}

	run, err := r.Source.LastRun(ctx)
	if err != nil {
		return false, fmt.Errorf("lendo o last_run: %w", err)
	}
	if run.Status == "failed" {
		// Uma coleta que falhou não vira "última coleta": o arquivo fica como está.
		r.logf("vouchers: o last_run terminou com falha (%s); mantendo o arquivo", run.FinishedAt)
		return false, nil
	}
	if run.FinishedAt != "" && run.FinishedAt == r.lastSeen {
		return false, nil
	}

	docs, err := r.Source.Items(ctx, r.limit())
	if err != nil {
		return false, fmt.Errorf("lendo os itens: %w", err)
	}
	data, err := Build(docs, run, r.now(), r.max())
	if err != nil {
		return false, err
	}
	if err := WriteAtomic(r.Path, data); err != nil {
		return false, err
	}

	r.lastSeen = run.FinishedAt
	r.logf("vouchers: arquivo regravado (last_collected_at %s)", run.FinishedAt)
	return true, nil
}

// Run repete Refresh a cada `every` até o contexto acabar. A primeira rodada é
// imediata. Um erro vai para o log e não para o laço.
func (r *Refresher) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	r.pass(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.pass(ctx)
		}
	}
}

func (r *Refresher) pass(ctx context.Context) {
	if _, err := r.Refresh(ctx); err != nil {
		r.logf("vouchers: não consegui atualizar o arquivo (%v); mantendo o anterior", err)
	}
}
