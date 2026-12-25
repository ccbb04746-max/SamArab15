package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type LocaleBackup struct {
	Serial        string            `json:"serial"`
	Model         string            `json:"model"`
	CreatedAt     string            `json:"createdAt"`
	SystemLocales string            `json:"systemLocales"`
	ForceRTL      string            `json:"forceRtl"`
	AppLocales    map[string]string `json:"appLocales"`
}

func (a *ADB) SetSystemLocale(serial, locale string) error {
	locale = strings.TrimSpace(locale)
	if locale == "" || !isValidLocaleList(locale) {
		return fmt.Errorf("رمز اللغة غير صالح: %s", locale)
	}
	a.logger.Cmd("adb shell settings put system system_locales " + locale)
	if _, err := a.Shell(8*time.Second, serial, "settings", "put", "system", "system_locales", locale); err != nil {
		return err
	}
	// Also attempt Android 13-15 cmd locale set-system-locales when available (some Samsung builds reject without WRITE_SETTINGS/shell perm).
	if _, err := a.Shell(6*time.Second, serial, "cmd", "locale", "set-system-locales", locale); err != nil {
		a.logger.Warn("ملاحظة: system_locales تم حفظه، لكن cmd locale أعاد تنبيهاً (طبيعي بدون روت في بعض نسخ One UI 7): " + err.Error())
	} else {
		a.logger.OK("تم تطبيق cmd locale set-system-locales بنجاح.")
	}
	a.logger.OK("تم ضبط system_locales على: " + locale)
	return nil
}

func (a *ADB) SetForceRTL(serial string, enabled bool) error {
	val := "0"
	label := "إيقاف"
	if enabled {
		val = "1"
		label = "تفعيل"
	}
	a.logger.Cmd("adb shell settings put global debug.force_rtl " + val)
	if _, err := a.Shell(8*time.Second, serial, "settings", "put", "global", "debug.force_rtl", val); err != nil {
		return err
	}
	a.logger.OK("تم " + label + " إجبار الاتجاه من اليمين إلى اليسار (RTL). قد تحتاج لإعادة فتح التطبيقات أو إعادة تشغيل الهاتف.")
	return nil
}

func (a *ADB) ListPackages(serial, scope string) ([]string, error) {
	args := []string{"pm", "list", "packages"}
	switch scope {
	case "third":
		args = append(args, "-3")
	case "system":
		args = append(args, "-s")
	}
	out, err := a.Shell(12*time.Second, serial, args...)
	if err != nil {
		return nil, err
	}
	pkgs := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "package:") {
			continue
		}
		p := strings.TrimSpace(strings.TrimPrefix(line, "package:"))
		if !isValidPackage(p) {
			continue
		}
		if scope == "samsung" && !strings.HasPrefix(p, "com.samsung.") && !strings.HasPrefix(p, "com.sec.") {
			continue
		}
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	return pkgs, nil
}

func (a *ADB) SetAppLocalesJob(serial string, packages []string, locale string, tracker *JobTracker) error {
	locale = strings.TrimSpace(locale)
	if !isValidLocaleList(locale) {
		return fmt.Errorf("رمز اللغة غير صالح: %s", locale)
	}
	validPkgs := make([]string, 0, len(packages))
	for _, p := range packages {
		p = strings.TrimSpace(p)
		if isValidPackage(p) {
			validPkgs = append(validPkgs, p)
		}
	}
	if len(validPkgs) == 0 {
		return errors.New("لم يتم اختيار أي تطبيقات صالحة")
	}
	if !tracker.Start("تعريب التطبيقات عبر cmd locale", len(validPkgs)) {
		return errors.New("توجد عملية أخرى قيد التنفيذ حالياً")
	}
	go func() {
		action := "تعيين اللغة العربية (" + locale + ")"
		if locale == "" {
			action = "إعادة تعيين لغة التطبيقات للافتراضي"
		}
		a.logger.Info(fmt.Sprintf("بدء %s على %d تطبيق...", action, len(validPkgs)))
		okCount, failCount := 0, 0
		for i, pkg := range validPkgs {
			tracker.Update(i+1, fmt.Sprintf("(%d/%d) %s", i+1, len(validPkgs), pkg), okCount, failCount)
			var cmdArgs []string
			if locale == "" {
				cmdArgs = []string{"cmd", "locale", "set-app-locales", pkg, "--locales", "empty"}
			} else {
				cmdArgs = []string{"cmd", "locale", "set-app-locales", pkg, "--locales", locale}
			}
			_, err := a.Shell(6*time.Second, serial, cmdArgs...)
			if err != nil {
				failCount++
			} else {
				okCount++
			}
		}
		summary := fmt.Sprintf("انتهت العملية: نجح %d / تعذر %d (بعض تطبيقات النظام المحمية ترفض تغيير اللغة)", okCount, failCount)
		a.logger.OK(summary)
		tracker.Finish(summary, "")
	}()
	return nil
}

func (a *ADB) GrantChangeConfig(serial, pkg string) error {
	pkg = strings.TrimSpace(pkg)
	if !isValidPackage(pkg) {
		return fmt.Errorf("اسم الحزمة غير صالح: %s", pkg)
	}
	a.logger.Cmd(fmt.Sprintf("adb shell pm grant %s android.permission.CHANGE_CONFIGURATION", pkg))
	if _, err := a.Shell(8*time.Second, serial, "pm", "grant", pkg, "android.permission.CHANGE_CONFIGURATION"); err != nil {
		return err
	}
	a.logger.OK("تم منح صلاحية CHANGE_CONFIGURATION للحزمة: " + pkg)
	return nil
}

func (a *ADB) BackupLocaleState(serial string) (string, LocaleBackup, error) {
	info, err := a.ReadDeviceInfo(serial)
	if err != nil || !info.Connected {
		return "", LocaleBackup{}, errors.New("الهاتف غير متصل عبر ADB")
	}
	bk := LocaleBackup{
		Serial:        info.Serial,
		Model:         info.Model,
		CreatedAt:     time.Now().Format("2006-01-02 15:04:05"),
		SystemLocales: info.SystemLocales,
		ForceRTL:      info.ForceRTL,
		AppLocales:    make(map[string]string),
	}
	pkgs, _ := a.ListPackages(info.Serial, "third")
	for _, pkg := range pkgs {
		out, err := a.Shell(4*time.Second, info.Serial, "cmd", "locale", "get-app-locales", pkg)
		if err == nil {
			out = strings.TrimSpace(out)
			if out != "" && !strings.Contains(strings.ToLower(out), "empty") {
				// Output looks like: Locales for pkg for user 0 are [ar-YE]
				if i := strings.Index(out, "["); i >= 0 {
					if j := strings.Index(out[i:], "]"); j > 0 {
						val := strings.TrimSpace(out[i+1 : i+j])
						if val != "" {
							bk.AppLocales[pkg] = val
						}
					}
				}
			}
		}
	}
	fname := fmt.Sprintf("backup_%s_%s.json", sanitizeFileName(info.Model), time.Now().Format("20060102_150405"))
	full := filepath.Join(a.BackupsDir(), fname)
	data, err := json.MarshalIndent(bk, "", "  ")
	if err != nil {
		return "", bk, err
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", bk, err
	}
	a.logger.OK("تم حفظ النسخة الاحتياطية: " + fname)
	return fname, bk, nil
}

func (a *ADB) RestoreLocaleState(serial, backupName string) error {
	clean := filepath.Base(backupName)
	full := filepath.Join(a.BackupsDir(), clean)
	data, err := os.ReadFile(full)
	if err != nil {
		return fmt.Errorf("تعذر قراءة ملف النسخة الاحتياطية: %w", err)
	}
	var bk LocaleBackup
	if err := json.Unmarshal(data, &bk); err != nil {
		return err
	}
	if bk.SystemLocales != "" && isValidLocaleList(bk.SystemLocales) {
		_ = a.SetSystemLocale(serial, bk.SystemLocales)
	}
	if bk.ForceRTL == "1" {
		_ = a.SetForceRTL(serial, true)
	} else {
		_ = a.SetForceRTL(serial, false)
	}
	for pkg, loc := range bk.AppLocales {
		if isValidPackage(pkg) && isValidLocaleList(loc) {
			_, _ = a.Shell(5*time.Second, serial, "cmd", "locale", "set-app-locales", pkg, "--locales", loc)
		}
	}
	a.logger.OK("تمت استعادة النسخة الاحتياطية بنجاح: " + clean)
	return nil
}

func (a *ADB) ListBackups() ([]string, error) {
	entries, err := os.ReadDir(a.BackupsDir())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0)
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "backup_") && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out, nil
}

func sanitizeFileName(s string) string {
	out := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, strings.TrimSpace(s))
	if out == "" {
		return "samsung"
	}
	return out
}

func (a *ADB) OpenDeviceIntent(serial, target string) error {
	var action string
	switch target {
	case "settings":
		action = "android.settings.SETTINGS"
	case "locale":
		action = "android.settings.LOCALE_SETTINGS"
	case "input":
		action = "android.settings.INPUT_METHOD_SETTINGS"
	case "developer":
		action = "android.settings.APPLICATION_DEVELOPMENT_SETTINGS"
	case "themes":
		return a.OpenGalaxyThemes(serial)
	default:
		return errors.New("وجهة غير معروفة")
	}
	a.logger.Cmd("adb shell am start -a " + action)
	_, err := a.Shell(8*time.Second, serial, "am", "start", "-a", action)
	return err
}

func (a *ADB) RebootDevice(serial, mode string) error {
	switch mode {
	case "normal", "":
		a.logger.Cmd("adb reboot")
		_, err := a.Run(10*time.Second, serial, "reboot")
		return err
	case "recovery":
		a.logger.Cmd("adb reboot recovery")
		_, err := a.Run(10*time.Second, serial, "reboot", "recovery")
		return err
	case "download":
		a.logger.Cmd("adb reboot download")
		_, err := a.Run(10*time.Second, serial, "reboot", "download")
		return err
	default:
		return errors.New("وضع إعادة التشغيل غير صالح")
	}
}
