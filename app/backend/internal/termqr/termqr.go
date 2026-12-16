// Package termqr renders compact UTF-8 terminal QR codes using Unicode
// half-block characters without CGO or ANSI color escapes.
package termqr

import (
	"errors"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

const quietZoneModules = 2

// RenderUTF8 encodes content into a compact QR code (Low error recovery,
// 2-module light quiet zone) packed two vertical modules per line using UTF-8
// half-block characters ('▀', '▄', '█', ' '). Light modules render as
// foreground ink and dark modules as background so phone cameras scan reliably
// on dark terminals.
func RenderUTF8(content string) (string, error) {
	if content == "" {
		return "", errors.New("termqr: content must not be empty")
	}
	q, err := qrcode.New(content, qrcode.Low)
	if err != nil {
		return "", err
	}
	q.DisableBorder = true
	bits := q.Bitmap()
	if len(bits) == 0 {
		return "", errors.New("termqr: generated empty QR matrix")
	}

	height := len(bits)
	width := len(bits[0])
	totalH := height + 2*quietZoneModules
	totalW := width + 2*quietZoneModules

	isLight := func(y, x int) bool {
		if y < 0 || y >= totalH || x < 0 || x >= totalW {
			return false
		}
		my := y - quietZoneModules
		mx := x - quietZoneModules
		if my < 0 || my >= height || mx < 0 || mx >= len(bits[my]) {
			return true
		}
		return !bits[my][mx]
	}

	var b strings.Builder
	for y := 0; y < totalH; y += 2 {
		if y > 0 {
			b.WriteByte('\n')
		}
		for x := 0; x < totalW; x++ {
			top := isLight(y, x)
			bot := isLight(y+1, x)
			switch {
			case top && bot:
				b.WriteRune('█')
			case top && !bot:
				b.WriteRune('▀')
			case !top && bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
	}
	return b.String(), nil
}
