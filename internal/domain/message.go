package domain

import (
	"time"
	"unicode/utf8"
)

const (
	// MaxMessageBytes — потолок сырого письма до разбора MIME.
	MaxMessageBytes = 5 << 20
	// BatchLimit — потолок UID за один запуск sample или delta.
	BatchLimit = 20

	// StatusOK означает успешно разобранное письмо.
	StatusOK = "ok"
	// StatusMalformed означает контролируемую ошибку разбора.
	StatusMalformed = "malformed"
	// StatusTooLarge означает превышение лимита MIME.
	StatusTooLarge = "too_large"
)

// Attachment — метаданные вложения без содержимого.
type Attachment struct {
	Filename    string
	ContentType string
	Size        int
}

// Message — полная модель письма в памяти. В stdout она не пишется.
type Message struct {
	Account     string
	Folder      string
	UIDValidity uint32
	UID         uint32
	ReceivedAt  time.Time
	Subject     string
	From        string
	To          string
	Text        string
	Attachments []Attachment
	Status      string
}

// Record — обезличенная JSONL-запись для stdout.
type Record struct {
	Account     string `json:"account"`
	Folder      string `json:"folder"`
	UIDValidity uint32 `json:"uidvalidity"`
	UID         uint32 `json:"uid"`
	ReceivedAt  string `json:"received_at"`
	TextChars   int    `json:"text_chars"`
	Attachments int    `json:"attachments"`
	Status      string `json:"status"`
}

// Anonymized собирает запись без темы, адресов, текста и имён вложений.
func (m Message) Anonymized() Record {
	received := ""
	if !m.ReceivedAt.IsZero() {
		received = m.ReceivedAt.UTC().Format(time.RFC3339)
	}
	status := m.Status
	if status == "" {
		status = StatusOK
	}
	return Record{
		Account:     m.Account,
		Folder:      m.Folder,
		UIDValidity: m.UIDValidity,
		UID:         m.UID,
		ReceivedAt:  received,
		TextChars:   utf8.RuneCountInString(m.Text),
		Attachments: len(m.Attachments),
		Status:      status,
	}
}
