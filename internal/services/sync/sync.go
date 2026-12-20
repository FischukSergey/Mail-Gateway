package sync

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"mail-gateway/internal/domain"
	"mail-gateway/internal/parser/mime"
)

// Source — узкий порт ящика для выбора порции UID и чтения писем.
type Source interface {
	Probe(ctx context.Context) (domain.ProbeResult, error)
	OpenReadOnly(ctx context.Context, folder string) (uidValidity uint32, messages uint32, err error)
	ListRecentUIDs(ctx context.Context, limit int) ([]uint32, error)
	ListUIDs(ctx context.Context, after uint32, limit int) ([]uint32, error)
	Fetch(ctx context.Context, uid uint32) (domain.RawMessage, error)
	FetchFlags(ctx context.Context, uids []uint32) (map[uint32][]string, error)
}

// State — порт контрольной точки. Сервис не знает путь файла и формат хранения.
type State interface {
	Load(ctx context.Context) (domain.Checkpoint, bool, error)
	Save(ctx context.Context, cp domain.Checkpoint) error
}

// SampleResult — итог выборки без содержимого писем.
type SampleResult struct {
	Records        int
	FlagMismatches int
	Partial        bool
}

// DeltaResult — итог инкремента без содержимого писем.
type DeltaResult struct {
	Records        int
	FlagMismatches int
}

// Sample читает последние письма INBOX и пишет обезличенный JSONL.
// Битый UID не останавливает выборку, но помечает запуск как частичный.
func Sample(ctx context.Context, src Source, account string, stdout io.Writer) (SampleResult, error) {
	var result SampleResult
	if src == nil {
		return result, domain.E(domain.CodeSettings, fmt.Errorf("source is required"))
	}

	uidValidity, _, err := src.OpenReadOnly(ctx, domain.FolderINBOX)
	if err != nil {
		return result, err
	}
	uids, err := src.ListRecentUIDs(ctx, domain.BatchLimit)
	if err != nil {
		return result, err
	}

	before, err := src.FetchFlags(ctx, uids)
	if err != nil {
		return result, err
	}

	enc := json.NewEncoder(stdout)
	for _, uid := range uids {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		record, recErr := readRecord(ctx, src, account, uidValidity, uid)
		if recErr != nil && !isPartialFetch(recErr) {
			return result, recErr
		}
		if err := enc.Encode(record); err != nil {
			return result, domain.E(domain.CodeStateIO, err)
		}
		result.Records++
		if recErr != nil {
			result.Partial = true
		}
	}

	after, err := src.FetchFlags(ctx, uids)
	if err != nil {
		return result, err
	}
	result.FlagMismatches = countFlagMismatches(before, after, uids)
	if result.FlagMismatches > 0 {
		result.Partial = true
	}
	if result.Partial {
		return result, domain.E(domain.CodeMalformed, fmt.Errorf("sample finished with partial records"))
	}
	return result, nil
}

// Delta читает новые UID и фиксирует курсор только после успешной выдачи записи.
// Ошибка на UID останавливает запуск и не перескакивает курсор через сбой.
func Delta(ctx context.Context, src Source, state State, account string, stdout io.Writer) (DeltaResult, error) {
	var result DeltaResult
	if src == nil || state == nil {
		return result, domain.E(domain.CodeSettings, fmt.Errorf("source and state are required"))
	}

	saved, found, err := state.Load(ctx)
	if err != nil {
		return result, err
	}
	if found && saved.Account != account {
		return result, domain.E(domain.CodeSettings, fmt.Errorf("checkpoint belongs to another account"))
	}
	if found && saved.Folder != domain.FolderINBOX {
		return result, domain.E(domain.CodeSettings, fmt.Errorf("checkpoint belongs to another folder"))
	}

	uidValidity, _, err := src.OpenReadOnly(ctx, domain.FolderINBOX)
	if err != nil {
		return result, err
	}
	if found && saved.UIDValidity != uidValidity {
		// Старый файл сохраняем: владелец продолжает с новым --state.
		return result, domain.E(domain.CodeEpochChanged, fmt.Errorf("uidvalidity changed"))
	}

	var uids []uint32
	if found {
		uids, err = src.ListUIDs(ctx, saved.LastUID, domain.BatchLimit)
	} else {
		uids, err = src.ListRecentUIDs(ctx, domain.BatchLimit)
	}
	if err != nil {
		return result, err
	}
	if found {
		uids = dropCommitted(uids, saved.LastUID)
	}

	before, err := src.FetchFlags(ctx, uids)
	if err != nil {
		return result, err
	}

	enc := json.NewEncoder(stdout)
	lastUID := uint32(0)
	if found {
		lastUID = saved.LastUID
	}
	for _, uid := range uids {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		record, recErr := readRecord(ctx, src, account, uidValidity, uid)
		if recErr != nil {
			return result, recErr
		}
		if err := enc.Encode(record); err != nil {
			return result, domain.E(domain.CodeStateIO, err)
		}
		result.Records++
		// Курсор двигается только после успешной выдачи: повтор сохранит тот же ключ.
		if err := state.Save(ctx, domain.Checkpoint{
			Version:     domain.CheckpointVersion,
			Account:     account,
			Folder:      domain.FolderINBOX,
			UIDValidity: uidValidity,
			LastUID:     uid,
		}); err != nil {
			return result, err
		}
		lastUID = uid
	}

	if !found && result.Records == 0 {
		if err := state.Save(ctx, domain.Checkpoint{
			Version:     domain.CheckpointVersion,
			Account:     account,
			Folder:      domain.FolderINBOX,
			UIDValidity: uidValidity,
			LastUID:     lastUID,
		}); err != nil {
			return result, err
		}
	}

	after, err := src.FetchFlags(ctx, uids)
	if err != nil {
		return result, err
	}
	result.FlagMismatches = countFlagMismatches(before, after, uids)
	if result.FlagMismatches > 0 {
		return result, domain.E(domain.CodeMalformed, fmt.Errorf("flags changed"))
	}
	return result, nil
}

func dropCommitted(uids []uint32, lastUID uint32) []uint32 {
	filtered := make([]uint32, 0, len(uids))
	for _, uid := range uids {
		if uid > lastUID {
			filtered = append(filtered, uid)
		}
	}
	return filtered
}

func readRecord(ctx context.Context, src Source, account string, uidValidity, uid uint32) (domain.Record, error) {
	base := domain.Message{
		Account:     account,
		Folder:      domain.FolderINBOX,
		UIDValidity: uidValidity,
		UID:         uid,
		Status:      domain.StatusOK,
	}

	raw, err := src.Fetch(ctx, uid)
	if err != nil {
		base.Status = statusOf(err)
		return base.Anonymized(), err
	}

	msg, parseErr := mime.Parse(bytes.NewReader(raw.Body), mime.Envelope{
		Account:      account,
		Folder:       domain.FolderINBOX,
		UIDValidity:  uidValidity,
		UID:          uid,
		InternalDate: raw.InternalDate,
	})
	if parseErr != nil {
		if msg.Status == "" {
			msg.Status = statusOf(parseErr)
		}
		msg.Account = account
		msg.Folder = domain.FolderINBOX
		msg.UIDValidity = uidValidity
		msg.UID = uid
		return msg.Anonymized(), parseErr
	}
	return msg.Anonymized(), nil
}

func isPartialFetch(err error) bool {
	switch domain.CodeOf(err) {
	case domain.CodeMalformed, domain.CodeTooLarge:
		return true
	default:
		return false
	}
}

func statusOf(err error) string {
	if domain.CodeOf(err) == domain.CodeTooLarge {
		return domain.StatusTooLarge
	}
	return domain.StatusMalformed
}

func countFlagMismatches(before, after map[uint32][]string, uids []uint32) int {
	mismatches := 0
	for _, uid := range uids {
		if !slices.Equal(before[uid], after[uid]) {
			mismatches++
		}
	}
	return mismatches
}
