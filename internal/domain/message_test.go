package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAnonymizedRecordHidesMailData(t *testing.T) {
	t.Parallel()

	msg := Message{
		Account:     "a1",
		Folder:      FolderINBOX,
		UIDValidity: 7,
		UID:         42,
		ReceivedAt:  time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC),
		Subject:     "Secret subject",
		From:        "alice@example.test",
		To:          "bob@example.test",
		Text:        "Hello, world!",
		Attachments: []Attachment{{Filename: "doc.pdf", ContentType: "application/pdf", Size: 4}},
		Status:      StatusOK,
	}
	raw, err := json.Marshal(msg.Anonymized())
	if err != nil {
		t.Fatal(err)
	}
	line := string(raw)
	for _, leak := range []string{"Secret subject", "alice@example.test", "bob@example.test", "Hello, world!", "doc.pdf"} {
		if strings.Contains(line, leak) {
			t.Fatalf("record leaked %q: %s", leak, line)
		}
	}
	if !strings.Contains(line, `"text_chars":13`) || !strings.Contains(line, `"attachments":1`) {
		t.Fatalf("record = %s", line)
	}
}
