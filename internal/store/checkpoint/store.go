package checkpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"mail-gateway/internal/domain"
)

const maxStateBytes = 4 << 10

// Store читает и атомарно заменяет файл контрольной точки.
type Store struct {
	path string
}

// New сохраняет абсолютный путь состояния. Права файла выставляются при записи.
func New(path string) *Store {
	return &Store{path: path}
}

// Load читает курсор. Отсутствие файла означает первый delta.
func (s *Store) Load(ctx context.Context) (domain.Checkpoint, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.Checkpoint{}, false, err
	}
	f, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.Checkpoint{}, false, nil
		}
		return domain.Checkpoint{}, false, domain.E(domain.CodeStateIO, err)
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil {
		return domain.Checkpoint{}, false, domain.E(domain.CodeStateIO, err)
	}
	if len(raw) > maxStateBytes {
		return domain.Checkpoint{}, false, domain.E(domain.CodeStateIO, fmt.Errorf("state file is too large"))
	}

	var cp domain.Checkpoint
	if err := json.Unmarshal(raw, &cp); err != nil {
		return domain.Checkpoint{}, false, domain.E(domain.CodeStateIO, err)
	}
	if cp.Version != domain.CheckpointVersion || cp.Account == "" || cp.Folder == "" || cp.UIDValidity == 0 {
		return domain.Checkpoint{}, false, domain.E(domain.CodeStateIO, fmt.Errorf("invalid checkpoint"))
	}
	return cp, true, nil
}

// Save атомарно заменяет файл через временный файл в том же каталоге с правами 0600.
func (s *Store) Save(ctx context.Context, cp domain.Checkpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if cp.Version == 0 {
		cp.Version = domain.CheckpointVersion
	}
	raw, err := json.Marshal(cp)
	if err != nil {
		return domain.E(domain.CodeStateIO, err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".mail-gateway-state-*")
	if err != nil {
		return domain.E(domain.CodeStateIO, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return domain.E(domain.CodeStateIO, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return domain.E(domain.CodeStateIO, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return domain.E(domain.CodeStateIO, err)
	}
	if err := tmp.Close(); err != nil {
		return domain.E(domain.CodeStateIO, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return domain.E(domain.CodeStateIO, err)
	}
	cleanup = false
	if err := os.Chmod(s.path, 0o600); err != nil {
		return domain.E(domain.CodeStateIO, err)
	}
	return nil
}
