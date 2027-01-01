'use strict';

const prefs = {
  get(key, fallback = '') {
    try {
      return localStorage.getItem('jc_' + key) ?? fallback;
    } catch {
      return fallback;
    }
  },
  set(key, value) {
    try {
      localStorage.setItem('jc_' + key, value);
    } catch {
      toast('浏览器无法保存偏好');
    }
  },
};
const theme = matchMedia('(prefers-color-scheme: dark)');
function applyTheme() {
  const mode = prefs.get('theme', 'auto');
  document.documentElement.classList.toggle('dark', mode === 'dark' || (mode === 'auto' && theme.matches));
}
applyTheme();
theme.addEventListener('change', applyTheme);
function field(title, control) {
  const row = el('label', 'row option');
  row.append(el('span', 'space', title), control);
  return row;
}
function selectField(title, options, value, change) {
  const select = el('select');
  for (const [key, name] of options) {
    const opt = el('option', '', name);
    opt.value = key;
    opt.selected = key === String(value);
    select.append(opt);
  }
  select.onchange = () => change(select.value);
  return field(title, select);
}
function deviceChange(action, extra) {
  return api('device', JSON.stringify({ action, ...extra }));
}
$('devices').onclick = () => {
  const rows = [],
    name = el('input');
  name.value = state.name;
  name.setAttribute('aria-label', '设备名称');
  const own = el('div', 'row own');
  own.append(
    name,
    button(
      '改名',
      async () => {
        try {
          await deviceChange('rename', { name: name.value });
          modal.close();
          toast('设备名称已更新');
          sync();
        } catch (e) {
          toast(e.message);
        }
      },
      'link',
    ),
  );
  const members = state.admin ? state.devices : state.others.map((name) => ({ name, online: true }));
  for (const d of members.sort((a, b) => Number(b.online) - Number(a.online))) {
    const row = el('div', 'row member');
    const info = el('div', 'space');
    info.append(
      el('b', '', d.name),
      el('small', '', (d.online ? '在线' : '离线') + (d.trusted ? ' · 已信任' : '')),
    );
    row.append(icon('devices'), info);
    if (state.admin) {
      if (!d.trusted && d.online)
        row.append(
          button(
            '信任',
            () =>
              confirmAction(
                '信任此浏览器？',
                '此浏览器在 30 天内重新访问时无需输入连接码。请只信任自己的设备。',
                '信任 30 天',
                () => deviceChange('trust', { id: d.id }),
              ),
            'link',
          ),
        );
      row.append(
        button(
          '移除',
          () =>
            confirmAction(
              '移除此设备？',
              '当前会话和信任将失效。要阻止使用原连接码重新加入，请在设置中重置连接码。',
              '移除设备',
              () => deviceChange('kick', { id: d.id }),
            ),
          'link red',
        ),
      );
    }
    rows.push(row);
  }
  show(
    '设备管理',
    el('p', '', '本机名称'),
    own,
    el('p', '', members.length ? '其他浏览器会话' : '暂无其他设备'),
    ...rows,
  );
};
const retention = [
  ['0', '手动清理'],
  ['1', '1 小时'],
  ['24', '24 小时'],
  ['168', '7 天'],
];
$('settings').onclick = () => {
  const paste = el('input');
  paste.type = 'checkbox';
  paste.checked = prefs.get('confirm', 'yes') === 'yes';
  paste.onchange = () => prefs.set('confirm', paste.checked ? 'yes' : 'no');
  const parts = [
    selectField(
      '网页外观',
      [
        ['auto', '跟随系统'],
        ['light', '浅色'],
        ['dark', '深色'],
      ],
      prefs.get('theme', 'auto'),
      (v) => {
        prefs.set('theme', v);
        applyTheme();
      },
    ),
    field('粘贴图片或文件时先确认', paste),
    button('设备管理', () => $('devices').click(), 'link settings-link'),
    el(
      'p',
      '',
      '已用 ' +
        fmt(state.used) +
        ' / 20 GB，记录 ' +
        items.length +
        ' / 500 条。单个文件最大 10 GB，单条文字最多 10 万字。',
    ),
  ];
  if (state.admin) {
    if (state.urls.length > 1)
      parts.push(
        selectField(
          '连接地址',
          state.urls.map((u) => [u, u]),
          selectedURL,
          (v) => {
            selectedURL = v;
            connection();
          },
        ),
      );
    parts.push(
      selectField('自动清理', retention, state.hours, (v) => {
        const hours = Number(v);
        const change = async () => {
          await deviceChange('cleanup', { hours });
          toast('清理设置已更新');
        };
        if (hours)
          confirmAction(
            '启用自动清理？',
            '将立即永久删除超过 ' +
              hours +
              ' 小时的已有记录和文件，以后每分钟清理一次。已另存的副本不受影响。',
            '确认启用',
            change,
          );
        else
          change()
            .then(() => {
              modal.close();
              sync();
            })
            .catch((e) => toast(e.message));
      }),
    );
    if (state.desktop)
      parts.push(
        el('p', '', 'Mac 快捷键、来件通知、自动保存和登录时启动可在菜单栏 ⇄ 的「偏好设置」中开启。'),
      );
  } else
    parts.push(
      el(
        'p',
        '',
        state.hours ? '主机会自动清理超过 ' + state.hours + ' 小时的记录。' : '记录保留到手动删除。',
      ),
    );
  parts.push(el('p', '', '已连接设备可查看全部内容。HTTP 明文传输，仅限可信网络。'));
  if (state.admin)
    parts.push(
      button('重置连接码', () =>
        confirmAction(
          '重置连接码？',
          '旧二维码和所有访客会话、信任授权将失效，记录保留。',
          '重置并断开其他设备',
          async () => {
            await api('reset', '');
            toast('已重置连接码');
          },
        ),
      ),
    );
  show('共享设置', ...parts);
};

let selecting = false;
const chosen = new Set();
function refreshBatch() {
  const rows = Array.from($('list').children);
  for (const id of chosen) if (!items.some((i) => i.id === id)) chosen.delete(id);
  if (!items.length) selecting = false;
  $('multi').disabled = items.length === 0;
  $('multi').textContent = selecting ? '取消' : '多选';
  $('list').classList.toggle('selecting', selecting);
  $('batch').hidden = !selecting;
  rows.forEach((r) => {
    r.querySelector('.pick').checked = chosen.has(r.dataset.id);
  });
  $('selectAll').textContent =
    rows.length && rows.every((r) => chosen.has(r.dataset.id)) ? '取消全选' : '全选当前';
  const a = $('archive');
  a.textContent = '打包下载 (' + chosen.size + ')';
  if (chosen.size) a.href = '/api/archive?ids=' + [...chosen].join(',');
  else a.removeAttribute('href');
}
$('multi').onclick = () => {
  selecting = !selecting;
  chosen.clear();
  refreshBatch();
};
$('selectAll').onclick = () => {
  const ids = Array.from($('list').children, (r) => r.dataset.id);
  const remove = ids.every((id) => chosen.has(id));
  ids.forEach((id) => (remove ? chosen.delete(id) : chosen.add(id)));
  refreshBatch();
};
const paths = new WeakMap();
$('folderButton').hidden = !('webkitdirectory' in $('folder'));
$('folderButton').onclick = () => $('folder').click();
$('folder').onchange = (e) => {
  sendFolder([...e.target.files]);
  e.target.value = '';
};
function sendFolder(files) {
  if (!files.length) return toast('文件夹中没有可发送的文件');
  if (files.length + items.length > 500) return toast('共享区最多 500 条，请分批发送或先清理');
  show(
    '发送文件夹',
    el(
      'p',
      '',
      files.length +
        ' 个文件，共 ' +
        fmt(files.reduce((a, b) => a + b.size, 0)) +
        '。打包下载时保留目录结构。',
    ),
    button('确认发送', () => {
      modal.close();
      enqueue(files);
    }),
  );
}
async function dropFiles(dt) {
  const roots = Array.from(dt.items || [], (i) => i.webkitGetAsEntry?.()).filter(Boolean);
  if (!roots.some((e) => e.isDirectory)) return enqueue(dt.files);
  const all = [];
  async function collect(e) {
    if (e.isFile) {
      const file = await new Promise((ok, no) => e.file(ok, no));
      paths.set(file, e.fullPath.replace(/^\//, ''));
      all.push(file);
      if (all.length > 500) throw Error('一次最多选择 500 个文件');
    } else {
      const reader = e.createReader();
      while (true) {
        const chunk = await new Promise((ok, no) => reader.readEntries(ok, no));
        if (!chunk.length) break;
        for (const child of chunk) await collect(child);
      }
    }
  }
  try {
    for (const root of roots) await collect(root);
    sendFolder(all);
  } catch (e) {
    toast(e.message || '无法读取文件夹');
  }
}
let previewURL = '',
  navigate = null;
function resetPreview() {
  if (previewURL) URL.revokeObjectURL(previewURL);
  previewURL = '';
  navigate = null;
  modal.classList.remove('wide');
  $('body')
    .querySelectorAll('video,audio')
    .forEach((e) => {
      e.pause();
      e.removeAttribute('src');
      e.load();
    });
}
modal.addEventListener('close', () => {
  if (!modal.open) {
    resetPreview();
    $('body').replaceChildren();
  }
});
function pasteFiles(files) {
  if (prefs.get('confirm', 'yes') === 'no') return enqueue(files);
  const first = files[0],
    parts = [];
  if (/^image\/(png|gif|jpeg|webp)$/.test(first.type)) {
    const img = el('img', 'paste-image');
    parts.push(img);
  }
  parts.push(
    el(
      'p',
      '',
      files.length + ' 个文件 · ' + fmt(files.reduce((v, f) => v + f.size, 0)) + ' · ' + first.name,
    ),
    button('确认发送', () => {
      modal.close();
      enqueue(files);
    }),
  );
  show('粘贴预览', ...parts);
  if (parts[0].tagName === 'IMG') {
    previewURL = URL.createObjectURL(first);
    parts[0].src = previewURL;
  }
}
function tool(title, symbol, action) {
  const b = button('', action, 'icon');
  b.title = title;
  b.setAttribute('aria-label', title);
  b.append(icon(symbol));
  return b;
}
async function copyImage(img) {
  try {
    if (!img.naturalWidth || !navigator.clipboard?.write || !window.ClipboardItem) throw Error();
    const png = new Promise((resolve, reject) => {
      const canvas = el('canvas');
      canvas.width = img.naturalWidth;
      canvas.height = img.naturalHeight;
      canvas.getContext('2d').drawImage(img, 0, 0);
      canvas.toBlob((b) => (b ? resolve(b) : reject(Error())), 'image/png');
    });
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': png })]);
    toast('已复制原尺寸图片');
  } catch {
    toast('此浏览器不支持直接复制，请长按或右键图片复制');
  }
}
function preview(i) {
  if (i.kind === 'text')
    return show(
      '文字内容',
      el('pre', '', i.text),
      button('复制文字', () => copy(i.text)),
    );
  const caption = el('p', 'caption', (i.folder ? i.folder + '/' : '') + i.name + ' · ' + fmt(i.size));
  const src = '/api/file/' + i.id + '?preview=1';
  if (i.kind === 'image') {
    const pics = items.filter((t) => t.kind === 'image'),
      current = pics.findIndex((p) => p.id === i.id);
    const stage = el('div', 'stage'),
      img = el('img'),
      tools = el('div', 'tools');
    let scale = 1,
      angle = 0;
    function fit() {
      if (!img.naturalWidth) return;
      const sideways = angle % 180 !== 0;
      const w = sideways ? img.naturalHeight : img.naturalWidth,
        h = sideways ? img.naturalWidth : img.naturalHeight;
      const factor = Math.min(stage.clientWidth / w, stage.clientHeight / h, 1) * scale;
      img.style.width = img.naturalWidth * factor + 'px';
      img.style.height = img.naturalHeight * factor + 'px';
      img.style.transform = 'rotate(' + angle + 'deg)';
      stage.firstChild.style.width = w * factor + 'px';
      stage.firstChild.style.height = h * factor + 'px';
    }
    img.onload = fit;
    img.alt = i.name;
    img.src = src;
    const box = el('div', 'frame');
    box.append(img);
    stage.append(box);
    show('图片预览  ' + (current + 1) + ' / ' + pics.length, stage, tools, caption, download(i, 'primary'));
    modal.classList.add('wide');
    navigate = (delta) => preview(pics[(current + delta + pics.length) % pics.length]);
    if (pics.length > 1) tools.append(tool('上一张', 'left', () => navigate(-1)));
    tools.append(
      tool('缩小', 'minus', () => {
        scale = Math.max(0.25, scale / 1.4);
        fit();
      }),
      tool('放大', 'plus', () => {
        scale = Math.min(6, scale * 1.4);
        fit();
      }),
      tool('旋转', 'rotate', () => {
        angle += 90;
        fit();
      }),
      tool('复制图片', 'copy', () => copyImage(img)),
    );
    if (pics.length > 1) tools.append(tool('下一张', 'right', () => navigate(1)));
    requestAnimationFrame(fit);
  } else if (i.media) {
    const media = el(i.media.startsWith('audio') ? 'audio' : 'video');
    media.controls = true;
    media.playsInline = true;
    media.preload = 'metadata';
    media.src = src;
    media.onerror = () => {
      if (media.hasAttribute('src')) toast('浏览器无法播放此格式，可下载原文件');
    };
    show('媒体预览', media, caption, download(i, 'primary'));
    modal.classList.add('wide');
  } else show('文件详情', caption, download(i, 'primary'));
}
document.addEventListener('keydown', (e) => {
  if (modal.open && navigate && ['ArrowLeft', 'ArrowRight'].includes(e.key)) {
    e.preventDefault();
    navigate(e.key === 'ArrowLeft' ? -1 : 1);
  }
});
