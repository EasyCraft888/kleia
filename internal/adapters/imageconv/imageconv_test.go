package imageconv_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/imageconv"
	"github.com/easycraft/kleia/internal/ports"
)

// fakeSips writes a script that behaves as sips: it copies its input to
// the path after --out, or runs body instead.
func fakeSips(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	path := filepath.Join(t.TempDir(), "sips")
	script := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // G306: an executable test script
		t.Fatal(err)
	}
	return path
}

// copyOut is a sips that "converts" by copying: $4 is the input, $6 the
// output.
const copyOut = `cp "$4" "$6"`

func TestSipsConvertsThroughTheBinary(t *testing.T) {
	sips := imageconv.Sips{Path: fakeSips(t, copyOut)}
	got, err := sips.ToJPEG(context.Background(), []byte("jpeg bytes"))
	if err != nil || string(got) != "jpeg bytes" {
		t.Errorf("%q, %v", got, err)
	}
}

func TestSipsFailures(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat("e", 10<<10)
	_, err := (imageconv.Sips{Path: fakeSips(t, "printf '"+long+"' >&2; echo 'Error: cannot read photo' >&2; exit 3")}).ToJPEG(ctx, []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "Error: cannot read photo") || len(err.Error()) > 5<<10 {
		t.Errorf("a failing sips keeps the tail of its errors: %d bytes", len(fmt.Sprint(err)))
	}
	if _, err := (imageconv.Sips{Path: fakeSips(t, copyOut), MaxOutput: 4}).ToJPEG(ctx, []byte("too long")); err == nil {
		t.Error("an output over the bound")
	}
	if _, err := (imageconv.Sips{Path: fakeSips(t, "sleep 5"), Timeout: 50 * time.Millisecond}).ToJPEG(ctx, []byte("x")); err == nil {
		t.Error("a sips that hangs")
	}
	missing := imageconv.Sips{Path: filepath.Join(t.TempDir(), "none")}
	if _, err := missing.ToJPEG(ctx, []byte("x")); !errors.Is(err, ports.ErrConversionUnavailable) {
		t.Errorf("no binary: %v", err)
	}
	if _, err := (imageconv.Sips{Path: fakeSips(t, copyOut), TempDir: filepath.Join(t.TempDir(), "none")}).ToJPEG(ctx, []byte("x")); err == nil {
		t.Error("no temporary folder")
	}
	if _, err := (imageconv.Unavailable{}).ToJPEG(ctx, nil); !errors.Is(err, ports.ErrConversionUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
}

func TestNewPicksThePlatformsConverter(t *testing.T) {
	_, isSips := imageconv.New().(imageconv.Sips)
	if isSips != (runtime.GOOS == "darwin") {
		t.Errorf("%T on %s", imageconv.New(), runtime.GOOS)
	}
}

// The real sips, on macOS only: a JPEG (which sips reads like a HEIC)
// comes out a JPEG. No network.
func TestRealSips(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sips is a macOS binary")
	}
	if _, err := os.Stat(imageconv.SipsPath); err != nil {
		t.Skip("no sips")
	}
	var source bytes.Buffer
	if err := jpeg.Encode(&source, image.NewRGBA(image.Rect(0, 0, 8, 6)), nil); err != nil {
		t.Fatal(err)
	}
	got, err := imageconv.New().ToJPEG(context.Background(), source.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(got))
	if err != nil || config.Width != 8 || config.Height != 6 {
		t.Errorf("%+v, %v", config, err)
	}
}
