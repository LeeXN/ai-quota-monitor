package desktop

import (
	"bytes"
	"image"
	imgcolor "image/color"
	"image/png"
	"math"
)

// renderTrayIcon renders the brand 3-bar quota meter icon at size x size with
// 4x4 supersampled anti-aliasing for crisp display on both dark and light panels.
func renderTrayIcon(size int) *image.NRGBA {
	if size < 16 {
		size = 16
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	bgCol := imgcolor.NRGBA{R: 32, G: 35, B: 34, A: 255}
	borderCol := imgcolor.NRGBA{R: 92, G: 112, B: 103, A: 255}
	barColors := [3]imgcolor.NRGBA{
		{R: 155, G: 196, B: 179, A: 255},
		{R: 110, G: 231, B: 183, A: 255},
		{R: 165, G: 190, B: 178, A: 255},
	}

	type barSpec struct {
		x0, x1, y0, y1 float64
		col            imgcolor.NRGBA
	}
	// Normalized coordinates in [0, 1]
	bars := [3]barSpec{
		{x0: 0.21, x1: 0.35, y0: 0.50, y1: 0.78, col: barColors[0]},
		{x0: 0.43, x1: 0.57, y0: 0.22, y1: 0.78, col: barColors[1]},
		{x0: 0.65, x1: 0.79, y0: 0.36, y1: 0.78, col: barColors[2]},
	}

	const (
		margin  = 0.04
		radius  = 0.22
		borderW = 0.045
		barRad  = 0.045
		samples = 4
	)

	inRoundedRect := func(px, py, x0, y0, x1, y1, r float64) bool {
		if px < x0 || px > x1 || py < y0 || py > y1 {
			return false
		}
		cx := px
		if px < x0+r {
			cx = x0 + r
		} else if px > x1-r {
			cx = x1 - r
		}
		cy := py
		if py < y0+r {
			cy = y0 + r
		} else if py > y1-r {
			cy = y1 - r
		}
		dx, dy := px-cx, py-cy
		return dx*dx+dy*dy <= r*r
	}

	invSize := 1.0 / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var rSum, gSum, bSum, aSum float64
			for sy := 0; sy < samples; sy++ {
				py := (float64(y) + (float64(sy)+0.5)/samples) * invSize
				for sx := 0; sx < samples; sx++ {
					px := (float64(x) + (float64(sx)+0.5)/samples) * invSize
					if !inRoundedRect(px, py, margin, margin, 1-margin, 1-margin, radius) {
						continue
					}
					c := borderCol
					if inRoundedRect(px, py, margin+borderW, margin+borderW, 1-margin-borderW, 1-margin-borderW, math.Max(0.02, radius-borderW)) {
						c = bgCol
						for _, b := range bars {
							if inRoundedRect(px, py, b.x0, b.y0, b.x1, b.y1, barRad) {
								c = b.col
								break
							}
						}
					}
					a := float64(c.A) / 255.0
					rSum += float64(c.R) * a
					gSum += float64(c.G) * a
					bSum += float64(c.B) * a
					aSum += a
				}
			}
			const total = float64(samples * samples)
			if aSum > 0 {
				alpha := aSum / total
				img.SetNRGBA(x, y, imgcolor.NRGBA{
					R: uint8(math.Round(rSum / aSum)),
					G: uint8(math.Round(gSum / aSum)),
					B: uint8(math.Round(bSum / aSum)),
					A: uint8(math.Round(alpha * 255)),
				})
			}
		}
	}
	return img
}

// RenderAppIconPNG returns a PNG-encoded custom app icon of size x size pixels.
func RenderAppIconPNG(size int) []byte {
	return trayIconPNG(size)
}

// trayIconPNG returns a PNG-encoded custom tray icon of size x size pixels.
func trayIconPNG(size int) []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, renderTrayIcon(size))
	return buf.Bytes()
}

// trayIconARGB returns big-endian ARGB32 raw pixels as required by D-Bus
// StatusNotifierItem IconPixmap (a(iiay)).
func trayIconARGB(size int) []byte {
	img := renderTrayIcon(size)
	out := make([]byte, size*size*4)
	idx := 0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := img.NRGBAAt(x, y)
			out[idx] = c.A
			out[idx+1] = c.R
			out[idx+2] = c.G
			out[idx+3] = c.B
			idx += 4
		}
	}
	return out
}
