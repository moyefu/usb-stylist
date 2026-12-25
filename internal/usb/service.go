package usb

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"usb-stylist/internal/inifile"
	"usb-stylist/internal/winapi"
)

var protectedNames = map[string]bool{
	"$recycle.bin":              true,
	"system volume information": true,
	"found.000":                 true,
	"ventoy":                    true,
	".trashes":                  true,
	".spotlight-v100":           true,
	".fseventsd":                true,
}

func IsProtectedDirName(name string) bool {
	return protectedNames[strings.ToLower(strings.TrimSpace(name))]
}

func IsProtectedRelPath(rel string) bool {
	clean := strings.Trim(strings.ReplaceAll(rel, "/", `\`), `\`)
	if clean == "" {
		return false
	}
	parts := strings.Split(clean, `\`)
	return IsProtectedDirName(parts[0])
}

// SafeJoin resolves rel strictly within root and rejects path traversal outside root.
func SafeJoin(root, rel string) (string, error) {
	normRoot := winapi.NormalizeDriveRoot(root)
	cleanRel := strings.ReplaceAll(strings.TrimSpace(rel), "/", `\`)
	if len(cleanRel) >= 2 && cleanRel[1] == ':' {
		return "", errors.New("relative path must not contain drive letter")
	}
	cleanRel = strings.TrimLeft(cleanRel, `\`)
	if cleanRel == "" {
		return normRoot, nil
	}
	full := filepath.Clean(filepath.Join(normRoot, cleanRel))
	relCheck, err := filepath.Rel(normRoot, full)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return "", errors.New("path escapes target drive")
	}
	return full, nil
}

func toRelBackslash(root, full string) string {
	normRoot := winapi.NormalizeDriveRoot(root)
	r, err := filepath.Rel(normRoot, full)
	if err != nil || r == "." {
		return ""
	}
	return strings.ReplaceAll(r, "/", `\`)
}

// AutorunConfig represents the editable fields of <root>\autorun.inf.
type AutorunConfig struct {
	Exists         bool     `json:"exists"`
	IconPath       string   `json:"iconPath"`
	IconIndex      int      `json:"iconIndex"`
	IconExists     bool     `json:"iconExists"`
	IconIsAbsolute bool     `json:"iconIsAbsolute"`
	Label          string   `json:"label"`
	Action         string   `json:"action"`
	Encoding       string   `json:"encoding"`
	DeepHide       bool     `json:"deepHide"`
	Attributes     string   `json:"attributes"`
	ExtraKeys      []string `json:"extraKeys"`
	RawPreview     string   `json:"rawPreview"`
}

type AutorunSaveRequest struct {
	Root      string `json:"root"`
	IconPath  string `json:"iconPath"`
	IconIndex int    `json:"iconIndex"`
	Label     string `json:"label"`
	Action    string `json:"action"`
	Encoding  string `json:"encoding"`
	DeepHide  bool   `json:"deepHide"`
}

func GetAutorun(root string) (*AutorunConfig, error) {
	normRoot := winapi.NormalizeDriveRoot(root)
	path := filepath.Join(normRoot, "autorun.inf")
	cfg := &AutorunConfig{
		Encoding: string(inifile.EncodingUTF16LE),
		DeepHide: true,
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}

	cfg.Exists = true
	if attr, err := winapi.GetFileAttributes(path); err == nil {
		cfg.Attributes = winapi.FormatAttributes(attr)
		cfg.DeepHide = strings.Contains(cfg.Attributes, "S")
	}

	text, enc, err := inifile.DecodeBytes(data)
	if err != nil {
		return nil, err
	}
	if enc == inifile.EncodingUTF8 {
		// Pure ASCII files look like UTF-8; display UTF-16 LE unless non-ASCII bytes exist
		if isPureASCII(data) {
			cfg.Encoding = string(inifile.EncodingUTF16LE)
		} else {
			cfg.Encoding = string(inifile.EncodingUTF8)
		}
	} else {
		cfg.Encoding = string(enc)
	}

	doc := inifile.Parse(text)
	rawIcon := doc.Get("AutoRun", "icon")
	p, idx := inifile.ParseIconSpec(rawIcon)
	cfg.IconIsAbsolute = inifile.HasAbsoluteDrivePath(p)
	cfg.IconPath = p
	cfg.IconIndex = idx
	if p != "" {
		cfg.IconExists = iconFileExists(normRoot, p)
	}
	cfg.Label = doc.Get("AutoRun", "label")
	cfg.Action = doc.Get("AutoRun", "action")
	cfg.ExtraKeys = doc.ExtraKeys("AutoRun", []string{"icon", "label", "action"})
	cfg.RawPreview = doc.Render()
	return cfg, nil
}

func SaveAutorun(req AutorunSaveRequest) (*AutorunConfig, error) {
	normRoot := winapi.NormalizeDriveRoot(req.Root)
	path := filepath.Join(normRoot, "autorun.inf")

	var existingText string
	if data, err := os.ReadFile(path); err == nil {
		if t, _, err := inifile.DecodeBytes(data); err == nil {
			existingText = t
		}
	}
	doc := inifile.Parse(existingText)

	iconPath := strings.TrimSpace(req.IconPath)
	if iconPath != "" {
		normIcon := inifile.NormalizeDriveRelPath(iconPath)
		idx := req.IconIndex
		if idx < 0 {
			idx = 0
		}
		doc.Set("AutoRun", "icon", fmt.Sprintf("%s,%d", normIcon, idx))
	} else {
		doc.Delete("AutoRun", "icon")
	}

	label := strings.TrimSpace(req.Label)
	if runes := []rune(label); len(runes) > 32 {
		label = string(runes[:32])
	}
	doc.Set("AutoRun", "label", label)
	doc.Set("AutoRun", "action", strings.TrimSpace(req.Action))

	enc := inifile.NormalizeEncoding(req.Encoding)
	outBytes, err := inifile.EncodeString(doc.Render(), enc)
	if err != nil {
		return nil, err
	}

	if err := winapi.PrepareForWrite(path); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, outBytes, 0o644); err != nil {
		return nil, err
	}
	if err := winapi.ApplyConfigAttributes(path, req.DeepHide); err != nil {
		return nil, err
	}

	winapi.NotifyDriveChanged(normRoot)
	return GetAutorun(normRoot)
}

func ResetAutorun(root string) error {
	normRoot := winapi.NormalizeDriveRoot(root)
	path := filepath.Join(normRoot, "autorun.inf")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	if err := winapi.PrepareForWrite(path); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	winapi.NotifyDriveChanged(normRoot)
	return nil
}

// FolderNode is a lightweight tree node returned by ListFolderChildren.
type FolderNode struct {
	Name            string `json:"name"`
	RelPath         string `json:"relPath"`
	HasChildren     bool   `json:"hasChildren"`
	IsStyled        bool   `json:"isStyled"`
	DisplayName     string `json:"displayName"`
	InfoTip         string `json:"infoTip"`
	IconPath        string `json:"iconPath"`
	IconExists      bool   `json:"iconExists"`
	HasSystemAttr   bool   `json:"hasSystemAttr"`
	MissingSysAttr  bool   `json:"missingSysAttr"`
	IconBroken      bool   `json:"iconBroken"`
	IconIsAbsolute  bool   `json:"iconIsAbsolute"`
}

func ListFolderChildren(root, parentRel string) ([]FolderNode, error) {
	normRoot := winapi.NormalizeDriveRoot(root)
	if IsProtectedRelPath(parentRel) {
		return []FolderNode{}, nil
	}
	parentFull, err := SafeJoin(normRoot, parentRel)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(parentFull)
	if err != nil {
		return nil, err
	}

	var nodes []FolderNode
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if parentRel == "" && IsProtectedDirName(name) {
			continue
		}
		full := filepath.Join(parentFull, name)
		rel := toRelBackslash(normRoot, full)
		hasChildren := hasVisibleSubdir(full)

		node := FolderNode{
			Name:          name,
			RelPath:       rel,
			HasChildren:   hasChildren,
			HasSystemAttr: winapi.HasSystemAttr(full),
		}

		iniPath := filepath.Join(full, "desktop.ini")
		if data, err := os.ReadFile(iniPath); err == nil {
			node.IsStyled = true
			if text, _, err := inifile.DecodeBytes(data); err == nil {
				doc := inifile.Parse(text)
				node.DisplayName = doc.Get(".ShellClassInfo", "LocalizedResourceName")
				node.InfoTip = doc.Get(".ShellClassInfo", "InfoTip")
				rawIcon := doc.Get(".ShellClassInfo", "IconFile")
				if rawIcon == "" {
					rawIcon = doc.Get(".ShellClassInfo", "IconResource")
				}
				p, _ := inifile.ParseIconSpec(rawIcon)
				if p != "" {
					node.IconPath = p
					node.IconIsAbsolute = inifile.HasAbsoluteDrivePath(p)
					node.IconExists = iconFileExists(normRoot, p) || iconFileExistsInDir(full, p)
					node.IconBroken = !node.IconExists
				}
			}
			if !node.HasSystemAttr {
				node.MissingSysAttr = true
			}
		}
		nodes = append(nodes, node)
	}

	sort.Slice(nodes, func(i, j int) bool {
		return strings.ToLower(nodes[i].Name) < strings.ToLower(nodes[j].Name)
	})
	return nodes, nil
}

func hasVisibleSubdir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() {
			return true
		}
	}
	return false
}

// FolderConfig represents the editable fields of <dir>\desktop.ini.
type FolderConfig struct {
	Name           string   `json:"name"`
	RelPath        string   `json:"relPath"`
	Exists         bool     `json:"exists"`
	HasSystemAttr  bool     `json:"hasSystemAttr"`
	IconFile       string   `json:"iconFile"`
	IconIndex      int      `json:"iconIndex"`
	IconExists     bool     `json:"iconExists"`
	IconIsAbsolute bool     `json:"iconIsAbsolute"`
	DisplayName    string   `json:"displayName"`
	InfoTip        string   `json:"infoTip"`
	ConfirmFileOp  int      `json:"confirmFileOp"`
	FolderType     string   `json:"folderType"`
	Encoding       string   `json:"encoding"`
	DeepHide       bool     `json:"deepHide"`
	Attributes     string   `json:"attributes"`
	ExtraKeys      []string `json:"extraKeys"`
	RawPreview     string   `json:"rawPreview"`
}

type FolderSaveRequest struct {
	Root          string `json:"root"`
	RelPath       string `json:"relPath"`
	IconFile      string `json:"iconFile"`
	IconIndex     int    `json:"iconIndex"`
	DisplayName   string `json:"displayName"`
	InfoTip       string `json:"infoTip"`
	ConfirmFileOp int    `json:"confirmFileOp"`
	FolderType    string `json:"folderType"`
	Encoding      string `json:"encoding"`
	DeepHide      bool   `json:"deepHide"`
}

func GetFolderConfig(root, relPath string) (*FolderConfig, error) {
	normRoot := winapi.NormalizeDriveRoot(root)
	if strings.Trim(strings.ReplaceAll(relPath, "/", `\`), `\`) == "" {
		return nil, errors.New("desktop.ini cannot be placed on drive root")
	}
	if IsProtectedRelPath(relPath) {
		return nil, errors.New("protected system folder cannot be modified")
	}
	dirFull, err := SafeJoin(normRoot, relPath)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(dirFull)
	if err != nil || !fi.IsDir() {
		return nil, errors.New("target folder does not exist")
	}

	cfg := &FolderConfig{
		Name:          filepath.Base(dirFull),
		RelPath:       toRelBackslash(normRoot, dirFull),
		HasSystemAttr: winapi.HasSystemAttr(dirFull),
		ConfirmFileOp: 0,
		FolderType:    "Generic",
		Encoding:      string(inifile.EncodingUTF16LE),
		DeepHide:      true,
	}

	iniPath := filepath.Join(dirFull, "desktop.ini")
	data, err := os.ReadFile(iniPath)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}

	cfg.Exists = true
	if attr, err := winapi.GetFileAttributes(iniPath); err == nil {
		cfg.Attributes = winapi.FormatAttributes(attr)
		cfg.DeepHide = strings.Contains(cfg.Attributes, "S")
	}

	text, enc, err := inifile.DecodeBytes(data)
	if err != nil {
		return nil, err
	}
	if enc == inifile.EncodingUTF8 && isPureASCII(data) {
		cfg.Encoding = string(inifile.EncodingUTF16LE)
	} else {
		cfg.Encoding = string(enc)
	}

	doc := inifile.Parse(text)
	rawIcon := doc.Get(".ShellClassInfo", "IconFile")
	if rawIcon == "" {
		rawIcon = doc.Get(".ShellClassInfo", "IconResource")
	}
	p, idx := inifile.ParseIconSpec(rawIcon)
	cfg.IconFile = p
	cfg.IconIndex = idx
	cfg.IconIsAbsolute = inifile.HasAbsoluteDrivePath(p)
	if p != "" {
		cfg.IconExists = iconFileExists(normRoot, p) || iconFileExistsInDir(dirFull, p)
	}
	cfg.DisplayName = doc.Get(".ShellClassInfo", "LocalizedResourceName")
	cfg.InfoTip = doc.Get(".ShellClassInfo", "InfoTip")
	if doc.Get(".ShellClassInfo", "ConfirmFileOp") == "1" {
		cfg.ConfirmFileOp = 1
	} else {
		cfg.ConfirmFileOp = 0
	}
	if ft := doc.Get(".ShellClassInfo", "FolderType"); ft != "" {
		cfg.FolderType = ft
	}
	cfg.ExtraKeys = doc.ExtraKeys(".ShellClassInfo", []string{
		"IconFile", "IconIndex", "LocalizedResourceName", "InfoTip", "ConfirmFileOp", "FolderType",
	})
	cfg.RawPreview = doc.Render()
	return cfg, nil
}

func SaveFolderConfig(req FolderSaveRequest) (*FolderConfig, error) {
	normRoot := winapi.NormalizeDriveRoot(req.Root)
	if strings.Trim(strings.ReplaceAll(req.RelPath, "/", `\`), `\`) == "" {
		return nil, errors.New("desktop.ini cannot be placed on drive root")
	}
	if IsProtectedRelPath(req.RelPath) {
		return nil, errors.New("protected system folder cannot be modified")
	}
	dirFull, err := SafeJoin(normRoot, req.RelPath)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(dirFull)
	if err != nil || !fi.IsDir() {
		return nil, errors.New("target folder does not exist")
	}

	iniPath := filepath.Join(dirFull, "desktop.ini")
	var existingText string
	if data, err := os.ReadFile(iniPath); err == nil {
		if t, _, err := inifile.DecodeBytes(data); err == nil {
			existingText = t
		}
	}
	doc := inifile.Parse(existingText)

	iconFile := strings.TrimSpace(req.IconFile)
	if iconFile != "" {
		normIcon := inifile.NormalizeDriveRelPath(iconFile)
		idx := req.IconIndex
		if idx < 0 {
			idx = 0
		}
		doc.Set(".ShellClassInfo", "IconFile", normIcon)
		doc.Set(".ShellClassInfo", "IconIndex", fmt.Sprintf("%d", idx))
	} else {
		doc.Delete(".ShellClassInfo", "IconFile")
		doc.Delete(".ShellClassInfo", "IconIndex")
	}

	doc.Set(".ShellClassInfo", "LocalizedResourceName", strings.TrimSpace(req.DisplayName))
	doc.Set(".ShellClassInfo", "InfoTip", strings.TrimSpace(req.InfoTip))

	confirm := "0"
	if req.ConfirmFileOp == 1 {
		confirm = "1"
	}
	doc.Set(".ShellClassInfo", "ConfirmFileOp", confirm)

	ft := strings.TrimSpace(req.FolderType)
	if ft == "" {
		ft = "Generic"
	}
	doc.Set(".ShellClassInfo", "FolderType", ft)

	enc := inifile.NormalizeEncoding(req.Encoding)
	outBytes, err := inifile.EncodeString(doc.Render(), enc)
	if err != nil {
		return nil, err
	}

	if err := winapi.PrepareForWrite(iniPath); err != nil {
		return nil, err
	}
	if err := os.WriteFile(iniPath, outBytes, 0o644); err != nil {
		return nil, err
	}
	if err := winapi.SetFolderSystemAttr(dirFull, true); err != nil {
		return nil, err
	}
	if err := winapi.ApplyConfigAttributes(iniPath, req.DeepHide); err != nil {
		return nil, err
	}

	winapi.NotifyFolderChanged(dirFull)
	return GetFolderConfig(normRoot, req.RelPath)
}

func ResetFolderConfig(root, relPath string) error {
	normRoot := winapi.NormalizeDriveRoot(root)
	if IsProtectedRelPath(relPath) {
		return errors.New("protected system folder cannot be modified")
	}
	dirFull, err := SafeJoin(normRoot, relPath)
	if err != nil {
		return err
	}
	iniPath := filepath.Join(dirFull, "desktop.ini")
	if _, err := os.Stat(iniPath); err == nil {
		if err := winapi.PrepareForWrite(iniPath); err != nil {
			return err
		}
		if err := os.Remove(iniPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	_ = winapi.SetFolderSystemAttr(dirFull, false)
	winapi.NotifyFolderChanged(dirFull)
	return nil
}

func iconFileExists(root, p string) bool {
	s := strings.TrimSpace(p)
	if s == "" {
		return false
	}
	if inifile.HasAbsoluteDrivePath(s) {
		fi, err := os.Stat(s)
		return err == nil && !fi.IsDir()
	}
	clean := strings.TrimLeft(strings.ReplaceAll(s, "/", `\`), `\`)
	full := filepath.Join(root, clean)
	fi, err := os.Stat(full)
	return err == nil && !fi.IsDir()
}

func iconFileExistsInDir(dir, p string) bool {
	s := strings.TrimSpace(p)
	if s == "" || inifile.HasAbsoluteDrivePath(s) || strings.HasPrefix(s, `\`) || strings.HasPrefix(s, `/`) {
		return false
	}
	full := filepath.Join(dir, strings.ReplaceAll(s, "/", `\`))
	fi, err := os.Stat(full)
	return err == nil && !fi.IsDir()
}

func isPureASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}
