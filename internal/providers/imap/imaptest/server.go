package imaptest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

const (
	// Login — синтетический логин локального сервера.
	Login = "user@example.test"
	// Password — синтетический пароль локального сервера.
	Password = "app-secret"
)

// Journal хранит имена IMAP-команд без тел писем и секретов.
type Journal struct {
	mu    sync.Mutex
	items []string
}

// Add записывает имя команды.
func (j *Journal) Add(name string) {
	j.mu.Lock()
	j.items = append(j.items, name)
	j.mu.Unlock()
}

// Snapshot возвращает копию журнала.
func (j *Journal) Snapshot() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.items...)
}

// Reset очищает журнал после подготовки фикстуры.
func (j *Journal) Reset() {
	j.mu.Lock()
	j.items = nil
	j.mu.Unlock()
}

// Server — локальный TLS IMAP для автономных тестов.
type Server struct {
	Addr      string
	TLSConfig *tls.Config
	Journal   *Journal

	user     *imapmemserver.User
	nextMsg  int
	server   *imapserver.Server
	listener net.Listener
}

// Start поднимает in-process IMAP с указанным числом синтетических писем в INBOX.
func Start(messages int) (*Server, error) {
	cert, pool, err := selfSigned()
	if err != nil {
		return nil, err
	}

	user := imapmemserver.NewUser(Login, Password)
	if err := user.Create("INBOX", nil); err != nil {
		return nil, err
	}
	for i := range messages {
		raw := syntheticMessage(i + 1)
		if _, err := user.Append("INBOX", literal{Reader: bytes.NewReader(raw), size: int64(len(raw))}, &imap.AppendOptions{
			Time: time.Date(2026, 12, 19, 8, i, 0, 0, time.UTC),
		}); err != nil {
			return nil, err
		}
	}

	mem := imapmemserver.New()
	mem.AddUser(user)
	journal := &Journal{}
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &recordingSession{Session: mem.NewSession(), journal: journal}, nil, nil
		},
		InsecureAuth: true, // TLS завершается на listener, сервер видит уже расшифрованный поток
		Logger:       discardLogger{},
	})

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		_ = srv.Close()
		return nil, err
	}
	go func() {
		_ = srv.Serve(ln)
	}()

	return &Server{
		Addr: ln.Addr().String(),
		TLSConfig: &tls.Config{
			RootCAs:    pool,
			ServerName: "127.0.0.1",
			MinVersion: tls.VersionTLS12,
		},
		Journal:  journal,
		user:     user,
		nextMsg:  messages,
		server:   srv,
		listener: ln,
	}, nil
}

// AppendMessages добавляет синтетические письма в INBOX.
func (s *Server) AppendMessages(n int) error {
	for range n {
		s.nextMsg++
		raw := syntheticMessage(s.nextMsg)
		if _, err := s.user.Append("INBOX", literal{Reader: bytes.NewReader(raw), size: int64(len(raw))}, &imap.AppendOptions{
			Time: time.Date(2026, 12, 19, 9, s.nextMsg, 0, 0, time.UTC),
		}); err != nil {
			return err
		}
	}
	return nil
}

// RecreateInbox удаляет и создаёт INBOX заново, чтобы сменить UIDVALIDITY.
func (s *Server) RecreateInbox(messages int) error {
	if err := s.user.Delete("INBOX"); err != nil {
		return err
	}
	if err := s.user.Create("INBOX", nil); err != nil {
		return err
	}
	s.nextMsg = 0
	return s.AppendMessages(messages)
}

// HostPort разделяет адрес listener.
func (s *Server) HostPort() (string, string, error) {
	return net.SplitHostPort(s.Addr)
}

// Close останавливает сервер.
func (s *Server) Close() error {
	var err error
	if s.server != nil {
		err = s.server.Close()
	}
	if s.listener != nil {
		if closeErr := s.listener.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	return err
}

type recordingSession struct {
	imapserver.Session
	journal *Journal
}

func (s *recordingSession) Login(username, password string) error {
	s.journal.Add("LOGIN")
	return s.Session.Login(username, password)
}

func (s *recordingSession) Select(mailbox string, options *imap.SelectOptions) (*imap.SelectData, error) {
	if options != nil && options.ReadOnly {
		s.journal.Add("EXAMINE")
	} else {
		s.journal.Add("SELECT")
	}
	return s.Session.Select(mailbox, options)
}

func (s *recordingSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	if options != nil && len(options.BodySection) > 0 {
		peek := true
		for _, section := range options.BodySection {
			if section != nil && !section.Peek {
				peek = false
			}
		}
		if peek {
			s.journal.Add("BODY.PEEK")
		} else {
			s.journal.Add("BODY")
		}
	} else {
		s.journal.Add("FETCH")
	}
	return s.Session.Fetch(w, numSet, options)
}

func (s *recordingSession) Store(w *imapserver.FetchWriter, numSet imap.NumSet, flags *imap.StoreFlags, options *imap.StoreOptions) error {
	s.journal.Add("STORE")
	return s.Session.Store(w, numSet, flags, options)
}

func (s *recordingSession) Copy(numSet imap.NumSet, dest string) (*imap.CopyData, error) {
	s.journal.Add("COPY")
	return s.Session.Copy(numSet, dest)
}

func (s *recordingSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	s.journal.Add("APPEND")
	return s.Session.Append(mailbox, r, options)
}

func (s *recordingSession) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	s.journal.Add("EXPUNGE")
	return s.Session.Expunge(w, uids)
}

type literal struct {
	*bytes.Reader
	size int64
}

func (l literal) Size() int64 { return l.size }

type discardLogger struct{}

func (discardLogger) Printf(string, ...any) {}

func syntheticMessage(n int) []byte {
	return fmt.Appendf(nil, "From: Alice <alice@example.test>\r\nTo: Bob <bob@example.test>\r\nSubject: Synthetic %d\r\nDate: Sat, 19 Dec 2026 08:00:00 +0000\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nBody %d\r\n", n, n)
}

func selfSigned() (tls.Certificate, *x509.CertPool, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return cert, pool, nil
}
