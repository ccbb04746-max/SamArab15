package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const googlePlatformToolsWinURL = "https://dl.google.com/android/repository/platform-tools-latest-windows.zip"

var (
	rePackage = regexp.MustCompile(`^[a-zA-Z0-9_]+(\.[a-zA-Z0-9_]+)+$`)
	reLocale  = regexp.MustCompile(`^[a-zA-Z]{2,3}(-[a-zA-Z0-9]{2,8})*$`)
	reSerial  = regexp.MustCompile(`^[a-zA-Z0-9._:\-]+$`)
)

func isValidPackage(p string) bool {
	return rePackage.MatchString(p)
}

func isValidLocaleList(list string) bool {
	list = strings.TrimSpace(list)
	if list == "" {
		return true
	}
	for _, part := range strings.Split(list, ",") {
		if !reLocale.MatchString(strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

func isValidSerial(s string) bool {
	return s == "" || reSerial.MatchString(s)
}

type ADBDevice struct {
	Serial string `json:"serial"`
	State  string `json:"state"` // device, unauthorized, offline, etc.
	Model  string `json:"model"`
	Label  string `json:"label"`
}

type DeviceInfo struct {
	Connected       bool     `json:"connected"`
	Serial          string   `json:"serial"`
	State           string   `json:"state"`
	IsSamsung       bool     `json:"isSamsung"`
	Manufacturer    string   `json:"manufacturer"`
	Brand           string   `json:"brand"`
	Model           string   `json:"model"`
	Device          string   `json:"device"`
	AndroidVersion  string   `json:"androidVersion"`
	SDK             string   `json:"sdk"`
	OneUIRaw        string   `json:"oneUiRaw"`
	OneUIVersion    string   `json:"oneUiVersion"`
	CSC             string   `json:"csc"`
	CountryISO      string   `json:"countryIso"`
	CarrierID       string   `json:"carrierId"`
	BuildID         string   `json:"buildId"`
	SecurityPatch   string   `json:"securityPatch"`
	Baseband        string   `json:"baseband"`
	ABI             string   `json:"abi"`
	Fingerprint     string   `json:"fingerprint"`
	PersistLocale   string   `json:"persistLocale"`
	ProductLocale   string   `json:"productLocale"`
	SystemLocales   string   `json:"systemLocales"`
	ForceRTL        string   `json:"forceRtl"`
	HasRoot         bool     `json:"hasRoot"`
	BootloaderLock  string   `json:"bootloaderLock"`
	ThemeStoreState string   `json:"themeStoreState"`
	ThemeServiceSt  string   `json:"themeServiceState"`
	HasArabicSys    bool     `json:"hasArabicSystem"`
	DefaultIME      string   `json:"defaultIme"`
	EnabledIMEs     []string `json:"enabledImes"`
	Warnings        []string `json:"warnings"`
	ReadAt          string   `json:"readAt"`
}

type ADB struct {
	mu     sync.Mutex
	path   string
	exeDir string
	logger *Logger
}

func NewADB(exeDir string, logger *Logger) *ADB {
	a := &ADB{
		exeDir: exeDir,
		logger: logger,
	}
	a.path = a.autoDetect()
	return a
}

func (a *ADB) autoDetect() string {
	name := "adb"
	if runtime.GOOS == "windows" {
		name = "adb.exe"
	}
	candidates := []string{
		filepath.Join(a.exeDir, "platform-tools", name),
		filepath.Join(a.exeDir, name),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	if p, err := exec.LookPath("adb"); err == nil {
		return p
	}
	return ""
}

func (a *ADB) Path() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.path == "" {
		a.path = a.autoDetect()
	}
	return a.path
}

func (a *ADB) SetPath(p string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		a.mu.Lock()
		a.path = a.autoDetect()
		a.mu.Unlock()
		return nil
	}
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return fmt.Errorf("ملف adb غير موجود في المسار المحدد: %s", p)
	}
	a.mu.Lock()
	a.path = p
	a.mu.Unlock()
	a.logger.OK("تم تحديث مسار ADB: " + p)
	return nil
}

func (a *ADB) Version() string {
	p := a.Path()
	if p == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, "version")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 0 {
		return strings.TrimSpace(lines[0])
	}
	return ""
}

func (a *ADB) Run(timeout time.Duration, serial string, args ...string) (string, error) {
	p := a.Path()
	if p == "" {
		return "", errors.New("لم يتم العثور على أداة adb.exe — ضعها في مجلد platform-tools أو استخدم زر التحميل")
	}
	if !isValidSerial(serial) {
		return "", errors.New("معرّف الجهاز غير صالح")
	}
	fullArgs := make([]string, 0, len(args)+2)
	if serial != "" {
		fullArgs = append(fullArgs, "-s", serial)
	}
	fullArgs = append(fullArgs, args...)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, p, fullArgs...)
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	combined := strings.TrimSpace(stdout.String())
	errText := strings.TrimSpace(stderr.String())
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return combined, fmt.Errorf("انتهت مهلة الأمر: %s", strings.Join(args, " "))
		}
		if errText != "" {
			if combined != "" {
				return combined, fmt.Errorf("%s | %s", errText, combined)
			}
			return combined, errors.New(errText)
		}
		return combined, err
	}
	return combined, nil
}

func (a *ADB) Shell(timeout time.Duration, serial string, args ...string) (string, error) {
	shArgs := append([]string{"shell"}, args...)
	return a.Run(timeout, serial, shArgs...)
}

func (a *ADB) Devices() ([]ADBDevice, error) {
	out, err := a.Run(8*time.Second, "", "devices", "-l")
	if err != nil {
		return nil, err
	}
	devs := make([]ADBDevice, 0)
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "List of devices") || strings.HasPrefix(line, "*") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		d := ADBDevice{
			Serial: fields[0],
			State:  fields[1],
		}
		for _, f := range fields[2:] {
			if strings.HasPrefix(f, "model:") {
				d.Model = strings.TrimPrefix(f, "model:")
			}
		}
		if d.Model != "" {
			d.Label = fmt.Sprintf("%s (%s)", d.Model, d.Serial)
		} else {
			d.Label = d.Serial
		}
		devs = append(devs, d)
	}
	return devs, nil
}

func formatOneUI(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "غير معروف"
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 10000 {
		return raw
	}
	major := n / 10000
	minor := (n % 10000) / 100
	patch := n % 100
	if patch > 0 {
		return fmt.Sprintf("One UI %d.%d.%d", major, minor, patch)
	}
	return fmt.Sprintf("One UI %d.%d", major, minor)
}

func (a *ADB) ReadDeviceInfo(serial string) (DeviceInfo, error) {
	info := DeviceInfo{
		Serial: serial,
		ReadAt: time.Now().Format("15:04:05"),
	}
	devs, err := a.Devices()
	if err != nil {
		return info, err
	}
	if len(devs) == 0 {
		return info, nil
	}
	var chosen *ADBDevice
	for i := range devs {
		if serial == "" || devs[i].Serial == serial {
			chosen = &devs[i]
			break
		}
	}
	if chosen == nil {
		chosen = &devs[0]
	}
	info.Serial = chosen.Serial
	info.State = chosen.State
	if chosen.State != "device" {
		if chosen.State == "unauthorized" {
			info.Warnings = append(info.Warnings, "الهاتف غير مصرح به: اقبل نافذة السماح بتصحيح USB على شاشة الهاتف.")
		} else if chosen.State == "offline" {
			info.Warnings = append(info.Warnings, "الهاتف في وضع offline: أعد توصيل كابل USB أو أعد تشغيل تصحيح USB.")
		}
		return info, nil
	}
	info.Connected = true

	getProp := func(k string) string {
		v, err := a.Shell(5*time.Second, info.Serial, "getprop", k)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(v)
	}

	info.Manufacturer = getProp("ro.product.manufacturer")
	info.Brand = getProp("ro.product.brand")
	info.Model = getProp("ro.product.model")
	info.Device = getProp("ro.product.device")
	info.AndroidVersion = getProp("ro.build.version.release")
	info.SDK = getProp("ro.build.version.sdk")
	info.OneUIRaw = getProp("ro.build.version.oneui")
	info.OneUIVersion = formatOneUI(info.OneUIRaw)
	info.CSC = getProp("ro.csc.sales_code")
	if info.CSC == "" {
		info.CSC = getProp("ril.sales_code")
	}
	if info.CSC == "" {
		info.CSC = getProp("ro.boot.sales_code")
	}
	info.CountryISO = getProp("ro.csc.countryiso_code")
	info.CarrierID = getProp("ro.boot.carrierid")
	info.BuildID = getProp("ro.build.display.id")
	info.SecurityPatch = getProp("ro.build.version.security_patch")
	info.Baseband = getProp("gsm.version.baseband")
	info.ABI = getProp("ro.product.cpu.abi")
	info.Fingerprint = getProp("ro.build.fingerprint")
	info.PersistLocale = getProp("persist.sys.locale")
	info.ProductLocale = getProp("ro.product.locale")
	info.BootloaderLock = getProp("ro.boot.flash.locked")

	m := strings.ToLower(info.Manufacturer + " " + info.Brand)
	info.IsSamsung = strings.Contains(m, "samsung")

	if v, err := a.Shell(5*time.Second, info.Serial, "settings", "get", "system", "system_locales"); err == nil {
		if strings.TrimSpace(v) != "null" {
			info.SystemLocales = strings.TrimSpace(v)
		}
	}
	if v, err := a.Shell(5*time.Second, info.Serial, "settings", "get", "global", "debug.force_rtl"); err == nil {
		info.ForceRTL = strings.TrimSpace(v)
	}
	if v, err := a.Shell(5*time.Second, info.Serial, "settings", "get", "secure", "default_input_method"); err == nil {
		info.DefaultIME = strings.TrimSpace(v)
	}
	if v, err := a.Shell(5*time.Second, info.Serial, "ime", "list", "-s"); err == nil {
		for _, line := range strings.Split(v, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				info.EnabledIMEs = append(info.EnabledIMEs, line)
			}
		}
	}
	if v, err := a.Shell(5*time.Second, info.Serial, "su", "-c", "id"); err == nil && strings.Contains(v, "uid=0") {
		info.HasRoot = true
	}

	info.ThemeStoreState = a.checkPackageState(info.Serial, "com.samsung.android.themestore")
	info.ThemeServiceSt = a.checkPackageState(info.Serial, "com.samsung.android.themecenter")

	// Check if Arabic locale appears in current system locales
	locCheck := strings.ToLower(info.SystemLocales + " " + info.PersistLocale)
	if strings.Contains(locCheck, "ar-") || strings.HasPrefix(locCheck, "ar") {
		info.HasArabicSys = true
	}

	if !info.IsSamsung {
		info.Warnings = append(info.Warnings, "هذا الجهاز ليس من شركة سامسونج. هذه الأداة مخصّصة لأجهزة Samsung Galaxy.")
	}
	if info.AndroidVersion != "" && info.AndroidVersion != "15" {
		info.Warnings = append(info.Warnings, fmt.Sprintf("إصدار أندرويد المكتشف هو %s (الأداة مصمّمة أساساً لأندرويد 15 / One UI 7).", info.AndroidVersion))
	}
	if info.IsSamsung && info.AndroidVersion == "15" {
		info.Warnings = append(info.Warnings, "تذكير One UI 7: تأكد من إيقاف الحظر التلقائي (Auto Blocker) مؤقتاً قبل تثبيت حزم الثيمات عبر USB.")
	}

	return info, nil
}

func (a *ADB) checkPackageState(serial, pkg string) string {
	enabledOut, err1 := a.Shell(5*time.Second, serial, "pm", "list", "packages", "-e", pkg)
	if err1 == nil {
		for _, line := range strings.Split(enabledOut, "\n") {
			if strings.TrimSpace(line) == "package:"+pkg {
				return "enabled"
			}
		}
	}
	disabledOut, err2 := a.Shell(5*time.Second, serial, "pm", "list", "packages", "-d", pkg)
	if err2 == nil {
		for _, line := range strings.Split(disabledOut, "\n") {
			if strings.TrimSpace(line) == "package:"+pkg {
				return "disabled"
			}
		}
	}
	return "not_found"
}

func (a *ADB) DownloadPlatformTools() (string, error) {
	if runtime.GOOS != "windows" {
		return "", errors.New("التحميل التلقائي مخصّص لنسخة ويندوز؛ على لينكس ثبّت android-tools-adb")
	}
	a.logger.Info("جارٍ تحميل أدوات ADB الرسمية من Google...")
	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Get(googlePlatformToolsWinURL)
	if err != nil {
		return "", fmt.Errorf("تعذر التحميل من Google: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("استجابة غير متوقعة من الخادم: HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("ملف ZIP تالف: %w", err)
	}

	destBase := filepath.Clean(a.exeDir)
	for _, f := range zr.File {
		rel := filepath.Clean(f.Name)
		if strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			continue
		}
		target := filepath.Join(destBase, rel)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), destBase+string(os.PathSeparator)) {
			continue
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(target, 0o755)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		out.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}

	adbExe := filepath.Join(a.exeDir, "platform-tools", "adb.exe")
	if err := a.SetPath(adbExe); err != nil {
		return "", err
	}
	a.logger.OK("تم تحميل وتجهيز platform-tools بنجاح!")
	return adbExe, nil
}
