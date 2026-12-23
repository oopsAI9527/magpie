package imgmask

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/yetone/magpie/internal/redact"
)

// zzSuffixes are the three CI read short, and made-up ones after them.
func zzSuffixes(n int) []string {
	out := []string{"77ncw4dj", "jggzsnfn", "i6nnqbvx", "zuh3r5vl", "6af3zdxj"}
	r := rand.New(rand.NewSource(10652))
	const abc = "abcdefghijklmnopqrstuvwxyz234567"
	for len(out) < n {
		b := make([]byte, 8)
		for i := range b {
			b[i] = abc[r.Intn(32)]
		}
		out = append(out, string(b))
	}
	return out
}

func zzCard(t *testing.T, size float64, th theme) (image.Image, image.Rectangle, image.Rectangle) {
	m := image.NewRGBA(image.Rect(0, 0, 360*int(size)/14, int(size*9)))
	draw.Draw(m, m.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
	face := faceOf(t, goregular.TTF, size)
	defer face.Close()
	for i, l := range sshCard {
		drawAt(m, face, th, 16, int(size*2)*(i+1), l)
	}
	row := image.Rect(0, int(size*7), m.Rect.Dx(), m.Rect.Dy())
	ink := inkOf(m, row, th)
	// the widest blank in the row is the space after Password:
	from, best, at := ink.Min.X, 0, 0
	for x := ink.Min.X; x < ink.Max.X; x++ {
		if !blankIn(m, image.Rect(x, row.Min.Y, x+1, row.Max.Y)) {
			from = x + 1
		} else if x-from+1 > best {
			best, at = x-from+1, from
		}
	}
	return m, image.Rect(ink.Min.X, ink.Min.Y, at, ink.Max.Y), image.Rect(at+best, ink.Min.Y, ink.Max.X, ink.Max.Y)
}

// zzBox is the box p is painted over in layout l.
func zzBox(img image.Image, p patch, name, value image.Rectangle, l string) image.Rectangle {
	grow := max(2, int(float64(p.box.Dy())*pad+0.5))
	lo, hi, text := max(p.lo+grow, 0), min(p.hi-grow, img.Bounds().Dx()), float64(p.box.Dy())
	r := p.box.Inset(-grow)
	switch l {
	case "now":
		return widen(r, 0.9*text, p.label, lo, hi).Intersect(img.Bounds())
	case "new":
		return painted(img, p)
	case "new-small":
		r.Min.X, r.Max.X = heldOff(img, p, grow)
		return widen(r, 0.9*text, p.label, lo, hi).Intersect(img.Bounds())
	case "literal": // up to the reader's end of the word before, unless they touch
		if p.lo < p.box.Min.X {
			r.Min.X = max(r.Min.X, p.lo)
		}
	case "middle": // of the blank, inside the value's box as read or not
		r.Min.X = (name.Max.X + value.Min.X) / 2
	}
	return widen(r, labelTall*text, p.label, lo, hi).Intersect(img.Bounds())
}

func TestZZProbe(t *testing.T) {
	dir := os.Getenv("ZZ_OUT")
	if dir == "" {
		t.Skip()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(os.Getenv("ZZ_N"))
	until := time.Now().Add(9 * time.Minute)
	e := platform()
	useReader(t, e)
	type base struct {
		what    string
		img     decoded
		p       patch
		boxes   map[string]image.Rectangle
		layouts []string
	}
	var bases []base
	add := func(size float64, th theme, jpg bool, layouts ...string) {
		m, name, value := zzCard(t, size, th)
		what, typ := fmt.Sprintf("%v %s", size, th.name), "png"
		if jpg {
			what, typ = what+" jpeg", "jpeg"
			var b bytes.Buffer
			jpeg.Encode(&b, m, &jpeg.Options{Quality: 85})
			m, _ = jpeg.Decode(&b)
		}
		data := encode(t, typ, m)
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
			fmt.Printf("GEO %s: boxes %+v of %q\n", what, ps, text)
			return
		}
		b := base{what: what, img: img, p: ps[0], boxes: map[string]image.Rectangle{}, layouts: layouts}
		b.p.label = "{{SECRET_77ncw4dj}}"
		fmt.Printf("GEO %s: value read at %v, the word before ends %d (apart %v); drawn: name ends %d, value starts %d;", what, b.p.box, b.p.lo, b.p.apartLo, name.Max.X, value.Min.X)
		for _, l := range layouts {
			b.boxes[l] = zzBox(img.img, b.p, name, value, l)
			fmt.Printf(" %s %d-%d", l, b.boxes[l].Min.X, b.boxes[l].Max.X)
		}
		fmt.Println()
		bases = append(bases, b)
	}
	light, dark := themes[0], themes[1]
	for _, size := range []float64{16, 14} {
		add(size, light, false, "now", "new", "new-small", "literal", "middle")
		add(size, dark, false, "now", "new")
		add(size, light, true, "now", "new")
	}
	add(13, light, false, "now", "new")
	add(32, light, false, "now", "new")
	type sum struct{ cards, short, slip, name, colon int }
	sums := map[string]*sum{}
	var order []string
	done := 0
	for i, sfx := range zzSuffixes(n) {
		if time.Now().After(until) {
			break
		}
		done++
		for _, c := range bases {
			for _, l := range c.layouts {
				p := c.p
				p.label = "{{SECRET_" + sfx + "}}"
				m := cloneDraw(c.img.img)
				r := c.boxes[l]
				draw.Draw(m, r, image.Black, image.Point{}, draw.Src)
				label(m, r, p.label, image.White)
				var o bytes.Buffer
				png.Encode(&o, m)
				if l == "new" {
					_, out, err := cover(c.img, []patch{p})
					if err != nil {
						t.Fatal(err)
					}
					if c.img.format == "png" && !bytes.Equal(rgba(decoded64(t, base64.StdEncoding.EncodeToString(out))).Pix, rgba(decoded64(t, base64.StdEncoding.EncodeToString(o.Bytes()))).Pix) {
						t.Fatal("the probe draws new otherwise than cover")
					}
					o.Reset()
					o.Write(out)
				}
				after, _ := readText(t, e, decoded64(t, base64.StdEncoding.EncodeToString(o.Bytes())))
				key := c.what + " " + l
				s := sums[key]
				if s == nil {
					s = &sum{}
					sums[key] = s
					order = append(order, key)
				}
				d := near(alike(after), alike(strings.Trim(p.label, "{}")))
				short, name := d > 2, !strings.Contains(after, "Password")
				s.cards++
				if short {
					s.short++
				}
				if near(alike(after), alike(sfx)) > 0 {
					s.slip++
				}
				if name {
					s.name++
				}
				if !strings.Contains(after, "Password:") {
					s.colon++
				}
				after = strings.TrimSpace(after)
				line := after[strings.LastIndex(after, "\n")+1:]
				if short || name || i < 3 {
					what := "ok   "
					if short {
						what = "SHORT"
					} else if name {
						what = "NAME "
					}
					fmt.Printf("%s %s %s d=%d read %q\n", what, key, sfx, d, line)
					f := strings.ReplaceAll(fmt.Sprintf("%s-%s-%s.png", strings.TrimSpace(what), key, sfx), " ", "-")
					if err := os.WriteFile(filepath.Join(dir, f), o.Bytes(), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	fmt.Printf("%d suffixes\n", done)
	for _, k := range order {
		s := sums[k]
		fmt.Printf("SUM %s: %d cards, %d label read short, %d a slip in the suffix, %d without Password, %d without its colon\n", k, s.cards, s.short, s.slip, s.name, s.colon)
	}
}
