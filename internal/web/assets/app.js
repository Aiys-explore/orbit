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
  const TASK_STATUS = {
    queued: { label: '排队中', cls: 'idle', bot: 'idle' },
    running: { label: '运行中', cls: 'working', bot: 'working' },
    succeeded: { label: '已完成', cls: 'done', bot: 'done' },
    failed: { label: '失败', cls: 'error', bot: 'error' },
    timeout: { label: '超时', cls: 'error', bot: 'error' }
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
    tasks: '暂无 run_task 任务。Agent 通过 Orbit MCP 调用 run_task 后，任务状态、输出和 sessionId 会显示在这里。',
    sessions: '还没有会话。接入 Agent 后发起对话，或在「接入与设置」中启动 MiniMax Code 的 ACP 托管会话。',
    flows: '暂无流转记录。Agent 之间通过 Orbit MCP 互发消息，或你在会话详情里回复后，会出现在这里。'
  };

  let token = '';
  let state = null;
  let source = null;
  let agentTasks = [];
  let tasksTimer = null;
  let acpLoaded = false;
  let acpForm = { cwd: '', command: '' };
  let acpOpen = false;
  let acpBot = null;
  let gateBot = null;
  let selectedKey = '';
  let detail = null;
  let detailRelatedKey = '';
  let flowCountMap = new Map();
  let roadmapFilter = 'all';
  let roadmapSessionKey = '';
  let roadmapScrollKey = '';
  let roadmapRenderQueued = false;
  const roadmapOpenDetails = new Set();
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

  async function refreshTasks() {
    if (!token) return;
    try {
      const data = await api('/api/agent-tasks');
      agentTasks = Array.isArray(data.tasks) ? data.tasks : [];
      renderTasks();
    } catch (err) { /* connection state is shown by the SSE badge */ }
  }

  function startTasksPolling() {
    if (tasksTimer) return;
    refreshTasks();
    tasksTimer = setInterval(() => {
      if (!token || document.visibilityState === 'hidden') return;
      refreshTasks();
    }, 2000);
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
    startTasksPolling();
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
    if (node.textContent !== text) node.textContent = text;
  }

  function ensureEmpty(container, show, text) {
    const cur = container.querySelector(':scope > .empty-state');
    if (show) {
      if (!cur) {
        const node = el('div', { class: 'empty-state' },
          el('span', { class: 'empty-orb' }),
          el('span', { class: 'empty-text', text })
        );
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
    items.forEach((item, index) => {
      const k = String(keyOf(item));
      seen.add(k);
      let node = existing.get(k);
      if (!node) {
        node = create(item);
        node.dataset.key = k;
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
      node.remove();
    }
  }

  function triggerTalk(agent) {
    if (!agent) return;
    for (const bot of document.querySelectorAll('.bot')) {
      if (bot.dataset.agent === agent) HudBot.talk(bot, 2000);
    }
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

  function prefersReducedMotion() {
    return !!(window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches);
  }

  // Cross-agent talk effect: highlight the flow card, let both mascots talk,
  // and fly a comic message dot from the sender bot to the receiver bot.
  // The global CSS guard disables animations/transitions, so the hop uses
  // the Web Animations API (element.animate) and runs only for this cue.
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
        if (flowEl._freshTimer) clearTimeout(flowEl._freshTimer);
        flowEl._freshTimer = setTimeout(() => {
          flowEl.classList.remove('is-fresh');
          flowEl._freshTimer = null;
        }, 2400);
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
    const color = meta.color || '#1b86c9';
    const particle = el('span', { class: 'flight-particle' });
    particle.style.setProperty('--flight-color', color);
    particle.style.setProperty('--flight-ink', meta.deep || '#14233a');
    document.body.append(particle);
    const midX = (x0 + x1) / 2;
    const midY = Math.min(y0, y1) - 26;
    let anim = null;
    if (particle.animate) {
      anim = particle.animate([
        { transform: 'translate(' + x0 + 'px,' + y0 + 'px) scale(.45)', opacity: 0 },
        { offset: .16, opacity: 1 },
        { offset: .58, transform: 'translate(' + midX + 'px,' + midY + 'px) scale(1.2)', opacity: 1 },
        { transform: 'translate(' + x1 + 'px,' + y1 + 'px) scale(.4)', opacity: 0 }
      ], { duration: 920, easing: 'cubic-bezier(.3,.7,.3,1)', fill: 'forwards' });
    }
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

    renderTasks();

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

  /* ---------- run_task tasks ---------- */

  function taskStatusMeta(status) {
    return TASK_STATUS[status] || { label: status || '未知', cls: 'idle', bot: 'idle' };
  }

  function createTaskCard(t) {
    const botHost = el('span', { class: 'bot-slot task-bot' });
    const statePill = el('span', { class: 'pill' });
    const title = el('strong', { class: 'title' });
    const idEl = el('span', { class: 'task-id mono' });
    const time = el('span', { class: 'time' });
    const head = el('div', { class: 'card-head' },
      botHost, statePill, title, idEl, el('span', { class: 'spacer' }), time);
    const cwdEl = el('div', { class: 'meta-line mono task-context' });
    const metaEl = el('div', { class: 'meta-line task-meta' });
    const sidEl = el('span', { class: 'mono task-sid' });
    const sidCopy = el('button', { class: 'copy-btn', type: 'button', text: '复制', title: '复制 sessionId' });
    sidCopy.addEventListener('click', () => copyText(sidEl.textContent, '已复制 sessionId'));
    const sidRow = el('div', { class: 'task-line' },
      el('span', { class: 'task-label', text: 'sessionId' }), sidEl, sidCopy);
    const errBox = el('div', { class: 'notice error task-error' });
    const outEl = el('pre', { class: 'code task-output' });
    const outEmpty = el('div', { class: 'task-output-empty' });
    const outBox = el('div', { class: 'task-output-box' },
      el('span', { class: 'task-label', text: '输出' }), outEl, outEmpty);
    const card = el('article', { class: 'card task-card' },
      head, cwdEl, metaEl, sidRow, errBox, outBox);
    card._refs = {
      botHost, bot: null, statePill, title, idEl, time,
      cwdEl, metaEl, sidEl, sidCopy, errBox, outEl, outEmpty
    };
    return card;
  }

  function updateTaskCard(card, t) {
    const r = card._refs;
    const st = taskStatusMeta(t.state);
    card.dataset.state = t.state || '';
    if (!r.bot) {
      r.bot = HudBot.create(t.agent || 'generic', st.bot);
      r.botHost.append(r.bot);
    } else {
      HudBot.setState(r.bot, st.bot);
    }
    r.statePill.className = 'pill ' + st.cls;
    setText(r.statePill, st.label);
    setText(r.title, agentName(t.agent) + ' 任务');
    setText(r.idEl, t.id || '');
    r.idEl.title = t.id || '';
    setText(r.time, relTime(t.createdAtMs || 0));
    r.time.title = exactTime(t.createdAtMs || 0);

    const cwd = t.cwd || '';
    setText(r.cwdEl, cwd ? ('工作目录 ' + cwd) : '');
    setHidden(r.cwdEl, !cwd);

    const bits = [];
    if (t.mode) bits.push('模式 ' + t.mode);
    if (t.model) bits.push('模型 ' + t.model);
    if (t.durationMs > 0) bits.push('耗时 ' + rmDuration(t.durationMs));
    if (typeof t.exitCode === 'number') bits.push('退出码 ' + t.exitCode);
    const meta = bits.join(' · ');
    setText(r.metaEl, meta);
    setHidden(r.metaEl, !meta);

    const sid = t.sessionId || '';
    setText(r.sidEl, sid || '尚未生成');
    r.sidEl.classList.toggle('is-empty', !sid);
    setHidden(r.sidCopy, !sid);

    const err = t.error || '';
    setText(r.errBox, err);
    setHidden(r.errBox, !err);

    const out = t.output || '';
    if (out) {
      setText(r.outEl, out);
      setHidden(r.outEl, false);
      setHidden(r.outEmpty, true);
    } else {
      setText(r.outEl, '');
      setHidden(r.outEl, true);
      let emptyText = '无输出。';
      if (t.state === 'queued') emptyText = '排队中，暂无输出。';
      else if (t.state === 'running') emptyText = '运行中，暂无输出；完成后会自动刷新。';
      setText(r.outEmpty, emptyText);
      setHidden(r.outEmpty, false);
    }
  }

  function renderTasks() {
    const list = $('tasks-list');
    if (!list) return;
    setCount('count-tasks', agentTasks.length + ' 个');
    ensureEmpty(list, agentTasks.length === 0, EMPTY_TEXT.tasks);
    reconcile(list, agentTasks, t => t.id, createTaskCard, updateTaskCard);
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

  function applyClientOpen(card) {
    const r = card._refs;
    const open = !!card._open;
    card.classList.toggle('is-open', open);
    r.head.setAttribute('aria-expanded', open ? 'true' : 'false');
    setHidden(r.body, !open);
  }

  function createClient(c) {
    const card = el('article', { class: 'card client-card' });
    const botHost = el('span', { class: 'bot-slot' });
    const bot = HudBot.create(c.agent, c.hooksInstalled ? 'done' : 'idle');
    botHost.append(bot);
    const title = el('strong', { class: 'title' });
    const sub = el('span', { class: 'client-sub' });
    const titleBox = el('span', { class: 'client-title' }, title, sub);
    const statePill = el('span', { class: 'pill' });
    const missingPill = el('span', { class: 'pill', text: '未检测到客户端' });
    const chevron = el('span', { class: 'client-chevron', text: '›', 'aria-hidden': 'true' });
    const head = el('button', {
      class: 'client-head', type: 'button', 'aria-expanded': 'false'
    }, botHost, titleBox, statePill, missingPill, chevron);
    const path = el('div', { class: 'meta mono config-path' });
    const chips = el('div', { class: 'chips' });
    const note = el('div', { class: 'meta-line note' });
    const installBtn = el('button', { class: 'btn primary', on: { click: () => clientAction(c, 'install') } });
    const uninstallBtn = el('button', { class: 'btn danger', text: '卸载', on: { click: () => clientAction(c, 'uninstall') } });
    const unsupported = el('button', { class: 'btn', text: '后续版本支持', disabled: true });
    const actions = el('div', { class: 'actions' }, installBtn, uninstallBtn, unsupported);
    const body = el('div', { class: 'client-body hidden' }, path, chips, note, actions);
    const bodyId = 'client-body-' + String(c.agent || '').replace(/[^a-zA-Z0-9_-]/g, '_');
    body.id = bodyId;
    head.setAttribute('aria-controls', bodyId);
    card.append(head, body);
    card._refs = { bot, title, sub, statePill, missingPill, path, chips, note, installBtn, uninstallBtn, unsupported, head, body };
    card._chipsKey = '';
    card._open = false;
    head.addEventListener('click', () => {
      card._open = !card._open;
      applyClientOpen(card);
    });
    return card;
  }

  function updateClient(card, c) {
    const r = card._refs;
    setText(r.title, c.displayName || c.agent);
    const mcpReady = !c.supportsMcp || !!c.mcpInstalled;
    const connected = !!c.hooksInstalled && mcpReady;
    const partial = !connected && (!!c.hooksInstalled || !!c.mcpInstalled);
    setText(r.statePill, connected ? '已接入' : (partial ? '部分接入' : '未接入'));
    r.statePill.className = 'pill ' + (connected ? 'done' : 'idle');
    setHidden(r.missingPill, !!c.installed);
    HudBot.setState(r.bot, connected ? 'done' : 'idle');
    const hookCount = (c.events || []).length;
    let subText = '';
    if (c.hooksInstalled || c.mcpInstalled) {
      const parts = [];
      if (c.supportsHook) parts.push(c.hooksInstalled ? (hookCount ? (hookCount + ' 个 hooks') : 'hooks 已安装') : 'hooks 未安装');
      if (c.supportsMcp) parts.push(c.mcpInstalled ? 'MCP 已配置' : 'MCP 未配置');
      subText = parts.join(' · ');
    } else if (c.supportsHook) {
      subText = c.supportsMcp ? '支持 hooks 与 MCP 接入' : '支持 hooks 接入';
    }
    setText(r.sub, subText);
    setHidden(r.sub, !subText);
    const configPaths = [];
    if (c.configPath) configPaths.push(c.configPath);
    if (c.supportsMcp && c.mcpConfigPath) configPaths.push('MCP: ' + c.mcpConfigPath);
    setText(r.path, configPaths.join(' · '));
    setHidden(r.path, !configPaths.length);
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
    const supports = !!c.supportsHook || !!c.supportsMcp;
    setHidden(r.installBtn, !supports);
    setHidden(r.uninstallBtn, !supports || !(c.hooksInstalled || c.mcpInstalled));
    setHidden(r.unsupported, supports);
    r.installBtn.className = 'btn ' + (connected ? '' : 'primary');
    r.installBtn.disabled = blocked;
    const installLabel = connected ? '重新安装' : (c.supportsMcp ? '安装 hooks + MCP' : '安装 hooks');
    setText(r.installBtn, busy.has(installKey) ? '处理中…' : installLabel);
    r.uninstallBtn.disabled = blocked;
    const uninstallLabel = c.supportsMcp ? '卸载 hooks + MCP' : '卸载';
    setText(r.uninstallBtn, busy.has(uninstallKey) ? '处理中…' : uninstallLabel);
    applyClientOpen(card);
  }

  async function clientAction(c, action) {
    const key = 'client:' + c.agent + ':' + action;
    if (busy.has(key)) return;
    busy.add(key);
    render();
    try {
      await api('/api/clients/' + encodeURIComponent(c.agent) + '/' + action, { method: 'POST', body: {} });
      const name = c.displayName || c.agent;
      const withMcp = !!c.supportsMcp;
      toast(action === 'install'
        ? ('已接入 ' + name + (withMcp ? '（hooks 与 MCP）' : '（hooks）'))
        : ('已从 ' + name + ' 移除 hooks' + (withMcp ? ' 与 MCP 配置' : '')));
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

  function applyACPOpen() {
    const card = $('acp-card');
    const head = $('acp-toggle');
    const body = $('acp-body');
    if (!card || !head || !body) return;
    card.classList.toggle('is-open', acpOpen);
    head.setAttribute('aria-expanded', acpOpen ? 'true' : 'false');
    setHidden(body, !acpOpen);
  }

  function toggleACP() {
    acpOpen = !acpOpen;
    applyACPOpen();
  }

  /* ---------- roadmap: per-session timeline ---------- */

  const RM_FILTERS = ['all', 'messages', 'errors'];
  const RM_ACTIVE = { working: true, waiting_approval: true };
  const RM_KIND = {
    prompt: { label: '收到提示', short: '提示' },
    tool: { label: '调用工具', short: '工具' },
    tool_done: { label: '工具完成', short: '工具完成' },
    approval: { label: '等待审批', short: '待审批' },
    approval_resolved: { label: '审批结果', short: '审批结果' },
    stop: { label: '本轮结束', short: '结束' },
    subagent_start: { label: '子任务开始', short: '子任务' },
    subagent_stop: { label: '子任务结束', short: '子任务' },
    session_start: { label: '会话开始', short: '会话开始' },
    session_end: { label: '会话结束', short: '会话结束' },
    compact: { label: '压缩上下文', short: '压缩' }
  };

  function pad2(n) { return n < 10 ? '0' + n : String(n); }

  function rmClock(ts, withSeconds) {
    if (!ts) return '';
    const d = new Date(ts);
    const hm = pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    return withSeconds ? hm + ':' + pad2(d.getSeconds()) : hm;
  }

  function rmDateTag(ts, now) {
    if (!ts) return '';
    const d = new Date(ts);
    const n = new Date(now || Date.now());
    if (d.getFullYear() === n.getFullYear() && d.getMonth() === n.getMonth() && d.getDate() === n.getDate()) return '';
    const md = (d.getMonth() + 1) + '/' + d.getDate();
    return d.getFullYear() === n.getFullYear() ? md : (d.getFullYear() + '/' + md);
  }

  function rmDuration(ms) {
    if (!(ms > 0)) return '';
    const sec = ms / 1000;
    if (sec < 60) return Math.max(1, Math.round(sec)) + ' 秒';
    const totalMin = Math.round(sec / 60);
    if (totalMin < 60) return Math.max(1, totalMin) + ' 分钟';
    const totalH = Math.floor(totalMin / 60);
    if (totalH < 24) {
      const m = totalMin % 60;
      return m ? (totalH + ' 小时 ' + m + ' 分钟') : (totalH + ' 小时');
    }
    const d = Math.floor(totalH / 24);
    const h = totalH % 24;
    return h ? (d + ' 天 ' + h + ' 小时') : (d + ' 天');
  }

  function rmResolvedLabel(status) {
    if (status === 'allowed') return '已允许';
    if (status === 'denied') return '已拒绝';
    if (status === 'expired') return '已过期';
    if (status === 'cancelled') return '已取消';
    return status || '已处理';
  }

  function rmAgentColor(agent) {
    const meta = (window.HudBot && HudBot.META && HudBot.META[agent]) || null;
    return (meta && meta.color) || '#7c8aa5';
  }

  function rmToneCls(tone) {
    if (tone === 'ok') return 'is-ok';
    if (tone === 'wait') return 'is-wait';
    if (tone === 'working') return 'is-working';
    if (tone === 'err') return 'is-err';
    return 'is-idle';
  }

  function rmBotNode(agent, status, cls) {
    const host = el('span', { class: 'rt-bot ' + (cls || '') });
    try {
      host.append(HudBot.create(agent || 'generic', status || 'idle'));
    } catch (err) { /* keep empty slot */ }
    return host;
  }

  function rmTurnStatusMeta(status) {
    switch (status) {
      case 'done': return { label: '本轮完成', cls: 'done' };
      case 'error': return { label: '出错', cls: 'error' };
      case 'working': return { label: '进行中', cls: 'working' };
      case 'waiting_approval': return { label: '等待审批', cls: 'waiting_approval' };
      case 'ended': return { label: '已结束', cls: 'idle' };
      case 'open': return { label: '未记录结束', cls: 'idle' };
      default: return { label: '活动', cls: 'idle' };
    }
  }

  function rmTurnCounts(events) {
    const counts = {};
    for (const ev of events) {
      if (!ev || !ev.kind) continue;
      counts[ev.kind] = (counts[ev.kind] || 0) + 1;
    }
    return counts;
  }

  function rmTurnChips(turn) {
    const c = turn.counts || {};
    const chips = [];
    if (turn.synthetic) {
      const order = ['tool', 'tool_done', 'approval', 'approval_resolved', 'subagent_start', 'subagent_stop', 'compact', 'session_start', 'session_end'];
      for (const kind of order) {
        if (!c[kind]) continue;
        const meta = RM_KIND[kind] || { short: kind, label: kind };
        chips.push({ label: meta.short + ' ' + c[kind], title: meta.label + ' × ' + c[kind] });
      }
      if (!chips.length) chips.push({ label: '事件 ' + turn.events.length, title: '记录的事件' });
      return chips;
    }
    if (c.tool > 0) {
      chips.push({
        label: '工具 ' + c.tool,
        title: '调用工具 ' + c.tool + ' 次 · 完成 ' + (c.tool_done || 0) + ' 次'
      });
    } else if (c.tool_done > 0) {
      chips.push({ label: '工具完成 ' + c.tool_done, title: '工具完成 ' + c.tool_done + ' 次' });
    }
    if (c.approval > 0) {
      chips.push({
        label: '审批 ' + c.approval,
        title: '等待审批 ' + c.approval + ' 次 · 已处理 ' + (c.approval_resolved || 0) + ' 次'
      });
    } else if (c.approval_resolved > 0) {
      chips.push({ label: '审批 ' + c.approval_resolved, title: '审批结果 ' + c.approval_resolved + ' 条' });
    }
    if (c.subagent_start > 0) {
      chips.push({ label: '子任务 ' + c.subagent_start, title: '子任务开始 ' + c.subagent_start + ' 次' });
    }
    if (c.compact > 0) {
      chips.push({ label: '压缩上下文 ' + c.compact, title: '压缩上下文 ' + c.compact + ' 次' });
    }
    return chips;
  }

  function rmBuildTurns(events, session, now) {
    const turns = [];
    let current = null;
    let pending = [];

    const makeTurn = (promptEv) => {
      const t = {
        kind: 'turn',
        id: '',
        synthetic: false,
        prompt: promptEv || null,
        stop: null,
        sessionEnd: null,
        events: [],
        startAt: 0,
        endAt: 0,
        status: 'open',
        live: false,
        counts: {},
        chips: [],
        number: 0,
        error: false,
        foldable: false
      };
      if (pending.length) {
        t.events.push(...pending);
        pending = [];
      }
      if (promptEv) t.events.push(promptEv);
      t.startAt = promptEv && promptEv.at ? promptEv.at : ((t.events[0] && t.events[0].at) || 0);
      return t;
    };

    for (const ev of events) {
      if (!ev || !ev.kind) continue;
      if (ev.kind === 'prompt') {
        if (current) {
          turns.push(current);
          current = null;
        }
        current = makeTurn(ev);
      } else if (ev.kind === 'stop') {
        if (current) {
          current.events.push(ev);
          current.stop = ev;
          current.endAt = ev.at || current.startAt;
          turns.push(current);
          current = null;
        } else {
          const t = makeTurn(null);
          t.events.push(ev);
          t.stop = ev;
          t.startAt = (t.events[0] && t.events[0].at) || ev.at || 0;
          t.endAt = ev.at || t.startAt;
          turns.push(t);
        }
      } else if (ev.kind === 'session_end') {
        if (current) {
          current.events.push(ev);
          current.sessionEnd = ev;
          if (!current.stop) current.endAt = ev.at || current.startAt;
          turns.push(current);
          current = null;
        } else if (turns.length && !pending.length) {
          const last = turns[turns.length - 1];
          last.events.push(ev);
          if (!last.stop && !last.endAt) {
            last.endAt = ev.at || last.startAt;
            last.sessionEnd = ev;
          }
        } else {
          pending.push(ev);
        }
      } else if (current) {
        current.events.push(ev);
      } else {
        pending.push(ev);
      }
    }
    if (current) turns.push(current);
    if (pending.length) {
      if (turns.length) {
        const last = turns[turns.length - 1];
        last.events.push(...pending);
        if (!last.stop && !last.endAt) last.endAt = pending[pending.length - 1].at || last.startAt;
      } else {
        const evs = pending.slice();
        turns.push({
          kind: 'turn',
          id: '',
          synthetic: true,
          prompt: null,
          stop: null,
          sessionEnd: null,
          events: evs,
          startAt: evs[0].at || 0,
          endAt: evs[evs.length - 1].at || evs[0].at || 0,
          status: 'activity',
          live: false,
          counts: {},
          chips: [],
          number: 0,
          error: false,
          foldable: true
        });
      }
      pending = [];
    }

    let realIndex = 0;
    const lastIndex = turns.length - 1;
    for (let i = 0; i < turns.length; i++) {
      const t = turns[i];
      t.events.sort((a, b) => (a.at || 0) - (b.at || 0));
      t.counts = rmTurnCounts(t.events);
      if (t.synthetic) {
        const st = session && session.status;
        t.status = (st === 'error' || RM_ACTIVE[st]) ? st : 'activity';
        t.live = false;
      } else {
        realIndex++;
        t.number = realIndex;
        if (t.stop) {
          t.status = t.stop.status === 'error' ? 'error' : 'done';
          if (!t.endAt) t.endAt = t.stop.at || t.startAt;
        } else if (t.sessionEnd) {
          t.status = 'ended';
        } else {
          const active = !!(session && RM_ACTIVE[session.status]);
          const isLast = i === lastIndex;
          if (active && isLast) {
            t.live = true;
            t.status = session.status === 'waiting_approval' ? 'waiting_approval' : 'working';
          } else if (isLast && session && session.status === 'error') {
            t.status = 'error';
          } else {
            t.status = 'open';
          }
        }
      }
      t.error = t.status === 'error';
      t.chips = rmTurnChips(t);
      const extra = t.events.some(ev => ev.kind !== 'prompt' && ev.kind !== 'stop');
      t.foldable = t.synthetic ? true : extra;
      if (t.synthetic) {
        t.id = 'act:' + ((t.events[0] && t.events[0].id) || t.startAt);
      } else if (t.prompt) {
        t.id = 'turn:' + t.prompt.id;
      } else if (t.stop) {
        t.id = 'turn:' + t.stop.id;
      } else {
        t.id = 'turn:' + ((t.events[0] && t.events[0].id) || t.startAt);
      }
    }
    return turns;
  }

  function rmThreadStatus(m) {
    const replies = Array.isArray(m.replies) ? m.replies : [];
    if (m.state === 'failed') return { label: '发送失败', tone: 'err', error: true };
    if (m.state === 'cancelled') return { label: '已取消', tone: 'idle' };
    if (m.state === 'queued') return { label: '排队中', tone: 'idle' };
    if (m.state === 'delivering') return { label: '发送中', tone: 'working' };
    if (replies.length > 0 || m.replied) {
      const first = replies[0];
      const dur = first && first.sentAtMs && m.sentAtMs ? first.sentAtMs - m.sentAtMs : 0;
      return { label: dur > 0 ? ('已回复，用时 ' + rmDuration(dur)) : '已回复', tone: 'ok', replied: true };
    }
    if (m.asked) return { label: '等待回复', tone: 'wait' };
    return { label: '已送达', tone: 'ok' };
  }

  function rmReplyDelivery(rep) {
    if (rep.autoPending && !rep.autoDelivered && !rep.read) return { label: '投递中', tone: 'working' };
    if (rep.read) return { label: '已读', tone: 'ok' };
    if (rep.autoDelivered) return { label: '已送达', tone: 'ok' };
    return null;
  }

  function rmBuildBranches(ctx, key) {
    const items = [];
    const seenRoots = new Set();
    for (const m of (ctx.agentMessages || [])) {
      if (!m || !m.id || m.replyTo) continue;
      if (seenRoots.has(m.id)) continue;
      seenRoots.add(m.id);
      const outgoing = m.fromKey === key;
      const incoming = m.toKey === key;
      const replies = Array.isArray(m.replies) ? m.replies : [];
      const touchesReply = replies.some(r => r && r.fromKey === key);
      if (!outgoing && !incoming && !touchesReply) continue;

      if (outgoing || incoming) {
        const peerKey = outgoing ? m.toKey : m.fromKey;
        const peerAgent = outgoing ? m.toAgent : m.fromAgent;
        const peerFallback = outgoing
          ? (m.toTitle || m.toSessionId || m.toKey)
          : (m.fromTitle || m.fromSessionId || m.fromKey);
        const status = rmThreadStatus(m);
        items.push({
          kind: 'msg',
          id: 'msg:' + m.id,
          ts: m.sentAtMs || 0,
          message: m,
          outgoing: outgoing,
          incoming: incoming,
          peerKey: peerKey,
          peerAgent: peerAgent,
          peerTitle: ctx.peerTitle(peerKey, peerFallback),
          status: status,
          error: !!status.error,
          text: m.text || '',
          reason: m.reason || ''
        });
      }
      for (const r of replies) {
        if (!r || !r.id) continue;
        const replyOut = r.fromKey === key;
        const replyIn = !replyOut && (outgoing || incoming);
        if (!replyOut && !replyIn) continue;
        let peerKey;
        let peerAgent;
        let peerFallback;
        if (outgoing) {
          peerKey = m.toKey;
          peerAgent = m.toAgent;
          peerFallback = m.toTitle || m.toSessionId || m.toKey;
        } else {
          peerKey = m.fromKey;
          peerAgent = m.fromAgent;
          peerFallback = m.fromTitle || m.fromSessionId || m.fromKey;
        }
        const ts = r.sentAtMs || 0;
        const dur = m.sentAtMs && ts ? ts - m.sentAtMs : 0;
        items.push({
          kind: 'reply',
          id: 'reply:' + r.id,
          ts: ts,
          parent: m,
          reply: r,
          outgoing: replyOut,
          displayAgent: replyOut ? peerAgent : (r.fromAgent || m.toAgent || peerAgent),
          peerKey: peerKey,
          peerAgent: peerAgent,
          peerTitle: ctx.peerTitle(peerKey, peerFallback),
          durationMs: dur > 0 ? dur : 0,
          delivery: rmReplyDelivery(r),
          error: false,
          text: r.text || ''
        });
      }
    }
    items.sort((a, b) => (a.ts || 0) - (b.ts || 0));
    return items;
  }

  function rmBuildUsers(ctx, key) {
    const out = [];
    for (const msg of (ctx.messages || [])) {
      if (!msg || msg.from !== 'user' || msg.sessionKey !== key) continue;
      out.push({
        kind: 'user',
        id: 'user:' + msg.id,
        ts: msg.deliveredAt || msg.createdAt || 0,
        message: msg,
        error: msg.status === 'failed',
        text: msg.text || ''
      });
    }
    return out;
  }

  function rmBuildView(ctx, key) {
    const session = ctx.sessionMap.get(key) || null;
    const events = ctx.eventsByKey.get(key) || [];
    const turns = rmBuildTurns(events, session, ctx.now);
    const branches = rmBuildBranches(ctx, key);
    const users = rmBuildUsers(ctx, key);
    const items = [];
    for (const t of turns) items.push({ kind: 'turn', id: t.id, ts: t.startAt || 0, rank: 0, turn: t });
    for (const u of users) items.push({ kind: 'user', id: u.id, ts: u.ts || 0, rank: 1, user: u });
    for (const b of branches) {
      items.push({ kind: b.kind, id: b.id, ts: b.ts || 0, rank: b.kind === 'msg' ? 2 : 3, branch: b });
    }
    items.sort((a, b) => ((a.ts || 0) - (b.ts || 0)) || (a.rank - b.rank));

    let errors = 0;
    for (const it of items) {
      if (it.kind === 'turn' && it.turn.status === 'error') errors++;
      else if (it.kind === 'user' && it.user.error) errors++;
      else if ((it.kind === 'msg' || it.kind === 'reply') && it.branch.error) errors++;
    }
    let latestAt = 0;
    for (const it of items) {
      const at = it.kind === 'turn' ? Math.max(it.ts || 0, it.turn.endAt || 0) : (it.ts || 0);
      if (at > latestAt) latestAt = at;
    }
    for (const ev of events) if ((ev.at || 0) > latestAt) latestAt = ev.at || 0;
    return {
      key: key,
      session: session,
      events: events,
      turns: turns,
      branches: branches,
      users: users,
      items: items,
      counts: { all: items.length, messages: branches.length, errors: errors },
      latestAt: latestAt
    };
  }

  function rmBuildContext() {
    const snap = state || {};
    const now = Date.now();
    const sessions = (snap.sessions || []).filter(s => s && s.key);
    const sessionMap = new Map(sessions.map(s => [s.key, s]));
    const eventsByKey = new Map();
    for (const ev of (snap.timeline || [])) {
      if (!ev || !ev.sessionKey) continue;
      if (!eventsByKey.has(ev.sessionKey)) eventsByKey.set(ev.sessionKey, []);
      eventsByKey.get(ev.sessionKey).push(ev);
    }
    for (const list of eventsByKey.values()) list.sort((a, b) => (a.at || 0) - (b.at || 0));
    const ctx = {
      now: now,
      sessions: sessions,
      sessionMap: sessionMap,
      eventsByKey: eventsByKey,
      agentMessages: snap.agentMessages || [],
      messages: snap.messages || [],
      cache: new Map(),
      peerTitle(key, fallback) {
        const s = key ? sessionMap.get(key) : null;
        if (s) return sessionLabel(s);
        return fallback || key || '';
      },
      view(key) {
        if (ctx.cache.has(key)) return ctx.cache.get(key);
        const built = rmBuildView(ctx, key);
        ctx.cache.set(key, built);
        return built;
      }
    };
    ctx.roster = sessions.map(s => {
      const v = ctx.view(s.key);
      const latest = Math.max(s.lastEventAt || 0, s.updatedAt || 0, v.latestAt || 0);
      return { session: s, view: v, latest: latest, active: !!RM_ACTIVE[s.status] };
    });
    ctx.roster.sort((a, b) => {
      if (a.active !== b.active) return a.active ? -1 : 1;
      if (a.latest !== b.latest) return b.latest - a.latest;
      const byName = String(sessionLabel(a.session)).localeCompare(String(sessionLabel(b.session)), 'zh-CN');
      if (byName) return byName;
      return String(a.session.key).localeCompare(String(b.session.key));
    });
    return ctx;
  }

  function rmTimeNode(ts, now) {
    const box = el('div', { class: 'rt-time' });
    const date = rmDateTag(ts, now);
    if (date && ts) box.append(el('span', { class: 'rt-time-date', text: date }));
    box.append(el('span', { class: 'rt-time-hm', text: rmClock(ts) || '—' }));
    if (ts) box.title = exactTime(ts);
    return box;
  }

  function rmSessionRow(entry, selectedKey) {
    const s = entry.session;
    const v = entry.view;
    const st = STATUS[s.status] || { label: s.status || '未知', cls: 'idle' };
    const botStatus = (s.status === 'working' || s.status === 'waiting_approval' || s.status === 'error') ? s.status : 'idle';
    const titleText = sessionLabel(s);
    const titleRow = el('span', { class: 'rs-title-row' },
      el('span', { class: 'rs-title', text: titleText, title: titleText }),
      el('span', { class: 'rs-time', text: relTime(entry.latest) || '—', title: exactTime(entry.latest) })
    );
    const parts = [el('span', { class: 'rs-agent', text: agentName(s.agent) })];
    const turnCount = v.turns.filter(t => !t.synthetic).length;
    if (turnCount > 0) parts.push(el('span', { text: turnCount + ' 轮' }));
    if (v.counts.messages > 0) parts.push(el('span', { class: 'rs-flow', text: '互发 ' + v.counts.messages }));
    if (v.counts.errors > 0) parts.push(el('span', { class: 'rs-err', text: '出错 ' + v.counts.errors }));
    const meta = el('span', { class: 'rs-meta' });
    parts.forEach((node, i) => {
      if (i > 0) meta.append(el('span', { class: 'rs-sep', text: '·', 'aria-hidden': 'true' }));
      meta.append(node);
    });
    if (s.status === 'working' || s.status === 'waiting_approval' || s.status === 'error') {
      meta.append(el('span', { class: 'pill rs-status ' + st.cls, text: st.label }));
    }
    const selected = s.key === selectedKey;
    return el('button', {
      class: 'roadmap-session-btn' + (selected ? ' is-active' : ''),
      type: 'button',
      dataset: { rmSession: s.key, status: s.status || 'idle' },
      title: titleText + ' · ' + agentName(s.agent) + '，查看该会话时间线',
      'aria-pressed': selected ? 'true' : 'false'
    },
      rmBotNode(s.agent, botStatus, 'rs-bot'),
      el('span', { class: 'rs-main' }, titleRow, meta)
    );
  }

  function rmRenderSessions(ctx, selectedKey) {
    const list = $('roadmap-sessions');
    if (!list) return;
    const prevTop = list.scrollTop;
    list.replaceChildren();
    setText($('roadmap-sessions-hint'), ctx.roster.length ? (ctx.roster.length + ' 个') : '');
    if (!ctx.roster.length) {
      list.append(el('div', { class: 'roadmap-session-empty', text: '还没有可见的会话' }));
      return;
    }
    const frag = document.createDocumentFragment();
    for (const entry of ctx.roster) frag.append(rmSessionRow(entry, selectedKey));
    list.append(frag);
    list.scrollTop = prevTop;
    const active = list.querySelector('.roadmap-session-btn.is-active');
    if (active) {
      const top = active.offsetTop;
      const bottom = top + active.offsetHeight;
      if (top < list.scrollTop) list.scrollTop = Math.max(0, top - 6);
      else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight + 6;
    }
  }

  function rmRenderSessionHead(ctx, viewData) {
    const head = $('roadmap-session-head');
    if (!head) return;
    const s = viewData.session;
    if (!s) {
      head.replaceChildren();
      return;
    }
    const st = STATUS[s.status] || { label: s.status || '未知', cls: 'idle' };
    const name = sessionLabel(s);
    const titleRow = el('div', { class: 'rsh-title-row' },
      el('strong', { class: 'rsh-title', text: name, title: name }),
      el('span', { class: 'pill rsh-status ' + st.cls, text: st.label }),
      s.acpManaged ? el('span', { class: 'pill violet', text: 'ACP' }) : null
    );
    const parts = [el('span', { text: agentName(s.agent) })];
    const turnCount = viewData.turns.filter(t => !t.synthetic).length;
    if (turnCount > 0) parts.push(el('span', { text: turnCount + ' 轮' }));
    if (viewData.counts.messages > 0) parts.push(el('span', { class: 'rsh-flow', text: '互发 ' + viewData.counts.messages }));
    if (viewData.counts.errors > 0) parts.push(el('span', { class: 'rsh-err', text: '出错 ' + viewData.counts.errors }));
    const latest = Math.max(s.lastEventAt || 0, s.updatedAt || 0, viewData.latestAt || 0);
    if (latest > 0) {
      const lastEl = el('span', { text: '最近活动 ' + relTime(latest) });
      lastEl.title = exactTime(latest);
      parts.push(lastEl);
    }
    const meta = el('div', { class: 'rsh-meta' });
    parts.forEach((node, i) => {
      if (i > 0) meta.append(el('span', { class: 'rsh-sep', text: '·', 'aria-hidden': 'true' }));
      meta.append(node);
    });
    const openBtn = el('button', {
      class: 'btn rsh-open',
      type: 'button',
      text: '在工作台打开 ↗',
      dataset: { rmOpen: s.key },
      title: '在工作台中打开这个会话并查看详情'
    });
    head.replaceChildren(
      rmBotNode(s.agent, s.status || 'idle', 'rsh-bot'),
      el('div', { class: 'rsh-main' }, titleRow, meta),
      openBtn
    );
  }

  function rmStepMeta(ev) {
    const kind = ev.kind || '';
    if (kind === 'prompt') return { kind: 'prompt', label: '收到提示', subject: '', detail: ev.detail || '' };
    if (kind === 'tool') return { kind: kind, label: '调用工具', subject: ev.label || '', detail: ev.detail || '' };
    if (kind === 'tool_done') {
      if (ev.status === 'failed') return { kind: kind, label: '工具失败', subject: ev.label || '', detail: ev.detail || '', error: true };
      return { kind: kind, label: '工具完成', subject: ev.label || '', detail: ev.detail || '' };
    }
    if (kind === 'approval') return { kind: kind, label: '等待审批', subject: ev.label || '', detail: ev.detail || '' };
    if (kind === 'approval_resolved') {
      const resolved = rmResolvedLabel(ev.status);
      return {
        kind: kind,
        label: '审批结果',
        subject: ev.label ? (resolved + ' · ' + ev.label) : resolved,
        detail: ev.detail || ''
      };
    }
    if (kind === 'stop') {
      if (ev.status === 'error') return { kind: kind, label: '出错', subject: '', detail: ev.detail || '本轮执行失败', error: true };
      return { kind: kind, label: '本轮结束', subject: '', detail: ev.detail || '' };
    }
    if (kind === 'subagent_start') return { kind: kind, label: '子任务开始', subject: ev.label || '', detail: ev.detail || '' };
    if (kind === 'subagent_stop') return { kind: kind, label: '子任务结束', subject: ev.label || '', detail: ev.detail || '' };
    if (kind === 'session_start') return { kind: kind, label: '会话开始', subject: '', detail: ev.detail || '' };
    if (kind === 'session_end') return { kind: kind, label: '会话结束', subject: '', detail: ev.detail || '' };
    if (kind === 'compact') return { kind: kind, label: '压缩上下文', subject: ev.label || '', detail: ev.detail || '' };
    return {
      kind: kind || 'event',
      label: (RM_KIND[kind] && RM_KIND[kind].label) || kind || '事件',
      subject: ev.label || '',
      detail: ev.detail || ''
    };
  }

  function rmStepsList(turn) {
    const list = el('div', { class: 'rt-steps' });
    for (const ev of turn.events) {
      const meta = rmStepMeta(ev);
      const body = el('span', { class: 'rt-step-body' });
      if (meta.subject) body.append(el('strong', { class: 'rt-step-subject', text: meta.subject }));
      if (meta.detail) body.append(el('span', { class: 'rt-step-detail', text: meta.detail }));
      const props = { class: 'rt-step', dataset: { kind: meta.kind } };
      if (meta.error) props.dataset.error = '1';
      list.append(el('div', props,
        el('span', { class: 'rt-step-time', text: rmClock(ev.at, true) }),
        el('span', { class: 'rt-step-kind', text: meta.label }),
        body
      ));
    }
    return list;
  }

  function rmTurnCard(turn, session, now, key) {
    const stMeta = rmTurnStatusMeta(turn.status);
    const rowCls = ['rt-row', 'is-turn'];
    if (turn.status === 'error') rowCls.push('is-error');
    if (turn.live) rowCls.push('is-live');
    if (turn.status === 'open' || turn.status === 'ended' || turn.synthetic) rowCls.push('is-quiet');
    const row = el('div', { class: rowCls.join(' ') });
    row.append(rmTimeNode(turn.startAt, now));
    row.append(el('span', { class: 'rt-node', 'aria-hidden': 'true' }));

    const card = el('div', { class: 'rt-card' });
    let botStatus = 'idle';
    if (turn.live) botStatus = turn.status === 'waiting_approval' ? 'waiting_approval' : 'working';
    else if (turn.status === 'error') botStatus = 'error';
    else if (turn.status === 'done') botStatus = 'done';

    if (turn.synthetic) {
      const showPill = !!(RM_ACTIVE[turn.status] || turn.status === 'error');
      card.append(el('div', { class: 'rt-head' },
        rmBotNode(session && session.agent, botStatus, 'rt-bot'),
        el('strong', { class: 'rt-title', text: '活动记录' }),
        el('span', { class: 'rt-peer', text: '未记录提示词与轮次结束' }),
        el('span', { class: 'spacer' }),
        showPill ? el('span', { class: 'pill ' + stMeta.cls, text: stMeta.label }) : null
      ));
    } else {
      card.append(el('div', { class: 'rt-head' },
        rmBotNode(session && session.agent, botStatus, 'rt-bot'),
        el('strong', { class: 'rt-title', text: '第 ' + turn.number + ' 轮' }),
        el('span', { class: 'spacer' }),
        el('span', { class: 'pill ' + stMeta.cls, text: stMeta.label })
      ));
    }

    if (turn.prompt && turn.prompt.detail) {
      card.append(el('div', { class: 'rt-quote is-prompt' },
        el('span', { class: 'rt-quote-label', text: '提示' }),
        el('span', { class: 'rt-quote-text', text: turn.prompt.detail })
      ));
    }
    if (turn.stop) {
      if (turn.stop.status === 'error') {
        card.append(el('div', {
          class: 'rt-error-note',
          text: turn.stop.detail ? ('出错：' + turn.stop.detail) : '本轮执行失败'
        }));
      } else if (turn.stop.detail) {
        card.append(el('div', { class: 'rt-quote is-reply' },
          el('span', { class: 'rt-quote-label', text: '回复' }),
          el('span', { class: 'rt-quote-text', text: turn.stop.detail })
        ));
      }
    }

    const durMs = turn.live ? Math.max(0, now - (turn.startAt || now)) : (turn.endAt && turn.startAt ? Math.max(0, turn.endAt - turn.startAt) : 0);
    const durText = rmDuration(durMs) ? ('耗时 ' + rmDuration(durMs)) : '';
    const chips = el('span', { class: 'rt-stats' },
      turn.chips.map(c => el('span', { class: 'rt-chip', text: c.label, title: c.title || '' }))
    );

    if (turn.foldable) {
      const detKey = key + '|turn|' + turn.id;
      const det = el('details', { class: 'rt-more' });
      if (roadmapOpenDetails.has(detKey)) det.open = true;
      det.addEventListener('toggle', () => {
        if (det.open) roadmapOpenDetails.add(detKey);
        else roadmapOpenDetails.delete(detKey);
      });
      const summary = el('summary', {},
        chips,
        el('span', { class: 'rt-more-text', text: '过程 ' + turn.events.length + ' 条' }),
        el('span', { class: 'spacer' }),
        durText ? el('span', { class: 'rt-duration', text: durText }) : null,
        el('span', { class: 'rt-more-chev', text: '›', 'aria-hidden': 'true' })
      );
      det.append(summary, rmStepsList(turn));
      card.append(det);
    } else if (turn.chips.length || durText) {
      card.append(el('div', { class: 'rt-foot' },
        chips,
        el('span', { class: 'spacer' }),
        durText ? el('span', { class: 'rt-duration', text: durText }) : null
      ));
    }

    row.append(card);
    return row;
  }

  function rmPeerButton(ctx, peerKey, currentKey) {
    if (!peerKey || peerKey === currentKey) return null;
    const s = ctx.sessionMap.get(peerKey);
    if (!s) return null;
    return el('button', {
      class: 'link-btn rt-peer-link',
      type: 'button',
      text: '查看对方',
      dataset: { rmPeer: peerKey },
      title: '查看 ' + sessionLabel(s) + ' 的时间线'
    });
  }

  function rmMessageCard(ctx, viewData, item) {
    const m = item.message;
    const row = el('div', { class: 'rt-row is-branch is-msg' + (item.error ? ' is-error' : '') });
    row.append(rmTimeNode(item.ts, ctx.now));
    row.append(el('span', { class: 'rt-node', 'aria-hidden': 'true' }));

    const card = el('div', { class: 'rt-card' });
    const titleText = item.outgoing ? ('发给 ' + agentName(m.toAgent)) : (agentName(m.fromAgent) + ' 发来');
    card.append(el('div', { class: 'rt-head' },
      rmBotNode(item.peerAgent, 'idle', 'rt-bot'),
      el('strong', { class: 'rt-title', text: titleText }),
      el('span', { class: 'rt-peer', text: item.peerTitle || '', title: item.peerTitle || '' }),
      el('span', { class: 'spacer' }),
      rmPeerButton(ctx, item.peerKey, viewData.key)
    ));
    card.append(el('div', { class: 'rt-text', text: item.text || '（空消息）' }));
    if (item.error && item.reason) {
      card.append(el('div', { class: 'rt-error-note', text: '原因：' + item.reason }));
    }
    card.append(el('div', { class: 'rt-foot' },
      el('span', { class: 'rt-status ' + rmToneCls(item.status.tone), text: item.status.label })
    ));
    row.append(card);
    return row;
  }

  function rmReplyCard(ctx, viewData, item) {
    const r = item.reply;
    const m = item.parent;
    const row = el('div', { class: 'rt-row is-branch is-reply' });
    row.append(rmTimeNode(item.ts, ctx.now));
    row.append(el('span', { class: 'rt-node', 'aria-hidden': 'true' }));

    const card = el('div', { class: 'rt-card' });
    const replyAgentName = agentName(r.fromAgent || m.toAgent || item.peerAgent);
    const titleText = item.outgoing ? ('回复 ' + agentName(item.peerAgent)) : (replyAgentName + ' 回复');
    card.append(el('div', { class: 'rt-head' },
      rmBotNode(item.displayAgent, 'done', 'rt-bot'),
      el('strong', { class: 'rt-title', text: titleText }),
      el('span', { class: 'rt-peer', text: item.peerTitle || '', title: item.peerTitle || '' }),
      el('span', { class: 'spacer' }),
      rmPeerButton(ctx, item.peerKey, viewData.key)
    ));
    card.append(el('div', { class: 'rt-text', text: item.text || '（空回复）' }));

    const detKey = viewData.key + '|reply|' + r.id;
    const det = el('details', { class: 'rt-original' });
    if (roadmapOpenDetails.has(detKey)) det.open = true;
    det.addEventListener('toggle', () => {
      if (det.open) roadmapOpenDetails.add(detKey);
      else roadmapOpenDetails.delete(detKey);
    });
    const summary = el('summary', {},
      el('span', { class: 'rt-original-label', text: '查看原消息' }),
      el('span', { class: 'rt-original-chev', text: '›', 'aria-hidden': 'true' }),
      el('span', { class: 'spacer' }),
      item.durationMs > 0 ? el('span', { class: 'rt-duration', text: '用时 ' + rmDuration(item.durationMs) }) : null,
      item.durationMs > 0 && item.delivery ? el('span', { class: 'rt-sep', text: '·', 'aria-hidden': 'true' }) : null,
      item.delivery ? el('span', { class: 'rt-status ' + rmToneCls(item.delivery.tone), text: item.delivery.label }) : null
    );
    det.append(summary);
    const origBody = el('div', { class: 'rt-original-body' },
      el('div', { class: 'rt-original-meta' },
        el('span', { class: 'rt-original-sender', text: agentName(m.fromAgent) }),
        el('span', { text: '发给 ' + agentName(m.toAgent) }),
        el('span', { text: exactTime(m.sentAtMs) || '—' })
      ),
      el('div', { class: 'rt-original-text', text: m.text || '（空消息）' })
    );
    det.append(origBody);
    card.append(det);
    row.append(card);
    return row;
  }

  function rmUserCard(ctx, viewData, item) {
    const userItem = item.user;
    const msg = userItem.message;
    const row = el('div', { class: 'rt-row is-user' + (userItem.error ? ' is-error' : '') });
    row.append(rmTimeNode(item.ts, ctx.now));
    row.append(el('span', { class: 'rt-node', 'aria-hidden': 'true' }));

    const card = el('div', { class: 'rt-card' });
    const s = viewData.session;
    card.append(el('div', { class: 'rt-head' },
      el('span', { class: 'user-avatar rt-user-avatar', text: '我', 'aria-hidden': 'true' }),
      el('strong', { class: 'rt-title', text: '你 → ' + agentName(s ? s.agent : msg.agent) }),
      el('span', { class: 'rt-peer', text: 'Orbit 面板' }),
      el('span', { class: 'spacer' })
    ));
    card.append(el('div', { class: 'rt-text', text: userItem.text || '（空消息）' }));
    if (userItem.error && msg.error) {
      card.append(el('div', { class: 'rt-error-note', text: '原因：' + msg.error }));
    }
    const tone = msg.status === 'failed' ? 'err'
      : (msg.status === 'delivered' ? 'ok'
        : (msg.status === 'delivering' ? 'working' : 'idle'));
    card.append(el('div', { class: 'rt-foot' },
      el('span', { class: 'rt-status ' + rmToneCls(tone), text: MSG_STATUS[msg.status] || msg.status || '已发送' })
    ));
    row.append(card);
    return row;
  }

  function rmEmptyState(text, showAll) {
    const box = el('div', { class: 'empty-state rt-empty' },
      el('span', { class: 'empty-orb', 'aria-hidden': 'true' }),
      el('span', { class: 'empty-text', text: text })
    );
    if (showAll) {
      box.append(el('button', {
        class: 'link-btn rt-empty-btn',
        type: 'button',
        text: '查看全部记录',
        dataset: { filter: 'all' }
      }));
    }
    return box;
  }

  function renderRoadmap() {
    roadmapRenderQueued = false;
    const view = $('view-roadmap');
    const body = $('roadmap-body');
    const scrollBox = $('roadmap-scroll');
    const head = $('roadmap-session-head');
    const toolbar = $('roadmap-toolbar');
    if (!view || !body || !scrollBox || !state || !view.classList.contains('is-active')) return;

    const ctx = rmBuildContext();
    document.querySelectorAll('.roadmap-filter').forEach((btn) => {
      const active = btn.dataset.filter === roadmapFilter;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-pressed', active ? 'true' : 'false');
    });
    setCount('count-roadmap', ctx.roster.length + ' 个会话');

    if (!ctx.roster.length) {
      roadmapSessionKey = '';
      rmRenderSessions(ctx, '');
      if (head) { head.replaceChildren(); head.classList.add('hidden'); }
      if (toolbar) toolbar.classList.add('hidden');
      setCount('rm-count-all', '0');
      setCount('rm-count-messages', '0');
      setCount('rm-count-errors', '0');
      body.classList.add('is-empty');
      body.replaceChildren(rmEmptyState('还没有会话。接入 Agent 并开始对话后，这里会按会话显示每一轮与跨 Agent 互发消息。', false));
      return;
    }
    if (head) head.classList.remove('hidden');
    if (toolbar) toolbar.classList.remove('hidden');

    const hasKey = (k) => !!(k && ctx.sessionMap.has(k));
    if (!hasKey(roadmapSessionKey)) {
      roadmapSessionKey = hasKey(selectedKey) ? selectedKey : ctx.roster[0].session.key;
    }
    const viewData = ctx.view(roadmapSessionKey);
    rmRenderSessions(ctx, roadmapSessionKey);
    rmRenderSessionHead(ctx, viewData);

    setCount('rm-count-all', String(viewData.counts.all));
    setCount('rm-count-messages', String(viewData.counts.messages));
    setCount('rm-count-errors', String(viewData.counts.errors));

    let items = viewData.items;
    if (roadmapFilter === 'messages') items = items.filter(it => it.kind === 'msg' || it.kind === 'reply');
    else if (roadmapFilter === 'errors') {
      items = items.filter((it) => {
        if (it.kind === 'turn') return it.turn.status === 'error';
        if (it.kind === 'user') return it.user.error;
        return it.branch.error;
      });
    }

    const prevScroll = scrollBox.scrollTop;
    if (!items.length) {
      let text = '';
      if (roadmapFilter === 'messages') {
        text = '这个会话还没有与其他会话互发消息。Agent 通过 Orbit MCP 互发消息后，会从时间线主线上分出显示。';
      } else if (roadmapFilter === 'errors') {
        text = '当前会话没有出错的轮次或消息。';
      } else {
        text = '这个会话还没有时间线记录。等待 Agent 触发 hooks 事件或与其他会话互发消息后，这里会出现时间线。';
      }
      body.classList.add('is-empty');
      body.replaceChildren(rmEmptyState(text, roadmapFilter !== 'all'));
    } else {
      body.classList.remove('is-empty');
      const timeline = el('div', { class: 'rt-timeline' });
      const agent = viewData.session ? viewData.session.agent : 'generic';
      timeline.style.setProperty('--rt-agent', rmAgentColor(agent));
      for (const it of items) {
        if (it.kind === 'turn') timeline.append(rmTurnCard(it.turn, viewData.session, ctx.now, roadmapSessionKey));
        else if (it.kind === 'msg') timeline.append(rmMessageCard(ctx, viewData, it.branch));
        else if (it.kind === 'reply') timeline.append(rmReplyCard(ctx, viewData, it.branch));
        else timeline.append(rmUserCard(ctx, viewData, it));
      }
      body.replaceChildren(timeline);
    }

    const scrollKey = roadmapSessionKey + '|' + roadmapFilter;
    if (scrollKey !== roadmapScrollKey) {
      roadmapScrollKey = scrollKey;
      scrollBox.scrollTop = scrollBox.scrollHeight;
    } else {
      scrollBox.scrollTop = prevScroll;
    }
  }

  function scheduleRoadmapRender() {
    if (roadmapRenderQueued) return;
    roadmapRenderQueued = true;
    requestAnimationFrame(renderRoadmap);
  }

  function setRoadmapFilter(filter) {
    if (!RM_FILTERS.includes(filter) || roadmapFilter === filter) return;
    roadmapFilter = filter;
    scheduleRoadmapRender();
  }

  function setRoadmapSession(key) {
    if (!key || key === roadmapSessionKey) return;
    if (state && !(state.sessions || []).some(s => s.key === key)) return;
    roadmapSessionKey = key;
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
    if (name !== 'setup' && name !== 'roadmap' && name !== 'tasks') name = 'workbench';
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
    if (name === 'roadmap') {
      roadmapScrollKey = '';
      scheduleRoadmapRender();
    }
    if (name === 'tasks') refreshTasks();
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
      roadmapCard.addEventListener('click', (e) => {
        const target = e.target;
        if (!target || !target.closest) return;
        const filterBtn = target.closest('[data-filter]');
        if (filterBtn) { setRoadmapFilter(filterBtn.dataset.filter); return; }
        const sessionBtn = target.closest('[data-rm-session]');
        if (sessionBtn) { setRoadmapSession(sessionBtn.dataset.rmSession); return; }
        const peerBtn = target.closest('[data-rm-peer]');
        if (peerBtn) { setRoadmapSession(peerBtn.dataset.rmPeer); return; }
        const openBtn = target.closest('[data-rm-open]');
        if (openBtn) {
          selectSession(openBtn.dataset.rmOpen);
          setView('workbench', true);
        }
      });
    }

    $('acp-cwd').addEventListener('input', (e) => { acpForm.cwd = e.target.value; });
    $('acp-command-input').addEventListener('input', (e) => { acpForm.command = e.target.value; });
    $('acp-start').addEventListener('click', startACP);
    $('acp-stop').addEventListener('click', stopACP);
    $('acp-toggle').addEventListener('click', toggleACP);
    applyACPOpen();

    let initialView = 'workbench';
    try {
      const saved = sessionStorage.getItem('orbit.view');
      const hashView = { '#setup': 'setup', '#roadmap': 'roadmap', '#tasks': 'tasks' }[location.hash];
      if (hashView) initialView = hashView;
      else if (saved === 'setup' || saved === 'roadmap' || saved === 'tasks') initialView = saved;
    } catch (err) { /* ignore */ }
    setView(initialView, false);

    window.addEventListener('resize', layoutGlider);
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
