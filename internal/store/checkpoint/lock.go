package checkpoint

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	"mail-gateway/internal/domain"
)

// Acquire удерживает межпроцессную блокировку рядом с файлом состояния.
// Блокировка живёт на отдельном файле, поэтому переживает rename checkpoint.
func Acquire(ctx context.Context, statePath string) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lockPath := statePath + ".lock"
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, domain.E(domain.CodeStateIO, err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, domain.E(domain.CodeStateIO, err)
	}

	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() error {
				unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
				closeErr := file.Close()
				return errors.Join(unlockErr, closeErr)
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = file.Close()
			return nil, domain.E(domain.CodeStateIO, err)
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = file.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}
