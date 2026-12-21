package instance

import (
	"encoding/binary"
	"fmt"
)

// maxStickerSize is the largest sticker accepted. WhatsApp recommends up to 100 KB for static
// and 500 KB for animated stickers; bigger ones may not show on every phone.
const maxStickerSize = 1 << 20

// webpInfo is what a sticker needs from its WebP header.
type webpInfo struct {
	width, height uint32
	animated      bool
}

// parseWebP reads the size of a WebP image and whether it is animated, from its first chunk:
// "VP8 " (lossy), "VP8L" (lossless) or "VP8X" (extended: animation, transparency).
func parseWebP(b []byte) (webpInfo, error) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return webpInfo{}, fmt.Errorf("%w: stickers must be WebP images", ErrInvalidMedia)
	}
	var w webpInfo
	switch string(b[12:16]) {
	case "VP8X":
		w.animated = b[20]&0x02 != 0
		w.width = 1 + (uint32(b[24]) | uint32(b[25])<<8 | uint32(b[26])<<16)
		w.height = 1 + (uint32(b[27]) | uint32(b[28])<<8 | uint32(b[29])<<16)
	case "VP8L":
		if b[20] != 0x2f {
			return webpInfo{}, fmt.Errorf("%w: the WebP image is damaged", ErrInvalidMedia)
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		w.width = 1 + bits&0x3fff
		w.height = 1 + (bits>>14)&0x3fff
	case "VP8 ":
		if b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return webpInfo{}, fmt.Errorf("%w: the WebP image is damaged", ErrInvalidMedia)
		}
		w.width = uint32(binary.LittleEndian.Uint16(b[26:28])) & 0x3fff
		w.height = uint32(binary.LittleEndian.Uint16(b[28:30])) & 0x3fff
	default:
		return webpInfo{}, fmt.Errorf("%w: the WebP image is damaged", ErrInvalidMedia)
	}
	return w, nil
}
