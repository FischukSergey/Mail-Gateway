package domain

import "time"

const (
	// ConnectTimeout ограничивает установку TCP и TLS.
	ConnectTimeout = 10 * time.Second
	// CommandTimeout ограничивает одну IMAP-команду.
	CommandTimeout = 30 * time.Second
	// RunTimeout ограничивает весь процесс CLI.
	RunTimeout = 120 * time.Second
)
