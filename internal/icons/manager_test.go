package icons

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeTestPNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestConvertImageToICO(t *testing.T) {
	tmp := t.TempDir()
	mgr := NewManager()

	item, err := mgr.ConvertImageToICO(tmp, makeTestPNG(300, 180), "my_avatar.png", "cover", 50)
	if err != nil {
		t.Fatalf("ConvertImageToICO failed: %v", err)
	}
	if item.RelPath != `\images\icon\custom\my_avatar.ico` {
		t.Fatalf("unexpected relPath: %s", item.RelPath)
	}

	full := filepath.Join(tmp, "images", "icon", "custom", "my_avatar.ico")
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("read generated ico: %v", err)
	}
	if len(data) < 6 {
		t.Fatalf("ico too small")
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	icoType := binary.LittleEndian.Uint16(data[2:4])
	count := binary.LittleEndian.Uint16(data[4:6])
	if reserved != 0 || icoType != 1 || count != 5 {
		t.Fatalf("invalid ICO header: reserved=%d type=%d count=%d", reserved, icoType, count)
	}

	// Verify corner transparency applied by radiusPct=50
	firstOffset := binary.LittleEndian.Uint32(data[18:22])
	firstSize := binary.LittleEndian.Uint32(data[14:18])
	frame, err := png.Decode(bytes.NewReader(data[firstOffset : firstOffset+firstSize]))
	if err != nil {
		t.Fatalf("decode embedded 256px PNG frame: %v", err)
	}
	_, _, _, a := frame.At(0, 0).RGBA()
	if a != 0 {
		t.Fatalf("expected transparent corner for 50%% rounded icon, got alpha=%d", a)
	}

	// Verify traversal blocked
	if _, err := ResolveIconFile(tmp, `..\..\Windows\System32\cmd.exe`); err == nil {
		t.Fatalf("expected traversal error")
	}
	if _, err := ResolveIconFile(tmp, `\images\icon\custom\my_avatar.ico`); err != nil {
		t.Fatalf("expected valid resolve, got %v", err)
	}
}
