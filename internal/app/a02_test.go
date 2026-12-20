package app

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
	imapadapter "mail-gateway/internal/providers/imap"
	"mail-gateway/internal/providers/imap/imaptest"
)

func TestA02SampleCountsAndReadOnlyCommands(t *testing.T) {
	t.Parallel()

	cases := []struct {
		messages int
		want     int
	}{
		{messages: 0, want: 0},
		{messages: 3, want: 3},
		{messages: 25, want: 20},
	}
	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.messages), func(t *testing.T) {
			t.Parallel()
			srv, err := imaptest.Start(tc.messages)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = srv.Close() })

			host, port, err := srv.HostPort()
			if err != nil {
				t.Fatal(err)
			}
			cfg := config.Config{
				Mode: domain.ModeSample,
				Profile: domain.Profile{
					Name:    domain.ProfileYandex,
					Host:    host,
					Port:    port,
					Login:   imaptest.Login,
					Account: domain.AccountKey(domain.ProfileYandex, imaptest.Login),
				},
				Password: imaptest.Password,
			}

			var stdout, stderr bytes.Buffer
			application := New(&stdout, &stderr, func(config.Config) (Source, error) {
				return imapadapter.NewWithTLS(cfg, srv.TLSConfig), nil
			})
			if err := application.Run(context.Background(), cfg); err != nil {
				t.Fatalf("Run: %v stderr=%q stdout=%q", err, stderr.String(), stdout.String())
			}

			lines := splitJSONL(stdout.String())
			if len(lines) != tc.want {
				t.Fatalf("records = %d, want %d stdout=%q", len(lines), tc.want, stdout.String())
			}
			if tc.want == 20 {
				var first, last domain.Record
				if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(lines[19]), &last); err != nil {
					t.Fatal(err)
				}
				if first.UID != 6 || last.UID != 25 {
					t.Fatalf("uid window = %d..%d", first.UID, last.UID)
				}
			}
			out := stdout.String() + stderr.String()
			for _, leak := range []string{imaptest.Login, imaptest.Password, "Synthetic", "alice@example.test", "Body "} {
				if strings.Contains(out, leak) {
					t.Fatalf("output leaked %q: %s", leak, out)
				}
			}

			commands := srv.Journal.Snapshot()
			if tc.want > 0 {
				if !slices.Contains(commands, "EXAMINE") || !slices.Contains(commands, "BODY.PEEK") {
					t.Fatalf("journal = %v", commands)
				}
			} else if !slices.Contains(commands, "EXAMINE") {
				t.Fatalf("journal = %v", commands)
			}
			for _, cmd := range commands {
				switch cmd {
				case "SELECT", "STORE", "COPY", "APPEND", "EXPUNGE", "BODY":
					t.Fatalf("write command %s in %v", cmd, commands)
				}
			}
		})
	}
}

func splitJSONL(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}
