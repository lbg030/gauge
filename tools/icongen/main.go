// icongen draws the Gauge icon and writes it twice:
//
//	icon/gauge.ico               the icon file
//	rsrc_windows_amd64.syso      a Windows resource object the Go linker adds to
//	                             gauge.exe, so Explorer, the taskbar and the title
//	                             bar show the icon (icon group id 1)
//
// Standard library only. Run from the desktop folder:
//
//	go run ./tools/icongen
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
)

var sizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

// The gauge: a dark tile, a ring open at the bottom, 70% of it green, a needle.
var (
	tile   = color.NRGBA{0x1C, 0x24, 0x30, 0xFF}
	track  = color.NRGBA{0x3A, 0x46, 0x55, 0xFF}
	fill   = color.NRGBA{0x4F, 0xB8, 0x92, 0xFF}
	needle = color.NRGBA{0xE6, 0xEB, 0xF0, 0xFF}
)

const level = 0.70 // share of the ring that is green

// paint returns the colour at (x, y) in unit coordinates (y grows downwards).
func paint(x, y float64, px int) (color.NRGBA, bool) {
	// Tile: a rounded square. Small icons use the whole canvas.
	inset := 0.03
	if px <= 24 {
		inset = 0
	}
	if !inRoundRect(x, y, inset, 0.22) {
		return color.NRGBA{}, false
	}
	cx, cy := 0.5, 0.55
	dx, dy := x-cx, y-cy
	r := math.Hypot(dx, dy)

	// Ring, thick enough to read at 16 px.
	ringR, ringW := 0.31, 0.12
	if px <= 24 {
		ringR, ringW = 0.33, 0.16
	}
	if math.Abs(r-ringR) <= ringW/2 {
		if t, ok := ringPos(dx, dy); ok {
			if t <= level {
				return fill, true
			}
			return track, true
		}
	}

	// Needle from the hub towards the end of the green part, and the hub.
	a := (135 + level*270) * math.Pi / 180
	reach := ringR - ringW/2 - 0.03
	ex, ey := cx+math.Cos(a)*reach, cy+math.Sin(a)*reach
	nw := 0.05
	if px <= 24 {
		nw = 0.08
	}
	if segDist(x, y, cx, cy, ex, ey) <= nw/2 || r <= nw*1.1 {
		return needle, true
	}
	return tile, true
}

// ringPos: position along the ring, 0 at the lower left to 1 at the lower
// right going over the top; false in the gap at the bottom.
func ringPos(dx, dy float64) (float64, bool) {
	deg := math.Atan2(dy, dx) * 180 / math.Pi // 90 = straight down
	t := math.Mod(deg-135+720, 360) / 270
	return t, t <= 1
}

func inRoundRect(x, y, inset, rad float64) bool {
	lo, hi := inset, 1-inset
	if x < lo || x > hi || y < lo || y > hi {
		return false
	}
	qx := math.Max(math.Max(lo+rad-x, x-(hi-rad)), 0)
	qy := math.Max(math.Max(lo+rad-y, y-(hi-rad)), 0)
	return qx*qx+qy*qy <= rad*rad
}

func segDist(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	t := math.Max(0, math.Min(1, ((px-ax)*vx+(py-ay)*vy)/(vx*vx+vy*vy)))
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

// render draws one size with 8x8 samples per pixel.
func render(px int) *image.NRGBA {
	const ss = 8
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	for j := 0; j < px; j++ {
		for i := 0; i < px; i++ {
			var r, g, b, a float64
			for sj := 0; sj < ss; sj++ {
				for si := 0; si < ss; si++ {
					x := (float64(i) + (float64(si)+0.5)/ss) / float64(px)
					y := (float64(j) + (float64(sj)+0.5)/ss) / float64(px)
					if c, ok := paint(x, y, px); ok {
						r += float64(c.R)
						g += float64(c.G)
						b += float64(c.B)
						a++
					}
				}
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(i, j, color.NRGBA{uint8(r/a + 0.5), uint8(g/a + 0.5), uint8(b/a + 0.5), uint8(a/(ss*ss)*255 + 0.5)})
		}
	}
	return img
}

func main() {
	// 256 px is stored as PNG; smaller sizes as 32-bit bitmaps, which every
	// Windows icon reader understands.
	var images [][]byte
	for _, px := range sizes {
		img := render(px)
		if px < 256 {
			images = append(images, dib(img))
			continue
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			log.Fatal(err)
		}
		images = append(images, buf.Bytes())
	}
	must(os.MkdirAll("icon", 0o755))
	must(os.WriteFile(filepath.Join("icon", "gauge.ico"), icoFile(images), 0o644))
	must(os.WriteFile("rsrc_windows_amd64.syso", coffResources(images), 0o644))
	log.Printf("wrote icon/gauge.ico and rsrc_windows_amd64.syso (%d sizes)", len(sizes))
}

// dib: BITMAPINFOHEADER (height doubled for the mask), BGRA rows bottom-up,
// then an all-zero AND mask; transparency comes from the alpha channel.
func dib(img *image.NRGBA) []byte {
	px := img.Bounds().Dx()
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le(uint32(40))
	le([2]int32{int32(px), int32(px * 2)})
	le([2]uint16{1, 32})
	le([6]uint32{0, uint32(px * px * 4), 0, 0, 0, 0})
	for y := px - 1; y >= 0; y-- {
		for x := 0; x < px; x++ {
			c := img.NRGBAAt(x, y)
			b.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	maskRow := (px + 31) / 32 * 4
	b.Write(make([]byte, maskRow*px))
	return b.Bytes()
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func dim(px int) byte {
	if px >= 256 {
		return 0
	}
	return byte(px)
}

// icoFile: ICONDIR, one 16-byte entry per image, then the PNG data.
func icoFile(images [][]byte) []byte {
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le([3]uint16{0, 1, uint16(len(images))})
	off := 6 + 16*len(images)
	for i, data := range images {
		le([4]byte{dim(sizes[i]), dim(sizes[i]), 0, 0})
		le([2]uint16{1, 32})
		le([2]uint32{uint32(len(data)), uint32(off)})
		off += len(data)
	}
	for _, data := range images {
		b.Write(data)
	}
	return b.Bytes()
}

// groupIcon: the RT_GROUP_ICON body; image i is RT_ICON id i+1.
func groupIcon(images [][]byte) []byte {
	var b bytes.Buffer
	le := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	le([3]uint16{0, 1, uint16(len(images))})
	for i, data := range images {
		le([4]byte{dim(sizes[i]), dim(sizes[i]), 0, 0})
		le([2]uint16{1, 32})
		le(uint32(len(data)))
		le(uint16(i + 1))
	}
	return b.Bytes()
}

// coffResources builds an AMD64 COFF object with one .rsrc section holding
// RT_ICON 1..n and RT_GROUP_ICON 1. The data entries hold section-relative
// addresses, fixed up by IMAGE_REL_AMD64_ADDR32NB relocations.
func coffResources(images [][]byte) []byte {
	const (
		rtIcon      = 3
		rtGroupIcon = 14
		lang        = 0x0409
		subdir      = 0x80000000
	)
	type res struct {
		data []byte
	}
	var all []res
	for _, d := range images {
		all = append(all, res{d})
	}
	all = append(all, res{groupIcon(images)})
	n := len(images)

	dirSize := func(entries int) int { return 16 + 8*entries }
	iconDirOff := dirSize(2)
	groupDirOff := iconDirOff + dirSize(n)
	langOff := groupDirOff + dirSize(1) // one language directory per resource
	entryOff := langOff + len(all)*dirSize(1)
	dataOff := entryOff + len(all)*16

	var sec bytes.Buffer
	le := func(v any) { binary.Write(&sec, binary.LittleEndian, v) }
	dir := func(entries int) { le([2]uint32{0, 0}); le([4]uint16{0, 0, 0, uint16(entries)}) }

	dir(2) // root: icons, then the group (ids ascending)
	le([2]uint32{rtIcon, subdir | uint32(iconDirOff)})
	le([2]uint32{rtGroupIcon, subdir | uint32(groupDirOff)})
	dir(n)
	for i := 0; i < n; i++ {
		le([2]uint32{uint32(i + 1), subdir | uint32(langOff+i*dirSize(1))})
	}
	dir(1)
	le([2]uint32{1, subdir | uint32(langOff+n*dirSize(1))})
	for i := range all {
		dir(1)
		le([2]uint32{lang, uint32(entryOff + i*16)})
	}
	var relocs []uint32 // offsets of the address fields to fix up
	off := dataOff
	for i, r := range all {
		relocs = append(relocs, uint32(entryOff+i*16))
		le([4]uint32{uint32(off), uint32(len(r.data)), 0, 0})
		off += (len(r.data) + 7) &^ 7
	}
	for _, r := range all {
		sec.Write(r.data)
		sec.Write(make([]byte, ((len(r.data)+7)&^7)-len(r.data)))
	}

	const headers = 20 + 40
	raw := sec.Bytes()
	relocAt := headers + len(raw)
	symAt := relocAt + 10*len(relocs)

	var out bytes.Buffer
	w := func(v any) { binary.Write(&out, binary.LittleEndian, v) }
	// File header: AMD64, one section, one symbol.
	w(uint16(0x8664))
	w(uint16(1))
	w(uint32(0))
	w(uint32(symAt))
	w(uint32(1))
	w(uint16(0))
	w(uint16(0))
	// Section header.
	out.WriteString(".rsrc\x00\x00\x00")
	w([4]uint32{0, 0, uint32(len(raw)), headers})
	w([2]uint32{uint32(relocAt), 0})
	w([2]uint16{uint16(len(relocs)), 0})
	w(uint32(0x40000040)) // initialized data, readable
	out.Write(raw)
	for _, at := range relocs {
		w(at)
		w(uint32(0)) // symbol 0: the section
		w(uint16(3)) // IMAGE_REL_AMD64_ADDR32NB
	}
	// Symbol table: .rsrc, section 1, static; then an empty string table.
	out.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0))
	w(int16(1))
	w(uint16(0))
	w(uint8(3))
	w(uint8(0))
	w(uint32(4))
	return out.Bytes()
}
