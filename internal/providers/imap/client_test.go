package imap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"slices"
	"strconv"
	"strings"
	"testing"

	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
	"mail-gateway/internal/providers/imap/imaptest"
)

func TestProbeAndSampleAgainstLocalServer(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 3)
	client := newTestClient(t, srv, imaptest.Password)
	defer func() { _ = client.Close() }()

	result, err := client.Probe(context.Background())
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if result.Folders < 1 || result.UIDValidity == 0 || result.Messages != 3 {
		t.Fatalf("probe = %+v", result)
	}
	if slices.Contains(result.Capabilities, imaptest.Login) {
		t.Fatal("capabilities leaked login")
	}

	uids, err := client.ListRecentUIDs(context.Background(), domain.BatchLimit)
	if err != nil {
		t.Fatalf("ListRecentUIDs: %v", err)
	}
	if len(uids) != 3 {
		t.Fatalf("uids = %v", uids)
	}

	before, err := client.FetchFlags(context.Background(), uids)
	if err != nil {
		t.Fatalf("FetchFlags: %v", err)
	}
	raw, err := client.Fetch(context.Background(), uids[0])
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(raw.Body) == 0 {
		t.Fatal("empty body")
	}
	after, err := client.FetchFlags(context.Background(), uids)
	if err != nil {
		t.Fatalf("FetchFlags after: %v", err)
	}
	for _, uid := range uids {
		if !slices.Equal(before[uid], after[uid]) {
			t.Fatalf("flags changed for uid %d", uid)
		}
	}

	assertReadOnlyJournal(t, srv.Journal.Snapshot())
}

func TestListRecentUIDsLimitsToLastTwenty(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 25)
	client := newTestClient(t, srv, imaptest.Password)
	defer func() { _ = client.Close() }()

	if _, _, err := client.OpenReadOnly(context.Background(), domain.FolderINBOX); err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	uids, err := client.ListRecentUIDs(context.Background(), domain.BatchLimit)
	if err != nil {
		t.Fatalf("ListRecentUIDs: %v", err)
	}
	if len(uids) != 20 || uids[0] != 6 || uids[19] != 25 {
		t.Fatalf("uids = %v", uids)
	}
}

func TestMG003UIDListingBounds(t *testing.T) {
	t.Parallel()

	for _, n := range []int{0, 3, 25} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			t.Parallel()
			srv := startServer(t, n)
			client := newTestClient(t, srv, imaptest.Password)
			defer func() { _ = client.Close() }()
			if _, _, err := client.OpenReadOnly(context.Background(), domain.FolderINBOX); err != nil {
				t.Fatal(err)
			}
			recent, err := client.ListRecentUIDs(context.Background(), domain.BatchLimit)
			if err != nil {
				t.Fatal(err)
			}
			want := n
			if want > domain.BatchLimit {
				want = domain.BatchLimit
			}
			if len(recent) != want {
				t.Fatalf("recent = %v", recent)
			}
			after, err := client.ListUIDs(context.Background(), 0, domain.BatchLimit)
			if err != nil {
				t.Fatal(err)
			}
			if len(after) != want {
				t.Fatalf("after = %v", after)
			}
		})
	}
}

func TestMG003LargeMailboxKeepsTail(t *testing.T) {
	if testing.Short() {
		t.Skip("крупная синтетическая выборка")
	}
	srv := startServer(t, 100000)
	client := newTestClient(t, srv, imaptest.Password)
	defer func() { _ = client.Close() }()
	if _, messages, err := client.OpenReadOnly(context.Background(), domain.FolderINBOX); err != nil {
		t.Fatal(err)
	} else if messages != 100000 {
		t.Fatalf("messages = %d", messages)
	}
	recent, err := client.ListRecentUIDs(context.Background(), domain.BatchLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 20 || recent[0] != 99981 || recent[19] != 100000 {
		t.Fatalf("recent = %v", recent)
	}
	next, err := client.ListUIDs(context.Background(), 99970, domain.BatchLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(next) != 20 || next[0] != 99971 || next[19] != 99990 {
		t.Fatalf("next = %v", next)
	}
}

func TestMG003SparseAndDeletedUIDs(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 8)
	if err := srv.DeleteUIDs([]uint32{2, 3, 5, 7}); err != nil {
		t.Fatal(err)
	}
	client := newTestClient(t, srv, imaptest.Password)
	defer func() { _ = client.Close() }()
	if _, _, err := client.OpenReadOnly(context.Background(), domain.FolderINBOX); err != nil {
		t.Fatal(err)
	}
	recent, err := client.ListRecentUIDs(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(recent, []uint32{4, 6, 8}) {
		t.Fatalf("recent = %v", recent)
	}
	next, err := client.ListUIDs(context.Background(), 4, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(next, []uint32{6, 8}) {
		t.Fatalf("next = %v", next)
	}
}

func TestEmptyMailboxHasNoUIDs(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 0)
	client := newTestClient(t, srv, imaptest.Password)
	defer func() { _ = client.Close() }()

	if _, messages, err := client.OpenReadOnly(context.Background(), domain.FolderINBOX); err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	} else if messages != 0 {
		t.Fatalf("messages = %d", messages)
	}
	uids, err := client.ListRecentUIDs(context.Background(), domain.BatchLimit)
	if err != nil {
		t.Fatalf("ListRecentUIDs: %v", err)
	}
	if len(uids) != 0 {
		t.Fatalf("uids = %v", uids)
	}
}

func TestLoginFailureIsAuth(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 1)
	client := newTestClient(t, srv, "wrong-password")
	defer func() { _ = client.Close() }()

	_, err := client.Probe(context.Background())
	if domain.CodeOf(err) != domain.CodeAuth {
		t.Fatalf("code = %s err=%v", domain.CodeOf(err), err)
	}
}

func TestUntrustedCertificateIsTLS(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 1)
	host, port, err := srv.HostPort()
	if err != nil {
		t.Fatal(err)
	}
	client := NewWithTLS(testConfig(host, port, imaptest.Password), &tls.Config{
		RootCAs:    x509.NewCertPool(),
		ServerName: host,
		MinVersion: tls.VersionTLS12,
	})
	defer func() { _ = client.Close() }()

	_, err = client.Probe(context.Background())
	if domain.CodeOf(err) != domain.CodeTLS {
		t.Fatalf("code = %s err=%v", domain.CodeOf(err), err)
	}
}

func TestCancelledContextStopsProbe(t *testing.T) {
	t.Parallel()

	srv := startServer(t, 1)
	client := newTestClient(t, srv, imaptest.Password)
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.Probe(ctx)
	if domain.CodeOf(err) != domain.CodeCancelled {
		t.Fatalf("code = %s err=%v", domain.CodeOf(err), err)
	}
}

func startServer(t *testing.T, messages int) *imaptest.Server {
	t.Helper()
	srv, err := imaptest.Start(messages)
	if err != nil {
		t.Fatalf("start server: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func newTestClient(t *testing.T, srv *imaptest.Server, password string) *Client {
	t.Helper()
	host, port, err := srv.HostPort()
	if err != nil {
		t.Fatal(err)
	}
	return NewWithTLS(testConfig(host, port, password), srv.TLSConfig)
}

func testConfig(host, port, password string) config.Config {
	return config.Config{
		Mode: domain.ModeProbe,
		Profile: domain.Profile{
			Name:    domain.ProfileYandex,
			Host:    host,
			Port:    port,
			Login:   imaptest.Login,
			Account: domain.AccountKey(domain.ProfileYandex, imaptest.Login),
		},
		Password: password,
	}
}

func assertReadOnlyJournal(t *testing.T, commands []string) {
	t.Helper()
	if !slices.Contains(commands, "EXAMINE") {
		t.Fatalf("journal missing EXAMINE: %v", commands)
	}
	if !slices.Contains(commands, "BODY.PEEK") {
		t.Fatalf("journal missing BODY.PEEK: %v", commands)
	}
	for _, cmd := range commands {
		switch cmd {
		case "SELECT", "STORE", "COPY", "APPEND", "EXPUNGE", "BODY":
			t.Fatalf("write command %s in %v", cmd, commands)
		}
	}
	joined := strings.Join(commands, ",")
	if strings.Contains(joined, imaptest.Password) || strings.Contains(joined, imaptest.Login) {
		t.Fatalf("journal leaked secrets: %s", joined)
	}
}
