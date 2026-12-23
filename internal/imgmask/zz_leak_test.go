package imgmask

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/yetone/magpie/internal/redact"
)

func TestZZLeak(t *testing.T) {
	if os.Getenv("ZZ_LEAK") == "" {
		t.Skip()
	}
	for _, e := range realReaders(t) {
		useReader(t, e)
		n, oldLeaks, newLeaks := 0, 0, 0
		for _, size := range []float64{13, 14, 15, 16, 20, 28, 32} {
			for _, th := range themes {
				for _, value := range []string{"Xk9#mPq2v7", "jk9#mPq2v7", "fk9#mPq2v7", "/k9#mPq2v7", "Wk9#mPq2v7", "_k9#mPq2v7", "1k9#mPq2v7", "lk9#mPq2v7", "Xk9#mPq2vW", "Xk9#mPq2vj", "Xk9#mPq2v1"} {
					draws := func(with string) *image.RGBA {
						m := image.NewRGBA(image.Rect(0, 0, int(size*26), int(size*9)))
						draw.Draw(m, m.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
						face := faceOf(t, goregular.TTF, size)
						defer face.Close()
						for i, l := range []string{"Protocol: SSH", "Host: 192.168.31.192", "User: root"} {
							drawAt(m, face, th, int(size), int(size*2)*(i+1), l)
						}
						y := int(size * 8)
						drawAt(m, face, th, int(size), y, "Password: ")
						if with != "" {
							drawAt(m, face, th, int(size)+font.MeasureString(face, "Password: ").Round(), y, with)
						}
						return m
					}
					m, without := draws(value), draws("")
					lines, img, err := read(e, encode(t, "png", m))
					if err != nil {
						t.Fatal(err)
					}
					text, pos := textOf(lines)
					for _, p := range redact.Drawn(text, both) {
						if !strings.Contains(alike(text[p.Start:p.End]), alike("k9#mPq2")) {
							continue
						}
						for _, q := range patchesOf(lines, pos, text, p) {
							n++
							grow := max(2, int(float64(q.box.Dy())*pad+0.5))
							was := q.box.Inset(-grow)
							was = widen(was, 0.9*float64(q.box.Dy()), q.label, max(q.lo+grow, 0), min(q.hi-grow, m.Rect.Dx()))
							is := painted(img.img, q)
							leak := func(r image.Rectangle) (int, int, image.Rectangle) {
								k, most := 0, 0
								var at image.Rectangle
								for y := range m.Rect.Dy() {
									for x := range m.Rect.Dx() {
										a, b := m.RGBAAt(x, y), without.RGBAAt(x, y)
										if a != (color.RGBA{b.R, b.G, b.B, b.A}) && !image.Pt(x, y).In(r) {
											k++
											most = max(most, int(a.R)-int(b.R), int(b.R)-int(a.R))
											at = at.Union(image.Rect(x, y, x+1, y+1))
										}
									}
								}
								return k, most, at
							}
							k0, m0, a0 := leak(was)
							k1, m1, a1 := leak(is)
							if k0 > 0 {
								oldLeaks++
							}
							if k1 > 0 {
								newLeaks++
							}
							if k0+k1 > 0 {
								fmt.Printf("LEAK %s %vpx %s %q box %v lo %d %v: today %v leaves %d px (%d of 255) in %v; new %v leaves %d px (%d) in %v\n", e.Name(), size, th.name, value, q.box, q.lo, q.apartLo, was, k0, m0, a0, is, k1, m1, a1)
							}
						}
					}
				}
			}
		}
		fmt.Printf("LEAKSUM %s: %d values, today leaves ink of %d, new of %d\n", e.Name(), n, oldLeaks, newLeaks)
	}
}
