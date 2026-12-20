package mime

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mail-gateway/internal/domain"
)

func TestParseFixtures(t *testing.T) {
	t.Parallel()

	env := Envelope{
		Account:     "a1",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		UID:         42,
	}

	cases := []struct {
		file        string
		subject     string
		text        string
		attachments int
		fromHas     string
	}{
		{file: "utf8.eml", subject: "Hello", text: "Hello, world!", fromHas: "alice@example.test"},
		{file: "windows1251.eml", subject: "Тема", text: "Привет", fromHas: "alice@example.test"},
		{file: "rfc2047.eml", subject: "Привет", text: "RFC2047 body", fromHas: "Алиса"},
		{file: "base64.eml", subject: "Base64", text: "Base64 text", fromHas: "alice@example.test"},
		{file: "qp.eml", subject: "QP", text: "Quoted printable text", fromHas: "alice@example.test"},
		{file: "alternative.eml", subject: "Alternative", text: "Plain preferred", fromHas: "alice@example.test"},
		{file: "attachment.eml", subject: "Attachment", text: "See file", attachments: 1, fromHas: "alice@example.test"},
		{file: "html.eml", subject: "HTML", text: "Visible link", fromHas: "alice@example.test"},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			t.Parallel()
			msg, err := Parse(openFixture(t, tc.file), env)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if msg.Subject != tc.subject {
				t.Fatalf("subject = %q, want %q", msg.Subject, tc.subject)
			}
			if msg.Text != tc.text {
				t.Fatalf("text = %q, want %q", msg.Text, tc.text)
			}
			if len(msg.Attachments) != tc.attachments {
				t.Fatalf("attachments = %d, want %d", len(msg.Attachments), tc.attachments)
			}
			if !strings.Contains(msg.From, tc.fromHas) {
				t.Fatalf("from = %q, want substring %q", msg.From, tc.fromHas)
			}
			if msg.ReceivedAt.UTC().Format(time.RFC3339) != "2026-12-19T08:00:00Z" {
				t.Fatalf("received_at = %s", msg.ReceivedAt)
			}

			raw, err := json.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(raw, []byte(tc.subject)) {
				t.Fatalf("full json lost subject: %s", raw)
			}

			rec := msg.Anonymized()
			line, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			for _, leak := range []string{tc.subject, "alice@example.test", "doc.pdf", tc.text} {
				if leak != "" && bytes.Contains(line, []byte(leak)) {
					t.Fatalf("anonymized json leaked %q: %s", leak, line)
				}
			}
			if rec.Status != domain.StatusOK || rec.TextChars == 0 {
				t.Fatalf("record = %+v", rec)
			}
		})
	}
}

func TestHTMLDoesNotKeepScriptOrRemoteMarkup(t *testing.T) {
	t.Parallel()

	msg, err := Parse(openFixture(t, "html.eml"), Envelope{Account: "a1", Folder: "INBOX", UID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.Text, "alert") || strings.Contains(msg.Text, "example.invalid") {
		t.Fatalf("html text leaked script or url: %q", msg.Text)
	}
}

func TestBrokenAndLimits(t *testing.T) {
	t.Parallel()

	_, err := Parse(strings.NewReader("Content-Type: multipart/mixed\r\n\r\nno boundary"), Envelope{})
	if domain.CodeOf(err) != domain.CodeMalformed {
		t.Fatalf("broken mime code = %s, err=%v", domain.CodeOf(err), err)
	}

	tooBig := bytes.Repeat([]byte("a"), MaxBytes+1)
	_, err = Parse(bytes.NewReader(tooBig), Envelope{})
	if domain.CodeOf(err) != domain.CodeTooLarge {
		t.Fatalf("oversize code = %s", domain.CodeOf(err))
	}

	_, err = Parse(strings.NewReader(manyParts(MaxParts+1)), Envelope{})
	if domain.CodeOf(err) != domain.CodeTooLarge {
		t.Fatalf("parts limit code = %s, err=%v", domain.CodeOf(err), err)
	}

	_, err = Parse(strings.NewReader(nested(MaxDepth+1)), Envelope{})
	if domain.CodeOf(err) != domain.CodeTooLarge {
		t.Fatalf("depth limit code = %s, err=%v", domain.CodeOf(err), err)
	}
}

func TestInternalDatePreferred(t *testing.T) {
	t.Parallel()

	internal := time.Date(2026, 12, 20, 1, 2, 3, 0, time.UTC)
	msg, err := Parse(openFixture(t, "utf8.eml"), Envelope{InternalDate: internal})
	if err != nil {
		t.Fatal(err)
	}
	if !msg.ReceivedAt.Equal(internal) {
		t.Fatalf("received_at = %s", msg.ReceivedAt)
	}
}

func openFixture(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func manyParts(n int) string {
	var b strings.Builder
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"x\"\r\n\r\n")
	for i := 0; i < n; i++ {
		b.WriteString("--x\r\nContent-Type: text/plain\r\n\r\np\r\n")
	}
	b.WriteString("--x--\r\n")
	return b.String()
}

func nested(depth int) string {
	body := "Content-Type: text/plain\r\n\r\nleaf"
	for i := 0; i < depth-1; i++ {
		body = "Content-Type: multipart/mixed; boundary=\"n" + strings.Repeat("x", i+1) + "\"\r\n\r\n--" +
			"n" + strings.Repeat("x", i+1) + "\r\n" + body + "\r\n--" + "n" + strings.Repeat("x", i+1) + "--\r\n"
	}
	return body
}
