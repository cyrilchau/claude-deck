// Command icon writes the 1024x1024 app icon PNG: a dark rounded square with three board columns and an amber dot.
package main

import (
	"flag"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
)

const size = 1024

type shape struct {
	sdf func(x, y float64) float64
	c   color.NRGBA
}

// roundRect is the signed distance to a rounded rectangle given by its corners and radius.
func roundRect(x0, y0, x1, y1, r float64) func(x, y float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hx, hy := (x1-x0)/2-r, (y1-y0)/2-r
	return func(x, y float64) float64 {
		dx, dy := math.Abs(x-cx)-hx, math.Abs(y-cy)-hy
		out := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
		return out + math.Min(math.Max(dx, dy), 0) - r
	}
}

func circle(cx, cy, r float64) func(x, y float64) float64 {
	return func(x, y float64) float64 { return math.Hypot(x-cx, y-cy) - r }
}

func main() {
	out := flag.String("o", "icon.png", "output PNG")
	flag.Parse()

	bg := color.NRGBA{0x18, 0x18, 0x1B, 0xFF}
	white := color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	amber := color.NRGBA{0xF5, 0x9E, 0x0B, 0xFF}
	const barW, gap, top = 150.0, 60.0, 300.0
	left := size/2 - (3*barW+2*gap)/2
	bar := func(i int, h float64) shape {
		x := left + float64(i)*(barW+gap)
		return shape{roundRect(x, top, x+barW, top+h, 36), white}
	}
	shapes := []shape{
		{roundRect(100, 100, 924, 924, 185), bg},
		bar(0, 420),
		bar(1, 300),
		bar(2, 200),
		{circle(size/2, top+225, 42), amber},
	}

	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			x, y := float64(px)+0.5, float64(py)+0.5
			var r, g, b, a float64
			for _, s := range shapes {
				cov := math.Min(math.Max(0.5-s.sdf(x, y), 0), 1)
				if cov == 0 {
					continue
				}
				// Source-over compositing in premultiplied space.
				r = float64(s.c.R)*cov + r*(1-cov)
				g = float64(s.c.G)*cov + g*(1-cov)
				b = float64(s.c.B)*cov + b*(1-cov)
				a = cov + a*(1-cov)
			}
			if a > 0 {
				img.SetNRGBA(px, py, color.NRGBA{uint8(r/a + 0.5), uint8(g/a + 0.5), uint8(b/a + 0.5), uint8(a*255 + 0.5)})
			}
		}
	}
	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
