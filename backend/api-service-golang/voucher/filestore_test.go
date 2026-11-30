package voucher_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"api-service-golang/voucher"
)

// Contrato da gravação do arquivo (ADR-0017, decisão b).
//
// WriteAtomic escreve num arquivo temporário na MESMA pasta e troca o nome
// (rename), então quem lê vê o arquivo antigo inteiro ou o novo inteiro, nunca um
// pedaço. CollectedAt lê só o `last_collected_at` do arquivo que já existe.

func TestWriteAtomicCreatesTheFolderAndTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "estado", "fundo", "vouchers.json")

	if err := voucher.WriteAtomic(path, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil || string(got) != `{"a":1}` {
		t.Errorf("conteúdo = %q, %v", got, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o644 {
		t.Errorf("permissão = %v, want 0644 (o serviço precisa ler o que grava)", info.Mode().Perm())
	}
}

func TestWriteAtomicReplacesTheOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vouchers.json")
	_ = voucher.WriteAtomic(path, []byte("antigo"))

	if err := voucher.WriteAtomic(path, []byte("novo")); err != nil {
		t.Fatal(err)
	}

	if got, _ := os.ReadFile(path); string(got) != "novo" {
		t.Errorf("conteúdo = %q, want novo", got)
	}
}

func TestWriteAtomicLeavesNoTemporaryFileBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vouchers.json")
	for i := 0; i < 5; i++ {
		if err := voucher.WriteAtomic(path, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}

	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "vouchers.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("a pasta tem %v, want só vouchers.json", names)
	}
}

func TestWriteAtomicFailureKeepsTheOldFileAndLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vouchers.json")
	_ = voucher.WriteAtomic(path, []byte("antigo"))

	// Um diretório no lugar do arquivo faz o rename falhar.
	bloqueado := filepath.Join(dir, "bloqueado")
	_ = os.Mkdir(bloqueado, 0o755)
	_ = os.WriteFile(filepath.Join(bloqueado, "dentro"), []byte("x"), 0o644)

	if err := voucher.WriteAtomic(bloqueado, []byte("novo")); err == nil {
		t.Fatal("WriteAtomic por cima de um diretório com conteúdo deveria falhar")
	}

	if got, _ := os.ReadFile(path); string(got) != "antigo" {
		t.Errorf("o arquivo antigo mudou: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("sobrou o temporário %q", e.Name())
		}
	}
}

// O ponto da gravação atômica: leitores simultâneos nunca veem o arquivo pela metade.
func TestWriteAtomicConcurrentReadersNeverSeeAPartialFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vouchers.json")
	payload := func(v int) []byte {
		lines := make([]string, 2000)
		for i := range lines {
			lines[i] = strings.Repeat("x", 40)
		}
		raw, _ := json.Marshal(map[string]any{"versao": v, "linhas": lines})
		return raw
	}
	if err := voucher.WriteAtomic(path, payload(0)); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var reads, broken atomic.Int64
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				raw, err := os.ReadFile(path)
				reads.Add(1)
				var v map[string]any
				if err != nil || json.Unmarshal(raw, &v) != nil {
					broken.Add(1)
				}
			}
		}()
	}
	for v := 1; v <= 300; v++ {
		if err := voucher.WriteAtomic(path, payload(v)); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()

	if broken.Load() != 0 {
		t.Errorf("%d de %d leituras vieram quebradas; a gravação não é atômica", broken.Load(), reads.Load())
	}
}

func TestCollectedAtReadsTheValueFromTheExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vouchers.json")
	_ = voucher.WriteAtomic(path, []byte(`{"last_collected_at":"2026-11-30T14:00:12Z","generated_at":"x","items":[]}`))

	got, err := voucher.CollectedAt(path)

	if err != nil || got != "2026-11-30T14:00:12Z" {
		t.Errorf("CollectedAt = %q, %v", got, err)
	}
}

func TestCollectedAtErrors(t *testing.T) {
	dir := t.TempDir()

	if _, err := voucher.CollectedAt(filepath.Join(dir, "nao-existe.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("arquivo ausente: err = %v, want os.ErrNotExist (o chamador distingue 'ainda não existe')", err)
	}

	quebrado := filepath.Join(dir, "quebrado.json")
	_ = os.WriteFile(quebrado, []byte("{isso não é json"), 0o644)
	if _, err := voucher.CollectedAt(quebrado); err == nil {
		t.Error("JSON quebrado deveria dar erro")
	}

	semCampo := filepath.Join(dir, "sem-campo.json")
	_ = os.WriteFile(semCampo, []byte(`{"items":[]}`), 0o644)
	if got, err := voucher.CollectedAt(semCampo); err == nil || got != "" {
		t.Errorf("sem last_collected_at: %q, %v, want erro", got, err)
	}
}
