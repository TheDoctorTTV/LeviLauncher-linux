//go:build ignore

// Downscales build/appicon.png for the AppImage: linuxdeploy accepts only the
// freedesktop icon sizes (up to 512x512).
//
//	go run build/appimage/icon.go <in.png> <out.png> <size>
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strconv"
)

func main() {
	if len(os.Args) != 4 {
		fail(fmt.Errorf("usage: icon.go <in.png> <out.png> <size>"))
	}
	size, err := strconv.Atoi(os.Args[3])
	if err != nil || size <= 0 {
		fail(fmt.Errorf("invalid size %q", os.Args[3]))
	}
	in, err := os.Open(os.Args[1])
	if err != nil {
		fail(err)
	}
	src, err := png.Decode(in)
	in.Close()
	if err != nil {
		fail(err)
	}
	b := src.Bounds()
	if b.Dx() != b.Dy() || b.Dx()%size != 0 {
		fail(fmt.Errorf("%dx%d is not a square multiple of %d", b.Dx(), b.Dy(), size))
	}
	step := b.Dx() / size
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	// Box filter in premultiplied alpha, so transparent edges do not darken.
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, bl, a uint64
			for dy := 0; dy < step; dy++ {
				for dx := 0; dx < step; dx++ {
					pr, pg, pb, pa := src.At(b.Min.X+x*step+dx, b.Min.Y+y*step+dy).RGBA()
					r, g, bl, a = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa)
				}
			}
			n := uint64(step * step)
			dst.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), uint16(a / n)})
		}
	}
	out, err := os.Create(os.Args[2])
	if err != nil {
		fail(err)
	}
	if err := png.Encode(out, dst); err != nil {
		fail(err)
	}
	if err := out.Close(); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "icon:", err)
	os.Exit(1)
}
