package imgmask

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/yetone/magpie/internal/redact"
)

// theme is what a card is drawn in: a login card's dark on light, or a
// terminal's white on black.
type theme struct {
	name       string
	paper, ink color.RGBA
}

var themes = []theme{
	{"light", color.RGBA{250, 250, 247, 255}, color.RGBA{30, 30, 30, 255}},
	{"dark", color.RGBA{0, 0, 0, 255}, color.RGBA{255, 255, 255, 255}},
}

// drawAt draws s at x, on the baseline y.
func drawAt(m draw.Image, face font.Face, th theme, x, y int, s string) {
	(&font.Drawer{Dst: m, Src: image.NewUniform(th.ink), Face: face, Dot: fixed.P(x, y)}).DrawString(s)
}

// inkOf is the box of every pixel of r in m that isn't th's paper, the
// palest edge of a letter included.
func inkOf(m image.Image, r image.Rectangle, th theme) image.Rectangle {
	var out image.Rectangle
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if m.At(x, y) != color.Color(th.paper) {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

// spacedOut is words on one line at size px, gap blank columns between
// the ink of each and the next, and the box of each one's ink.
func spacedOut(t testing.TB, ttf []byte, size float64, th theme, gap int, words ...string) (*image.RGBA, []image.Rectangle) {
	t.Helper()
	face := faceOf(t, ttf, size)
	defer face.Close()
	h := int(size * 3)
	m := image.NewRGBA(image.Rect(0, 0, 900, h))
	draw.Draw(m, m.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
	var out []image.Rectangle
	at := 40
	for _, w := range words {
		one := image.NewRGBA(m.Rect)
		draw.Draw(one, one.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
		drawAt(one, face, th, 100, h*2/3, w)
		ink := inkOf(one, one.Rect, th)
		drawAt(m, face, th, at+100-ink.Min.X, h*2/3, w)
		ink = ink.Add(image.Pt(at-ink.Min.X, 0))
		out = append(out, ink)
		at = ink.Max.X + gap
	}
	return m, out
}

func faceOf(t testing.TB, ttf []byte, size float64) font.Face {
	t.Helper()
	ft, err := opentype.Parse(ttf)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	return face
}

// A value's box covers all of the value's ink, wherever in the space
// beside it the reader puts the words' edges, and whatever letter it
// begins and ends with; and where the reader and the pixels both say the
// words beside it are apart, it leaves them whole, a blank between. Where
// they don't, it is grown as it always was. Vision puts both edges in the
// middle of the space, so the box covered half the colon of "Password: …"
// (#10652).
func TestMaskBoxHeldOffTheWordsBeside(t *testing.T) {
	const middle, apart, inside, reaches, taken, alone = "both edges in the middle of the space", "each edge at its word's ink",
		"the value's box inside its ink", "the boxes overlap", "the value's edge in the word's box", "no words beside it"
	held := 0
	for _, f := range []struct {
		name string
		ttf  []byte
	}{{"regular", goregular.TTF}, {"italic", goitalic.TTF}, {"mono", gomono.TTF}} {
		for _, size := range []float64{14, 16, 28, 32} {
			for _, th := range themes {
				for _, ends := range []string{"jj", "ff", "//", "__", "WW", "Ty", "7|", ".i", "xj"} {
					for _, gap := range []int{0, 1, 2, int(size) / 4, int(size) / 2} {
						m, ink := spacedOut(t, f.ttf, size, th, gap, "Password:", ends[:1]+"k9mPq2v"+ends[1:], ":22")
						name, value, next := ink[0], ink[1], ink[2]
						face := faceOf(t, f.ttf, size)
						mt := face.Metrics()
						face.Close()
						base := int(size*3) * 2 / 3
						tall := func(x0, x1 int) image.Rectangle {
							return image.Rect(x0, base-mt.Ascent.Ceil(), x1, base+mt.Descent.Ceil())
						}
						for _, reader := range []string{middle, apart, inside, reaches, taken, alone} {
							half := gap / 2
							var nameEnd, from, to, nextAt int
							switch reader {
							case middle:
								nameEnd, from, to, nextAt = name.Max.X+half, name.Max.X+half, next.Min.X-half, next.Min.X-half
							case apart, alone:
								nameEnd, from, to, nextAt = name.Max.X, value.Min.X, value.Max.X, next.Min.X
							case inside:
								nameEnd, from, to, nextAt = name.Max.X+half, value.Min.X+2, value.Max.X-2, next.Min.X-half
							case reaches:
								nameEnd, from, to, nextAt = name.Max.X+half+1, name.Max.X+half-1, next.Min.X-half+1, next.Min.X-half-1
							case taken:
								nameEnd, from, to, nextAt = value.Min.X+2, value.Min.X+2, value.Max.X-2, value.Max.X-2
							}
							p := patch{box: tall(from, to)}
							line := Line{{Text: "value", Box: p.box}}
							if reader != alone {
								line = append(line, Word{Text: "Password:", Box: tall(name.Min.X, nameEnd)}, Word{Text: ":22", Box: tall(nextAt, next.Max.X)})
							}
							p.lo, p.hi, p.apartLo, p.apartHi = room([]Line{line}, p.box)
							grow := max(2, int(float64(p.box.Dy())*pad+0.5))
							was := p.box.Inset(-grow)
							r := painted(m, p)
							at := fmt.Sprintf("%s %vpx %s %q, %d blank, %s: painted %v", f.name, size, th.name, ends, gap, reader, r)
							if !value.In(r) {
								t.Errorf("%s leaves some of the value, whose ink is %v", at, value)
							}
							most, glued := was, gap < max(3, p.box.Dy()/6)
							switch {
							case reader == inside: // the letters its edges cut are taken in
								most = p.box.Union(tall(value.Min.X, value.Max.X)).Inset(-grow)
							case reader == alone && glued:
								// nothing says the ink that goes on from the
								// value's isn't its own: it is covered too
								most = most.Inset(-p.box.Dy() / 2)
							}
							if !p.box.In(r) || !r.In(most) {
								t.Errorf("%s isn't between the box as read %v and that grown %v", at, p.box, most)
							}
							switch reader {
							case reaches, taken, alone:
								if r != was && !(reader == alone && glued && was.In(r)) {
									t.Errorf("%s, not grown to %v as it always was", at, was)
								}
							case middle, apart, inside:
								if gap < int(size)/4 {
									break
								}
								held++
								if r.Min.X <= name.Max.X || r.Max.X >= next.Min.X {
									t.Errorf("%s has no blank before it (%d) or after it (%d)", at, name.Max.X, next.Min.X)
								}
							}
						}
					}
				}
			}
		}
	}
	if held < 1000 {
		t.Errorf("only %d boxes were held off", held)
	}
}

// A reader's edge inside the value's first or last letter (PP-OCRv6's, up
// to 13 pixels of it at 28px) leaves none of that letter: the box takes it
// in up to the space beside it, and no more: neither the word there nor a
// table's line.
func TestMaskBoxTakesInALetterItsEdgeCuts(t *testing.T) {
	for _, ttf := range [][]byte{goregular.TTF, goitalic.TTF, gomono.TTF} {
		for _, size := range []float64{14, 16, 28, 32} {
			for _, th := range themes {
				for _, ends := range []string{"XX", "WW", "jj", "ff", "__", "Ty"} {
					gap := int(size * 0.4)
					m, ink := spacedOut(t, ttf, size, th, gap, "Password:", ends[:1]+"k9mPq2v"+ends[1:], ":22")
					name, value, next := ink[0], ink[1], ink[2]
					one, alone := spacedOut(t, ttf, size, th, gap, ends[:1]+"k9mPq2v"+ends[1:])
					var ruled []image.Rectangle
					for _, x := range []int{alone[0].Min.X - gap - 1, alone[0].Max.X + gap} {
						ruled = append(ruled, image.Rect(x, 0, x+1, one.Rect.Dy()))
						draw.Draw(one, ruled[len(ruled)-1], image.NewUniform(th.ink), image.Point{}, draw.Src)
					}
					y0, y1 := name.Min.Y-2, value.Max.Y+2
					for _, cut := range []int{1, (y1 - y0) / 6, (y1 - y0) / 3} {
						p := patch{box: image.Rect(value.Min.X+cut, y0, value.Max.X-cut, y1)}
						p.lo, p.hi, p.apartLo, p.apartHi = room([]Line{{
							{Box: image.Rect(name.Min.X, y0, name.Max.X+gap/2, y1)}, {Box: p.box}, {Box: image.Rect(next.Min.X-gap/2, y0, next.Max.X, y1)},
						}}, p.box)
						if r := painted(m, p); !value.In(r) || r.Min.X <= name.Max.X || r.Max.X >= next.Min.X {
							t.Errorf("%vpx %s %q cut %d: painted %v; the value is %v, between %v and %v", size, th.name, ends, cut, r, value, name, next)
						}
						p = patch{box: image.Rect(alone[0].Min.X+cut, y0, alone[0].Max.X-cut, y1)}
						p.lo, p.hi, p.apartLo, p.apartHi = room([]Line{{{Box: p.box}}}, p.box)
						if r := painted(one, p); !alone[0].In(r) || r.Overlaps(ruled[0]) || r.Overlaps(ruled[1]) {
							t.Errorf("%vpx %s %q cut %d, in a table: painted %v; the value is %v, between the lines %v", size, th.name, ends, cut, r, alone[0], ruled)
						}
					}
				}
			}
		}
	}
}

// A value whose first letter the reader read glued to the word before it
// (Password:jk9…, no space) is covered from its first pixel to its last,
// the reader telling each character's edges or only the word's, and so is
// one at the start of its line.
func TestMaskBoxCoversAValueWithNoSpaceBeforeIt(t *testing.T) {
	for _, size := range []float64{14, 16, 28, 32} {
		for _, th := range themes {
			for _, first := range []string{"j", "f", "/", "_", "W", "T"} {
				for _, ttf := range [][]byte{goregular.TTF, goitalic.TTF, gomono.TTF} {
					value := first + "k9mPq2v7"
					m, ink := spacedOut(t, ttf, size, th, 1, "Password:", value)
					face := faceOf(t, ttf, size)
					mt := face.Metrics()
					base := int(size*3) * 2 / 3
					w := Word{Text: "Password:" + value, Box: image.Rect(ink[0].Min.X, base-mt.Ascent.Ceil(), ink[1].Max.X, base+mt.Descent.Ceil())}
					edges := []int{ink[0].Min.X}
					for i := range "Password:" {
						if i > 0 {
							edges = append(edges, ink[0].Min.X+font.MeasureString(face, "Password:"[:i]).Round())
						}
					}
					for i := range value {
						edges = append(edges, ink[1].Min.X+font.MeasureString(face, value[:i]).Round())
					}
					edges = append(edges, ink[1].Max.X)
					face.Close()
					for _, e := range [][]int{edges, nil} {
						w.Edges = e
						box := w.part(w.Text, len("Password:"), len(w.Text))
						p := patch{box: box}
						p.lo, p.hi, p.apartLo, p.apartHi = room([]Line{{w}}, box)
						if r := painted(m, p); !ink[1].In(r) {
							t.Errorf("%vpx %s %q, edges %v: painted %v leaves some of the value, whose ink is %v", size, th.name, value, e != nil, r, ink[1])
						}
					}
				}
			}
		}
	}
}

// A short value's placeholder is drawn taller only over blank image: with
// a word, a table's line, another value or the image's edge near, its box
// is no wider than it was for smaller letters, its letters stay in it, and
// what is beside it stays.
func TestMaskTallLettersCoverNothingBeside(t *testing.T) {
	const long = "{{MY_COMPANYS_OWN_SECRET_77ncw4dj}}"
	for _, size := range []float64{14, 16, 32} {
		for _, th := range themes {
			for _, ph := range []string{"{{SECRET_77ncw4dj}}", long} {
				gap := int(size) / 4
				m, ink := spacedOut(t, goregular.TTF, size, th, gap, "Password:", "Xk9mPq2v", "jW4tRz8f", "Port:")
				boxed := func(r image.Rectangle) image.Rectangle {
					return image.Rect(r.Min.X, ink[0].Min.Y-2, r.Max.X, ink[1].Max.Y+2)
				}
				check := func(what string, m *image.RGBA, lines []Line, values []image.Rectangle, keep []image.Rectangle, wider bool) {
					t.Helper()
					var ps []patch
					var rs []image.Rectangle
					for _, v := range values {
						p := patch{box: v, label: ph}
						p.lo, p.hi, p.apartLo, p.apartHi = room(lines, v)
						ps, rs = append(ps, p), append(rs, painted(m, p))
						// as it was for letters as tall as 90% of the value
						small, grow := p, max(2, int(float64(v.Dy())*pad+0.5))
						small.label = ""
						old := widen(painted(m, small), 0.9*float64(v.Dy()), ph, max(p.lo+grow, 0), min(p.hi-grow, m.Rect.Dx())).Intersect(m.Rect)
						if r := rs[len(rs)-1]; !old.In(r) || (r != old) != wider {
							t.Errorf("%s, %vpx %s %s: painted %v, for smaller letters %v; want it wider: %v", what, size, th.name, ph, r, old, wider)
						}
					}
					for i, a := range rs {
						for _, b := range rs[i+1:] {
							if a.Overlaps(b) {
								t.Errorf("%s, %vpx %s %s: the boxes %v and %v overlap", what, size, th.name, ph, a, b)
							}
						}
					}
					_, out, err := cover(decoded{img: m, format: "png"}, ps)
					if err != nil {
						t.Fatal(err)
					}
					got := decodedPNG(t, out)
					for _, k := range keep {
						if !same(got, m, k) {
							t.Errorf("%s, %vpx %s %s: %v beside the value was painted over", what, size, th.name, ph, k)
						}
					}
					for y := range m.Rect.Dy() {
						for x := range m.Rect.Dx() {
							in := false
							for _, r := range rs {
								in = in || image.Pt(x, y).In(r)
							}
							if !in && !same(got, m, image.Rect(x, y, x+1, y+1)) {
								t.Fatalf("%s, %vpx %s %s: %d,%d changed, outside %v", what, size, th.name, ph, x, y, rs)
							}
						}
					}
				}
				word := func(r image.Rectangle) Line { return Line{{Text: "w", Box: boxed(r)}} }
				// alone on its line, nothing after it: it has the room
				one, at := spacedOut(t, goregular.TTF, size, th, gap, "Password:", "Xk9mPq2v")
				check("a card", one, []Line{word(at[0]), word(at[1])}, []image.Rectangle{boxed(at[1])}, at[:1], true)
				// words right up to two values side by side
				lines := []Line{word(ink[0]), word(ink[1]), word(ink[2]), word(ink[3])}
				check("two side by side", m, lines, []image.Rectangle{boxed(ink[1]), boxed(ink[2])}, []image.Rectangle{ink[0], ink[3]}, false)
				// at the image's right edge
				edge := one.SubImage(image.Rect(0, 0, at[1].Max.X+3, one.Rect.Dy())).(*image.RGBA)
				check("at the right edge", edge, []Line{word(at[0]), word(at[1])}, []image.Rectangle{boxed(at[1])}, at[:1], false)
				// a table's cell, no word near: a ruled line just past the box
				// smaller letters have is kept, and one that box already goes
				// over (no word stops it) has the box go no further
				cell, in := spacedOut(t, goregular.TTF, size, th, gap, "Xk9mPq2v")
				v := boxed(in[0])
				grow := max(2, int(float64(v.Dy())*pad+0.5))
				old := widen(v.Inset(-grow), 0.9*float64(v.Dy()), ph, 0, cell.Rect.Dx())
				for _, at := range []int{old.Max.X + 2, old.Max.X - 2} {
					ruled := image.NewRGBA(cell.Rect)
					draw.Draw(ruled, ruled.Rect, cell, image.Point{}, draw.Src)
					line := image.Rect(at, 0, at+1, cell.Rect.Dy())
					draw.Draw(ruled, line, image.NewUniform(color.RGBA{128, 128, 128, 255}), image.Point{}, draw.Src)
					keep := []image.Rectangle{line}
					if at < old.Max.X {
						keep = nil
					}
					check(fmt.Sprintf("a table's cell, ruled at %d", at), ruled, []Line{word(in[0])}, []image.Rectangle{v}, keep, false)
				}
			}
		}
	}
}

func decodedPNG(t testing.TB, b []byte) image.Image {
	t.Helper()
	d, _, err := image.Decode(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// On each real reader, whatever letter a password begins with, white on
// black or black on white, at a screenshot's size or twice it: the box
// covers every pixel of it and leaves "Password:" whole.
func TestMaskBoxRealReaders(t *testing.T) {
	for _, e := range realReaders(t) {
		t.Run(e.Name(), func(t *testing.T) {
			useReader(t, e)
			checked := 0
			for _, size := range []float64{14, 16, 32} {
				for _, th := range themes {
					for _, first := range []string{"X", "j", "f", "/", "W"} {
						for _, sep := range []string{" ", ""} {
							value := first + "k9#mPq2v7"
							card := func(with string) *image.RGBA {
								m := image.NewRGBA(image.Rect(0, 0, int(size*22), int(size*9)))
								draw.Draw(m, m.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
								face := faceOf(t, goregular.TTF, size)
								defer face.Close()
								for i, l := range []string{"Protocol: SSH", "Host: 192.168.31.192", "User: root"} {
									drawAt(m, face, th, int(size), int(size*2)*(i+1), l)
								}
								y := int(size * 8)
								drawAt(m, face, th, int(size), y, "Password:"+sep)
								if with != "" {
									drawAt(m, face, th, int(size)+font.MeasureString(face, "Password:"+sep).Round(), y, with)
								}
								return m
							}
							m, without := card(value), card("")
							name := inkOf(without, image.Rect(0, int(size*7), m.Rect.Dx(), m.Rect.Dy()), th)
							lines, img, err := read(e, encode(t, "png", m))
							if err != nil {
								t.Fatal(err)
							}
							at := fmt.Sprintf("%vpx %s %q", size, th.name, "Password:"+sep+value)
							text, pos := textOf(lines)
							var r image.Rectangle
							for _, p := range redact.Drawn(text, both) {
								if strings.Contains(alike(text[p.Start:p.End]), alike("k9#mPq2")) {
									for _, q := range patchesOf(lines, pos, text, p) {
										r = r.Union(painted(img.img, q))
									}
								}
							}
							if r.Empty() {
								t.Logf("%s: not read as a password", at)
								continue
							}
							checked++
							for y := range m.Rect.Dy() {
								for x := range m.Rect.Dx() {
									if m.At(x, y) != without.At(x, y) && !image.Pt(x, y).In(r) {
										t.Fatalf("%s: painted %v leaves the value's %d,%d", at, r, x, y)
									}
								}
							}
							if sep != "" && name.Overlaps(r) {
								t.Errorf("%s: painted %v covers some of the word before it, %v", at, r, name)
							}
						}
					}
				}
			}
			if checked < 30 {
				t.Errorf("only %d of 60 cards were read", checked)
			}
		})
	}
}

// The placeholders Vision on macOS 26 read short in the masked card, each
// run on from "Password" whose colon the box covered half of
// ("PasswordSEC_7ndj", "Password(ESECRET1ngbx}", #10652), and some more,
// are read in it by each real reader, and "Password:" beside them. A
// placeholder is random, so these are drawn as they were.
func TestMaskKnownPlaceholdersRealReaders(t *testing.T) {
	for _, e := range realReaders(t) {
		t.Run(e.Name(), func(t *testing.T) {
			useReader(t, e)
			for _, size := range []float64{14, 16} {
				data, _ := card(t, size, sshCard...)
				lines, img, err := read(e, data)
				if err != nil {
					t.Fatal(err)
				}
				text, pos := textOf(lines)
				var ps []patch
				for _, p := range redact.Drawn(text, both) {
					ps = append(ps, patchesOf(lines, pos, text, p)...)
				}
				if len(ps) != 1 {
					t.Fatalf("%vpx: %d boxes for one password in\n%s", size, len(ps), text)
				}
				for _, sfx := range []string{"77ncw4dj", "jggzsnfn", "i6nnqbvx", "zuh3r5vl", "6af3zdxj"} {
					ps[0].label = "{{SECRET_" + sfx + "}}"
					_, out, err := cover(img, ps)
					if err != nil {
						t.Fatal(err)
					}
					after, _ := readText(t, e, decodedPNG(t, out))
					if d := near(alike(after), alike("SECRET_"+sfx)); d > 2 {
						t.Errorf("%vpx: %s isn't read in the masked image (%d off):\n%s", size, ps[0].label, d, after)
					}
					if !strings.Contains(after, "Password:") {
						t.Errorf("%vpx, %s: \"Password:\" isn't read any more:\n%s", size, ps[0].label, after)
					}
				}
			}
		})
	}
}
