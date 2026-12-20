package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"mail-gateway/internal/domain"
)

type fakeMailbox struct {
	uids    []uint32
	bodies  map[uint32][]byte
	flags   map[uint32][]string
	failUID uint32
}

func (f *fakeMailbox) Probe(context.Context) (domain.ProbeResult, error) {
	return domain.ProbeResult{}, nil
}

func (f *fakeMailbox) OpenReadOnly(context.Context, string) (uint32, uint32, error) {
	return 7, uint32(len(f.uids)), nil
}

func (f *fakeMailbox) ListRecentUIDs(_ context.Context, limit int) ([]uint32, error) {
	uids := append([]uint32(nil), f.uids...)
	if limit > 0 && len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	return uids, nil
}

func (f *fakeMailbox) ListUIDs(context.Context, uint32, int) ([]uint32, error) {
	return nil, nil
}

func (f *fakeMailbox) Fetch(_ context.Context, uid uint32) (domain.RawMessage, error) {
	if uid == f.failUID {
		return domain.RawMessage{UID: uid}, domain.E(domain.CodeMalformed, errors.New("broken"))
	}
	return domain.RawMessage{
		UID:          uid,
		InternalDate: time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC),
		Body:         f.bodies[uid],
		Flags:        f.flags[uid],
	}, nil
}

func (f *fakeMailbox) FetchFlags(_ context.Context, uids []uint32) (map[uint32][]string, error) {
	out := make(map[uint32][]string, len(uids))
	for _, uid := range uids {
		out[uid] = append([]string(nil), f.flags[uid]...)
	}
	return out, nil
}

func TestSampleWritesAnonymizedJSONL(t *testing.T) {
	t.Parallel()

	src := &fakeMailbox{
		uids: []uint32{1, 2},
		bodies: map[uint32][]byte{
			1: []byte("From: Alice <alice@example.test>\r\nSubject: Secret\r\nDate: Sat, 19 Dec 2026 08:00:00 +0000\r\n\r\nHello\r\n"),
			2: []byte("From: Alice <alice@example.test>\r\nSubject: Secret2\r\nDate: Sat, 19 Dec 2026 08:00:00 +0000\r\n\r\nWorld\r\n"),
		},
		flags: map[uint32][]string{1: {}, 2: {"\\Seen"}},
	}
	var stdout bytes.Buffer
	result, err := Sample(context.Background(), src, "acct", &stdout)
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if result.Records != 2 || result.FlagMismatches != 0 {
		t.Fatalf("result = %+v", result)
	}
	out := stdout.String()
	for _, leak := range []string{"Secret", "alice@example.test", "Hello", "World"} {
		if strings.Contains(out, leak) {
			t.Fatalf("stdout leaked %q: %s", leak, out)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", out)
	}
	var rec domain.Record
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.UID != 1 || rec.UIDValidity != 7 || rec.Account != "acct" {
		t.Fatalf("record = %+v", rec)
	}
}

func TestMG004FlagSnapshotsDetectMissingAndSeen(t *testing.T) {
	t.Parallel()

	uids := []uint32{1, 2}
	cases := []struct {
		name       string
		before     map[uint32][]string
		after      map[uint32][]string
		wantMiss   int
		incomplete bool
	}{
		{
			name:       "missing before",
			before:     map[uint32][]string{2: {}},
			after:      map[uint32][]string{1: {}, 2: {}},
			incomplete: true,
		},
		{
			name:       "missing after",
			before:     map[uint32][]string{1: {}, 2: {}},
			after:      map[uint32][]string{1: {}},
			incomplete: true,
		},
		{
			name:       "missing both",
			before:     map[uint32][]string{2: {}},
			after:      map[uint32][]string{2: {}},
			incomplete: true,
		},
		{
			name:     "both empty",
			before:   map[uint32][]string{1: {}, 2: nil},
			after:    map[uint32][]string{1: nil, 2: {}},
			wantMiss: 0,
		},
		{
			name:     "seen changed",
			before:   map[uint32][]string{1: {}, 2: {}},
			after:    map[uint32][]string{1: {"\\Seen"}, 2: {}},
			wantMiss: 1,
		},
		{
			name:     "order ignored",
			before:   map[uint32][]string{1: {"\\Seen", "\\Flagged"}, 2: {}},
			after:    map[uint32][]string{1: {"\\Flagged", "\\Seen"}, 2: {}},
			wantMiss: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, incomplete := compareFlagSnapshots(tc.before, tc.after, uids)
			if incomplete != tc.incomplete || got != tc.wantMiss {
				t.Fatalf("mismatches=%d incomplete=%v", got, incomplete)
			}
		})
	}
}

func TestSampleContinuesAfterBrokenUID(t *testing.T) {
	t.Parallel()

	src := &fakeMailbox{
		uids:    []uint32{1, 2},
		failUID: 1,
		bodies: map[uint32][]byte{
			2: []byte("From: Alice <alice@example.test>\r\nSubject: Ok\r\n\r\nText\r\n"),
		},
		flags: map[uint32][]string{1: {}, 2: {}},
	}
	var stdout bytes.Buffer
	result, err := Sample(context.Background(), src, "acct", &stdout)
	if domain.CodeOf(err) != domain.CodeMalformed {
		t.Fatalf("err = %v", err)
	}
	if result.Records != 2 {
		t.Fatalf("records = %d stdout=%q", result.Records, stdout.String())
	}
}
