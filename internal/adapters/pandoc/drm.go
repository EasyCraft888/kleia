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
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("pandoc: not an EPUB: %w", ports.ErrDocumentUnreadable)
	}
	for _, entry := range archive.File {
		switch entry.Name {
		case rightsEntry:
			return fmt.Errorf("pandoc: rights manifest: %w", ports.ErrDocumentEncrypted)
		case encryptionEntry:
			encrypted, err := encryptsContent(entry)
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
func encryptsContent(entry *zip.File) (bool, error) {
	reader, err := entry.Open()
	if err != nil {
		return false, fmt.Errorf("pandoc: encryption manifest: %w", ports.ErrDocumentUnreadable)
	}
	defer func() { _ = reader.Close() }()
	var manifest encryption
	if err := xml.NewDecoder(io.LimitReader(reader, maxManifest)).Decode(&manifest); err != nil {
		return false, fmt.Errorf("pandoc: encryption manifest: %w", ports.ErrDocumentUnreadable)
	}
	for _, encrypted := range manifest.Data {
		font := fonts[strings.ToLower(path.Ext(encrypted.Reference.URI))]
		if !obfuscations[encrypted.Method.Algorithm] && !font {
			return true, nil
		}
	}
	return false, nil
}
