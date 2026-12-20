package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
	"mail-gateway/internal/services/sync"
	"mail-gateway/internal/store/checkpoint"
)

// Source — порт ящика, которым пользуется сборка приложения.
type Source interface {
	sync.Source
	Close() error
}

// Factory собирает Source для проверенного запуска. Тесты подменяют его fake.
type Factory func(cfg config.Config) (Source, error)

// App собирает один запуск CLI и закрывает ресурсы на всех ветках.
type App struct {
	stdout io.Writer
	stderr io.Writer
	now    func() time.Time
	build  Factory
}

// New создаёт приложение с явными потоками вывода.
func New(stdout, stderr io.Writer, build Factory) *App {
	return &App{
		stdout: stdout,
		stderr: stderr,
		now:    time.Now,
		build:  build,
	}
}

// Run выполняет один проверенный режим и возвращает классифицированную ошибку.
func (a *App) Run(ctx context.Context, cfg config.Config) error {
	started := a.now()
	stdout := &countWriter{w: a.stdout}
	var extra string
	var err error
	if cfg.Mode == domain.ModeDelta {
		extra, err = a.runDeltaLocked(ctx, cfg, stdout)
	} else {
		extra, err = a.runOnce(ctx, cfg, stdout, sync.DeltaRequest{})
		if shouldRetry(cfg.Mode, stdout.n, err) {
			stdout.n = 0
			retryExtra, retryErr := a.runOnce(ctx, cfg, stdout, sync.DeltaRequest{})
			extra = mergeExtra(extra, retryExtra)
			err = retryErr
		}
	}
	a.writeStage(cfg.Mode, started, extra, err)
	return err
}

func (a *App) runDeltaLocked(ctx context.Context, cfg config.Config, stdout *countWriter) (string, error) {
	release, err := checkpoint.Acquire(ctx, cfg.StatePath)
	if err != nil {
		return "", err
	}
	defer func() { _ = release() }()

	req := sync.DeltaRequest{Limit: domain.BatchLimit}
	result, progress, err := a.runDeltaOnce(ctx, cfg, stdout, req)
	totalRecords := result.Records
	totalMismatch := result.FlagMismatches
	if shouldRetry(domain.ModeDelta, stdout.n, err) {
		remain := max(domain.BatchLimit-len(progress.UIDs), 0)
		retry, _, retryErr := a.runDeltaOnce(ctx, cfg, stdout, sync.DeltaRequest{
			Limit:    remain,
			Progress: progress,
		})
		totalRecords += retry.Records
		totalMismatch = retry.FlagMismatches
		err = retryErr
	}
	extra := fmt.Sprintf("records=%d flag_mismatches=%d", totalRecords, totalMismatch)
	return extra, err
}

func (a *App) runOnce(ctx context.Context, cfg config.Config, stdout io.Writer, req sync.DeltaRequest) (extra string, err error) {
	if a.build == nil {
		return "", domain.E(domain.CodeSettings, fmt.Errorf("source factory is required"))
	}

	src, err := a.build(cfg)
	if err != nil {
		return "", err
	}
	defer func() {
		if closeErr := src.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()

	switch cfg.Mode {
	case domain.ModeProbe:
		return "", a.runProbe(ctx, cfg, src, stdout)
	case domain.ModeSample:
		return a.runSample(ctx, cfg, src, stdout)
	case domain.ModeDelta:
		result, _, err := sync.Delta(ctx, src, checkpoint.New(cfg.StatePath), cfg.Profile.Account, stdout, req)
		return fmt.Sprintf("records=%d flag_mismatches=%d", result.Records, result.FlagMismatches), err
	default:
		return "", domain.E(domain.CodeSettings, fmt.Errorf("unsupported mode"))
	}
}

func (a *App) runProbe(ctx context.Context, cfg config.Config, src Source, stdout io.Writer) error {
	result, err := src.Probe(ctx)
	if err != nil {
		return err
	}
	result.Mode = domain.ModeProbe
	result.Profile = cfg.Profile.Name
	if result.Capabilities == nil {
		result.Capabilities = []string{}
	}
	enc := json.NewEncoder(stdout)
	if err := enc.Encode(result); err != nil {
		return domain.E(domain.CodeStateIO, err)
	}
	return nil
}

func (a *App) runSample(ctx context.Context, cfg config.Config, src Source, stdout io.Writer) (string, error) {
	result, err := sync.Sample(ctx, src, cfg.Profile.Account, stdout)
	extra := fmt.Sprintf("records=%d flag_mismatches=%d", result.Records, result.FlagMismatches)
	return extra, err
}

func (a *App) runDeltaOnce(ctx context.Context, cfg config.Config, stdout io.Writer, req sync.DeltaRequest) (result sync.DeltaResult, progress sync.DeltaProgress, err error) {
	if a.build == nil {
		return result, req.Progress, domain.E(domain.CodeSettings, fmt.Errorf("source factory is required"))
	}
	src, err := a.build(cfg)
	if err != nil {
		return result, req.Progress, err
	}
	defer func() {
		if closeErr := src.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()
	return sync.Delta(ctx, src, checkpoint.New(cfg.StatePath), cfg.Profile.Account, stdout, req)
}

func shouldRetry(mode string, written int, err error) bool {
	if err == nil {
		return false
	}
	switch domain.CodeOf(err) {
	case domain.CodeNetwork, domain.CodeTimeout:
	default:
		return false
	}
	switch mode {
	case domain.ModeDelta:
		// Повтор delta идёт от последнего зафиксированного UID, даже если stdout уже не пуст.
		return true
	case domain.ModeProbe, domain.ModeSample:
		return written == 0
	default:
		return false
	}
}

func mergeExtra(first, second string) string {
	if second != "" {
		return second
	}
	return first
}

func (a *App) writeStage(mode string, started time.Time, extra string, err error) {
	duration := a.now().Sub(started).Milliseconds()
	switch {
	case err != nil && extra != "":
		writef(a.stderr, "stage=%s duration_ms=%d %s %s\n", mode, duration, extra, domain.SafeMessage(err))
	case err != nil:
		writef(a.stderr, "stage=%s duration_ms=%d %s\n", mode, duration, domain.SafeMessage(err))
	case extra != "":
		writef(a.stderr, "stage=%s duration_ms=%d %s\n", mode, duration, extra)
	default:
		writef(a.stderr, "stage=%s duration_ms=%d\n", mode, duration)
	}
}

type countWriter struct {
	w io.Writer
	n int
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += n
	return n, err
}

func writef(w io.Writer, format string, args ...any) {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return
	}
}
