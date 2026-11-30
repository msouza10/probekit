package voucher_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"api-service-golang/voucher"
)

// Contrato da rotina de atualização (ADR-0017, decisão c).
//
// Refresher.Refresh faz UMA rodada: lê o `last_run`, e só se o `finished_at`
// mudou (e o `status` não é `failed`) pede os itens à fonte, monta o documento e
// grava o arquivo. Se qualquer passo falha, o arquivo anterior PERMANECE e a
// rodada seguinte tenta de novo. Refresher.Run repete a rodada a cada `every`
// até o contexto acabar.
//
// A fonte é falsa: os testes não tocam o Cosmos.

type fakeSource struct {
	mu         sync.Mutex
	run        voucher.Run
	runErr     error
	docs       []voucher.Doc
	itemsErr   error
	runCalls   int
	itemsCalls int
	lastLimit  int
}

func (f *fakeSource) LastRun(context.Context) (voucher.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runCalls++
	return f.run, f.runErr
}

func (f *fakeSource) Items(_ context.Context, limit int) ([]voucher.Doc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.itemsCalls++
	f.lastLimit = limit
	return f.docs, f.itemsErr
}

func (f *fakeSource) set(mutate func(f *fakeSource)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	mutate(f)
}

func (f *fakeSource) calls() (runs, items int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runCalls, f.itemsCalls
}

func newSource(t *testing.T, finishedAt string) *fakeSource {
	t.Helper()
	return &fakeSource{
		run:  voucher.Run{FinishedAt: finishedAt, Status: "ok"},
		docs: []voucher.Doc{toDoc(t, baseDoc())},
	}
}

func newRefresher(t *testing.T, src voucher.Source, path string) *voucher.Refresher {
	t.Helper()
	return &voucher.Refresher{
		Source: src,
		Path:   path,
		Max:    500,
		Now:    func() time.Time { return now },
		Logf:   t.Logf,
	}
}

func tmpPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "vouchers.json")
}

func mustCollectedAt(t *testing.T, path string) string {
	t.Helper()
	got, err := voucher.CollectedAt(path)
	if err != nil {
		t.Fatalf("CollectedAt: %v", err)
	}
	return got
}

func TestRefreshFirstPassWritesTheFile(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	path := tmpPath(t)
	r := newRefresher(t, src, path)

	wrote, err := r.Refresh(context.Background())

	if err != nil || !wrote {
		t.Fatalf("Refresh = %v, %v, want true, nil", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T14:00:12Z" {
		t.Errorf("last_collected_at do arquivo = %q", got)
	}
	raw, _ := os.ReadFile(path)
	if !jsonHasOneItem(t, raw) {
		t.Errorf("o arquivo deveria ter 1 item: %s", raw)
	}
}

func TestRefreshAsksTheSourceForTwiceTheCapAsCandidates(t *testing.T) {
	// A fonte devolve candidatos; a admissão descarta parte deles, e o teto vale depois.
	src := newSource(t, "2026-11-30T14:00:12Z")
	r := newRefresher(t, src, tmpPath(t))
	r.Max = 10

	if _, err := r.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	if src.lastLimit != 20 {
		t.Errorf("limite pedido à fonte = %d, want 20 (2 x Max)", src.lastLimit)
	}
}

func TestRefreshUnchangedFinishedAtDoesNothing(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	r := newRefresher(t, src, tmpPath(t))
	_, _ = r.Refresh(context.Background())

	wrote, err := r.Refresh(context.Background())

	if err != nil || wrote {
		t.Errorf("segunda rodada = %v, %v, want false, nil", wrote, err)
	}
	if runs, items := src.calls(); runs != 2 || items != 1 {
		t.Errorf("chamadas = %d last_run e %d consulta(s) de itens, want 2 e 1 (só o last_run se repete)", runs, items)
	}
}

func TestRefreshChangedFinishedAtRewrites(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	path := tmpPath(t)
	r := newRefresher(t, src, path)
	_, _ = r.Refresh(context.Background())
	src.set(func(f *fakeSource) { f.run.FinishedAt = "2026-11-30T15:00:09Z" })

	wrote, err := r.Refresh(context.Background())

	if err != nil || !wrote {
		t.Fatalf("Refresh = %v, %v, want true, nil", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T15:00:09Z" {
		t.Errorf("last_collected_at = %q, want o novo", got)
	}
}

func TestRefreshKeepsTheFileWhenTheLastRunFailed(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	path := tmpPath(t)
	r := newRefresher(t, src, path)
	_, _ = r.Refresh(context.Background())
	src.set(func(f *fakeSource) {
		f.run = voucher.Run{FinishedAt: "2026-11-30T15:00:09Z", Status: "failed"}
	})

	wrote, err := r.Refresh(context.Background())

	if err != nil || wrote {
		t.Errorf("Refresh = %v, %v, want false, nil (uma coleta que falhou não vira 'última coleta')", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T14:00:12Z" {
		t.Errorf("o arquivo mudou para %q", got)
	}
	if _, items := src.calls(); items != 1 {
		t.Errorf("consultas de itens = %d, want 1 (o last_run com falha nem pede os itens)", items)
	}

	// Quando uma coleta boa chega, volta a regravar.
	src.set(func(f *fakeSource) {
		f.run = voucher.Run{FinishedAt: "2026-11-30T16:00:03Z", Status: "ok"}
	})
	if wrote, err := r.Refresh(context.Background()); err != nil || !wrote {
		t.Errorf("depois de uma coleta boa: %v, %v, want true, nil", wrote, err)
	}
}

func TestRefreshPartialRunStillRewrites(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	src.run.Status = "partial"
	r := newRefresher(t, src, tmpPath(t))

	if wrote, err := r.Refresh(context.Background()); err != nil || !wrote {
		t.Errorf("Refresh = %v, %v, want true, nil (partial vale; só failed não)", wrote, err)
	}
}

func TestRefreshLastRunErrorKeepsTheFileAndRetries(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	path := tmpPath(t)
	r := newRefresher(t, src, path)
	_, _ = r.Refresh(context.Background())
	boom := errors.New("cosmos fora do ar")
	src.set(func(f *fakeSource) { f.runErr = boom; f.run.FinishedAt = "2026-11-30T15:00:09Z" })

	wrote, err := r.Refresh(context.Background())

	if wrote || !errors.Is(err, boom) {
		t.Errorf("Refresh = %v, %v, want false e o erro da fonte", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T14:00:12Z" {
		t.Errorf("o arquivo mudou para %q", got)
	}

	src.set(func(f *fakeSource) { f.runErr = nil })
	if wrote, err := r.Refresh(context.Background()); err != nil || !wrote {
		t.Errorf("depois de a fonte voltar: %v, %v, want true, nil", wrote, err)
	}
}

func TestRefreshItemsErrorKeepsTheFileAndRetriesOnTheNextPass(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	path := tmpPath(t)
	r := newRefresher(t, src, path)
	_, _ = r.Refresh(context.Background())
	boom := errors.New("429 do cosmos")
	src.set(func(f *fakeSource) { f.itemsErr = boom; f.run.FinishedAt = "2026-11-30T15:00:09Z" })

	if wrote, err := r.Refresh(context.Background()); wrote || !errors.Is(err, boom) {
		t.Errorf("Refresh = %v, %v, want false e o erro da fonte", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T14:00:12Z" {
		t.Errorf("o arquivo mudou para %q", got)
	}

	// O erro não pode ter "consumido" o finished_at novo: a próxima rodada tenta de novo.
	src.set(func(f *fakeSource) { f.itemsErr = nil })
	if wrote, err := r.Refresh(context.Background()); err != nil || !wrote {
		t.Errorf("rodada seguinte: %v, %v, want true, nil", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T15:00:09Z" {
		t.Errorf("last_collected_at = %q", got)
	}
}

func TestRefreshInvalidFinishedAtWritesNothing(t *testing.T) {
	src := newSource(t, "")
	path := tmpPath(t)
	r := newRefresher(t, src, path)

	wrote, err := r.Refresh(context.Background())

	if wrote || err == nil {
		t.Errorf("Refresh = %v, %v, want false e um erro", wrote, err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("não deveria existir arquivo: %v", statErr)
	}
}

func TestRefreshReadsTheExistingFileOnStartAndDoesNotRewriteForNothing(t *testing.T) {
	path := tmpPath(t)
	if err := voucher.WriteAtomic(path, []byte(`{"last_collected_at":"2026-11-30T14:00:12Z","generated_at":"x","items":[]}`)); err != nil {
		t.Fatal(err)
	}
	src := newSource(t, "2026-11-30T14:00:12Z") // o mesmo finished_at do arquivo
	r := newRefresher(t, src, path)

	wrote, err := r.Refresh(context.Background())

	if err != nil || wrote {
		t.Errorf("Refresh = %v, %v, want false, nil (o arquivo já está em dia)", wrote, err)
	}
	if _, items := src.calls(); items != 0 {
		t.Errorf("consultas de itens = %d, want 0", items)
	}
}

func TestRefreshExistingFileWithAnOlderCollectionIsRewritten(t *testing.T) {
	path := tmpPath(t)
	_ = voucher.WriteAtomic(path, []byte(`{"last_collected_at":"2026-11-29T14:00:12Z","generated_at":"x","items":[]}`))
	src := newSource(t, "2026-11-30T14:00:12Z")
	r := newRefresher(t, src, path)

	if wrote, err := r.Refresh(context.Background()); err != nil || !wrote {
		t.Fatalf("Refresh = %v, %v, want true, nil", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T14:00:12Z" {
		t.Errorf("last_collected_at = %q", got)
	}
}

func TestRefreshBrokenExistingFileDoesNotBlockTheFirstWrite(t *testing.T) {
	path := tmpPath(t)
	_ = os.WriteFile(path, []byte("{isso não é json"), 0o644)
	src := newSource(t, "2026-11-30T14:00:12Z")
	r := newRefresher(t, src, path)

	if wrote, err := r.Refresh(context.Background()); err != nil || !wrote {
		t.Errorf("Refresh = %v, %v, want true, nil", wrote, err)
	}
	if got := mustCollectedAt(t, path); got != "2026-11-30T14:00:12Z" {
		t.Errorf("last_collected_at = %q", got)
	}
}

// --- Run: o laço --------------------------------------------------------------------

func TestRunDoesTheFirstPassImmediatelyAndStopsWithTheContext(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	path := tmpPath(t)
	r := newRefresher(t, src, path)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx, time.Hour); close(done) }()

	waitFor(t, "o arquivo da primeira rodada", func() bool {
		_, err := voucher.CollectedAt(path)
		return err == nil
	})
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run não parou quando o contexto acabou (vazou goroutine)")
	}
}

func TestRunRepeatsEveryInterval(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	r := newRefresher(t, src, tmpPath(t))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx, 5*time.Millisecond); close(done) }()

	waitFor(t, "pelo menos 4 leituras do last_run", func() bool {
		runs, _ := src.calls()
		return runs >= 4
	})
	cancel()
	<-done

	if _, items := src.calls(); items != 1 {
		t.Errorf("consultas de itens = %d, want 1 (o finished_at não mudou)", items)
	}
}

func TestRunSurvivesAnErrorAndTriesAgain(t *testing.T) {
	src := newSource(t, "2026-11-30T14:00:12Z")
	src.runErr = errors.New("cosmos fora do ar")
	path := tmpPath(t)
	r := newRefresher(t, src, path)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx, 5*time.Millisecond); close(done) }()

	waitFor(t, "uma rodada com erro", func() bool { runs, _ := src.calls(); return runs >= 2 })
	if _, err := voucher.CollectedAt(path); err == nil {
		t.Fatal("não deveria haver arquivo enquanto a fonte falha")
	}
	src.set(func(f *fakeSource) { f.runErr = nil })
	waitFor(t, "o arquivo depois de a fonte voltar", func() bool {
		_, err := voucher.CollectedAt(path)
		return err == nil
	})
	cancel()
	<-done
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("esperando %s", what)
}

func jsonHasOneItem(t *testing.T, raw []byte) bool {
	t.Helper()
	var d struct {
		Items []any `json:"items"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatalf("o arquivo não é JSON: %v", err)
	}
	return len(d.Items) == 1
}
