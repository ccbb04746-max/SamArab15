# SamArab15 — سام عرب 15 (أداة تعريب سامسونج أندرويد 15 / One UI 7)

## التحميل المباشر لويندوز (64-بت)
- **[تحميل الحزمة الجاهزة SamArab15-win64-package.zip (3.1 MB)](https://github.com/ccbb04746-max/SamArab15/raw/main/releases/SamArab15-win64-package.zip)**
  - تحتوي على `SamArab15-win64.exe` + الدليل العربي `README_AR.md` + مجلدَي `themes/` و`backups/`.

برنامج ويندوز مستقل (ملف `.exe` واحد بدون الحاجة لتثبيت Python أو .NET) مخصّص لأجهزة **Samsung Galaxy** بنظام **Android 15 (One UI 7)** بواجهة عربية `RTL` حديثة.

## المميزات الرئيسية

1. **معلومات جهاز سامسونج (Read INFO):**
   - قراءة الطراز، إصدار Android و **One UI**، كود المنطقة (**CSC**)، رقم البناء، التحديث الأمني، حالة الروت، حالة البوتلودر، وحالة خدمات **Galaxy Themes** و **Theme Center**.
   - أزرار سريعة لفتح الإعدادات، اللغة، لوحة المفاتيح، خيارات المطوّر، **Galaxy Themes**، وإعادة التشغيل (عادي / Recovery / Download).

2. **ثيم التعريب (Samsung Theme & Overlay Manager):**
   - استيراد وتثبيت حزم ثيم تعريب سامسونج (`.zip` أو عدة ملفات `.apk` أو مجلد داخل `themes/`) عبر `ADB` بالترتيب الصحيح (`Base Theme` ← `Framework` ← `Settings/SystemUI` ← `Dialer/Messages`...).
   - تسجيل الحزم الجديدة المثبتة تلقائياً لتسهيل إزالتها لاحقاً بضغطة زر.
   - فتح **Galaxy Themes** تلقائياً لتطبيق الثيم، وخيارات آمنة لإدارة/إعادة تفعيل خدمة الثيمات.
   - **تنبيه صريح:** البرنامج لا يزوّر شهادات توقيع سامسونج؛ يجب توفير حزمة ثيم تعريب متوافقة ومقبولة من محرك Galaxy Themes.

3. **التعريب المباشر عبر ADB (بدون روت):**
   - ضبط `system_locales` (اليمن `ar-YE`، السعودية `ar-SA`، مصر `ar-EG`، الإمارات `ar-AE`، العراق `ar-IQ`، الأردن `ar-JO`، المغرب `ar-MA`، القياسية `ar-001`).
   - تفعيل/إيقاف إجبار الاتجاه من اليمين إلى اليسار (`RTL`).
   - تعريب جميع تطبيقات المستخدم أو سامسونج باستخدام أمر Android 13–15 الرسمي `cmd locale set-app-locales`.
   - منح صلاحية `CHANGE_CONFIGURATION` لتطبيقات مثل MoreLocale 2.
   - نسخ احتياطي واسترجاع لإعدادات اللغة قبل أي تعديل.

4. **صانع الترجمة و RRO لأندرويد 15:**
   - قاموس عربي مدمج لعشرات نصوص سامسونج One UI 7 الأساسية (`Settings`, `SystemUI`, `android`, `Dialer`, `InCallUI`, `Messages`, `Contacts`).
   - استيراد أي ملف `strings.xml` ومطابقة الترجمة تلقائياً.
   - التصدير بـ 3 صيغ جاهزة:
     - `values-ar/strings.xml` (ZIP)
     - مشروع موديول **Magisk / KernelSU RRO** (ZIP جاهز للبناء عبر `aapt2`)
     - سكربت **Android 15 `cmd overlay fabricate`** (`.sh` + `.bat`)

## طريقة التشغيل على ويندوز 10 / 11

1. فك الضغط وضع مجلد `platform-tools` (أو استخدم زر **«إعداد ADB ← تحميل platform-tools الرسمي»** داخل البرنامج).
2. ثبّت **Samsung USB Driver** على الكمبيوتر.
3. على الهاتف: فعّل **تصحيح USB** وأوقف **الحظر التلقائي (Auto Blocker)** مؤقتاً.
4. شغّل `SamArab15-win64.exe` (سيفتح نافذة تطبيق مستقلة تلقائياً عبر Microsoft Edge المدمج في ويندوز).
5. عند الانتهاء اضغط زر **«إنهاء»** في أسفل القائمة الجانبية لإغلاق البرنامج تماماً.

## إعادة البناء من المصدر (للمطورين)

```bash
go test ./...
GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o dist/SamArab15-win64.exe .
```
