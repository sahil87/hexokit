// Package icontint colorizes the grayscale HexoKit logo assets with the
// per-instance accent color ("host color"), so the PWA Dock/Cmd-Tab icon and
// the tab favicon visually distinguish HexoKit instances. Go stdlib only
// (image, image/png, image/color) — the logo being grayscale makes the tint a
// pure luminance→accent ramp; sharp stays build-time-only.
package icontint

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"hexokit/internal/validate"
)

// hostHexByCell mirrors configs/host-colors.json. Host identity colors are
// fixed values: the Dock icon and favicon use the same hex as every square.
var hostHexByCell = map[string]string{
	"red-1": "#fdc2a5", "red-2": "#fd8079", "red-3": "#da534f", "red-4": "#b02a2d",
	"orange-1": "#fec674", "orange-2": "#fa8927", "orange-3": "#ca6800", "orange-4": "#954d0c",
	"amber-1": "#e4d530", "amber-2": "#d5a21b", "amber-3": "#a87f09", "amber-4": "#7e5e02",
	"lime-1": "#90ec7e", "lime-2": "#9eb919", "lime-3": "#7c9206", "lime-4": "#5b6c00",
	"green-1": "#40f3b0", "green-2": "#47c86e", "green-3": "#03a14a", "green-4": "#107737",
	"teal-1": "#02f1d9", "teal-2": "#22c4b5", "teal-3": "#0e9b8f", "teal-4": "#04736a",
	"cyan-1": "#0fecff", "cyan-2": "#23bedc", "cyan-3": "#0f96ae", "cyan-4": "#056f82",
	"blue-1": "#92ddfe", "blue-2": "#61b0fe", "blue-3": "#1289e7", "blue-4": "#0765ae",
	"violet-1": "#bcd1fe", "violet-2": "#98a2fd", "violet-3": "#7177ea", "violet-4": "#5152c1",
	"purple-1": "#dfc3ff", "purple-2": "#c38efc", "purple-3": "#9e66d7", "purple-4": "#7a41af",
	"magenta-1": "#feb6eb", "magenta-2": "#ea7dd5", "magenta-3": "#c158ae", "magenta-4": "#9a3289",
	"rose-1": "#ffbcc9", "rose-2": "#fc7a9d", "rose-3": "#d55078", "rose-4": "#ac2856",
	"slate-1": "#c7d2de", "slate-2": "#a2acb7", "slate-3": "#7d8792", "slate-4": "#5b646f",
}

var hostAliasHue = map[string]string{
	"1": "red", "red": "red",
	"1+3": "orange", "orange": "orange",
	"3": "amber", "amber": "amber",
	"1+2": "lime", "olive": "lime", "lime": "lime",
	"2": "green", "green": "green",
	"6": "teal", "teal": "teal",
	"cyan": "cyan",
	"4":    "blue", "blue": "blue",
	"4+5": "violet", "violet": "violet",
	"1+4": "purple", "purple": "purple",
	"5": "magenta", "magenta": "magenta",
	"rose": "rose",
	"3+4":  "slate", "slate": "slate",
}

// Resolve maps a fixed cell or legacy alias to its pinned hex. The canonical
// return preserves the normalized stored descriptor for stable cache keys.
func Resolve(descriptor string) (hex string, canonical string, ok bool) {
	normalized, valid := validate.NormalizeHostColorValue(descriptor)
	if !valid {
		return "", "", false
	}
	if hex, owned := hostHexByCell[normalized]; owned {
		return hex, normalized, true
	}
	alias := normalized
	step := 3
	if strings.HasSuffix(alias, "-light") {
		alias = strings.TrimSuffix(alias, "-light")
		step = 2
	} else if strings.HasSuffix(alias, "-dark") {
		alias = strings.TrimSuffix(alias, "-dark")
		step = 4
	}
	hue, owned := hostAliasHue[alias]
	if !owned {
		return "", "", false
	}
	hex, owned = hostHexByCell[fmt.Sprintf("%s-%d", hue, step)]
	if !owned {
		return "", "", false
	}
	return hex, normalized, true
}

// Colorize ramp ("A — colorized logo"): each pixel's luminance picks a point
// on a black→accent ramp. Pixels at/below backgroundLumaCeil (the icon's
// #0f1117 background, luma ≈ 17) are left untouched so the background stays
// dark; brighter pixels render as the accent scaled by luma/peakLuma, so the
// logo's brightest gray #b4b4b4 (luma 180) maps to the accent hex itself and
// darker grays to proportionally darker accent.
const (
	backgroundLumaCeil = 24
	peakLuma           = 180
)

// rgb is an 8-bit sRGB triple (the accent color, parsed once per tint).
type rgb struct{ r, g, b uint8 }

// parseHex parses a "#rrggbb" hex color.
func parseHex(hex string) (rgb, error) {
	var c rgb
	if len(hex) != 7 || hex[0] != '#' {
		return c, fmt.Errorf("icontint: malformed hex color %q", hex)
	}
	if _, err := fmt.Sscanf(hex[1:], "%02x%02x%02x", &c.r, &c.g, &c.b); err != nil {
		return c, fmt.Errorf("icontint: malformed hex color %q", hex)
	}
	return c, nil
}

// luma returns the BT.601 luminance of an 8-bit sRGB triple, rounded.
func luma(r, g, b uint8) int {
	return (299*int(r) + 587*int(g) + 114*int(b) + 500) / 1000
}

// rampChannel scales one accent channel by y/peakLuma with round-to-nearest
// integer math (deterministic — no float rounding at .5 boundaries), clamped
// to 255 for the few anti-aliased pixels brighter than the peak gray.
func rampChannel(accent uint8, y int) uint8 {
	v := (int(accent)*y + peakLuma/2) / peakLuma
	if v > 255 {
		v = 255
	}
	return uint8(v)
}

// tintPixel applies the colorize ramp to one pixel: background-dark pixels
// pass through untouched; brighter pixels become the accent scaled by their
// luminance.
func tintPixel(r, g, b uint8, accent rgb) (uint8, uint8, uint8) {
	y := luma(r, g, b)
	if y <= backgroundLumaCeil {
		return r, g, b
	}
	return rampChannel(accent.r, y), rampChannel(accent.g, y), rampChannel(accent.b, y)
}

// TintPNG decodes a stock logo PNG, applies the colorize ramp per pixel
// (alpha preserved), and re-encodes it. Pure function of (stock, hex) — safe
// to memoize.
func TintPNG(stock []byte, hex string) ([]byte, error) {
	accent, err := parseHex(hex)
	if err != nil {
		return nil, err
	}
	src, err := png.Decode(bytes.NewReader(stock))
	if err != nil {
		return nil, fmt.Errorf("icontint: decode stock png: %w", err)
	}
	bounds := src.Bounds()
	dst := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			px := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
			px.R, px.G, px.B = tintPixel(px.R, px.G, px.B, accent)
			dst.SetNRGBA(x, y, px)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, fmt.Errorf("icontint: encode tinted png: %w", err)
	}
	return out.Bytes(), nil
}

// logoGrayFills are the five grayscale fill values of the canonical logo SVG
// (app/frontend/public/icon.svg / generated-icons/favicon.svg), lowercase as
// written in the file.
var logoGrayFills = []string{"#b4b4b4", "#2a2a2a", "#888888", "#737373", "#545454"}

// TintSVG replaces the logo SVG's five grayscale fills with the colorize-ramp
// hexes the PNG treatment produces for the same luminance values, so browser
// tabs match the Dock. Pure string substitution on the SVG text; pure function
// of (stock, hex) — safe to memoize.
func TintSVG(stock []byte, hex string) ([]byte, error) {
	accent, err := parseHex(hex)
	if err != nil {
		return nil, err
	}
	text := string(stock)
	for _, gray := range logoGrayFills {
		g, err := parseHex(gray)
		if err != nil { // unreachable: logoGrayFills are literals
			return nil, err
		}
		r, gg, b := tintPixel(g.r, g.g, g.b, accent)
		text = strings.ReplaceAll(text, gray, fmt.Sprintf("#%02x%02x%02x", r, gg, b))
	}
	return []byte(text), nil
}
