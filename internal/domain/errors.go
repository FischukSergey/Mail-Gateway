package domain

import (
	"context"
	"errors"
	"fmt"
)

// Code — безопасный внешний класс ошибки. Он не содержит данных ящика и секретов.
type Code string

const (
	// CodeSettings означает неверные флаги CLI, окружение или путь состояния.
	CodeSettings Code = "settings"
	// CodeAuth означает отказ сервера в аутентификации.
	CodeAuth Code = "auth"
	// CodeTLS означает ошибку сертификата, имени или рукопожатия.
	CodeTLS Code = "tls"
	// CodeTimeout означает истечение бюджета подключения, команды или запуска.
	CodeTimeout Code = "timeout"
	// CodeNetwork означает транспортный сбой, который не относится к auth или TLS.
	CodeNetwork Code = "network"
	// CodeCancelled означает отмену запуска владельцем или сигналом.
	CodeCancelled Code = "cancelled"
	// CodeMalformed означает, что MIME или данные протокола нельзя обработать.
	CodeMalformed Code = "malformed"
	// CodeTooLarge означает превышение лимита размера или вложенности.
	CodeTooLarge Code = "too_large"
	// CodeEpochChanged означает, что UIDVALIDITY больше не совпадает с сохранённым курсором.
	CodeEpochChanged Code = "epoch_changed"
	// CodeStateIO означает ошибку чтения или записи файла контрольной точки.
	CodeStateIO Code = "state_io"
)

const (
	// ExitOK — успешный запуск.
	ExitOK = 0
	// ExitSettings — ошибка настроек.
	ExitSettings = 2
	// ExitNetwork — ошибка TLS, входа, таймаута или сети.
	ExitNetwork = 3
	// ExitPartial — неполная обработка или проблема состояния.
	ExitPartial = 4
)

// Error хранит причину внутри процесса и наружу отдаёт только Code.
type Error struct {
	Code Code
	Err  error
}

// Error возвращает безопасный класс без обёрнутой причины.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return string(e.Code)
}

// Unwrap сохраняет исходную причину для errors.Is и errors.As.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// E оборачивает err безопасным классом. Даже nil err даёт классифицированную ошибку.
func E(code Code, err error) error {
	if err == nil {
		err = errors.New(string(code))
	}
	return &Error{Code: code, Err: err}
}

// CodeOf возвращает класс ошибки либо сопоставляет отмену и дедлайн контекста.
func CodeOf(err error) Code {
	if err == nil {
		return ""
	}
	var classified *Error
	if errors.As(err, &classified) && classified.Code != "" {
		return classified.Code
	}
	if errors.Is(err, context.Canceled) {
		return CodeCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return CodeTimeout
	}
	return CodeNetwork
}

// ExitCode переводит классифицированную ошибку в код завершения Sprint 0.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	switch CodeOf(err) {
	case CodeSettings:
		return ExitSettings
	case CodeAuth, CodeTLS, CodeTimeout, CodeNetwork:
		return ExitNetwork
	default:
		return ExitPartial
	}
}

// SafeMessage — единственный текст ошибки, допустимый в stderr.
func SafeMessage(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("error=%s", CodeOf(err))
}
