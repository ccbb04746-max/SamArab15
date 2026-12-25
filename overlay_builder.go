package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"html"
	"sort"
	"strings"
)

type xmlResources struct {
	XMLName xml.Name    `xml:"resources"`
	Strings []xmlString `xml:"string"`
}

type xmlString struct {
	Name         string `xml:"name,attr"`
	Translatable string `xml:"translatable,attr"`
	Value        string `xml:",innerxml"`
}

func ParseStringsXML(pkg, content string) ([]TranslationEntry, error) {
	if pkg == "" {
		pkg = "com.android.settings"
	}
	var res xmlResources
	if err := xml.Unmarshal([]byte(content), &res); err != nil {
		return nil, fmt.Errorf("صيغة strings.xml غير صالحة: %w", err)
	}
	dict := DefaultSamsungOneUI7Dictionary()
	byPkgKey := make(map[string]string)
	byEn := make(map[string]string)
	for _, d := range dict {
		byPkgKey[d.Package+"|"+d.Key] = d.Ar
		byEn[strings.ToLower(strings.TrimSpace(d.En))] = d.Ar
	}

	out := make([]TranslationEntry, 0, len(res.Strings))
	for _, s := range res.Strings {
		if strings.EqualFold(s.Translatable, "false") || strings.TrimSpace(s.Name) == "" {
			continue
		}
		enVal := strings.TrimSpace(html.UnescapeString(s.Value))
		arVal := byPkgKey[pkg+"|"+s.Name]
		if arVal == "" {
			arVal = byEn[strings.ToLower(enVal)]
		}
		out = append(out, TranslationEntry{
			Package: pkg,
			Key:     strings.TrimSpace(s.Name),
			En:      enVal,
			Ar:      arVal,
		})
	}
	return out, nil
}

func escapeAndroidXMLText(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "'", "\\'")
	return s
}

func escapeXMLAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func safeOverlayPkgSuffix(target string) string {
	var b strings.Builder
	for _, r := range target {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func groupEntriesByPackage(entries []TranslationEntry) (map[string][]TranslationEntry, []string) {
	groups := make(map[string][]TranslationEntry)
	for _, e := range entries {
		pkg := strings.TrimSpace(e.Package)
		key := strings.TrimSpace(e.Key)
		ar := strings.TrimSpace(e.Ar)
		if pkg == "" || key == "" || ar == "" {
			continue
		}
		groups[pkg] = append(groups[pkg], TranslationEntry{Package: pkg, Key: key, En: e.En, Ar: ar})
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return groups, keys
}

func buildStringsXML(items []TranslationEntry) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString("<resources>\n")
	for _, it := range items {
		b.WriteString(fmt.Sprintf(`    <string name="%s">%s</string>`+"\n", escapeXMLAttr(it.Key), escapeAndroidXMLText(it.Ar)))
	}
	b.WriteString("</resources>\n")
	return b.String()
}

func buildOverlayManifestXML(targetPkg, overlayPkg string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android"
    package="%s"
    android:versionCode="1"
    android:versionName="1.0">
    <application
        android:hasCode="false"
        android:label="SamArab15 %s" />
    <overlay
        android:targetPackage="%s"
        android:isStatic="false"
        android:priority="10"
        android:resourcesMap="@xml/overlays" />
</manifest>
`, escapeXMLAttr(overlayPkg), escapeXMLAttr(targetPkg), escapeXMLAttr(targetPkg))
}

func buildOverlaysMapXML(items []TranslationEntry) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString("<overlay>\n")
	for _, it := range items {
		b.WriteString(fmt.Sprintf(`    <item target="string/%s" value="@string/%s" />`+"\n", escapeXMLAttr(it.Key), escapeXMLAttr(it.Key)))
	}
	b.WriteString("</overlay>\n")
	return b.String()
}

func BuildExportZip(mode string, entries []TranslationEntry) ([]byte, string, error) {
	groups, pkgOrder := groupEntriesByPackage(entries)
	if len(pkgOrder) == 0 {
		return nil, "", fmt.Errorf("لا توجد نصوص مترجمة بالعربية للتصدير")
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeFile := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(body))
		return err
	}

	filename := "SamArab15_export.zip"
	switch mode {
	case "resources":
		filename = "SamArab15_OneUI7_values_ar.zip"
		for _, pkg := range pkgOrder {
			if err := writeFile(fmt.Sprintf("resources/%s/res/values-ar/strings.xml", pkg), buildStringsXML(groups[pkg])); err != nil {
				return nil, "", err
			}
		}
		_ = writeFile("README_AR.txt",
			"حزمة موارد strings.xml العربية لسامسونج One UI 7 (Android 15)\r\n"+
				"------------------------------------------------------------\r\n"+
				"تحتوي على ملفات res/values-ar/strings.xml مقسّمة حسب اسم كل حزمة.\r\n"+
				"يمكن استيرادها داخل أي مشروع ثيم/APK أو أداة بناء RRO.\r\n")

	case "magisk":
		filename = "SamArab15_Magisk_RRO_Source.zip"
		_ = writeFile("module/module.prop",
			"id=samarab15_oneui7_ar\n"+
				"name=SamArab15 - Samsung One UI 7 Arabic RRO\n"+
				"version=v1.0\n"+
				"versionCode=1\n"+
				"author=SamArab15\n"+
				"description=Arabic RRO translation overlays for Samsung Android 15 (One UI 7).\n")
		_ = writeFile("module/customize.sh",
			"ui_print \"***********************************\"\n"+
				"ui_print \" SamArab15 - Samsung One UI 7 AR   \"\n"+
				"ui_print \"***********************************\"\n"+
				"ui_print \"- Installing Arabic RRO overlays...\"\n"+
				"set_perm_recursive $MODPATH/system/product/overlay 0 0 0755 0644\n")
		var buildSh strings.Builder
		buildSh.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n")
		buildSh.WriteString("# Requires Android SDK build-tools 35 (aapt2, zipalign, apksigner) and android-35 android.jar\n")
		buildSh.WriteString("AAPT2=\"${AAPT2:-aapt2}\"\nANDROID_JAR=\"${ANDROID_JAR:-/opt/android-sdk/platforms/android-35/android.jar}\"\n")
		buildSh.WriteString("mkdir -p module/system/product/overlay build_tmp\n\n")

		for _, pkg := range pkgOrder {
			suffix := safeOverlayPkgSuffix(pkg)
			overlayPkg := "com.samarab15.overlay." + suffix
			srcDir := "rro_sources/" + pkg
			_ = writeFile(srcDir+"/AndroidManifest.xml", buildOverlayManifestXML(pkg, overlayPkg))
			_ = writeFile(srcDir+"/res/values/strings.xml", buildStringsXML(groups[pkg]))
			_ = writeFile(srcDir+"/res/xml/overlays.xml", buildOverlaysMapXML(groups[pkg]))

			buildSh.WriteString(fmt.Sprintf("echo \"Building %s...\"\n", overlayPkg))
			buildSh.WriteString(fmt.Sprintf("\"$AAPT2\" compile --dir \"%s/res\" -o \"build_tmp/%s.zip\"\n", srcDir, suffix))
			buildSh.WriteString(fmt.Sprintf("\"$AAPT2\" link -I \"$ANDROID_JAR\" --manifest \"%s/AndroidManifest.xml\" -o \"build_tmp/%s.unsigned.apk\" \"build_tmp/%s.zip\"\n", srcDir, suffix, suffix))
		}
		buildSh.WriteString("\necho \"Sign each APK in build_tmp/*.unsigned.apk with apksigner and move to module/system/product/overlay/\"\n")
		buildSh.WriteString("echo \"Then zip the contents of module/ and flash in Magisk or KernelSU.\"\n")
		_ = writeFile("build_overlays.sh", buildSh.String())
		_ = writeFile("README_AR.txt",
			"مشروع موديول Magisk / KernelSU RRO لتعريب سامسونج One UI 7 (Android 15)\r\n"+
				"------------------------------------------------------------------------\r\n"+
				"1) يحتوي المجلد rro_sources على ملفات AndroidManifest.xml و res/xml/overlays.xml و res/values/strings.xml.\r\n"+
				"2) نفّذ build_overlays.sh مع Android SDK 35 لبناء ملفات APK وتوقيعها.\r\n"+
				"3) ضع الـ APKs الموقّعة داخل module/system/product/overlay/ واضغط محتوى module ثم ثبّته عبر Magisk أو KernelSU.\r\n")

	case "fabricate":
		filename = "SamArab15_Android15_Fabricate.zip"
		var sh strings.Builder
		var bat strings.Builder
		var dis strings.Builder
		sh.WriteString("#!/system/bin/sh\n# Android 14/15 Fabricated String Overlays (TYPE_STRING = 0x03)\n")
		sh.WriteString("# Note: shell-owned fabricated overlays reset on reboot unless registered with root as android.\n\n")
		bat.WriteString("@echo off\r\nchcp 65001 >nul\r\necho Pushing and applying SamArab15 fabricated string overlays via ADB...\r\n")
		bat.WriteString("adb push apply_ar_overlays.sh /data/local/tmp/apply_ar_overlays.sh\r\n")
		bat.WriteString("if errorlevel 1 (\r\n  echo Failed to push script. Check ADB connection.\r\n  pause\r\n  exit /b 1\r\n)\r\n")
		bat.WriteString("adb shell sh /data/local/tmp/apply_ar_overlays.sh\r\n")
		dis.WriteString("#!/system/bin/sh\n# Disable SamArab15 fabricated overlays\n\n")

		for _, pkg := range pkgOrder {
			suffix := safeOverlayPkgSuffix(pkg)
			ovName := "samarab15_ar_" + suffix
			cmdArgs := []string{"cmd", "overlay", "fabricate", "--target", pkg, "--name", ovName}
			for _, it := range groups[pkg] {
				cmdArgs = append(cmdArgs, fmt.Sprintf("%s:string/%s", pkg, it.Key), "0x03", posixSingleQuote(it.Ar))
			}
			line := strings.Join(cmdArgs, " ")
			sh.WriteString(line + "\n")
			sh.WriteString(fmt.Sprintf("cmd overlay enable --user 0 com.android.shell:%s\n\n", ovName))
			dis.WriteString(fmt.Sprintf("cmd overlay disable --user 0 com.android.shell:%s\n", ovName))
		}
		bat.WriteString("echo Done!\r\npause\r\n")
		_ = writeFile("apply_ar_overlays.sh", sh.String())
		_ = writeFile("apply_ar_overlays.bat", bat.String())
		_ = writeFile("disable_ar_overlays.sh", dis.String())
		_ = writeFile("README_AR.txt",
			"سكربت Fabricated Overlays لأندرويد 14/15 (Samsung One UI 7)\r\n"+
				"------------------------------------------------------------\r\n"+
				"- يستخدم ميزة cmd overlay fabricate بنوع TYPE_STRING (0x03) لتبديل النصوص.\r\n"+
				"- ملاحظة مهمة في أندرويد 15: الـ Overlays المنشأة بحساب shell العادي (بدون روت) قد يرفضها بعض النظام أو يحذفها بعد إعادة التشغيل.\r\n"+
				"- لإرجاع النصوص الأصلية نفّذ disable_ar_overlays.sh أو أعد تشغيل الهاتف.\r\n"+
				"- تأكد من تطابق أسماء المفاتيح (string/name) مع نسخة السوفت وير على جهازك.\r\n")
	default:
		return nil, "", fmt.Errorf("وضع التصدير غير معروف: %s", mode)
	}

	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), filename, nil
}

