package icontint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

const blueHex = "#1289e7"

func TestResolve_fixedCellsAndAliases(t *testing.T) {
	cases := []struct {
		in            string
		wantHex       string
		wantCanonical string
	}{
		{"blue-1", "#92ddfe", "blue-1"},
		{"blue-2", "#61b0fe", "blue-2"},
		{"4", blueHex, "4"},
		{"04", blueHex, "4"},
		{"blue", blueHex, "blue"},
		{"blue-light", "#61b0fe", "blue-light"},
		{"blue-dark", "#0765ae", "blue-dark"},
		{"1+3", "#ca6800", "1+3"},
		{" 1 + 3 ", "#ca6800", "1+3"},
		{"1+2", "#7c9206", "1+2"},
		{"olive-light", "#9eb919", "olive-light"},
		{"lime", "#7c9206", "lime"},
		{"cyan", "#0f96ae", "cyan"},
		{"slate-dark", "#5b646f", "slate-dark"},
		{"3+4", "#7d8792", "3+4"},
	}
	for _, tc := range cases {
		hex, canonical, ok := Resolve(tc.in)
		if !ok {
			t.Errorf("Resolve(%q) ok = false, want true", tc.in)
			continue
		}
		if hex != tc.wantHex || canonical != tc.wantCanonical {
			t.Errorf("Resolve(%q) = (%q, %q), want (%q, %q)", tc.in, hex, canonical, tc.wantHex, tc.wantCanonical)
		}
	}
}

func TestResolve_unownedAndMalformed(t *testing.T) {
	for _, in := range []string{"7", "0", "15", "2+5", "zzz", "", "1+2+3", "-1", "16", "+", "1+", "Blue", "bluish", "bluish-light", "blue-lite", "blue-0", "blue-5", "cyan-light"} {
		if _, _, ok := Resolve(in); ok {
			t.Errorf("Resolve(%q) ok = true, want false", in)
		}
	}
}

func TestResolve_matchesCanonicalPalette(t *testing.T) {
	data, err := os.ReadFile("../../../../configs/host-colors.json")
	if err != nil {
		t.Fatalf("read host palette: %v", err)
	}
	var document struct {
		Hues []struct {
			Name  string   `json:"name"`
			Cells []string `json:"cells"`
		} `json:"hues"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("decode host palette: %v", err)
	}
	if len(hostHexByCell) != 52 {
		t.Fatalf("hostHexByCell has %d entries, want 52", len(hostHexByCell))
	}
	for _, hue := range document.Hues {
		if len(hue.Cells) != 4 {
			t.Fatalf("%s has %d cells, want 4", hue.Name, len(hue.Cells))
		}
		for i, wantHex := range hue.Cells {
			descriptor := fmt.Sprintf("%s-%d", hue.Name, i+1)
			hex, canonical, ok := Resolve(descriptor)
			if !ok || hex != wantHex || canonical != descriptor {
				t.Errorf("Resolve(%q) = (%q, %q, %v), want (%q, %q, true)", descriptor, hex, canonical, ok, wantHex, descriptor)
			}
		}
	}
}

// encodePNG builds a PNG from the given NRGBA pixels laid out in one row.
func encodePNG(t *testing.T, pixels []color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, len(pixels), 1))
	for x, px := range pixels {
		img.SetNRGBA(x, 0, px)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode fixture png: %v", err)
	}
	return buf.Bytes()
}

func decodeNRGBA(t *testing.T, data []byte) *image.NRGBA {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode tinted png: %v", err)
	}
	out := image.NewNRGBA(img.Bounds())
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			out.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA))
		}
	}
	return out
}

func TestTintPNG_goldenPixels(t *testing.T) {
	// Fixture: background pixel, peak gray, mid gray, dark gray with partial
	// alpha (alpha must survive the tint).
	stock := encodePNG(t, []color.NRGBA{
		{R: 15, G: 17, B: 23, A: 255},    // #0f1117 background (luma 17)
		{R: 180, G: 180, B: 180, A: 255}, // #b4b4b4 — the logo's brightest gray
		{R: 136, G: 136, B: 136, A: 255}, // #888888 mid gray
		{R: 84, G: 84, B: 84, A: 128},    // #545454 with partial alpha
	})

	tinted, err := TintPNG(stock, blueHex)
	if err != nil {
		t.Fatalf("TintPNG: %v", err)
	}
	img := decodeNRGBA(t, tinted)

	cases := []struct {
		x    int
		want color.NRGBA
		desc string
	}{
		// Background (luma 17 ≤ ceiling 24): untouched.
		{0, color.NRGBA{R: 15, G: 17, B: 23, A: 255}, "background unchanged"},
		// Peak gray (luma 180): exactly the accent.
		{1, color.NRGBA{R: 18, G: 137, B: 231, A: 255}, "#b4b4b4 → accent"},
		// Mid gray (luma 136): accent × 136/180 with integer rounding.
		{2, color.NRGBA{R: 14, G: 104, B: 175, A: 255}, "#888888 → scaled accent"},
		// Dark gray (luma 84); alpha 128 preserved.
		{3, color.NRGBA{R: 8, G: 64, B: 108, A: 128}, "#545454 → scaled accent, alpha preserved"},
	}
	for _, tc := range cases {
		if got := img.NRGBAAt(tc.x, 0); got != tc.want {
			t.Errorf("%s: pixel %d = %+v, want %+v", tc.desc, tc.x, got, tc.want)
		}
	}
}

func TestTintPNG_isPureAndDeterministic(t *testing.T) {
	stock := encodePNG(t, []color.NRGBA{{R: 180, G: 180, B: 180, A: 255}})
	a, err := TintPNG(stock, blueHex)
	if err != nil {
		t.Fatalf("TintPNG: %v", err)
	}
	b, err := TintPNG(stock, blueHex)
	if err != nil {
		t.Fatalf("TintPNG: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Error("TintPNG is not deterministic for identical inputs")
	}
}

func TestTintPNG_errors(t *testing.T) {
	if _, err := TintPNG([]byte("not a png"), blueHex); err == nil {
		t.Error("TintPNG(garbage) err = nil, want error")
	}
	stock := encodePNG(t, []color.NRGBA{{R: 180, G: 180, B: 180, A: 255}})
	for _, hex := range []string{"", "4fa5f8", "#4fa5", "#zzzzzz"} {
		if _, err := TintPNG(stock, hex); err == nil {
			t.Errorf("TintPNG(hex=%q) err = nil, want error", hex)
		}
	}
}

func TestTintSVG_replacesAllGrayFills(t *testing.T) {
	svg := []byte(`<svg><polygon fill="#b4b4b4"/><polygon fill="#2a2a2a"/>` +
		`<polygon fill="#888888"/><polygon fill="#737373"/><polygon fill="#545454"/></svg>`)

	tinted, err := TintSVG(svg, blueHex)
	if err != nil {
		t.Fatalf("TintSVG: %v", err)
	}
	out := string(tinted)

	for _, gray := range []string{"#b4b4b4", "#2a2a2a", "#888888", "#737373", "#545454"} {
		if strings.Contains(out, gray) {
			t.Errorf("tinted SVG still contains grayscale fill %s", gray)
		}
	}
	// The brightest fill maps to the accent itself; a darker fill follows the ramp.
	if !strings.Contains(out, blueHex) {
		t.Errorf("tinted SVG missing the accent hex %s for the peak gray", blueHex)
	}
	if !strings.Contains(out, "#08406c") {
		t.Error("tinted SVG missing the scaled ramp hex #08406c for #545454")
	}
}

func TestTintSVG_badHex(t *testing.T) {
	if _, err := TintSVG([]byte("<svg/>"), "nope"); err == nil {
		t.Error("TintSVG(bad hex) err = nil, want error")
	}
}
