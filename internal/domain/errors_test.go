package domain

import (
	"context"
	"errors"
	"testing"
)

func TestExitCodeMapping(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		code Code
		exit int
	}{
		{name: "ok", err: nil, exit: ExitOK},
		{name: "settings", err: E(CodeSettings, errors.New("bad flag")), code: CodeSettings, exit: ExitSettings},
		{name: "auth", err: E(CodeAuth, errors.New("no")), code: CodeAuth, exit: ExitNetwork},
		{name: "tls", err: E(CodeTLS, errors.New("cert")), code: CodeTLS, exit: ExitNetwork},
		{name: "timeout", err: E(CodeTimeout, context.DeadlineExceeded), code: CodeTimeout, exit: ExitNetwork},
		{name: "network", err: E(CodeNetwork, errors.New("reset")), code: CodeNetwork, exit: ExitNetwork},
		{name: "cancelled", err: E(CodeCancelled, context.Canceled), code: CodeCancelled, exit: ExitPartial},
		{name: "malformed", err: E(CodeMalformed, errors.New("mime")), code: CodeMalformed, exit: ExitPartial},
		{name: "too_large", err: E(CodeTooLarge, errors.New("limit")), code: CodeTooLarge, exit: ExitPartial},
		{name: "epoch", err: E(CodeEpochChanged, errors.New("uidvalidity")), code: CodeEpochChanged, exit: ExitPartial},
		{name: "state", err: E(CodeStateIO, errors.New("disk")), code: CodeStateIO, exit: ExitPartial},
		{name: "plain cancel", err: context.Canceled, code: CodeCancelled, exit: ExitPartial},
		{name: "plain deadline", err: context.DeadlineExceeded, code: CodeTimeout, exit: ExitNetwork},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := CodeOf(tc.err); got != tc.code {
				t.Fatalf("CodeOf() = %q, want %q", got, tc.code)
			}
			if got := ExitCode(tc.err); got != tc.exit {
				t.Fatalf("ExitCode() = %d, want %d", got, tc.exit)
			}
			if tc.err != nil && SafeMessage(tc.err) != "error="+string(tc.code) {
				t.Fatalf("SafeMessage() = %q", SafeMessage(tc.err))
			}
		})
	}
}

func TestErrorHidesCause(t *testing.T) {
	t.Parallel()

	err := E(CodeAuth, errors.New("LOGIN failed for user@example.test"))
	if err.Error() != string(CodeAuth) {
		t.Fatalf("Error() leaked cause: %q", err.Error())
	}
	var classified *Error
	if !errors.As(err, &classified) {
		t.Fatal("errors.As should find *Error")
	}
}
