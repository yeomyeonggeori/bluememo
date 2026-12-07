package bluememo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeomyeonggeori/bluememo"
)

func TestAStoreKeepsItsFilesAtTheModeItWasGiven(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	store, errorValue := bluememo.Open(context.Background(), path, bluememo.Configuration{FileMode: 0o640})
	if errorValue != nil {
		t.Fatalf("open: %v", errorValue)
	}
	t.Cleanup(func() { store.Close() })
	if errorValue := store.Memorize(context.Background(), bluememo.Note{Body: "이샘플 parks on level 3."}); errorValue != nil {
		t.Fatalf("memorize: %v", errorValue)
	}

	for _, held := range []string{path, path + "-wal", path + "-shm"} {
		if mode := modeOf(t, held); mode != 0o640 {
			t.Fatalf("%s should be 0640, is %o", filepath.Base(held), mode)
		}
	}
}

func TestOpeningAgainGivesExistingFilesTheMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.db")
	first, errorValue := bluememo.Open(context.Background(), path, bluememo.Configuration{})
	if errorValue != nil {
		t.Fatalf("open: %v", errorValue)
	}
	if errorValue := first.Memorize(context.Background(), bluememo.Note{Body: "이샘플 parks on level 3."}); errorValue != nil {
		t.Fatalf("memorize: %v", errorValue)
	}
	if mode := modeOf(t, path); mode != 0o600 {
		t.Fatalf("a store opened without a mode should be private, is %o", mode)
	}

	second, errorValue := bluememo.Open(context.Background(), path, bluememo.Configuration{FileMode: 0o640})
	if errorValue != nil {
		t.Fatalf("open again: %v", errorValue)
	}
	t.Cleanup(func() { second.Close(); first.Close() })

	for _, held := range []string{path, path + "-wal", path + "-shm"} {
		if mode := modeOf(t, held); mode != 0o640 {
			t.Fatalf("%s should be 0640 after opening with that mode, is %o", filepath.Base(held), mode)
		}
	}
}

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	information, errorValue := os.Stat(path)
	if errorValue != nil {
		t.Fatalf("stat %s: %v", path, errorValue)
	}
	return information.Mode().Perm()
}
