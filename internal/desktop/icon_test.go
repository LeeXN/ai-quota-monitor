package desktop

import (
	"bytes"
	"image/png"
	"testing"
)

func TestTrayIconPNGAndARGB(t *testing.T) {
	raw := trayIconPNG(32)
	if len(raw) == 0 {
		t.Fatal("trayIconPNG returned empty bytes")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("invalid PNG: %v", err)
	}
	if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatalf("unexpected bounds: %v", img.Bounds())
	}

	argb := trayIconARGB(32)
	if len(argb) != 32*32*4 {
		t.Fatalf("unexpected ARGB length: %d", len(argb))
	}
	// Center pixel should be opaque (middle bar).
	center := (16*32 + 16) * 4
	if argb[center] != 255 {
		t.Fatalf("expected opaque center pixel, got alpha=%d", argb[center])
	}
	// Top-left corner pixel (0,0) should be transparent outside rounded rect.
	if argb[0] != 0 {
		t.Fatalf("expected transparent corner pixel, got alpha=%d", argb[0])
	}
}
