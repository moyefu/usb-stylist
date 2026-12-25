package icons

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"usb-stylist/internal/winapi"
)

type IconItem struct {
	RelPath  string `json:"relPath"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Group    string `json:"group"`
	Size     int64  `json:"size"`
}

type CategoryCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type ListResult struct {
	Items         []IconItem      `json:"items"`
	Total         int             `json:"total"`
	FilteredTotal int             `json:"filteredTotal"`
	Categories    []CategoryCount `json:"categories"`
	Groups        []CategoryCount `json:"groups"`
}

type Manager struct {
	mu    sync.RWMutex
	cache map[string][]IconItem
}

func NewManager() *Manager {
	return &Manager{
		cache: make(map[string][]IconItem),
	}
}

func (m *Manager) Rescan(root string) ([]IconItem, error) {
	normRoot := strings.ToUpper(winapi.NormalizeDriveRoot(root))
	items, err := scanRootIcons(normRoot)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.cache[normRoot] = items
	m.mu.Unlock()
	return items, nil
}

func (m *Manager) getAll(root string) ([]IconItem, error) {
	normRoot := strings.ToUpper(winapi.NormalizeDriveRoot(root))
	m.mu.RLock()
	items, ok := m.cache[normRoot]
	m.mu.RUnlock()
	if ok {
		return items, nil
	}
	return m.Rescan(normRoot)
}

func scanRootIcons(root string) ([]IconItem, error) {
	base := filepath.Join(root, "images", "icon")
	info, err := os.Stat(base)
	if err != nil || !info.IsDir() {
		return []IconItem{}, nil
	}

	var items []IconItem
	err = filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if name == "$recycle.bin" || name == "system volume information" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, "~$") {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(name), ".ico") {
			return nil
		}
		relFromBase, err := filepath.Rel(base, path)
		if err != nil {
			return nil
		}
		relFromRoot, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		relParts := strings.Split(filepath.ToSlash(relFromBase), "/")
		category := "root"
		if len(relParts) > 1 {
			category = relParts[0]
		}
		group := extractGroup(name)
		var size int64
		if fi, err := d.Info(); err == nil {
			size = fi.Size()
		}
		items = append(items, IconItem{
			RelPath:  `\` + strings.ReplaceAll(relFromRoot, "/", `\`),
			Name:     name,
			Category: category,
			Group:    group,
			Size:     size,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(items, func(i, j int) bool {
		ci, cj := categoryOrder(items[i].Category), categoryOrder(items[j].Category)
		if ci != cj {
			return ci < cj
		}
		if items[i].Category != items[j].Category {
			return strings.ToLower(items[i].Category) < strings.ToLower(items[j].Category)
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	return items, nil
}

func categoryOrder(cat string) int {
	switch strings.ToLower(cat) {
	case "custom":
		return 0
	case "root":
		return 1
	case "win10":
		return 2
	default:
		return 3
	}
}

func extractGroup(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if idx := strings.IndexByte(base, '_'); idx > 0 {
		return strings.ToLower(base[:idx])
	}
	return "other"
}

func (m *Manager) List(root, query, category, group string, offset, limit int) (*ListResult, error) {
	all, err := m.getAll(root)
	if err != nil {
		return nil, err
	}

	catMap := make(map[string]int)
	grpMap := make(map[string]int)
	for _, it := range all {
		catMap[it.Category]++
		if category == "" || category == "all" || strings.EqualFold(it.Category, category) {
			if it.Category == "win10" {
				grpMap[it.Group]++
			}
		}
	}

	var categories []CategoryCount
	for k, v := range catMap {
		categories = append(categories, CategoryCount{Name: k, Count: v})
	}
	sort.Slice(categories, func(i, j int) bool {
		oi, oj := categoryOrder(categories[i].Name), categoryOrder(categories[j].Name)
		if oi != oj {
			return oi < oj
		}
		return categories[i].Name < categories[j].Name
	})

	var groups []CategoryCount
	for k, v := range grpMap {
		groups = append(groups, CategoryCount{Name: k, Count: v})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		return groups[i].Name < groups[j].Name
	})
	if len(groups) > 18 {
		groups = groups[:18]
	}

	qTokens := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	catLow := strings.ToLower(strings.TrimSpace(category))
	grpLow := strings.ToLower(strings.TrimSpace(group))

	filtered := make([]IconItem, 0, len(all))
	for _, it := range all {
		if catLow != "" && catLow != "all" && strings.ToLower(it.Category) != catLow {
			continue
		}
		if grpLow != "" && grpLow != "all" && strings.ToLower(it.Group) != grpLow {
			continue
		}
		if len(qTokens) > 0 {
			hay := strings.ToLower(it.Name + " " + it.RelPath)
			matched := true
			for _, tok := range qTokens {
				if !strings.Contains(hay, tok) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		filtered = append(filtered, it)
	}

	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 120
	}
	if limit > 500 {
		limit = 500
	}

	filteredTotal := len(filtered)
	if offset > filteredTotal {
		offset = filteredTotal
	}
	end := offset + limit
	if end > filteredTotal {
		end = filteredTotal
	}

	return &ListResult{
		Items:         filtered[offset:end],
		Total:         len(all),
		FilteredTotal: filteredTotal,
		Categories:    categories,
		Groups:        groups,
	}, nil
}

// ResolveIconFile verifies relPath resolves strictly inside root and points to an .ico file.
func ResolveIconFile(root, relPath string) (string, error) {
	normRoot := winapi.NormalizeDriveRoot(root)
	cleanRel := strings.ReplaceAll(strings.TrimSpace(relPath), "/", `\`)
	if cleanRel == "" {
		return "", errors.New("empty icon path")
	}
	if len(cleanRel) >= 2 && cleanRel[1] == ':' {
		cleanRel = cleanRel[2:]
	}
	cleanRel = strings.TrimLeft(cleanRel, `\`)
	full := filepath.Clean(filepath.Join(normRoot, cleanRel))

	relCheck, err := filepath.Rel(normRoot, full)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return "", errors.New("icon path escapes target drive")
	}
	if !strings.EqualFold(filepath.Ext(full), ".ico") {
		return "", errors.New("only .ico files are allowed")
	}
	if _, err := os.Stat(full); err != nil {
		return "", err
	}
	return full, nil
}

var unsafeNameRe = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

func sanitizeBaseName(name string) string {
	n := strings.TrimSpace(name)
	n = strings.TrimSuffix(n, filepath.Ext(n))
	n = unsafeNameRe.ReplaceAllString(n, "_")
	n = strings.Trim(n, " ._-")
	if n == "" {
		n = "custom_icon"
	}
	if len(n) > 80 {
		n = n[:80]
	}
	return n
}

func (m *Manager) ConvertImageToICO(root string, imgBytes []byte, outName string, fitMode string, radiusPct int) (*IconItem, error) {
	if len(imgBytes) == 0 {
		return nil, errors.New("image data is empty")
	}
	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("无法解码图片（支持 PNG/JPG/WEBP/GIF/BMP）: %w", err)
	}

	if radiusPct < 0 {
		radiusPct = 0
	}
	if radiusPct > 50 {
		radiusPct = 50
	}
	if fitMode != "contain" {
		fitMode = "cover"
	}

	// Compose onto a high-resolution 512x512 square RGBA canvas
	canvas := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, errors.New("invalid image dimensions")
	}

	if fitMode == "cover" {
		side := sw
		if sh < side {
			side = sh
		}
		ox := sb.Min.X + (sw-side)/2
		oy := sb.Min.Y + (sh-side)/2
		cropRect := image.Rect(ox, oy, ox+side, oy+side)
		draw.CatmullRom.Scale(canvas, canvas.Bounds(), src, cropRect, draw.Src, nil)
	} else {
		scale := 512.0 / float64(sw)
		if float64(sh)*scale > 512.0 {
			scale = 512.0 / float64(sh)
		}
		dw := int(math.Round(float64(sw) * scale))
		dh := int(math.Round(float64(sh) * scale))
		dx := (512 - dw) / 2
		dy := (512 - dh) / 2
		dstRect := image.Rect(dx, dy, dx+dw, dy+dh)
		draw.CatmullRom.Scale(canvas, dstRect, src, sb, draw.Over, nil)
	}

	if radiusPct > 0 {
		applyRoundedCorners(canvas, float64(radiusPct)/100.0)
	}

	sizes := []int{256, 64, 48, 32, 16}
	frames := make([][]byte, 0, len(sizes))
	for _, s := range sizes {
		dst := image.NewNRGBA(image.Rect(0, 0, s, s))
		draw.CatmullRom.Scale(dst, dst.Bounds(), canvas, canvas.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return nil, err
		}
		frames = append(frames, buf.Bytes())
	}

	icoData := encodeICO(sizes, frames)

	normRoot := winapi.NormalizeDriveRoot(root)
	customDir := filepath.Join(normRoot, "images", "icon", "custom")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		return nil, err
	}

	safeName := sanitizeBaseName(outName) + ".ico"
	target := filepath.Join(customDir, safeName)
	_ = winapi.PrepareForWrite(target)
	if err := os.WriteFile(target, icoData, 0o644); err != nil {
		return nil, err
	}

	_, _ = m.Rescan(normRoot)

	return &IconItem{
		RelPath:  `\images\icon\custom\` + safeName,
		Name:     safeName,
		Category: "custom",
		Group:    extractGroup(safeName),
		Size:     int64(len(icoData)),
	}, nil
}

func applyRoundedCorners(img *image.NRGBA, ratio float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	cx, cy := float64(w)*0.5, float64(h)*0.5
	half := float64(w) * 0.5
	r := ratio * float64(w)
	if r > half {
		r = half
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px := float64(x) + 0.5 - cx
			py := float64(y) + 0.5 - cy
			qx := math.Abs(px) - (half - r)
			qy := math.Abs(py) - (half - r)
			d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
			if d <= -0.75 {
				continue
			}
			mask := 0.5 - d
			if mask < 0 {
				mask = 0
			} else if mask > 1 {
				mask = 1
			}
			c := img.NRGBAAt(x, y)
			c.A = uint8(math.Round(float64(c.A) * mask))
			img.SetNRGBA(x, y, c)
		}
	}
}

func encodeICO(sizes []int, pngFrames [][]byte) []byte {
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(sizes)))

	offset := uint32(6 + 16*len(sizes))
	for i, s := range sizes {
		w, h := uint8(s), uint8(s)
		if s >= 256 {
			w, h = 0, 0
		}
		buf.WriteByte(w)
		buf.WriteByte(h)
		buf.WriteByte(0)
		buf.WriteByte(0)
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(pngFrames[i])))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(pngFrames[i]))
	}
	for _, f := range pngFrames {
		buf.Write(f)
	}
	return buf.Bytes()
}
