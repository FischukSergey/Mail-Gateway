package checkpoint

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMG002LockHelper(t *testing.T) {
	mode := os.Getenv("MG002_LOCK")
	if mode == "" {
		t.Skip()
	}
	path := os.Getenv("MG002_PATH")
	ready := os.Getenv("MG002_READY")
	switch mode {
	case "hold":
		release, err := Acquire(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ready, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Second)
		_ = release()
	case "try":
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, err := Acquire(ctx, path)
		if err == nil {
			t.Fatal("expected lock wait to stop")
		}
	default:
		t.Fatalf("unknown mode %s", mode)
	}
}

func TestMG002TwoProcessesShareLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cursor.state")
	ready := filepath.Join(dir, "ready")

	holder := exec.Command(os.Args[0], "-test.run=^TestMG002LockHelper$", "-test.v")
	holder.Env = append(os.Environ(), "MG002_LOCK=hold", "MG002_PATH="+path, "MG002_READY="+ready)
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = holder.Process.Kill()
		_, _ = holder.Process.Wait()
	})

	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("holder did not acquire lock")
		}
		time.Sleep(20 * time.Millisecond)
	}

	waiter := exec.Command(os.Args[0], "-test.run=^TestMG002LockHelper$", "-test.v")
	waiter.Env = append(os.Environ(), "MG002_LOCK=try", "MG002_PATH="+path)
	if out, err := waiter.CombinedOutput(); err != nil {
		t.Fatalf("waiter: %v out=%s", err, out)
	}

	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_, _ = holder.Process.Wait()

	release, err := Acquire(context.Background(), path)
	if err != nil {
		t.Fatalf("lock after crash: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(dir, "other.state")
	first, err := Acquire(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first() }()
	second, err := Acquire(context.Background(), other)
	if err != nil {
		t.Fatalf("independent path: %v", err)
	}
	if err := second(); err != nil {
		t.Fatal(err)
	}
}
