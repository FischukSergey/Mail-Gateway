package checkpoint

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mail-gateway/internal/domain"
)

func TestSaveLoadRoundTripAndPermissions(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "cursor.state")
	store := New(path)
	want := domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "abc",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     42,
	}
	if err := store.Save(context.Background(), want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %o", info.Mode().Perm())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "user@") || strings.Contains(string(raw), "login") {
		t.Fatalf("state leaked login: %s", raw)
	}

	got, found, err := store.Load(context.Background())
	if err != nil || !found {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if got != want {
		t.Fatalf("got %+v", got)
	}
}

func TestLoadMissingFileIsFirstRun(t *testing.T) {
	t.Parallel()

	store := New(filepath.Join(t.TempDir(), "missing.state"))
	_, found, err := store.Load(context.Background())
	if err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestSaveFailureDoesNotReplaceExistingFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "cursor.state")
	store := New(path)
	original := domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "abc",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     1,
	}
	if err := store.Save(context.Background(), original); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	err := store.Save(context.Background(), domain.Checkpoint{
		Version:     domain.CheckpointVersion,
		Account:     "abc",
		Folder:      domain.FolderINBOX,
		UIDValidity: 7,
		LastUID:     2,
	})
	if domain.CodeOf(err) != domain.CodeStateIO {
		t.Fatalf("code = %s err=%v", domain.CodeOf(err), err)
	}
	got, found, loadErr := store.Load(context.Background())
	if loadErr != nil || !found || got.LastUID != 1 {
		t.Fatalf("old state lost: %+v found=%v err=%v", got, found, loadErr)
	}
}
