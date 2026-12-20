package domain

import "testing"

func TestParseProfileAndMode(t *testing.T) {
	t.Parallel()

	if _, err := ParseProfile("Yandex"); err != nil {
		t.Fatalf("ParseProfile(Yandex): %v", err)
	}
	if _, err := ParseProfile("gmail"); ExitCode(err) != ExitSettings {
		t.Fatalf("unknown profile exit = %d", ExitCode(err))
	}
	if _, err := ParseMode("delta"); err != nil {
		t.Fatalf("ParseMode(delta): %v", err)
	}
	if _, err := ParseMode("idle"); ExitCode(err) != ExitSettings {
		t.Fatalf("unknown mode exit = %d", ExitCode(err))
	}
}

func TestResolveHost(t *testing.T) {
	t.Parallel()

	host, err := ResolveHost(ProfileYandex, "")
	if err != nil || host != "imap.yandex.ru" {
		t.Fatalf("default yandex host = %q, %v", host, err)
	}
	host, err = ResolveHost(ProfileYandex, "imap.ya.ru")
	if err != nil || host != "imap.ya.ru" {
		t.Fatalf("override yandex host = %q, %v", host, err)
	}
	if _, err = ResolveHost(ProfileYandex, "imap.mail.ru"); ExitCode(err) != ExitSettings {
		t.Fatalf("foreign host should be settings error")
	}
	host, err = ResolveHost(ProfileMailru, "")
	if err != nil || host != "imap.mail.ru" {
		t.Fatalf("mailru host = %q, %v", host, err)
	}
}

func TestAccountKeyStableAndOpaque(t *testing.T) {
	t.Parallel()

	first := AccountKey(ProfileYandex, " User@Example.TEST ")
	second := AccountKey(ProfileYandex, "user@example.test")
	if first != second {
		t.Fatalf("account key should ignore case and surrounding space")
	}
	if first == "user@example.test" || first == "" {
		t.Fatalf("account key must be opaque, got %q", first)
	}
	if AccountKey(ProfileMailru, "user@example.test") == first {
		t.Fatal("account key must include profile")
	}
}
