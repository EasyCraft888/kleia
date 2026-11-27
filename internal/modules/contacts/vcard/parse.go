package vcard

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"

	govcard "github.com/emersion/go-vcard"
)

// maxLine bounds one line of a .vcf file (an inline photo, unfolded).
const maxLine = 4 << 20

// Block is one card of a stream: the card, its position among the cards
// of the stream (counting those that did not parse), and the digest of its
// text, which changes when the card does.
type Block struct {
	Card   govcard.Card
	Index  int
	Digest string
}

// Parse reads every card of r, each on its own: a card that does not
// parse (no END, a broken line…) is skipped and counted, never the end of
// the stream. Text out of a card is ignored; a stream that holds text but
// no card counts one card skipped. Only a failure to read r is an error.
func Parse(r io.Reader) ([]Block, int, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	var (
		out      []Block
		skipped  int
		index    int
		cur      *bytes.Buffer
		anyText  bool
		anyBlock bool
	)
	flush := func(complete bool) {
		if cur == nil {
			return
		}
		raw := cur.Bytes()
		cur = nil
		i := index
		index++
		if !complete {
			skipped++
			return
		}
		card, err := govcard.NewDecoder(bytes.NewReader(raw)).Decode()
		if err != nil || len(card) == 0 {
			skipped++
			return
		}
		sum := sha256.Sum256(raw)
		out = append(out, Block{Card: card, Index: i, Digest: hex.EncodeToString(sum[:8])})
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.EqualFold(trimmed, "BEGIN:VCARD"):
			flush(false) // a card left open
			anyBlock = true
			cur = &bytes.Buffer{}
			cur.WriteString("BEGIN:VCARD\r\n")
		case cur != nil && strings.EqualFold(trimmed, "END:VCARD"):
			cur.WriteString("END:VCARD\r\n")
			flush(true)
		case cur != nil:
			cur.WriteString(line)
			cur.WriteString("\r\n")
		case trimmed != "":
			anyText = true
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			flush(false)
			return out, skipped, nil
		}
		return nil, 0, fmt.Errorf("vcard: %w", err)
	}
	flush(false)
	if anyText && !anyBlock {
		skipped++
	}
	return out, skipped, nil
}
