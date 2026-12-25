package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestValidators(t *testing.T) {
	if !isValidPackage("com.samsung.android.themestore") {
		t.Fatal("expected valid package")
	}
	if isValidPackage("bad;rm -rf /") {
		t.Fatal("expected invalid package rejected")
	}
	if !isValidLocaleList("ar-YE,en-US") {
		t.Fatal("expected valid locale list")
	}
	if isValidLocaleList("ar-YE;reboot") {
		t.Fatal("expected invalid locale list rejected")
	}
	if !isValidSerial("R5CT12345AB") {
		t.Fatal("expected valid serial")
	}
	if isValidSerial("abc && whoami") {
		t.Fatal("expected invalid serial rejected")
	}
}

func TestFormatOneUI(t *testing.T) {
	if got := formatOneUI("70000"); got != "One UI 7.0" {
		t.Fatalf("got %q, want One UI 7.0", got)
	}
	if got := formatOneUI("60101"); got != "One UI 6.1.1" {
		t.Fatalf("got %q, want One UI 6.1.1", got)
	}
}

func TestClassifyThemeAPK(t *testing.T) {
	cat, ord := classifyThemeAPK("SecSettings_ar.apk")
	if !strings.Contains(cat, "الإعدادات") || ord != 20 {
		t.Fatalf("unexpected classify: %q %d", cat, ord)
	}
	_, baseOrd := classifyThemeAPK("base_theme.apk")
	if baseOrd >= ord {
		t.Fatalf("expected base theme to install before settings overlay")
	}
}

func TestParseAndExportOverlayZip(t *testing.T) {
	xmlInput := `<?xml version="1.0" encoding="utf-8"?>
<resources>
  <string name="settings_label">Settings</string>
  <string name="wifi_settings">Wi-Fi</string>
  <string name="skip_me" translatable="false">Ignore</string>
  <string name="unknown_key">Some custom label</string>
</resources>`

	entries, err := ParseStringsXML("com.android.settings", xmlInput)
	if err != nil {
		t.Fatalf("ParseStringsXML failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 translatable entries, got %d", len(entries))
	}
	if entries[0].Ar != "الإعدادات" {
		t.Fatalf("expected auto-matched Arabic translation, got %q", entries[0].Ar)
	}

	// Test all 3 export modes
	dict := DefaultSamsungOneUI7Dictionary()
	for _, mode := range []string{"resources", "magisk", "fabricate"} {
		data, fname, err := BuildExportZip(mode, dict)
		if err != nil {
			t.Fatalf("BuildExportZip(%s) failed: %v", mode, err)
		}
		if !strings.HasSuffix(fname, ".zip") || len(data) < 100 {
			t.Fatalf("unexpected export output for %s: %s (%d bytes)", mode, fname, len(data))
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("corrupt zip for %s: %v", mode, err)
		}
		if len(zr.File) < 3 {
			t.Fatalf("expected multiple files in %s zip, got %d", mode, len(zr.File))
		}
	}
}
