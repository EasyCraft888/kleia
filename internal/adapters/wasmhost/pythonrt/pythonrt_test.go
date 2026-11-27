package pythonrt_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wasmhost/pythonrt"
)

func TestArchiveMatchesItsPin(t *testing.T) {
	data, pin, err := pythonrt.Archive()
	if err != nil {
		t.Fatalf("Archive: %v (run task python:runtime)", err)
	}
	if int64(len(data)) != pin.Size || pin.Version == "" || pin.URL == "" {
		t.Fatalf("archive of %d bytes, pin %+v", len(data), pin)
	}
}

func TestVerifyRefusesAnotherArchive(t *testing.T) {
	data := []byte("python")
	sum := sha256.Sum256(data)
	good := pythonrt.Manifest{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	if err := pythonrt.Verify(data, good); err != nil {
		t.Fatalf("Verify of the pinned bytes: %v", err)
	}
	for name, m := range map[string]pythonrt.Manifest{
		"size":      {SHA256: good.SHA256, Size: 7},
		"sha256":    {SHA256: hex.EncodeToString(make([]byte, sha256.Size)), Size: good.Size},
		"bad pin":   {SHA256: "zz", Size: good.Size},
		"short pin": {SHA256: "abcd", Size: good.Size},
	} {
		if err := pythonrt.Verify(data, m); !errors.Is(err, pythonrt.ErrMismatch) {
			t.Errorf("%s: err = %v, want ErrMismatch", name, err)
		}
	}
}
