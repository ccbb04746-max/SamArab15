(() => {
  const TOKEN = document.querySelector('meta[name="samarab-token"]').content;

  const TAB_META = {
    device: ['معلومات جهاز سامسونج', 'قراءة بيانات الهاتف وحالة الحماية واللغة عبر ADB'],
    theme: ['ثيم تعريب سامسونج (One UI 7)', 'استيراد وتثبيت حزم ثيمات التعريب وإدارة Galaxy Themes'],
    locale: ['التعريب المباشر عبر ADB', 'ضبط system_locales واتجاه RTL وتعريب التطبيقات (cmd locale)'],
    studio: ['صانع الترجمة و RRO لأندرويد 15', 'تعديل نصوص One UI 7 وتصدير موارد ثيم أو موديول Magisk أو سكربت fabricate'],
    logs: ['السجل والدليل الفني', 'متابعة جميع أوامر ADB المنفذة وإرشادات تعريب سامسونج']
  };

  const state = {
    serial: '',
    packs: [],
    selectedPack: null,
    packages: [],
    selectedPkgs: new Set(),
    dict: [],
    logLastId: 0,
    logs: [],
    jobWasRunning: false
  };

  const $ = (id) => document.getElementById(id);

  function esc(str) {
    return String(str ?? '')
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;');
  }

  function toast(msg, kind = 'ok') {
    const el = document.createElement('div');
    el.className = `toast ${kind}`;
    el.textContent = msg;
    $('toastWrap').appendChild(el);
    setTimeout(() => el.remove(), 3800);
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ 'X-SamArab-Token': TOKEN }, opts.headers || {});
    if (opts.body && !(opts.body instanceof FormData) && !headers['Content-Type']) {
      headers['Content-Type'] = 'application/json';
    }
    const res = await fetch(path, Object.assign({}, opts, { headers }));
    if (opts.raw) return res;
    const data = await res.json().catch(() => ({ ok: false, error: 'استجابة غير صالحة من الخادم' }));
    if (!res.ok || data.ok === false) {
      throw new Error(data.error || `HTTP ${res.status}`);
    }
    return data;
  }

  // Navigation
  document.querySelectorAll('.nav-item').forEach((btn) => {
    btn.addEventListener('click', () => {
      const tab = btn.dataset.tab;
      document.querySelectorAll('.nav-item').forEach((b) => b.classList.toggle('active', b === btn));
      document.querySelectorAll('.panel').forEach((p) => p.classList.toggle('active', p.id === `tab-${tab}`));
      const [t, s] = TAB_META[tab] || ['', ''];
      $('pageTitle').textContent = t;
      $('pageSubtitle').textContent = s;
    });
  });

  // Modals
  document.querySelectorAll('[data-close]').forEach((btn) => {
    btn.addEventListener('click', () => $(btn.dataset.close).classList.add('hidden'));
  });

  // ADB Status
  async function loadStatus() {
    try {
      const data = await api('/api/status');
      const pill = $('adbStatusPill');
      const dot = pill.querySelector('.dot');
      if (data.adbFound) {
        dot.className = 'dot dot-green';
        $('adbStatusText').textContent = 'ADB جاهز';
      } else {
        dot.className = 'dot dot-red';
        $('adbStatusText').textContent = 'ADB غير موجود';
      }
      $('adbPathInput').value = data.adbPath || '';
      updateJobBar(data.job);
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  $('btnSettingsAdb').addEventListener('click', () => {
    $('adbModal').classList.remove('hidden');
  });

  $('btnSaveAdbPath').addEventListener('click', async () => {
    try {
      const res = await api('/api/adb/set-path', {
        method: 'POST',
        body: JSON.stringify({ path: $('adbPathInput').value.trim() })
      });
      toast('تم حفظ مسار ADB: ' + (res.adbPath || 'تلقائي'));
      $('adbModal').classList.add('hidden');
      await loadStatus();
      await refreshDevicesAndInfo();
    } catch (e) {
      toast(e.message, 'err');
    }
  });

  $('btnDownloadAdb').addEventListener('click', async () => {
    try {
      $('btnDownloadAdb').disabled = true;
      toast('جارٍ تحميل platform-tools من Google...', 'warn');
      await api('/api/adb/download', { method: 'POST' });
      toast('تم تحميل ADB بنجاح!');
      await loadStatus();
    } catch (e) {
      toast(e.message, 'err');
    } finally {
      $('btnDownloadAdb').disabled = false;
    }
  });

  $('btnQuitApp').addEventListener('click', async () => {
    if (!confirm('هل تريد إغلاق برنامج SamArab15؟')) return;
    try {
      await api('/api/quit', { method: 'POST' });
    } catch (_) {}
    document.body.innerHTML = '<div style="display:grid;place-items:center;height:100vh;color:#94a3b8;font-family:Segoe UI,Tahoma,sans-serif">تم إغلاق البرنامج. يمكنك إغلاق هذه النافذة.</div>';
  });

  // Devices & Info
  function pkgStateBadge(st) {
    if (st === 'enabled') return '<span class="badge badge-ok">مفعّل</span>';
    if (st === 'disabled') return '<span class="badge badge-warn">معطّل</span>';
    return '<span class="badge">غير موجود</span>';
  }

  async function refreshDevicesAndInfo() {
    try {
      const devData = await api('/api/devices');
      const sel = $('serialSelect');
      const prev = state.serial;
      sel.innerHTML = '<option value="">تلقائي (أول جهاز)</option>';
      (devData.devices || []).forEach((d) => {
        const opt = document.createElement('option');
        opt.value = d.serial;
        opt.textContent = `${d.label} [${d.state}]`;
        sel.appendChild(opt);
      });
      if (prev && (devData.devices || []).some((d) => d.serial === prev)) {
        sel.value = prev;
      }

      const infoRes = await api('/api/device/info?serial=' + encodeURIComponent(state.serial));
      renderDeviceInfo(infoRes.info, infoRes.trackedTheme);
    } catch (e) {
      $('connDot').className = 'dot dot-red';
      $('connLabel').textContent = 'خطأ ADB';
      toast(e.message, 'err');
    }
  }

  function renderDeviceInfo(info, tracked) {
    const warnBox = $('deviceWarnings');
    warnBox.innerHTML = '';
    if (!info || !info.connected) {
      $('connDot').className = info && info.state === 'unauthorized' ? 'dot dot-amber' : 'dot dot-gray';
      $('connLabel').textContent = info && info.state ? info.state : 'غير متصل';
      $('heroModel').textContent = 'لا يوجد هاتف سامسونج متصل حالياً';
      $('heroMeta').textContent = 'وصّل هاتف Samsung بكابل USB مع تفعيل تصحيح USB وإيقاف الحظر التلقائي (Auto Blocker)، ثم اضغط «قراءة INFO».';
      ['stAndroid', 'stOneUI', 'stCSC', 'stLocale', 'kvModel', 'kvDevice', 'kvBuild', 'kvBaseband', 'kvSysLoc', 'kvPersistLoc', 'kvRTL', 'kvIME', 'kvThemeStore', 'kvThemeService', 'kvBootloader'].forEach((id) => ($(id).textContent = '—'));
      $('stSdk').textContent = 'SDK: —';
      $('stPatch').textContent = 'التحديث الأمني: —';
      $('stCarrier').textContent = 'المشغّل: —';
      $('stRoot').textContent = 'الروت: —';
      $('kvTrackedTheme').textContent = 'لا يوجد';
      if (info && info.warnings) {
        info.warnings.forEach((w) => {
          warnBox.innerHTML += `<div class="callout callout-warn">${esc(w)}</div>`;
        });
      }
      return;
    }

    state.serial = info.serial;
    $('connDot').className = info.isSamsung ? 'dot dot-green' : 'dot dot-amber';
    $('connLabel').textContent = `${info.model || info.serial}`;
    $('heroBrandBadge').textContent = info.isSamsung ? 'Samsung Verified' : (info.brand || 'Non-Samsung');
    $('heroModel').textContent = `${info.manufacturer || ''} ${info.model || info.serial}`.trim();
    $('heroMeta').textContent = `${info.oneUiVersion} · Android ${info.androidVersion} · CSC: ${info.csc || '—'} · Serial: ${info.serial}`;

    $('stAndroid').textContent = `Android ${info.androidVersion || '—'}`;
    $('stSdk').textContent = `SDK: ${info.sdk || '—'}`;
    $('stOneUI').textContent = info.oneUiVersion || '—';
    $('stPatch').textContent = `الأمني: ${info.securityPatch || '—'}`;
    $('stCSC').textContent = info.csc || '—';
    $('stCarrier').textContent = `الدولة/المشغّل: ${info.countryIso || '—'} / ${info.carrierId || '—'}`;
    $('stLocale').textContent = info.hasArabicSystem ? 'عربي مفعّل' : 'غير عربي';
    $('stRoot').textContent = info.hasRoot ? 'الروت: متوفر (su)' : 'الروت: غير موجود';

    $('readAtLabel').textContent = `آخر قراءة: ${info.readAt || '—'}`;
    $('kvModel').textContent = `${info.manufacturer || ''} ${info.model || ''}`.trim() || '—';
    $('kvDevice').textContent = info.device || '—';
    $('kvBuild').textContent = info.buildId || '—';
    $('kvBaseband').textContent = info.baseband || '—';
    $('kvSysLoc').textContent = info.systemLocales || 'افتراضي';
    $('kvPersistLoc').textContent = info.persistLocale || '—';
    $('kvRTL').textContent = info.forceRtl === '1' ? 'مفعّل (1)' : 'إيقاف (0)';
    $('kvIME').textContent = info.defaultIme || '—';
    $('kvThemeStore').innerHTML = pkgStateBadge(info.themeStoreState);
    $('kvThemeService').innerHTML = pkgStateBadge(info.themeServiceState);
    $('kvBootloader').textContent = info.bootloaderLock === '1' ? 'مغلق (Locked)' : (info.bootloaderLock === '0' ? 'مفتوح (Unlocked)' : '—');
    $('kvTrackedTheme').textContent = tracked && tracked.packages ? `${tracked.packName} (${tracked.packages.length} حزمة)` : 'لا يوجد';

    (info.warnings || []).forEach((w) => {
      const cls = w.includes('ليس من شركة سامسونج') ? 'callout-err' : 'callout-warn';
      warnBox.innerHTML += `<div class="callout ${cls}">${esc(w)}</div>`;
    });
  }

  $('serialSelect').addEventListener('change', (e) => {
    state.serial = e.target.value;
    refreshDevicesAndInfo();
  });
  $('btnRefreshDevice').addEventListener('click', refreshDevicesAndInfo);

  document.querySelectorAll('[data-intent]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      try {
        await api('/api/device/intent', {
          method: 'POST',
          body: JSON.stringify({ serial: state.serial, target: btn.dataset.intent })
        });
        toast('تم إرسال أمر فتح الشاشة على الهاتف.');
      } catch (e) {
        toast(e.message, 'err');
      }
    });
  });

  document.querySelectorAll('[data-reboot]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const mode = btn.dataset.reboot;
      if (!confirm(`تأكيد إعادة تشغيل الهاتف (${mode})؟`)) return;
      try {
        await api('/api/device/reboot', {
          method: 'POST',
          body: JSON.stringify({ serial: state.serial, mode })
        });
        toast('تم إرسال أمر إعادة التشغيل.');
      } catch (e) {
        toast(e.message, 'err');
      }
    });
  });

  // Theme Packs
  async function loadThemePacks() {
    try {
      const data = await api('/api/themes');
      state.packs = data.packs || [];
      renderThemePacks();
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  function renderThemePacks() {
    const list = $('themePackList');
    if (!state.packs.length) {
      list.innerHTML = '<div class="empty-state">لا توجد حزم ثيمات في مجلد <code>themes/</code> بعد. أضف ملف <code>.zip</code> أو <code>.apk</code> من الأعلى.</div>';
      state.selectedPack = null;
      renderPackItems();
      return;
    }
    list.innerHTML = '';
    state.packs.forEach((p) => {
      const el = document.createElement('div');
      el.className = 'pack-item' + (state.selectedPack && state.selectedPack.path === p.path ? ' selected' : '');
      const mb = (p.totalKb / 1024).toFixed(2);
      el.innerHTML = `
        <div>
          <div class="pack-name">${esc(p.name)}</div>
          <div class="pack-meta">${p.kind.toUpperCase()} · ${p.apkCount} APK · ${mb} MB</div>
        </div>
        <span class="badge">${p.apkCount} ملف</span>
      `;
      el.addEventListener('click', () => {
        state.selectedPack = p;
        renderThemePacks();
        renderPackItems();
      });
      list.appendChild(el);
    });
    if (!state.selectedPack && state.packs.length) {
      state.selectedPack = state.packs[0];
      renderThemePacks();
      renderPackItems();
    }
  }

  function renderPackItems() {
    const body = $('packItemsBody');
    const p = state.selectedPack;
    if (!p) {
      $('selectedPackBadge').textContent = 'لم يتم اختيار حزمة';
      $('btnInstallTheme').disabled = true;
      body.innerHTML = '<tr><td colspan="3" class="muted center">اختر حزمة من القائمة لمشاهدة الملفات وترتيب التثبيت.</td></tr>';
      return;
    }
    $('selectedPackBadge').textContent = `${p.name} (${p.apkCount})`;
    $('btnInstallTheme').disabled = false;
    body.innerHTML = p.items.map((it) => `
      <tr>
        <td class="mono">${esc(it.name)}</td>
        <td>${esc(it.category)}</td>
        <td>${it.sizeKb} KB</td>
      </tr>
    `).join('');
  }

  async function uploadThemeFiles(fileList) {
    if (!fileList || !fileList.length) return;
    const fd = new FormData();
    Array.from(fileList).forEach((f) => fd.append('files', f));
    try {
      toast('جارٍ استيراد ملفات الثيم...', 'warn');
      const res = await api('/api/themes/upload', { method: 'POST', body: fd });
      state.packs = res.packs || [];
      state.selectedPack = state.packs[state.packs.length - 1] || null;
      renderThemePacks();
      renderPackItems();
      toast('تم استيراد حزمة الثيم بنجاح!');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  $('btnPickThemeFiles').addEventListener('click', () => $('themeFileInput').click());
  $('themeFileInput').addEventListener('change', (e) => uploadThemeFiles(e.target.files));
  const dz = $('themeUploadZone');
  dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('dragover'); });
  dz.addEventListener('dragleave', () => dz.classList.remove('dragover'));
  dz.addEventListener('drop', (e) => {
    e.preventDefault();
    dz.classList.remove('dragover');
    uploadThemeFiles(e.dataTransfer.files);
  });

  $('btnReloadThemes').addEventListener('click', loadThemePacks);
  $('btnOpenThemesDir').addEventListener('click', async () => {
    try { await api('/api/open-folder', { method: 'POST', body: JSON.stringify({ kind: 'themes' }) }); } catch (e) { toast(e.message, 'err'); }
  });

  $('btnInstallTheme').addEventListener('click', async () => {
    if (!state.selectedPack) return;
    if (!confirm(`بدء تثبيت حزمة "${state.selectedPack.name}" (${state.selectedPack.apkCount} APK) على الهاتف المتصل؟`)) return;
    try {
      await api('/api/themes/install', {
        method: 'POST',
        body: JSON.stringify({
          serial: state.serial,
          packPath: state.selectedPack.path,
          openStore: $('chkOpenStoreAfter').checked
        })
      });
      toast('بدأ تثبيت حزمة الثيم — تابع شريط التقدم والسجل.');
    } catch (e) {
      toast(e.message, 'err');
    }
  });

  $('btnDisableThemeStore').addEventListener('click', async () => {
    if (!confirm('تأكيد التعطيل المؤقت لتطبيق Galaxy Themes؟ يمكنك إعادة تفعيله في أي وقت.')) return;
    try {
      await api('/api/themes/store-state', { method: 'POST', body: JSON.stringify({ serial: state.serial, enable: false }) });
      toast('تم تنفيذ أمر التعطيل المؤقت (راجع السجل للنتيجة).', 'warn');
      refreshDevicesAndInfo();
    } catch (e) {
      toast(e.message, 'err');
    }
  });

  $('btnEnableThemeStore').addEventListener('click', async () => {
    try {
      await api('/api/themes/store-state', { method: 'POST', body: JSON.stringify({ serial: state.serial, enable: true }) });
      toast('تمت إعادة تفعيل Galaxy Themes.');
      refreshDevicesAndInfo();
    } catch (e) {
      toast(e.message, 'err');
    }
  });

  $('btnUninstallTheme').addEventListener('click', async () => {
    if (!confirm('هل تريد حذف جميع حزم ثيم التعريب المسجّلة لهذا الجهاز؟')) return;
    try {
      const res = await api('/api/themes/uninstall', { method: 'POST', body: JSON.stringify({ serial: state.serial }) });
      toast(`تم حذف ${res.removed} حزمة (فشل ${res.failed}).`);
      refreshDevicesAndInfo();
    } catch (e) {
      toast(e.message, 'err');
    }
  });

  // Locale Engine
  $('btnApplySysLocale').addEventListener('click', async () => {
    const locale = $('localePreset').value;
    try {
      await api('/api/locale/system', { method: 'POST', body: JSON.stringify({ serial: state.serial, locale }) });
      toast(`تم ضبط system_locales على ${locale}`);
      refreshDevicesAndInfo();
    } catch (e) {
      toast(e.message, 'err');
    }
  });

  $('btnForceRtlOn').addEventListener('click', async () => {
    try {
      await api('/api/locale/rtl', { method: 'POST', body: JSON.stringify({ serial: state.serial, enabled: true }) });
      toast('تم تفعيل إجبار RTL.');
      refreshDevicesAndInfo();
    } catch (e) { toast(e.message, 'err'); }
  });

  $('btnForceRtlOff').addEventListener('click', async () => {
    try {
      await api('/api/locale/rtl', { method: 'POST', body: JSON.stringify({ serial: state.serial, enabled: false }) });
      toast('تم إيقاف إجبار RTL.');
      refreshDevicesAndInfo();
    } catch (e) { toast(e.message, 'err'); }
  });

  $('btnGrantConfig').addEventListener('click', async () => {
    const pkg = $('helperPkgInput').value.trim();
    try {
      await api('/api/locale/grant-config', { method: 'POST', body: JSON.stringify({ serial: state.serial, package: pkg }) });
      toast('تم منح صلاحية CHANGE_CONFIGURATION.');
    } catch (e) { toast(e.message, 'err'); }
  });

  async function loadBackups() {
    try {
      const data = await api('/api/backups');
      const sel = $('backupSelect');
      sel.innerHTML = '<option value="">— اختر نسخة للاسترجاع —</option>';
      (data.backups || []).forEach((b) => {
        const opt = document.createElement('option');
        opt.value = b;
        opt.textContent = b;
        sel.appendChild(opt);
      });
    } catch (_) {}
  }

  $('btnCreateBackup').addEventListener('click', async () => {
    try {
      const res = await api('/api/backups/create', { method: 'POST', body: JSON.stringify({ serial: state.serial }) });
      toast('تم حفظ النسخة الاحتياطية: ' + res.file);
      loadBackups();
    } catch (e) { toast(e.message, 'err'); }
  });

  $('btnRestoreBackup').addEventListener('click', async () => {
    const file = $('backupSelect').value;
    if (!file) return toast('اختر ملف نسخة احتياطية أولاً.', 'warn');
    if (!confirm(`استرجاع النسخة الاحتياطية "${file}"؟`)) return;
    try {
      await api('/api/backups/restore', { method: 'POST', body: JSON.stringify({ serial: state.serial, file }) });
      toast('تمت الاستعادة بنجاح!');
      refreshDevicesAndInfo();
    } catch (e) { toast(e.message, 'err'); }
  });

  function renderPackages() {
    const q = $('pkgSearch').value.trim().toLowerCase();
    const list = $('pkgList');
    const filtered = state.packages.filter((p) => !q || p.toLowerCase().includes(q));
    if (!filtered.length) {
      list.innerHTML = '<div class="empty-state">لا توجد تطبيقات مطابقة.</div>';
      $('pkgCountLabel').textContent = `المحدد: ${state.selectedPkgs.size} حزمة`;
      return;
    }
    list.innerHTML = '';
    filtered.forEach((pkg) => {
      const row = document.createElement('label');
      row.className = 'pkg-row';
      const checked = state.selectedPkgs.has(pkg) ? 'checked' : '';
      row.innerHTML = `<input type="checkbox" ${checked} data-pkg="${esc(pkg)}" /><span>${esc(pkg)}</span>`;
      row.querySelector('input').addEventListener('change', (e) => {
        if (e.target.checked) state.selectedPkgs.add(pkg);
        else state.selectedPkgs.delete(pkg);
        $('pkgCountLabel').textContent = `المحدد: ${state.selectedPkgs.size} حزمة`;
      });
      list.appendChild(row);
    });
    $('pkgCountLabel').textContent = `المحدد: ${state.selectedPkgs.size} حزمة`;
  }

  $('btnLoadPackages').addEventListener('click', async () => {
    try {
      const scope = $('pkgScope').value;
      const res = await api(`/api/packages?serial=${encodeURIComponent(state.serial)}&scope=${encodeURIComponent(scope)}`);
      state.packages = res.packages || [];
      state.selectedPkgs = new Set(scope === 'third' ? state.packages : []);
      renderPackages();
      toast(`تم جلب ${state.packages.length} تطبيق.`);
    } catch (e) { toast(e.message, 'err'); }
  });

  $('pkgSearch').addEventListener('input', renderPackages);
  $('btnSelectAllPkgs').addEventListener('click', () => {
    const q = $('pkgSearch').value.trim().toLowerCase();
    state.packages.filter((p) => !q || p.toLowerCase().includes(q)).forEach((p) => state.selectedPkgs.add(p));
    renderPackages();
  });
  $('btnClearPkgs').addEventListener('click', () => {
    state.selectedPkgs.clear();
    renderPackages();
  });

  $('btnApplyAppLocales').addEventListener('click', async () => {
    const pkgs = Array.from(state.selectedPkgs);
    if (!pkgs.length) return toast('حدد تطبيقاً واحداً على الأقل.', 'warn');
    const loc = $('localePreset').value.split(',')[0].trim();
    try {
      await api('/api/locale/apps', { method: 'POST', body: JSON.stringify({ serial: state.serial, packages: pkgs, locale: loc }) });
      toast(`بدأ تعريب ${pkgs.length} تطبيق إلى ${loc}.`);
    } catch (e) { toast(e.message, 'err'); }
  });

  $('btnResetAppLocales').addEventListener('click', async () => {
    const pkgs = Array.from(state.selectedPkgs);
    if (!pkgs.length) return toast('حدد تطبيقاً واحداً على الأقل.', 'warn');
    try {
      await api('/api/locale/apps', { method: 'POST', body: JSON.stringify({ serial: state.serial, packages: pkgs, locale: '' }) });
      toast('بدأت إعادة تعيين لغة التطبيقات المحددة.');
    } catch (e) { toast(e.message, 'err'); }
  });

  // Translation & RRO Studio
  async function loadDictionary() {
    try {
      const data = await api('/api/studio/dictionary');
      state.dict = data.entries || [];
      renderStudio();
    } catch (e) { toast(e.message, 'err'); }
  }

  function renderStudio() {
    const pkgF = $('studioPkgFilter').value;
    const q = $('studioSearch').value.trim().toLowerCase();
    const tbody = $('studioTableBody');
    const rows = state.dict
      .map((e, idx) => ({ e, idx }))
      .filter(({ e }) => (pkgF === 'ALL' || e.package === pkgF) &&
        (!q || e.key.toLowerCase().includes(q) || (e.en || '').toLowerCase().includes(q) || (e.ar || '').includes(q)));

    tbody.innerHTML = '';
    rows.forEach(({ e, idx }) => {
      const tr = document.createElement('tr');
      tr.innerHTML = `
        <td class="mono">${esc(e.package)}</td>
        <td class="mono">${esc(e.key)}</td>
        <td class="mono">${esc(e.en)}</td>
        <td><input class="cell-ar" value="${esc(e.ar)}" data-idx="${idx}" /></td>
        <td><button class="btn-ghost btn-sm danger-text" data-del="${idx}" title="حذف">×</button></td>
      `;
      tr.querySelector('input').addEventListener('input', (ev) => {
        state.dict[idx].ar = ev.target.value;
        updateStudioStats();
      });
      tr.querySelector('button').addEventListener('click', () => {
        state.dict.splice(idx, 1);
        renderStudio();
      });
      tbody.appendChild(tr);
    });
    updateStudioStats();
  }

  function updateStudioStats() {
    const translated = state.dict.filter((e) => (e.ar || '').trim() !== '').length;
    $('studioStats').textContent = `عدد النصوص المترجمة: ${translated} من ${state.dict.length}`;
  }

  $('studioPkgFilter').addEventListener('change', renderStudio);
  $('studioSearch').addEventListener('input', renderStudio);
  $('btnResetDict').addEventListener('click', () => {
    if (confirm('إعادة تحميل القاموس الأساسي لسامسونج One UI 7؟')) loadDictionary();
  });
  $('btnAddEntry').addEventListener('click', () => {
    const pkg = $('studioPkgFilter').value === 'ALL' ? 'com.android.settings' : $('studioPkgFilter').value;
    state.dict.unshift({ package: pkg, key: 'custom_key', en: 'English text', ar: 'النص العربي' });
    renderStudio();
  });

  $('btnOpenImportXML').addEventListener('click', () => $('importXmlModal').classList.remove('hidden'));
  $('xmlFilePick').addEventListener('change', async (e) => {
    const f = e.target.files[0];
    if (!f) return;
    $('xmlPasteArea').value = await f.text();
  });
  $('btnRunImportXML').addEventListener('click', async () => {
    try {
      const res = await api('/api/studio/parse-xml', {
        method: 'POST',
        body: JSON.stringify({ package: $('importXmlPkg').value, xml: $('xmlPasteArea').value })
      });
      state.dict = res.entries || [];
      $('importXmlModal').classList.add('hidden');
      renderStudio();
      const matched = state.dict.filter((e) => (e.ar || '').trim() !== '').length;
      toast(`تم استيراد ${state.dict.length} نص ومطابقة ${matched} ترجمة تلقائياً!`);
    } catch (e) { toast(e.message, 'err'); }
  });

  document.querySelectorAll('[data-export]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const mode = btn.dataset.export;
      try {
        const res = await api('/api/studio/export', {
          method: 'POST',
          body: JSON.stringify({ mode, entries: state.dict }),
          raw: true
        });
        if (!res.ok) {
          const j = await res.json().catch(() => ({ error: 'فشل التصدير' }));
          throw new Error(j.error || 'فشل التصدير');
        }
        const blob = await res.blob();
        const cd = res.headers.get('Content-Disposition') || '';
        const match = cd.match(/filename="([^"]+)"/);
        const fname = match ? match[1] : `SamArab15_${mode}.zip`;
        const a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = fname;
        a.click();
        setTimeout(() => URL.revokeObjectURL(a.href), 2000);
        toast(`تم تصدير: ${fname}`);
      } catch (e) { toast(e.message, 'err'); }
    });
  });

  // Logs & Job Polling
  function updateJobBar(job) {
    const bar = $('jobBar');
    if (!job || (!job.running && !job.done)) {
      bar.classList.add('hidden');
      return;
    }
    if (job.running) {
      state.jobWasRunning = true;
      bar.classList.remove('hidden');
      const pct = job.total > 0 ? Math.round((job.current / job.total) * 100) : 0;
      $('jobTask').textContent = job.task || 'جارٍ التنفيذ...';
      $('jobStats').textContent = `${job.current} / ${job.total} (نجح ${job.success} · فشل ${job.failed})`;
      $('jobFill').style.width = `${pct}%`;
      $('jobDetail').textContent = job.detail || '';
    } else if (state.jobWasRunning) {
      state.jobWasRunning = false;
      $('jobFill').style.width = '100%';
      $('jobDetail').textContent = job.detail || 'اكتملت العملية.';
      setTimeout(() => bar.classList.add('hidden'), 5000);
      refreshDevicesAndInfo();
    }
  }

  async function pollLogs() {
    try {
      const data = await api(`/api/logs?after=${state.logLastId}`);
      if (data.logs && data.logs.length) {
        const box = $('logConsole');
        const stick = box.scrollTop + box.clientHeight >= box.scrollHeight - 24;
        data.logs.forEach((l) => {
          state.logLastId = Math.max(state.logLastId, l.id);
          state.logs.push(l);
          const row = document.createElement('div');
          row.className = 'log-line';
          row.innerHTML = `<span class="log-time">[${esc(l.time)}]</span><span class="log-${esc(l.level)}">${esc(l.message)}</span>`;
          box.appendChild(row);
        });
        if (stick) box.scrollTop = box.scrollHeight;
      }
      updateJobBar(data.job);
    } catch (_) {}
  }

  $('btnClearLog').addEventListener('click', async () => {
    await api('/api/logs/clear', { method: 'POST' });
    $('logConsole').innerHTML = '';
    state.logs = [];
  });
  $('btnCopyLog').addEventListener('click', async () => {
    const txt = state.logs.map((l) => `[${l.time}] (${l.level}) ${l.message}`).join('\n');
    await navigator.clipboard.writeText(txt).catch(() => {});
    toast('تم نسخ السجل.');
  });
  $('btnSaveLog').addEventListener('click', () => {
    const txt = state.logs.map((l) => `[${l.time}] (${l.level}) ${l.message}`).join('\n');
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([txt], { type: 'text/plain;charset=utf-8' }));
    a.download = `SamArab15_log_${Date.now()}.txt`;
    a.click();
  });

  // Init
  loadStatus();
  loadThemePacks();
  loadBackups();
  loadDictionary();
  refreshDevicesAndInfo();
  pollLogs();
  setInterval(pollLogs, 900);
})();
