(() => {
  'use strict';

  const state = {
    root: '',
    drives: [],
    autorun: null,
    selectedFolder: null,
    folderCfg: null,
    expandedDirs: new Set(),
    iconBrowse: { query: '', category: 'all', group: 'all', offset: 0, limit: 120, total: 0, filteredTotal: 0, items: [] },
    picker: { target: null, query: '', category: 'all', offset: 0, limit: 120, filteredTotal: 0, items: [] },
    convert: { file: null, img: null, fitMode: 'cover', radiusPct: 20, lastPath: '' },
    readme: { depth: 1, includeRootFiles: true, overrides: {}, excludes: {}, previewMode: 'new', lastRes: null },
  };

  const $ = (id) => document.getElementById(id);

  // ---- Utilities ----
  async function api(path, opts = {}) {
    const res = await fetch(path, {
      credentials: 'same-origin',
      headers: opts.body instanceof FormData ? opts.headers : { 'Content-Type': 'application/json', ...(opts.headers || {}) },
      ...opts,
    });
    const text = await res.text();
    let data = null;
    try { data = text ? JSON.parse(text) : {}; } catch { data = { error: text }; }
    if (!res.ok) throw new Error(data?.error || `请求失败 (${res.status})`);
    return data;
  }

  function iconUrl(relPath) {
    if (!relPath) return '';
    return `/api/icons/file?root=${encodeURIComponent(state.root)}&path=${encodeURIComponent(relPath)}`;
  }

  function fmtBytes(n) {
    if (!n || n <= 0) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1);
    const val = n / Math.pow(1024, i);
    return `${val >= 100 || i === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[i]}`;
  }

  function toast(msg, type = 'info') {
    const el = document.createElement('div');
    el.className = `toast ${type}`;
    el.textContent = msg;
    $('toastContainer').appendChild(el);
    setTimeout(() => { el.remove(); }, 3200);
  }

  function confirmDialog(title, message) {
    return new Promise((resolve) => {
      $('confirmTitle').textContent = title;
      $('confirmMessage').textContent = message;
      $('confirmModal').hidden = false;
      const done = (v) => {
        $('confirmModal').hidden = true;
        $('btnConfirmOk').onclick = null;
        $('btnConfirmCancel').onclick = null;
        resolve(v);
      };
      $('btnConfirmOk').onclick = () => done(true);
      $('btnConfirmCancel').onclick = () => done(false);
    });
  }

  function setSegmented(containerId, val) {
    const el = $(containerId);
    el.querySelectorAll('.seg-btn').forEach((b) => {
      b.classList.toggle('active', b.dataset.val === String(val));
    });
  }

  function getSegmented(containerId) {
    const active = $(containerId).querySelector('.seg-btn.active');
    return active ? active.dataset.val : '';
  }

  function bindSegmented(containerId, onChange) {
    $(containerId).addEventListener('click', (e) => {
      const btn = e.target.closest('.seg-btn');
      if (!btn) return;
      $(containerId).querySelectorAll('.seg-btn').forEach((b) => b.classList.remove('active'));
      btn.classList.add('active');
      if (onChange) onChange(btn.dataset.val || btn.dataset.sub);
    });
  }

  function escapeHtml(s) {
    return String(s || '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  // ---- Theme ----
  function initTheme() {
    const saved = localStorage.getItem('usb-stylist-theme');
    if (saved === 'dark' || saved === 'light') {
      document.documentElement.dataset.theme = saved;
    }
    syncThemeIcon();
    $('btnTheme').addEventListener('click', () => {
      const cur = document.documentElement.dataset.theme;
      const sysDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
      const isDark = cur ? cur === 'dark' : sysDark;
      const next = isDark ? 'light' : 'dark';
      document.documentElement.dataset.theme = next;
      localStorage.setItem('usb-stylist-theme', next);
      syncThemeIcon();
    });
  }

  function syncThemeIcon() {
    const cur = document.documentElement.dataset.theme;
    const sysDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    const isDark = cur ? cur === 'dark' : sysDark;
    $('themeIconSun').hidden = isDark;
    $('themeIconMoon').hidden = !isDark;
  }

  // ---- Navigation ----
  function initNav() {
    document.querySelectorAll('.nav-item').forEach((btn) => {
      btn.addEventListener('click', () => {
        const view = btn.dataset.view;
        document.querySelectorAll('.nav-item').forEach((n) => n.classList.toggle('active', n === btn));
        document.querySelectorAll('.view').forEach((v) => v.classList.toggle('active', v.id === `view-${view}`));
        if (view === 'icons' && state.iconBrowse.items.length === 0) {
          loadIcons(true);
        } else if (view === 'readme' && !state.readme.lastRes) {
          loadReadmePreview();
        }
      });
    });
  }

  // ---- Drives ----
  async function loadDrives(keepRoot = false) {
    const data = await api('/api/drives');
    state.drives = data.drives || [];
    const select = $('driveSelect');
    select.innerHTML = '';
    for (const d of state.drives) {
      const opt = document.createElement('option');
      opt.value = d.root;
      const tag = d.isRemovable ? 'U盘' : '磁盘';
      opt.textContent = `${d.label || tag} (${d.letter}:) · ${d.isCurrentExeDrive ? '当前' : tag}`;
      select.appendChild(opt);
    }
    if (!keepRoot || !state.drives.some((d) => d.root.toUpperCase() === state.root.toUpperCase())) {
      const target = state.drives.find((d) => d.root.toUpperCase() === (data.defaultRoot || '').toUpperCase())
        || state.drives.find((d) => d.isRemovable)
        || state.drives[0];
      state.root = target ? target.root : data.defaultRoot;
    }
    select.value = state.root;
    renderDriveMeta();
  }

  function currentDrive() {
    return state.drives.find((d) => d.root.toUpperCase() === state.root.toUpperCase());
  }

  function renderDriveMeta() {
    const d = currentDrive();
    $('statusRootText').textContent = `当前盘符 ${state.root}`;
    if (!d) {
      $('driveMeta').hidden = true;
      return;
    }
    $('driveMeta').hidden = false;
    $('driveFsBadge').textContent = d.fileSystem || 'UNKNOWN';
    const pct = d.totalBytes > 0 ? Math.min(100, Math.round((d.usedBytes / d.totalBytes) * 100)) : 0;
    $('capacityFill').style.width = `${pct}%`;
    $('capacityText').textContent = `可用 ${fmtBytes(d.freeBytes)} / ${fmtBytes(d.totalBytes)}`;
    $('drivePreviewBar').style.width = `${pct}%`;
    $('drivePreviewCapText').textContent = `${fmtBytes(d.freeBytes)} 可用，共 ${fmtBytes(d.totalBytes)}`;
  }

  async function onDriveChange(newRoot) {
    state.root = newRoot;
    state.selectedFolder = null;
    state.folderCfg = null;
    state.expandedDirs.clear();
    state.iconBrowse.items = [];
    state.readme.overrides = {};
    state.readme.excludes = {};
    state.readme.lastRes = null;
    renderDriveMeta();
    await Promise.all([loadAutorun(), loadFolderTreeRoot()]);
    $('folderEditor').hidden = true;
    $('folderEmptyState').hidden = false;
    if ($('view-icons').classList.contains('active')) loadIcons(true);
    if ($('view-readme').classList.contains('active')) loadReadmePreview();
  }

  // ---- Drive Beautify (autorun.inf) ----
  async function loadAutorun() {
    try {
      const cfg = await api(`/api/autorun?root=${encodeURIComponent(state.root)}`);
      state.autorun = cfg;
      $('arIconPath').value = cfg.iconPath || '';
      $('arIconIndex').value = cfg.iconIndex || 0;
      $('arLabel').value = cfg.label || '';
      $('arAction').value = cfg.action || '';
      $('arEncoding').value = cfg.encoding === 'gb18030' ? 'gb18030' : 'utf16le';
      setSegmented('arHideGroup', cfg.deepHide ? 'true' : 'false');
      $('autorunRawPreview').textContent = cfg.rawPreview || '（尚未创建 autorun.inf）';

      const badges = [];
      if (cfg.exists) {
        badges.push(`<span class="badge badge-ok">已配置</span>`);
        badges.push(`<span class="badge badge-neutral">属性 ${escapeHtml(cfg.attributes || '-')}</span>`);
        badges.push(`<span class="badge badge-neutral">${cfg.encoding === 'gb18030' ? 'ANSI GB18030' : 'UTF-16 LE'}</span>`);
      } else {
        badges.push(`<span class="badge badge-neutral">未配置 autorun.inf</span>`);
      }
      if (cfg.iconPath && cfg.iconIsAbsolute) badges.push(`<span class="badge badge-warn">检测到绝对盘符路径</span>`);
      if (cfg.iconPath && !cfg.iconExists) badges.push(`<span class="badge badge-danger">图标文件不存在</span>`);
      $('autorunBadges').innerHTML = badges.join('');

      if (cfg.extraKeys && cfg.extraKeys.length > 0) {
        $('autorunExtraBox').hidden = false;
        $('autorunExtraList').innerHTML = cfg.extraKeys.map((k) => `<span class="badge badge-neutral mono">${escapeHtml(k)}</span>`).join('');
      } else {
        $('autorunExtraBox').hidden = true;
      }

      updateDrivePreview();
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  function updateDrivePreview() {
    const d = currentDrive();
    const label = $('arLabel').value.trim();
    const action = $('arAction').value.trim();
    const p = $('arIconPath').value.trim();
    $('arLabelCount').textContent = [...label].length;

    const baseTitle = label || (d ? d.label : '') || '可移动磁盘';
    const letter = d ? d.letter : state.root.slice(0, 1);
    $('drivePreviewTitle').textContent = `${baseTitle} (${letter}:)`;
    $('drivePreviewAction').textContent = action ? `描述：${action}` : '';

    const img = $('drivePreviewImg');
    const fb = $('drivePreviewFallback');
    if (p) {
      img.src = iconUrl(p);
      img.style.display = 'block';
      fb.style.display = 'none';
      img.onerror = () => { img.style.display = 'none'; fb.style.display = 'grid'; };
    } else {
      img.style.display = 'none';
      fb.style.display = 'grid';
    }
  }

  async function saveAutorun() {
    try {
      const req = {
        root: state.root,
        iconPath: $('arIconPath').value.trim(),
        iconIndex: parseInt($('arIconIndex').value, 10) || 0,
        label: $('arLabel').value.trim(),
        action: $('arAction').value.trim(),
        encoding: $('arEncoding').value,
        deepHide: getSegmented('arHideGroup') === 'true',
      };
      await api('/api/autorun', { method: 'POST', body: JSON.stringify(req) });
      await loadAutorun();
      toast('autorun.inf 已保存并通知资源管理器刷新', 'ok');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  async function resetAutorun() {
    const ok = await confirmDialog('删除 autorun.inf', `确定要删除 ${state.root}autorun.inf 吗？盘符将恢复系统默认显示。`);
    if (!ok) return;
    try {
      await api(`/api/autorun?root=${encodeURIComponent(state.root)}`, { method: 'DELETE' });
      await loadAutorun();
      toast('已删除 autorun.inf', 'ok');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  // ---- Folder Tree & desktop.ini ----
  async function loadFolderTreeRoot() {
    const container = $('folderTree');
    container.innerHTML = '';
    try {
      const data = await api(`/api/folders/tree?root=${encodeURIComponent(state.root)}&parent=`);
      renderTreeNodes(container, data.nodes || []);
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  function renderTreeNodes(parentEl, nodes) {
    if (nodes.length === 0) {
      const p = document.createElement('div');
      p.className = 'field-hint';
      p.style.padding = '8px';
      p.textContent = '无可见子目录';
      parentEl.appendChild(p);
      return;
    }
    for (const node of nodes) {
      const wrap = document.createElement('div');
      const row = document.createElement('div');
      row.className = `tree-row${state.selectedFolder === node.relPath ? ' selected' : ''}`;
      row.dataset.path = node.relPath;

      const toggle = document.createElement('button');
      toggle.className = 'tree-toggle';
      toggle.textContent = node.hasChildren ? (state.expandedDirs.has(node.relPath) ? '▾' : '▸') : '';

      const ico = document.createElement('div');
      ico.className = 'tree-ico';
      if (node.iconPath && node.iconExists) {
        const img = document.createElement('img');
        img.src = iconUrl(node.iconPath);
        img.loading = 'lazy';
        img.alt = '';
        ico.appendChild(img);
      } else {
        ico.innerHTML = `<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" opacity="0.65"><path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/></svg>`;
      }

      const nameWrap = document.createElement('div');
      nameWrap.className = 'tree-name-wrap';
      nameWrap.innerHTML = `<span class="tree-name">${escapeHtml(node.name)}</span>` +
        (node.displayName ? `<span class="tree-alias">${escapeHtml(node.displayName)}</span>` : '');

      row.appendChild(toggle);
      row.appendChild(ico);
      row.appendChild(nameWrap);

      if (node.iconBroken) {
        row.insertAdjacentHTML('beforeend', `<span class="badge badge-danger">失效</span>`);
      } else if (node.missingSysAttr) {
        row.insertAdjacentHTML('beforeend', `<span class="badge badge-warn">缺+S</span>`);
      } else if (node.isStyled) {
        row.insertAdjacentHTML('beforeend', `<span class="badge badge-ok">已美化</span>`);
      }

      const childrenBox = document.createElement('div');
      childrenBox.className = 'tree-children';
      childrenBox.hidden = !state.expandedDirs.has(node.relPath);

      toggle.addEventListener('click', async (e) => {
        e.stopPropagation();
        if (!node.hasChildren) return;
        const expanded = state.expandedDirs.has(node.relPath);
        if (expanded) {
          state.expandedDirs.delete(node.relPath);
          childrenBox.hidden = true;
          toggle.textContent = '▸';
        } else {
          state.expandedDirs.add(node.relPath);
          childrenBox.hidden = false;
          toggle.textContent = '▾';
          if (childrenBox.childElementCount === 0) {
            const sub = await api(`/api/folders/tree?root=${encodeURIComponent(state.root)}&parent=${encodeURIComponent(node.relPath)}`);
            renderTreeNodes(childrenBox, sub.nodes || []);
          }
        }
      });

      row.addEventListener('click', () => selectFolder(node.relPath));

      wrap.appendChild(row);
      wrap.appendChild(childrenBox);
      parentEl.appendChild(wrap);

      if (state.expandedDirs.has(node.relPath) && node.hasChildren) {
        api(`/api/folders/tree?root=${encodeURIComponent(state.root)}&parent=${encodeURIComponent(node.relPath)}`)
          .then((sub) => renderTreeNodes(childrenBox, sub.nodes || []))
          .catch(() => {});
      }
    }
  }

  async function selectFolder(relPath) {
    state.selectedFolder = relPath;
    document.querySelectorAll('.tree-row').forEach((r) => {
      r.classList.toggle('selected', r.dataset.path === relPath);
    });
    try {
      const cfg = await api(`/api/folders/config?root=${encodeURIComponent(state.root)}&path=${encodeURIComponent(relPath)}`);
      state.folderCfg = cfg;
      $('folderEmptyState').hidden = true;
      $('folderEditor').hidden = false;
      $('fdHeaderName').textContent = cfg.displayName || cfg.name;
      $('fdHeaderPath').textContent = `\\${cfg.relPath}`;
      $('fdIconFile').value = cfg.iconFile || '';
      $('fdIconIndex').value = cfg.iconIndex || 0;
      $('fdDisplayName').value = cfg.displayName || '';
      $('fdInfoTip').value = cfg.infoTip || '';
      $('fdFolderType').value = cfg.folderType || 'Generic';
      $('fdConfirmOp').value = String(cfg.confirmFileOp || 0);
      $('fdEncoding').value = cfg.encoding === 'gb18030' ? 'gb18030' : 'utf16le';
      setSegmented('fdHideGroup', cfg.deepHide ? 'true' : 'false');
      $('fdRawPreview').textContent = cfg.rawPreview || '（尚未创建 desktop.ini）';

      const badges = [];
      if (cfg.exists) {
        badges.push(`<span class="badge badge-ok">已美化</span>`);
        badges.push(`<span class="badge badge-neutral">属性 ${escapeHtml(cfg.attributes || '-')}</span>`);
      } else {
        badges.push(`<span class="badge badge-neutral">未美化</span>`);
      }
      if (cfg.hasSystemAttr) {
        badges.push(`<span class="badge badge-ok">目录已设 +S</span>`);
      } else if (cfg.exists) {
        badges.push(`<span class="badge badge-warn">目录缺少 +S（保存将自动修复）</span>`);
      }
      if (cfg.iconFile && cfg.iconIsAbsolute) badges.push(`<span class="badge badge-warn">绝对盘符路径</span>`);
      if (cfg.iconFile && !cfg.iconExists) badges.push(`<span class="badge badge-danger">图标不存在</span>`);
      $('fdBadges').innerHTML = badges.join('');

      if (cfg.extraKeys && cfg.extraKeys.length > 0) {
        $('fdExtraBox').hidden = false;
        $('fdExtraList').innerHTML = cfg.extraKeys.map((k) => `<span class="badge badge-neutral mono">${escapeHtml(k)}</span>`).join('');
      } else {
        $('fdExtraBox').hidden = true;
      }

      updateFolderPreview();
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  function updateFolderPreview() {
    const p = $('fdIconFile').value.trim();
    const img = $('fdPreviewImg');
    const fb = $('fdPreviewFallback');
    if (p) {
      img.src = iconUrl(p);
      img.style.display = 'block';
      fb.style.display = 'none';
      img.onerror = () => { img.style.display = 'none'; fb.style.display = 'grid'; };
    } else {
      img.style.display = 'none';
      fb.style.display = 'grid';
    }
  }

  async function saveFolder() {
    if (!state.selectedFolder) return;
    try {
      const req = {
        root: state.root,
        relPath: state.selectedFolder,
        iconFile: $('fdIconFile').value.trim(),
        iconIndex: parseInt($('fdIconIndex').value, 10) || 0,
        displayName: $('fdDisplayName').value.trim(),
        infoTip: $('fdInfoTip').value.trim(),
        confirmFileOp: parseInt($('fdConfirmOp').value, 10) || 0,
        folderType: $('fdFolderType').value,
        encoding: $('fdEncoding').value,
        deepHide: getSegmented('fdHideGroup') === 'true',
      };
      await api('/api/folders/config', { method: 'POST', body: JSON.stringify(req) });
      await selectFolder(state.selectedFolder);
      await loadFolderTreeRoot();
      toast(`已美化「${state.selectedFolder}」并自动生效`, 'ok');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  async function resetFolder() {
    if (!state.selectedFolder) return;
    const ok = await confirmDialog('清除目录美化', `确定移除「${state.selectedFolder}」的 desktop.ini 并取消系统属性吗？`);
    if (!ok) return;
    try {
      await api(`/api/folders/config?root=${encodeURIComponent(state.root)}&path=${encodeURIComponent(state.selectedFolder)}`, { method: 'DELETE' });
      await selectFolder(state.selectedFolder);
      await loadFolderTreeRoot();
      toast(`已清除「${state.selectedFolder}」美化配置`, 'ok');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  // ---- Icons Workshop ----
  async function loadIcons(reset = false) {
    const b = state.iconBrowse;
    if (reset) {
      b.offset = 0;
      b.items = [];
      $('iconGrid').innerHTML = '';
    }
    const qs = new URLSearchParams({
      root: state.root,
      q: b.query,
      category: b.category,
      group: b.group,
      offset: String(b.offset),
      limit: String(b.limit),
    });
    try {
      const res = await api(`/api/icons/list?${qs}`);
      b.total = res.total;
      b.filteredTotal = res.filteredTotal;
      b.items.push(...(res.items || []));
      b.offset = b.items.length;

      $('iconCountLabel').textContent = b.filteredTotal === b.total ? `${b.total} 个图标` : `${b.filteredTotal} / ${b.total} 个图标`;
      renderIconChips(res.categories || [], res.groups || []);
      appendIconTiles($('iconGrid'), res.items || [], false);
      $('btnLoadMoreIcons').hidden = b.offset >= b.filteredTotal;
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  function renderIconChips(cats, groups) {
    const catBox = $('iconCategoryChips');
    const allChip = `<button class="chip${state.iconBrowse.category === 'all' ? ' active' : ''}" data-cat="all">全部 (${state.iconBrowse.total})</button>`;
    const catLabel = { custom: '自定义 (custom)', root: '根目录', win10: 'Win10 图标库' };
    catBox.innerHTML = allChip + cats.map((c) =>
      `<button class="chip${state.iconBrowse.category === c.name ? ' active' : ''}" data-cat="${escapeHtml(c.name)}">${escapeHtml(catLabel[c.name] || c.name)} (${c.count})</button>`
    ).join('');
    catBox.querySelectorAll('.chip').forEach((ch) => {
      ch.onclick = () => {
        state.iconBrowse.category = ch.dataset.cat;
        state.iconBrowse.group = 'all';
        loadIcons(true);
      };
    });

    const grpBox = $('iconGroupChips');
    if (groups.length > 0 && (state.iconBrowse.category === 'all' || state.iconBrowse.category === 'win10')) {
      grpBox.innerHTML = `<button class="chip${state.iconBrowse.group === 'all' ? ' active' : ''}" data-grp="all">全部前缀</button>` +
        groups.map((g) => `<button class="chip${state.iconBrowse.group === g.name ? ' active' : ''}" data-grp="${escapeHtml(g.name)}">${escapeHtml(g.name)} (${g.count})</button>`).join('');
      grpBox.querySelectorAll('.chip').forEach((ch) => {
        ch.onclick = () => {
          state.iconBrowse.group = ch.dataset.grp;
          loadIcons(true);
        };
      });
    } else {
      grpBox.innerHTML = '';
    }
  }

  function appendIconTiles(container, items, pickerMode) {
    const frag = document.createDocumentFragment();
    for (const it of items) {
      const tile = document.createElement('div');
      tile.className = 'icon-tile';
      tile.title = it.relPath;
      const img = document.createElement('img');
      img.src = iconUrl(it.relPath);
      img.loading = 'lazy';
      img.alt = it.name;
      const label = document.createElement('div');
      label.className = 'icon-tile-name';
      label.textContent = it.name;
      tile.appendChild(img);
      tile.appendChild(label);

      if (pickerMode) {
        tile.addEventListener('click', () => {
          if (state.picker.target === 'drive') {
            $('arIconPath').value = it.relPath;
            updateDrivePreview();
          } else if (state.picker.target === 'folder') {
            $('fdIconFile').value = it.relPath;
            updateFolderPreview();
          }
          $('iconPickerModal').hidden = true;
          toast(`已选中图标：${it.name}`, 'info');
        });
      } else {
        const actions = document.createElement('div');
        actions.className = 'icon-tile-actions';
        const btnDrive = document.createElement('button');
        btnDrive.className = 'mini-act';
        btnDrive.textContent = '设为盘符';
        btnDrive.onclick = (e) => {
          e.stopPropagation();
          $('arIconPath').value = it.relPath;
          updateDrivePreview();
          document.querySelector('[data-view="drive"]').click();
          toast('已填入盘符图标，点击「保存并生效」即可', 'info');
        };
        const btnFolder = document.createElement('button');
        btnFolder.className = 'mini-act';
        btnFolder.textContent = state.selectedFolder ? '设为当前目录' : '选目录使用';
        btnFolder.onclick = (e) => {
          e.stopPropagation();
          document.querySelector('[data-view="folders"]').click();
          if (state.selectedFolder) {
            $('fdIconFile').value = it.relPath;
            updateFolderPreview();
            toast('已填入当前目录图标，点击「保存并生效」即可', 'info');
          } else {
            toast('请先在左侧选择目标目录', 'info');
          }
        };
        const btnCopy = document.createElement('button');
        btnCopy.className = 'mini-act';
        btnCopy.textContent = '复制路径';
        btnCopy.onclick = (e) => {
          e.stopPropagation();
          navigator.clipboard?.writeText(it.relPath).catch(() => {});
          toast(`已复制：${it.relPath}`, 'ok');
        };
        actions.appendChild(btnDrive);
        actions.appendChild(btnFolder);
        actions.appendChild(btnCopy);
        tile.appendChild(actions);
      }
      frag.appendChild(tile);
    }
    container.appendChild(frag);
  }

  // ---- Picker Modal ----
  async function openPicker(target) {
    state.picker.target = target;
    state.picker.query = '';
    state.picker.category = 'all';
    $('pickerTitle').textContent = target === 'drive' ? '选择盘符图标' : '选择文件夹图标';
    $('pickerSearch').value = '';
    $('iconPickerModal').hidden = false;
    await loadPickerIcons(true);
    $('pickerSearch').focus();
  }

  async function loadPickerIcons(reset = false) {
    const p = state.picker;
    if (reset) {
      p.offset = 0;
      p.items = [];
      $('pickerGrid').innerHTML = '';
    }
    const qs = new URLSearchParams({
      root: state.root,
      q: p.query,
      category: p.category,
      offset: String(p.offset),
      limit: String(p.limit),
    });
    const res = await api(`/api/icons/list?${qs}`);
    p.filteredTotal = res.filteredTotal;
    p.items.push(...(res.items || []));
    p.offset = p.items.length;

    const catBox = $('pickerCatChips');
    const catLabel = { custom: '自定义', root: '根目录', win10: 'Win10' };
    catBox.innerHTML = `<button class="chip${p.category === 'all' ? ' active' : ''}" data-cat="all">全部 (${res.total})</button>` +
      (res.categories || []).map((c) => `<button class="chip${p.category === c.name ? ' active' : ''}" data-cat="${escapeHtml(c.name)}">${escapeHtml(catLabel[c.name] || c.name)} (${c.count})</button>`).join('');
    catBox.querySelectorAll('.chip').forEach((ch) => {
      ch.onclick = () => { p.category = ch.dataset.cat; loadPickerIcons(true); };
    });

    appendIconTiles($('pickerGrid'), res.items || [], true);
    $('btnPickerLoadMore').hidden = p.offset >= p.filteredTotal;
  }

  // ---- Image to ICO Converter ----
  function initConverter() {
    const dz = $('dropZone');
    const input = $('convertFileInput');
    dz.addEventListener('click', () => input.click());
    dz.addEventListener('dragover', (e) => { e.preventDefault(); dz.classList.add('dragover'); });
    dz.addEventListener('dragleave', () => dz.classList.remove('dragover'));
    dz.addEventListener('drop', (e) => {
      e.preventDefault();
      dz.classList.remove('dragover');
      if (e.dataTransfer.files && e.dataTransfer.files[0]) handleConvertFile(e.dataTransfer.files[0]);
    });
    input.addEventListener('change', () => {
      if (input.files && input.files[0]) handleConvertFile(input.files[0]);
    });

    bindSegmented('convFitGroup', (val) => {
      state.convert.fitMode = val;
      drawConvertPreviews();
    });
    $('convRadius').addEventListener('input', (e) => {
      state.convert.radiusPct = parseInt(e.target.value, 10) || 0;
      $('convRadiusVal').textContent = `${state.convert.radiusPct}%`;
      drawConvertPreviews();
    });
    $('btnConvertIcon').addEventListener('click', submitConvert);
    $('btnConvApplyDrive').addEventListener('click', () => {
      $('arIconPath').value = state.convert.lastPath;
      updateDrivePreview();
      document.querySelector('[data-view="drive"]').click();
    });
    $('btnConvApplyFolder').addEventListener('click', () => {
      document.querySelector('[data-view="folders"]').click();
      if (state.selectedFolder) {
        $('fdIconFile').value = state.convert.lastPath;
        updateFolderPreview();
      } else {
        toast('请先在左侧选择目标目录', 'info');
      }
    });
  }

  function handleConvertFile(file) {
    state.convert.file = file;
    const base = file.name.replace(/\.[^.]+$/, '');
    if (!$('convName').value.trim()) $('convName').value = base;
    $('btnConvertIcon').disabled = false;
    $('convResultBox').hidden = true;
    const reader = new FileReader();
    reader.onload = () => {
      const img = new Image();
      img.onload = () => {
        state.convert.img = img;
        drawConvertPreviews();
      };
      img.src = reader.result;
    };
    reader.readAsDataURL(file);
  }

  function drawRoundedCanvas(canvas, img, fitMode, radiusPct) {
    const ctx = canvas.getContext('2d');
    const s = canvas.width;
    ctx.clearRect(0, 0, s, s);
    if (!img) return;
    ctx.save();
    const r = (radiusPct / 100) * s;
    ctx.beginPath();
    ctx.roundRect(0, 0, s, s, r);
    ctx.clip();

    const iw = img.naturalWidth;
    const ih = img.naturalHeight;
    if (fitMode === 'cover') {
      const side = Math.min(iw, ih);
      const ox = (iw - side) / 2;
      const oy = (ih - side) / 2;
      ctx.drawImage(img, ox, oy, side, side, 0, 0, s, s);
    } else {
      const scale = Math.min(s / iw, s / ih);
      const dw = iw * scale;
      const dh = ih * scale;
      ctx.drawImage(img, (s - dw) / 2, (s - dh) / 2, dw, dh);
    }
    ctx.restore();
  }

  function drawConvertPreviews() {
    drawRoundedCanvas($('convCanvasLg'), state.convert.img, state.convert.fitMode, state.convert.radiusPct);
    drawRoundedCanvas($('convCanvasMd'), state.convert.img, state.convert.fitMode, state.convert.radiusPct);
    drawRoundedCanvas($('convCanvasSm'), state.convert.img, state.convert.fitMode, state.convert.radiusPct);
  }

  async function submitConvert() {
    if (!state.convert.file) return;
    const fd = new FormData();
    fd.append('root', state.root);
    fd.append('file', state.convert.file);
    fd.append('name', $('convName').value.trim() || state.convert.file.name);
    fd.append('fitMode', state.convert.fitMode);
    fd.append('radiusPct', String(state.convert.radiusPct));
    try {
      const item = await api('/api/icons/convert', { method: 'POST', body: fd });
      state.convert.lastPath = item.relPath;
      $('convResultPath').textContent = item.relPath;
      $('convResultBox').hidden = false;
      state.iconBrowse.items = [];
      toast(`已生成图标：${item.name}`, 'ok');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  // ---- README Sync ----
  async function loadReadmePreview() {
    try {
      const res = await api('/api/readme/preview', {
        method: 'POST',
        body: JSON.stringify({
          root: state.root,
          depth: state.readme.depth,
          includeRootFiles: state.readme.includeRootFiles,
          overrides: state.readme.overrides,
          excludes: state.readme.excludes,
        }),
      });
      state.readme.lastRes = res;

      const badges = [];
      badges.push(res.exists ? `<span class="badge badge-ok">已找到 README.txt</span>` : `<span class="badge badge-warn">将新建 README.txt</span>`);
      badges.push(res.sectionFound ? `<span class="badge badge-ok">已精准定位区块</span>` : `<span class="badge badge-warn">未找到「▌目录结构说明」将追加</span>`);
      badges.push(`<span class="badge badge-neutral">${escapeHtml(res.encoding)}</span>`);
      if (res.changed) badges.push(`<span class="badge badge-warn">有待更新内容</span>`);
      else badges.push(`<span class="badge badge-ok">与当前目录一致</span>`);
      $('readmeBadges').innerHTML = badges.join('');

      renderReadmeEntries(res.entries || []);
      renderReadmePreviewCode();
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  let readmeDebounce = null;
  function scheduleReadmeRefresh() {
    clearTimeout(readmeDebounce);
    readmeDebounce = setTimeout(loadReadmePreview, 220);
  }

  function renderReadmeEntries(entries) {
    const box = $('readmeEntriesList');
    box.innerHTML = '';
    const srcLabel = {
      'desktop.ini': 'ini',
      'old_readme': '旧备注',
      'default': '默认',
      'override': '已改',
      'empty': '',
    };
    for (const e of entries) {
      const row = document.createElement('div');
      row.className = 'readme-row';
      row.style.marginLeft = `${(e.depth - 1) * 16}px`;

      const cb = document.createElement('input');
      cb.type = 'checkbox';
      cb.checked = e.included;
      cb.onchange = () => {
        if (cb.checked) delete state.readme.excludes[e.relPath];
        else state.readme.excludes[e.relPath] = true;
        scheduleReadmeRefresh();
      };

      const name = document.createElement('span');
      name.className = 'readme-row-name';
      name.textContent = (e.isDir ? '📁 ' : '📄 ') + e.name;
      name.title = e.relPath;

      const inp = document.createElement('input');
      inp.type = 'text';
      inp.className = 'input';
      inp.placeholder = '输入说明文字...';
      inp.value = e.description || '';
      inp.oninput = () => {
        state.readme.overrides[e.relPath] = inp.value;
        scheduleReadmeRefresh();
      };

      row.appendChild(cb);
      row.appendChild(name);
      if (srcLabel[e.source]) {
        const pill = document.createElement('span');
        pill.className = `badge ${e.source === 'desktop.ini' ? 'badge-ok' : 'badge-neutral'}`;
        pill.textContent = srcLabel[e.source];
        row.appendChild(pill);
      }
      row.appendChild(inp);
      box.appendChild(row);
    }
  }

  function renderReadmePreviewCode() {
    const res = state.readme.lastRes;
    const pre = $('readmePreviewCode');
    if (!res) { pre.textContent = ''; return; }
    if (state.readme.previewMode === 'new') {
      pre.textContent = res.newSection || '';
    } else if (state.readme.previewMode === 'full') {
      pre.textContent = res.fullPreview || '';
    } else {
      // Simple line-level diff view
      const oldLines = new Set((res.oldSection || '').split('\n'));
      const newLines = (res.newSection || '').split('\n');
      const newSet = new Set(newLines);
      let html = '';
      for (const l of (res.oldSection || '').split('\n')) {
        if (l && !newSet.has(l)) html += `<span class="diff-del">- ${escapeHtml(l)}</span>\n`;
      }
      for (const l of newLines) {
        if (!oldLines.has(l)) html += `<span class="diff-add">+ ${escapeHtml(l)}</span>\n`;
        else html += `  ${escapeHtml(l)}\n`;
      }
      pre.innerHTML = html || '（无差异）';
    }
  }

  async function applyReadme() {
    const ok = await confirmDialog('写入 README.txt', `仅更新「▌目录结构说明」区块，其余内容原封不动保留。确定写入 ${state.root}README.txt 吗？`);
    if (!ok) return;
    try {
      await api('/api/readme/apply', {
        method: 'POST',
        body: JSON.stringify({
          root: state.root,
          depth: state.readme.depth,
          includeRootFiles: state.readme.includeRootFiles,
          overrides: state.readme.overrides,
          excludes: state.readme.excludes,
        }),
      });
      await loadReadmePreview();
      toast('README.txt 目录结构已成功更新！', 'ok');
    } catch (e) {
      toast(e.message, 'err');
    }
  }

  // ---- Init & Events ----
  function bindGlobalEvents() {
    $('driveSelect').addEventListener('change', (e) => onDriveChange(e.target.value));
    $('btnRefreshCache').addEventListener('click', async () => {
      try {
        await api(`/api/system/refresh-cache?root=${encodeURIComponent(state.root)}`, { method: 'POST' });
        toast('已向资源管理器发送图标刷新通知', 'ok');
      } catch (e) { toast(e.message, 'err'); }
    });
    $('btnRestartExplorer').addEventListener('click', async () => {
      const ok = await confirmDialog('重启资源管理器', '任务栏与桌面会短暂闪烁 1 秒，以强制刷新所有盘符和文件夹图标缓存。确定继续吗？');
      if (!ok) return;
      try {
        await api('/api/system/restart-explorer', { method: 'POST' });
        toast('资源管理器已重启刷新', 'ok');
      } catch (e) { toast(e.message, 'err'); }
    });

    // Autorun
    bindSegmented('arHideGroup');
    $('arLabel').addEventListener('input', updateDrivePreview);
    $('arAction').addEventListener('input', updateDrivePreview);
    $('arIconPath').addEventListener('input', updateDrivePreview);
    $('btnPickDriveIcon').addEventListener('click', () => openPicker('drive'));
    $('btnSaveAutorun').addEventListener('click', saveAutorun);
    $('btnResetAutorun').addEventListener('click', resetAutorun);

    // Folders
    bindSegmented('fdHideGroup');
    $('fdIconFile').addEventListener('input', updateFolderPreview);
    $('fdDisplayName').addEventListener('input', () => {
      if (state.folderCfg) $('fdHeaderName').textContent = $('fdDisplayName').value.trim() || state.folderCfg.name;
    });
    $('btnReloadTree').addEventListener('click', loadFolderTreeRoot);
    $('btnPickFolderIcon').addEventListener('click', () => openPicker('folder'));
    $('btnSaveFolder').addEventListener('click', saveFolder);
    $('btnResetFolder').addEventListener('click', resetFolder);

    // Icons workshop
    bindSegmented('iconSubTabs', (sub) => {
      $('iconSubBrowse').hidden = sub !== 'browse';
      $('iconSubConvert').hidden = sub !== 'convert';
    });
    let iconSearchTimer = null;
    $('iconSearchInput').addEventListener('input', (e) => {
      clearTimeout(iconSearchTimer);
      iconSearchTimer = setTimeout(() => {
        state.iconBrowse.query = e.target.value;
        loadIcons(true);
      }, 160);
    });
    $('btnLoadMoreIcons').addEventListener('click', () => loadIcons(false));
    $('btnRescanIcons').addEventListener('click', async () => {
      try {
        const res = await api(`/api/icons/rescan?root=${encodeURIComponent(state.root)}`, { method: 'POST' });
        await loadIcons(true);
        toast(`重新扫描完成，共索引 ${res.total} 个图标`, 'ok');
      } catch (e) { toast(e.message, 'err'); }
    });

    // Picker modal
    $('btnClosePicker').addEventListener('click', () => { $('iconPickerModal').hidden = true; });
    $('iconPickerModal').addEventListener('click', (e) => {
      if (e.target === $('iconPickerModal')) $('iconPickerModal').hidden = true;
    });
    let pickerTimer = null;
    $('pickerSearch').addEventListener('input', (e) => {
      clearTimeout(pickerTimer);
      pickerTimer = setTimeout(() => {
        state.picker.query = e.target.value;
        loadPickerIcons(true);
      }, 150);
    });
    $('btnPickerLoadMore').addEventListener('click', () => loadPickerIcons(false));

    // README
    bindSegmented('readmeDepthGroup', (val) => {
      state.readme.depth = parseInt(val, 10) || 1;
      loadReadmePreview();
    });
    bindSegmented('readmePreviewMode', (val) => {
      state.readme.previewMode = val;
      renderReadmePreviewCode();
    });
    $('readmeIncludeFiles').addEventListener('change', (e) => {
      state.readme.includeRootFiles = e.target.checked;
      loadReadmePreview();
    });
    $('btnReadmeRefresh').addEventListener('click', loadReadmePreview);
    $('btnReadmeApply').addEventListener('click', applyReadme);
  }

  function startHeartbeat() {
    const ping = () => fetch('/api/system/heartbeat', { method: 'POST', credentials: 'same-origin' }).catch(() => {});
    ping();
    setInterval(ping, 2500);
  }

  async function boot() {
    initTheme();
    initNav();
    initConverter();
    bindGlobalEvents();
    startHeartbeat();
    try {
      await loadDrives();
      await Promise.all([loadAutorun(), loadFolderTreeRoot()]);
    } catch (e) {
      toast('初始化失败：' + e.message, 'err');
    }
  }

  boot();
})();
