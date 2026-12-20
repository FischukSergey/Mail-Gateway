package domain

import "strings"

const (
	// ModeProbe проверяет TLS, вход, возможности и INBOX без чтения писем.
	ModeProbe = "probe"
	// ModeSample читает последние письма и не пишет состояние.
	ModeSample = "sample"
	// ModeDelta продолжает чтение от файла состояния вне проекта.
	ModeDelta = "delta"
	// FolderINBOX — единственная папка Sprint 0.
	FolderINBOX = "INBOX"
)

// ParseMode проверяет публичный режим запуска.
func ParseMode(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case ModeProbe:
		return ModeProbe, nil
	case ModeSample:
		return ModeSample, nil
	case ModeDelta:
		return ModeDelta, nil
	default:
		return "", E(CodeSettings, errInvalidMode)
	}
}

var errInvalidMode = errString("invalid mode")
