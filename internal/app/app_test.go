package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
)

type fakeSource struct {
	result domain.ProbeResult
	err    error
	closed bool
}

func (f *fakeSource) Probe(context.Context) (domain.ProbeResult, error) {
	return f.result, f.err
}

func (f *fakeSource) OpenReadOnly(context.Context, string) (uint32, uint32, error) {
	return 0, 0, domain.E(domain.CodeNetwork, errors.New("unused"))
}

func (f *fakeSource) ListRecentUIDs(context.Context, int) ([]uint32, error) {
	return nil, domain.E(domain.CodeNetwork, errors.New("unused"))
}

func (f *fakeSource) ListUIDs(context.Context, uint32, int) ([]uint32, error) {
	return nil, domain.E(domain.CodeNetwork, errors.New("unused"))
}

func (f *fakeSource) Fetch(context.Context, uint32) (domain.RawMessage, error) {
	return domain.RawMessage{}, domain.E(domain.CodeNetwork, errors.New("unused"))
}

func (f *fakeSource) FetchFlags(context.Context, []uint32) (map[uint32][]string, error) {
	return nil, domain.E(domain.CodeNetwork, errors.New("unused"))
}

func (f *fakeSource) Close() error {
	f.closed = true
	return nil
}

func TestProbeWritesAnonymizedJSON(t *testing.T) {
	t.Parallel()

	src := &fakeSource{result: domain.ProbeResult{
		Folders:      3,
		Capabilities: []string{"IMAP4rev1", "IDLE"},
		UIDValidity:  7,
		Messages:     25,
	}}
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		return src, nil
	})
	cfg := config.Config{
		Mode: domain.ModeProbe,
		Profile: domain.Profile{
			Name:    domain.ProfileYandex,
			Login:   "user@example.test",
			Account: "abc",
		},
		Password: "app-secret",
	}
	if err := application.Run(context.Background(), cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !src.closed {
		t.Fatal("source must be closed")
	}
	if strings.Contains(stdout.String(), "user@example.test") || strings.Contains(stderr.String(), "app-secret") {
		t.Fatalf("output leaked secrets: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}

	var got domain.ProbeResult
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("probe json: %v", err)
	}
	if got.Mode != domain.ModeProbe || got.Profile != domain.ProfileYandex || got.Folders != 3 {
		t.Fatalf("unexpected probe payload: %+v", got)
	}
}

func TestProbeClassifiesSourceError(t *testing.T) {
	t.Parallel()

	src := &fakeSource{err: domain.E(domain.CodeAuth, errors.New("LOGIN user@example.test failed"))}
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		return src, nil
	})
	err := application.Run(context.Background(), config.Config{Mode: domain.ModeProbe})
	if domain.ExitCode(err) != domain.ExitNetwork {
		t.Fatalf("exit = %d", domain.ExitCode(err))
	}
	if strings.Contains(stderr.String(), "user@example.test") {
		t.Fatalf("stderr leaked login: %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), "error=auth") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}
