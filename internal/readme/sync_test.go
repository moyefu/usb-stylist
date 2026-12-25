package readme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"usb-stylist/internal/inifile"
)

func TestPartialSectionUpdatePreservesRest(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "ISO"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "Tools"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "$RECYCLE.BIN"), 0o755)

	iniBytes, _ := inifile.EncodeString("[.ShellClassInfo]\r\nLocalizedResourceName=系统镜像\r\nInfoTip=ISO镜像存放目录\r\n", inifile.EncodingUTF16LE)
	_ = os.WriteFile(filepath.Join(root, "ISO", "desktop.ini"), iniBytes, 0o644)
	_ = os.WriteFile(filepath.Join(root, "autorun.inf"), []byte("[AutoRun]\r\n"), 0o644)

	header := "=== HEADER ===\r\n▌基本信息\r\n卷标：Ventoy\r\n\r\n"
	oldSec := "▌目录结构说明\r\n├─ autorun.inf    旧盘符说明\r\n└─ Tools          老工具备注\r\n"
	footer := "\r\n▌Ventoy 使用规则\r\n1. 重要说明原文保留！\r\n=== END ===\r\n"
	orig := header + oldSec + footer
	_ = os.WriteFile(filepath.Join(root, "README.txt"), []byte(orig), 0o644)

	res, err := Apply(PreviewRequest{
		Root:             root,
		Depth:            1,
		IncludeRootFiles: true,
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if !res.SectionFound {
		t.Fatalf("expected SectionFound=true")
	}

	updatedBytes, _ := os.ReadFile(filepath.Join(root, "README.txt"))
	updated := string(updatedBytes)
	if !strings.HasPrefix(updated, header) {
		t.Fatalf("header was mutated:\n%q", updated)
	}
	if !strings.HasSuffix(updated, footer) {
		t.Fatalf("footer was mutated:\n%q", updated)
	}
	if strings.Contains(updated, "$RECYCLE.BIN") {
		t.Fatalf("protected folder leaked into README")
	}
	if !strings.Contains(updated, "系统镜像 - ISO镜像存放目录") {
		t.Fatalf("desktop.ini info missing:\n%s", updated)
	}
	if !strings.Contains(updated, "老工具备注") {
		t.Fatalf("old readme remark was not preserved:\n%s", updated)
	}
}

func TestRealReadmeCopyOnlyPreservesAllOtherSections(t *testing.T) {
	realPath := `F:\README.txt`
	data, err := os.ReadFile(realPath)
	if err != nil {
		t.Skipf("real F:\\README.txt not accessible: %v", err)
	}
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "README.txt"), data, 0o644)
	_ = os.MkdirAll(filepath.Join(root, "ISO"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "images"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "Documents"), 0o755)

	origText, _, _ := inifile.DecodeBytes(data)
	origBefore, _, origAfter, found := splitSection(normalizeLF(origText))
	if !found {
		t.Fatalf("expected F:\\README.txt to contain %s", SectionHeader)
	}

	res, err := Preview(PreviewRequest{
		Root:             root,
		Depth:            1,
		IncludeRootFiles: true,
	})
	if err != nil {
		t.Fatalf("Preview failed: %v", err)
	}
	newBefore, _, newAfter, newFound := splitSection(normalizeLF(res.FullPreview))
	if !newFound {
		t.Fatalf("updated preview missing section header")
	}
	if newBefore != origBefore {
		t.Fatalf("text before section changed")
	}
	if newAfter != origAfter {
		t.Fatalf("text after section changed")
	}
}
