package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	// ProfileYandex — профиль ящика Яндекса.
	ProfileYandex = "yandex"
	// ProfileMailru — профиль ящика Mail.ru.
	ProfileMailru = "mailru"

	hostYandex   = "imap.yandex.ru"
	hostYandexRU = "imap.ya.ru"
	hostMailru   = "imap.mail.ru"
	// IMAPPort — порт неявного TLS, обязательный для Sprint 0.
	IMAPPort = "993"
)

// Profile хранит выбранную точку подключения. Логин остаётся только в памяти.
type Profile struct {
	Name    string
	Host    string
	Port    string
	Login   string
	Account string
}

// ParseProfile проверяет публичное имя профиля.
func ParseProfile(name string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case ProfileYandex:
		return ProfileYandex, nil
	case ProfileMailru:
		return ProfileMailru, nil
	default:
		return "", E(CodeSettings, errInvalidProfile)
	}
}

// ResolveHost возвращает IMAP-хост профиля. MAIL_IMAP_HOST может выбрать imap.ya.ru.
func ResolveHost(profile, override string) (string, error) {
	override = strings.ToLower(strings.TrimSpace(override))
	switch profile {
	case ProfileYandex:
		if override == "" {
			return hostYandex, nil
		}
		if override == hostYandex || override == hostYandexRU {
			return override, nil
		}
	case ProfileMailru:
		if override == "" || override == hostMailru {
			return hostMailru, nil
		}
	}
	return "", E(CodeSettings, errInvalidHost)
}

// AccountKey строит непрозрачный ключ аккаунта из профиля и логина.
func AccountKey(profile, login string) string {
	normalized := strings.ToLower(strings.TrimSpace(login))
	sum := sha256.Sum256([]byte(profile + "\n" + normalized))
	return hex.EncodeToString(sum[:])
}

// Addr возвращает TLS-адрес host:port.
func (p Profile) Addr() string {
	return p.Host + ":" + p.Port
}

var (
	errInvalidProfile = errString("invalid profile")
	errInvalidHost    = errString("invalid imap host")
)

type errString string

func (e errString) Error() string { return string(e) }
