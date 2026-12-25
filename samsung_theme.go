package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type ThemeAPKItem struct {
	Name     string `json:"name"`
	RelPath  string `json:"relPath"`
	SizeKB   int64  `json:"sizeKb"`
	Category string `json:"category"`
	Order    int    `json:"order"`
}

type ThemePack struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	Kind     string         `json:"kind"` // apk, zip, dir
	TotalKB  int64          `json:"totalKb"`
	APKCount int            `json:"apkCount"`
	Items    []ThemeAPKItem `json:"items"`
}

type TrackedThemeState struct {
	Serial      string   `json:"serial"`
	PackName    string   `json:"packName"`
	InstalledAt string   `json:"installedAt"`
	Packages    []string `json:"packages"`
}

type JobProgress struct {
	Running bool   `json:"running"`
	Task    string `json:"task"`
	Current int    `json:"current"`
	Total   int    `json:"total"`
	Detail  string `json:"detail"`
	Done    bool   `json:"done"`
	Error   string `json:"error"`
	Success int    `json:"success"`
	Failed  int    `json:"failed"`
}

type JobTracker struct {
	mu sync.Mutex
	p  JobProgress
}

func (j *JobTracker) Start(task string, total int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.p.Running {
		return false
	}
	j.p = JobProgress{Running: true, Task: task, Total: total, Detail: "جارٍ البدء..."}
	return true
}

func (j *JobTracker) Update(cur int, detail string, ok, fail int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.p.Current = cur
	j.p.Detail = detail
	j.p.Success = ok
	j.p.Failed = fail
}

func (j *JobTracker) Finish(detail, errMsg string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.p.Running = false
	j.p.Done = true
	j.p.Detail = detail
	j.p.Error = errMsg
}

func (j *JobTracker) Get() JobProgress {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.p
}

func classifyThemeAPK(filename string) (category string, order int) {
	low := strings.ToLower(filename)
	switch {
	case strings.Contains(low, "setting"):
		return "الإعدادات (Settings)", 20
	case strings.Contains(low, "systemui") || strings.Contains(low, "notification") || strings.Contains(low, "quickpanel"):
		return "شريط الإشعارات والنظام (SystemUI)", 21
	case strings.Contains(low, "framework") || strings.Contains(low, "android.apk") || strings.Contains(low, "common"):
		return "النظام الأساسي (Framework)", 10
	case strings.Contains(low, "incall") || strings.Contains(low, "dialer") || strings.Contains(low, "telecom") || strings.Contains(low, "call"):
		return "الهاتف والمكالمات (Dialer/InCall)", 30
	case strings.Contains(low, "messaging") || strings.Contains(low, "mms") || strings.Contains(low, "sms"):
		return "الرسائل (Messages)", 31
	case strings.Contains(low, "contact"):
		return "جهات الاتصال (Contacts)", 32
	case strings.Contains(low, "honeyboard") || strings.Contains(low, "keyboard") || strings.Contains(low, "ime"):
		return "لوحة المفاتيح (Samsung Keyboard)", 33
	case strings.Contains(low, "keyguard") || strings.Contains(low, "lock") || strings.Contains(low, "aod"):
		return "شاشة القفل و AOD", 34
	case strings.Contains(low, "launcher") || strings.Contains(low, "home"):
		return "الشاشة الرئيسية (One UI Home)", 35
	case strings.Contains(low, "clock") || strings.Contains(low, "calendar") || strings.Contains(low, "calculator"):
		return "تطبيقات سامسونج الأساسية", 40
	case strings.Contains(low, "bluetooth") || strings.Contains(low, "wifi") || strings.Contains(low, "nfc") || strings.Contains(low, "telephony"):
		return "الشبكات والاتصال", 41
	case strings.Contains(low, "biometric") || strings.Contains(low, "knox") || strings.Contains(low, "security"):
		return "الأمان والبصمة", 42
	case strings.Contains(low, "base") || strings.Contains(low, "theme") || strings.Contains(low, "main"):
		return "حزمة الثيم الرئيسية (Base Theme)", 1
	default:
		return "ملف ترجمة/موارد نظام (Overlay)", 50
	}
}

func (a *ADB) ThemesDir() string {
	dir := filepath.Join(a.exeDir, "themes")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (a *ADB) BackupsDir() string {
	dir := filepath.Join(a.exeDir, "backups")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

func (a *ADB) ListThemePacks() ([]ThemePack, error) {
	dir := a.ThemesDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	packs := make([]ThemePack, 0)
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if e.Name() == "_extracted" {
				continue
			}
			items := scanDirAPKs(full)
			if len(items) == 0 {
				continue
			}
			var total int64
			for _, it := range items {
				total += it.SizeKB
			}
			packs = append(packs, ThemePack{
				ID:       e.Name(),
				Name:     e.Name(),
				Path:     full,
				Kind:     "dir",
				TotalKB:  total,
				APKCount: len(items),
				Items:    items,
			})
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		info, _ := e.Info()
		var sz int64
		if info != nil {
			sz = info.Size() / 1024
		}
		if ext == ".apk" {
			cat, ord := classifyThemeAPK(e.Name())
			packs = append(packs, ThemePack{
				ID:       e.Name(),
				Name:     e.Name(),
				Path:     full,
				Kind:     "apk",
				TotalKB:  sz,
				APKCount: 1,
				Items: []ThemeAPKItem{{
					Name:     e.Name(),
					RelPath:  e.Name(),
					SizeKB:   sz,
					Category: cat,
					Order:    ord,
				}},
			})
		} else if ext == ".zip" {
			items, err := inspectZipAPKs(full)
			if err != nil || len(items) == 0 {
				continue
			}
			var total int64
			for _, it := range items {
				total += it.SizeKB
			}
			packs = append(packs, ThemePack{
				ID:       e.Name(),
				Name:     e.Name(),
				Path:     full,
				Kind:     "zip",
				TotalKB:  total,
				APKCount: len(items),
				Items:    items,
			})
		}
	}
	sort.Slice(packs, func(i, j int) bool { return strings.ToLower(packs[i].Name) < strings.ToLower(packs[j].Name) })
	return packs, nil
}

func scanDirAPKs(root string) []ThemeAPKItem {
	items := make([]ThemeAPKItem, 0)
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) != ".apk" {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		info, _ := d.Info()
		var sz int64
		if info != nil {
			sz = info.Size() / 1024
		}
		cat, ord := classifyThemeAPK(d.Name())
		items = append(items, ThemeAPKItem{
			Name:     d.Name(),
			RelPath:  filepath.ToSlash(rel),
			SizeKB:   sz,
			Category: cat,
			Order:    ord,
		})
		return nil
	})
	sort.Slice(items, func(i, j int) bool {
		if items[i].Order != items[j].Order {
			return items[i].Order < items[j].Order
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	return items
}

func inspectZipAPKs(zipPath string) ([]ThemeAPKItem, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	items := make([]ThemeAPKItem, 0)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.ToLower(filepath.Ext(f.Name)) != ".apk" {
			continue
		}
		base := filepath.Base(f.Name)
		cat, ord := classifyThemeAPK(base)
		items = append(items, ThemeAPKItem{
			Name:     base,
			RelPath:  f.Name,
			SizeKB:   int64(f.UncompressedSize64 / 1024),
			Category: cat,
			Order:    ord,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Order != items[j].Order {
			return items[i].Order < items[j].Order
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	return items, nil
}

func extractZipAPKs(zipPath, destDir string) ([]string, error) {
	_ = os.RemoveAll(destDir)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	type extracted struct {
		path  string
		order int
		name  string
	}
	list := make([]extracted, 0)
	cleanDest := filepath.Clean(destDir)
	for i, f := range zr.File {
		if f.FileInfo().IsDir() || strings.ToLower(filepath.Ext(f.Name)) != ".apk" {
			continue
		}
		safeBase := filepath.Base(f.Name)
		target := filepath.Join(cleanDest, fmt.Sprintf("%03d_%s", i, safeBase))
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDest+string(os.PathSeparator)) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return nil, err
		}
		_, cpErr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if cpErr != nil {
			return nil, cpErr
		}
		_, ord := classifyThemeAPK(safeBase)
		list = append(list, extracted{path: target, order: ord, name: safeBase})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		return strings.ToLower(list[i].name) < strings.ToLower(list[j].name)
	})
	paths := make([]string, len(list))
	for i, e := range list {
		paths[i] = e.path
	}
	return paths, nil
}

func (a *ADB) resolvePackAPKs(packPath string) (string, []string, func(), error) {
	st, err := os.Stat(packPath)
	if err != nil {
		return "", nil, func() {}, fmt.Errorf("المسار غير موجود: %s", packPath)
	}
	name := filepath.Base(packPath)
	if !st.IsDir() {
		ext := strings.ToLower(filepath.Ext(packPath))
		if ext == ".apk" {
			return name, []string{packPath}, func() {}, nil
		}
		if ext == ".zip" {
			tmpDir := filepath.Join(a.ThemesDir(), "_extracted", fmt.Sprintf("run_%d", time.Now().UnixNano()))
			paths, err := extractZipAPKs(packPath, tmpDir)
			if err != nil {
				return "", nil, func() {}, err
			}
			if len(paths) == 0 {
				_ = os.RemoveAll(tmpDir)
				return "", nil, func() {}, errors.New("ملف ZIP لا يحتوي على أي ملفات APK")
			}
			cleanup := func() { _ = os.RemoveAll(tmpDir) }
			return name, paths, cleanup, nil
		}
		return "", nil, func() {}, errors.New("صيغة الملف غير مدعومة (استخدم .apk أو .zip أو مجلد)")
	}
	items := scanDirAPKs(packPath)
	if len(items) == 0 {
		return "", nil, func() {}, errors.New("المجلد لا يحتوي على ملفات APK")
	}
	paths := make([]string, 0, len(items))
	for _, it := range items {
		paths = append(paths, filepath.Join(packPath, filepath.FromSlash(it.RelPath)))
	}
	return name, paths, func() {}, nil
}

func (a *ADB) trackedThemeFile(serial string) string {
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, serial)
	if safe == "" {
		safe = "default"
	}
	return filepath.Join(a.BackupsDir(), "installed_theme_"+safe+".json")
}

func (a *ADB) LoadTrackedTheme(serial string) (*TrackedThemeState, error) {
	data, err := os.ReadFile(a.trackedThemeFile(serial))
	if err != nil {
		return nil, err
	}
	var st TrackedThemeState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (a *ADB) saveTrackedTheme(st TrackedThemeState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.trackedThemeFile(st.Serial), data, 0o644)
}

func (a *ADB) listPackageSet(serial string) map[string]bool {
	set := make(map[string]bool)
	out, err := a.Shell(10*time.Second, serial, "pm", "list", "packages")
	if err != nil {
		return set
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package:") {
			pkg := strings.TrimSpace(strings.TrimPrefix(line, "package:"))
			if pkg != "" {
				set[pkg] = true
			}
		}
	}
	return set
}

func (a *ADB) InstallThemePackJob(serial, packPath string, openStore bool, tracker *JobTracker) error {
	packName, apkPaths, cleanup, err := a.resolvePackAPKs(packPath)
	if err != nil {
		return err
	}
	if !tracker.Start("تثبيت حزمة ثيم التعريب", len(apkPaths)) {
		cleanup()
		return errors.New("توجد عملية أخرى قيد التنفيذ حالياً")
	}

	go func() {
		defer cleanup()
		a.logger.Info(fmt.Sprintf("بدء تثبيت حزمة الثيم (%s) — عدد الملفات: %d APK", packName, len(apkPaths)))
		before := a.listPackageSet(serial)
		okCount, failCount := 0, 0

		for i, apk := range apkPaths {
			base := filepath.Base(apk)
			tracker.Update(i+1, fmt.Sprintf("جارٍ تثبيت (%d/%d): %s", i+1, len(apkPaths), base), okCount, failCount)
			a.logger.Cmd("adb install -r -d " + base)
			out, instErr := a.Run(45*time.Second, serial, "install", "-r", "-d", apk)
			if instErr != nil {
				failCount++
				a.logger.Err(fmt.Sprintf("فشل تثبيت %s: %v", base, instErr))
			} else {
				okCount++
				if out != "" {
					a.logger.OK(fmt.Sprintf("تم تثبيت %s (%s)", base, out))
				} else {
					a.logger.OK("تم تثبيت " + base)
				}
			}
		}

		after := a.listPackageSet(serial)
		added := make([]string, 0)
		for pkg := range after {
			if !before[pkg] {
				added = append(added, pkg)
			}
		}
		sort.Strings(added)
		if len(added) > 0 {
			prev, _ := a.LoadTrackedTheme(serial)
			merged := make(map[string]bool)
			if prev != nil {
				for _, p := range prev.Packages {
					merged[p] = true
				}
			}
			for _, p := range added {
				merged[p] = true
			}
			allTracked := make([]string, 0, len(merged))
			for p := range merged {
				allTracked = append(allTracked, p)
			}
			sort.Strings(allTracked)
			_ = a.saveTrackedTheme(TrackedThemeState{
				Serial:      serial,
				PackName:    packName,
				InstalledAt: time.Now().Format("2006-01-02 15:04:05"),
				Packages:    allTracked,
			})
			a.logger.Info(fmt.Sprintf("تم تسجيل %d حزمة جديدة لتسهيل إزالتها لاحقاً.", len(added)))
		}

		if openStore && okCount > 0 {
			a.logger.Info("جارٍ فتح تطبيق Galaxy Themes على الهاتف...")
			_ = a.OpenGalaxyThemes(serial)
		}

		msg := fmt.Sprintf("اكتمل التثبيت: نجح %d / فشل %d", okCount, failCount)
		if failCount == 0 {
			a.logger.OK(msg)
		} else {
			a.logger.Warn(msg)
		}
		tracker.Finish(msg, "")
	}()
	return nil
}

func (a *ADB) UninstallTrackedTheme(serial string) (int, int, error) {
	st, err := a.LoadTrackedTheme(serial)
	if err != nil || len(st.Packages) == 0 {
		return 0, 0, errors.New("لا توجد حزم ثيم مسجّلة لهذا الجهاز لحذفها")
	}
	okCount, failCount := 0, 0
	for _, pkg := range st.Packages {
		if !isValidPackage(pkg) {
			continue
		}
		a.logger.Cmd("adb uninstall " + pkg)
		if _, uErr := a.Run(15*time.Second, serial, "uninstall", pkg); uErr != nil {
			failCount++
			a.logger.Warn(fmt.Sprintf("تعذر حذف %s: %v", pkg, uErr))
		} else {
			okCount++
			a.logger.OK("تم حذف " + pkg)
		}
	}
	if okCount > 0 && failCount == 0 {
		_ = os.Remove(a.trackedThemeFile(serial))
	}
	return okCount, failCount, nil
}

func (a *ADB) OpenGalaxyThemes(serial string) error {
	a.logger.Cmd("adb shell am start -a android.intent.action.VIEW -d themestore://MyStuff")
	if _, err := a.Shell(8*time.Second, serial, "am", "start", "-a", "android.intent.action.VIEW", "-d", "themestore://MyStuff"); err == nil {
		return nil
	}
	a.logger.Cmd("adb shell monkey -p com.samsung.android.themestore -c android.intent.category.LAUNCHER 1")
	_, err := a.Shell(8*time.Second, serial, "monkey", "-p", "com.samsung.android.themestore", "-c", "android.intent.category.LAUNCHER", "1")
	return err
}

func (a *ADB) SetSamsungThemePackagesEnabled(serial string, enable bool) (string, error) {
	pkgs := []string{"com.samsung.android.themestore", "com.samsung.android.themecenter"}
	verb := "disable-user"
	actionAR := "تعطيل"
	if enable {
		verb = "enable"
		actionAR = "إعادة تفعيل"
	}
	notes := make([]string, 0)
	for _, pkg := range pkgs {
		a.logger.Cmd(fmt.Sprintf("adb shell pm %s --user 0 %s", verb, pkg))
		out, err := a.Shell(8*time.Second, serial, "pm", verb, "--user", "0", pkg)
		if err != nil {
			msg := fmt.Sprintf("%s (%s): %v", pkg, actionAR, err)
			a.logger.Warn(msg)
			notes = append(notes, msg)
		} else {
			msg := fmt.Sprintf("%s: %s", pkg, out)
			a.logger.OK(msg)
			notes = append(notes, msg)
		}
	}
	return strings.Join(notes, "\n"), nil
}
