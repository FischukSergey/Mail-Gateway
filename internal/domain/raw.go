package domain

import "time"

// RawMessage — ограниченный снимок письма после UID FETCH с BODY.PEEK.
type RawMessage struct {
	UID          uint32
	Size         int64
	SizeKnown    bool
	InternalDate time.Time
	Flags        []string
	Body         []byte
}
