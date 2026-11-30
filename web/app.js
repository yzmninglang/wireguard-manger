'use strict';

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

let state = null;
let csrf = '';
let autoTimer = null;
let editingId = null;
let detailId = null;
let configAccount = null;
let expiryMode = 'in';

const KIND_LABEL = {
  online: '上线',
  offline: '离线',
  expire: '到期冻结',
  create: '创建账户',
  renew: '续期',
  freeze: '冻结',
  unfreeze: '解冻',
  edit: '修改信息',
  endpoint: '端点变更',
  quota: '流量超限',
  traffic: '流量重置',
};

/* ---------------- 工具 ---------------- */

function esc(v) {
  return String(v == null ? '' : v).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[c]));
}

function shortKey(k) {
  if (!k) return '';
  return k.slice(0, 10) + '…' + k.slice(-6);
}

function fmtBytes(n) {
  n = Number(n) || 0;
  if (n <= 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return (n >= 100 ? n.toFixed(0) : n.toFixed(1)) + ' ' + units[i];
}

function fmtDur(sec) {
  sec = Math.max(0, Math.floor(sec));
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  if (m > 0) return `${m} 分`;
  return `${sec} 秒`;
}

function rel(iso) {
  if (!iso) return '—';
  const t = new Date(iso).getTime();
  const d = Math.max(0, Date.now() - t) / 1000;
  if (d < 45) return '刚刚';
  if (d < 3600) return `${Math.floor(d / 60)} 分钟前`;
  if (d < 86400) return `${Math.floor(d / 3600)} 小时前`;
  return `${Math.floor(d / 86400)} 天前`;
}

function dateText(iso) {
  if (!iso) return '—';
  return new Date(iso).toLocaleString('zh-CN', {
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  });
}

function splitCSV(v) {
  return String(v || '').split(',').map((s) => s.trim()).filter(Boolean);
}

function byId(id) {
  return state ? state.accounts.find((a) => a.id === id) : null;
}

function ipSortKey(s) {
  const m = /^(\d+)\.(\d+)\.(\d+)\.(\d+)$/.exec(s || '');
  if (!m) return 1e12;
  return (+m[1] * 2 ** 24) + (+m[2] * 2 ** 16) + (+m[3] * 256) + (+m[4]);
}

/* ---------------- HTTP ---------------- */

async function api(path, { method = 'GET', body = null, silent401 = false } = {}) {
  const headers = {};
  if (body !== null) headers['Content-Type'] = 'application/json';
  if (method !== 'GET' && method !== 'HEAD') headers['X-CSRF-Token'] = csrf;
  const res = await fetch(path, {
    method,
    headers,
    body: body !== null ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
  });
  let data = {};
  try { data = await res.json(); } catch (_) { /* ignore */ }
  if (!res.ok) {
    if (res.status === 401 && !silent401) showLogin();
    const err = new Error(data.error || `请求失败（${res.status}）`);
    err.status = res.status;
    throw err;
  }
  return data;
}

/* ---------------- 启动 ---------------- */

document.addEventListener('DOMContentLoaded', () => {
  wireEvents();
  boot();
});

async function boot() {
  try {
    state = await api('/api/state', { silent401: true });
    csrf = state.csrf;
    showApp();
    render();
    startAuto();
  } catch (e) {
    showLogin();
  }
}

function showLogin() {
  stopAuto();
  state = null;
  csrf = '';
  $('#appView').classList.add('hidden');
  $('#loginView').classList.remove('hidden');
  setTimeout(() => $('#loginPassword').focus(), 60);
}

function showApp() {
  $('#loginView').classList.add('hidden');
  $('#appView').classList.remove('hidden');
}

function startAuto() {
  stopAuto();
  if (!$('#autoRefresh').checked) return;
  autoTimer = setInterval(() => refresh(false), 10000);
}

function stopAuto() {
  if (autoTimer) clearInterval(autoTimer);
  autoTimer = null;
}

async function refresh(showErrors = true) {
  try {
    const next = await api('/api/state', { silent401: true });
    state = next;
    csrf = next.csrf;
    if (!$('#appView').classList.contains('hidden')) render();
  } catch (e) {
    if (e.status === 401) { showLogin(); return; }
    if (showErrors) toast(e.message, 'error');
  }
}

/* ---------------- 渲染 ---------------- */

function render() {
  if (!state) return;
  const sv = state.server;
  const st = state.stats;

  $('#topSub').textContent = `${sv.iface} · ${(sv.addresses || []).join(' · ') || '—'}`;
  $('#pubChip').textContent = '公钥 ' + shortKey(sv.publicKey);
  $('#pubChip').title = '服务器公钥：' + sv.publicKey;

  const problems = [];
  if (sv.dryRun) problems.push('当前为 dry-run 模式：只写配置文件，不会下发到 WireGuard。');
  if (sv.wgError) problems.push('读取 WireGuard 状态失败：' + sv.wgError);
  if (sv.lastApplyError) problems.push('下发 WireGuard 配置失败：' + sv.lastApplyError);
  if (!sv.endpoint) problems.push('未设置客户端 Endpoint，导出的配置将缺少服务器地址（请到「设置」填写）。');
  if (st.unapplied > 0) problems.push(`有 ${st.unapplied} 个账户的生效状态与 WireGuard 不一致，可点击「同步配置」重试。`);
  if (sv.rateMode === 'none' && state.accounts.some((a) => a.rateDownKbps || a.rateUpKbps)) {
    problems.push('当前服务端不支持限速（内核缺少 tc 模块），已设置的限速不会生效。');
  }
  if (state.needsPasswordChange) problems.push('仍在使用初始密码，请尽快在「设置」中修改。');
  const banner = $('#banner');
  if (problems.length) {
    banner.innerHTML = problems.map((p) => `<div>${esc(p)}</div>`).join('');
    banner.classList.remove('hidden');
  } else {
    banner.classList.add('hidden');
  }

  const cards = [
    ['账户总数', st.total, ''],
    ['在线', st.online, 'green'],
    ['手动冻结', st.frozen, 'amber'],
    ['流量超限', st.quota, 'red'],
    ['已过期', st.expired, 'red'],
    ['7 天内到期', st.expiring, 'blue'],
  ];
  $('#stats').innerHTML = cards.map(([label, value, cls]) =>
    `<div class="stat"><div class="label">${label}</div><div class="value ${cls}">${value}</div></div>`
  ).join('');

  const q = $('#search').value.trim().toLowerCase();
  const rows = state.accounts
    .filter((a) => {
      if (!q) return true;
      return [a.name, a.ipv4, a.ipv6, a.publicKey, a.email, a.note].join(' ').toLowerCase().includes(q);
    })
    .sort((a, b) => ipSortKey(a.ipv4) - ipSortKey(b.ipv4) || a.name.localeCompare(b.name, 'zh-CN'));

  $('#countLabel').textContent = q
    ? `${rows.length} / ${state.accounts.length}`
    : `${state.accounts.length} 个`;
  $('#emptyState').classList.toggle('hidden', rows.length > 0);

  $('#accountRows').innerHTML = rows.map(rowHTML).join('');

  $('#footInfo').textContent =
    `${sv.iface} · ${(sv.addresses || []).join(' · ')} · 版本 v${sv.version} · 服务启动于 ${rel(sv.startedAt)}`;
}

function statusHTML(a) {
  const labels = { online: '在线', offline: '离线', frozen: '已冻结', expired: '已过期', quota: '超量' };
  return `<span class="status ${a.status}"><i></i>${labels[a.status] || a.status}</span>`;
}

function trafficHTML(a) {
  if (!a.quotaBytes) {
    return `↓ ${fmtBytes(a.rx)}<div class="muted small">↑ ${fmtBytes(a.tx)}</div>${rateLineHTML(a)}`;
  }
  const pct = Math.min(100, (a.usedBytes / a.quotaBytes) * 100);
  const cls = pct >= 100 ? 'danger' : pct >= 85 ? 'warn' : '';
  return `<span class="${a.quotaExceeded ? 'danger-text' : ''}">${fmtBytes(a.usedBytes)} / ${fmtBytes(a.quotaBytes)}</span>
    <progress class="usage ${cls}" max="100" value="${pct.toFixed(1)}"></progress>
    <div class="muted small">本次 ↓ ${fmtBytes(a.rx)} ↑ ${fmtBytes(a.tx)}</div>${rateLineHTML(a)}`;
}

function usageHTML(a) {
  if (!a.quotaBytes) {
    return `<span class="mono">${fmtBytes(a.usedBytes)}</span><div class="muted small">未设置额度</div>`;
  }
  const pct = Math.min(100, (a.usedBytes / a.quotaBytes) * 100);
  const cls = pct >= 100 ? 'danger' : pct >= 85 ? 'warn' : '';
  const left = a.quotaBytes > a.usedBytes ? fmtBytes(a.quotaBytes - a.usedBytes) : '0 B';
  return `<span class="mono">${fmtBytes(a.usedBytes)} / ${fmtBytes(a.quotaBytes)}（${pct.toFixed(1)}%）</span>
    <progress class="usage ${cls}" max="100" value="${pct.toFixed(1)}"></progress>
    <div class="muted small">剩余 ${left}</div>`;
}

function expiryHTML(a) {
  if (!a.expiresAt) return '<span class="muted">永久</span>';
  const t = new Date(a.expiresAt).getTime();
  if (t <= Date.now()) {
    return `<span class="danger-text">已过期</span><div class="muted small">${dateText(a.expiresAt)}</div>`;
  }
  const remain = (t - Date.now()) / 1000;
  const cls = remain < 3 * 86400 ? 'warn-text' : '';
  return `<span class="${cls}">剩余 ${fmtDur(remain)}</span><div class="muted small">${dateText(a.expiresAt)}</div>`;
}

function handshakeHTML(a) {
  if (!a.lastSeen) return '<span class="muted">从未连接</span>';
  return `${esc(rel(a.lastSeen))}<div class="muted small mono">${esc(a.endpoint || '')}</div>`;
}

function rowHTML(a) {
  const actions = [
    `<button type="button" class="btn xs" data-act="detail" data-id="${a.id}">详情</button>`,
    `<button type="button" class="btn xs" data-act="edit" data-id="${a.id}">编辑</button>`,
    a.manualFrozen
      ? `<button type="button" class="btn xs warn" data-act="freeze" data-id="${a.id}">解冻</button>`
      : `<button type="button" class="btn xs warn" data-act="freeze" data-id="${a.id}">冻结</button>`,
    `<button type="button" class="btn xs danger" data-act="delete" data-id="${a.id}">删除</button>`,
  ].join('');
  const extra = a.extraAllowedIPs && a.extraAllowedIPs.length
    ? `<div class="muted small">+ ${esc(a.extraAllowedIPs.join(', '))}</div>`
    : '';
  return `<tr>
    <td>${statusHTML(a)}</td>
    <td>
      <div class="name">${esc(a.name)}</div>
      <div class="muted small mono">${esc(shortKey(a.publicKey))}</div>
    </td>
    <td class="mono addr">
      <div>${esc(a.ipv4 || '—')}</div>
      <div class="muted">${esc(a.ipv6 || '—')}</div>
      ${extra}
    </td>
    <td>${expiryHTML(a)}</td>
    <td>${handshakeHTML(a)}</td>
    <td class="mono">${trafficHTML(a)}</td>
    <td class="right actions">${actions}</td>
  </tr>`;
}

/* ---------------- 事件 ---------------- */

function wireEvents() {
  $('#loginForm').addEventListener('submit', doLogin);
  $('#btnLogout').addEventListener('click', doLogout);
  $('#btnAdd').addEventListener('click', () => openAccountDialog(null));
  $('#btnApply').addEventListener('click', doApply);
  $('#btnSettings').addEventListener('click', openSettings);
  $('#search').addEventListener('input', render);
  $('#autoRefresh').addEventListener('change', startAuto);

  $('#accountRows').addEventListener('click', (ev) => {
    const btn = ev.target.closest('button[data-act]');
    if (!btn) return;
    const a = byId(btn.dataset.id);
    if (!a) return;
    switch (btn.dataset.act) {
      case 'detail': openDetail(a); break;
      case 'edit': openAccountDialog(a); break;
      case 'freeze': toggleFreeze(a); break;
      case 'delete': removeAccount(a); break;
    }
  });

  $('#accountForm').addEventListener('submit', submitAccount);
  $('#expiryModeSeg').addEventListener('click', (ev) => {
    const b = ev.target.closest('button[data-mode]');
    if (!b) return;
    setExpiryMode(b.dataset.mode, editingId ? byId(editingId) : null);
  });

  $('#detailEditBtn').addEventListener('click', () => {
    const a = byId(detailId);
    if (!a) return;
    $('#detailDialog').close();
    openAccountDialog(a);
  });
  $('#detailConfigBtn').addEventListener('click', () => {
    const a = byId(detailId);
    if (!a) return;
    if (!a.exportable) { toast('该账户由旧配置导入，服务器没有保存客户端私钥，无法导出配置。', 'warn', 6000); return; }
    $('#detailDialog').close();
    openConfig(a);
  });
  $('#detailResetTrafficBtn').addEventListener('click', resetTraffic);

  $('#btnCopyConfig').addEventListener('click', copyConfig);
  $('#btnDownloadConfig').addEventListener('click', downloadConfig);

  $('#settingsForm').addEventListener('submit', saveSettings);
  $('#btnChangePassword').addEventListener('click', changePassword);

  $$('[data-close]').forEach((b) => b.addEventListener('click', () => b.closest('dialog').close()));
}

async function doLogin(ev) {
  ev.preventDefault();
  const pw = $('#loginPassword').value.trim();
  const errBox = $('#loginError');
  errBox.textContent = '';
  if (!pw) return;
  try {
    const res = await fetch('/api/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password: pw }),
      credentials: 'same-origin',
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) { errBox.textContent = data.error || '登录失败'; return; }
    csrf = data.csrf;
    $('#loginPassword').value = '';
    state = await api('/api/state', { silent401: true });
    csrf = state.csrf;
    showApp();
    render();
    startAuto();
    if (data.needsPasswordChange) toast('当前使用初始密码，建议在「设置」中修改', 'warn', 6000);
  } catch (e) {
    errBox.textContent = e.message || '网络错误';
  }
}

async function doLogout() {
  try { await api('/api/logout', { method: 'POST', body: {} }); } catch (_) { /* ignore */ }
  showLogin();
}

async function doApply() {
  const btn = $('#btnApply');
  btn.disabled = true;
  try {
    await api('/api/apply', { method: 'POST', body: {} });
    toast('配置已同步到 WireGuard');
    await refresh(false);
  } catch (e) {
    toast(e.message, 'error', 8000);
  } finally {
    btn.disabled = false;
  }
}

/* ---------------- 账户弹窗 ---------------- */

function openAccountDialog(a) {
  editingId = a ? a.id : null;
  $('#accountTitle').textContent = a ? '编辑账户' : '添加账户';
  $('#fId').value = a ? a.id : '';
  $('#fName').value = a ? a.name : '';
  $('#fEmail').value = a ? a.email : '';
  $('#fNote').value = a ? a.note : '';
  $('#fExtra').value = a ? (a.extraAllowedIPs || []).join(', ') : '';
  $('#fQuota').value = a && a.quotaBytes > 0 ? String(Number((a.quotaBytes / (1024 ** 3)).toFixed(3))) : '';
  $('#fRateDown').value = a && a.rateDownKbps > 0 ? String(a.rateDownKbps / 1000) : '';
  $('#fRateUp').value = a && a.rateUpKbps > 0 ? String(a.rateUpKbps / 1000) : '';
  $('#accountError').textContent = '';
  $('#accountSubmit').textContent = a ? '保存' : '创建';

  $$('#expiryModeSeg button').forEach((b) => {
    const hide = (b.dataset.mode === 'keep' || b.dataset.mode === 'extend') ? !a : false;
    b.classList.toggle('hidden', hide);
  });

  $('#pskRow').classList.toggle('hidden', !!a);
  $('#fPsk').checked = !state || state.settings.usePsk;
  $('#fExpiryValue').value = 30;
  $('#fExpiryUnit').value = '86400';

  setExpiryMode(a ? 'keep' : 'in', a);
  $('#accountDialog').showModal();
  setTimeout(() => $('#fName').focus(), 60);
}

function setExpiryMode(mode, a) {
  expiryMode = mode;
  $$('#expiryModeSeg button').forEach((b) => b.classList.toggle('active', b.dataset.mode === mode));
  $('#expiryValueRow').classList.toggle('hidden', mode === 'never' || mode === 'keep');
  const hint = $('#expiryHint');
  if (mode === 'extend' && a && a.expiresAt) {
    hint.textContent = `当前到期：${dateText(a.expiresAt)}`;
  } else if (mode === 'keep') {
    hint.textContent = a && a.expiresAt ? `当前到期：${dateText(a.expiresAt)}` : '当前：永久';
  } else {
    hint.textContent = '';
  }
}

function expirySeconds() {
  const v = Number($('#fExpiryValue').value);
  const unit = Number($('#fExpiryUnit').value);
  if (!Number.isFinite(v) || v <= 0) return 0;
  return Math.floor(v * unit);
}

function quotaFromInput() {
  const v = Number($('#fQuota').value);
  if (!Number.isFinite(v) || v <= 0) return 0;
  return Math.round(v * 1024 * 1024 * 1024);
}

function rateFromInput(sel) {
  const v = Number($(sel).value);
  if (!Number.isFinite(v) || v <= 0) return 0;
  return Math.round(v * 1000);
}

function fmtRate(kbps) {
  if (!kbps) return '不限';
  return kbps >= 1000 ? `${Number((kbps / 1000).toFixed(1))} Mbps` : `${kbps} kbps`;
}

function rateLineHTML(a) {
  if (!a.rateDownKbps && !a.rateUpKbps) return '';
  return `<div class="muted small">限速 ↓ ${fmtRate(a.rateDownKbps)} / ↑ ${fmtRate(a.rateUpKbps)}</div>`;
}

async function submitAccount(ev) {
  ev.preventDefault();
  const errBox = $('#accountError');
  errBox.textContent = '';
  const name = $('#fName').value.trim();
  if (!name) { errBox.textContent = '请填写名称'; return; }

  const payload = {
    name,
    email: $('#fEmail').value.trim(),
    note: $('#fNote').value.trim(),
    extraAllowedIPs: splitCSV($('#fExtra').value),
    quotaBytes: quotaFromInput(),
    rateDownKbps: rateFromInput('#fRateDown'),
    rateUpKbps: rateFromInput('#fRateUp'),
  };

  const btn = $('#accountSubmit');
  btn.disabled = true;
  try {
    if (editingId) {
      let resp = await api('/api/accounts/' + encodeURIComponent(editingId), { method: 'PATCH', body: payload });
      if (resp.warning) toast(resp.warning, 'warn', 8000);
      if (expiryMode !== 'keep') {
        const sec = expiryMode === 'never' ? 0 : expirySeconds();
        if (expiryMode !== 'never' && sec <= 0) { errBox.textContent = '请填写有效时长'; return; }
        resp = await api(`/api/accounts/${encodeURIComponent(editingId)}/expiry`, {
          method: 'POST',
          body: { mode: expiryMode === 'in' ? 'now' : expiryMode, seconds: sec },
        });
        if (resp.warning) toast(resp.warning, 'warn', 8000);
      }
      $('#accountDialog').close();
      toast('账户已更新');
      await refresh(false);
    } else {
      const sec = expiryMode === 'never' ? null : expirySeconds();
      if (expiryMode !== 'never' && sec <= 0) { errBox.textContent = '请填写有效时长'; return; }
      payload.expirySeconds = sec;
      payload.psk = $('#fPsk').checked;
      const resp = await api('/api/accounts', { method: 'POST', body: payload });
      if (resp.warning) toast(resp.warning, 'warn', 8000);
      $('#accountDialog').close();
      toast('账户已创建，正在生成客户端配置');
      await refresh(false);
      if (resp.account) openConfig(resp.account);
    }
  } catch (e) {
    errBox.textContent = e.message;
  } finally {
    btn.disabled = false;
  }
}

async function toggleFreeze(a) {
  const frozen = !a.manualFrozen;
  if (frozen && !confirm(`冻结账户「${a.name}」？该客户端会立即断开连接。`)) return;
  try {
    const resp = await api(`/api/accounts/${encodeURIComponent(a.id)}/freeze`, {
      method: 'POST', body: { frozen },
    });
    if (resp.warning) toast(resp.warning, 'warn', 8000);
    toast(frozen ? '账户已冻结' : '账户已解冻');
    await refresh(false);
  } catch (e) {
    toast(e.message, 'error');
  }
}

async function removeAccount(a) {
  if (!confirm(`删除账户「${a.name}」？此操作不可恢复，客户端将立即断线。`)) return;
  try {
    const resp = await api('/api/accounts/' + encodeURIComponent(a.id), { method: 'DELETE' });
    if (resp.warning) toast(resp.warning, 'warn', 8000);
    toast('账户已删除');
    await refresh(false);
  } catch (e) {
    toast(e.message, 'error');
  }
}

/* ---------------- 详情 ---------------- */

function openDetail(a) {
  detailId = a.id;
  $('#detailTitle').textContent = a.name;

  const item = (k, v, extra = '') =>
    `<div class="item ${extra}"><div class="k">${esc(k)}</div><div class="v">${v}</div></div>`;

  const info = [
    item('状态', statusHTML(a)),
    item('到期', expiryHTML(a)),
    item('流量额度', a.quotaBytes > 0 ? `<span class="mono">${fmtBytes(a.quotaBytes)}</span>` : '<span class="muted">不限</span>'),
    item('限速', (a.rateDownKbps || a.rateUpKbps) ? `↓ ${fmtRate(a.rateDownKbps)} / ↑ ${fmtRate(a.rateUpKbps)}` : '<span class="muted">不限</span>'),
    item('已用流量', usageHTML(a), 'full'),
    item('IPv4', `<span class="mono">${esc(a.ipv4 || '—')}</span>`),
    item('IPv6', `<span class="mono">${esc(a.ipv6 || '—')}</span>`),
    item('公钥', `<span class="mono small">${esc(a.publicKey)}</span>`, 'full'),
    item('最近握手', a.lastHandshake ? `${esc(dateText(a.lastHandshake))}<div class="muted small">${esc(rel(a.lastHandshake))}</div>` : '<span class="muted">从未连接</span>'),
    item('当前端点', `<span class="mono">${esc(a.endpoint || '—')}</span>`),
    item('流量', `↓ ${fmtBytes(a.rx)} · ↑ ${fmtBytes(a.tx)}`),
    item('创建时间', esc(dateText(a.createdAt))),
    item('额外 AllowedIPs', a.extraAllowedIPs && a.extraAllowedIPs.length ? `<span class="mono small">${esc(a.extraAllowedIPs.join(', '))}</span>` : '<span class="muted">无</span>'),
    item('账户 ID', `<span class="mono small">${esc(a.id)}</span>`),
    item('来源', a.imported ? '旧配置导入（无客户端私钥）' : (a.exportable ? '可导出客户端配置' : '—')),
  ].join('');

  const events = (a.events || []).slice().reverse();
  const eventHTML = events.length
    ? `<ul class="timeline">${events.map((e) =>
        `<li><span class="t">${esc(dateText(e.at))}</span><span class="e">${esc(KIND_LABEL[e.kind] || e.kind)}${e.detail ? ' · ' + esc(e.detail) : ''}</span></li>`
      ).join('')}</ul>`
    : '<p class="muted small">暂无连接记录</p>';

  $('#detailBody').innerHTML = `
    <div class="kv-grid">${info}</div>
    <h4>最近连接</h4>
    ${eventHTML}
  `;
  $('#detailDialog').showModal();
}

async function resetTraffic() {
  const a = byId(detailId);
  if (!a) return;
  const msg = a.quotaBytes > 0
    ? `重置「${a.name}」的已用流量？额度不变，重置后若因超量被冻结会立即恢复。`
    : `重置「${a.name}」的已用流量统计？`;
  if (!confirm(msg)) return;
  try {
    const resp = await api(`/api/accounts/${encodeURIComponent(a.id)}/traffic/reset`, { method: 'POST', body: {} });
    if (resp.warning) toast(resp.warning, 'warn', 8000);
    toast('已用流量已重置');
    $('#detailDialog').close();
    await refresh(false);
    const again = byId(a.id);
    if (again) openDetail(again);
  } catch (e) {
    toast(e.message, 'error');
  }
}

/* ---------------- 客户端配置 ---------------- */

async function openConfig(a) {
  configAccount = null;
  $('#configTitle').textContent = '客户端配置 · ' + a.name;
  $('#configText').textContent = '加载中…';
  $('#configError').textContent = '';
  $('#configHint').textContent = '把下面的内容保存为 .conf 文件，导入 WireGuard 客户端；手机 App 也可以直接扫下面的二维码。';
  $('#btnCopyConfig').disabled = true;
  $('#btnDownloadConfig').disabled = true;
  const qrWrap = $('#qrWrap');
  const qrImg = $('#configQr');
  qrWrap.classList.add('hidden');
  qrImg.removeAttribute('src');
  $('#configDialog').showModal();
  try {
    const resp = await api('/api/accounts/' + encodeURIComponent(a.id) + '/config');
    configAccount = { id: a.id, filename: resp.filename, text: resp.config };
    $('#configText').textContent = resp.config;
    $('#btnCopyConfig').disabled = false;
    $('#btnDownloadConfig').disabled = false;
    if (a.exportable) {
      qrImg.src = `/api/accounts/${encodeURIComponent(a.id)}/qr.png?t=${Date.now()}`;
      qrWrap.classList.remove('hidden');
    }
  } catch (e) {
    $('#configText').textContent = '';
    $('#configError').textContent = e.message;
  }
}

function selectConfigText() {
  const pre = $('#configText');
  if (!pre) return;
  const range = document.createRange();
  range.selectNodeContents(pre);
  const sel = window.getSelection();
  sel.removeAllRanges();
  sel.addRange(range);
}

// 同步兜底：必须在点击手势内直接执行。临时 textarea 要放进 dialog，
// 因为 dialog 打开时 body 其余部分是 inert 的，放 body 上会选不中/复制失败。
function legacyCopy(text) {
  const dialog = $('#configDialog');
  const ta = document.createElement('textarea');
  ta.value = text;
  ta.setAttribute('readonly', '');
  ta.style.position = 'fixed';
  ta.style.left = '-9999px';
  ta.style.top = '0';
  dialog.appendChild(ta);
  let ok = false;
  try {
    ta.focus();
    ta.select();
    ta.setSelectionRange(0, text.length);
    ok = document.execCommand('copy');
  } catch (_) {
    ok = false;
  }
  dialog.removeChild(ta);
  return ok;
}

async function copyConfig() {
  if (!configAccount) return;
  const text = configAccount.text;
  // HTTP 下不是安全上下文，navigator.clipboard 不可用，直接走同步兜底
  if (window.isSecureContext && navigator.clipboard && navigator.clipboard.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      toast('配置已复制到剪贴板');
      return;
    } catch (_) {
      // 权限被拒绝时继续走兜底
    }
  }
  if (legacyCopy(text)) {
    toast('配置已复制到剪贴板');
    return;
  }
  selectConfigText();
  toast('浏览器拦截了自动复制，已选中配置文本，请按 Ctrl+C', 'warn', 6000);
}

function downloadConfig() {
  if (!configAccount) return;
  window.location.href = `/api/accounts/${encodeURIComponent(configAccount.id)}/config?download=1`;
}

/* ---------------- 设置 ---------------- */

function openSettings() {
  if (!state) return;
  const st = state.settings;
  const sv = state.server;
  $('#sEndpoint').value = st.endpoint || '';
  $('#sDns').value = (st.dns || []).join(', ');
  $('#sAllowed').value = (st.clientAllowedIPs || []).join(', ');
  $('#sKeepalive').value = st.persistentKeepalive || 0;
  $('#sMtu').value = st.mtu || 0;
  $('#sPsk').checked = !!st.usePsk;
  $('#sClientV6').checked = !!st.clientIPv6;
  $('#sV4').value = st.v4cidr || '';
  $('#sV6').value = st.v6prefix || '';
  $('#settingsError').textContent = '';
  $('#passwordError').textContent = '';
  $('#passwordError').classList.remove('success');
  $('#pCurrent').value = '';
  $('#pNew').value = '';
  $('#pConfirm').value = '';

  const rows = [
    ['接口', sv.iface],
    ['监听端口', String(sv.listenPort)],
    ['接口地址', (sv.addresses || []).join(', ') || '—'],
    ['服务器公钥', sv.publicKey],
    ['配置文件', sv.confPath],
    ['数据目录', sv.dataDir],
    ['版本', 'v' + sv.version],
    ['运行模式', sv.dryRun ? 'dry-run（不执行 wg 命令）' : (sv.rateMode === 'userspace' ? '用户态 WireGuard（wgshim）' : '内核 WireGuard')],
    ['限速支持', sv.rateMode === 'userspace' ? '支持（用户态 WireGuard）' : sv.rateMode === 'tc' ? '支持（tc HTB + police）' : '不支持（内核缺少 tc 模块）'],
    ['启动时间', dateText(sv.startedAt)],
  ];
  $('#serverInfo').innerHTML = rows.map(([k, v]) =>
    `<dt>${esc(k)}</dt><dd class="${k === '服务器公钥' ? 'mono' : ''}">${esc(v)}</dd>`
  ).join('');
  $('#settingsDialog').showModal();
}

async function saveSettings(ev) {
  ev.preventDefault();
  const errBox = $('#settingsError');
  errBox.textContent = '';
  // 只要密码栏有内容，就先把密码改掉，避免用户填完密码却只点了「保存设置」。
  if (['pCurrent', 'pNew', 'pConfirm'].some((id) => $('#' + id).value !== '')) {
    const ok = await changePassword();
    if (!ok) return;
  }
  const payload = {
    endpoint: $('#sEndpoint').value.trim(),
    dns: splitCSV($('#sDns').value),
    clientAllowedIPs: splitCSV($('#sAllowed').value),
    persistentKeepalive: Number($('#sKeepalive').value) || 0,
    mtu: Number($('#sMtu').value) || 0,
    v4cidr: $('#sV4').value.trim(),
    v6prefix: $('#sV6').value.trim(),
    usePsk: $('#sPsk').checked,
    clientIPv6: $('#sClientV6').checked,
  };
  try {
    await api('/api/settings', { method: 'POST', body: payload });
    toast('设置已保存');
    await refresh(false);
  } catch (e) {
    errBox.textContent = e.message;
  }
}

async function changePassword() {
  const cur = $('#pCurrent').value;
  const nw = $('#pNew').value;
  const cf = $('#pConfirm').value;
  const errBox = $('#passwordError');
  errBox.classList.remove('success');
  errBox.textContent = '';
  const fail = (msg) => { errBox.textContent = msg; toast(msg, 'error', 5000); return false; };
  if (!cur || !nw) return fail('请填写当前密码和新密码');
  if (nw.length < 8) return fail('新密码至少 8 位');
  if (nw !== cf) return fail('两次输入的新密码不一致');

  const btn = $('#btnChangePassword');
  btn.disabled = true;
  try {
    const resp = await api('/api/password', { method: 'POST', body: { current: cur, new: nw } });
    csrf = resp.csrf;
    $('#pCurrent').value = '';
    $('#pNew').value = '';
    $('#pConfirm').value = '';
    errBox.textContent = '密码已修改，下次登录请使用新密码';
    errBox.classList.add('success');
    toast('密码已修改');
    await refresh(false);
    return true;
  } catch (e) {
    errBox.textContent = e.message;
    toast('修改密码失败：' + e.message, 'error', 6000);
    return false;
  } finally {
    btn.disabled = false;
  }
}

/* ---------------- Toast ---------------- */

let toastTimer = null;
function toast(msg, kind = '', ms = 3600) {
  const el = $('#toast');
  el.textContent = msg;
  el.className = 'toast show' + (kind ? ' ' + kind : '');
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.className = 'toast'; }, ms);
}
