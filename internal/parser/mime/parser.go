package mime

import (
	"bytes"
	"fmt"
	"io"
	"net/mail"
	"strings"
	"time"

	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"

	"mail-gateway/internal/domain"
)

const (
	// MaxBytes — потолок сырого письма.
	MaxBytes = domain.MaxMessageBytes
	// MaxParts — потолок числа MIME-частей, включая контейнеры.
	MaxParts = 50
	// MaxDepth — потолок вложенности MIME, корень считается первым уровнем.
	MaxDepth = 8
)

// Envelope задаёт ключ записи и INTERNALDATE, если он уже известен адаптеру.
type Envelope struct {
	Account      string
	Folder       string
	UIDValidity  uint32
	UID          uint32
	InternalDate time.Time
}

// Parse разбирает ограниченный поток письма в domain.Message.
func Parse(r io.Reader, env Envelope) (domain.Message, error) {
	msg := domain.Message{
		Account:     env.Account,
		Folder:      env.Folder,
		UIDValidity: env.UIDValidity,
		UID:         env.UID,
		Status:      domain.StatusOK,
	}

	raw, err := readLimited(r, MaxBytes)
	if err != nil {
		msg.Status = statusOf(err)
		return msg, err
	}

	entity, err := message.Read(bytes.NewReader(raw))
	if err != nil && entity == nil {
		msg.Status = domain.StatusMalformed
		return msg, domain.E(domain.CodeMalformed, err)
	}

	fillHeaders(&msg, entity, env.InternalDate)

	plain, htmlText, attachments, walkErr := walk(entity)
	msg.Attachments = attachments
	switch {
	case plain != "":
		msg.Text = strings.TrimSpace(plain)
	case htmlText != "":
		msg.Text = htmlText
	}
	if walkErr != nil {
		if domain.CodeOf(walkErr) == domain.CodeNetwork {
			walkErr = domain.E(domain.CodeMalformed, walkErr)
		}
		msg.Status = statusOf(walkErr)
		return msg, walkErr
	}
	return msg, nil
}

func readLimited(r io.Reader, limit int) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return nil, domain.E(domain.CodeMalformed, err)
	}
	if len(raw) > limit {
		return nil, domain.E(domain.CodeTooLarge, fmt.Errorf("message exceeds %d bytes", limit))
	}
	return raw, nil
}

func fillHeaders(msg *domain.Message, entity *message.Entity, internalDate time.Time) {
	msg.Subject = headerText(entity.Header, "Subject")
	msg.From = headerText(entity.Header, "From")
	msg.To = headerText(entity.Header, "To")
	if !internalDate.IsZero() {
		msg.ReceivedAt = internalDate.UTC()
		return
	}
	if date, err := mail.ParseDate(entity.Header.Get("Date")); err == nil {
		msg.ReceivedAt = date.UTC()
	}
}

func headerText(h message.Header, key string) string {
	text, err := h.Text(key)
	if err != nil && text == "" {
		return h.Get(key)
	}
	return text
}

func walk(root *message.Entity) (plain, htmlText string, attachments []domain.Attachment, err error) {
	parts := 0
	err = root.Walk(func(path []int, entity *message.Entity, walkErr error) error {
		if walkErr != nil && entity == nil {
			return domain.E(domain.CodeMalformed, walkErr)
		}
		parts++
		if parts > MaxParts {
			return domain.E(domain.CodeTooLarge, fmt.Errorf("mime parts %d", parts))
		}
		if depth := len(path) + 1; depth > MaxDepth {
			return domain.E(domain.CodeTooLarge, fmt.Errorf("mime depth %d", depth))
		}
		if entity == nil || entity.MultipartReader() != nil {
			return nil
		}

		mediaType, typeParams, _ := entity.Header.ContentType()
		disp, dispParams, _ := entity.Header.ContentDisposition()
		body, readErr := io.ReadAll(entity.Body)
		if readErr != nil {
			return domain.E(domain.CodeMalformed, readErr)
		}

		if isAttachment(disp, mediaType) {
			filename := dispParams["filename"]
			if filename == "" {
				filename = typeParams["name"]
			}
			attachments = append(attachments, domain.Attachment{
				Filename:    filename,
				ContentType: mediaType,
				Size:        len(body),
			})
			return nil
		}
		switch mediaType {
		case "text/plain":
			if plain == "" {
				plain = string(body)
			}
		case "text/html":
			if htmlText == "" {
				visible, visErr := VisibleText(bytes.NewReader(body))
				if visErr != nil {
					return domain.E(domain.CodeMalformed, visErr)
				}
				htmlText = visible
			}
		}
		return nil
	})
	return plain, htmlText, attachments, err
}

func isAttachment(disp, mediaType string) bool {
	if strings.EqualFold(disp, "attachment") {
		return true
	}
	if mediaType == "" || strings.HasPrefix(mediaType, "text/") || strings.HasPrefix(mediaType, "multipart/") {
		return false
	}
	return true
}

func statusOf(err error) string {
	if domain.CodeOf(err) == domain.CodeTooLarge {
		return domain.StatusTooLarge
	}
	return domain.StatusMalformed
}
