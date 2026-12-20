package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"mail-gateway/internal/app"
	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
)

func TestCLISettingsErrorsHideSecrets(t *testing.T) {
	t.Parallel()

	lookup := func(key string) string {
		switch key {
		case "MAIL_LOGIN":
			return "user@example.test"
		case "MAIL_APP_PASSWORD":
			return "super-secret-password"
		default:
			return ""
		}
	}

	cases := [][]string{
		{"--mode", "probe"},
		{"--mode", "idle", "--profile", "yandex"},
		{"--mode", "delta", "--profile", "yandex"},
		{"--mode", "sample", "--profile", "yandex", "--state", "/tmp/state.json"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := runWith(args, &stdout, &stderr, lookup, func(config.Config) (app.Source, error) {
			t.Fatal("factory must not run for settings errors")
			return nil, nil
		})
		if code != domain.ExitSettings {
			t.Fatalf("args %v: exit %d, stderr=%q", args, code, stderr.String())
		}
		out := stdout.String() + stderr.String()
		if strings.Contains(out, "super-secret-password") || strings.Contains(out, "user@example.test") {
			t.Fatalf("args %v leaked secrets: %q", args, out)
		}
	}
}

func TestCLIProbeUsesFactory(t *testing.T) {
	t.Parallel()

	lookup := func(key string) string {
		switch key {
		case "MAIL_LOGIN":
			return "user@example.test"
		case "MAIL_APP_PASSWORD":
			return "super-secret-password"
		default:
			return ""
		}
	}
	var stdout, stderr bytes.Buffer
	code := runWith([]string{"--mode", "probe", "--profile", "mailru"}, &stdout, &stderr, lookup, func(cfg config.Config) (app.Source, error) {
		if cfg.Profile.Host != "imap.mail.ru" {
			t.Fatalf("host = %s", cfg.Profile.Host)
		}
		return probeOK{}, nil
	})
	if code != domain.ExitOK {
		t.Fatalf("exit %d stderr=%q", code, stderr.String())
	}
	if strings.Contains(stdout.String()+stderr.String(), "super-secret-password") {
		t.Fatal("probe output leaked password")
	}
	if !strings.Contains(stdout.String(), `"mode":"probe"`) {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

type probeOK struct{}

func (probeOK) Probe(context.Context) (domain.ProbeResult, error) {
	return domain.ProbeResult{Folders: 1, Capabilities: []string{"IMAP4rev1"}}, nil
}

func (probeOK) OpenReadOnly(context.Context, string) (uint32, uint32, error) {
	return 1, 0, nil
}

func (probeOK) ListRecentUIDs(context.Context, int) ([]uint32, error) { return nil, nil }

func (probeOK) ListUIDs(context.Context, uint32, int) ([]uint32, error) { return nil, nil }

func (probeOK) Fetch(context.Context, uint32) (domain.RawMessage, error) {
	return domain.RawMessage{}, nil
}

func (probeOK) FetchFlags(context.Context, []uint32) (map[uint32][]string, error) {
	return map[uint32][]string{}, nil
}

func (probeOK) Close() error { return nil }
