'use strict';
const $ = (id) => document.getElementById(id);
const icons = {
  folder: 'M3 5h7l2 2h9v13H3z',
  left: 'M15 5l-7 7 7 7',
  right: 'M9 5l7 7-7 7',
  rotate: 'M3 10a9 9 0 1 1 2 8M3 4v6h6',
  plus: 'M12 4v16M4 12h16',
  minus: 'M4 12h16',
  media: 'M4 4h16v16H4zM10 8l6 4-6 4z',
  send: 'M21 3 9.5 14.5M21 3l-7 18-4.5-6.5L3 10z',
  devices: 'M13 17H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h13a2 2 0 0 1 2 2v1M6 20h7m-3 0v-3M16 10h6v11h-6z',
  settings:
    'M10 2h4l.7 2.4 2 .9L19 4.1l2.4 3.7-1.7 1.8.2 2.4 2 1.7-1.6 4-2.6-.2-1.8 1.4-.1 2.3-4 .8-1.2-2.2-2.3-.7-2.1 1.3-3-3.2 1.3-2.1-.7-2.3-2.1-1L2.4 8l2.5-.3 1.4-1.8L6 3.6 10 2ZM15.4 12a3.4 3.4 0 1 0-6.8 0 3.4 3.4 0 1 0 6.8 0',
  copy: 'M9 9h12v12H9zM15 6V3H3v12h3',
  history: 'M3 5v5h5M3 10a9 9 0 1 1 1.6 7M12 7v5l3 2',
  trash: 'M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0Zm-2 5 6 6',
  close: 'M6 6l12 12M18 6 6 18',
  shield: 'M12 2 4 5v6q0 7 8 11 8-4 8-11V5zM8.5 12l2.2 2.2 4.8-5',
  download: 'M12 3v12m-5-5 5 5 5-5M3 15v5h18v-5',
  text: 'M4 7V4h16v3M12 4v16m-4 0h8',
  file: 'M5 2h9l5 5v15H5zM14 2v6h5M9 12h6m-6 4h5',
  phone: 'M6 2h12v20H6zM11 19h2',
  laptop: 'M4 16V5h16v11M2 16h20l-1 3H3Z',
};
function el(tag, cls = '', content = '') {
  const e = document.createElement(tag);
  e.className = cls;
  e.textContent = content;
  return e;
}
function icon(key) {
  const ns = 'http://www.w3.org/2000/svg',
    svg = document.createElementNS(ns, 'svg'),
    path = document.createElementNS(ns, 'path');
  for (const [name, v] of Object.entries({
    width: 19,
    height: 19,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    'stroke-width': 1.8,
    'stroke-linecap': 'round',
    'stroke-linejoin': 'round',
    'aria-hidden': true,
  }))
    svg.setAttribute(name, v);
  path.setAttribute('d', icons[key]);
  svg.append(path);
  return svg;
}
document.querySelectorAll('[data-i]').forEach((e) => e.replaceWith(icon(e.dataset.i)));
const modal = document.querySelector('dialog');
function show(title, ...children) {
  resetPreview();
  $('title').textContent = title;
  $('body').replaceChildren(...children);
  modal.showModal();
}
$('close').onclick = () => modal.close();
modal.onclick = (e) => {
  if (
    e.target === modal &&
    (e.clientX < modal.getBoundingClientRect().left ||
      e.clientX > modal.getBoundingClientRect().right ||
      e.clientY < modal.getBoundingClientRect().top ||
      e.clientY > modal.getBoundingClientRect().bottom)
  )
    modal.close();
};
let toastTimer;
function toast(msg) {
  (modal.open ? modal : document.body).append($('toast'));
  $('toast').textContent = msg;
  $('toast').hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => ($('toast').hidden = true), 2800);
}
function button(label, click, cls = 'primary') {
  const b = el('button', cls, label);
  b.onclick = click;
  return b;
}
function confirmAction(title, explain, label, action) {
  show(
    title,
    el('p', '', explain),
    button(
      label,
      async () => {
        modal.close();
        try {
          await action();
        } catch (e) {
          toast(e.message);
        } finally {
          await sync();
        }
      },
      'primary danger',
    ),
  );
}
async function copy(value) {
  try {
    await navigator.clipboard.writeText(value);
  } catch {
    const t = el('textarea');
    t.style.cssText = 'position:fixed;left:0;top:0;opacity:0';
    t.value = value;
    (modal.open ? modal : document.body).append(t);
    t.focus();
    t.select();
    t.setSelectionRange(0, value.length);
    let success = false;
    try {
      success = document.execCommand('copy');
    } catch {
    } finally {
      t.remove();
    }
    if (!success) {
      show('请手动复制', el('pre', '', value));
      return;
    }
  }
  toast('已复制');
}
const fmt = (n) => {
  const unit = n < 1024 ? 0 : Math.min(3, Math.floor(Math.log(n) / Math.log(1024)));
  return +(n / 1024 ** unit).toFixed(1) + ' ' + ['B', 'KB', 'MB', 'GB'][unit];
};
let state = null,
  items = [],
  kind = 'all',
  selectedURL = '',
  currentLink = '',
  polling = false,
  again = false;
async function api(path, body) {
  const r = await fetch(
    '/api/' + path,
    body === undefined ? {} : { method: 'POST', headers: { 'X-Jinchuan': '1' }, body },
  );
  if (!r.ok) {
    const err = new Error((await r.text()).trim() || '连接失败');
    err.status = r.status;
    throw err;
  }
  if (r.status === 200) return r.json();
}
function deviceName() {
  const ua = navigator.userAgent;
  return /iPad/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1)
    ? 'iPad'
    : /iPhone/.test(ua)
      ? 'iPhone'
      : /Android/.test(ua)
        ? 'Android'
        : /Windows/.test(ua)
          ? 'Windows'
          : /Mac/.test(ua)
            ? 'Mac'
            : 'Linux';
}
function signedOut() {
  $('join').hidden = false;
  $('home').hidden = $('controls').hidden = true;
  state = null;
  items = [];
  selecting = false;
  chosen.clear();
  rowCache.clear();
  $('list').replaceChildren();
  modal.close();
  $('body').replaceChildren();
  $('qr').replaceChildren();
  currentLink = '';
  $('code').textContent = '';
  $('query').value = '';
  kind = 'all';
  $('filters').firstElementChild.click();
}
async function login(key) {
  try {
    if (key) await api('join', JSON.stringify({ key, name: deviceName() }));
    $('pin').value = '';
    await sync();
  } catch (e) {
    signedOut();
    toast(e.status ? e.message : '主机连接失败，请检查网络');
  }
}
$('login').onsubmit = (e) => {
  e.preventDefault();
  login($('pin').value);
};
function connection() {
  const url = state.urls.includes(selectedURL) ? selectedURL : state.urls[0];
  selectedURL = url;
  $('how').textContent = url
    ? '同一局域网下，扫码连接或在浏览器输入下方地址'
    : '暂无局域网地址，请先连接 Wi-Fi 或有线网络';
  $('qr').hidden = $('url').hidden = !url;
  $('code').textContent = state.code;
  if (!url) return;
  const link = url + '/#' + state.key;
  if (link === currentLink) return;
  currentLink = link;
  $('url').firstElementChild.textContent = url;
  const qr = qrcode(0, 'M');
  qr.addData(link);
  qr.make();
  // Only the server-generated numeric address and random token go into this SVG.
  $('qr').innerHTML = qr.createSvgTag(5, 0);
  $('qr').onclick = () =>
    show('扫码连接', $('qr').firstElementChild.cloneNode(true), el('p', '', url + '　连接码 ' + state.code));
  $('url').onclick = () => copy(url);
}
async function sync() {
  if (polling) {
    again = true;
    return;
  }
  polling = true;
  try {
    const data = await api('state?v=' + (state?.version || ''));
    const previousLimit = state?.textLimit;
    state = data;
    if (previousLimit !== data.textLimit) updateCounter();
    $('join').hidden = true;
    $('controls').hidden = $('home').hidden = false;
    $('clear').hidden = $('invite').hidden = !data.admin;
    $('status').textContent = data.admin ? '服务运行中' : '已连接';
    document.body.classList.remove('offline');
    $('count').textContent = data.others.length + 1;
    if (data.admin) connection();
    if (data.items) {
      items = data.items;
      render();
    }
  } catch (e) {
    if (e.status === 401) {
      const connected = !!state;
      signedOut();
      if (connected) toast('连接已断开，请重新输入连接码');
    } else {
      $('status').textContent = '重新连接中';
      document.body.classList.add('offline');
      if (!state) {
        signedOut();
        toast('无法连接主机，请检查服务是否开启');
      }
      console.error(e);
    }
  } finally {
    polling = false;
    if (again) {
      again = false;
      sync();
    }
  }
}
function dateText(ms) {
  const d = new Date(ms);
  return (
    (d.toDateString() === new Date().toDateString() ? '' : d.getMonth() + 1 + '/' + d.getDate() + ' ') +
    d.toTimeString().slice(0, 5)
  );
}
function download(i, cls = 'icon') {
  const a = el('a', cls, cls === 'primary' ? '下载文件' : '');
  a.href = '/api/file/' + i.id;
  a.download = i.name;
  a.title = '下载文件';
  if (cls === 'icon') a.append(icon('download'));
  return a;
}
function remove(id) {
  const all = id === 'all';
  confirmAction(
    all ? '清空全部记录？' : '删除这条记录？',
    all
      ? '主机上的所有共享文字和文件将被永久删除，其他设备也无法再访问。'
      : '这条内容将从所有设备的共享区移除，无法恢复。',
    all ? '确认清空' : '确认删除',
    async () => {
      await api('delete?id=' + id, '');
      toast(all ? '已清空' : '已删除');
    },
  );
}
const rowCache = new Map();
function render() {
  const visibleIDs = new Set(items.map((i) => i.id));
  for (const id of rowCache.keys()) if (!visibleIDs.has(id)) rowCache.delete(id);
  const q = $('query').value.trim().toLowerCase();
  const filtered = items.filter(
    (i) => (kind === 'all' || i.kind === kind) && (!q || (i.name || i.text).toLowerCase().includes(q)),
  );
  $('total').textContent = items.length;
  $('clear').disabled = !items.length;
  $('empty').hidden = filtered.length > 0;
  $('empty').querySelector('h3').textContent = q
    ? '未找到相关内容'
    : kind === 'all'
      ? '暂无传输记录'
      : '暂无此类记录';
  $('empty').querySelector('p').textContent = q ? '换个关键词试试' : '发送的内容会自动显示在这里';
  const rows = filtered.map((i) => {
    if (rowCache.has(i.id)) return rowCache.get(i.id);
    const row = el('div', 'item row'),
      pic = button('', () => preview(i), 'thumb ' + i.kind);
    pic.title = '查看详情';
    if (i.kind === 'image' && i.size < 12 * 1024 ** 2) {
      const img = el('img');
      img.loading = 'lazy';
      img.src = '/api/file/' + i.id + '?preview=1';
      img.alt = i.name;
      pic.append(img);
    } else pic.append(icon(i.media ? 'media' : i.kind === 'image' ? 'file' : i.kind));
    const detail = button('', () => preview(i), 'detail');
    const meta = [
      i.mine ? '本机' : i.from,
      dateText(i.created),
      i.kind === 'text' ? characterCount(i.text) + ' 字' : fmt(i.size),
    ];
    const label =
      (i.folder ? i.folder + '/' + i.name : i.name) ||
      (i.text.length > 160 ? i.text.slice(0, 160).replace(/[\uD800-\uDBFF]$/, '') + '…' : i.text);
    detail.append(el('strong', '', label), el('small', '', meta.join(' · ')));
    const box = el('input', 'pick');
    box.type = 'checkbox';
    box.setAttribute('aria-label', '选择记录');
    box.onchange = () => {
      if (box.checked) chosen.add(i.id);
      else chosen.delete(i.id);
      refreshBatch();
    };
    row.dataset.id = i.id;
    row.append(box, pic, detail);
    row.addEventListener(
      'click',
      (e) => {
        if (selecting && e.target !== box) {
          e.preventDefault();
          e.stopPropagation();
          box.click();
        }
      },
      true,
    );
    if (i.kind === 'text') {
      const b = button('', () => copy(i.text), 'icon');
      b.append(icon('copy'));
      b.title = '复制文字';
      row.append(b);
    } else row.append(download(i));
    if (i.mine || state.admin) {
      const b = button('', () => remove(i.id), 'icon danger');
      b.append(icon('trash'));
      b.title = '删除记录';
      row.append(b);
    }
    rowCache.set(i.id, row);
    return row;
  });
  $('list').replaceChildren(...rows);
  refreshBatch();
}
$('clear').onclick = () => remove('all');
$('filters').onclick = (e) => {
  if (!e.target.dataset.kind) return;
  kind = e.target.dataset.kind;
  for (const b of $('filters').children) b.classList.toggle('selected', b === e.target);
  render();
};
$('search').onclick = () => {
  $('query').hidden = !$('query').hidden;
  if (!$('query').hidden) $('query').focus();
  else {
    $('query').value = '';
    render();
  }
};
$('query').oninput = render;
$('query').onkeydown = (e) => {
  if (e.key === 'Escape') $('search').click();
};
const msg = $('message');
// Native maxlength counts UTF-16 units and silently truncates pasted text.
function characterCount(text) {
  let count = 0;
  for (const char of text) count++;
  return count;
}
function updateCounter() {
  if (!state) return;
  const count = characterCount(msg.value);
  const excess = count - state.textLimit;
  $('counter').textContent = count + ' / ' + state.textLimit + (excess > 0 ? '，超出 ' + excess + ' 字' : '');
  msg.setAttribute('aria-invalid', String(excess > 0));
  return excess;
}
msg.oninput = updateCounter;
msg.onkeydown = (e) => {
  if ((e.metaKey || e.ctrlKey) && e.key === 'Enter' && !e.isComposing) $('send').click();
};
$('send').onclick = async () => {
  const text = msg.value;
  if (!state) return;
  if (updateCounter() > 0) {
    msg.focus();
    toast('单条文字最多 ' + state.textLimit + ' 字，请分开发送');
    return;
  }
  if (!text.trim()) {
    msg.focus();
    toast('请先输入文字');
    return;
  }
  $('send').disabled = true;
  try {
    await api('text', text);
    if (msg.value === text) {
      msg.value = '';
      updateCounter();
    }
    toast('文字已发送');
    await sync();
  } catch (e) {
    toast(e.status ? e.message : '发送失败，请检查网络');
  } finally {
    $('send').disabled = false;
  }
};
const queue = [];
let uploading = false,
  request;
function upload(file) {
  return new Promise((resolve, reject) => {
    if (file.size > 10 * 1024 ** 3) {
      reject(Error('单个文件最大 10 GB'));
      return;
    }
    const x = (request = new XMLHttpRequest());
    const path = paths.get(file) || file.webkitRelativePath || '';
    x.open(
      'POST',
      '/api/file?name=' +
        encodeURIComponent(file.name) +
        '&folder=' +
        encodeURIComponent(path.slice(0, Math.max(0, path.lastIndexOf('/')))),
    );
    x.setRequestHeader('X-Jinchuan', '1');
    x.upload.onprogress = (e) => {
      const pct = e.total ? Math.floor((e.loaded / e.total) * 100) : 0;
      $('progress').querySelector('progress').value = pct;
      $('percent').textContent = pct + '%';
    };
    x.onload = () => (x.status === 201 ? resolve() : reject(Error(x.responseText.trim() || '上传失败')));
    x.onerror = () => reject(Error('网络中断，请重试'));
    x.onabort = () => reject(Error('已取消上传'));
    x.send(file);
  });
}
async function enqueue(files) {
  queue.push(...files);
  if (uploading || !queue.length) return;
  uploading = true;
  $('progress').hidden = false;
  const failures = [];
  let done = 0;
  while (queue.length) {
    const f = queue.shift();
    $('filename').textContent = (queue.length ? '另有 ' + queue.length + ' 个等待 · ' : '') + f.name;
    $('percent').textContent = '0%';
    $('progress').querySelector('progress').value = 0;
    try {
      await upload(f);
      done++;
      sync();
    } catch (e) {
      failures.push(f.name + ' · ' + e.message);
    }
  }
  uploading = false;
  $('progress').hidden = true;
  if (failures.length) show('已发送 ' + done + ' 个文件', el('pre', '', failures.join('\n')));
  else toast('已发送 ' + done + ' 个文件');
}
$('cancel').onclick = () => {
  queue.length = 0;
  request?.abort();
};
$('drop').onclick = () => $('files').click();
$('files').onchange = (e) => {
  enqueue(e.target.files);
  e.target.value = '';
};
document.addEventListener('paste', (e) => {
  if (state && !modal.open && e.clipboardData.files.length) {
    e.preventDefault();
    pasteFiles(Array.from(e.clipboardData.files));
  }
});
let dragTimer;
document.ondragover = (e) => {
  e.preventDefault();
  if (!state || modal.open || !e.dataTransfer.types.includes('Files')) return;
  $('drag').hidden = false;
  clearTimeout(dragTimer);
  dragTimer = setTimeout(() => ($('drag').hidden = true), 350);
};
document.ondrop = (e) => {
  e.preventDefault();
  $('drag').hidden = true;
  if (state && !modal.open) dropFiles(e.dataTransfer);
};
function start() {
  const key = location.hash.slice(1);
  history.replaceState(null, '', '/');
  login(key);
}
window.addEventListener('DOMContentLoaded', start);
window.onhashchange = start;
setInterval(() => {
  if (state && !document.hidden) sync();
}, 2400);
document.addEventListener('visibilitychange', () => {
  if (!document.hidden && state) sync();
});
window.addEventListener('beforeunload', (e) => {
  if (uploading) {
    e.preventDefault();
    e.returnValue = '';
  }
});
