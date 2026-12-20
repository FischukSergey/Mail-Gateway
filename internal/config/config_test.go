package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mail-gateway/internal/domain"
)

func TestLoadRequiresSecretsAndHidesThem(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module mail-gateway\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Load("probe", "yandex", "", root, func(string) string { return "" })
	if domain.ExitCode(err) != domain.ExitSettings {
		t.Fatalf("missing secrets exit = %d, err=%v", domain.ExitCode(err), err)
	}
	if err != nil && (strings.Contains(err.Error(), "app-secret") || strings.Contains(domain.SafeMessage(err), "MAIL_")) {
		t.Fatalf("error leaked secret: %v", err)
	}
}

func TestLoadRejectsRelativeAndInternalState(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module mail-gateway\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lookup := func(key string) string {
		switch key {
		case "MAIL_LOGIN":
			return "user@example.test"
		case "MAIL_APP_PASSWORD":
			return "app-secret"
		default:
			return ""
		}
	}

	_, err := Load("delta", "yandex", "state.json", root, lookup)
	if domain.ExitCode(err) != domain.ExitSettings {
		t.Fatalf("relative state exit = %d", domain.ExitCode(err))
	}

	inside := filepath.Join(root, "state.json")
	_, err = Load("delta", "mailru", inside, root, lookup)
	if domain.ExitCode(err) != domain.ExitSettings {
		t.Fatalf("internal state exit = %d", domain.ExitCode(err))
	}

	outside := filepath.Join(t.TempDir(), "state.json")
	cfg, err := Load("delta", "mailru", outside, root, lookup)
	if err != nil {
		t.Fatalf("outside state: %v", err)
	}
	if cfg.Profile.Account == "" || cfg.Profile.Login == "" {
		t.Fatal("expected account key and login in memory")
	}
}

func TestLoadRejectsStateOutsideDelta(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	lookup := func(key string) string {
		switch key {
		case "MAIL_LOGIN":
			return "user@example.test"
		case "MAIL_APP_PASSWORD":
			return "app-secret"
		default:
			return ""
		}
	}
	_, err := Load("sample", "yandex", filepath.Join(t.TempDir(), "state.json"), root, lookup)
	if domain.ExitCode(err) != domain.ExitSettings {
		t.Fatalf("sample with state exit = %d", domain.ExitCode(err))
	}
}
