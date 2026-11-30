package voucher

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// WriteAtomic grava `data` em `path` de modo que quem lê veja sempre o arquivo
// antigo inteiro ou o novo inteiro, nunca um pedaço: escreve num arquivo
// temporário na MESMA pasta (o rename só é atômico dentro do mesmo sistema de
// arquivos) e troca o nome. Cria a pasta se ela não existir. Se algo falha, o
// arquivo antigo fica como estava e o temporário é apagado.
func WriteAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("criando a pasta %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".vouchers-*.tmp")
	if err != nil {
		return fmt.Errorf("criando o arquivo temporário: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("gravando o temporário: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sincronizando o temporário: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("fechando o temporário: %w", err)
	}
	// O CreateTemp cria com 0600; o serviço que lê o arquivo é o mesmo que o grava,
	// mas 0644 é o normal para um arquivo de dados públicos.
	if err = os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("ajustando a permissão: %w", err)
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("trocando o arquivo: %w", err)
	}
	return nil
}

// CollectedAt lê só o `last_collected_at` do arquivo que já existe. Um arquivo
// ausente devolve um erro que satisfaz errors.Is(err, os.ErrNotExist), para o
// chamador distinguir "ainda não existe" de "está quebrado".
func CollectedAt(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var head struct {
		LastCollectedAt string `json:"last_collected_at"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return "", fmt.Errorf("lendo %s: %w", path, err)
	}
	if head.LastCollectedAt == "" {
		return "", errors.New("o arquivo não tem last_collected_at")
	}
	return head.LastCollectedAt, nil
}
