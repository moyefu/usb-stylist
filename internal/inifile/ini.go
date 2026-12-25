package inifile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type Encoding string

const (
	EncodingUTF16LE Encoding = "utf16le"
	EncodingGB18030 Encoding = "gb18030"
	EncodingUTF8    Encoding = "utf8"
)

func NormalizeEncoding(s string) Encoding {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "gb18030", "gbk", "ansi":
		return EncodingGB18030
	case "utf8", "utf-8":
		return EncodingUTF8
	default:
		return EncodingUTF16LE
	}
}

func DecodeBytes(data []byte) (string, Encoding, error) {
	if len(data) == 0 {
		return "", EncodingUTF16LE, nil
	}
	// UTF-16 LE BOM
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		return decodeUTF16(data[2:], binary.LittleEndian), EncodingUTF16LE, nil
	}
	// UTF-16 BE BOM (decode safely, default output back to utf16le)
	if len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF {
		return decodeUTF16(data[2:], binary.BigEndian), EncodingUTF16LE, nil
	}
	// UTF-8 BOM
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return string(data[3:]), EncodingUTF8, nil
	}
	// Valid UTF-8
	if utf8.Valid(data) {
		// If pure ASCII, default to utf16le for desktop.ini/autorun.inf callers; caller can inspect.
		return string(data), EncodingUTF8, nil
	}
	// Fallback to GB18030 / GBK (ANSI on Simplified Chinese Windows)
	decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
	if err != nil {
		return "", "", err
	}
	return string(decoded), EncodingGB18030, nil
}

func decodeUTF16(b []byte, order binary.ByteOrder) string {
	n := len(b) / 2
	u16 := make([]uint16, n)
	for i := 0; i < n; i++ {
		u16[i] = order.Uint16(b[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func EncodeString(text string, enc Encoding) ([]byte, error) {
	norm := NormalizeCRLF(text)
	switch NormalizeEncoding(string(enc)) {
	case EncodingGB18030:
		return simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(norm))
	case EncodingUTF8:
		return []byte(norm), nil
	case EncodingUTF16LE:
		u16 := utf16.Encode([]rune(norm))
		var buf bytes.Buffer
		buf.Grow(2 + len(u16)*2)
		buf.WriteByte(0xFF)
		buf.WriteByte(0xFE)
		for _, code := range u16 {
			_ = binary.Write(&buf, binary.LittleEndian, code)
		}
		return buf.Bytes(), nil
	default:
		return nil, errors.New("unsupported encoding")
	}
}

func NormalizeCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

type lineKind int

const (
	lineRaw lineKind = iota
	lineSection
	lineKV
)

type line struct {
	kind    lineKind
	raw     string
	section string // lower-case section name this line belongs to
	secName string // original section name (for lineSection)
	key     string // original key (for lineKV)
	keyLow  string // lower-case key
	value   string // value (for lineKV)
	deleted bool
}

// Document preserves section ordering, comments, blank lines, and unknown keys losslessly.
type Document struct {
	lines []line
}

func Parse(text string) *Document {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimPrefix(text, "\uFEFF")

	doc := &Document{}
	if strings.TrimSpace(text) == "" {
		return doc
	}
	rawLines := strings.Split(text, "\n")
	// Avoid duplicating a trailing empty line on render
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}

	curSection := ""
	for _, r := range rawLines {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			doc.lines = append(doc.lines, line{
				kind:    lineRaw,
				raw:     r,
				section: curSection,
			})
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") && len(trimmed) >= 2 {
			name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			curSection = strings.ToLower(name)
			doc.lines = append(doc.lines, line{
				kind:    lineSection,
				raw:     r,
				section: curSection,
				secName: name,
			})
			continue
		}
		eq := strings.IndexByte(r, '=')
		if eq > 0 {
			key := strings.TrimSpace(r[:eq])
			val := strings.TrimSpace(r[eq+1:])
			doc.lines = append(doc.lines, line{
				kind:    lineKV,
				raw:     r,
				section: curSection,
				key:     key,
				keyLow:  strings.ToLower(key),
				value:   val,
			})
			continue
		}
		doc.lines = append(doc.lines, line{
			kind:    lineRaw,
			raw:     r,
			section: curSection,
		})
	}
	return doc
}

func (d *Document) Get(section, key string) string {
	secLow := strings.ToLower(section)
	keyLow := strings.ToLower(key)
	for _, l := range d.lines {
		if l.deleted || l.kind != lineKV {
			continue
		}
		if l.section == secLow && l.keyLow == keyLow {
			return l.value
		}
	}
	return ""
}

func (d *Document) Has(section, key string) bool {
	secLow := strings.ToLower(section)
	keyLow := strings.ToLower(key)
	for _, l := range d.lines {
		if l.deleted || l.kind != lineKV {
			continue
		}
		if l.section == secLow && l.keyLow == keyLow {
			return true
		}
	}
	return false
}

func (d *Document) Delete(section, key string) {
	secLow := strings.ToLower(section)
	keyLow := strings.ToLower(key)
	for i := range d.lines {
		if d.lines[i].kind == lineKV && d.lines[i].section == secLow && d.lines[i].keyLow == keyLow {
			d.lines[i].deleted = true
		}
	}
}

// Set updates or inserts a key in section. Passing an empty value deletes the key.
func (d *Document) Set(section, key, value string) {
	if value == "" {
		d.Delete(section, key)
		return
	}
	secLow := strings.ToLower(section)
	keyLow := strings.ToLower(key)

	for i := range d.lines {
		if d.lines[i].kind == lineKV && d.lines[i].section == secLow && d.lines[i].keyLow == keyLow {
			d.lines[i].deleted = false
			d.lines[i].key = key
			d.lines[i].value = value
			d.lines[i].raw = key + "=" + value
			return
		}
	}

	// Find end of target section (before next section header)
	secHeaderIdx := -1
	insertIdx := len(d.lines)
	for i, l := range d.lines {
		if l.kind == lineSection && l.section == secLow {
			secHeaderIdx = i
			continue
		}
		if secHeaderIdx != -1 && l.kind == lineSection {
			insertIdx = i
			break
		}
	}

	newLine := line{
		kind:    lineKV,
		raw:     key + "=" + value,
		section: secLow,
		key:     key,
		keyLow:  keyLow,
		value:   value,
	}

	if secHeaderIdx == -1 {
		if len(d.lines) > 0 && d.lines[len(d.lines)-1].kind != lineRaw {
			d.lines = append(d.lines, line{kind: lineRaw, raw: ""})
		}
		d.lines = append(d.lines, line{
			kind:    lineSection,
			raw:     "[" + section + "]",
			section: secLow,
			secName: section,
		})
		d.lines = append(d.lines, newLine)
		return
	}

	// Insert before trailing blank lines of the section so formatting stays tidy
	for insertIdx > secHeaderIdx+1 {
		prev := d.lines[insertIdx-1]
		if prev.kind == lineRaw && strings.TrimSpace(prev.raw) == "" {
			insertIdx--
		} else {
			break
		}
	}

	d.lines = append(d.lines, line{})
	copy(d.lines[insertIdx+1:], d.lines[insertIdx:])
	d.lines[insertIdx] = newLine
}

// ExtraKeys returns preserved key names inside section (not in known) plus any other section names formatted as "[Section]".
func (d *Document) ExtraKeys(section string, known []string) []string {
	secLow := strings.ToLower(section)
	knownSet := make(map[string]bool, len(known))
	for _, k := range known {
		knownSet[strings.ToLower(k)] = true
	}
	var extras []string
	seenSec := make(map[string]bool)
	for _, l := range d.lines {
		if l.deleted {
			continue
		}
		if l.kind == lineSection && l.section != secLow {
			if !seenSec[l.section] {
				seenSec[l.section] = true
				extras = append(extras, "["+l.secName+"]")
			}
			continue
		}
		if l.kind == lineKV && l.section == secLow && !knownSet[l.keyLow] {
			extras = append(extras, l.key)
		}
	}
	return extras
}

func (d *Document) IsEmpty() bool {
	for _, l := range d.lines {
		if l.deleted {
			continue
		}
		if l.kind == lineKV {
			return false
		}
	}
	return true
}

func (d *Document) Render() string {
	var out []string
	for _, l := range d.lines {
		if l.deleted {
			continue
		}
		if l.kind == lineKV {
			out = append(out, l.key+"="+l.value)
		} else {
			out = append(out, l.raw)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\r\n") + "\r\n"
}

// HasAbsoluteDrivePath reports whether p starts with a Windows drive prefix like "F:\" or "C:/".
func HasAbsoluteDrivePath(p string) bool {
	t := strings.TrimSpace(p)
	if len(t) >= 2 && t[1] == ':' && ((t[0] >= 'a' && t[0] <= 'z') || (t[0] >= 'A' && t[0] <= 'Z')) {
		return true
	}
	return false
}

// NormalizeDriveRelPath converts a drive-relative or absolute path to clean backslash root-relative form, e.g. "\images\icon\a.ico".
func NormalizeDriveRelPath(p string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	s = strings.Trim(s, `"`)
	s = strings.ReplaceAll(s, "/", `\`)
	if HasAbsoluteDrivePath(s) {
		s = s[2:]
	}
	for strings.HasPrefix(s, `.\`) {
		s = s[2:]
	}
	if !strings.HasPrefix(s, `\`) {
		s = `\` + s
	}
	// Collapse duplicate backslashes
	for strings.Contains(s, `\\`) {
		s = strings.ReplaceAll(s, `\\`, `\`)
	}
	return s
}

// ParseIconSpec parses "path,index" into clean path and integer index.
func ParseIconSpec(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	idx := 0
	if comma := strings.LastIndexByte(s, ','); comma >= 0 {
		tail := strings.TrimSpace(s[comma+1:])
		if tail != "" {
			parsed := 0
			ok := true
			sign := 1
			if strings.HasPrefix(tail, "-") {
				sign = -1
				tail = tail[1:]
			}
			for _, ch := range tail {
				if ch < '0' || ch > '9' {
					ok = false
					break
				}
				parsed = parsed*10 + int(ch-'0')
			}
			if ok && len(tail) > 0 {
				idx = sign * parsed
				s = strings.TrimSpace(s[:comma])
			}
		}
	}
	return s, idx
}
