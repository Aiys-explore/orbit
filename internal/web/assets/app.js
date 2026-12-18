(() => {
  'use strict';

  const AGENT_LABEL = {
    'claude': 'Claude Code',
    'codex': 'Codex',
    'zcode': 'ZCode',
    'minimax-code': 'MiniMax Code',
    'deepseek': 'DeepSeek Harness'
  };
  const STATUS = {
    idle: { label: '空闲', cls: 'idle' },
    working: { label: '工作中', cls: 'working' },
    waiting_approval: { label: '等待审批', cls: 'waiting_approval' },
    error: { label: '出错', cls: 'error' },
    done: { label: '已完成', cls: 'done' }
  };
  const MSG_STATUS = { queued: '排队中', delivering: '发送中', delivered: '已送达', failed: '发送失败', cancelled: '已取消' };
  const FLOW_STATE = {
    queued: { label: '排队中', cls: 'idle' },
    delivering: { label: '发送中', cls: 'working' },
    delivered: { label: '已送达', cls: 'done' },
    failed: { label: '发送失败', cls: 'error' },
    cancelled: { label: '已取消', cls: 'idle' }
  };
  const OPEN_HINT = {
    'codex': { label: '在 Codex 中打开 ↗', title: '在 Codex 中打开这个会话' },
    'zcode': { label: '前置 ZCode ↗', title: '把 ZCode 窗口带到前台' },
    'minimax-code': { label: '前置 MiniMax Code ↗', title: '把 MiniMax Code 窗口带到前台' }
  };
  const OPEN_UNSUPPORTED = '该 Agent 暂不支持从 Orbit 跳转';
  const COLLAPSE_KEY = 'orbit.collapsedAgents';
  const THEME_KEY = 'orbit.theme';
  const THEMES = { system: '跟随系统', dark: '暗夜', light: '日光', warm: '暖纸' };
  const EMPTY_TEXT = {
    approvals: '当前没有待审批请求',
    sessions: '还没有会话。接入 Agent 后发起对话，或在「接入与设置」中启动 MiniMax Code 的 ACP 托管会话。',
    flows: '暂无流转记录。Agent 之间通过 Orbit MCP 互发消息，或你在会话详情里回复后，会出现在这里。'
  };

  let token = '';
  let state = null;
  let source = null;
  let acpLoaded = false;
  let acpForm = { cwd: '', command: '' };
  let acpBot = null;
  let gateBot = null;
  let selectedKey = '';
  let detail = null;
  let detailRelatedKey = '';
  let flowCountMap = new Map();
  let roadmapRange = 'auto';
  let roadmapSelected = null;
  let roadmapRenderQueued = false;
  let themeChoice = 'system';
  const drafts = new Map();
  const busy = new Set();
  const collapsedGroups = loadCollapsedGroups();
  let toastTimer = null;

  function $(id) { return document.getElementById(id); }

  function esc(value) {
    return String(value == null ? '' : value).replace(/[&<>"']/g, (ch) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
    }[ch]));
  }

  function el(tag, props, ...kids) {
    const node = document.createElement(tag);
    if (props) {
      for (const [k, v] of Object.entries(props)) {
        if (v == null || v === false) continue;
        if (k === 'class') node.className = v;
        else if (k === 'text') node.textContent = v;
        else if (k === 'dataset') Object.assign(node.dataset, v);
        else if (k === 'on') {
          for (const [ev, fn] of Object.entries(v)) node.addEventListener(ev, fn);
        } else if (k === 'value') node.value = v;
        else if (v === true) node.setAttribute(k, '');
        else node.setAttribute(k, String(v));
      }
    }
    for (const kid of kids.flat(Infinity)) {
      if (kid == null || kid === false) continue;
      node.append(kid.nodeType ? kid : document.createTextNode(String(kid)));
    }
    return node;
  }

  function setText(node, text) {
    if (!node) return;
    if (node.textContent !== text) node.textContent = text;
  }

  function setHidden(node, hidden) {
    if (!node) return;
    node.classList.toggle('hidden', !!hidden);
  }

  function setConn(kind, text) {
    const box = $('conn');
    box.className = 'conn' + (kind ? ' ' + kind : '');
    $('conn-text').textContent = text;
    // A dedicated title marks a live connection so the Edge app window lookup
    // can tell a working panel apart from a stale window left by an old run.
    document.title = kind === 'ok' ? 'Orbit' : (kind === 'bad' ? 'Orbit · 未连接' : 'Orbit · 连接中');
  }

  function showGate(show) {
    $('gate').classList.toggle('hidden', !show);
    $('dashboard').classList.toggle('hidden', show);
  }

  function toast(msg, isError) {
    const box = $('toast');
    box.textContent = msg;
    box.className = 'show' + (isError ? ' error' : '');
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => { box.className = ''; }, 2800);
  }

  async function api(path, options = {}) {
    if (!token) throw new Error('缺少访问令牌');
    const init = { method: options.method || 'GET', headers: { 'X-Orbit-Token': token } };
    if (options.body !== undefined) {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(options.body);
    }
    let resp;
    try {
      resp = await fetch(path, init);
    } catch (err) {
      throw new Error('无法连接到本地服务');
    }
    let data = {};
    try { data = await resp.json(); } catch (err) { /* empty body */ }
    if (resp.status === 401) {
      showGate(true);
      throw new Error('访问令牌无效，请重新输入');
    }
    if (!resp.ok) throw new Error(data.error || ('请求失败 (' + resp.status + ')'));
    return data;
  }

  async function refresh() {
    try {
      const data = await api('/api/state');
      applyState(data);
      setConn('ok', '已连接');
    } catch (err) {
      toast(err.message, true);
    }
  }

  async function loadSettings() {
    try {
      const s = await api('/api/settings');
      acpLoaded = true;
      acpForm.cwd = s.acpCwd || '';
      acpForm.command = Array.isArray(s.acpCommand) ? s.acpCommand.join(' ') : '';
      const cwdInput = $('acp-cwd');
      const cmdInput = $('acp-command-input');
      if (cwdInput && document.activeElement !== cwdInput) cwdInput.value = acpForm.cwd;
      if (cmdInput && document.activeElement !== cmdInput) cmdInput.value = acpForm.command;
      updateACP();
    } catch (err) {
      if (!token) showGate(true);
    }
  }

  function connect() {
    if (!token) {
      showGate(true);
      setConn('bad', '需要访问令牌');
      return;
    }
    showGate(false);
    if (source) { source.close(); source = null; }
    setConn('', '连接中…');
    const es = new EventSource('/api/events?token=' + encodeURIComponent(token));
    source = es;
    es.addEventListener('state', (e) => {
      try {
        applyState(JSON.parse(e.data));
        setConn('ok', '已连接');
      } catch (err) { /* ignore malformed event */ }
    });
    es.onerror = () => {
      if (es === source) setConn('bad', '连接中断，重连中…');
    };
    if (!acpLoaded) loadSettings();
  }

  function submitToken() {
    const input = $('token-input');
    const value = input.value.trim();
    if (!value) { toast('请输入访问令牌', true); return; }
    token = value;
    input.value = '';
    try { history.replaceState(null, '', location.pathname); } catch (err) { /* ignore */ }
    connect();
  }

  /* ---------- themes ---------- */

  function loadThemeChoice() {
    try {
      const v = localStorage.getItem(THEME_KEY);
      if (v && THEMES[v]) return v;
    } catch (err) { /* ignore */ }
    return 'system';
  }

  function resolveTheme(choice) {
    if (choice === 'system') {
      const light = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
      return light ? 'light' : 'dark';
    }
    return choice;
  }

  function applyTheme() {
    document.documentElement.dataset.theme = resolveTheme(themeChoice);
    document.documentElement.dataset.themeChoice = themeChoice;
    const label = THEMES[themeChoice] || THEMES.system;
    setText($('theme-btn-label'), label);
    const swatch = $('theme-btn-swatch');
    if (swatch) swatch.dataset.themeSwatch = themeChoice;
    const btn = $('theme-btn');
    if (btn) btn.title = '外观主题：' + label;
    document.querySelectorAll('.theme-option').forEach((opt) => {
      const active = opt.dataset.themeChoice === themeChoice;
      opt.classList.toggle('is-active', active);
      opt.setAttribute('aria-checked', active ? 'true' : 'false');
    });
  }

  function setThemePop(open) {
    const pop = $('theme-pop');
    const btn = $('theme-btn');
    if (!pop || !btn) return;
    pop.classList.toggle('hidden', !open);
    btn.setAttribute('aria-expanded', open ? 'true' : 'false');
  }

  function chooseTheme(choice) {
    if (!THEMES[choice]) return;
    themeChoice = choice;
    try { localStorage.setItem(THEME_KEY, choice); } catch (err) { /* ignore */ }
    applyTheme();
    setThemePop(false);
  }

  function initTheme() {
    themeChoice = loadThemeChoice();
    applyTheme();
    if (window.matchMedia) {
      const mq = window.matchMedia('(prefers-color-scheme: light)');
      const onChange = () => { if (themeChoice === 'system') applyTheme(); };
      if (mq.addEventListener) mq.addEventListener('change', onChange);
      else if (mq.addListener) mq.addListener(onChange);
    }
    const btn = $('theme-btn');
    if (btn) {
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        const pop = $('theme-pop');
        setThemePop(!!pop && pop.classList.contains('hidden'));
      });
    }
    document.querySelectorAll('.theme-option').forEach((opt) => {
      opt.addEventListener('click', () => chooseTheme(opt.dataset.themeChoice));
    });
    document.addEventListener('click', (e) => {
      const picker = $('theme-picker');
      if (picker && !picker.contains(e.target)) setThemePop(false);
    });
    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') setThemePop(false);
    });
  }

  /* ---------- helpers ---------- */

  function agentName(agent) {
    const clients = (state && state.clients) || [];
    const client = clients.find(c => c.agent === agent);
    return (client && client.displayName) || AGENT_LABEL[agent] || agent || '未知';
  }

  function sessionByKey(key) {
    if (!key || !state) return null;
    return (state.sessions || []).find(s => s.key === key) || null;
  }

  function sessionLabel(s) {
    if (!s) return '';
    if (s.title) return s.title;
    if (s.sessionId) {
      const short = s.sessionId.length > 8 ? s.sessionId.slice(0, 8) : s.sessionId;
      return '未命名会话 · ' + short;
    }
    return s.key || '';
  }

  function relTime(ts) {
    if (!ts) return '';
    const diff = Date.now() - ts;
    if (diff < 5000) return '刚刚';
    if (diff < 60000) return Math.floor(diff / 1000) + ' 秒前';
    if (diff < 3600000) return Math.floor(diff / 60000) + ' 分钟前';
    if (diff < 86400000) return Math.floor(diff / 3600000) + ' 小时前';
    return new Date(ts).toLocaleDateString('zh-CN', { month: 'numeric', day: 'numeric' });
  }

  function exactTime(ts) {
    if (!ts) return '';
    try { return new Date(ts).toLocaleString('zh-CN', { hour12: false }); } catch (err) { return ''; }
  }

  function formatInput(raw) {
    if (raw == null || raw === '') return '';
    try {
      const value = typeof raw === 'string' ? JSON.parse(raw) : raw;
      return JSON.stringify(value, null, 2);
    } catch (err) {
      return String(raw);
    }
  }

  function msgStatusCls(status) {
    if (status === 'delivered') return 'done';
    if (status === 'failed') return 'error';
    if (status === 'working' || status === 'delivering') return 'working';
    return 'idle';
  }

  function setCount(id, text) {
    const node = $(id);
    if (!node) return;
    if (node.textContent !== text) {
      node.textContent = text;
      node.classList.remove('pop');
      void node.offsetWidth;
      node.classList.add('pop');
    }
  }

  function ensureEmpty(container, show, text) {
    const cur = container.querySelector(':scope > .empty-state');
    if (show) {
      if (!cur) {
        const node = el('div', { class: 'empty-state enter' },
          el('span', { class: 'empty-orb' }),
          el('span', { class: 'empty-text', text })
        );
        node.addEventListener('animationend', () => node.classList.remove('enter'), { once: true });
        container.append(node);
      } else {
        setText(cur.querySelector('.empty-text'), text);
      }
    } else if (cur) {
      cur.remove();
    }
  }

  function reconcile(container, items, keyOf, create, update) {
    const existing = new Map();
    for (const child of Array.from(container.children)) {
      const k = child.dataset && child.dataset.key;
      if (k) existing.set(k, child);
    }
    const seen = new Set();
    let added = 0;
    items.forEach((item, index) => {
      const k = String(keyOf(item));
      seen.add(k);
      let node = existing.get(k);
      if (node) {
        if (node.classList.contains('leaving')) {
          node.classList.remove('leaving');
          if (node._leaveTimer) { clearTimeout(node._leaveTimer); node._leaveTimer = null; }
        }
      } else {
        node = create(item);
        node.dataset.key = k;
        node.classList.add('enter');
        node.style.setProperty('--enter-delay', Math.min(added++, 6) * 45 + 'ms');
        node.addEventListener('animationend', (e) => {
          if (e.target === node) node.classList.remove('enter');
        });
      }
      update(node, item);
      const current = container.children[index];
      if (current !== node && !(document.activeElement && node.contains(document.activeElement))) {
        container.insertBefore(node, current || null);
      }
    });
    for (const [, node] of existing) {
      const k = node.dataset.key;
      if (seen.has(k)) continue;
      if (!node.classList.contains('leaving')) {
        node.classList.add('leaving');
        node._leaveTimer = setTimeout(() => { node.remove(); node._leaveTimer = null; }, 260);
      }
    }
  }

  function triggerTalk(agent) {
    if (!agent) return;
    for (const bot of document.querySelectorAll('.bot')) {
      if (bot.dataset.agent === agent) HudBot.talk(bot, 2000);
    }
  }

  function prefersReducedMotion() {
    return !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  }

  function collectAgentIds(snap) {
    const ids = new Set();
    for (const m of (snap.agentMessages || [])) {
      ids.add(m.id);
      for (const r of (m.replies || [])) ids.add(r.id);
    }
    return ids;
  }

  function flowTs(m) {
    let ts = m.sentAtMs || 0;
    for (const r of (m.replies || [])) {
      if ((r.sentAtMs || 0) > ts) ts = r.sentAtMs;
    }
    return ts;
  }

  function applyState(next) {
    const prev = state;
    const flights = [];
    if (prev) {
      const prevIds = collectAgentIds(prev);
      for (const m of (next.agentMessages || [])) {
        const replies = m.replies || [];
        const rootNew = !prevIds.has(m.id);
        if (rootNew) {
          flights.push({ fromAgent: m.fromAgent, toAgent: m.toAgent, flowId: m.id });
        }
        for (const r of replies) {
          if (!rootNew && !prevIds.has(r.id)) {
            flights.push({ fromAgent: r.fromAgent || m.toAgent, toAgent: m.fromAgent, flowId: m.id });
          }
        }
      }
      const prevMsg = new Set((prev.messages || []).map(m => m.id));
      for (const m of (next.messages || [])) {
        if (!prevMsg.has(m.id)) triggerTalk(m.agent);
      }
      const prevSess = new Map((prev.sessions || []).map(s => [s.key, s]));
      for (const s of (next.sessions || [])) {
        const old = prevSess.get(s.key);
        if (old && old.lastEventAt !== s.lastEventAt &&
            (s.lastEvent === 'UserPromptSubmit' || s.lastEvent === 'Stop' || s.lastEvent === 'PermissionRequest')) {
          triggerTalk(s.agent);
        }
      }
    }
    state = next;
    if (selectedKey && !sessionByKey(selectedKey)) selectedKey = '';
    render();
    if (flights.length) scheduleFlights(flights);
  }

  function scheduleFlights(flights) {
    if (prefersReducedMotion()) return;
    const seen = new Set();
    let idx = 0;
    for (const f of flights) {
      const flowEl = Array.from(document.querySelectorAll('.flow-card')).find(n => n.dataset.key === 'am:' + f.flowId) || null;
      if (flowEl) {
        flowEl.classList.remove('is-fresh');
        void flowEl.offsetWidth;
        flowEl.classList.add('is-fresh');
      }
      triggerTalk(f.fromAgent);
      triggerTalk(f.toAgent);
      const key = f.flowId + '|' + f.fromAgent + '|' + f.toAgent;
      if (seen.has(key)) continue;
      seen.add(key);
      const delay = idx++ * 220;
      setTimeout(() => launchFlight(f.fromAgent, f.toAgent, flowEl), delay);
    }
  }

  function visibleRect(node) {
    if (!node) return null;
    const r = node.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return null;
    return r;
  }

  function onScreenRect(node) {
    const r = visibleRect(node);
    if (!r) return null;
    if (r.bottom <= 0 || r.top >= window.innerHeight || r.right <= 0 || r.left >= window.innerWidth) return null;
    return r;
  }

  function findFlowBot(flowEl, dirClass, agent) {
    if (flowEl) {
      const node = flowEl.querySelector('.flow-node.' + dirClass + ' .bot');
      if (node && onScreenRect(node)) return node;
    }
    for (const bot of document.querySelectorAll('.bot')) {
      if (bot.dataset.agent === agent && onScreenRect(bot)) return bot;
    }
    return null;
  }

  function launchFlight(fromAgent, toAgent, flowEl) {
    const a = findFlowBot(flowEl, 'flow-from', fromAgent);
    const b = findFlowBot(flowEl, 'flow-to', toAgent);
    const ra = onScreenRect(a);
    const rb = onScreenRect(b);
    if (!ra || !rb) return;
    const x0 = ra.left + ra.width / 2;
    const y0 = ra.top + ra.height / 2;
    const x1 = rb.left + rb.width / 2;
    const y1 = rb.top + rb.height / 2;
    const meta = (window.HudBot && HudBot.META[fromAgent]) || {};
    const color = meta.color || '#4f8cff';
    const particle = el('span', { class: 'flight-particle' });
    particle.style.setProperty('--flight-color', color);
    document.body.append(particle);
    const midX = (x0 + x1) / 2;
    const midY = Math.min(y0, y1) - 26;
    const anim = particle.animate([
      { transform: 'translate(' + x0 + 'px,' + y0 + 'px) scale(.55)', opacity: 0 },
      { offset: .18, opacity: 1 },
      { offset: .58, transform: 'translate(' + midX + 'px,' + midY + 'px) scale(1.15)', opacity: 1 },
      { transform: 'translate(' + x1 + 'px,' + y1 + 'px) scale(.35)', opacity: 0 }
    ], { duration: 920, easing: 'cubic-bezier(.3,.7,.3,1)', fill: 'forwards' });
    const cleanup = () => {
      particle.remove();
      if (b) HudBot.talk(b, 1500);
    };
    if (anim && anim.finished && anim.finished.then) anim.finished.then(cleanup, cleanup);
    else setTimeout(cleanup, 960);
  }

  /* ---------- render ---------- */

  function buildFlowCounts(agentMessages) {
    const map = new Map();
    for (const m of agentMessages) {
      const seen = new Set();
      const add = (k) => {
        if (!k || seen.has(k)) return;
        seen.add(k);
        map.set(k, (map.get(k) || 0) + 1);
      };
      add(m.fromKey);
      add(m.toKey);
      for (const r of (m.replies || [])) add(r.fromKey);
    }
    return map;
  }

  function buildFlows(agentMessages, messages) {
    const items = [];
    for (const m of agentMessages) {
      items.push({ kind: 'agent', id: 'am:' + m.id, ts: flowTs(m), data: m });
    }
    for (const msg of messages) {
      if (msg.from !== 'user') continue;
      items.push({ kind: 'user', id: 'um:' + msg.id, ts: msg.deliveredAt || msg.createdAt || 0, data: msg });
    }
    items.sort((a, b) => b.ts - a.ts);
    return items;
  }

  function render() {
    if (!state) return;
    const approvals = state.approvals || [];
    const sessions = state.sessions || [];
    const agentMessages = state.agentMessages || [];
    const messages = state.messages || [];
    const clients = state.clients || [];
    const flows = buildFlows(agentMessages, messages);
    flowCountMap = buildFlowCounts(agentMessages);

    setCount('count-approvals', approvals.length + ' 项');
    setCount('count-sessions', sessions.length + ' 个');
    setCount('count-flows', flows.length + ' 条');
    setCount('count-agents', clients.filter(c => c.hooksInstalled).length + ' 个已接入');

    const badge = $('nav-approvals');
    if (approvals.length > 0) {
      setText(badge, String(approvals.length));
      badge.classList.add('show');
    } else {
      setText(badge, '');
      badge.classList.remove('show');
    }

    const approvalsList = $('approvals-list');
    ensureEmpty(approvalsList, approvals.length === 0, EMPTY_TEXT.approvals);
    reconcile(approvalsList, approvals, a => a.id, createApproval, updateApproval);

    const sessionsList = $('sessions-list');
    ensureEmpty(sessionsList, sessions.length === 0, EMPTY_TEXT.sessions);
    renderSessionGroups(sessionsList, sessions);

    renderDetail(sessions, agentMessages, messages);

    const flowList = $('flow-list');
    ensureEmpty(flowList, flows.length === 0, EMPTY_TEXT.flows);
    reconcile(flowList, flows, f => f.id, createFlowItem, updateFlowItem);

    const agentsList = $('agents-list');
    reconcile(agentsList, clients, c => c.agent, createClient, updateClient);

    updateACP();
    scheduleRoadmapRender();
  }

  /* ---------- approvals ---------- */

  function createApproval(a) {
    const card = el('article', { class: 'card approval-card' + (a.resolvable ? '' : ' external') });
    const botHost = el('span', { class: 'bot-slot' });
    botHost.append(HudBot.create(a.agent, 'waiting_approval'));
    const waitPill = el('span', { class: 'pill waiting_approval', text: '等待审批' });
    const title = el('strong', { class: 'title', text: a.toolName || '工具调用' });
    const agentPill = el('span', { class: 'pill agent-pill' });
    const time = el('span', { class: 'time' });
    const head = el('div', { class: 'card-head' },
      botHost, waitPill, title, agentPill, el('span', { class: 'spacer' }), time);
    const desc = el('div', { class: 'meta-line desc' });
    const sess = el('div', { class: 'meta mono session-line' });
    const code = el('pre', { class: 'code' });
    const notice = el('div', { class: 'notice external-note', text: '此请求需要在 MiniMax Code 自己的界面中审批，这里只同步显示状态。' });
    const actions = el('div', { class: 'actions' });
    const buttons = [];
    if (a.resolvable) {
      const options = (a.options && a.options.length)
        ? a.options
        : [{ id: 'allow_once', name: '允许一次', kind: 'allow_once' }, { id: 'deny', name: '拒绝', kind: 'reject_once' }];
      for (const opt of options) {
        const allow = String(opt.kind || opt.id || '').toLowerCase().startsWith('allow');
        const label = opt.name || opt.id;
        const btn = el('button', {
          class: 'btn ' + (allow ? 'primary' : 'danger'),
          text: label,
          on: { click: () => resolveApproval(a.id, opt.id) }
        });
        btn._label = label;
        buttons.push(btn);
        actions.append(btn);
      }
    }
    card.append(head, desc, sess, code, notice, actions);
    card._refs = { time, desc, sess, code, notice, agentPill, buttons };
    return card;
  }

  function updateApproval(card, a) {
    const r = card._refs;
    setText(r.agentPill, agentName(a.agent));
    setText(r.time, relTime(a.createdAt));
    const descText = (a.description && a.description !== a.toolName) ? a.description : '';
    setText(r.desc, descText);
    setHidden(r.desc, !descText);
    setText(r.sess, a.sessionId ? ('会话 ID ' + a.sessionId) : '');
    setHidden(r.sess, !a.sessionId);
    const inputText = formatInput(a.toolInput);
    setText(r.code, inputText);
    setHidden(r.code, !inputText);
    setHidden(r.notice, !!a.resolvable);
    const isBusy = busy.has('apr:' + a.id);
    for (const btn of r.buttons) {
      btn.disabled = isBusy;
      setText(btn, isBusy ? '处理中…' : btn._label);
    }
  }

  async function resolveApproval(id, decision) {
    const key = 'apr:' + id;
    if (busy.has(key)) return;
    busy.add(key);
    render();
    try {
      await api('/api/approvals/' + encodeURIComponent(id) + '/resolve', {
        method: 'POST',
        body: { decision }
      });
      toast('已提交决定');
      await refresh();
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete(key);
      render();
    }
  }

  /* ---------- sessions ---------- */

  function loadCollapsedGroups() {
    try {
      const raw = localStorage.getItem(COLLAPSE_KEY);
      const list = raw ? JSON.parse(raw) : [];
      return new Set(Array.isArray(list) ? list.filter(v => typeof v === 'string') : []);
    } catch (err) {
      return new Set();
    }
  }

  function saveCollapsedGroups() {
    try {
      localStorage.setItem(COLLAPSE_KEY, JSON.stringify(Array.from(collapsedGroups)));
    } catch (err) { /* ignore */ }
  }

  function groupSessions(sessions) {
    const groups = new Map();
    for (const s of sessions) {
      const agent = s.agent || 'unknown';
      if (!groups.has(agent)) groups.set(agent, []);
      groups.get(agent).push(s);
    }
    const order = new Map();
    ((state && state.clients) || []).forEach((c, i) => order.set(c.agent, i));
    return Array.from(groups, ([agent, items]) => ({ agent, items }))
      .sort((a, b) => {
        const ia = order.has(a.agent) ? order.get(a.agent) : Number.MAX_SAFE_INTEGER;
        const ib = order.has(b.agent) ? order.get(b.agent) : Number.MAX_SAFE_INTEGER;
        if (ia !== ib) return ia - ib;
        return agentName(a.agent).localeCompare(agentName(b.agent), 'zh-CN');
      });
  }

  function renderSessionGroups(container, sessions) {
    reconcile(container, groupSessions(sessions), g => 'group:' + g.agent, createSessionGroup, updateSessionGroup);
  }

  function applyGroupCollapsed(group) {
    const r = group._refs;
    const collapsed = collapsedGroups.has(group.dataset.agent);
    group.classList.toggle('is-collapsed', collapsed);
    setHidden(r.body, collapsed);
    r.head.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
  }

  function createSessionGroup(g) {
    const group = el('section', { class: 'session-group', dataset: { agent: g.agent } });
    const botHost = el('span', { class: 'group-bot' });
    const bot = HudBot.create(g.agent, 'idle');
    botHost.append(bot);
    const name = el('strong', { class: 'group-name' });
    const count = el('span', { class: 'pill group-count' });
    const summary = el('span', { class: 'group-summary' });
    const time = el('span', { class: 'group-time' });
    const chevron = el('span', { class: 'group-chevron', text: '›', 'aria-hidden': 'true' });
    const head = el('button', {
      class: 'session-group-head', type: 'button', 'aria-expanded': 'true'
    }, botHost, name, count, summary, el('span', { class: 'spacer' }), time, chevron);
    const list = el('div', { class: 'session-list' });
    const body = el('div', { class: 'session-group-body' }, list);
    const bodyId = 'session-group-' + String(g.agent).replace(/[^a-zA-Z0-9_-]/g, '_');
    body.id = bodyId;
    head.setAttribute('aria-controls', bodyId);
    group.append(head, body);
    group._refs = { bot, name, count, summary, time, head, body, list };
    group._summaryKey = '';
    head.addEventListener('click', () => {
      const agent = group.dataset.agent;
      if (collapsedGroups.has(agent)) collapsedGroups.delete(agent);
      else collapsedGroups.add(agent);
      saveCollapsedGroups();
      applyGroupCollapsed(group);
    });
    return group;
  }

  function updateSessionGroup(group, g) {
    const r = group._refs;
    group.dataset.agent = g.agent;
    setText(r.name, agentName(g.agent));
    setText(r.count, String(g.items.length));
    r.count.title = g.items.length + ' 个会话';
    let waiting = 0, working = 0, failed = 0, done = 0, latest = 0;
    for (const s of g.items) {
      if (s.status === 'waiting_approval') waiting++;
      else if (s.status === 'working') working++;
      else if (s.status === 'error') failed++;
      else if (s.status === 'done') done++;
      const ts = s.updatedAt || s.lastEventAt || 0;
      if (ts > latest) latest = ts;
    }
    const summaryKey = waiting + ':' + working + ':' + failed;
    if (summaryKey !== group._summaryKey) {
      group._summaryKey = summaryKey;
      r.summary.replaceChildren();
      if (waiting) r.summary.append(el('span', { class: 'pill waiting_approval', text: waiting + ' 待审批' }));
      if (working) r.summary.append(el('span', { class: 'pill working', text: working + ' 工作中' }));
      if (failed) r.summary.append(el('span', { class: 'pill error', text: failed + ' 出错' }));
    }
    setHidden(r.summary, summaryKey === '0:0:0');
    setText(r.time, relTime(latest));
    r.time.title = exactTime(latest);
    let botState = 'idle';
    if (waiting) botState = 'waiting_approval';
    else if (working) botState = 'working';
    else if (failed) botState = 'error';
    else if (done) botState = 'done';
    HudBot.setState(r.bot, botState);
    applyGroupCollapsed(group);
    reconcile(r.list, g.items, s => s.key, createSession, updateSession);
  }

  function createSession() {
    const row = el('article', { class: 'session-row' });
    const dotEl = el('span', { class: 'session-dot' });
    const title = el('span', { class: 'session-title' });
    const statusPill = el('span', { class: 'pill session-status-pill' });
    const acpPill = el('span', { class: 'pill violet', text: 'ACP' });
    const flowPill = el('span', { class: 'pill accent' });
    const badges = el('span', { class: 'session-badges' }, statusPill, acpPill, flowPill);
    const time = el('span', { class: 'session-time' });
    const selectBtn = el('button', { class: 'session-select', type: 'button' },
      dotEl, title, badges, time);
    const jumpBtn = el('button', { class: 'session-jump', type: 'button', text: '↗' });
    row.append(selectBtn, jumpBtn);
    selectBtn.addEventListener('click', () => {
      if (row.dataset.key) selectSession(row.dataset.key);
    });
    jumpBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      if (row.dataset.key) openSession(row.dataset.key);
    });
    row._refs = { dotEl, title, statusPill, acpPill, flowPill, badges, time, selectBtn, jumpBtn };
    return row;
  }

  function updateSession(row, s) {
    const r = row._refs;
    row.dataset.agent = s.agent || '';
    row.dataset.status = s.status || 'idle';
    const selected = selectedKey === s.key;
    row.classList.toggle('is-selected', selected);
    const titleText = sessionLabel(s);
    setText(r.title, titleText);
    r.title.title = titleText;
    r.selectBtn.setAttribute('aria-pressed', selected ? 'true' : 'false');
    r.selectBtn.setAttribute('aria-label', titleText + '，点击查看会话详情');

    const st = STATUS[s.status] || { label: s.status || '未知', cls: 'idle' };
    r.dotEl.title = '状态：' + st.label;
    const showStatusPill = s.status === 'working' || s.status === 'waiting_approval' || s.status === 'error';
    setHidden(r.statusPill, !showStatusPill);
    if (showStatusPill) {
      setText(r.statusPill, st.label);
      r.statusPill.className = 'pill session-status-pill ' + st.cls;
    }
    setHidden(r.acpPill, !s.acpManaged);

    const flowCount = flowCountMap.get(s.key) || 0;
    setHidden(r.flowPill, flowCount === 0);
    if (flowCount > 0) {
      setText(r.flowPill, '⇄ ' + flowCount);
      r.flowPill.title = '与其它会话有 ' + flowCount + ' 条流转';
    }
    setText(r.time, relTime(s.lastEventAt || s.updatedAt));
    r.time.title = exactTime(s.lastEventAt || s.updatedAt);

    const hint = OPEN_HINT[s.agent];
    setHidden(r.jumpBtn, !hint);
    if (hint) {
      r.jumpBtn.title = hint.title;
      r.jumpBtn.setAttribute('aria-label', hint.title + '：' + titleText);
    }
  }

  function selectSession(key) {
    if (!key) return;
    const s = sessionByKey(key);
    if (!s) { toast('该会话已不在列表中', true); return; }
    selectedKey = key;
    ensureDetail();
    detailRelatedKey = '';
    detail.input.dataset.sessionKey = key;
    detail.input.value = drafts.get(key) || '';
    render();
    if (window.matchMedia && window.matchMedia('(max-width: 980px)').matches) {
      const ws = $('workspace');
      if (ws) ws.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  }

  function clearSelection() {
    selectedKey = '';
    detailRelatedKey = '';
    render();
    if (window.matchMedia && window.matchMedia('(max-width: 980px)').matches) {
      const ws = $('workspace');
      if (ws) ws.scrollIntoView({ behavior: 'smooth', block: 'start' });
    }
  }

  async function openSession(key) {
    const busyKey = 'open:' + key;
    if (busy.has(busyKey)) return;
    busy.add(busyKey);
    try {
      const res = await api('/api/sessions/open', { method: 'POST', body: { key } });
      if (!res.ok) {
        toast(res.reason || '无法打开会话', true);
        return;
      }
      const sess = sessionByKey(key);
      const name = agentName(sess ? sess.agent : res.agent);
      toast(res.action === 'foreground' ? ('已前置 ' + name) : ('已请求打开 ' + name + ' 会话'));
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete(busyKey);
    }
  }

  async function sendMessage(key) {
    const text = (drafts.get(key) || '').trim();
    if (!text) { toast('消息不能为空', true); return; }
    const busyKey = 'msg:' + key;
    if (busy.has(busyKey)) return;
    busy.add(busyKey);
    render();
    try {
      await api('/api/messages', { method: 'POST', body: { sessionKey: key, text } });
      drafts.delete(key);
      if (key === selectedKey && detail && detail.input.dataset.sessionKey === key) {
        detail.input.value = '';
      }
      const sess = sessionByKey(key);
      if (sess) triggerTalk(sess.agent);
      toast('消息已加入发送队列');
      await refresh();
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete(busyKey);
      render();
    }
  }

  /* ---------- session detail ---------- */

  function ensureDetail() {
    if (detail) return detail;
    const body = $('detail-body');
    const botHost = el('span', { class: 'detail-bot' });
    const title = el('h3', { class: 'detail-title' });
    const agentEl = el('span', { class: 'detail-agent' });
    const statusPill = el('span', { class: 'pill detail-status' });
    const acpPill = el('span', { class: 'pill violet', text: 'ACP 托管' });
    const closeBtn = el('button', { class: 'detail-close', type: 'button', 'aria-label': '收起详情' },
      el('span', { class: 'close-wide', text: '收起' }),
      el('span', { class: 'close-narrow', text: '← 列表' }));
    closeBtn.addEventListener('click', clearSelection);
    const head = el('div', { class: 'detail-head' },
      botHost,
      el('div', { class: 'detail-titles' }, title, el('div', { class: 'detail-sub' }, agentEl, statusPill, acpPill)),
      closeBtn);

    const openBtn = el('button', { class: 'btn primary detail-open', type: 'button' });
    openBtn.addEventListener('click', () => { if (selectedKey) openSession(selectedKey); });
    const actions = el('div', { class: 'detail-actions' }, openBtn);

    const cwdEl = el('span', { class: 'detail-cwd' });
    const cwdCopy = el('button', { class: 'copy-btn', type: 'button', text: '复制', title: '复制文件夹路径' });
    cwdCopy.addEventListener('click', () => copyText(cwdEl.textContent, '已复制文件夹路径'));
    const cwdDd = el('dd', {}, cwdEl, cwdCopy);
    const modelEl = el('span', { class: 'detail-model' });
    const sidEl = el('span', { class: 'detail-sid' });
    const sidCopy = el('button', { class: 'copy-btn', type: 'button', text: '复制', title: '复制会话 ID' });
    sidCopy.addEventListener('click', () => copyText(sidEl.textContent, '已复制会话 ID'));
    const sidDd = el('dd', {}, sidEl, sidCopy,
      el('small', { class: 'sid-note', text: '仅用于标识该会话，不是可跳转的链接' }));
    const activityEl = el('span', { class: 'detail-activity' });
    const metaList = el('dl', { class: 'detail-meta' },
      el('div', { class: 'meta-row' }, el('dt', { text: '所属文件夹' }), cwdDd),
      el('div', { class: 'meta-row' }, el('dt', { text: '模型' }), el('dd', {}, modelEl)),
      el('div', { class: 'meta-row' }, el('dt', { text: '会话 ID' }), sidDd),
      el('div', { class: 'meta-row' }, el('dt', { text: '最近活动' }), el('dd', {}, activityEl))
    );

    const toolEl = el('div', { class: 'detail-tool hidden' });

    const lastText = el('div', { class: 'detail-last-text' });
    const lastBox = el('div', { class: 'detail-last hidden' },
      el('span', { class: 'detail-label', text: '最近一条消息' }), lastText);

    const input = el('input', {
      type: 'text', placeholder: '给这个会话回复…', class: 'detail-reply-input',
      autocomplete: 'off', 'aria-label': '回复会话'
    });
    input.addEventListener('input', (e) => {
      if (selectedKey) drafts.set(selectedKey, e.target.value);
    });
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        if (selectedKey) sendMessage(selectedKey);
      }
    });
    const sendBtn = el('button', { class: 'btn primary detail-send', type: 'button', text: '发送' });
    sendBtn.addEventListener('click', () => { if (selectedKey) sendMessage(selectedKey); });
    const replyBox = el('div', { class: 'detail-reply' },
      el('span', { class: 'detail-label', text: '回复这个会话' }),
      el('div', { class: 'reply' }, input, sendBtn),
      el('div', { class: 'detail-reply-hint', text: '回复会进入队列投递给该会话；按 Enter 发送。' }));

    const flowsBox = el('div', { class: 'detail-flows' });
    const allFlowsBtn = el('button', { class: 'link-btn', type: 'button', text: '查看全部 ↓' });
    allFlowsBtn.addEventListener('click', () => {
      const target = $('messages');
      if (target) target.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
    const relatedBox = el('div', { class: 'detail-related' },
      el('div', { class: 'detail-related-head' },
        el('span', { class: 'detail-label', text: '相关流转' }), allFlowsBtn),
      flowsBox);

    body.append(head, actions, metaList, toolEl, lastBox, replyBox, relatedBox);
    detail = {
      body, botHost, title, agentEl, statusPill, acpPill, openBtn, actions,
      cwdEl, cwdCopy, modelEl, sidEl, sidCopy, activityEl,
      toolEl, lastBox, lastText, input, sendBtn, flowsBox,
      bot: null, agent: ''
    };
    return detail;
  }

  function renderDetail(sessions, agentMessages, messages) {
    const d = ensureDetail();
    const s = selectedKey ? sessions.find(x => x.key === selectedKey) : null;
    const workspace = $('workspace');
    const emptyBox = $('detail-empty');
    if (!s) {
      if (selectedKey) selectedKey = '';
      workspace.classList.remove('has-selection');
      setHidden(d.body, true);
      setHidden(emptyBox, false);
      detailRelatedKey = '';
      return;
    }
    workspace.classList.add('has-selection');
    setHidden(emptyBox, true);
    setHidden(d.body, false);

    if (d.agent !== s.agent) {
      d.agent = s.agent;
      d.bot = HudBot.create(s.agent, s.status || 'idle');
      d.botHost.replaceChildren(d.bot);
    }
    HudBot.setState(d.bot, s.status || 'idle');

    const st = STATUS[s.status] || { label: s.status || '未知', cls: 'idle' };
    const titleText = sessionLabel(s);
    setText(d.title, titleText);
    d.title.title = titleText;
    setText(d.agentEl, agentName(s.agent));
    setText(d.statusPill, st.label);
    d.statusPill.className = 'pill detail-status ' + st.cls;
    setHidden(d.acpPill, !s.acpManaged);

    const hint = OPEN_HINT[s.agent];
    setHidden(d.actions, !hint);
    setHidden(d.openBtn, !hint);
    if (hint) {
      setText(d.openBtn, hint.label);
      d.openBtn.title = hint.title;
      d.openBtn.disabled = busy.has('open:' + s.key);
    }

    setText(d.cwdEl, s.cwd || '未上报');
    d.cwdEl.title = s.cwd || '';
    setHidden(d.cwdCopy, !s.cwd);
    setText(d.modelEl, s.model || '未上报');
    setText(d.sidEl, s.sessionId || '未上报');
    d.sidEl.title = s.sessionId || '';
    setHidden(d.sidCopy, !s.sessionId);
    const ts = s.lastEventAt || s.updatedAt || 0;
    setText(d.activityEl, relTime(ts) || '—');
    d.activityEl.title = exactTime(ts);

    const toolText = s.currentTool ? ('正在执行：' + s.currentTool) : '';
    setText(d.toolEl, toolText);
    setHidden(d.toolEl, !toolText);

    const lastMsg = (s.lastMessage || '').trim();
    setHidden(d.lastBox, !lastMsg);
    setText(d.lastText, lastMsg);

    if (d.input.dataset.sessionKey !== s.key) {
      d.input.dataset.sessionKey = s.key;
      d.input.value = drafts.get(s.key) || '';
      d.input.setAttribute('aria-label', '回复 ' + titleText);
    } else if (document.activeElement !== d.input && d.input.value !== (drafts.get(s.key) || '')) {
      d.input.value = drafts.get(s.key) || '';
    }
    const sending = busy.has('msg:' + s.key);
    d.sendBtn.disabled = sending;
    setText(d.sendBtn, sending ? '发送中…' : '发送');

    const related = relatedEntries(s.key, agentMessages, messages);
    const sig = related.map(r => r.sig).join('|');
    if (sig !== detailRelatedKey) {
      detailRelatedKey = sig;
      renderRelated(d.flowsBox, related);
    }
  }

  function relatedEntries(currentKey, agentMessages, messages) {
    const entries = [];
    const current = sessionByKey(currentKey);
    for (const m of agentMessages) {
      const outgoing = m.fromKey === currentKey;
      const incoming = m.toKey === currentKey;
      const replies = m.replies || [];
      const replyInvolved = replies.some(r => r.fromKey === currentKey);
      if (!outgoing && !incoming && !replyInvolved) continue;
      const lastReply = replies[replies.length - 1] || null;
      let dir = '来自';
      let agent = m.fromAgent;
      let name = agentName(m.fromAgent);
      let title = m.fromTitle || m.fromSessionId || m.fromKey;
      let jumpKey = m.fromKey;
      if (outgoing && !incoming) {
        dir = '发给';
        agent = m.toAgent;
        name = agentName(m.toAgent);
        title = m.toTitle || m.toSessionId || m.toKey;
        jumpKey = m.toKey;
      }
      const pills = [];
      const fst = FLOW_STATE[m.state];
      if (fst) pills.push({ label: fst.label, cls: fst.cls });
      if (m.asked && !m.replied) pills.push({ label: '待回复', cls: 'waiting_approval' });
      else if (m.replied) pills.push({ label: '已回复', cls: 'accent' });
      let quote = '';
      if (lastReply) {
        quote = (lastReply.fromKey === currentKey ? '已回复：' : '对方回复：') + (lastReply.text || '');
      }
      entries.push({
        sig: [m.id, m.state, m.replied ? 1 : 0, replies.length,
          lastReply ? lastReply.id + ':' + lastReply.sentAtMs : '', m.text || ''].join(':'),
        ts: flowTs(m),
        jumpKey,
        dir,
        agent,
        label: title ? (name + ' · ' + title) : name,
        pills,
        quote,
        text: m.text || ''
      });
    }
    for (const msg of messages) {
      if (msg.from !== 'user' || msg.sessionKey !== currentKey) continue;
      const ts = msg.deliveredAt || msg.createdAt || 0;
      entries.push({
        sig: ['u', msg.id, msg.status, msg.text || ''].join(':'),
        ts,
        jumpKey: '',
        dir: '我发给',
        agent: '',
        label: (current ? agentName(current.agent) : agentName(msg.agent)) +
          (current ? (' · ' + sessionLabel(current)) : ''),
        pills: [{ label: MSG_STATUS[msg.status] || msg.status || '已发送', cls: msgStatusCls(msg.status) }],
        quote: '',
        text: msg.text || ''
      });
    }
    entries.sort((a, b) => b.ts - a.ts);
    return entries.slice(0, 8);
  }

  function renderRelated(container, entries) {
    container.replaceChildren();
    if (!entries.length) {
      container.append(el('div', {
        class: 'detail-related-empty',
        text: '暂无与其他会话的往来。Agent 通过 Orbit MCP 互发消息，或你在这里回复后，会显示在这里。'
      }));
      return;
    }
    for (const entry of entries) {
      const row = entry.jumpKey
        ? el('button', { class: 'rel-row', type: 'button', title: '查看相关会话：' + entry.label })
        : el('div', { class: 'rel-row' });
      if (entry.jumpKey) {
        row.addEventListener('click', () => selectSession(entry.jumpKey));
      }
      const head = el('div', { class: 'rel-head' });
      if (entry.agent) {
        const botHost = el('span', { class: 'rel-bot' });
        botHost.append(HudBot.create(entry.agent, 'idle'));
        head.append(botHost);
      }
      head.append(el('span', { class: 'rel-dir', text: entry.dir }),
        el('span', { class: 'rel-name', text: entry.label }));
      for (const p of entry.pills) head.append(el('span', { class: 'pill ' + p.cls, text: p.label }));
      head.append(el('span', { class: 'time', text: relTime(entry.ts) }));
      row.append(head);
      if (entry.quote) row.append(el('div', { class: 'rel-quote', text: entry.quote }));
      row.append(el('div', { class: 'rel-text', text: entry.text }));
      container.append(row);
    }
  }

  async function copyText(text, okMsg) {
    if (!text || text === '未上报') return;
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(text);
        toast(okMsg);
        return;
      }
    } catch (err) { /* fall through */ }
    try {
      const ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.append(ta);
      ta.select();
      const ok = document.execCommand('copy');
      ta.remove();
      if (ok) { toast(okMsg); return; }
    } catch (err) { /* ignore */ }
    toast('复制失败，请手动选择文本', true);
  }

  /* ---------- message flow ---------- */

  function createFlowItem(item) {
    if (item.kind === 'user') return createUserFlowItem(item);
    const card = el('article', { class: 'flow-card', dataset: { kind: 'agent' } });
    const fromBotHost = el('span', { class: 'flow-node-bot' });
    const fromName = el('strong', { class: 'flow-node-name' });
    const fromTitle = el('small', { class: 'flow-node-title' });
    const fromNode = el('button', { class: 'flow-node flow-from', type: 'button' },
      fromBotHost, el('span', { class: 'flow-node-text' }, fromName, fromTitle));
    const toBotHost = el('span', { class: 'flow-node-bot' });
    const toName = el('strong', { class: 'flow-node-name' });
    const toTitle = el('small', { class: 'flow-node-title' });
    const toNode = el('button', { class: 'flow-node flow-to', type: 'button' },
      toBotHost, el('span', { class: 'flow-node-text' }, toName, toTitle));
    const link = el('div', { class: 'flow-link', 'aria-hidden': 'true' }, el('span', { class: 'flow-pulse' }));
    const statePill = el('span', { class: 'pill flow-state' });
    const askPill = el('span', { class: 'pill flow-ask' });
    const pills = el('div', { class: 'flow-pills' }, statePill, askPill);
    const time = el('span', { class: 'time flow-time' });
    const meta = el('div', { class: 'flow-meta' }, pills, time);
    const track = el('div', { class: 'flow-track' }, fromNode, link, toNode, meta);
    const text = el('div', { class: 'flow-text' });
    const replies = el('div', { class: 'flow-replies hidden' });
    card.append(track, text, replies);
    card._refs = {
      fromBotHost, fromName, fromTitle, fromNode,
      toBotHost, toName, toTitle, toNode,
      statePill, askPill, time, text, replies,
      fromAgent: '', toAgent: '', repliesSig: '', fromBot: null, toBot: null
    };
    card._item = item;
    fromNode.addEventListener('click', () => {
      if (card._item && card._item.data.fromKey) selectSession(card._item.data.fromKey);
    });
    toNode.addEventListener('click', () => {
      if (card._item && card._item.data.toKey) selectSession(card._item.data.toKey);
    });
    updateAgentFlowItem(card, item);
    return card;
  }

  function updateAgentFlowItem(card, item) {
    const m = item.data;
    const r = card._refs;
    card._item = item;
    card.dataset.state = m.state || '';
    card.dataset.kind = 'agent';

    if (r.fromAgent !== m.fromAgent) {
      r.fromAgent = m.fromAgent;
      r.fromBot = HudBot.create(m.fromAgent || 'generic', 'idle');
      r.fromBotHost.replaceChildren(r.fromBot);
    }
    if (r.toAgent !== m.toAgent) {
      r.toAgent = m.toAgent;
      r.toBot = HudBot.create(m.toAgent || 'generic', 'idle');
      r.toBotHost.replaceChildren(r.toBot);
    }
    setText(r.fromName, agentName(m.fromAgent));
    const fromTitle = m.fromTitle || m.fromSessionId || m.fromKey || '';
    setText(r.fromTitle, fromTitle);
    r.fromNode.title = '查看发送方会话：' + fromTitle;
    setText(r.toName, agentName(m.toAgent));
    const toTitle = m.toTitle || m.toSessionId || m.toKey || '';
    setText(r.toTitle, toTitle);
    r.toNode.title = '查看接收方会话：' + toTitle;

    const st = FLOW_STATE[m.state] || { label: m.state || '', cls: 'idle' };
    setText(r.statePill, st.label);
    r.statePill.className = 'pill flow-state ' + st.cls;
    setHidden(r.statePill, !st.label);
    r.statePill.title = (m.state === 'failed' && m.reason) ? m.reason : '';

    if (m.asked && !m.replied) {
      setText(r.askPill, '待回复');
      r.askPill.className = 'pill flow-ask waiting_approval';
      setHidden(r.askPill, false);
    } else if (m.replied) {
      setText(r.askPill, '已回复');
      r.askPill.className = 'pill flow-ask accent';
      setHidden(r.askPill, false);
    } else {
      setHidden(r.askPill, true);
    }

    const ts = flowTs(m);
    setText(r.time, relTime(ts));
    r.time.title = exactTime(ts);
    setText(r.text, m.text || '');

    const replies = m.replies || [];
    const sig = replies.map(x => [
      x.id, x.fromKey, x.fromAgent, x.fromTitle, x.text, x.sentAtMs,
      x.read ? 1 : 0, x.autoDelivered ? 1 : 0, x.autoPending ? 1 : 0
    ].join('\u0001')).join('\u0002');
    if (sig !== r.repliesSig) {
      r.repliesSig = sig;
      r.replies.replaceChildren();
      for (const rep of replies) r.replies.append(buildReplyNode(rep, m));
      setHidden(r.replies, replies.length === 0);
    }
  }

  function buildReplyNode(rep, parent) {
    const box = el('div', { class: 'flow-reply' });
    const botHost = el('span', { class: 'reply-bot' });
    botHost.append(HudBot.create(rep.fromAgent || parent.toAgent || 'generic', 'done'));
    const who = el('strong', { class: 'reply-who', text: agentName(rep.fromAgent) + ' 回复' });
    let stateLabel = '已回复';
    let stateCls = 'done';
    if (rep.autoPending && !rep.autoDelivered && !rep.read) {
      stateLabel = '投递中';
      stateCls = 'working';
    } else if (rep.read || rep.autoDelivered) {
      stateLabel = rep.read ? '已读' : '已送达';
      stateCls = 'done';
    }
    const pill = el('span', { class: 'pill ' + stateCls, text: stateLabel });
    if (rep.fromTitle || rep.fromSessionId) {
      pill.title = rep.fromTitle || rep.fromSessionId;
    }
    const time = el('span', { class: 'time reply-time', text: relTime(rep.sentAtMs) });
    time.title = exactTime(rep.sentAtMs);
    const headProps = { class: 'flow-reply-head' };
    if (rep.fromKey) {
      headProps.type = 'button';
      headProps.title = '查看回复方会话：' + (rep.fromTitle || rep.fromSessionId || rep.fromKey);
    }
    const head = el(rep.fromKey ? 'button' : 'div', headProps, botHost, who, pill, time);
    if (rep.fromKey) {
      head.addEventListener('click', () => selectSession(rep.fromKey));
    }
    box.append(head);
    box.append(el('div', {
      class: 'reply-quote',
      text: '引用 ' + agentName(parent.fromAgent) + '：' + (parent.text || ''),
      title: parent.text || ''
    }));
    box.append(el('div', { class: 'reply-text', text: rep.text || '' }));
    return box;
  }

  function createUserFlowItem(item) {
    const card = el('article', { class: 'flow-card flow-user', dataset: { kind: 'user' } });
    const fromNode = el('div', { class: 'flow-node flow-from is-static' },
      el('span', { class: 'flow-node-bot' }, el('span', { class: 'user-avatar', text: '我' })),
      el('span', { class: 'flow-node-text' },
        el('strong', { class: 'flow-node-name', text: '我的回复' }),
        el('small', { class: 'flow-node-title', text: 'Orbit 面板' })));
    const toBotHost = el('span', { class: 'flow-node-bot' });
    const toName = el('strong', { class: 'flow-node-name' });
    const toTitle = el('small', { class: 'flow-node-title' });
    const toNode = el('button', { class: 'flow-node flow-to', type: 'button' },
      toBotHost, el('span', { class: 'flow-node-text' }, toName, toTitle));
    const link = el('div', { class: 'flow-link', 'aria-hidden': 'true' }, el('span', { class: 'flow-pulse' }));
    const statePill = el('span', { class: 'pill' });
    const pills = el('div', { class: 'flow-pills' }, statePill);
    const time = el('span', { class: 'time flow-time' });
    const meta = el('div', { class: 'flow-meta' }, pills, time);
    const track = el('div', { class: 'flow-track' }, fromNode, link, toNode, meta);
    const text = el('div', { class: 'flow-text' });
    card.append(track, text);
    card._refs = { toBotHost, toName, toTitle, toNode, statePill, time, text, toAgent: '', toBot: null };
    card._item = item;
    toNode.addEventListener('click', () => {
      if (card._item && card._item.data.sessionKey) selectSession(card._item.data.sessionKey);
    });
    updateUserFlowItem(card, item);
    return card;
  }

  function updateUserFlowItem(card, item) {
    const msg = item.data;
    const r = card._refs;
    card._item = item;
    card.dataset.state = msg.status || '';
    card.dataset.kind = 'user';
    const sess = sessionByKey(msg.sessionKey);
    const agent = (sess && sess.agent) || msg.agent || 'generic';
    if (r.toAgent !== agent) {
      r.toAgent = agent;
      r.toBot = HudBot.create(agent, 'idle');
      r.toBotHost.replaceChildren(r.toBot);
    }
    setText(r.toName, agentName(agent));
    const title = (sess && sessionLabel(sess)) || msg.sessionId || msg.sessionKey || '';
    setText(r.toTitle, title);
    r.toNode.title = '查看会话：' + title;
    setText(r.statePill, MSG_STATUS[msg.status] || msg.status || '');
    r.statePill.className = 'pill ' + msgStatusCls(msg.status);
    r.statePill.title = msg.error || '';
    const ts = msg.deliveredAt || msg.createdAt || 0;
    setText(r.time, relTime(ts));
    r.time.title = exactTime(ts);
    setText(r.text, msg.text || '');
  }

  function updateFlowItem(card, item) {
    if (item.kind === 'user') updateUserFlowItem(card, item);
    else updateAgentFlowItem(card, item);
  }

  /* ---------- agent clients ---------- */

  function createClient(c) {
    const card = el('article', { class: 'card client-card' });
    const botHost = el('span', { class: 'bot-slot' });
    const bot = HudBot.create(c.agent, c.hooksInstalled ? 'done' : 'idle');
    botHost.append(bot);
    const title = el('strong', { class: 'title' });
    const statePill = el('span', { class: 'pill' });
    const missingPill = el('span', { class: 'pill', text: '未检测到客户端' });
    const head = el('div', { class: 'card-head' },
      botHost, title, statePill, missingPill, el('span', { class: 'spacer' }));
    const path = el('div', { class: 'meta mono config-path' });
    const chips = el('div', { class: 'chips' });
    const note = el('div', { class: 'meta-line note' });
    const installBtn = el('button', { class: 'btn primary', on: { click: () => clientAction(c, 'install') } });
    const uninstallBtn = el('button', { class: 'btn danger', text: '卸载', on: { click: () => clientAction(c, 'uninstall') } });
    const unsupported = el('button', { class: 'btn', text: '后续版本支持', disabled: true });
    const actions = el('div', { class: 'actions' }, installBtn, uninstallBtn, unsupported);
    card.append(head, path, chips, note, actions);
    card._refs = { bot, title, statePill, missingPill, path, chips, note, installBtn, uninstallBtn, unsupported };
    card._chipsKey = '';
    return card;
  }

  function updateClient(card, c) {
    const r = card._refs;
    setText(r.title, c.displayName || c.agent);
    setText(r.statePill, c.hooksInstalled ? '已接入' : '未接入');
    r.statePill.className = 'pill ' + (c.hooksInstalled ? 'done' : 'idle');
    setHidden(r.missingPill, !!c.installed);
    HudBot.setState(r.bot, c.hooksInstalled ? 'done' : 'idle');
    setText(r.path, c.configPath || '');
    setHidden(r.path, !c.configPath);
    const evKey = (c.events || []).join(',');
    if (evKey !== card._chipsKey) {
      card._chipsKey = evKey;
      r.chips.replaceChildren();
      for (const ev of (c.events || [])) r.chips.append(el('span', { class: 'chip', text: ev }));
    }
    setHidden(r.chips, !(c.events && c.events.length));
    setText(r.note, c.note || '');
    setHidden(r.note, !c.note);
    const installKey = 'client:' + c.agent + ':install';
    const uninstallKey = 'client:' + c.agent + ':uninstall';
    const blocked = busy.has(installKey) || busy.has(uninstallKey);
    setHidden(r.installBtn, !c.supportsHook);
    setHidden(r.uninstallBtn, !c.supportsHook || !c.hooksInstalled);
    setHidden(r.unsupported, !!c.supportsHook);
    r.installBtn.className = 'btn ' + (c.hooksInstalled ? '' : 'primary');
    r.installBtn.disabled = blocked;
    setText(r.installBtn, busy.has(installKey) ? '处理中…' : (c.hooksInstalled ? '重新安装' : '安装 hooks'));
    r.uninstallBtn.disabled = blocked;
    setText(r.uninstallBtn, busy.has(uninstallKey) ? '处理中…' : '卸载');
  }

  async function clientAction(c, action) {
    const key = 'client:' + c.agent + ':' + action;
    if (busy.has(key)) return;
    busy.add(key);
    render();
    try {
      await api('/api/clients/' + encodeURIComponent(c.agent) + '/' + action, { method: 'POST', body: {} });
      const name = c.displayName || c.agent;
      toast(action === 'install' ? ('已接入 ' + name) : ('已从 ' + name + ' 移除 hooks'));
      await refresh();
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete(key);
      render();
    }
  }

  /* ---------- ACP card ---------- */

  function updateACP() {
    if (!state) return;
    const a = state.acp || {};
    if (acpBot) HudBot.setState(acpBot, a.running ? 'working' : (a.available ? 'done' : 'idle'));
    const cmdPill = $('acp-cmd-pill');
    setText(cmdPill, a.available ? '命令可用' : '未找到命令');
    cmdPill.className = 'pill ' + (a.available ? 'done' : 'error');
    const runPill = $('acp-run-pill');
    setText(runPill, a.running ? '运行中' : '未运行');
    runPill.className = 'pill ' + (a.running ? 'working' : '');
    const sessionsPill = $('acp-sessions-pill');
    setHidden(sessionsPill, !a.sessions);
    setText(sessionsPill, a.sessions ? (a.sessions + ' 个会话') : '');

    const cmd = $('acp-command');
    setText(cmd, a.command ? ('命令：' + a.command) : '');
    setHidden(cmd, !a.command);

    const errBox = $('acp-error');
    setText(errBox, a.error || '');
    setHidden(errBox, !a.error);
    const hintBox = $('acp-hint');
    setText(hintBox, a.hint || '');
    setHidden(hintBox, !a.hint);

    const busyNow = busy.has('acp:start') || busy.has('acp:stop');
    const startBtn = $('acp-start');
    startBtn.disabled = busyNow;
    setText(startBtn, busy.has('acp:start') ? '启动中…' : '启动托管会话');
    const stopBtn = $('acp-stop');
    stopBtn.disabled = !a.running || busyNow;
    setText(stopBtn, busy.has('acp:stop') ? '停止中…' : '停止托管进程');
  }

  async function startACP() {
    if (busy.has('acp:start')) return;
    busy.add('acp:start');
    render();
    try {
      await api('/api/acp/start', { method: 'POST', body: { cwd: acpForm.cwd, command: acpForm.command } });
      toast('已启动托管会话');
      await refresh();
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete('acp:start');
      render();
    }
  }

  async function stopACP() {
    if (busy.has('acp:stop')) return;
    busy.add('acp:stop');
    render();
    try {
      await api('/api/acp/stop', { method: 'POST', body: {} });
      toast('已停止托管进程');
      await refresh();
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete('acp:stop');
      render();
    }
  }

  /* ---------- roadmap ---------- */

  const RM_AXIS_H = 30;
  const RM_ROW_H = 54;
  const RM_RANGES = { '30m': 30 * 60 * 1000, '2h': 2 * 60 * 60 * 1000, '24h': 24 * 60 * 60 * 1000 };
  const RM_RANGE_LABEL = { '30m': '最近 30 分钟', '2h': '最近 2 小时', '24h': '最近 24 小时', 'all': '全部记录' };
  const RM_KIND = {
    prompt: { label: '收到提示', color: 'cyan' },
    tool: { label: '工具调用', color: 'cyan' },
    tool_done: { label: '工具完成', color: 'dim' },
    approval: { label: '等待审批', color: 'amber' },
    approval_resolved: { label: '审批结果', color: 'green' },
    stop: { label: '本轮完成', color: 'green' },
    subagent_start: { label: '子任务开始', color: 'violet' },
    subagent_stop: { label: '子任务结束', color: 'violet' },
    session_start: { label: '会话开始', color: 'dim' },
    session_end: { label: '会话结束', color: 'dim' },
    compact: { label: '压缩上下文', color: 'violet' }
  };

  function pad2(n) { return n < 10 ? '0' + n : String(n); }

  function rmClock(ts, withSeconds) {
    if (!ts) return '';
    const d = new Date(ts);
    const hm = pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    return withSeconds ? hm + ':' + pad2(d.getSeconds()) : hm;
  }

  function rmTickLabel(ts, spanMs) {
    const d = new Date(ts);
    const hm = pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    if (spanMs > 20 * 3600 * 1000) return (d.getMonth() + 1) + '/' + d.getDate() + ' ' + hm;
    if (spanMs <= 5 * 60 * 1000) return hm + ':' + pad2(d.getSeconds());
    return hm;
  }

  function rmResolvedLabel(status) {
    if (status === 'allowed') return '已允许';
    if (status === 'denied') return '已拒绝';
    if (status === 'expired') return '已过期';
    if (status === 'cancelled') return '已取消';
    return status || '已处理';
  }

  function rmResolvedClass(status) {
    if (status === 'allowed') return 'is-allow';
    if (status === 'denied') return 'is-deny';
    return 'is-cancel';
  }

  function rmComputeSpans(events, session, now) {
    const spans = [];
    let workStart = null;
    let wait = null;
    let lastEv = null;
    const closeWait = (end, status) => {
      if (!wait) return;
      spans.push({ type: 'wait', start: wait.start, end: Math.max(end, wait.start), status, label: wait.label });
      wait = null;
    };
    const closeWork = (end) => {
      if (workStart == null) return;
      spans.push({ type: 'work', start: workStart, end: Math.max(end, workStart) });
      workStart = null;
    };
    for (const ev of events) {
      const at = ev.at || 0;
      lastEv = ev;
      switch (ev.kind) {
        case 'prompt':
          closeWait(at, 'cancelled');
          if (workStart == null) workStart = at;
          break;
        case 'tool':
        case 'tool_done':
        case 'subagent_start':
        case 'subagent_stop':
        case 'compact':
          if (workStart == null) workStart = at;
          break;
        case 'approval':
          if (workStart == null) workStart = at;
          closeWait(at, 'cancelled');
          wait = { start: at, label: ev.label || '' };
          break;
        case 'approval_resolved':
          if (workStart == null) workStart = at;
          closeWait(at, ev.status || 'allowed');
          break;
        case 'stop':
        case 'session_end':
          closeWait(at, 'cancelled');
          closeWork(at);
          break;
        default:
          break;
      }
    }
    const active = session.status === 'working' || session.status === 'waiting_approval';
    const anchor = (lastEv && lastEv.at) || session.lastEventAt || session.updatedAt || now;
    if (active) {
      if (workStart == null) workStart = anchor;
      if (session.status === 'waiting_approval' && !wait) wait = { start: anchor, label: '' };
    } else {
      closeWait(anchor, 'cancelled');
      closeWork(anchor);
    }
    if (wait) spans.push({ type: 'wait', start: wait.start, end: Math.max(now, wait.start), status: 'pending', label: wait.label, live: true });
    if (workStart != null) spans.push({ type: 'work', start: workStart, end: Math.max(now, workStart), live: active });
    return spans;
  }

  function rmBuildDataset(snap, now) {
    const lanes = new Map();
    for (const s of (snap.sessions || [])) {
      lanes.set(s.key, { key: s.key, session: s, events: [], arcs: [], spans: [], lastAt: s.lastEventAt || s.updatedAt || 0 });
    }
    for (const ev of (snap.timeline || [])) {
      if (!ev || !ev.sessionKey || !ev.at) continue;
      const lane = lanes.get(ev.sessionKey);
      if (!lane) continue;
      lane.events.push(ev);
      if (ev.at > lane.lastAt) lane.lastAt = ev.at;
    }
    for (const lane of lanes.values()) {
      lane.events.sort((a, b) => a.at - b.at);
      lane.spans = rmComputeSpans(lane.events, lane.session, now);
    }
    const arcs = [];
    for (const m of (snap.agentMessages || [])) {
      if (m.sentAtMs && m.fromKey && m.toKey && m.fromKey !== m.toKey &&
          lanes.has(m.fromKey) && lanes.has(m.toKey)) {
        arcs.push({
          id: m.id, fromKey: m.fromKey, toKey: m.toKey, at: m.sentAtMs, state: m.state || '',
          reply: false, text: m.text || '', asked: !!m.asked, replied: !!m.replied
        });
      }
      for (const r of (m.replies || [])) {
        const other = r.fromKey === m.fromKey ? m.toKey : m.fromKey;
        if (!r.sentAtMs || !r.fromKey || !other || r.fromKey === other) continue;
        if (!lanes.has(r.fromKey) || !lanes.has(other)) continue;
        const state = (r.read || r.autoDelivered) ? 'delivered' : (r.autoPending ? 'delivering' : 'replied');
        arcs.push({ id: r.id, fromKey: r.fromKey, toKey: other, at: r.sentAtMs, state, reply: true, text: r.text || '' });
      }
    }
    for (const arc of arcs) {
      const from = lanes.get(arc.fromKey);
      const to = lanes.get(arc.toKey);
      if (from) { from.arcs.push(arc); if (arc.at > from.lastAt) from.lastAt = arc.at; }
      if (to) { to.arcs.push(arc); if (arc.at > to.lastAt) to.lastAt = arc.at; }
    }
    return { lanes, arcs };
  }

  function rmHasActivity(dataset, start, end) {
    for (const lane of dataset.lanes.values()) {
      const status = lane.session.status;
      if (status === 'working' || status === 'waiting_approval') return true;
      for (const ev of lane.events) if (ev.at >= start && ev.at <= end) return true;
      for (const sp of lane.spans) if (sp.end >= start && sp.start <= end) return true;
    }
    for (const arc of dataset.arcs) if (arc.at >= start && arc.at <= end) return true;
    return false;
  }

  function rmResolveRange(dataset, now) {
    if (roadmapRange !== 'auto') return roadmapRange;
    for (const id of ['30m', '2h', '24h']) {
      if (rmHasActivity(dataset, now - RM_RANGES[id], now)) return id;
    }
    return 'all';
  }

  function rmWindow(dataset, now, activeRange) {
    if (activeRange !== 'all') {
      return { start: now - RM_RANGES[activeRange], end: now };
    }
    let earliest = now;
    for (const lane of dataset.lanes.values()) {
      for (const ev of lane.events) if (ev.at && ev.at < earliest) earliest = ev.at;
      for (const sp of lane.spans) if (sp.start < earliest) earliest = sp.start;
    }
    for (const arc of dataset.arcs) if (arc.at && arc.at < earliest) earliest = arc.at;
    const start = Math.min(earliest, now - 60000);
    const pad = Math.max((now - start) * 0.03, 2000);
    return { start: start - pad, end: now };
  }

  function rmClipSpan(sp, start, end) {
    if (sp.end < start || sp.start > end) return null;
    const a = Math.max(sp.start, start);
    const b = Math.min(sp.end, end);
    if (b < a) return null;
    return {
      type: sp.type, start: a, end: b, status: sp.status, label: sp.label,
      live: !!sp.live && sp.end >= end - 1
    };
  }

  function rmLatest(lane) {
    let t = lane.lastAt || 0;
    for (const ev of lane.events) if (ev.at > t) t = ev.at;
    for (const arc of lane.arcs) if (arc.at > t) t = arc.at;
    for (const sp of lane.spans) if (sp.end > t) t = sp.end;
    return t;
  }

  function rmVisibleLanes(dataset, winStart, winEnd) {
    const lanes = [];
    for (const lane of dataset.lanes.values()) {
      const eventsIn = lane.events.filter(ev => ev.at >= winStart && ev.at <= winEnd);
      const spansIn = [];
      for (const sp of lane.spans) {
        const clipped = rmClipSpan(sp, winStart, winEnd);
        if (clipped) spansIn.push(clipped);
      }
      const arcsIn = lane.arcs.filter(arc => arc.at >= winStart && arc.at <= winEnd);
      const active = lane.session.status === 'working' || lane.session.status === 'waiting_approval';
      if (!eventsIn.length && !spansIn.length && !arcsIn.length && !active) continue;
      lanes.push({
        key: lane.key, session: lane.session, events: lane.events, spans: lane.spans, arcs: lane.arcs,
        eventsIn, spansIn, arcsIn, active
      });
    }
    lanes.sort((a, b) => {
      if (a.active !== b.active) return a.active ? -1 : 1;
      const at = rmLatest(a);
      const bt = rmLatest(b);
      if (at !== bt) return bt - at;
      return String(sessionLabel(a.session)).localeCompare(String(sessionLabel(b.session)), 'zh-CN');
    });
    return lanes;
  }

  function rmEventTitle(ev) {
    const meta = RM_KIND[ev.kind] || { label: ev.kind || '事件' };
    let label = meta.label;
    if (ev.kind === 'approval_resolved') label = '审批 · ' + rmResolvedLabel(ev.status);
    const parts = [rmClock(ev.at, true), label];
    if (ev.label) parts.push(ev.label);
    if (ev.detail) parts.push(ev.detail);
    return parts.join(' · ');
  }

  function rmBuildSVG(opts) {
    const lanes = opts.lanes;
    const dataset = opts.dataset;
    const winStart = opts.winStart;
    const winEnd = opts.winEnd;
    const now = opts.now;
    const width = opts.width;
    const height = RM_AXIS_H + lanes.length * RM_ROW_H;
    const left = 12;
    const right = width - 12;
    const plotW = Math.max(10, right - left);
    const spanMs = Math.max(1, winEnd - winStart);
    const xOf = (ts) => left + Math.max(0, Math.min(1, (ts - winStart) / spanMs)) * plotW;
    const fmt = (n) => String(Math.round(n * 10) / 10);
    const laneIndex = new Map();
    lanes.forEach((lane, i) => laneIndex.set(lane.key, i));
    const rowY = (i) => RM_AXIS_H + i * RM_ROW_H;
    const rowCy = (i) => rowY(i) + RM_ROW_H / 2;
    const parts = [];
    parts.push('<defs>' +
      '<marker id="rm-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5.5" markerHeight="5.5" orient="auto-start-reverse"><path d="M0 0 L8 4 L0 8 z" fill="var(--violet)"/></marker>' +
      '<marker id="rm-arrow-cyan" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5.5" markerHeight="5.5" orient="auto-start-reverse"><path d="M0 0 L8 4 L0 8 z" fill="var(--cyan)"/></marker>' +
      '<marker id="rm-arrow-red" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5.5" markerHeight="5.5" orient="auto-start-reverse"><path d="M0 0 L8 4 L0 8 z" fill="var(--red)"/></marker>' +
      '<marker id="rm-arrow-green" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5.5" markerHeight="5.5" orient="auto-start-reverse"><path d="M0 0 L8 4 L0 8 z" fill="var(--green)"/></marker>' +
      '</defs>');

    lanes.forEach((lane, i) => {
      const y = rowY(i);
      parts.push(`<rect class="rm-row-bg${i % 2 ? ' is-alt' : ''}" x="0" y="${y}" width="${width}" height="${RM_ROW_H}"/>`);
      parts.push(`<line class="rm-row-line" x1="0" y1="${y + RM_ROW_H}" x2="${width}" y2="${y + RM_ROW_H}"/>`);
    });

    const intervals = width < 560 ? 3 : (width < 780 ? 4 : 5);
    for (let i = 0; i <= intervals; i++) {
      const frac = i / intervals;
      const x = left + frac * plotW;
      const ts = winStart + frac * spanMs;
      parts.push(`<line class="rm-grid" x1="${fmt(x)}" y1="${RM_AXIS_H}" x2="${fmt(x)}" y2="${height}"/>`);
      const anchor = i === 0 ? 'start' : (i === intervals ? 'end' : 'middle');
      parts.push(`<text class="rm-axis-label" x="${fmt(x)}" y="16" text-anchor="${anchor}">${esc(rmTickLabel(ts, spanMs))}</text>`);
    }

    const visibleArcs = dataset.arcs.filter((arc) => arc.at >= winStart && arc.at <= winEnd &&
      laneIndex.has(arc.fromKey) && laneIndex.has(arc.toKey));
    for (const arc of visibleArcs) {
      const from = laneIndex.get(arc.fromKey);
      const to = laneIndex.get(arc.toKey);
      const x0 = xOf(arc.at);
      const y0 = rowCy(from);
      const y1 = rowCy(to);
      const c = Math.min(26, Math.max(10, Math.abs(y1 - y0) * 0.55));
      const dir = x0 > (left + right) / 2 ? -1 : 1;
      const cx = Math.max(left, Math.min(right, x0 + dir * c));
      const d = `M ${fmt(x0)} ${fmt(y0)} C ${fmt(cx)} ${fmt(y0)}, ${fmt(cx)} ${fmt(y1)}, ${fmt(x0)} ${fmt(y1)}`;
      let cls = 'rm-arc-group';
      let marker = 'url(#rm-arrow)';
      if (arc.state === 'failed') { cls += ' is-failed'; marker = 'url(#rm-arrow-red)'; }
      else if (arc.state === 'queued' || arc.state === 'delivering') { cls += ' is-queued'; marker = 'url(#rm-arrow-cyan)'; }
      else if (arc.reply) { cls += ' is-reply'; marker = 'url(#rm-arrow-green)'; }
      if (roadmapSelected && roadmapSelected.type === 'msg' && roadmapSelected.id === arc.id) cls += ' is-selected';
      const fromSess = lanes[from].session;
      const toSess = lanes[to].session;
      const stateText = FLOW_STATE[arc.state] ? FLOW_STATE[arc.state].label : (arc.reply ? '已回复' : '消息');
      const tip = `${rmClock(arc.at, true)} · ${sessionLabel(fromSess)} → ${sessionLabel(toSess)} · ${arc.reply ? '回复' : '消息'} · ${stateText}${arc.text ? ' · ' + arc.text : ''}`;
      parts.push(`<g class="${cls}" data-msg="${esc(arc.id)}" tabindex="0" role="button" aria-label="${esc(tip)}">` +
        `<title>${esc(tip)}</title>` +
        `<path class="rm-arc" d="${d}" marker-end="${marker}"/>` +
        `<path class="rm-arc-hit" d="${d}"/></g>`);
    }

    lanes.forEach((lane, i) => {
      const cy = rowCy(i);
      const pushBar = (sp, cls) => {
        const x1 = xOf(sp.start);
        const x2 = xOf(sp.end);
        const w = Math.max(3, x2 - x1);
        const live = sp.live ? ' is-live' : '';
        const tip = cls === 'rm-bar-wait'
          ? ('等待审批 · ' + rmResolvedLabel(sp.status) + (sp.label ? ' · ' + sp.label : ''))
          : (sp.live ? '工作中' : '工作时段');
        parts.push(`<rect class="rm-bar ${cls}${live}" x="${fmt(x1)}" y="${fmt(cy - 8)}" width="${fmt(w)}" height="16" rx="8"><title>${esc(tip)}</title></rect>`);
      };
      lane.spansIn.filter(sp => sp.type === 'work').forEach(sp => pushBar(sp, 'rm-bar-work'));
      lane.spansIn.filter(sp => sp.type === 'wait').forEach(sp => pushBar(sp, 'rm-bar-wait'));

      for (const ev of lane.eventsIn) {
        if (ev.kind === 'tool_done') continue;
        const x = xOf(ev.at);
        let shape = '';
        if (ev.kind === 'prompt') {
          shape = `<circle class="rm-pt-shape rm-pt-prompt" cx="${fmt(x)}" cy="${fmt(cy)}" r="3.6"/>`;
        } else if (ev.kind === 'tool') {
          shape = `<rect class="rm-pt-shape rm-pt-tool" x="${fmt(x - 3.2)}" y="${fmt(cy - 3.2)}" width="6.4" height="6.4" rx="1" transform="rotate(45 ${fmt(x)} ${fmt(cy)})"/>`;
        } else if (ev.kind === 'approval') {
          shape = `<rect class="rm-pt-shape rm-pt-approval" x="${fmt(x - 4.6)}" y="${fmt(cy - 4.6)}" width="9.2" height="9.2" rx="1.5" transform="rotate(45 ${fmt(x)} ${fmt(cy)})"/>`;
        } else if (ev.kind === 'approval_resolved') {
          shape = `<circle class="rm-pt-shape rm-pt-resolved ${rmResolvedClass(ev.status)}" cx="${fmt(x)}" cy="${fmt(cy)}" r="3.2"/>`;
        } else if (ev.kind === 'stop') {
          shape = `<circle class="rm-pt-shape rm-pt-stop" cx="${fmt(x)}" cy="${fmt(cy)}" r="4"/>`;
        } else if (ev.kind === 'subagent_start' || ev.kind === 'subagent_stop') {
          shape = `<circle class="rm-pt-shape rm-pt-subagent" cx="${fmt(x)}" cy="${fmt(cy)}" r="3"/>`;
        } else {
          shape = `<circle class="rm-pt-shape rm-pt-muted" cx="${fmt(x)}" cy="${fmt(cy)}" r="2.4"/>`;
        }
        const sel = roadmapSelected && roadmapSelected.type === 'event' && roadmapSelected.id === ev.id ? ' is-selected' : '';
        const tip = rmEventTitle(ev);
        parts.push(`<g class="rm-point rm-pt-${esc(ev.kind)}${sel}" data-ev="${esc(ev.id)}" tabindex="0" role="button" aria-label="${esc(tip)}"><title>${esc(tip)}</title>${shape}</g>`);
      }
    });

    const nowX = xOf(now);
    parts.push(`<line class="rm-now" x1="${fmt(nowX)}" y1="${RM_AXIS_H}" x2="${fmt(nowX)}" y2="${height}"/>`);
    parts.push(`<text class="rm-now-label" x="${fmt(Math.max(left + 3, nowX - 4))}" y="${height - 6}" text-anchor="end">现在</text>`);
    return `<svg class="roadmap-svg" viewBox="0 0 ${width} ${height}" width="${width}" height="${height}" role="img" aria-label="会话路线图">${parts.join('')}</svg>`;
  }

  function rmLaneLabelHTML(lanes) {
    let html = '<div class="roadmap-axis-spacer" aria-hidden="true"></div>';
    for (const lane of lanes) {
      const s = lane.session;
      const st = STATUS[s.status] || { label: s.status || '未知', cls: 'idle' };
      const titleText = sessionLabel(s);
      const latest = rmLatest(lane);
      html += `<button class="roadmap-lane-btn" type="button" data-lane="${esc(s.key)}" data-status="${esc(s.status || 'idle')}" title="查看会话：${esc(titleText)}">` +
        '<span class="roadmap-lane-dot" aria-hidden="true"></span>' +
        '<span class="roadmap-lane-main">' +
          `<span class="roadmap-lane-title">${esc(titleText)}</span>` +
          '<span class="roadmap-lane-meta">' +
            `<span class="roadmap-lane-agent">${esc(agentName(s.agent))}</span>` +
            (lane.active ? `<span class="pill ${esc(st.cls)}">${esc(st.label)}</span>` : '') +
            `<span class="roadmap-lane-time">${esc(relTime(latest))}</span>` +
          '</span>' +
        '</span>' +
        '<span class="roadmap-lane-chevron" aria-hidden="true">›</span></button>';
    }
    return html;
  }

  function rmDetailHTML(dataset, lanes) {
    const hint = '<span class="rm-detail-hint">点击时间轴上的节点或消息连线查看详情 · 点击左侧泳道跳到会话</span>';
    const sel = roadmapSelected;
    if (!sel) return hint;
    if (sel.type === 'event') {
      for (const lane of lanes) {
        const ev = lane.events.find(x => x.id === sel.id);
        if (!ev) continue;
        const meta = RM_KIND[ev.kind] || { label: ev.kind || '事件', color: 'dim' };
        const kindLabel = ev.kind === 'approval_resolved' ? ('审批 · ' + rmResolvedLabel(ev.status)) : meta.label;
        const pillCls = ev.kind === 'approval' ? 'waiting_approval'
          : (ev.kind === 'stop' || ev.kind === 'approval_resolved' ? 'done'
            : (ev.kind === 'tool' || ev.kind === 'prompt' ? 'accent' : ''));
        return `<span class="rm-detail-dot rm-dot-${meta.color}"></span>` +
          `<strong>${esc(sessionLabel(lane.session))}</strong>` +
          `<span class="pill ${pillCls}">${esc(kindLabel)}</span>` +
          (ev.label ? `<span class="rm-detail-label">${esc(ev.label)}</span>` : '') +
          `<span class="rm-detail-time">${esc(exactTime(ev.at))}</span>` +
          (ev.detail ? `<span class="rm-detail-text">${esc(ev.detail)}</span>` : '') +
          `<button class="link-btn rm-detail-open" type="button" data-open="${esc(lane.key)}">在会话中查看</button>`;
      }
    } else if (sel.type === 'msg') {
      const arc = dataset.arcs.find(a => a.id === sel.id);
      if (arc && dataset.lanes.has(arc.fromKey) && dataset.lanes.has(arc.toKey)) {
        const from = dataset.lanes.get(arc.fromKey);
        const to = dataset.lanes.get(arc.toKey);
        const stateText = FLOW_STATE[arc.state] ? FLOW_STATE[arc.state].label : (arc.reply ? '已回复' : '消息');
        return `<span class="rm-detail-dot rm-dot-violet"></span>` +
          `<strong>${esc(sessionLabel(from.session))}</strong><span class="rm-detail-arrow" aria-hidden="true">→</span><strong>${esc(sessionLabel(to.session))}</strong>` +
          `<span class="pill ${arc.reply ? 'done' : 'accent'}">${esc((arc.reply ? '回复' : '消息') + ' · ' + stateText)}</span>` +
          `<span class="rm-detail-time">${esc(exactTime(arc.at))}</span>` +
          (arc.text ? `<span class="rm-detail-text">${esc(arc.text)}</span>` : '') +
          `<button class="link-btn rm-detail-open" type="button" data-open="${esc(arc.fromKey)}">查看发送方</button>`;
      }
    }
    return hint;
  }

  function renderRoadmap() {
    roadmapRenderQueued = false;
    const view = $('view-roadmap');
    const body = $('roadmap-body');
    const detailBox = $('roadmap-detail');
    const noteEl = $('roadmap-range-note');
    if (!view || !body || !detailBox || !state || !view.classList.contains('is-active')) return;

    const now = Date.now();
    const dataset = rmBuildDataset(state, now);
    const activeRange = rmResolveRange(dataset, now);
    const win = rmWindow(dataset, now, activeRange);
    const lanes = rmVisibleLanes(dataset, win.start, win.end);

    document.querySelectorAll('.roadmap-range').forEach((btn) => {
      const active = btn.dataset.range === roadmapRange;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
    });
    setText(noteEl, (roadmapRange === 'auto' ? '自动 · ' : '') + (RM_RANGE_LABEL[activeRange] || RM_RANGE_LABEL['all']));
    setCount('count-roadmap', lanes.length + ' 条泳道');

    if (!lanes.length) {
      const anyHistory = dataset.arcs.length > 0 || Array.from(dataset.lanes.values()).some(l => l.events.length > 0);
      const text = anyHistory
        ? '当前时间范围内没有活动，试试切换到「全部」。'
        : '还没有路线图记录。Agent 触发 hooks 事件、审批或消息后，这里会按会话画出时间轴。';
      body.classList.add('is-empty');
      body.innerHTML = `<div class="empty-state roadmap-empty"><span class="empty-orb" aria-hidden="true"></span><span class="empty-text">${esc(text)}</span></div>`;
      detailBox.classList.add('hidden');
      return;
    }

    if (roadmapSelected) {
      if (roadmapSelected.type === 'event') {
        const exists = lanes.some(l => l.eventsIn.some(ev => ev.id === roadmapSelected.id));
        if (!exists) roadmapSelected = null;
      } else if (roadmapSelected.type === 'msg') {
        const exists = dataset.arcs.some(a => a.id === roadmapSelected.id && a.at >= win.start && a.at <= win.end);
        if (!exists) roadmapSelected = null;
      }
    }

    body.classList.remove('is-empty');
    body.innerHTML = `<div class="roadmap-labels">${rmLaneLabelHTML(lanes)}</div><div class="roadmap-chart" id="roadmap-chart"></div>`;
    const chart = $('roadmap-chart');
    const width = Math.max(320, Math.floor(chart.clientWidth || 720));
    chart.innerHTML = rmBuildSVG({ lanes, dataset, winStart: win.start, winEnd: win.end, now, width });
    detailBox.classList.remove('hidden');
    detailBox.innerHTML = rmDetailHTML(dataset, lanes);
  }

  function scheduleRoadmapRender() {
    if (roadmapRenderQueued) return;
    roadmapRenderQueued = true;
    requestAnimationFrame(renderRoadmap);
  }

  function setRoadmapRange(range) {
    if (range !== 'auto' && range !== 'all' && !RM_RANGES[range]) return;
    roadmapRange = range;
    roadmapSelected = null;
    scheduleRoadmapRender();
  }

  /* ---------- view switching ---------- */

  function layoutGlider() {
    const nav = $('view-nav');
    const glider = $('nav-glider');
    if (!nav || !glider) return;
    const active = nav.querySelector('.nav-tab.is-active');
    if (!active) return;
    glider.style.width = active.offsetWidth + 'px';
    glider.style.transform = 'translateX(' + active.offsetLeft + 'px)';
  }

  function setView(name, persist) {
    if (name !== 'setup' && name !== 'roadmap') name = 'workbench';
    document.querySelectorAll('.nav-tab').forEach(tab => {
      tab.classList.toggle('is-active', tab.dataset.view === name);
    });
    document.querySelectorAll('.view').forEach(v => {
      v.classList.toggle('is-active', v.id === 'view-' + name);
    });
    if (persist) window.scrollTo(0, 0);
    layoutGlider();
    if (persist) {
      try { sessionStorage.setItem('orbit.view', name); } catch (err) { /* ignore */ }
    }
    if (name === 'roadmap') scheduleRoadmapRender();
  }

  /* ---------- init ---------- */

  function init() {
    const params = new URLSearchParams(location.search);
    token = params.get('token') || '';
    if (token) {
      try { history.replaceState(null, '', location.pathname + location.hash); } catch (err) { /* ignore */ }
    }

    initTheme();
    ensureDetail();

    gateBot = HudBot.create('claude', 'working');
    $('gate-bot').append(gateBot);
    setInterval(() => {
      if (!$('gate').classList.contains('hidden')) HudBot.talk(gateBot, 1500);
    }, 5200);

    acpBot = HudBot.create('minimax-code', 'idle');
    $('acp-bot').append(acpBot);

    $('token-btn').addEventListener('click', submitToken);
    $('token-input').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') { e.preventDefault(); submitToken(); }
    });

    $('view-nav').addEventListener('click', (e) => {
      const tab = e.target.closest('.nav-tab');
      if (!tab) return;
      setView(tab.dataset.view, true);
    });

    const roadmapCard = $('roadmap-card');
    if (roadmapCard) {
      const pickRoadmapTarget = (target) => {
        if (!target || !target.closest) return false;
        const rangeBtn = target.closest('.roadmap-range');
        if (rangeBtn) { setRoadmapRange(rangeBtn.dataset.range); return true; }
        const openBtn = target.closest('[data-open]');
        if (openBtn) {
          selectSession(openBtn.dataset.open);
          setView('workbench', true);
          return true;
        }
        const laneBtn = target.closest('.roadmap-lane-btn');
        if (laneBtn) {
          selectSession(laneBtn.dataset.lane);
          setView('workbench', true);
          return true;
        }
        const hit = target.closest('[data-ev], [data-msg]');
        if (hit) {
          if (hit.dataset.ev) roadmapSelected = { type: 'event', id: hit.dataset.ev };
          else roadmapSelected = { type: 'msg', id: hit.dataset.msg };
          scheduleRoadmapRender();
          return true;
        }
        return false;
      };
      roadmapCard.addEventListener('click', (e) => {
        pickRoadmapTarget(e.target);
      });
      roadmapCard.addEventListener('keydown', (e) => {
        if (e.key !== 'Enter' && e.key !== ' ') return;
        const target = e.target && e.target.closest ? e.target.closest('[data-ev], [data-msg]') : null;
        if (!target) return;
        e.preventDefault();
        pickRoadmapTarget(target);
      });
    }

    $('acp-cwd').addEventListener('input', (e) => { acpForm.cwd = e.target.value; });
    $('acp-command-input').addEventListener('input', (e) => { acpForm.command = e.target.value; });
    $('acp-start').addEventListener('click', startACP);
    $('acp-stop').addEventListener('click', stopACP);

    let initialView = 'workbench';
    try {
      const saved = sessionStorage.getItem('orbit.view');
      if (location.hash === '#setup' || saved === 'setup') initialView = 'setup';
      else if (location.hash === '#roadmap' || saved === 'roadmap') initialView = 'roadmap';
    } catch (err) { /* ignore */ }
    setView(initialView, false);

    window.addEventListener('resize', layoutGlider);
    let roadmapResizeTimer = null;
    window.addEventListener('resize', () => {
      if (roadmapResizeTimer) clearTimeout(roadmapResizeTimer);
      roadmapResizeTimer = setTimeout(() => {
        roadmapResizeTimer = null;
        if ($('view-roadmap').classList.contains('is-active')) scheduleRoadmapRender();
      }, 120);
    });
    setInterval(() => {
      if ($('view-roadmap').classList.contains('is-active')) scheduleRoadmapRender();
    }, 30000);
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(layoutGlider).catch(() => {});
    }
    setTimeout(layoutGlider, 60);

    connect();
  }

  init();
})();
