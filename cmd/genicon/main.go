package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

const appManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity version="1.0.0.0" processorArchitecture="amd64" name="USBStylist.App" type="win32"/>
  <description>U盘美化助手</description>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
    </application>
  </compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true/pm</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    </windowsSettings>
  </application>
</assembly>
`

func main() {
	assetsDir := "assets"
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		panic(err)
	}

	// Render at 512x512 then downsample cleanly with box/supersampling
	hi := renderIcon(512)
	sizes := []int{256, 64, 48, 32, 16}
	pngFrames := make([][]byte, 0, len(sizes))
	for _, s := range sizes {
		var img *image.NRGBA
		if s == 256 {
			img = downsample(hi, s)
		} else {
			img = downsample(hi, s)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			panic(err)
		}
		pngFrames = append(pngFrames, buf.Bytes())
	}

	icoBytes := buildICO(sizes, pngFrames)
	icoPath := filepath.Join(assetsDir, "app.ico")
	if err := os.WriteFile(icoPath, icoBytes, 0o644); err != nil {
		panic(err)
	}

	manifestPath := filepath.Join(assetsDir, "app.manifest")
	if err := os.WriteFile(manifestPath, []byte(appManifest), 0o644); err != nil {
		panic(err)
	}
}

func renderIcon(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fs := float64(size)

	// Background rounded squircle SDF parameters
	margin := fs * 0.06
	half := (fs - margin*2) * 0.5
	cx, cy := fs*0.5, fs*0.5
	corner := half * 0.44

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			px := float64(x) + 0.5
			py := float64(y) + 0.5

			// Base rounded rect SDF
			d := sdRoundBox(px-cx, py-cy, half, half, corner)
			alphaBg := clamp01(0.5 - d)
			if alphaBg <= 0 {
				continue
			}

			// Fluent blue -> indigo diagonal gradient with subtle cyan glow
			t := clamp01((px/fs)*0.55 + (py/fs)*0.55 - 0.05)
			r := lerp(14, 79, t)
			g := lerp(165, 70, t)
			b := lerp(233, 229, t)

			// Soft top-left radial highlight
			dxH := (px - fs*0.28) / (fs * 0.55)
			dyH := (py - fs*0.20) / (fs * 0.45)
			hl := math.Exp(-(dxH*dxH + dyH*dyH) * 1.4)
			r = lerp(r, 125, hl*0.35)
			g = lerp(g, 211, hl*0.35)
			b = lerp(b, 252, hl*0.35)

			// Subtle inner rim highlight
			if d > -fs*0.022 {
				rim := clamp01(1.0 - math.Abs(d+fs*0.011)/(fs*0.014))
				r = lerp(r, 255, rim*0.28)
				g = lerp(g, 255, rim*0.28)
				b = lerp(b, 255, rim*0.28)
			}

			outR, outG, outB, outA := r, g, b, alphaBg

			// USB drive metallic connector (top part of drive)
			connD := sdRoundBox(px-(cx-fs*0.03), py-(cy-fs*0.205), fs*0.105, fs*0.075, fs*0.018)
			// USB drive body (lower rounded rectangle)
			bodyD := sdRoundBox(px-(cx-fs*0.03), py-(cy+fs*0.06), fs*0.165, fs*0.23, fs*0.052)

			// Connector cutouts (two small rectangles)
			holeL := sdRoundBox(px-(cx-fs*0.072), py-(cy-fs*0.208), fs*0.022, fs*0.028, fs*0.006)
			holeR := sdRoundBox(px-(cx+fs*0.012), py-(cy-fs*0.208), fs*0.022, fs*0.028, fs*0.006)

			// Drop shadow behind USB silhouette
			shBody := sdRoundBox(px-(cx-fs*0.03), py-(cy+fs*0.088), fs*0.165, fs*0.23, fs*0.052)
			shConn := sdRoundBox(px-(cx-fs*0.03), py-(cy-fs*0.177), fs*0.105, fs*0.075, fs*0.018)
			shA := clamp01(0.5 - math.Min(shBody, shConn)/(fs*0.045)) * 0.28
			outR, outG, outB = blendOver(outR, outG, outB, 10, 20, 60, shA)

			// Draw connector (soft frosted silver-white)
			connA := clamp01(0.5 - connD)
			if connA > 0 {
				holeA := math.Max(clamp01(0.5-holeL), clamp01(0.5-holeR))
				cA := connA * (1.0 - holeA*0.82)
				ct := clamp01((py - (cy - fs*0.28)) / (fs * 0.15))
				cr := lerp(230, 195, ct)
				cg := lerp(240, 212, ct)
				cb := lerp(255, 240, ct)
				outR, outG, outB = blendOver(outR, outG, outB, cr, cg, cb, cA)
			}

			// Draw USB body (crisp Fluent white with cool tint)
			bodyA := clamp01(0.5 - bodyD)
			if bodyA > 0 {
				bt := clamp01((py - (cy - fs*0.17)) / (fs * 0.46))
				br := lerp(255, 226, bt)
				bg := lerp(255, 236, bt)
				bb := lerp(255, 255, bt)
				outR, outG, outB = blendOver(outR, outG, outB, br, bg, bb, bodyA)

				// Accent band near middle of USB body
				bandD := sdRoundBox(px-(cx-fs*0.03), py-(cy+fs*0.015), fs*0.095, fs*0.022, fs*0.011)
				bandA := clamp01(0.5 - bandD)
				if bandA > 0 {
					outR, outG, outB = blendOver(outR, outG, outB, 56, 189, 248, bandA*0.88)
				}
				// Small status dot near bottom
				dotD := math.Hypot(px-(cx-fs*0.03), py-(cy+fs*0.19)) - fs*0.026
				dotA := clamp01(0.5 - dotD)
				if dotA > 0 {
					outR, outG, outB = blendOver(outR, outG, outB, 99, 102, 241, dotA*0.75)
				}
			}

			// Four-point sparkle star (beautify badge) at top-right
			star1 := sdStar4(px-(cx+fs*0.215), py-(cy-fs*0.165), fs*0.125)
			star1Sh := sdStar4(px-(cx+fs*0.215), py-(cy-fs*0.145), fs*0.125)
			outR, outG, outB = blendOver(outR, outG, outB, 15, 23, 60, clamp01(0.5-star1Sh/(fs*0.03))*0.24)
			star1A := clamp01(0.5 - star1)
			if star1A > 0 {
				st := clamp01((py - (cy - fs*0.29)) / (fs * 0.25))
				outR, outG, outB = blendOver(outR, outG, outB, lerp(255, 253, st), lerp(245, 224, st), lerp(157, 71, st), star1A)
			}

			// Tiny secondary sparkle
			star2 := sdStar4(px-(cx+fs*0.27), py-(cy+fs*0.015), fs*0.058)
			star2A := clamp01(0.5 - star2)
			if star2A > 0 {
				outR, outG, outB = blendOver(outR, outG, outB, 224, 242, 254, star2A*0.95)
			}

			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp255(outR)),
				G: uint8(clamp255(outG)),
				B: uint8(clamp255(outB)),
				A: uint8(clamp255(outA * 255.0)),
			})
		}
	}
	return img
}

func sdRoundBox(px, py, bx, by, r float64) float64 {
	qx := math.Abs(px) - bx + r
	qy := math.Abs(py) - by + r
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	in := math.Min(math.Max(qx, qy), 0)
	return out + in - r
}

func sdStar4(px, py, r float64) float64 {
	ax := math.Abs(px)
	ay := math.Abs(py)
	// Smooth concave four-point sparkle
	k := 0.28 * r
	if ax >= r || ay >= r {
		return math.Hypot(ax-r, ay-r)
	}
	// Implicit curve scaled by radius
	u := ax / r
	v := ay / r
	val := math.Pow(u, 0.55) + math.Pow(v, 0.55) - 0.88
	_ = k
	return val * r * 0.65
}

func downsample(src *image.NRGBA, dstSize int) *image.NRGBA {
	srcBounds := src.Bounds()
	sw, sh := srcBounds.Dx(), srcBounds.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstSize, dstSize))
	scaleX := float64(sw) / float64(dstSize)
	scaleY := float64(sh) / float64(dstSize)

	for y := 0; y < dstSize; y++ {
		y0 := int(math.Floor(float64(y) * scaleY))
		y1 := int(math.Ceil(float64(y+1) * scaleY))
		if y1 > sh {
			y1 = sh
		}
		for x := 0; x < dstSize; x++ {
			x0 := int(math.Floor(float64(x) * scaleX))
			x1 := int(math.Ceil(float64(x+1) * scaleX))
			if x1 > sw {
				x1 = sw
			}
			var rSum, gSum, bSum, aSum, cnt float64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := src.NRGBAAt(sx, sy)
					af := float64(c.A) / 255.0
					rSum += float64(c.R) * af
					gSum += float64(c.G) * af
					bSum += float64(c.B) * af
					aSum += af
					cnt++
				}
			}
			if cnt == 0 || aSum <= 0.0001 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(clamp255(rSum / aSum)),
				G: uint8(clamp255(gSum / aSum)),
				B: uint8(clamp255(bSum / aSum)),
				A: uint8(clamp255((aSum / cnt) * 255.0)),
			})
		}
	}
	return dst
}

func buildICO(sizes []int, frames [][]byte) []byte {
	var buf bytes.Buffer
	// ICONDIR header: reserved(2), type=1(2), count(2)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, s := range sizes {
		w := uint8(s)
		h := uint8(s)
		if s >= 256 {
			w, h = 0, 0
		}
		buf.WriteByte(w)                                       // width
		buf.WriteByte(h)                                       // height
		buf.WriteByte(0)                                       // color count
		buf.WriteByte(0)                                       // reserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // planes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(frames[i])))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(frames[i]))
	}
	for _, f := range frames {
		buf.Write(f)
	}
	return buf.Bytes()
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return math.Round(v)
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func blendOver(br, bg, bb, fr, fg, fb, fa float64) (float64, float64, float64) {
	return lerp(br, fr, fa), lerp(bg, fg, fa), lerp(bb, fb, fa)
}
