package imgmask

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/yetone/magpie/internal/redact"
)

func TestZZPictures(t *testing.T) {
	dir := os.Getenv("ZZ_PICS")
	if dir == "" {
		t.Skip()
	}
	os.MkdirAll(dir, 0o755)
	e := platform()
	save := func(name string, m image.Image) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, m); err != nil {
			t.Fatal(err)
		}
	}
	shot := func(name string, m image.Image, labels ...string) {
		lines, img, err := read(e, encode(t, "png", m))
		if err != nil {
			t.Fatal(err)
		}
		text, pos := textOf(lines)
		var ps []patch
		for _, p := range redact.Drawn(text, both) {
			ps = append(ps, patchesOf(lines, pos, text, p)...)
		}
		fmt.Printf("PIC %s: %d boxes\n", name, len(ps))
		for i := range ps {
			if ps[i].label != "" && i < len(labels) {
				ps[i].label = labels[i]
			}
		}
		old, now := cloneDraw(img.img), cloneDraw(img.img)
		var was, is []image.Rectangle
		for _, p := range ps {
			grow := max(2, int(float64(p.box.Dy())*pad+0.5))
			r := p.box.Inset(-grow)
			if p.label != "" {
				r = widen(r, 0.9*float64(p.box.Dy()), p.label, max(p.lo+grow, 0), min(p.hi-grow, img.img.Bounds().Dx()))
			}
			was, is = append(was, r.Intersect(m.Bounds())), append(is, painted(img.img, p))
		}
		for i, p := range ps {
			fmt.Printf("  read %v, before %v, after %v\n", p.box, was[i], is[i])
			draw.Draw(old, was[i], image.Black, image.Point{}, draw.Src)
			draw.Draw(now, is[i], image.Black, image.Point{}, draw.Src)
		}
		for i, p := range ps {
			if p.label != "" {
				label(old, was[i], p.label, image.White)
				label(now, is[i], p.label, image.White)
			}
		}
		save(name+"-0src", img.img)
		save(name+"-1before", old)
		save(name+"-2after", now)
	}
	for _, sfx := range []string{"77ncw4dj", "jggzsnfn", "i6nnqbvx"} {
		data, _ := card(t, 16, sshCard...)
		shot("card-"+sfx, decoded64(t, data), "{{SECRET_"+sfx+"}}")
	}
	for _, th := range themes {
		face := faceOf(t, goregular.TTF, 15)
		grid := color.RGBA{190, 190, 190, 255}
		if th.name == "dark" {
			grid = color.RGBA{90, 90, 90, 255}
		}
		m := image.NewRGBA(image.Rect(0, 0, 470, 150))
		draw.Draw(m, m.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
		for i, row := range [][3]string{{"Host", "192.168.31.192", "office"}, {"User", "root", "shared"}, {"Password", "Xk9#mPq2v7", "rotate monthly"}, {"Port", "22", "open"}} {
			y := 10 + 32*i
			draw.Draw(m, image.Rect(10, y, 460, y+1), image.NewUniform(grid), image.Point{}, draw.Src)
			for j, s := range row {
				drawAt(m, face, th, []int{20, 120, 300}[j], y+21, s)
			}
		}
		draw.Draw(m, image.Rect(10, 138, 460, 139), image.NewUniform(grid), image.Point{}, draw.Src)
		for _, x := range []int{10, 110, 290, 459} {
			draw.Draw(m, image.Rect(x, 10, x+1, 139), image.NewUniform(grid), image.Point{}, draw.Src)
		}
		shot("table-"+th.name, m, "{{SECRET_77ncw4dj}}")
		s := image.NewRGBA(image.Rect(0, 0, 560, 80))
		draw.Draw(s, s.Rect, image.NewUniform(th.paper), image.Point{}, draw.Src)
		drawAt(s, face, th, 16, 30, "User: root")
		drawAt(s, face, th, 16, 60, "Password: Xk9#mPq2v7  Token: jW4tRz8f#2Lq  Port: 22")
		shot("sidebyside-"+th.name, s, "{{SECRET_77ncw4dj}}", "{{SECRET_jggzsnfn}}")
		face.Close()
	}
}
