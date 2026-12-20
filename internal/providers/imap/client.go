package imap

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
)

// Client — IMAP-адаптер с проверкой TLS, EXAMINE и BODY.PEEK.
type Client struct {
	cfg       config.Config
	tlsConfig *tls.Config

	mu          sync.Mutex
	client      *imapclient.Client
	uidValidity uint32
	uidNext     uint32
}

// New собирает адаптер с проверкой имени и цепочки сертификата.
func New(cfg config.Config) *Client {
	return NewWithTLS(cfg, nil)
}

// NewWithTLS позволяет тестам передать корневой сертификат локального сервера.
// В бою tlsConfig остаётся nil, и адаптер проверяет имя хоста профиля.
func NewWithTLS(cfg config.Config, tlsConfig *tls.Config) *Client {
	return &Client{cfg: cfg, tlsConfig: tlsConfig}
}

// Probe выполняет TLS, вход, CAPABILITY после входа, LIST и EXAMINE INBOX.
func (c *Client) Probe(ctx context.Context) (domain.ProbeResult, error) {
	if err := c.ensureSession(ctx); err != nil {
		return domain.ProbeResult{}, err
	}

	var caps []string
	if err := c.withCommand(ctx, func() error {
		set, err := c.client.Capability().Wait()
		if err != nil {
			return err
		}
		caps = capNames(set)
		return nil
	}); err != nil {
		return domain.ProbeResult{}, err
	}

	folders := 0
	if err := c.withCommand(ctx, func() error {
		items, err := c.client.List("", "*", nil).Collect()
		if err != nil {
			return err
		}
		for _, item := range items {
			if item == nil || slices.Contains(item.Attrs, goimap.MailboxAttrNoSelect) {
				continue
			}
			folders++
		}
		return nil
	}); err != nil {
		return domain.ProbeResult{}, err
	}

	validity, messages, err := c.OpenReadOnly(ctx, domain.FolderINBOX)
	if err != nil {
		return domain.ProbeResult{}, err
	}
	return domain.ProbeResult{
		Folders:      folders,
		Capabilities: caps,
		UIDValidity:  validity,
		Messages:     messages,
	}, nil
}

// OpenReadOnly открывает папку через EXAMINE и возвращает эпоху UIDVALIDITY.
func (c *Client) OpenReadOnly(ctx context.Context, folder string) (uint32, uint32, error) {
	if err := c.ensureSession(ctx); err != nil {
		return 0, 0, err
	}
	folder = strings.TrimSpace(folder)
	if folder == "" {
		folder = domain.FolderINBOX
	}

	var data *goimap.SelectData
	if err := c.withCommand(ctx, func() error {
		// ReadOnly переключает SELECT на EXAMINE и запрещает запись флагов.
		selected, err := c.client.Select(folder, &goimap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			return err
		}
		data = selected
		return nil
	}); err != nil {
		return 0, 0, err
	}
	if data == nil || data.UIDValidity == 0 {
		return 0, 0, domain.E(domain.CodeMalformed, fmt.Errorf("missing uidvalidity"))
	}

	c.mu.Lock()
	c.uidValidity = data.UIDValidity
	c.uidNext = uint32(data.UIDNext)
	c.mu.Unlock()
	return data.UIDValidity, data.NumMessages, nil
}

// ListRecentUIDs возвращает последние limit существующих UID по возрастанию.
func (c *Client) ListRecentUIDs(ctx context.Context, limit int) ([]uint32, error) {
	if limit <= 0 {
		return []uint32{}, nil
	}
	uidNext := c.currentUIDNext()
	if uidNext <= 1 {
		return c.listRecentFallback(ctx, limit)
	}

	collected := make([]uint32, 0, limit)
	end := uidNext - 1
	window := uint32(max(limit*2, 32))
	for end >= 1 && len(collected) < limit {
		start := uint32(1)
		if end >= window {
			start = end - window + 1
		}
		found, err := c.searchUIDRange(ctx, start, end)
		if err != nil {
			return nil, err
		}
		collected = append(found, collected...)
		if start == 1 {
			break
		}
		end = start - 1
		window *= 2
	}
	slices.Sort(collected)
	if len(collected) > limit {
		collected = slices.Clone(collected[len(collected)-limit:])
	}
	return collected, nil
}

// ListUIDs возвращает до limit UID строго больше after.
// Диапазон n:* на IMAP может вернуть last_uid, поэтому UID ≤ after отбрасываются.
func (c *Client) ListUIDs(ctx context.Context, after uint32, limit int) ([]uint32, error) {
	if after == ^uint32(0) || limit <= 0 {
		return []uint32{}, nil
	}
	uidNext := c.currentUIDNext()
	if uidNext == 0 {
		return c.listAfterFallback(ctx, after, limit)
	}

	collected := make([]uint32, 0, limit)
	start := after + 1
	window := uint32(max(limit*2, 32))
	for start < uidNext && len(collected) < limit {
		stop := uidNext - 1
		if window < ^uint32(0)-start+1 && start+window-1 < stop {
			stop = start + window - 1
		}
		found, err := c.searchUIDRange(ctx, start, stop)
		if err != nil {
			return nil, err
		}
		for _, uid := range found {
			if uid > after {
				collected = append(collected, uid)
			}
		}
		if stop == ^uint32(0) {
			break
		}
		start = stop + 1
		window *= 2
	}
	if len(collected) > limit {
		collected = collected[:limit]
	}
	return collected, nil
}

func (c *Client) currentUIDNext() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.uidNext
}

func (c *Client) searchUIDRange(ctx context.Context, start, stop uint32) ([]uint32, error) {
	var set goimap.UIDSet
	set.AddRange(goimap.UID(start), goimap.UID(stop))
	return c.searchUIDs(ctx, []goimap.UIDSet{set})
}

func (c *Client) listRecentFallback(ctx context.Context, limit int) ([]uint32, error) {
	uids, err := c.searchUIDs(ctx, nil)
	if err != nil {
		return nil, err
	}
	if len(uids) > limit {
		uids = slices.Clone(uids[len(uids)-limit:])
	}
	return uids, nil
}

func (c *Client) listAfterFallback(ctx context.Context, after uint32, limit int) ([]uint32, error) {
	var set goimap.UIDSet
	set.AddRange(goimap.UID(after+1), 0)
	uids, err := c.searchUIDs(ctx, []goimap.UIDSet{set})
	if err != nil {
		return nil, err
	}
	filtered := make([]uint32, 0, min(len(uids), limit))
	for _, uid := range uids {
		if uid > after {
			filtered = append(filtered, uid)
		}
		if len(filtered) == limit {
			break
		}
	}
	return filtered, nil
}

// FetchFlags читает FLAGS выбранных UID без изменения ящика.
func (c *Client) FetchFlags(ctx context.Context, uids []uint32) (map[uint32][]string, error) {
	out := make(map[uint32][]string, len(uids))
	if len(uids) == 0 {
		return out, nil
	}
	if err := c.requireSelected(ctx); err != nil {
		return nil, err
	}

	var messages []*imapclient.FetchMessageBuffer
	if err := c.withCommand(ctx, func() error {
		collected, err := c.client.Fetch(uidSet(uids), &goimap.FetchOptions{
			UID:   true,
			Flags: true,
		}).Collect()
		if err != nil {
			return err
		}
		messages = collected
		return nil
	}); err != nil {
		return nil, err
	}
	for _, msg := range messages {
		if msg == nil {
			continue
		}
		out[uint32(msg.UID)] = flagNames(msg.Flags)
	}
	return out, nil
}

// Fetch читает RFC822.SIZE и тело через BODY.PEEK, не выставляя \Seen.
func (c *Client) Fetch(ctx context.Context, uid uint32) (domain.RawMessage, error) {
	if err := c.requireSelected(ctx); err != nil {
		return domain.RawMessage{}, err
	}

	meta, err := c.fetchMeta(ctx, uid)
	if err != nil {
		return domain.RawMessage{}, err
	}
	raw := domain.RawMessage{
		UID:          uid,
		Size:         meta.RFC822Size,
		SizeKnown:    meta.RFC822Size > 0,
		InternalDate: meta.InternalDate,
		Flags:        flagNames(meta.Flags),
	}
	if raw.SizeKnown && raw.Size > domain.MaxMessageBytes {
		return raw, domain.E(domain.CodeTooLarge, fmt.Errorf("rfc822.size %d", raw.Size))
	}

	body, err := c.fetchBody(ctx, uid)
	if err != nil {
		return raw, err
	}
	if len(body) > domain.MaxMessageBytes {
		raw.Body = nil
		return raw, domain.E(domain.CodeTooLarge, fmt.Errorf("peeked body exceeds limit"))
	}
	raw.Body = body
	return raw, nil
}

// Close завершает сессию без CLOSE/EXPUNGE.
func (c *Client) Close() error {
	c.mu.Lock()
	client := c.client
	c.client = nil
	c.uidValidity = 0
	c.uidNext = 0
	c.mu.Unlock()
	if client == nil {
		return nil
	}
	_ = client.Logout().Wait()
	return client.Close()
}

func (c *Client) fetchMeta(ctx context.Context, uid uint32) (*imapclient.FetchMessageBuffer, error) {
	var messages []*imapclient.FetchMessageBuffer
	if err := c.withCommand(ctx, func() error {
		collected, err := c.client.Fetch(goimap.UIDSetNum(goimap.UID(uid)), &goimap.FetchOptions{
			UID:          true,
			Flags:        true,
			InternalDate: true,
			RFC822Size:   true,
		}).Collect()
		if err != nil {
			return err
		}
		messages = collected
		return nil
	}); err != nil {
		return nil, err
	}
	if len(messages) == 0 || messages[0] == nil {
		return nil, domain.E(domain.CodeMalformed, fmt.Errorf("uid %d not found", uid))
	}
	return messages[0], nil
}

func (c *Client) fetchBody(ctx context.Context, uid uint32) ([]byte, error) {
	var messages []*imapclient.FetchMessageBuffer
	if err := c.withCommand(ctx, func() error {
		collected, err := c.client.Fetch(goimap.UIDSetNum(goimap.UID(uid)), &goimap.FetchOptions{
			UID: true,
			BodySection: []*goimap.FetchItemBodySection{{
				Peek: true, // BODY.PEEK не ставит \Seen
				Partial: &goimap.SectionPartial{
					Offset: 0,
					Size:   int64(domain.MaxMessageBytes) + 1,
				},
			}},
		}).Collect()
		if err != nil {
			return err
		}
		messages = collected
		return nil
	}); err != nil {
		return nil, err
	}
	if len(messages) == 0 || messages[0] == nil || len(messages[0].BodySection) == 0 {
		return nil, domain.E(domain.CodeMalformed, fmt.Errorf("uid %d has no body", uid))
	}
	return bytes.Clone(messages[0].BodySection[0].Bytes), nil
}

func (c *Client) searchUIDs(ctx context.Context, uidSets []goimap.UIDSet) ([]uint32, error) {
	if err := c.requireSelected(ctx); err != nil {
		return nil, err
	}
	var found []goimap.UID
	if err := c.withCommand(ctx, func() error {
		data, err := c.client.UIDSearch(&goimap.SearchCriteria{UID: uidSets}, nil).Wait()
		if err != nil {
			return err
		}
		found = data.AllUIDs()
		return nil
	}); err != nil {
		return nil, err
	}
	uids := make([]uint32, 0, len(found))
	for _, uid := range found {
		uids = append(uids, uint32(uid))
	}
	slices.Sort(uids)
	return uids, nil
}

func (c *Client) requireSelected(ctx context.Context) error {
	if err := c.ensureSession(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	selected := c.uidValidity != 0
	c.mu.Unlock()
	if selected {
		return nil
	}
	_, _, err := c.OpenReadOnly(ctx, domain.FolderINBOX)
	return err
}

func (c *Client) ensureSession(ctx context.Context) error {
	if err := ctxError(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	ready := c.client != nil
	c.mu.Unlock()
	if ready {
		return nil
	}
	return c.connect(ctx)
}

func (c *Client) connect(ctx context.Context) error {
	connectCtx, cancel := context.WithTimeoutCause(ctx, domain.ConnectTimeout, domain.E(domain.CodeTimeout, context.DeadlineExceeded))
	defer cancel()

	tlsConfig := c.tlsConfig
	if tlsConfig == nil {
		tlsConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: c.cfg.Profile.Host,
		}
	} else {
		tlsConfig = tlsConfig.Clone()
		if tlsConfig.ServerName == "" {
			tlsConfig.ServerName = c.cfg.Profile.Host
		}
		if tlsConfig.MinVersion == 0 {
			tlsConfig.MinVersion = tls.VersionTLS12
		}
	}

	dialer := net.Dialer{Timeout: domain.ConnectTimeout}
	rawConn, err := dialer.DialContext(connectCtx, "tcp", c.cfg.Profile.Addr())
	if err != nil {
		return classify(err)
	}

	tlsConn := tls.Client(rawConn, tlsConfig)
	if deadline, ok := connectCtx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	}
	if err := tlsConn.HandshakeContext(connectCtx); err != nil {
		_ = rawConn.Close()
		return classify(err)
	}
	_ = tlsConn.SetDeadline(time.Time{})

	client := imapclient.New(tlsConn, &imapclient.Options{
		TLSConfig:   tlsConfig,
		DebugWriter: nil, // wire-лог запрещён: в нём бывают логин и пароль
	})
	if err := c.waitGreeting(connectCtx, client); err != nil {
		_ = client.Close()
		return err
	}

	loginErr := c.runCommand(connectCtx, client, func() error {
		return client.Login(c.cfg.Profile.Login, c.cfg.Password).Wait()
	})
	if loginErr != nil {
		_ = client.Close()
		return classify(loginErr)
	}

	c.mu.Lock()
	c.client = client
	c.mu.Unlock()
	return nil
}

func (c *Client) waitGreeting(ctx context.Context, client *imapclient.Client) error {
	done := make(chan error, 1)
	go func() {
		done <- client.WaitGreeting()
	}()
	stop := context.AfterFunc(ctx, func() {
		_ = client.Close()
	})
	defer stop()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			return ctxError(ctx)
		}
		return classify(err)
	case <-ctx.Done():
		_ = client.Close()
		<-done
		return ctxError(ctx)
	}
}

func (c *Client) withCommand(ctx context.Context, fn func() error) error {
	if err := ctxError(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	client := c.client
	c.mu.Unlock()
	if client == nil {
		return domain.E(domain.CodeNetwork, fmt.Errorf("imap session is closed"))
	}
	cmdCtx, cancel := context.WithTimeoutCause(ctx, domain.CommandTimeout, domain.E(domain.CodeTimeout, context.DeadlineExceeded))
	defer cancel()
	return classify(c.runCommand(cmdCtx, client, fn))
}

func (c *Client) runCommand(ctx context.Context, client *imapclient.Client, fn func() error) error {
	done := make(chan error, 1)
	go func() {
		done <- fn()
	}()
	stop := context.AfterFunc(ctx, func() {
		_ = client.Close()
	})
	defer stop()
	select {
	case err := <-done:
		if ctx.Err() != nil {
			c.dropClient(client)
			return ctxError(ctx)
		}
		return err
	case <-ctx.Done():
		_ = client.Close()
		<-done
		c.dropClient(client)
		return ctxError(ctx)
	}
}

func (c *Client) dropClient(client *imapclient.Client) {
	c.mu.Lock()
	if c.client == client {
		c.client = nil
		c.uidValidity = 0
	}
	c.mu.Unlock()
}

func capNames(set goimap.CapSet) []string {
	names := make([]string, 0, len(set))
	for cap := range set {
		names = append(names, string(cap))
	}
	slices.Sort(names)
	return names
}

func flagNames(flags []goimap.Flag) []string {
	names := make([]string, 0, len(flags))
	for _, flag := range flags {
		names = append(names, string(flag))
	}
	slices.Sort(names)
	return names
}

func uidSet(uids []uint32) goimap.UIDSet {
	converted := make([]goimap.UID, 0, len(uids))
	for _, uid := range uids {
		converted = append(converted, goimap.UID(uid))
	}
	return goimap.UIDSetNum(converted...)
}
