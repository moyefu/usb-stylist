package readme

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"usb-stylist/internal/inifile"
	"usb-stylist/internal/usb"
	"usb-stylist/internal/winapi"
)

const SectionHeader = "▌目录结构说明"

type Entry struct {
	RelPath     string `json:"relPath"`
	Name        string `json:"name"`
	Depth       int    `json:"depth"`
	IsDir       bool   `json:"isDir"`
	Included    bool   `json:"included"`
	Description string `json:"description"`
	Source      string `json:"source"` // "override", "desktop.ini", "old_readme", "default", "empty"
}

type PreviewRequest struct {
	Root             string            `json:"root"`
	Depth            int               `json:"depth"`
	IncludeRootFiles bool              `json:"includeRootFiles"`
	Overrides        map[string]string `json:"overrides"` // relPath -> description
	Excludes         map[string]bool   `json:"excludes"`  // relPath -> true to skip
}

type PreviewResult struct {
	Exists       bool    `json:"exists"`
	SectionFound bool    `json:"sectionFound"`
	Encoding     string  `json:"encoding"`
	OldSection   string  `json:"oldSection"`
	NewSection   string  `json:"newSection"`
	FullPreview  string  `json:"fullPreview"`
	Entries      []Entry `json:"entries"`
	Changed      bool    `json:"changed"`
}

var defaultFileNotes = map[string]string{
	"autorun.inf":    "U盘盘符图标 + 盘符别名 + 盘符右键菜单配置",
	"readme.txt":     "本说明文档",
	"u盘美化助手.exe":     "U盘美化与目录同步单文件工具",
}

func Preview(req PreviewRequest) (*PreviewResult, error) {
	normRoot := winapi.NormalizeDriveRoot(req.Root)
	depth := req.Depth
	if depth < 1 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}

	readmePath := filepath.Join(normRoot, "README.txt")
	var exists bool
	enc := inifile.EncodingUTF8
	content := ""
	if data, err := os.ReadFile(readmePath); err == nil {
		exists = true
		decoded, detected, err := inifile.DecodeBytes(data)
		if err != nil {
			return nil, err
		}
		enc = detected
		content = normalizeLF(decoded)
	}

	before, oldSection, after, found := splitSection(content)
	oldNotes := parseOldNotes(oldSection)

	entries := scanEntries(normRoot, depth, req.IncludeRootFiles, oldNotes, req.Overrides, req.Excludes)
	newSection := renderSection(entries)

	var full string
	if found {
		full = before + newSection + after
	} else if exists {
		sep := "\n\n"
		if strings.HasSuffix(content, "\n\n") || content == "" {
			sep = ""
		} else if strings.HasSuffix(content, "\n") {
			sep = "\n"
		}
		full = content + sep + newSection + "\n"
	} else {
		full = defaultTemplate(newSection)
	}

	oldNorm := strings.TrimRight(oldSection, "\n")
	newNorm := strings.TrimRight(newSection, "\n")

	return &PreviewResult{
		Exists:       exists,
		SectionFound: found,
		Encoding:     string(enc),
		OldSection:   oldNorm,
		NewSection:   newNorm,
		FullPreview:  strings.ReplaceAll(full, "\n", "\r\n"),
		Entries:      entries,
		Changed:      oldNorm != newNorm || !found,
	}, nil
}

func Apply(req PreviewRequest) (*PreviewResult, error) {
	res, err := Preview(req)
	if err != nil {
		return nil, err
	}
	normRoot := winapi.NormalizeDriveRoot(req.Root)
	readmePath := filepath.Join(normRoot, "README.txt")

	enc := inifile.NormalizeEncoding(res.Encoding)
	outBytes, err := inifile.EncodeString(res.FullPreview, enc)
	if err != nil {
		return nil, err
	}
	if err := winapi.PrepareForWrite(readmePath); err != nil {
		return nil, err
	}
	if err := os.WriteFile(readmePath, outBytes, 0o644); err != nil {
		return nil, err
	}
	return res, nil
}

func normalizeLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// splitSection locates the `▌目录结构说明` block and returns (before, section, after, found).
// Everything in `before` and `after` is preserved verbatim.
func splitSection(content string) (before, section, after string, found bool) {
	if content == "" {
		return "", "", "", false
	}
	lines := strings.Split(content, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == SectionHeader {
			start = i
			break
		}
	}
	if start == -1 {
		return content, "", "", false
	}

	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		tr := strings.TrimSpace(lines[i])
		if strings.HasPrefix(tr, "▌") || strings.HasPrefix(tr, "====") {
			end = i
			break
		}
	}
	// Preserve blank lines immediately preceding the next section header in `after`
	trimEnd := end
	for trimEnd > start+1 && strings.TrimSpace(lines[trimEnd-1]) == "" {
		trimEnd--
	}

	before = strings.Join(lines[:start], "\n")
	if start > 0 {
		before += "\n"
	}
	section = strings.Join(lines[start:trimEnd], "\n")
	if trimEnd < len(lines) {
		after = "\n" + strings.Join(lines[trimEnd:], "\n")
	}
	return before, section, after, true
}

func parseOldNotes(oldSection string) map[string]string {
	notes := make(map[string]string)
	if oldSection == "" {
		return notes
	}
	var stack []string
	for _, line := range strings.Split(oldSection, "\n") {
		tr := strings.TrimSpace(line)
		if tr == "" || tr == SectionHeader {
			continue
		}
		branchIdx := -1
		branchLen := 0
		if idx := strings.Index(line, "├─"); idx >= 0 {
			branchIdx = idx
			branchLen = len("├─")
		} else if idx := strings.Index(line, "└─"); idx >= 0 {
			branchIdx = idx
			branchLen = len("└─")
		}
		if branchIdx < 0 {
			continue
		}

		prefix := line[:branchIdx]
		depth := strings.Count(prefix, "│") + strings.Count(prefix, "    ") + 1
		// More accurate indentation calculation based on display columns
		depth = displayWidth(prefix)/3 + 1

		rest := strings.TrimSpace(line[branchIdx+branchLen:])
		if rest == "" {
			continue
		}
		name, desc := splitNameDesc(rest)
		if name == "" {
			continue
		}
		if depth <= len(stack) {
			stack = stack[:depth-1]
		}
		stack = append(stack, name)
		relKey := strings.ToLower(strings.Join(stack, `\`))
		if desc != "" {
			notes[relKey] = desc
			// Also store basename fallback if depth==1
			if depth == 1 {
				notes[strings.ToLower(name)] = desc
			}
		}
	}
	return notes
}

func splitNameDesc(s string) (name, desc string) {
	// Split on first tab or run of >=2 spaces
	for i := 0; i < len(s); i++ {
		if s[i] == '\t' {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
		}
		if s[i] == ' ' && i+1 < len(s) && s[i+1] == ' ' {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i:])
		}
	}
	return strings.TrimSpace(s), ""
}

func scanEntries(root string, maxDepth int, includeRootFiles bool, oldNotes map[string]string, overrides map[string]string, excludes map[string]bool) []Entry {
	var entries []Entry
	overrideLow := make(map[string]string, len(overrides))
	for k, v := range overrides {
		overrideLow[strings.ToLower(strings.ReplaceAll(k, "/", `\`))] = strings.TrimSpace(v)
	}
	excludeLow := make(map[string]bool, len(excludes))
	for k, v := range excludes {
		if v {
			excludeLow[strings.ToLower(strings.ReplaceAll(k, "/", `\`))] = true
		}
	}

	var walk func(dirFull, relPrefix string, depth int)
	walk = func(dirFull, relPrefix string, depth int) {
		items, err := os.ReadDir(dirFull)
		if err != nil {
			return
		}
		var dirs []os.DirEntry
		var files []os.DirEntry
		for _, it := range items {
			name := it.Name()
			low := strings.ToLower(name)
			if strings.HasPrefix(name, "~$") || low == "desktop.ini" {
				continue
			}
			if it.IsDir() {
				if depth == 1 && usb.IsProtectedDirName(name) {
					continue
				}
				dirs = append(dirs, it)
			} else if depth == 1 && includeRootFiles {
				files = append(files, it)
			}
		}

		sort.Slice(files, func(i, j int) bool {
			return strings.ToLower(files[i].Name()) < strings.ToLower(files[j].Name())
		})
		sort.Slice(dirs, func(i, j int) bool {
			return strings.ToLower(dirs[i].Name()) < strings.ToLower(dirs[j].Name())
		})

		// Emit key root files first (mirrors existing README style)
		for _, f := range files {
			name := f.Name()
			rel := name
			relLow := strings.ToLower(rel)
			desc, src := resolveDescription(root, filepath.Join(dirFull, name), relLow, name, false, oldNotes, overrideLow)
			entries = append(entries, Entry{
				RelPath:     rel,
				Name:        name,
				Depth:       depth,
				IsDir:       false,
				Included:    !excludeLow[relLow],
				Description: desc,
				Source:      src,
			})
		}

		for _, d := range dirs {
			name := d.Name()
			rel := name
			if relPrefix != "" {
				rel = relPrefix + `\` + name
			}
			relLow := strings.ToLower(rel)
			full := filepath.Join(dirFull, name)
			desc, src := resolveDescription(root, full, relLow, name, true, oldNotes, overrideLow)
			inc := !excludeLow[relLow]
			entries = append(entries, Entry{
				RelPath:     rel,
				Name:        name,
				Depth:       depth,
				IsDir:       true,
				Included:    inc,
				Description: desc,
				Source:      src,
			})
			if inc && depth < maxDepth {
				walk(full, rel, depth+1)
			}
		}
	}

	walk(root, "", 1)
	return entries
}

func resolveDescription(_, fullPath, relLow, name string, isDir bool, oldNotes, overrides map[string]string) (string, string) {
	if v, ok := overrides[relLow]; ok {
		return v, "override"
	}
	if !isDir {
		if old, ok := oldNotes[relLow]; ok && old != "" {
			return old, "old_readme"
		}
		if def, ok := defaultFileNotes[strings.ToLower(name)]; ok {
			return def, "default"
		}
		return "", "empty"
	}

	// For directories: prefer desktop.ini LocalizedResourceName/InfoTip, else old README note
	alias, tip := readDesktopIniSummary(fullPath)
	if alias != "" && tip != "" {
		if strings.Contains(tip, alias) {
			return tip, "desktop.ini"
		}
		return alias + " - " + tip, "desktop.ini"
	}
	if tip != "" {
		return tip, "desktop.ini"
	}
	if alias != "" {
		return alias, "desktop.ini"
	}
	if old, ok := oldNotes[relLow]; ok && old != "" {
		return old, "old_readme"
	}
	return "", "empty"
}

func readDesktopIniSummary(dir string) (alias, tip string) {
	data, err := os.ReadFile(filepath.Join(dir, "desktop.ini"))
	if err != nil {
		return "", ""
	}
	text, _, err := inifile.DecodeBytes(data)
	if err != nil {
		return "", ""
	}
	doc := inifile.Parse(text)
	alias = strings.TrimSpace(doc.Get(".ShellClassInfo", "LocalizedResourceName"))
	tip = strings.TrimSpace(doc.Get(".ShellClassInfo", "InfoTip"))
	return alias, tip
}

type treeNode struct {
	entry    Entry
	children []*treeNode
}

func renderSection(entries []Entry) string {
	var included []Entry
	for _, e := range entries {
		if e.Included {
			included = append(included, e)
		}
	}
	if len(included) == 0 {
		return SectionHeader + "\n(暂无目录条目)"
	}

	// Build tree from ordered included entries
	nodeMap := make(map[string]*treeNode, len(included))
	var roots []*treeNode
	for _, e := range included {
		n := &treeNode{entry: e}
		nodeMap[strings.ToLower(e.RelPath)] = n
		parentRel := ""
		if idx := strings.LastIndexByte(e.RelPath, '\\'); idx >= 0 {
			parentRel = strings.ToLower(e.RelPath[:idx])
		}
		if parent, ok := nodeMap[parentRel]; ok {
			parent.children = append(parent.children, n)
		} else {
			roots = append(roots, n)
		}
	}

	type flatLine struct {
		left string
		desc string
	}
	var lines []flatLine
	var emit func(nodes []*treeNode, prefix string)
	emit = func(nodes []*treeNode, prefix string) {
		for i, n := range nodes {
			isLast := i == len(nodes)-1
			branch := "├─ "
			childPrefix := prefix + "│  "
			if isLast {
				branch = "└─ "
				childPrefix = prefix + "   "
			}
			lines = append(lines, flatLine{
				left: prefix + branch + n.entry.Name,
				desc: strings.TrimSpace(n.entry.Description),
			})
			if len(n.children) > 0 {
				emit(n.children, childPrefix)
			}
		}
	}
	emit(roots, "")

	maxLeft := 0
	for _, l := range lines {
		if w := displayWidth(l.left); w > maxLeft {
			maxLeft = w
		}
	}
	if maxLeft < 24 {
		maxLeft = 24
	}
	if maxLeft > 42 {
		maxLeft = 42
	}

	var b strings.Builder
	b.WriteString(SectionHeader)
	for _, l := range lines {
		b.WriteByte('\n')
		b.WriteString(l.left)
		if l.desc != "" {
			pad := maxLeft + 4 - displayWidth(l.left)
			if pad < 2 {
				pad = 2
			}
			b.WriteString(strings.Repeat(" ", pad))
			b.WriteString(l.desc)
		}
	}
	return b.String()
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if r == '├' || r == '└' || r == '─' || r == '│' {
			w += 2
			continue
		}
		if unicode.Is(unicode.Han, r) ||
			unicode.Is(unicode.Hangul, r) ||
			unicode.Is(unicode.Hiragana, r) ||
			unicode.Is(unicode.Katakana, r) ||
			(r >= 0xFF00 && r <= 0xFFEF) ||
			(r >= 0x3000 && r <= 0x303F) {
			w += 2
		} else {
			w++
		}
	}
	return w
}

func defaultTemplate(section string) string {
	return "============================================\n" +
		"        U盘使用说明\n" +
		"============================================\n\n" +
		section + "\n"
}
