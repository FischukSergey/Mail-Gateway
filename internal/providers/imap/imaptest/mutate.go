package imaptest

import (
	"crypto/tls"
	"fmt"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// DeleteUIDs убирает письма тестового ящика, чтобы получить пропуски UID.
// Это подготовка фикстуры, а не путь боевого адаптера.
func (s *Server) DeleteUIDs(uids []uint32) error {
	conn, err := tls.Dial("tcp", s.Addr, s.TLSConfig)
	if err != nil {
		return err
	}
	client := imapclient.New(conn, &imapclient.Options{TLSConfig: s.TLSConfig})
	defer func() { _ = client.Close() }()
	if err := client.WaitGreeting(); err != nil {
		return err
	}
	if err := client.Login(Login, Password).Wait(); err != nil {
		return err
	}
	if _, err := client.Select("INBOX", nil).Wait(); err != nil {
		return err
	}
	converted := make([]imap.UID, 0, len(uids))
	for _, uid := range uids {
		converted = append(converted, imap.UID(uid))
	}
	if _, err := client.Store(imap.UIDSetNum(converted...), &imap.StoreFlags{
		Op:    imap.StoreFlagsAdd,
		Flags: []imap.Flag{imap.FlagDeleted},
	}, nil).Collect(); err != nil {
		return err
	}
	if err := client.Expunge().Close(); err != nil {
		return err
	}
	if err := client.Logout().Wait(); err != nil {
		return err
	}
	if len(uids) == 0 {
		return fmt.Errorf("no uids to delete")
	}
	return nil
}
