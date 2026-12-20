package imap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"

	goimap "github.com/emersion/go-imap/v2"

	"mail-gateway/internal/domain"
)

// classify переводит ошибку библиотеки или сети в безопасный класс Sprint 0.
func classify(err error) error {
	if err == nil {
		return nil
	}
	var classified *domain.Error
	if errors.As(err, &classified) {
		return err
	}
	if errors.Is(err, context.Canceled) {
		return domain.E(domain.CodeCancelled, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return domain.E(domain.CodeTimeout, err)
	}

	var imapErr *goimap.Error
	if errors.As(err, &imapErr) && imapErr.Code == goimap.ResponseCodeAuthenticationFailed {
		return domain.E(domain.CodeAuth, err)
	}

	var (
		certErr     *tls.CertificateVerificationError
		unknownAuth x509.UnknownAuthorityError
		hostnameErr x509.HostnameError
		recordErr   tls.RecordHeaderError
	)
	if errors.As(err, &certErr) || errors.As(err, &unknownAuth) || errors.As(err, &hostnameErr) || errors.As(err, &recordErr) {
		return domain.E(domain.CodeTLS, err)
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return domain.E(domain.CodeTimeout, err)
	}
	return domain.E(domain.CodeNetwork, err)
}

func ctxError(ctx context.Context) error {
	if err := ctx.Err(); err == nil {
		return nil
	}
	if cause := context.Cause(ctx); cause != nil {
		return classify(cause)
	}
	return classify(ctx.Err())
}
