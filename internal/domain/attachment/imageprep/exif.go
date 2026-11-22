package imageprep

import "encoding/binary"

// Bounds of the EXIF orientation parser: it reads the segments before the
// image data only, and a bounded number of them and of IFD entries.
const (
	maxSegments = 32
	maxEntries  = 512
	tagOrient   = 0x0112
	typeShort   = 3
)

// Orientation returns the EXIF orientation of a JPEG (1 to 8), 1 when it
// has none or it cannot be read. Only the first IFD of an APP1 "Exif"
// segment is read; every offset is checked against the data, so a hostile
// header cannot make it read out of bounds.
func Orientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	pos := 2
	for range maxSegments {
		if pos+4 > len(data) || data[pos] != 0xff {
			return 1
		}
		marker := data[pos+1]
		if marker == 0xda || marker == 0xd9 { // start of scan, end of image
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if size < 2 || pos+2+size > len(data) {
			return 1
		}
		body := data[pos+4 : pos+2+size]
		if marker == 0xe1 && len(body) > 6 && string(body[:6]) == "Exif\x00\x00" {
			return tiffOrientation(body[6:])
		}
		pos += 2 + size
	}
	return 1
}

// tiffOrientation reads the orientation tag of the first IFD of a TIFF
// header.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	ifd := int(order.Uint32(tiff[4:8]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 1
	}
	count := int(order.Uint16(tiff[ifd : ifd+2]))
	for i := range min(count, maxEntries) {
		e := ifd + 2 + 12*i
		if e+12 > len(tiff) {
			return 1
		}
		if order.Uint16(tiff[e:e+2]) != tagOrient {
			continue
		}
		if order.Uint16(tiff[e+2:e+4]) != typeShort {
			return 1
		}
		if v := int(order.Uint16(tiff[e+8 : e+10])); v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}
