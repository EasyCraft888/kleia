package pandoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

const (
	rightsEntry     = "META-INF/rights.xml"
	encryptionEntry = "META-INF/encryption.xml"
	// maxManifest bounds what is read of the encryption manifest.
	maxManifest = 1 << 20
)

// obfuscations are the algorithms of font obfuscation (IDPF, Adobe): they
// protect a font, not the book.
var obfuscations = map[string]bool{
	"http://www.idpf.org/2008/embedding": true,
	"http://ns.adobe.com/pdf/enc#RC":     true,
}

// fonts are the extensions of the font files of a book.
var fonts = map[string]bool{".ttf": true, ".otf": true, ".woff": true, ".woff2": true, ".eot": true}

// encryption is the part of an EPUB's encryption manifest read: what is
// encrypted, and how.
type encryption struct {
	Data []struct {
		Method struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"EncryptionMethod"`
		Reference struct {
			URI string `xml:"URI,attr"`
		} `xml:"CipherData>CipherReference"`
	} `xml:"EncryptedData"`
}

// Protected checks the zip directory of an EPUB, never its chapters: a
// book with a rights manifest (META-INF/rights.xml), or whose encryption
// manifest encrypts anything but its fonts, is protected by DRM:
// ports.ErrDocumentEncrypted. Data that is not a zip is
// ports.ErrDocumentUnreadable.
func Protected(data []byte) error {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("pandoc: not an EPUB: %w", ports.ErrDocumentUnreadable)
	}
	for _, f := range r.File {
		switch f.Name {
		case rightsEntry:
			return fmt.Errorf("pandoc: rights manifest: %w", ports.ErrDocumentEncrypted)
		case encryptionEntry:
			encrypted, err := encryptsContent(f)
			if err != nil {
				return err
			}
			if encrypted {
				return fmt.Errorf("pandoc: content encrypted: %w", ports.ErrDocumentEncrypted)
			}
		}
	}
	return nil
}

// encryptsContent tells whether an encryption manifest encrypts a file
// other than a font.
func encryptsContent(f *zip.File) (bool, error) {
	rc, err := f.Open()
	if err != nil {
		return false, fmt.Errorf("pandoc: encryption manifest: %w", ports.ErrDocumentUnreadable)
	}
	defer func() { _ = rc.Close() }()
	var m encryption
	if err := xml.NewDecoder(io.LimitReader(rc, maxManifest)).Decode(&m); err != nil {
		return false, fmt.Errorf("pandoc: encryption manifest: %w", ports.ErrDocumentUnreadable)
	}
	for _, d := range m.Data {
		font := fonts[strings.ToLower(path.Ext(d.Reference.URI))]
		if !obfuscations[d.Method.Algorithm] && !font {
			return true, nil
		}
	}
	return false, nil
}
