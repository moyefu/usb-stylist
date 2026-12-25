package usb

import (
	"os"
	"path/filepath"
	"testing"

	"usb-stylist/internal/winapi"
)

func TestFolderConfigLifecycleAndProtection(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "Tools")
	iconDir := filepath.Join(root, "images", "icon")
	_ = os.MkdirAll(sub, 0o755)
	_ = os.MkdirAll(iconDir, 0o755)
	_ = os.WriteFile(filepath.Join(iconDir, "tool.ico"), []byte{0, 0, 1, 0, 0, 0}, 0o644)

	// Save desktop.ini
	cfg, err := SaveFolderConfig(FolderSaveRequest{
		Root:          root,
		RelPath:       "Tools",
		IconFile:      `images/icon/tool.ico`,
		IconIndex:     0,
		DisplayName:   "维护工具",
		InfoTip:       "常用绿色工具",
		ConfirmFileOp: 1,
		FolderType:    "Generic",
		Encoding:      "utf16le",
		DeepHide:      true,
	})
	if err != nil {
		t.Fatalf("SaveFolderConfig failed: %v", err)
	}
	if !cfg.Exists || !cfg.HasSystemAttr || !cfg.IconExists {
		t.Fatalf("unexpected saved cfg: %+v", cfg)
	}
	if cfg.IconFile != `\images\icon\tool.ico` {
		t.Fatalf("expected normalized icon path, got %q", cfg.IconFile)
	}

	iniPath := filepath.Join(sub, "desktop.ini")
	if !winapi.HasSystemAttr(iniPath) || !winapi.HasHiddenAttr(iniPath) {
		t.Fatalf("expected desktop.ini to have +S +H attributes")
	}

	// Overwrite existing +S +H desktop.ini (verifies PrepareForWrite prevents ACCESS_DENIED)
	cfg2, err := SaveFolderConfig(FolderSaveRequest{
		Root:          root,
		RelPath:       "Tools",
		IconFile:      `\images\icon\tool.ico`,
		DisplayName:   "维护工具V2",
		InfoTip:       "更新提示",
		ConfirmFileOp: 0,
		FolderType:    "Documents",
		Encoding:      "utf16le",
		DeepHide:      false,
	})
	if err != nil {
		t.Fatalf("overwrite SaveFolderConfig failed: %v", err)
	}
	if cfg2.DisplayName != "维护工具V2" || cfg2.DeepHide {
		t.Fatalf("unexpected overwritten cfg: %+v", cfg2)
	}

	// Protected folder rejected
	if _, err := SaveFolderConfig(FolderSaveRequest{Root: root, RelPath: "$RECYCLE.BIN"}); err == nil {
		t.Fatalf("expected protected folder error")
	}

	// Traversal rejected
	if _, err := SafeJoin(root, `..\outside`); err == nil {
		t.Fatalf("expected traversal error")
	}

	// Reset removes desktop.ini and +S
	if err := ResetFolderConfig(root, "Tools"); err != nil {
		t.Fatalf("ResetFolderConfig failed: %v", err)
	}
	if _, err := os.Stat(iniPath); !os.IsNotExist(err) {
		t.Fatalf("expected desktop.ini removed")
	}
	if winapi.HasSystemAttr(sub) {
		t.Fatalf("expected +S removed from folder")
	}
}
