package email

import "strings"

// The limit of an account's own server on an email with attachments (ADR
// 0085), under MaxAttachmentsSize: Outlook only. Microsoft Graph takes the
// whole message, attachments included, in one sendMail request, as MIME in
// base64, and carries a message that way only up to its direct-send limit.
// Kleia checks an estimate before the approval, from the files' sizes, and
// the Outlook adapter checks the real request again before it sends.

// MaxSendMailRequest is the largest body of a sendMail request of Microsoft
// Graph Kleia sends: the MIME message in base64, 3 MiB. The files it
// carries weigh at most about 0.55 of it (base64 twice, and the line
// breaks of the first: ~1.6 MiB), less the text and the headers.
const MaxSendMailRequest int64 = 3 << 20

// Margins of the estimate of a sendMail request, over the attachments:
// the headers and the text of the email (an email whose text is longer is
// refused by the adapter, before anything is sent), and the headers of one
// attachment's part (its name, up to 255 octets, RFC 2231 encoded).
const (
	messageMargin int64 = 64 << 10
	partMargin    int64 = 1 << 10
)

// mimeLine is the length of a line of base64 in a MIME part, without its
// CRLF (RFC 2045 §6.8).
const mimeLine = 76

// requestLimit is the limit of an account kind on the email carrying
// attachments, as sendMailEstimate measures it; 0 when the kind has none
// but MaxAttachmentsSize. Prepare checks it.
func requestLimit(kind string) int64 {
	if kind == KindOutlook {
		return MaxSendMailRequest
	}
	return 0
}

// attachmentsLimit is the limit of an account kind on its attachments in
// the unit of MaxAttachmentsSize: their encoded size (base64 without line
// breaks), all together. The approval tells it in the detail
// DetailAttachmentsLimit (E46-3). Without a request limit of its own, it is
// MaxAttachmentsSize; otherwise the largest encoded size of one file whose
// sendMailEstimate is within requestLimit (maxEncodedPart): several files
// take one partMargin each and are refused a little sooner.
func attachmentsLimit(kind string) int64 {
	limit := requestLimit(kind)
	if limit == 0 {
		return MaxAttachmentsSize
	}
	return min(maxEncodedPart(limit), MaxAttachmentsSize)
}

// maxEncodedPart inverts sendMailEstimate for one file: the largest encoded
// size e (a multiple of 4, as encodedSize gives) such that a request of one
// part of e is within limit. The request is the MIME in base64, so the MIME
// is at most 3*floor(limit/4) bytes; less the margins, the part may use
// budget bytes, as e plus its CRLFs, 2*ceil(e/76). e is under
// budget*76/78, the line breaks taking at least 2 of every 78 bytes; the
// loop steps down the few bytes the rounding of ceil adds.
func maxEncodedPart(limit int64) int64 {
	budget := limit/4*3 - messageMargin - partMargin
	e := budget * mimeLine / (mimeLine + 2) / 4 * 4
	for e > 0 && e+2*((e+mimeLine-1)/mimeLine) > budget {
		e -= 4
	}
	return e
}

// sendMailEstimate is the size of the sendMail request of an email whose
// attachments weigh sizes (the files' own bytes), never under the real
// one when the text and the headers fit in their margins: the MIME message
// (the margins, then each file in base64 in lines of 76 characters and
// CRLF), in base64 again.
func sendMailEstimate(sizes []int64) int64 {
	mimeSize := messageMargin
	for _, n := range sizes {
		encoded := encodedSize(n)
		lines := (encoded + mimeLine - 1) / mimeLine
		mimeSize += partMargin + encoded + 2*lines
	}
	return encodedSize(mimeSize)
}

// checkAccountLimit refuses attachments of sizes over the limit of an
// account of kind.
func checkAccountLimit(kind string, sizes []int64) error {
	limit := requestLimit(kind)
	if limit == 0 {
		return nil
	}
	if size := sendMailEstimate(sizes); size > limit {
		return &attachmentError{err: ErrAttachmentsTooLargeForAccount, size: size, limit: limit}
	}
	return nil
}

// stagedKinds are the kinds whose app attaches a file from a copy staged
// under its own name, one folder per email (mailapp): two files of one name
// cannot both be staged.
var stagedKinds = map[string]bool{KindAppleMail: true, KindOutlookClassic: true}

// checkNames refuses, for a kind that stages its attachments, two files of
// names the file system may not tell apart (compared without case).
func checkNames(kind string, names []string) error {
	if !stagedKinds[kind] {
		return nil
	}
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		key := strings.ToLower(n)
		if seen[key] {
			return &attachmentError{err: ErrAttachmentNameTaken, name: n}
		}
		seen[key] = true
	}
	return nil
}

// TooLargeForAccount is the refusal of an adapter whose request, of size
// bytes, is over the limit of its server: ErrAttachmentsTooLargeForAccount,
// with its code's size and limit. Nothing was sent.
func TooLargeForAccount(size, limit int64) error {
	return &attachmentError{err: ErrAttachmentsTooLargeForAccount, size: size, limit: limit}
}
