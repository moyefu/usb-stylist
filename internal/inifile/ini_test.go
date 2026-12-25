package inifile

import (
	"strings"
	"testing"
)

func TestUTF16LERoundTripLossless(t *testing.T) {
	orig := "[AutoRun]\r\n" +
		"; comment preserved\r\n" +
		"icon=\\images\\icon\\moyefu_64x64.ico,0\r\n" +
		"label=墨夜富(Ventoy)\r\n" +
		"shell\\readme=查看说明\r\n" +
		"shell\\readme\\command=notepad.exe README.txt\r\n\r\n" +
		"[Content]\r\n" +
		"MusicFiles=*.mp3\r\n"

	data, err := EncodeString(orig, EncodingUTF16LE)
	if err != nil {
		t.Fatalf("encode utf16le: %v", err)
	}
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xFE {
		t.Fatalf("missing UTF-16 LE BOM")
	}

	decoded, enc, err := DecodeBytes(data)
	if err != nil {
		t.Fatalf("decode utf16le: %v", err)
	}
	if enc != EncodingUTF16LE {
		t.Fatalf("expected utf16le, got %s", enc)
	}

	doc := Parse(decoded)
	doc.Set("AutoRun", "label", "新维护盘")
	doc.Set("AutoRun", "action", "描述信息")
	rendered := doc.Render()

	if !strings.Contains(rendered, "; comment preserved") {
		t.Fatalf("comment was lost:\n%s", rendered)
	}
	if !strings.Contains(rendered, "shell\\readme=查看说明") {
		t.Fatalf("shell menu was lost:\n%s", rendered)
	}
	if !strings.Contains(rendered, "[Content]\r\nMusicFiles=*.mp3") {
		t.Fatalf("extra section was lost:\n%s", rendered)
	}
	if !strings.Contains(rendered, "label=新维护盘") {
		t.Fatalf("updated label missing:\n%s", rendered)
	}
	if !strings.Contains(rendered, "action=描述信息") {
		t.Fatalf("inserted action missing:\n%s", rendered)
	}

	extras := doc.ExtraKeys("AutoRun", []string{"icon", "label", "action"})
	if len(extras) != 3 {
		t.Fatalf("expected 3 extra items, got %v", extras)
	}
}

func TestGB18030RoundTrip(t *testing.T) {
	orig := "[.ShellClassInfo]\r\nLocalizedResourceName=系统镜像\r\nInfoTip=存放ISO镜像\r\n"
	data, err := EncodeString(orig, EncodingGB18030)
	if err != nil {
		t.Fatalf("encode gb18030: %v", err)
	}
	decoded, enc, err := DecodeBytes(data)
	if err != nil {
		t.Fatalf("decode gb18030: %v", err)
	}
	if enc != EncodingGB18030 {
		t.Fatalf("expected gb18030, got %s", enc)
	}
	doc := Parse(decoded)
	if got := doc.Get(".ShellClassInfo", "LocalizedResourceName"); got != "系统镜像" {
		t.Fatalf("got %q", got)
	}
}

func TestPathHelpers(t *testing.T) {
	if !HasAbsoluteDrivePath(`F:\images\icon\a.ico`) {
		t.Fatalf("expected absolute drive path detected")
	}
	if HasAbsoluteDrivePath(`\images\icon\a.ico`) {
		t.Fatalf("did not expect relative path flagged as absolute")
	}
	cases := []struct{ in, want string }{
		{`F:\images\icon\a.ico`, `\images\icon\a.ico`},
		{`images/icon/win10/a.ico`, `\images\icon\win10\a.ico`},
		{`.\images\icon\\a.ico`, `\images\icon\a.ico`},
	}
	for _, tc := range cases {
		if got := NormalizeDriveRelPath(tc.in); got != tc.want {
			t.Errorf("NormalizeDriveRelPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	p, idx := ParseIconSpec(`\images\icon\test.ico, 2`)
	if p != `\images\icon\test.ico` || idx != 2 {
		t.Fatalf("ParseIconSpec got (%q, %d)", p, idx)
	}
}
