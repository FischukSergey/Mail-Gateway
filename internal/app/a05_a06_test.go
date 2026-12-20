package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
	imapadapter "mail-gateway/internal/providers/imap"
	"mail-gateway/internal/providers/imap/imaptest"
	"mail-gateway/internal/store/checkpoint"
)

func TestA05DeltaCursorGapsEpochAndAccount(t *testing.T) {
	t.Parallel()

	srv, err := imaptest.Start(5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	if err := srv.DeleteUIDs([]uint32{2, 4}); err != nil {
		t.Fatalf("DeleteUIDs: %v", err)
	}
	srv.Journal.Reset()

	statePath := filepath.Join(t.TempDir(), "cursor.state")
	cfg := deltaConfig(t, srv, statePath, domain.AccountKey(domain.ProfileYandex, imaptest.Login))

	stdout, stderr, err := runDelta(t, srv, cfg)
	if err != nil {
		t.Fatalf("first delta: %v stderr=%q", err, stderr)
	}
	uids := recordUIDs(t, stdout)
	if !slices.Equal(uids, []uint32{1, 3, 5}) {
		t.Fatalf("gap uids = %v", uids)
	}

	stdout, stderr, err = runDelta(t, srv, cfg)
	if err != nil {
		t.Fatalf("repeat delta: %v stderr=%q", err, stderr)
	}
	if len(recordUIDs(t, stdout)) != 0 {
		t.Fatalf("repeat produced records: %q", stdout)
	}

	if err := srv.AppendMessages(21); err != nil {
		t.Fatal(err)
	}
	stdout, _, err = runDelta(t, srv, cfg)
	if err != nil {
		t.Fatalf("delta 20: %v", err)
	}
	firstBatch := recordUIDs(t, stdout)
	if len(firstBatch) != 20 {
		t.Fatalf("first batch = %v", firstBatch)
	}
	stdout, _, err = runDelta(t, srv, cfg)
	if err != nil {
		t.Fatalf("delta 1: %v", err)
	}
	secondBatch := recordUIDs(t, stdout)
	if len(secondBatch) != 1 {
		t.Fatalf("second batch = %v", secondBatch)
	}

	saved, found, err := checkpoint.New(statePath).Load(context.Background())
	if err != nil || !found {
		t.Fatalf("load state: found=%v err=%v", found, err)
	}
	oldValidity := saved.UIDValidity
	oldUID := saved.LastUID

	if err := srv.RecreateInbox(2); err != nil {
		t.Fatal(err)
	}
	_, _, err = runDelta(t, srv, cfg)
	if domain.CodeOf(err) != domain.CodeEpochChanged {
		t.Fatalf("epoch code = %s err=%v", domain.CodeOf(err), err)
	}
	saved, found, err = checkpoint.New(statePath).Load(context.Background())
	if err != nil || !found || saved.UIDValidity != oldValidity || saved.LastUID != oldUID {
		t.Fatalf("old state changed: %+v found=%v err=%v", saved, found, err)
	}

	foreign := cfg
	foreign.Profile.Account = domain.AccountKey(domain.ProfileMailru, imaptest.Login)
	_, _, err = runDelta(t, srv, foreign)
	if domain.CodeOf(err) != domain.CodeSettings {
		t.Fatalf("foreign account code = %s err=%v", domain.CodeOf(err), err)
	}

	commands := srv.Journal.Snapshot()
	if !slices.Contains(commands, "EXAMINE") {
		t.Fatalf("journal = %v", commands)
	}
	for _, cmd := range commands {
		switch cmd {
		case "SELECT", "STORE", "COPY", "APPEND", "EXPUNGE", "BODY":
			t.Fatalf("write command %s in %v", cmd, commands)
		}
	}
}

func TestA05DeltaStopsWithoutSkippingFailedUID(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "cursor.state")
	src := &deltaMailbox{
		validity: 7,
		uids:     []uint32{1, 2, 3},
		bodies: map[uint32][]byte{
			1: syntheticBody(1),
			2: syntheticBody(2),
			3: syntheticBody(3),
		},
		failUID: 2,
	}
	cfg := config.Config{
		Mode:      domain.ModeDelta,
		StatePath: statePath,
		Profile:   domain.Profile{Account: "acct"},
	}
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		return src, nil
	})
	err := application.Run(context.Background(), cfg)
	if domain.CodeOf(err) != domain.CodeMalformed {
		t.Fatalf("code = %s err=%v stderr=%q", domain.CodeOf(err), err, stderr.String())
	}
	if got := recordUIDs(t, stdout.String()); !slices.Equal(got, []uint32{1}) {
		t.Fatalf("emitted = %v", got)
	}
	saved, found, loadErr := checkpoint.New(statePath).Load(context.Background())
	if loadErr != nil || !found || saved.LastUID != 1 {
		t.Fatalf("cursor = %+v found=%v err=%v", saved, found, loadErr)
	}
	if !src.closed {
		t.Fatal("source must be closed")
	}
}

func TestMG001DeltaRetryKeepsSharedLimit(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "cursor.state")
	if err := checkpoint.New(statePath).Save(context.Background(), domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "acct",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     100,
	}); err != nil {
		t.Fatal(err)
	}

	uids := make([]uint32, 0, 150)
	bodies := make(map[uint32][]byte, 150)
	for uid := uint32(1); uid <= 150; uid++ {
		uids = append(uids, uid)
		bodies[uid] = syntheticBody(int(uid))
	}
	src := &deltaMailbox{
		validity:  7,
		uids:      uids,
		bodies:    bodies,
		failOnce:  120,
		failError: domain.E(domain.CodeNetwork, os.ErrClosed),
	}
	cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		src.closed = false
		return src, nil
	})
	if err := application.Run(context.Background(), cfg); err != nil {
		t.Fatalf("first run: %v stderr=%q stdout=%q", err, stderr.String(), stdout.String())
	}
	got := recordUIDs(t, stdout.String())
	if len(got) != 20 {
		t.Fatalf("first run records = %d uids=%v stderr=%q", len(got), got, stderr.String())
	}
	if !strings.Contains(stderr.String(), "records=20") {
		t.Fatalf("stderr stats = %q", stderr.String())
	}

	wantLens := []int{20, 10, 0}
	for _, want := range wantLens {
		stdout.Reset()
		stderr.Reset()
		if err := application.Run(context.Background(), cfg); err != nil {
			t.Fatalf("next run: %v stderr=%q", err, stderr.String())
		}
		if got := recordUIDs(t, stdout.String()); len(got) != want {
			t.Fatalf("next run records = %d want %d", len(got), want)
		}
	}
}

func TestMG001DeltaRetryStopsAfterSecondFailure(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "cursor.state")
	if err := checkpoint.New(statePath).Save(context.Background(), domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "acct",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     100,
	}); err != nil {
		t.Fatal(err)
	}
	uids := make([]uint32, 0, 150)
	bodies := make(map[uint32][]byte, 150)
	for uid := uint32(1); uid <= 150; uid++ {
		uids = append(uids, uid)
		bodies[uid] = syntheticBody(int(uid))
	}
	src := &deltaMailbox{
		validity:   7,
		uids:       uids,
		bodies:     bodies,
		failAlways: 120,
		failError:  domain.E(domain.CodeNetwork, os.ErrClosed),
	}
	cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
	var stdout, stderr bytes.Buffer
	closes := 0
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		src.closed = false
		return &closeCounter{deltaMailbox: src, closes: &closes}, nil
	})
	err := application.Run(context.Background(), cfg)
	if domain.CodeOf(err) != domain.CodeNetwork {
		t.Fatalf("code = %s err=%v stderr=%q", domain.CodeOf(err), err, stderr.String())
	}
	got := recordUIDs(t, stdout.String())
	if len(got) != 19 {
		t.Fatalf("records = %d uids=%v", len(got), got)
	}
	if !strings.Contains(stderr.String(), "records=19") {
		t.Fatalf("stderr stats = %q", stderr.String())
	}
	if closes != 2 {
		t.Fatalf("closes = %d", closes)
	}
}

func TestMG005DeltaRechecksFlagsAfterRetry(t *testing.T) {
	t.Parallel()

	statePath := filepath.Join(t.TempDir(), "cursor.state")
	if err := checkpoint.New(statePath).Save(context.Background(), domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "acct",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     100,
	}); err != nil {
		t.Fatal(err)
	}
	uids := make([]uint32, 0, 120)
	bodies := make(map[uint32][]byte, 120)
	for uid := uint32(1); uid <= 120; uid++ {
		uids = append(uids, uid)
		bodies[uid] = syntheticBody(int(uid))
	}
	src := &deltaMailbox{
		validity:       7,
		uids:           uids,
		bodies:         bodies,
		failFlagsAfter: 1,
		failError:      domain.E(domain.CodeNetwork, os.ErrClosed),
	}
	cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		src.closed = false
		return src, nil
	})
	if err := application.Run(context.Background(), cfg); err != nil {
		t.Fatalf("Run: %v stderr=%q stdout=%q", err, stderr.String(), stdout.String())
	}
	got := recordUIDs(t, stdout.String())
	if len(got) != 20 {
		t.Fatalf("records = %d uids=%v", len(got), got)
	}
	if !strings.Contains(stderr.String(), "records=20") {
		t.Fatalf("stderr stats = %q", stderr.String())
	}
}

func TestMG005DeltaFlagRecheckFailures(t *testing.T) {
	t.Parallel()

	t.Run("second disconnect", func(t *testing.T) {
		t.Parallel()
		statePath, cfg, src := preparedDeltaMailbox(t, 120)
		src.failFlagsAfter = 1
		src.failFlagsAlways = true
		src.failError = domain.E(domain.CodeNetwork, os.ErrClosed)
		var stdout, stderr bytes.Buffer
		closes := 0
		application := New(&stdout, &stderr, func(config.Config) (Source, error) {
			src.closed = false
			return &closeCounter{deltaMailbox: src, closes: &closes}, nil
		})
		err := application.Run(context.Background(), cfg)
		if domain.CodeOf(err) != domain.CodeNetwork {
			t.Fatalf("code = %s err=%v stderr=%q", domain.CodeOf(err), err, stderr.String())
		}
		if got := recordUIDs(t, stdout.String()); len(got) != 20 {
			t.Fatalf("records = %d", len(got))
		}
		if !strings.Contains(stderr.String(), "records=20") {
			t.Fatalf("stderr = %q", stderr.String())
		}
		if closes != 2 {
			t.Fatalf("closes = %d", closes)
		}
		saved, found, loadErr := checkpoint.New(statePath).Load(context.Background())
		if loadErr != nil || !found || saved.LastUID != 120 {
			t.Fatalf("cursor rolled back: %+v found=%v err=%v", saved, found, loadErr)
		}
	})

	t.Run("missing uid", func(t *testing.T) {
		t.Parallel()
		_, cfg, src := preparedDeltaMailbox(t, 120)
		src.failFlagsAfter = 1
		src.failError = domain.E(domain.CodeNetwork, os.ErrClosed)
		src.omitFlags = map[uint32]bool{110: true}
		var stdout, stderr bytes.Buffer
		application := New(&stdout, &stderr, func(config.Config) (Source, error) {
			src.closed = false
			return src, nil
		})
		err := application.Run(context.Background(), cfg)
		if domain.CodeOf(err) != domain.CodeMalformed {
			t.Fatalf("code = %s err=%v stderr=%q", domain.CodeOf(err), err, stderr.String())
		}
	})
}

func preparedDeltaMailbox(t *testing.T, last uint32) (string, config.Config, *deltaMailbox) {
	t.Helper()
	statePath := filepath.Join(t.TempDir(), "cursor.state")
	if err := checkpoint.New(statePath).Save(context.Background(), domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "acct",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     100,
	}); err != nil {
		t.Fatal(err)
	}
	uids := make([]uint32, 0, last)
	bodies := make(map[uint32][]byte, last)
	for uid := uint32(1); uid <= last; uid++ {
		uids = append(uids, uid)
		bodies[uid] = syntheticBody(int(uid))
	}
	src := &deltaMailbox{validity: 7, uids: uids, bodies: bodies}
	cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
	return statePath, cfg, src
}

func TestA06RetryCancelAndStateWrite(t *testing.T) {
	t.Parallel()

	t.Run("network retry from committed uid", func(t *testing.T) {
		t.Parallel()
		statePath := filepath.Join(t.TempDir(), "cursor.state")
		src := &deltaMailbox{
			validity:  7,
			uids:      []uint32{1, 2},
			bodies:    map[uint32][]byte{1: syntheticBody(1), 2: syntheticBody(2)},
			failOnce:  2,
			failError: domain.E(domain.CodeNetwork, os.ErrClosed),
		}
		cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
		var stdout, stderr bytes.Buffer
		closes := 0
		application := New(&stdout, &stderr, func(config.Config) (Source, error) {
			return &closeCounter{deltaMailbox: src, closes: &closes}, nil
		})
		if err := application.Run(context.Background(), cfg); err != nil {
			t.Fatalf("Run: %v stderr=%q stdout=%q", err, stderr.String(), stdout.String())
		}
		if got := recordUIDs(t, stdout.String()); !slices.Equal(got, []uint32{1, 2}) {
			t.Fatalf("uids = %v", got)
		}
		if closes != 2 {
			t.Fatalf("closes = %d", closes)
		}
	})

	t.Run("cancel closes source", func(t *testing.T) {
		t.Parallel()
		statePath := filepath.Join(t.TempDir(), "cursor.state")
		src := &deltaMailbox{
			validity: 7,
			uids:     []uint32{1},
			bodies:   map[uint32][]byte{1: syntheticBody(1)},
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
		var stdout, stderr bytes.Buffer
		application := New(&stdout, &stderr, func(config.Config) (Source, error) {
			return src, nil
		})
		err := application.Run(ctx, cfg)
		if domain.CodeOf(err) != domain.CodeCancelled {
			t.Fatalf("code = %s err=%v", domain.CodeOf(err), err)
		}
		if src.closed {
			t.Fatal("cancelled lock must not open the source")
		}
	})

	t.Run("state write failure keeps same key", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		statePath := filepath.Join(dir, "cursor.state")
		src := &deltaMailbox{
			validity: 7,
			uids:     []uint32{1},
			bodies:   map[uint32][]byte{1: syntheticBody(1)},
		}
		cfg := config.Config{Mode: domain.ModeDelta, StatePath: statePath, Profile: domain.Profile{Account: "acct"}}
		if err := os.WriteFile(statePath+".lock", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

		var stdout, stderr bytes.Buffer
		application := New(&stdout, &stderr, func(config.Config) (Source, error) {
			return src, nil
		})
		err := application.Run(context.Background(), cfg)
		if domain.CodeOf(err) != domain.CodeStateIO {
			t.Fatalf("code = %s err=%v stderr=%q stdout=%q", domain.CodeOf(err), err, stderr.String(), stdout.String())
		}
		first := recordUIDs(t, stdout.String())
		if !slices.Equal(first, []uint32{1}) {
			t.Fatalf("first emit = %v", first)
		}

		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		src.closed = false
		stdout.Reset()
		stderr.Reset()
		if err := application.Run(context.Background(), cfg); err != nil {
			t.Fatalf("retry run: %v", err)
		}
		second := recordUIDs(t, stdout.String())
		if !slices.Equal(second, []uint32{1}) {
			t.Fatalf("repeated key = %v", second)
		}
	})
}

func deltaConfig(t *testing.T, srv *imaptest.Server, statePath, account string) config.Config {
	t.Helper()
	host, port, err := srv.HostPort()
	if err != nil {
		t.Fatal(err)
	}
	return config.Config{
		Mode: domain.ModeDelta,
		Profile: domain.Profile{
			Name:    domain.ProfileYandex,
			Host:    host,
			Port:    port,
			Login:   imaptest.Login,
			Account: account,
		},
		Password:  imaptest.Password,
		StatePath: statePath,
	}
}

func runDelta(t *testing.T, srv *imaptest.Server, cfg config.Config) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	application := New(&stdout, &stderr, func(config.Config) (Source, error) {
		return imapadapter.NewWithTLS(cfg, srv.TLSConfig), nil
	})
	err := application.Run(context.Background(), cfg)
	out := stdout.String() + stderr.String()
	for _, leak := range []string{imaptest.Login, imaptest.Password, "Synthetic", "alice@example.test"} {
		if strings.Contains(out, leak) {
			t.Fatalf("output leaked %q: %s", leak, out)
		}
	}
	return stdout.String(), stderr.String(), err
}

func recordUIDs(t *testing.T, stdout string) []uint32 {
	t.Helper()
	stdout = strings.TrimSpace(stdout)
	if stdout == "" {
		return nil
	}
	lines := strings.Split(stdout, "\n")
	uids := make([]uint32, 0, len(lines))
	for _, line := range lines {
		var rec domain.Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("jsonl %q: %v", line, err)
		}
		uids = append(uids, rec.UID)
	}
	return uids
}

func syntheticBody(int) []byte {
	return []byte("From: Alice <alice@example.test>\r\nSubject: Hidden\r\nDate: Sat, 19 Dec 2026 08:00:00 +0000\r\n\r\nBody\r\n")
}

type deltaMailbox struct {
	validity        uint32
	uids            []uint32
	bodies          map[uint32][]byte
	flags           map[uint32][]string
	failUID         uint32
	failOnce        uint32
	failAlways      uint32
	failFlagsAfter  int
	failFlagsAlways bool
	flagFetches     int
	omitFlags       map[uint32]bool
	failError       error
	closed          bool
}

func (d *deltaMailbox) Probe(context.Context) (domain.ProbeResult, error) {
	return domain.ProbeResult{}, nil
}

func (d *deltaMailbox) OpenReadOnly(ctx context.Context, _ string) (uint32, uint32, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	return d.validity, uint32(len(d.uids)), nil
}

func (d *deltaMailbox) ListRecentUIDs(_ context.Context, limit int) ([]uint32, error) {
	uids := append([]uint32(nil), d.uids...)
	if limit > 0 && len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	return uids, nil
}

func (d *deltaMailbox) ListUIDs(_ context.Context, after uint32, limit int) ([]uint32, error) {
	var uids []uint32
	for _, uid := range d.uids {
		if uid > after {
			uids = append(uids, uid)
		}
	}
	if limit > 0 && len(uids) > limit {
		uids = uids[:limit]
	}
	return uids, nil
}

func (d *deltaMailbox) Fetch(_ context.Context, uid uint32) (domain.RawMessage, error) {
	if uid == d.failUID {
		return domain.RawMessage{}, domain.E(domain.CodeMalformed, os.ErrInvalid)
	}
	if uid == d.failAlways {
		return domain.RawMessage{}, d.failError
	}
	if uid == d.failOnce {
		d.failOnce = 0
		return domain.RawMessage{}, d.failError
	}
	return domain.RawMessage{UID: uid, Body: d.bodies[uid]}, nil
}

func (d *deltaMailbox) FetchFlags(_ context.Context, uids []uint32) (map[uint32][]string, error) {
	d.flagFetches++
	if d.failFlagsAlways && d.flagFetches > 1 {
		return nil, d.failError
	}
	if d.failFlagsAfter > 0 && d.flagFetches > d.failFlagsAfter {
		d.failFlagsAfter = 0
		return nil, d.failError
	}
	out := make(map[uint32][]string, len(uids))
	for _, uid := range uids {
		if d.omitFlags[uid] && d.flagFetches > 2 {
			continue
		}
		if d.flags != nil {
			out[uid] = slices.Clone(d.flags[uid])
			continue
		}
		out[uid] = nil
	}
	return out, nil
}

func (d *deltaMailbox) Close() error {
	d.closed = true
	return nil
}

type closeCounter struct {
	*deltaMailbox
	closes *int
}

func (c *closeCounter) Close() error {
	*c.closes++
	return c.deltaMailbox.Close()
}
