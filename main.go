package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var webFS embed.FS

type AppServer struct {
	adb     *ADB
	logger  *Logger
	tracker *JobTracker
	token   string
	url     string
}

func generateToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"ok": false, "error": msg})
}

func (s *AppServer) requireLocal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-SamArab-Token") != s.token {
			// Allow query token for file download links
			if r.URL.Query().Get("token") != s.token {
				writeErr(w, http.StatusForbidden, "طلب غير مصرح به")
				return
			}
		}
		next(w, r)
	}
}

func (s *AppServer) routes() http.Handler {
	mux := http.NewServeMux()

	// Serve embedded web assets, injecting session token into index.html
	sub, _ := fs.Sub(webFS, "web")
	fileSrv := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			data, err := fs.ReadFile(sub, "index.html")
			if err != nil {
				http.Error(w, "not found", 404)
				return
			}
			html := strings.ReplaceAll(string(data), "__SAMARAB_TOKEN__", s.token)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(html))
			return
		}
		fileSrv.ServeHTTP(w, r)
	})

	// API: Status & ADB
	mux.HandleFunc("/api/status", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		adbPath := s.adb.Path()
		writeJSON(w, 200, map[string]any{
			"ok":         true,
			"adbPath":    adbPath,
			"adbFound":   adbPath != "",
			"adbVersion": s.adb.Version(),
			"os":         runtime.GOOS,
			"themesDir":  s.adb.ThemesDir(),
			"backupsDir": s.adb.BackupsDir(),
			"job":        s.tracker.Get(),
		})
	}))

	mux.HandleFunc("/api/adb/set-path", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.SetPath(body.Path); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "adbPath": s.adb.Path(), "adbVersion": s.adb.Version()})
	}))

	mux.HandleFunc("/api/adb/download", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.adb.DownloadPlatformTools()
		if err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "adbPath": p, "adbVersion": s.adb.Version()})
	}))

	// API: Devices & Device Info
	mux.HandleFunc("/api/devices", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		devs, err := s.adb.Devices()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "devices": devs})
	}))

	mux.HandleFunc("/api/device/info", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		serial := r.URL.Query().Get("serial")
		info, err := s.adb.ReadDeviceInfo(serial)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		tracked, _ := s.adb.LoadTrackedTheme(info.Serial)
		writeJSON(w, 200, map[string]any{"ok": true, "info": info, "trackedTheme": tracked})
	}))

	mux.HandleFunc("/api/device/intent", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.OpenDeviceIntent(body.Serial, body.Target); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/device/reboot", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
			Mode   string `json:"mode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.RebootDevice(body.Serial, body.Mode); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	// API: Theme Packs & Installer
	mux.HandleFunc("/api/themes", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		packs, err := s.adb.ListThemePacks()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "packs": packs, "themesDir": s.adb.ThemesDir()})
	}))

	mux.HandleFunc("/api/themes/upload", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(512 << 20); err != nil {
			writeErr(w, 400, "تعذر قراءة الملف المرفوع")
			return
		}
		files := r.MultipartForm.File["files"]
		if len(files) == 0 {
			writeErr(w, 400, "لم يتم اختيار أي ملفات")
			return
		}
		saved := 0
		var dest string
		if len(files) == 1 && strings.ToLower(filepath.Ext(files[0].Filename)) == ".zip" {
			fh := files[0]
			src, err := fh.Open()
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			defer src.Close()
			base := filepath.Base(fh.Filename)
			dest = filepath.Join(s.adb.ThemesDir(), base)
			out, err := os.Create(dest)
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			_, err = io.Copy(out, src)
			out.Close()
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			saved = 1
		} else {
			folderName := strings.TrimSpace(r.FormValue("packName"))
			if folderName == "" {
				folderName = "theme_" + time.Now().Format("20060102_150405")
			}
			folderName = sanitizeFileName(folderName)
			dest = filepath.Join(s.adb.ThemesDir(), folderName)
			_ = os.MkdirAll(dest, 0o755)
			for _, fh := range files {
				if strings.ToLower(filepath.Ext(fh.Filename)) != ".apk" {
					continue
				}
				src, err := fh.Open()
				if err != nil {
					continue
				}
				outPath := filepath.Join(dest, filepath.Base(fh.Filename))
				out, err := os.Create(outPath)
				if err != nil {
					src.Close()
					continue
				}
				_, _ = io.Copy(out, src)
				src.Close()
				out.Close()
				saved++
			}
		}
		if saved == 0 {
			writeErr(w, 400, "لم يتم حفظ أي ملف .apk أو .zip صالح")
			return
		}
		s.logger.OK(fmt.Sprintf("تم استيراد حزمة الثيم (%d ملف) داخل مجلد themes.", saved))
		packs, _ := s.adb.ListThemePacks()
		writeJSON(w, 200, map[string]any{"ok": true, "saved": saved, "packs": packs})
	}))

	mux.HandleFunc("/api/themes/install", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial    string `json:"serial"`
			PackPath  string `json:"packPath"`
			OpenStore bool   `json:"openStore"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.InstallThemePackJob(body.Serial, body.PackPath, body.OpenStore, s.tracker); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/themes/uninstall", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		okC, failC, err := s.adb.UninstallTrackedTheme(body.Serial)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "removed": okC, "failed": failC})
	}))

	mux.HandleFunc("/api/themes/store-state", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
			Enable bool   `json:"enable"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		notes, err := s.adb.SetSamsungThemePackagesEnabled(body.Serial, body.Enable)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "notes": notes})
	}))

	// API: Locale Engine
	mux.HandleFunc("/api/locale/system", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
			Locale string `json:"locale"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.SetSystemLocale(body.Serial, body.Locale); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/locale/rtl", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial  string `json:"serial"`
			Enabled bool   `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.SetForceRTL(body.Serial, body.Enabled); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/packages", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		serial := r.URL.Query().Get("serial")
		scope := r.URL.Query().Get("scope")
		pkgs, err := s.adb.ListPackages(serial, scope)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "packages": pkgs})
	}))

	mux.HandleFunc("/api/locale/apps", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial   string   `json:"serial"`
			Packages []string `json:"packages"`
			Locale   string   `json:"locale"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.SetAppLocalesJob(body.Serial, body.Packages, body.Locale, s.tracker); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/locale/grant-config", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial  string `json:"serial"`
			Package string `json:"package"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.GrantChangeConfig(body.Serial, body.Package); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/backups", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		list, err := s.adb.ListBackups()
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "backups": list})
	}))

	mux.HandleFunc("/api/backups/create", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		name, bk, err := s.adb.BackupLocaleState(body.Serial)
		if err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "file": name, "backup": bk})
	}))

	mux.HandleFunc("/api/backups/restore", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Serial string `json:"serial"`
			File   string `json:"file"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		if err := s.adb.RestoreLocaleState(body.Serial, body.File); err != nil {
			s.logger.Err(err.Error())
			writeErr(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	// API: Overlay / Translation Studio
	mux.HandleFunc("/api/studio/dictionary", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "entries": DefaultSamsungOneUI7Dictionary()})
	}))

	mux.HandleFunc("/api/studio/parse-xml", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Package string `json:"package"`
			XML     string `json:"xml"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		entries, err := ParseStringsXML(body.Package, body.XML)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "entries": entries})
	}))

	mux.HandleFunc("/api/studio/export", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Mode    string             `json:"mode"`
			Entries []TranslationEntry `json:"entries"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "بيانات غير صالحة")
			return
		}
		data, fname, err := BuildExportZip(body.Mode, body.Entries)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		s.logger.OK("تم إنشاء حزمة التصدير: " + fname)
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(200)
		_, _ = w.Write(data)
	}))

	// API: Logs & Job Progress
	mux.HandleFunc("/api/logs", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		writeJSON(w, 200, map[string]any{
			"ok":   true,
			"logs": s.logger.Since(after),
			"job":  s.tracker.Get(),
		})
	}))

	mux.HandleFunc("/api/logs/clear", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		s.logger.Clear()
		writeJSON(w, 200, map[string]any{"ok": true})
	}))

	mux.HandleFunc("/api/open-folder", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Kind string `json:"kind"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		dir := s.adb.ThemesDir()
		if body.Kind == "backups" {
			dir = s.adb.BackupsDir()
		}
		openFolder(dir)
		writeJSON(w, 200, map[string]any{"ok": true, "dir": dir})
	}))

	mux.HandleFunc("/api/quit", s.requireLocal(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
		go func() {
			time.Sleep(150 * time.Millisecond)
			os.Exit(0)
		}()
	}))

	return mux
}

func openFolder(dir string) {
	switch runtime.GOOS {
	case "windows":
		cmd := exec.Command("explorer.exe", dir)
		hideWindow(cmd)
		_ = cmd.Start()
	case "darwin":
		_ = exec.Command("open", dir).Start()
	default:
		_ = exec.Command("xdg-open", dir).Start()
	}
}

func launchAppWindow(url string) {
	if runtime.GOOS == "windows" {
		// Prefer Edge/Chrome --app mode so it behaves like a native frameless desktop app.
		candidates := []string{
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		}
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				cmd := exec.Command(c, "--app="+url, "--window-size=1260,820")
				hideWindow(cmd)
				if err := cmd.Start(); err == nil {
					return
				}
			}
		}
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		hideWindow(cmd)
		_ = cmd.Start()
		return
	}
	_ = exec.Command("xdg-open", url).Start()
}

func main() {
	noBrowser := flag.Bool("no-browser", false, "Do not open desktop window automatically")
	port := flag.Int("port", 0, "TCP port on 127.0.0.1 (0 for automatic)")
	flag.Parse()

	exePath, err := os.Executable()
	exeDir := "."
	if err == nil {
		exeDir = filepath.Dir(exePath)
	}

	logger := NewLogger(500)
	adb := NewADB(exeDir, logger)
	logger.Info("مرحباً بك في SamArab15 — أداة تعريب أجهزة سامسونج أندرويد 15 (One UI 7).")
	if p := adb.Path(); p != "" {
		logger.OK("تم العثور على ADB: " + p)
	} else {
		logger.Warn("لم يتم العثور على adb.exe بعد — يمكنك تحميله رسمياً من الإعدادات داخل البرنامج.")
	}

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to bind %s: %v\n", addr, err)
		os.Exit(1)
	}
	url := fmt.Sprintf("http://%s/", ln.Addr().String())
	srv := &AppServer{
		adb:     adb,
		logger:  logger,
		tracker: &JobTracker{},
		token:   generateToken(),
		url:     url,
	}

	if !*noBrowser {
		go func() {
			time.Sleep(250 * time.Millisecond)
			launchAppWindow(url)
		}()
	} else {
		fmt.Println("SamArab15 listening on", url)
	}

	httpSrv := &http.Server{
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}
