(() => {
  'use strict';

  const AGENT_LABEL = {
    'claude': 'Claude Code',
    'codex': 'Codex',
    'zcode': 'ZCode',
    'minimax-code': 'MiniMax Code',
    'deepseek': 'DeepSeek Harness',
    'gemini': 'Gemini CLI',
    'cursor': 'Cursor',
    'opencode': 'OpenCode',
    'copilot': 'GitHub Copilot CLI',
    'qwen': 'Qwen Code'
  };
  const agentIDs = Object.keys(AGENT_LABEL);
  const legacyIDs = agentIDs.slice(0, 5);
  const mailboxIDs = new Set(agentIDs.slice(5));
  const manualIDs = new Set(['opencode', 'copilot']);
  let mailboxTimer;
  let inventory = null;
  let repaintRoles = () => {};
  let stateRevision = 0;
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
    queued: { label: '排队中', cls: 'idle', bot: 'idle', glyph: '◌' },
    running: { label: '运行中', cls: 'working', bot: 'working', glyph: '◐' },
    succeeded: { label: '已完成', cls: 'done', bot: 'done', glyph: '✓' },
    failed: { label: '失败', cls: 'error', bot: 'error', glyph: '✕' },
    timeout: { label: '超时', cls: 'error', bot: 'error', glyph: '!' },
    cancelled: { label: '已取消', cls: 'idle', bot: 'idle', glyph: '⊘' }
  };
  const TASK_GROUPS = [
    { id: 'active', label: '运行中', states: ['queued', 'running'], hint: '正在后台运行，自动刷新' },
    { id: 'attention', label: '需处理', states: ['failed', 'timeout'], hint: '失败或超时，需要你看一下' },
    { id: 'done', label: '已完成', states: ['succeeded', 'cancelled'], hint: '已结束的结果' }
  ];
  const TASK_CWD_KEY = 'orbit.taskCwd';
  const FLOW_GLYPH = {
    queued: '◌', delivering: '◐', delivered: '●', waiting: '○', replied: '✓', failed: '✕', cancelled: '⊘'
  };
  const OPEN_HINT = {
    'codex': { label: '在 Codex 中打开 ↗', title: '在 Codex 中打开这个会话' },
    'zcode': { label: '前置 ZCode ↗', title: '把 ZCode 窗口带到前台' },
    'minimax-code': { label: '前置 MiniMax Code ↗', title: '把 MiniMax Code 窗口带到前台' }
  };
  const OPEN_UNSUPPORTED = '该 Agent 暂不支持从 Orbit 跳转';
  const WB_FILTERS = ['latest', 'need', 'working', 'waiting', 'done', 'agents'];
  const WB_FILTER_LABEL = {
    latest: '最新', need: '需要你决定', working: '工作中',
    waiting: '等回复', done: '刚结束', agents: '有往来'
  };
  const WB_FILTER_EMPTY = {
    latest: '暂无对话记录。可在「接入与设置」查看本机 Agent 的接入方式。',
    need: '当前没有待审批请求。',
    working: '当前没有工作中的会话。',
    waiting: '当前没有等待回复的 Agent 往来。',
    done: '当前没有刚结束的会话。',
    agents: '还没有 Agent 之间的往来。Agent 通过 Orbit MCP 互发消息后，会按时间列在这里。'
  };
  const DETAIL_TABS = ['talk', 'flows', 'approvals'];
  const DETAIL_OPEN = {
    'codex': { title: '在 Codex 中打开这个会话' },
    'zcode': { title: '把 ZCode 窗口带到前台' },
    'minimax-code': { title: '把 MiniMax Code 窗口带到前台' }
  };
  const TAG_COLORS = ['red', 'blue', 'green', 'violet', 'cyan', 'gray'];
  const TAG_DEFAULT = {
    red: '待办', blue: '在办', green: '已归档', violet: '创作', cyan: '运维', gray: '参考'
  };
  const WB_READ_KEY = 'orbit.wbRead';
  const WB_MARKS_KEY = 'orbit.marks.v1';
  const WB_UI_KEY = 'orbit.ui.v1';
  const WB_GROUPS_KEY = 'orbit.groups.v1';
  const WB_LIST_STYLE_KEY = 'orbit.liststyle.v1';
  const WB_LIST_STYLES = ['detailed', 'concise'];
  const THEME_KEY = 'orbit.theme';
  const THEMES = { system: '跟随系统', dark: '暗夜', light: '日光', warm: '暖纸' };
  const EMPTY_TEXT = {
    approvals: '当前没有待审批请求',
    tasks: '暂无任务。选择「新建任务」后可在后台运行一次任务。',
    sessions: '暂无会话。请在「接入与设置」查看支持会话的本机 Agent。'
  };
  const MD_CLIP_LINES = 40;
  const TRANSCRIPT_PAGE = 24;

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
  let wbFilter = 'latest';
  let wbAutoSelected = false;
  let wbModel = null;
  let wbAgents = new Set();
  let wbTags = new Set();
  let wbQuery = '';
  let wbRead = loadReadState();
  let wbReadVersion = 0;
  let wbMarks = loadMarks();
  let wbUi = loadUiState();
  let wbClosedGroups = loadGroupsState();
  let wbListStyle = loadListStyle();
  let detailTab = 'talk';
  let detailInfoOpen = false;
  let markPop = null;
  let filterPopOpen = false;
  let wbSyncSelection = false;
  let wbLastNarrow = false;
  const detailMdOpen = new Set();
  let streamSig = '';
  let detail = null;
  const turnCache = new Map();
  const turnLoading = new Set();
  const transcriptOpen = new Set();
  const transcriptCache = new Map();
  const transcriptLoading = new Set();
  let taskGroupsReady = false;
  let taskFormOpen = false;
  let taskHighlightId = '';
  let taskGroupOpen = { active: true, attention: true, done: false };
  let themeChoice = 'system';
  const drafts = new Map();
  const busy = new Set();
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
    if ('hidden' in node) node.hidden = !!hidden;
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
    if (!resp.ok) {
      const err = new Error(data.error || ('请求失败 (' + resp.status + ')'));
      err.status = resp.status;
      throw err;
    }
    return data;
  }

  async function refresh() {
    const revision = stateRevision;
    try {
      const data = await api('/api/state');
      if (revision !== stateRevision) return;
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
    refreshHUD();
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

  function waitText(ts) {
    if (!ts) return '';
    const diff = Math.max(0, Date.now() - ts);
    if (diff < 60000) return '刚刚';
    if (diff < 3600000) return '等 ' + Math.floor(diff / 60000) + ' 分钟';
    if (diff < 86400000) return '等 ' + Math.floor(diff / 3600000) + ' 小时';
    return relTime(ts);
  }

  function isWorkingStatus(status) {
    return status === 'working' || status === 'waiting_approval';
  }

  function isDoneStatus(status) {
    return status === 'done' || status === 'error';
  }

  function sessionRecency(s) {
    return (s && (s.lastEventAt || s.updatedAt)) || 0;
  }

  function isNarrowLayout() {
    return !!(window.matchMedia && window.matchMedia('(max-width: 980px)').matches);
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

  function flowThreadStatus(m) {
    if (!m) return { key: 'delivered', label: '已送达', tone: 'ok', glyph: FLOW_GLYPH.delivered, cls: 'done' };
    const replies = Array.isArray(m.replies) ? m.replies : [];
    if (m.state === 'failed') return { key: 'failed', label: '发送失败', tone: 'err', glyph: FLOW_GLYPH.failed, cls: 'error', error: true };
    if (m.state === 'cancelled') return { key: 'cancelled', label: '已取消', tone: 'idle', glyph: FLOW_GLYPH.cancelled, cls: 'idle' };
    if (m.state === 'queued') return { key: 'queued', label: '排队中', tone: 'idle', glyph: FLOW_GLYPH.queued, cls: 'idle' };
    if (m.state === 'delivering') return { key: 'delivering', label: '发送中', tone: 'working', glyph: FLOW_GLYPH.delivering, cls: 'working' };
    if (replies.length > 0 || m.replied) {
      const first = replies[0];
      const dur = first && first.sentAtMs && m.sentAtMs ? first.sentAtMs - m.sentAtMs : 0;
      return {
        key: 'replied', label: dur > 0 ? ('已回复，用时 ' + rmDuration(dur)) : '已回复',
        tone: 'ok', glyph: FLOW_GLYPH.replied, cls: 'done', replied: true, expired: replies.length === 0
      };
    }
    if (m.asked) return { key: 'waiting', label: '等待回复', tone: 'wait', glyph: FLOW_GLYPH.waiting, cls: 'waiting_approval', waiting: true };
    return { key: 'delivered', label: '已送达', tone: 'ok', glyph: FLOW_GLYPH.delivered, cls: 'done' };
  }

  function taskSessionFor(agent, sid) {
    if (!sid || !state) return null;
    return (state.sessions || []).find(s => s.agent === agent && s.sessionId === sid) || null;
  }

  function userFlowStatus(status) {
    if (status === 'failed') return { key: 'failed', label: '发送失败', glyph: FLOW_GLYPH.failed, cls: 'error', tone: 'err' };
    if (status === 'delivering') return { key: 'delivering', label: '发送中', glyph: FLOW_GLYPH.delivering, cls: 'working', tone: 'working' };
    if (status === 'delivered') return { key: 'delivered', label: '已送达', glyph: FLOW_GLYPH.delivered, cls: 'done', tone: 'ok' };
    if (status === 'queued') return { key: 'queued', label: '排队中', glyph: FLOW_GLYPH.queued, cls: 'idle', tone: 'idle' };
    return {
      key: 'cancelled',
      label: MSG_STATUS[status] || status || '已发送',
      glyph: FLOW_GLYPH.cancelled, cls: 'idle', tone: 'idle'
    };
  }

  function flowThreadsFrom(agentMessages) {
    const list = [];
    const seen = new Set();
    for (const m of (agentMessages || [])) {
      if (!m || !m.id || m.replyTo) continue;
      if (seen.has(m.id)) continue;
      seen.add(m.id);
      list.push(m);
    }
    return list;
  }

  function rmDayStart(ts) {
    if (!ts) return 0;
    const d = new Date(ts);
    d.setHours(0, 0, 0, 0);
    return d.getTime();
  }

  function rmDayBucket(ts, now) {
    if (!ts) return 'earlier';
    const today = rmDayStart(now || Date.now());
    const day = rmDayStart(ts);
    if (day === today) return 'today';
    if (day === today - 86400000) return 'yesterday';
    return 'earlier';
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

  function installedIDs() {
    return inventory ? Array.from(inventory.keys()) : legacyIDs;
  }

  function hasMailbox(s) {
    return mailboxIDs.has(s.agent) && s.mailbox === true &&
      (s.mailboxUntil == null || (Number.isFinite(s.mailboxUntil) && s.mailboxUntil > Date.now()));
  }

  function canReply(session) {
    if (!session) return false;
    if (!legacyIDs.includes(session.agent)) return hasMailbox(session) && !!inventory?.has(session.agent);
    if (!inventory) return true;
    const client = inventory.get(session.agent);
    // Existing Codex sessions can also use the daemon's codex queue fallback.
    return !!client && (!!session.acpManaged || session.agent === 'codex' ||
      client.hooksInstalled === true && client.supportsHook);
  }

  // 状态会话保留在各自的接入卡片中，只有配对后才进入会话列表。
  function visibleState(next) {
    if (!Object.hasOwn(next, 'clients')) {
      inventory = null;
      const keys = new Set((next.sessions || []).filter(s => mailboxIDs.has(s.agent)).map(s => s.key));
      return {...next, sessions:(next.sessions || []).filter(s => !keys.has(s.key)),
        approvals:(next.approvals || []).filter(a => !mailboxIDs.has(a.agent) && !keys.has(a.sessionKey))};
    }
    inventory = new Map();
    const clients = Array.isArray(next.clients) ? next.clients : [];
    for (const id of agentIDs) {
      const client = clients.find(c => c?.agent === id && c.installed === true);
      if (!client) continue;
      const limited = !legacyIDs.includes(id);
      const supportsHook = !manualIDs.has(id) && client.supportsHook === true;
      const supportsMcp = !limited && client.supportsMcp === true;
      inventory.set(id, {...client, limited, supportsHook, supportsMcp,
        supportsBlock: !limited && client.supportsBlock === true,
        mcpInstalled: supportsMcp && client.mcpInstalled === true,
        statusSessions:[], pairedCount:0, pendingMail:0, count:0, activity:'idle'});
    }
    const priority = ['idle','done','working','error','waiting_approval'];
    const sessions = [];
    const byKey = new Map();
    for (const s of next.sessions || []) {
      const client = inventory.get(s.agent);
      if (!client) continue;
      client.count++;
      if (priority.indexOf(s.status) > priority.indexOf(client.activity)) client.activity = s.status;
      if (client.limited) {
        if (!s.key || !s.sessionId || s.sessionId === 'unknown') continue;
        client.statusSessions.push(s);
        if (hasMailbox(s)) {
          client.pairedCount++;
          client.pendingMail += s.inboxPending || 0;
          sessions.push(s);
        }
        continue;
      }
      sessions.push(s);
      // 审批只按原有五个客户端的会话查找。
      byKey.set(s.key, s);
    }
    const approvals = [];
    for (const approval of next.approvals || []) {
      const session = byKey.get(approval.sessionKey);
      if (!session || (approval.agent && approval.agent !== session.agent)) continue;
      const client = inventory.get(session.agent);
      const allowed = session.acpManaged || client.supportsBlock && client.supportsHook && client.hooksInstalled;
      approvals.push({...approval, agent:session.agent, resolvable:!!(allowed && approval.resolvable)});
    }
    for (const id of wbAgents) if (!inventory.has(id)) wbAgents.delete(id);
    return {...next, clients:Array.from(inventory.values()), sessions, approvals};
  }

  function applyState(next) {
    stateRevision++;
    clearTimeout(mailboxTimer);
    const snapshot = next;
    next = visibleState(next);
    // 即使没有新的状态事件，到期也立即收回发送入口。
    let expires = Infinity;
    for (const s of next.sessions || []) {
      if (mailboxIDs.has(s.agent) && Number.isFinite(s.mailboxUntil)) expires = Math.min(expires, s.mailboxUntil);
    }
    if (expires < Infinity) {
      const delay = Math.min(8 * 3600000, Math.max(0, expires - Date.now()));
      mailboxTimer = setTimeout(() => applyState(snapshot), delay);
    }
    const prev = state;
    if (prev) {
      const prevMsg = new Map((prev.messages || []).map(m => [m.id, m.status]));
      for (const m of (next.messages || [])) {
        if ((!m.status && !prevMsg.has(m.id)) || (m.status === 'delivered' && prevMsg.get(m.id) !== 'delivered')) triggerTalk(m.agent);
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
    repaintRoles();
    updateTaskAgents();
    ensureReadSeeded(next.sessions || []);
    if (selectedKey && !sessionByKey(selectedKey)) selectedKey = '';
    render();
  }

  /* ---------- render: Harness workbench (list + canvas, two states) ---------- */

  function loadReadState() {
    const empty = { seeded: false, map: {} };
    try {
      const raw = localStorage.getItem(WB_READ_KEY);
      if (!raw) return empty;
      const parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== 'object') return { seeded: true, map: {} };
      const map = {};
      const src = parsed.map && typeof parsed.map === 'object' ? parsed.map : parsed;
      for (const [k, v] of Object.entries(src)) {
        if (typeof v === 'number' && v > 0) map[k] = v;
      }
      return { seeded: true, map };
    } catch (err) {
      return empty;
    }
  }

  function saveReadState() {
    try {
      const entries = Object.entries(wbRead.map).sort((a, b) => b[1] - a[1]).slice(0, 600);
      const map = {};
      for (const [k, v] of entries) map[k] = v;
      wbRead.map = map;
      localStorage.setItem(WB_READ_KEY, JSON.stringify({ seeded: true, map }));
    } catch (err) { /* ignore */ }
  }

  function ensureReadSeeded(sessions) {
    if (wbRead.seeded) return;
    wbRead.seeded = true;
    const now = Date.now();
    for (const s of (sessions || [])) {
      if (!s || !s.key) continue;
      wbRead.map[s.key] = Math.max(wbRead.map[s.key] || 0, now);
    }
    wbReadVersion++;
    saveReadState();
  }

  function markRead(key, ts) {
    if (!key) return false;
    const t = ts || Date.now();
    if ((wbRead.map[key] || 0) >= t) return false;
    wbRead.map[key] = t;
    wbReadVersion++;
    saveReadState();
    return true;
  }

  function markAllRead() {
    const now = Date.now();
    const sessions = (state && state.sessions) || [];
    let changed = false;
    for (const s of sessions) {
      if (!s || !s.key) continue;
      if ((wbRead.map[s.key] || 0) < now) {
        wbRead.map[s.key] = now;
        changed = true;
      }
    }
    if (changed) {
      wbReadVersion++;
      saveReadState();
    }
    render();
  }

  /* ---------- marks / ui preferences (localStorage) ---------- */

  function loadMarks() {
    try {
      const raw = localStorage.getItem(WB_MARKS_KEY);
      if (!raw) return {};
      const parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
      const out = {};
      for (const [k, v] of Object.entries(parsed)) {
        if (!k || !v || typeof v !== 'object') continue;
        const color = TAG_COLORS.includes(v.color) ? v.color : '';
        const label = (color && typeof v.label === 'string') ? v.label.trim().slice(0, 6) : '';
        const pinnedAt = (typeof v.pinnedAt === 'number' && v.pinnedAt > 0) ? v.pinnedAt : 0;
        if (!color && !pinnedAt) continue;
        out[k] = { color, label: color ? label : '', pinnedAt };
      }
      return out;
    } catch (err) {
      return {};
    }
  }

  function saveMarks() {
    try { localStorage.setItem(WB_MARKS_KEY, JSON.stringify(wbMarks)); } catch (err) { /* ignore */ }
  }

  function loadUiState() {
    const def = { listCollapsed: false };
    try {
      const raw = localStorage.getItem(WB_UI_KEY);
      if (!raw) return def;
      const parsed = JSON.parse(raw);
      return { listCollapsed: !!(parsed && parsed.listCollapsed) };
    } catch (err) {
      return def;
    }
  }

  function saveUiState() {
    try { localStorage.setItem(WB_UI_KEY, JSON.stringify({ listCollapsed: !!wbUi.listCollapsed })); } catch (err) { /* ignore */ }
  }

  function loadGroupsState() {
    try {
      const raw = localStorage.getItem(WB_GROUPS_KEY);
      const parsed = JSON.parse(raw);
      if (!Array.isArray(parsed)) return new Set();
      return new Set(parsed.filter(v => typeof v === 'string' && v));
    } catch (err) {
      return new Set();
    }
  }

  function saveGroupsState() {
    try {
      const list = Array.from(wbClosedGroups).sort();
      localStorage.setItem(WB_GROUPS_KEY, JSON.stringify(list));
    } catch (err) { /* ignore */ }
  }

  function toggleListGroup(id) {
    if (!id) return;
    if (wbClosedGroups.has(id)) wbClosedGroups.delete(id);
    else wbClosedGroups.add(id);
    saveGroupsState();
    if (state) render();
  }

  function loadListStyle() {
    try {
      const raw = localStorage.getItem(WB_LIST_STYLE_KEY);
      return WB_LIST_STYLES.includes(raw) ? raw : 'detailed';
    } catch (err) {
      return 'detailed';
    }
  }

  function saveListStyle() {
    try { localStorage.setItem(WB_LIST_STYLE_KEY, wbListStyle); } catch (err) { /* ignore */ }
  }

  function setListStyle(style) {
    if (!WB_LIST_STYLES.includes(style) || wbListStyle === style) return;
    wbListStyle = style;
    saveListStyle();
    if (state) render();
  }

  function projectInfo(cwd) {
    const raw = String(cwd == null ? '' : cwd).trim().replace(/[\\/]+$/, '');
    if (!raw) return { name: '', path: '' };
    const parts = raw.split(/[\\/]+/).filter(Boolean);
    let base = parts.length ? parts[parts.length - 1] : raw;
    if (/^[A-Za-z]:$/.test(raw)) return { name: raw + '\\', path: raw + '\\' };
    const generic = /^(app|src|dist|bin|build|cmd|internal|pkg|web|tmp|temp|project|workspace)$/i;
    if (generic.test(base) && parts.length >= 2) {
      const parent = parts[parts.length - 2];
      if (parent && parent.length <= 18) base = parent + '/' + base;
    }
    return { name: base, path: raw };
  }

  function markEntry(key) {
    if (!key) return null;
    if (!Object.prototype.hasOwnProperty.call(wbMarks, key)) return null;
    return wbMarks[key] || null;
  }

  function markColorOf(key) {
    const m = markEntry(key);
    return (m && TAG_COLORS.includes(m.color)) ? m.color : '';
  }

  function markLabelOf(key) {
    const m = markEntry(key);
    if (!m || !TAG_COLORS.includes(m.color)) return '';
    return (m.label && m.label.trim()) ? m.label.trim() : (TAG_DEFAULT[m.color] || m.color);
  }

  function setMarkColor(key, color) {
    if (!key || !TAG_COLORS.includes(color)) return;
    const cur = markEntry(key) || { color: '', label: '', pinnedAt: 0 };
    if (cur.color === color) {
      if (cur.pinnedAt > 0) wbMarks[key] = { color: '', label: '', pinnedAt: cur.pinnedAt };
      else delete wbMarks[key];
    } else {
      let label = '';
      if (cur.color && cur.label && cur.label !== TAG_DEFAULT[cur.color]) label = cur.label;
      wbMarks[key] = { color, label, pinnedAt: cur.pinnedAt || 0 };
    }
    saveMarks();
    if (state) render();
  }

  function setMarkLabel(key, text) {
    if (!key) return;
    const cur = markEntry(key);
    if (!cur || !TAG_COLORS.includes(cur.color)) return;
    const raw = String(text == null ? '' : text).trim().slice(0, 6);
    const clean = raw === TAG_DEFAULT[cur.color] ? '' : raw;
    if (cur.label === clean) return;
    wbMarks[key] = { color: cur.color, label: clean, pinnedAt: cur.pinnedAt || 0 };
    saveMarks();
    if (state) render();
  }

  function clearMarkColor(key) {
    if (!key) return;
    const cur = markEntry(key);
    if (!cur) return;
    if (cur.pinnedAt > 0) wbMarks[key] = { color: '', label: '', pinnedAt: cur.pinnedAt };
    else delete wbMarks[key];
    saveMarks();
    if (state) render();
  }

  function togglePin(key) {
    if (!key) return;
    const cur = markEntry(key) || { color: '', label: '', pinnedAt: 0 };
    const pinnedAt = cur.pinnedAt > 0 ? 0 : Date.now();
    if (!cur.color && !pinnedAt) delete wbMarks[key];
    else wbMarks[key] = { color: cur.color || '', label: cur.label || '', pinnedAt };
    saveMarks();
    if (state) render();
  }

  /* ---------- thread helpers (shared by list + detail + flows tab) ---------- */

  function normalizeReplyFromRoot(threadId, r) {
    return {
      id: r.id || '',
      threadId: threadId,
      fromKey: r.fromKey || '',
      fromAgent: r.fromAgent || '',
      fromSessionId: r.fromSessionId || '',
      fromTitle: r.fromTitle || '',
      text: r.text || '',
      sentAtMs: r.sentAtMs || 0,
      read: !!r.read,
      autoDelivered: !!r.autoDelivered,
      autoPending: !!r.autoPending,
      deliveryMessageId: r.deliveryMessageId || '',
      fromRoot: true
    };
  }

  function normalizeReplyFromMessage(m) {
    return {
      id: m.id || '',
      threadId: m.replyTo || '',
      fromKey: m.fromKey || '',
      fromAgent: m.fromAgent || '',
      fromSessionId: m.fromSessionId || '',
      fromTitle: m.fromTitle || '',
      text: m.text || '',
      sentAtMs: m.sentAtMs || 0,
      read: false,
      autoDelivered: false,
      autoPending: false,
      deliveryMessageId: m.deliveryMessageId || '',
      fromRoot: false
    };
  }

  function mergeThreadReplies(root, replyByParent) {
    const merged = [];
    const seen = new Set();
    for (const r of (root.replies || [])) {
      if (!r || !r.id || seen.has(r.id)) continue;
      seen.add(r.id);
      merged.push(normalizeReplyFromRoot(root.id, r));
    }
    for (const rm of (replyByParent.get(root.id) || [])) {
      if (!rm) continue;
      if (rm.id && seen.has(rm.id)) continue;
      if (rm.id) seen.add(rm.id);
      merged.push(normalizeReplyFromMessage(rm));
    }
    merged.sort((a, b) => (a.sentAtMs || 0) - (b.sentAtMs || 0) || String(a.id).localeCompare(String(b.id)));
    return merged;
  }

  function makeThread(m, replies, orphan) {
    const t = Object.assign({}, m, { allReplies: replies, orphan: !!orphan });
    t.replies = replies;
    t.status = flowThreadStatus(t);
    let ts = t.sentAtMs || 0;
    for (const r of replies) {
      if ((r.sentAtMs || 0) > ts) ts = r.sentAtMs;
    }
    t.ts = ts;
    return t;
  }

  function buildThreads(agentMessages, agentReplies) {
    const replyByParent = new Map();
    for (const r of (agentReplies || [])) {
      if (!r || !r.replyTo) continue;
      if (!replyByParent.has(r.replyTo)) replyByParent.set(r.replyTo, []);
      replyByParent.get(r.replyTo).push(r);
    }
    const threads = [];
    const seenRoot = new Set();
    const knownIds = new Set();
    for (const m of (agentMessages || [])) {
      if (!m || !m.id || m.replyTo) continue;
      if (seenRoot.has(m.id)) continue;
      seenRoot.add(m.id);
      knownIds.add(m.id);
      threads.push(makeThread(m, mergeThreadReplies(m, replyByParent), false));
    }
    const orphanMap = new Map();
    for (const r of (agentReplies || [])) {
      if (!r || !r.id || !r.replyTo || knownIds.has(r.replyTo)) continue;
      if (!orphanMap.has(r.replyTo)) orphanMap.set(r.replyTo, []);
      orphanMap.get(r.replyTo).push(r);
    }
    for (const [pid, list] of orphanMap) {
      list.sort((a, b) => (a.sentAtMs || 0) - (b.sentAtMs || 0));
      const first = list[0];
      const root = {
        id: pid,
        fromKey: first.toKey || '',
        fromAgent: first.toAgent || '',
        fromSessionId: first.toSessionId || '',
        fromTitle: first.toTitle || '',
        toKey: first.fromKey || '',
        toAgent: first.fromAgent || '',
        toSessionId: first.fromSessionId || '',
        toTitle: first.fromTitle || '',
        text: '',
        sentAtMs: first.sentAtMs || 0,
        state: 'delivered',
        asked: true,
        replied: true,
        orphan: true
      };
      const replies = list.map(normalizeReplyFromMessage)
        .sort((a, b) => (a.sentAtMs || 0) - (b.sentAtMs || 0));
      threads.push(makeThread(root, replies, true));
    }
    return threads;
  }

  function flowPillInfo(t) {
    const st = t.status || flowThreadStatus(t);
    switch (st.key) {
      case 'failed':
        return { cls: 'error', label: '发送失败', title: t.reason || '发送失败' };
      case 'cancelled':
        return { cls: 'idle', label: '已取消', title: t.reason || '已取消' };
      case 'queued':
        return { cls: 'waiting_approval', label: '排队中', title: '排队中' };
      case 'delivering':
        return { cls: 'waiting_approval', label: '发送中', title: '发送中' };
      case 'waiting':
        return { cls: 'waiting_approval', label: '等回复', title: '等待 ' + agentName(t.toAgent) + ' 回复' };
      case 'replied':
        return { cls: 'done', label: '已回复', title: st.label || '已回复' };
      default:
        return { cls: 'done', label: '已送达', title: '已送达' };
    }
  }

  function flowWaitLabel(ts) {
    const w = waitText(ts);
    if (!w) return '';
    return w === '刚刚' ? '刚发出' : w;
  }

  function daySepLabel(ts, now) {
    if (!ts) return '';
    const bucket = rmDayBucket(ts, now);
    if (bucket === 'today') return '今天';
    if (bucket === 'yesterday') return '昨天';
    const d = new Date(ts);
    const n = new Date(now || Date.now());
    const md = (d.getMonth() + 1) + '/' + d.getDate();
    return d.getFullYear() === n.getFullYear() ? md : (d.getFullYear() + '/' + md);
  }

  function rowTime(ts) {
    if (!ts) return '';
    const now = Date.now();
    if (rmDayBucket(ts, now) === 'today') return rmClock(ts);
    const d = new Date(ts);
    const md = (d.getMonth() + 1) + '/' + d.getDate();
    const n = new Date(now);
    return d.getFullYear() === n.getFullYear() ? md : (d.getFullYear() + '/' + md);
  }

  function updateTaskLink(running, attention) {
    const link = $('wb-task-link');
    if (!link) return;
    setText(link, '任务 ' + running + ' 运行中 · ' + attention + ' 需处理 →');
    link.title = '打开任务页';
  }

  function updateTaskLinkFromTasks() {
    let running = 0, attention = 0;
    for (const t of visibleTasks()) {
      if (t.state === 'queued' || t.state === 'running') running++;
      else if (t.state === 'failed' || t.state === 'timeout') attention++;
    }
    updateTaskLink(running, attention);
  }

  /* ---------- workbench model: one entry per session ---------- */

  function isRuntimeNoticeText(text) {
    const s = String(text == null ? '' : text).trim();
    if (!s.startsWith('<background-task-finished>')) return false;
    const lower = s.toLowerCase();
    if (!lower.includes('local background tasks have finished in this conversation.')) return false;
    if (/<\/background-task-finished>$/.test(lower)) return true;
    return !lower.includes('</background-task-finished>') && s.endsWith('…');
  }

  function turnsForKey(key, turnsByKey) {
    const snap = turnsByKey.get(key) || [];
    const cached = turnCache.get(key);
    const rev = (state && state.turnsRev) || 0;
    let list;
    if (!cached || !Array.isArray(cached.turns) || !cached.turns.length || cached.rev < rev) {
      list = snap;
    } else {
      const map = new Map(snap.map(t => [t.id, t]));
      for (const t of cached.turns) {
        if (t && t.id) map.set(t.id, t);
      }
      list = Array.from(map.values()).sort((a, b) => (a.at || 0) - (b.at || 0));
    }
    return list.filter(t => !(t && t.role === 'user' && isRuntimeNoticeText(t.text)));
  }

  function buildWorkbenchModel() {
    const sessions = (state && state.sessions) || [];
    const approvals = (state && state.approvals) || [];
    const turns = (state && state.turns) || [];
    const sessMap = new Map(sessions.map(s => [s.key, s]));
    const threads = buildThreads((state && state.agentMessages) || [], (state && state.agentReplies) || []);
    const threadById = new Map(threads.map(t => [t.id, t]));

    const approvalsByKey = new Map();
    for (const a of approvals) {
      if (!a || !a.id || !a.sessionKey || !sessMap.has(a.sessionKey)) continue;
      if (!approvalsByKey.has(a.sessionKey)) approvalsByKey.set(a.sessionKey, []);
      approvalsByKey.get(a.sessionKey).push(a);
    }
    for (const list of approvalsByKey.values()) list.sort((a, b) => (a.createdAt || 0) - (b.createdAt || 0));

    const threadsByKey = new Map();
    for (const t of threads) {
      const keys = new Set();
      if (t.fromKey && sessMap.has(t.fromKey)) keys.add(t.fromKey);
      if (t.toKey && sessMap.has(t.toKey)) keys.add(t.toKey);
      for (const r of (t.allReplies || [])) {
        if (r.fromKey && sessMap.has(r.fromKey)) keys.add(r.fromKey);
      }
      for (const k of keys) {
        if (!threadsByKey.has(k)) threadsByKey.set(k, []);
        threadsByKey.get(k).push(t);
      }
    }

    const turnsByKey = new Map();
    for (const t of turns) {
      if (!t || !t.id || !t.sessionKey || !sessMap.has(t.sessionKey)) continue;
      if (!turnsByKey.has(t.sessionKey)) turnsByKey.set(t.sessionKey, []);
      turnsByKey.get(t.sessionKey).push(t);
    }

    const entries = [];
    for (const s of sessions) {
      if (!s || !s.key) continue;
      const key = s.key;
      const myTurns = turnsForKey(key, turnsByKey);
      const apprs = approvalsByKey.get(key) || [];
      const myThreads = threadsByKey.get(key) || [];
      const m = markEntry(key);
      const color = (m && TAG_COLORS.includes(m.color)) ? m.color : '';
      const tagLabel = color ? ((m.label && m.label.trim()) ? m.label.trim() : TAG_DEFAULT[color]) : '';

      // recency + whether the latest activity came from the user
      let candidateTs = Math.max(s.lastEventAt || 0, s.updatedAt || 0);
      let candidateUser = s.lastEvent === 'UserPromptSubmit';
      for (const t of myTurns) {
        const at = t.at || 0;
        const isUser = t.role === 'user';
        if (at > candidateTs || (at === candidateTs && !isUser && candidateUser)) {
          candidateTs = at;
          candidateUser = isUser;
        }
      }
      for (const t of myThreads) {
        const reqTs = t.sentAtMs || 0;
        if (reqTs > candidateTs || (reqTs === candidateTs && candidateUser)) {
          candidateTs = reqTs;
          candidateUser = false;
        }
        for (const r of (t.allReplies || [])) {
          const rt = r.sentAtMs || 0;
          if (rt > candidateTs || (rt === candidateTs && candidateUser)) {
            candidateTs = rt;
            candidateUser = false;
          }
        }
      }
      for (const a of apprs) {
        const at = a.createdAt || 0;
        if (at > candidateTs || (at === candidateTs && candidateUser)) {
          candidateTs = at;
          candidateUser = false;
        }
      }
      const ts = candidateTs;

      // preview: latest non-user content, prefix by running tool
      let previewText = '';
      let previewTrunc = false;
      let latestAt = -1;
      for (const t of myTurns) {
        if (t.role === 'user') continue;
        const at = t.at || 0;
        if (at >= latestAt) {
          latestAt = at;
          previewText = t.text || '';
          previewTrunc = !!t.truncated;
        }
      }
      const rawLastMessage = (s.lastMessage || '').trim();
      const lastMessage = isRuntimeNoticeText(rawLastMessage) ? '' : rawLastMessage;
      if (!previewText) {
        if (lastMessage) { previewText = lastMessage; previewTrunc = false; }
      }
      const previewTool = (s.status === 'working' && s.currentTool) ? s.currentTool : '';

      const hasWaiting = myThreads.some((t) => {
        const st = t.status || flowThreadStatus(t);
        return st.key === 'waiting';
      });
      const unread = (key !== selectedKey) && (ts > (wbRead.map[key] || 0)) && !candidateUser;
      const pinnedAt = (m && m.pinnedAt > 0) ? m.pinnedAt : 0;

      // haystack for search
      const proj = projectInfo(s.cwd);
      const parts = [sessionLabel(s), s.title || '', s.appTitle || '', agentName(s.agent), s.agent || '',
        s.model || '', s.sessionId || '', lastMessage, s.cwd || '', proj.name || '', tagLabel];
      for (const t of myTurns) parts.push(t.text || '');
      for (const t of myThreads) {
        parts.push(agentName(t.fromAgent), t.fromAgent || '', agentName(t.toAgent), t.toAgent || '',
          t.fromTitle || '', t.toTitle || '', t.text || '', t.reason || '');
        for (const r of (t.allReplies || [])) {
          parts.push(r.text || '', r.fromTitle || '', agentName(r.fromAgent));
        }
      }
      for (const a of apprs) {
        parts.push(agentName(a.agent), a.agent || '', a.toolName || '', a.description || '', formatInput(a.toolInput) || '');
      }

      entries.push({
        key,
        session: s,
        agent: s.agent || 'unknown',
        status: s.status || 'idle',
        ts,
        markColor: color,
        tagLabel,
        pinnedAt,
        unread,
        approvals: apprs,
        allExternal: apprs.length > 0 && apprs.every(a => !a.resolvable),
        flows: myThreads,
        flowCount: myThreads.length,
        hasWaiting,
        turnCount: myTurns.length,
        projectName: proj.name,
        projectPath: proj.path,
        preview: { tool: previewTool, text: previewText, truncated: previewTrunc },
        hay: parts.join('\n').toLowerCase()
      });
    }

    entries.sort((a, b) => {
      const pa = a.pinnedAt ? 1 : 0;
      const pb = b.pinnedAt ? 1 : 0;
      if (pa !== pb) return pb - pa;
      if (a.pinnedAt && b.pinnedAt && a.pinnedAt !== b.pinnedAt) return b.pinnedAt - a.pinnedAt;
      if (b.ts !== a.ts) return b.ts - a.ts;
      return String(a.key).localeCompare(String(b.key));
    });
    const entryByKey = new Map(entries.map(e => [e.key, e]));

    const tagCounts = {};
    for (const c of TAG_COLORS) tagCounts[c] = 0;
    for (const e of entries) {
      if (e.markColor) tagCounts[e.markColor] = (tagCounts[e.markColor] || 0) + 1;
    }

    const order = new Map();
    ((state && state.clients) || []).forEach((c, i) => order.set(c.agent, i));
    const agentMap = new Map();
    for (const e of entries) {
      const ag = e.agent || 'unknown';
      if (!agentMap.has(ag)) agentMap.set(ag, { agent: ag, count: 0 });
      agentMap.get(ag).count++;
    }
    const agents = Array.from(agentMap.values()).sort((a, b) => {
      const ia = order.has(a.agent) ? order.get(a.agent) : Number.MAX_SAFE_INTEGER;
      const ib = order.has(b.agent) ? order.get(b.agent) : Number.MAX_SAFE_INTEGER;
      if (ia !== ib) return ia - ib;
      return agentName(a.agent).localeCompare(agentName(b.agent), 'zh-CN');
    });

    // state counts: session counts under current tag/agent/search filters
    const pre = entries.filter(e => entryMatchesAux(e, wbAgents, wbTags, wbQuery));
    const stateCounts = {};
    for (const f of WB_FILTERS) stateCounts[f] = pre.filter(e => entryMatchesState(e, f)).length;

    return {
      sessions,
      sessionCount: sessions.length,
      approvals,
      approvalCount: approvals.length,
      runningCount: sessions.filter(s => s && s.status === 'working').length,
      turns,
      threads,
      threadById,
      sessMap,
      entries,
      entryByKey,
      agents,
      stateCounts,
      tagCounts
    };
  }

  function entryMatchesState(e, f) {
    if (f === 'latest') return true;
    if (f === 'need') return e.approvals.length > 0;
    if (f === 'working') return e.status === 'working';
    if (f === 'waiting') return e.hasWaiting;
    if (f === 'done') return e.status === 'done';
    if (f === 'agents') return e.flowCount > 0;
    return true;
  }

  function entryMatchesAux(e, agents, tags, query) {
    if (agents && agents.size && !agents.has(e.agent || 'unknown')) return false;
    if (tags && tags.size && (!e.markColor || !tags.has(e.markColor))) return false;
    const q = String(query || '').trim().toLowerCase();
    if (q && e.hay.indexOf(q) === -1) return false;
    return true;
  }

  function entryMatchesFilters(e, f, agents, tags, query) {
    return entryMatchesState(e, f) && entryMatchesAux(e, agents, tags, query);
  }

  function pickDefaultSession(model) {
    if (!model || !model.entries.length) return '';
    const list = model.entries.filter(e => entryMatchesFilters(e, wbFilter, wbAgents, wbTags, wbQuery));
    if (list.length) return list[0].key;
    return model.entries[0].key;
  }

  function statusDisplay(status) {
    switch (status) {
      case 'working': return { cls: 'working', label: '工作中' };
      case 'waiting_approval': return { cls: 'waiting_approval', label: '需要你决定' };
      case 'done': return { cls: 'done', label: '刚结束' };
      case 'error': return { cls: 'error', label: '出错' };
      case 'idle': return { cls: 'idle', label: '空闲' };
      default: return { cls: 'idle', label: status || '未知' };
    }
  }

  /* ---------- popovers (filter / mark) ---------- */

  function placePop(node, view, anchorEl, point, opts) {
    if (!node || !view) return;
    const belowOnly = !!(opts && opts.belowOnly);
    node.style.left = '0px';
    node.style.top = '0px';
    const w = node.offsetWidth;
    const h = node.offsetHeight;
    const vr = view.getBoundingClientRect();
    let left = 8;
    let top = 8;
    if (point) {
      left = point.x - vr.left;
      top = point.y - vr.top;
    } else if (anchorEl && anchorEl.isConnected) {
      const ar = anchorEl.getBoundingClientRect();
      left = ar.left - vr.left;
      top = ar.bottom - vr.top + 6;
      if (!belowOnly && top + h > vr.height - 8) top = ar.top - vr.top - h - 6;
    }
    left = Math.max(8, Math.min(left, Math.max(8, vr.width - w - 8)));
    top = Math.max(8, Math.min(top, Math.max(8, vr.height - h - 8)));
    node.style.left = Math.round(left) + 'px';
    node.style.top = Math.round(top) + 'px';
  }

  function closeMarkPop() {
    if (!markPop) return;
    markPop = null;
    const node = $('wb-mark-pop');
    if (node) node.classList.add('hidden');
    const btn = detail && detail.markBtn;
    if (btn) btn.setAttribute('aria-expanded', 'false');
  }

  function closeFilterPop() {
    if (!filterPopOpen) return;
    filterPopOpen = false;
    const node = $('wb-filter-pop');
    if (node) node.classList.add('hidden');
    const btn = $('wb-filter-btn');
    if (btn) btn.setAttribute('aria-expanded', 'false');
  }

  function closePops() {
    closeMarkPop();
    closeFilterPop();
  }

  function openMarkPop(key, opts) {
    if (!key) return;
    closeFilterPop();
    const anchor = (opts && opts.anchor) ? opts.anchor : null;
    const toggle = !!(opts && opts.toggle);
    let point = (opts && opts.point) ? opts.point : null;
    if (markPop && markPop.key === key && toggle) {
      closeMarkPop();
      return;
    }
    if (!point && anchor && anchor.getBoundingClientRect) {
      const ar = anchor.getBoundingClientRect();
      point = { x: ar.left, y: ar.bottom + 6 };
    }
    markPop = { key, anchor, point };
    if (state) render();
  }

  function ensureMarkPop() {
    const node = $('wb-mark-pop');
    if (!node) return null;
    if (node._refs) return node._refs;
    const title = el('h4', { class: 'mark-title' });
    const swWrap = el('div', { class: 'swatches', role: 'group', 'aria-label': '标记颜色' });
    const swatches = [];
    for (const c of TAG_COLORS) {
      const btn = el('button', {
        class: 'swatch c-' + c, type: 'button', dataset: { markColor: c },
        title: TAG_DEFAULT[c] + ' · 快捷键 ' + (TAG_COLORS.indexOf(c) + 1),
        'aria-label': '标记为 ' + TAG_DEFAULT[c], 'aria-pressed': 'false'
      });
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        if (markPop) setMarkColor(markPop.key, c);
      });
      swatches.push(btn);
      swWrap.append(btn);
    }
    const input = el('input', { type: 'text', maxlength: '6', autocomplete: 'off', 'aria-label': '标签文字（最多 6 字）' });
    input.addEventListener('input', () => {
      if (markPop) setMarkLabel(markPop.key, input.value);
    });
    input.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') { e.preventDefault(); input.blur(); }
    });
    const field = el('label', { class: 'field' }, input);
    const clearBtn = el('button', { class: 'link-btn', type: 'button', text: '清除标记' });
    clearBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      if (markPop) clearMarkColor(markPop.key);
    });
    const pinBtn = el('button', { class: 'link-btn', type: 'button', text: '置顶' });
    pinBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      if (markPop) togglePin(markPop.key);
    });
    const actions = el('div', { class: 'mark-actions' }, clearBtn, pinBtn);
    const hint = el('div', { class: 'mark-hint', text: '快捷键：1–6 上色 · 0 清除 · P 置顶' });
    node.replaceChildren(title, swWrap, field, actions, hint);
    node._refs = { title, swatches, input, field, clearBtn, pinBtn };
    return node._refs;
  }

  function renderMarkPop(model) {
    const node = $('wb-mark-pop');
    if (!node) return;
    if (!markPop || !model.sessMap.has(markPop.key)) {
      markPop = null;
      node.classList.add('hidden');
      if (detail && detail.markBtn) detail.markBtn.setAttribute('aria-expanded', 'false');
      return;
    }
    const refs = ensureMarkPop();
    if (!refs) return;
    const key = markPop.key;
    const s = model.sessMap.get(key);
    const m = markEntry(key);
    const color = (m && TAG_COLORS.includes(m.color)) ? m.color : '';
    const titleText = '标记 ' + sessionLabel(s);
    setText(refs.title, titleText);
    refs.title.title = titleText;
    for (const btn of refs.swatches) {
      const on = color === btn.dataset.markColor;
      btn.classList.toggle('is-on', on);
      btn.setAttribute('aria-pressed', on ? 'true' : 'false');
    }
    refs.input.disabled = !color;
    refs.field.classList.toggle('is-disabled', !color);
    refs.input.placeholder = color ? (TAG_DEFAULT[color] + '（≤6 字）') : '先选颜色再改文字';
    if (document.activeElement !== refs.input) {
      refs.input.value = (m && color && m.label) ? m.label : '';
    }
    refs.clearBtn.disabled = !color;
    setText(refs.pinBtn, (m && m.pinnedAt > 0) ? '取消置顶' : '置顶');
    node.classList.remove('hidden');
    placePop(node, $('view-workbench'), markPop.anchor, markPop.point);
  }

  function renderFilterPop(model) {
    const node = $('wb-filter-pop');
    const btn = $('wb-filter-btn');
    if (btn) btn.setAttribute('aria-expanded', filterPopOpen ? 'true' : 'false');
    if (!node) return;
    if (!filterPopOpen) {
      node.classList.add('hidden');
      return;
    }
    node.replaceChildren();
    node.append(el('h4', { text: '状态' }));
    for (const f of WB_FILTERS) {
      const on = wbFilter === f;
      node.append(el('button', {
        class: 'opt' + (on ? ' is-on' : ''), type: 'button', role: 'menuitemradio',
        dataset: { wbState: f }, 'aria-checked': on ? 'true' : 'false'
      }, el('span', { text: WB_FILTER_LABEL[f] }), el('span', { class: 'n', text: String(model.stateCounts[f] || 0) })));
    }
    node.append(el('div', { class: 'sep' }), el('h4', { text: '标签' }));
    for (const c of TAG_COLORS) {
      const on = wbTags.has(c);
      node.append(el('button', {
        class: 'opt' + (on ? ' is-on' : ''), type: 'button', role: 'menuitemcheckbox',
        dataset: { wbTag: c }, 'aria-checked': on ? 'true' : 'false'
      }, el('span', { class: 'swatch c-' + c }), el('span', { text: TAG_DEFAULT[c] }),
        el('span', { class: 'n', text: String(model.tagCounts[c] || 0) })));
    }
    if (model.agents.length) {
      node.append(el('div', { class: 'sep' }), el('h4', { text: 'Agent' }));
      for (const g of model.agents) {
        const on = wbAgents.has(g.agent);
        node.append(el('button', {
          class: 'opt' + (on ? ' is-on' : ''), type: 'button', role: 'menuitemcheckbox',
          dataset: { wbAgent: g.agent }, 'aria-checked': on ? 'true' : 'false'
        }, el('span', { text: agentName(g.agent) }), el('span', { class: 'n', text: String(g.count) })));
      }
    }
    node.append(el('div', { class: 'sep' }));
    node.append(el('div', { class: 'row' },
      el('button', { class: 'link-btn', type: 'button', dataset: { wbClear: '1' }, text: '清除筛选' }),
      el('span', { text: '· 可多选' })));
    node.classList.remove('hidden');
    node.style.maxHeight = '';
    const view = $('view-workbench');
    placePop(node, view, btn, null, { belowOnly: true });
    if (view) {
      const vr = view.getBoundingClientRect();
      const top = parseFloat(node.style.top) || 8;
      node.style.maxHeight = Math.max(160, Math.floor(vr.height - top - 10)) + 'px';
    }
  }

  /* ---------- list pane ---------- */

  function createSessionRow() {
    const row = el('article', { class: 'srow', tabindex: '0', role: 'button' });
    const avWrap = el('span', { class: 'av-wrap' });
    const botHost = el('span', { class: 'srow-bot' });
    avWrap.append(botHost);
    const title = el('span', { class: 'srow-title' });
    const pill = el('span', { class: 'pill srow-pill hidden' });
    const time = el('span', { class: 'srow-time' });
    const top = el('div', { class: 'srow-top' }, title, pill, time);
    const pv = el('div', { class: 'pv' });
    const meta = el('div', { class: 'srow-meta' });
    const main = el('div', { class: 'srow-main' }, top, pv, meta);
    row.append(avWrap, main);
    row._refs = { botHost, bot: null, botAgent: '', title, pill, time, pv, pvSig: '', meta, metaSig: '' };
    row.addEventListener('click', (e) => {
      if (e.target && e.target.closest && e.target.closest('.mark-btn')) return;
      if (row.dataset.key) selectSession(row.dataset.key);
    });
    row.addEventListener('keydown', (e) => {
      if (e.target !== row) return;
      if (e.key !== 'Enter' && e.key !== ' ') return;
      e.preventDefault();
      if (row.dataset.key) selectSession(row.dataset.key);
    });
    row.addEventListener('contextmenu', (e) => {
      if (!row.dataset.key) return;
      e.preventDefault();
      openMarkPop(row.dataset.key, { point: { x: e.clientX, y: e.clientY } });
    });
    return row;
  }

  function updateSessionRow(row, e, opts) {
    const r = row._refs;
    const showAgent = !!(opts && opts.showAgent);
    row.dataset.key = e.key;
    row.dataset.agent = e.agent || '';
    row.dataset.status = e.status || 'idle';
    const selected = selectedKey === e.key;
    row.className = 'srow' + (e.markColor ? ' c-' + e.markColor : '') +
      (selected ? ' is-selected' : '') + (e.unread ? ' is-unread' : '');
    row.setAttribute('aria-pressed', selected ? 'true' : 'false');

    const titleText = sessionLabel(e.session);
    setText(r.title, titleText);
    r.title.title = titleText;
    setText(r.time, rowTime(e.ts));
    r.time.title = exactTime(e.ts);

    const agent = e.agent || 'generic';
    if (r.botAgent !== agent) {
      r.botAgent = agent;
      r.bot = HudBot.create(agent, 'idle');
      r.botHost.replaceChildren(r.bot);
    }
    if (r.bot) HudBot.setState(r.bot, e.status || 'idle');

    const showPill = e.status === 'working' || e.status === 'waiting_approval' || e.status === 'done' || e.status === 'error';
    setHidden(r.pill, !showPill);
    if (showPill) {
      const sd = statusDisplay(e.status);
      r.pill.className = 'pill srow-pill ' + sd.cls;
      setText(r.pill, sd.label);
    }

    const pvSig = (e.preview.tool || '') + '|' + (e.preview.text || '') + '|' + (e.preview.truncated ? '1' : '0');
    if (pvSig !== r.pvSig) {
      r.pvSig = pvSig;
      const hasTool = !!e.preview.tool;
      const hasText = !!(e.preview.text && e.preview.text.trim());
      setHidden(r.pv, !hasTool && !hasText);
      if (hasTool || hasText) {
        r.pv.replaceChildren();
        if (hasTool) {
          r.pv.append(document.createTextNode('正在执行 '));
          r.pv.append(el('code', { text: e.preview.tool }));
          if (hasText) r.pv.append(document.createTextNode(' · '));
        }
        if (hasText) appendPreviewMd(r.pv, e.preview.text);
        if (e.preview.truncated && hasText) r.pv.append(document.createTextNode('…'));
      }
    }

    const tag = e.tagLabel;
    const metaKey = [e.markColor, tag, e.agent, showAgent ? '1' : '0', e.projectName || '', e.projectPath || '',
      e.turnCount, e.approvals.length, e.allExternal ? '1' : '0',
      e.flowCount, e.pinnedAt ? '1' : '0', titleText].join('|');
    if (metaKey !== r.metaSig) {
      r.metaSig = metaKey;
      r.meta.replaceChildren();
      if (tag && e.markColor) {
        r.meta.append(el('span', { class: 'tag c-' + e.markColor, text: tag, title: '标签：' + tag }));
      }
      if (showAgent) {
        r.meta.append(el('span', { class: 'srow-agent', text: agentName(e.agent), title: agentName(e.agent) }));
      }
      if (mailboxIDs.has(e.agent)) r.meta.append(el('span', { class: 'flag x', text: '收件箱已配对' }));
      if (e.projectName) {
        const proj = el('span', { class: 'srow-proj', title: '项目：' + (e.projectPath || e.projectName) });
        proj.append(el('span', { class: 'srow-proj-glyph', 'aria-hidden': 'true', text: '▸' }),
          el('span', { class: 'srow-proj-name', text: e.projectName }));
        r.meta.append(proj);
      }
      if (e.turnCount > 0) {
        r.meta.append(el('span', {
          class: 'srow-turns', text: '轮次 ' + e.turnCount,
          title: '有 ' + e.turnCount + ' 条对话记录'
        }));
      }
      if (e.approvals.length > 0) {
        const label = (e.allExternal ? '外部审批 ' : '审批 ') + e.approvals.length;
        r.meta.append(el('span', {
          class: 'flag warn', text: '⚑ ' + label,
          title: '这个会话有 ' + e.approvals.length + ' 条待审批请求' + (e.allExternal ? '（外部审批只读）' : '')
        }));
      }
      if (e.flowCount > 0) {
        r.meta.append(el('span', {
          class: 'flag x', text: '⇄ 往来 ' + e.flowCount,
          title: '与其它会话有 ' + e.flowCount + ' 条交互记录'
        }));
      }
      if (e.pinnedAt > 0) {
        r.meta.append(el('span', { class: 'flag pin', text: '置顶', title: '已置顶' }));
      }
      const markBtn = el('button', { class: 'mark-btn', type: 'button', text: '◆ 标记', title: '给这个会话设置颜色、标签或置顶' });
      markBtn.setAttribute('aria-label', '标记会话：' + titleText);
      markBtn.addEventListener('click', (ev) => {
        ev.stopPropagation();
        const key = row.dataset.key || '';
        if (key) openMarkPop(key, { anchor: markBtn, toggle: true });
      });
      r.meta.append(markBtn);
    }
    row.setAttribute('aria-label', titleText + '，' + agentName(e.agent) +
      (e.projectName ? '，项目 ' + e.projectName : '') + '，' +
      (e.unread ? '未读，' : '') + '点击查看会话对话');
  }

  function renderListHead(model, entries, unread) {
    const narrow = isNarrowLayout();
    const filterCount = (wbFilter !== 'latest' ? 1 : 0) + wbTags.size + wbAgents.size;
    const filterBtn = $('wb-filter-btn');
    if (filterBtn) {
      const active = filterCount > 0;
      setText(filterBtn, active ? ('筛选 ' + filterCount + ' ▾') : '筛选 ▾');
      filterBtn.classList.toggle('is-active', active);
      filterBtn.setAttribute('aria-expanded', filterPopOpen ? 'true' : 'false');
      filterBtn.title = active ? '当前已应用筛选（点击展开）' : '按状态、标签或 Agent 筛选会话';
    }
    const hideBtn = $('wb-hide-btn');
    if (hideBtn) {
      setText(hideBtn, '⇤ 隐藏');
      hideBtn.setAttribute('aria-label', '隐藏会话列表');
      hideBtn.title = '隐藏会话列表（主区变为完整画布）';
    }
    const styleSeg = $('wb-style-seg');
    if (styleSeg) {
      for (const btn of styleSeg.querySelectorAll('[data-list-style]')) {
        const on = btn.dataset.listStyle === wbListStyle;
        btn.classList.toggle('is-active', on);
        btn.setAttribute('aria-pressed', on ? 'true' : 'false');
      }
    }
    setText($('wb-list-count'), String(entries.length));
    const countEl = $('wb-list-count');
    if (countEl) countEl.title = '当前显示 ' + entries.length + ' / 共 ' + model.sessionCount + ' 个会话';
    const hint = $('wb-list-hint');
    if (hint) {
      const bits = [WB_FILTER_LABEL[wbFilter] || '最新'];
      if (wbTags.size) bits.push('标签 ' + wbTags.size);
      if (wbAgents.size) bits.push('Agent ' + wbAgents.size);
      if (unread > 0) bits.push(unread + ' 条未读');
      const hintText = bits.join(' · ');
      setText(hint, hintText);
      hint.title = hintText;
    }
    const markBtn = $('wb-mark-read');
    const showMark = unread > 0 && !narrow;
    setHidden(markBtn, !showMark);
    const search = $('wb-search-input');
    if (search && document.activeElement !== search && search.value !== wbQuery) search.value = wbQuery;
  }

  function createListSection() {
    const sec = el('section', { class: 'agroup' });
    const head = el('button', { class: 'agroup-head', type: 'button' });
    const iconHost = el('span', { class: 'agroup-icon', 'aria-hidden': 'true' });
    const name = el('span', { class: 'agroup-name' });
    const count = el('span', { class: 'agroup-count' });
    const chev = el('span', { class: 'agroup-chev', 'aria-hidden': 'true' });
    head.append(iconHost, name, count, chev);
    head.addEventListener('click', () => {
      const id = sec.dataset.group || '';
      if (id) toggleListGroup(id);
    });
    const body = el('div', { class: 'agroup-list' });
    sec.append(head, body);
    sec._refs = { head, iconHost, iconKind: '', bot: null, name, count, chev, body };
    return sec;
  }

  function buildListSections(model, entries) {
    const out = [];
    const pinned = entries.filter(e => e.pinnedAt > 0);
    if (pinned.length) {
      out.push({ id: 'pinned', kind: 'pinned', agent: '', label: '置顶', entries: pinned });
    }
    const byAgent = new Map();
    for (const e of entries) {
      if (e.pinnedAt > 0) continue;
      const ag = e.agent || 'unknown';
      if (!byAgent.has(ag)) byAgent.set(ag, []);
      byAgent.get(ag).push(e);
    }
    const agentSections = [];
    for (const g of model.agents) {
      const list = byAgent.get(g.agent) || [];
      if (!list.length) continue;
      agentSections.push({ id: 'agent:' + g.agent, kind: 'agent', agent: g.agent, label: agentName(g.agent), entries: list });
    }
    agentSections.sort((a, b) => {
      const ta = a.entries.length ? (a.entries[0].ts || 0) : 0;
      const tb = b.entries.length ? (b.entries[0].ts || 0) : 0;
      if (tb !== ta) return tb - ta;
      return String(a.id).localeCompare(String(b.id));
    });
    return out.concat(agentSections);
  }

  function updateListSection(sec, s) {
    const r = sec._refs;
    sec.dataset.group = s.id;
    sec.dataset.kind = s.kind;
    if (s.agent) sec.dataset.agent = s.agent; else delete sec.dataset.agent;
    const collapsed = wbClosedGroups.has(s.id);
    sec.classList.toggle('is-collapsed', collapsed);
    const bodyId = 'wb-grp-' + String(s.id).replace(/[^a-zA-Z0-9_-]+/g, '-');
    r.body.id = bodyId;
    r.head.setAttribute('aria-controls', bodyId);
    r.head.setAttribute('aria-expanded', collapsed ? 'false' : 'true');
    setText(r.name, s.label);
    r.name.title = s.label;
    setText(r.count, String(s.entries.length));
    setHidden(r.body, collapsed);
    r.chev.textContent = collapsed ? '▸' : '▾';
    r.head.setAttribute('aria-label', s.label + '，' + s.entries.length + ' 个会话' +
      (collapsed ? '，已折叠，点击展开' : '，点击折叠'));
    r.head.title = (collapsed ? '展开 ' : '折叠 ') + s.label;
    if (s.kind === 'agent') {
      if (r.iconKind !== s.agent) {
        r.iconKind = s.agent;
        r.bot = HudBot.create(s.agent, 'idle');
        r.iconHost.replaceChildren(r.bot);
      }
    } else if (r.iconKind !== 'pinned') {
      r.iconKind = 'pinned';
      r.bot = null;
      r.iconHost.replaceChildren(el('span', { class: 'agroup-glyph', text: '◆' }));
    }
    reconcile(r.body, s.entries, e => e.key, createSessionRow,
      (row, e) => updateSessionRow(row, e, { showAgent: s.kind === 'pinned' }));
  }

  function renderList(model, entries) {
    const listEl = $('wb-list');
    const emptyEl = $('wb-empty');
    if (!listEl || !emptyEl) return;
    if (!model.sessionCount) {
      listEl.replaceChildren();
      setHidden(listEl, true);
      setHidden(emptyEl, false);
      setText(emptyEl.querySelector('.empty-text'), EMPTY_TEXT.sessions);
      setHidden($('wb-empty-reset'), true);
      return;
    }
    if (!entries.length) {
      listEl.replaceChildren();
      setHidden(listEl, true);
      setHidden(emptyEl, false);
      const aux = wbTags.size > 0 || wbAgents.size > 0 || wbQuery.trim() !== '';
      const hasAux = wbFilter !== 'latest' || aux;
      const msg = aux ? '没有符合条件的会话。清空筛选与搜索后查看全部会话。'
        : (WB_FILTER_EMPTY[wbFilter] || '没有符合条件的会话。');
      setText(emptyEl.querySelector('.empty-text'), msg);
      setHidden($('wb-empty-reset'), !hasAux);
      return;
    }
    setHidden(emptyEl, true);
    setHidden(listEl, false);
    reconcile(listEl, buildListSections(model, entries), s => s.id, createListSection, updateListSection);
  }

  function fillCapsule(node, model) {
    if (!node) return;
    node.replaceChildren();
    if (model.approvalCount > 0) node.append(el('span', { class: 'cnt', text: String(model.approvalCount) }));
    node.append(el('span', { text: '☰ 会话' }));
    let extra = '· ' + model.sessionCount + ' 个';
    if (model.runningCount > 0) extra += ' · ' + model.runningCount + ' 工作中';
    node.append(el('span', { class: 'soft', text: extra }));
    node.setAttribute('aria-label', '会话列表：' + model.sessionCount + ' 个会话' +
      (model.approvalCount > 0 ? '，' + model.approvalCount + ' 条待审批' : '') +
      (model.runningCount > 0 ? '，' + model.runningCount + ' 个工作中' : '') + '；点击展开左侧会话列表');
    node.title = '展开左侧会话列表';
  }

  function hideList() {
    if (isNarrowLayout()) return;
    wbUi.listCollapsed = true;
    closePops();
    saveUiState();
    if (state) render();
    const capsule = document.querySelector('#detail-pane .wb-capsule');
    if (capsule && typeof capsule.focus === 'function') {
      try { capsule.focus({ preventScroll: true }); } catch (err) { /* ignore */ }
    }
  }

  function showList() {
    if (isNarrowLayout()) return;
    wbUi.listCollapsed = false;
    closePops();
    saveUiState();
    if (state) render();
    const target = $('wb-hide-btn');
    if (target && typeof target.focus === 'function') {
      try { target.focus({ preventScroll: true }); } catch (err) { /* ignore */ }
    }
  }

  function setWbFilter(filter) {
    if (!WB_FILTERS.includes(filter)) return;
    if (wbFilter === filter) return;
    wbFilter = filter;
    wbSyncSelection = true;
    if (state) render();
  }

  function resetWbFilters() {
    wbFilter = 'latest';
    wbTags.clear();
    wbAgents.clear();
    wbQuery = '';
    const input = $('wb-search-input');
    if (input) input.value = '';
    wbSyncSelection = true;
    if (state) render();
  }

  function render() {
    if (!state) return;
    const approvals = state.approvals || [];
    const clients = state.clients || [];

    const connected = clients.filter(c => isConnected(c) || c.pairedCount).length;
    setCount('count-agents', '已检测 ' + clients.length + ' · 已接入 ' + connected);
    setHidden($('no-agents'), clients.length > 0);
    setHidden($('acp'), !clients.some(c => c.agent === 'minimax-code'));
    renderLocalAgents(clients);

    const badge = $('nav-approvals');
    if (badge) {
      if (approvals.length > 0) {
        setText(badge, String(approvals.length));
        badge.classList.add('show');
      } else {
        setText(badge, '');
        badge.classList.remove('show');
      }
    }

    renderTasks();

    const narrow = isNarrowLayout();
    const model = buildWorkbenchModel();
    wbModel = model;

    if (selectedKey && !model.sessMap.has(selectedKey)) {
      selectedKey = '';
      wbAutoSelected = false;
    }
    if (!selectedKey && model.sessionCount && !narrow) {
      const pick = pickDefaultSession(model);
      if (pick) {
        selectedKey = pick;
        wbAutoSelected = true;
      }
    }
    if (wbSyncSelection) {
      wbSyncSelection = false;
      if (!narrow && model.sessionCount) {
        const filteredNow = model.entries.filter(e => entryMatchesFilters(e, wbFilter, wbAgents, wbTags, wbQuery));
        if (!selectedKey || !filteredNow.some(e => e.key === selectedKey)) {
          const pick = filteredNow.length ? filteredNow[0].key : pickDefaultSession(model);
          if (pick && pick !== selectedKey) {
            selectedKey = pick;
            detailTab = 'talk';
            detailInfoOpen = false;
            // Selection can change from inside the filter popover; keep that popover
            // open for multi-select, only drop the row-anchored mark popover.
            closeMarkPop();
          }
          wbAutoSelected = true;
        }
      }
    }

    const selEntry = selectedKey ? model.entryByKey.get(selectedKey) : null;
    if (selEntry) {
      if (selEntry.ts && (wbRead.map[selectedKey] || 0) < selEntry.ts) markRead(selectedKey, selEntry.ts);
      selEntry.unread = false;
    }

    const entries = model.entries.filter(e => entryMatchesFilters(e, wbFilter, wbAgents, wbTags, wbQuery));
    const unread = entries.reduce((n, e) => n + (e.unread ? 1 : 0), 0);

    const ws = $('workspace');
    const view = $('view-workbench');
    const hidden = !narrow && !!wbUi.listCollapsed;
    if (ws) {
      ws.classList.toggle('list-hidden', hidden);
      ws.classList.toggle('has-selection', !!selectedKey);
      ws.classList.toggle('list-concise', wbListStyle === 'concise');
    }
    if (view) view.classList.toggle('has-selection', !!selectedKey);

    renderListHead(model, entries, unread);
    renderList(model, entries);
    renderDetail(model);
    document.querySelectorAll('.wb-capsule').forEach(node => fillCapsule(node, model));

    renderFilterPop(model);
    renderMarkPop(model);

    const agentsList = $('agents-list');
    if (agentsList) reconcile(agentsList, clients, c => c.agent, createClient, updateClient);

    updateACP();
  }

  /* ---------- run_task tasks ---------- */

  function taskStatusMeta(status) {
    return TASK_STATUS[status] || { label: status || '未知', cls: 'idle', bot: 'idle', glyph: '•' };
  }

  function taskGroupId(status) {
    for (const g of TASK_GROUPS) {
      if (g.states.includes(status)) return g.id;
    }
    return 'attention';
  }

  function taskIntent(prompt) {
    return String(prompt || '').trim();
  }

  function taskTitle(t) {
    return agentName(t.agent) + ' 任务';
  }

  function taskStageInfo(t) {
    const state = t.state || 'queued';
    if (state === 'queued') return { labels: ['排队', '运行中', '完成'], states: ['active', 'pending', 'pending'] };
    if (state === 'running') return { labels: ['排队', '运行中', '完成'], states: ['done', 'active', 'pending'] };
    if (state === 'succeeded') return { labels: ['排队', '运行中', '完成'], states: ['done', 'done', 'done'] };
    return {
      labels: ['排队', '运行中', state === 'timeout' ? '超时' : '失败'],
      states: ['done', 'done', 'error']
    };
  }

  function taskElapsedText(t, now) {
    if (t.state === 'running') {
      const start = t.startedAtMs || t.createdAtMs || now;
      const dur = rmDuration(Math.max(0, now - start));
      return dur ? ('已运行 ' + dur) : '';
    }
    if (t.state === 'queued') {
      const dur = rmDuration(Math.max(0, now - (t.createdAtMs || now)));
      return dur ? ('已等待 ' + dur) : '';
    }
    const ms = t.durationMs || (t.finishedAtMs && t.createdAtMs ? t.finishedAtMs - t.createdAtMs : 0);
    const dur = rmDuration(ms);
    return dur ? ('耗时 ' + dur) : '';
  }

  function ensureTaskGroups() {
    const list = $('tasks-list');
    if (!list) return null;
    if (taskGroupsReady && list.querySelector('.task-group')) return list;
    list.replaceChildren();
    for (const g of TASK_GROUPS) {
      const chev = el('span', { class: 'task-group-chev', text: '›', 'aria-hidden': 'true' });
      const label = el('strong', { class: 'task-group-label', text: g.label });
      const count = el('span', { class: 'pill task-group-count', text: '0' });
      const hint = el('span', { class: 'task-group-hint', text: g.hint });
      const head = el('button', { class: 'task-group-head', type: 'button' }, chev, label, count, hint);
      const body = el('div', { class: 'task-group-body stack' });
      const section = el('section', { class: 'task-group', dataset: { taskGroup: g.id } }, head, body);
      section._refs = { head, chev, label, count, hint, body };
      head.addEventListener('click', () => {
        taskGroupOpen[g.id] = !taskGroupOpen[g.id];
        applyTaskGroupOpen(section, g.id);
      });
      list.append(section);
    }
    taskGroupsReady = true;
    return list;
  }

  function applyTaskGroupOpen(section, groupId) {
    const r = section._refs;
    const open = !!taskGroupOpen[groupId];
    section.classList.toggle('is-collapsed', !open);
    r.head.setAttribute('aria-expanded', open ? 'true' : 'false');
    setHidden(r.body, !open);
  }

  function createTaskCard(t) {
    const botHost = el('span', { class: 'bot-slot task-bot' });
    const statePill = el('span', { class: 'pill task-state' });
    const title = el('strong', { class: 'title task-title' });
    const time = el('span', { class: 'time task-time' });
    const head = el('div', { class: 'card-head' }, botHost, statePill, title, el('span', { class: 'spacer' }), time);

    const intentEl = el('span', { class: 'task-intent' });
    const intentLine = el('div', { class: 'task-line task-intent-line' },
      el('span', { class: 'task-label', text: '意图' }), intentEl);

    const stageEls = [];
    const stagesBox = el('div', { class: 'task-stages' });
    for (let i = 0; i < 3; i++) {
      const label = el('span', { class: 'task-stage-label', text: '' });
      const stage = el('span', { class: 'task-stage' },
        el('span', { class: 'task-stage-dot', 'aria-hidden': 'true' }), label);
      if (i > 0) stagesBox.append(el('span', { class: 'task-stage-link', 'aria-hidden': 'true' }));
      stagesBox.append(stage);
      stageEls.push({ root: stage, label });
    }
    const elapsed = el('span', { class: 'task-elapsed' });
    const stageRow = el('div', { class: 'task-stage-row' }, stagesBox, elapsed);

    const errBox = el('div', { class: 'notice error task-error' });
    const outLabel = el('span', { class: 'task-label', text: '结果' });
    const outEl = el('pre', { class: 'code task-output' });
    const outEmpty = el('div', { class: 'task-output-empty' });
    const outBox = el('div', { class: 'task-output-box' }, outLabel, outEl, outEmpty);

    const btnOpen = el('button', { class: 'btn primary task-open', type: 'button' });
    const btnCopySid = el('button', { class: 'copy-btn task-copy-sid', type: 'button', text: '复制 sessionId' });
    const actions = el('div', { class: 'actions task-actions' }, btnOpen, btnCopySid);

    const detailRefs = {
      id: el('span', { class: 'task-id mono' }),
      cwd: el('span', { class: 'task-context mono' }),
      mode: el('span', {}),
      model: el('span', {}),
      exit: el('span', {}),
      timeout: el('span', {}),
      created: el('span', {}),
      finished: el('span', {}),
      sid: el('span', { class: 'task-sid mono' })
    };
    const detailRow = (label, node) => el('div', { class: 'task-meta-row' },
      el('span', { class: 'task-meta-key', text: label }), el('span', { class: 'task-meta-val' }, node));
    const promptFull = el('pre', { class: 'code task-prompt-full' });
    const detailsSub = el('span', { class: 'task-details-sub' });
    const detailsSummary = el('summary', {},
      el('span', { class: 'task-details-title', text: '详情' }),
      detailsSub,
      el('span', { class: 'spacer' }),
      el('span', { class: 'task-details-chev', text: '›', 'aria-hidden': 'true' }));
    const details = el('details', { class: 'task-details' },
      detailsSummary,
      el('div', { class: 'task-details-body' },
        el('div', { class: 'task-meta-grid' },
          detailRow('任务 ID', detailRefs.id),
          detailRow('工作目录', detailRefs.cwd),
          detailRow('模式', detailRefs.mode),
          detailRow('模型', detailRefs.model),
          detailRow('退出码', detailRefs.exit),
          detailRow('超时', detailRefs.timeout),
          detailRow('创建时间', detailRefs.created),
          detailRow('结束时间', detailRefs.finished),
          detailRow('sessionId', detailRefs.sid)),
        promptFull));

    const card = el('article', { class: 'card task-card' },
      head, intentLine, stageRow, errBox, outBox, actions, details);
    card._refs = {
      botHost, bot: null, statePill, title, time, intentEl, intentLine,
      stageEls, elapsed, errBox, outLabel, outEl, outEmpty, actions,
      btnOpen, btnCopySid, detailRefs, detailsSub, promptFull,
      matchedKey: ''
    };
    card._task = t;

    btnOpen.addEventListener('click', () => {
      const cur = card._task;
      if (!cur) return;
      if (card._refs.matchedKey) openTaskInWorkbench(card._refs.matchedKey);
      else openTaskSessionInApp(cur);
    });
    btnCopySid.addEventListener('click', () => {
      if (card._task && card._task.sessionId) copyText(card._task.sessionId, '已复制 sessionId');
    });
    return card;
  }

  function updateTaskCard(card, t) {
    const r = card._refs;
    card._task = t;
    const st = taskStatusMeta(t.state);
    card.dataset.state = t.state || '';
    card.dataset.taskId = t.id || '';
    card.classList.toggle('is-focus', !!taskHighlightId && t.id === taskHighlightId);
    if (!r.bot) {
      r.bot = HudBot.create(t.agent || 'generic', st.bot);
      r.botHost.append(r.bot);
    } else {
      HudBot.setState(r.bot, st.bot);
    }
    r.statePill.className = 'pill task-state ' + st.cls;
    r.statePill.replaceChildren(
      el('span', { class: 'fs-glyph is-' + (t.state || 'queued'), 'aria-hidden': 'true', text: st.glyph || '•' }),
      el('span', { class: 'fs-label', text: st.label }));
    const titleText = taskTitle(t);
    setText(r.title, titleText);
    r.title.title = t.prompt ? t.prompt : titleText;
    setText(r.time, relTime(t.createdAtMs || 0));
    r.time.title = exactTime(t.createdAtMs || 0);

    const prompt = taskIntent(t.prompt);
    setText(r.intentEl, prompt || '未记录任务内容（旧任务）');
    r.intentEl.title = prompt;
    r.intentEl.classList.toggle('is-empty', !prompt);

    const stageInfo = taskStageInfo(t);
    for (let i = 0; i < r.stageEls.length; i++) {
      const info = r.stageEls[i];
      info.root.className = 'task-stage is-' + stageInfo.states[i];
      setText(info.label, stageInfo.labels[i]);
    }
    setText(r.elapsed, taskElapsedText(t, Date.now()));

    const err = t.error || '';
    setText(r.errBox, err);
    setHidden(r.errBox, !err);

    const out = t.output || '';
    const isDone = t.state === 'succeeded';
    setText(r.outLabel, isDone ? '结果' : (out ? '输出（部分）' : '输出'));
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

    const sid = t.sessionId || '';
    const matched = taskSessionFor(t.agent, sid);
    r.matchedKey = matched ? matched.key : '';
    const hint = OPEN_HINT[t.agent];
    let openLabel = '';
    let openTitle = '';
    if (r.matchedKey) {
      openLabel = '打开会话 ↗';
      openTitle = '在工作台打开这个任务会话';
    } else if (sid && hint) {
      openLabel = hint.label;
      openTitle = hint.title + (t.agent === 'codex'
        ? '（任务会话不在 Orbit 会话列表时可直接在应用内打开）'
        : '（暂无会话级深链，只前置窗口，不会切换到任务会话）');
    }
    setHidden(r.btnOpen, !openLabel);
    setText(r.btnOpen, openLabel);
    r.btnOpen.title = openTitle;
    setHidden(r.btnCopySid, !sid);
    r.btnCopySid.title = '复制 sessionId';

    const d = r.detailRefs;
    setText(d.id, t.id || '—');
    setText(d.cwd, t.cwd || '未记录');
    setText(d.mode, t.mode || '未记录');
    setText(d.model, t.model || '默认');
    setText(d.exit, typeof t.exitCode === 'number' ? String(t.exitCode) : '—');
    setText(d.timeout, t.timeoutSec ? (t.timeoutSec + ' 秒') : '—');
    setText(d.created, exactTime(t.createdAtMs) || '—');
    setText(d.finished, exactTime(t.finishedAtMs) || '—');
    setText(d.sid, sid || '尚未生成');
    d.sid.classList.toggle('is-empty', !sid);
    setText(r.promptFull, prompt);
    r.promptFull.classList.toggle('hidden', !prompt);
    const detailBits = [];
    if (t.mode) detailBits.push('模式 ' + t.mode);
    if (t.model) detailBits.push('模型 ' + t.model);
    if (t.timeoutSec) detailBits.push('超时 ' + t.timeoutSec + ' 秒');
    setText(r.detailsSub, detailBits.join(' · '));
  }

  function visibleTasks() {
    const ids = installedIDs();
    return agentTasks.filter(t => ids.includes(t.agent) && legacyIDs.includes(t.agent));
  }

  function updateTaskAgents() {
    const ids = installedIDs().filter(id => id === 'codex' || id === 'zcode');
    const select = $('task-agent');
    if (select.dataset.list === ids.join(',')) return;
    const current = select.value;
    select.dataset.list = ids.join(',');
    select.replaceChildren(...ids.map(value => el('option', {value, text:AGENT_LABEL[value]})));
    if (ids.includes(current)) select.value = current;
    else if (taskFormOpen) toggleTaskForm(false);
    $('task-new-toggle').disabled = !ids.length;
    taskAgentChanged();
  }

  function renderTasks() {
    const list = ensureTaskGroups();
    if (!list) return;
    const tasks = visibleTasks();
    setCount('count-tasks', tasks.length + ' 个');
    const emptyEl = list.querySelector(':scope > .task-empty');
    if (tasks.length === 0) {
      const message = $('task-new-toggle').disabled ? '未检测到支持后台任务的 Agent。' : EMPTY_TEXT.tasks;
      if (!emptyEl) {
        list.prepend(el('div', { class: 'empty-state task-empty' },
          el('span', { class: 'empty-orb' }),
          el('span', { class: 'empty-text', text: message })));
      } else setText(emptyEl.querySelector('.empty-text'), message);
    } else if (emptyEl) {
      emptyEl.remove();
    }
    const buckets = { active: [], attention: [], done: [] };
    for (const t of tasks) {
      const gid = taskGroupId(t.state);
      if (!buckets[gid]) buckets[gid] = [];
      buckets[gid].push(t);
    }
    const stats = $('task-stats');
    if (stats) {
      stats.replaceChildren(
        el('span', { class: 'task-stat is-active', text: '运行中 ' + buckets.active.length }),
        el('span', { class: 'task-stat is-attention', text: '需处理 ' + buckets.attention.length }),
        el('span', { class: 'task-stat is-done', text: '已完成 ' + buckets.done.length }));
    }
    updateTaskLink(buckets.active.length, buckets.attention.length);
    for (const g of TASK_GROUPS) {
      const section = list.querySelector('.task-group[data-task-group="' + g.id + '"]');
      if (!section) continue;
      const items = buckets[g.id] || [];
      setHidden(section, items.length === 0);
      setText(section._refs.count, String(items.length));
      section._refs.hint.title = g.hint;
      applyTaskGroupOpen(section, g.id);
      reconcile(section._refs.body, items, t => t.id, createTaskCard, updateTaskCard);
    }
  }

  function openTaskInWorkbench(key) {
    if (!key) return;
    selectSession(key);
    setView('workbench', true);
  }

  async function openTaskSessionInApp(t) {
    if (!legacyIDs.includes(t.agent)) return;
    const key = 'taskopen:' + t.id;
    if (busy.has(key)) return;
    busy.add(key);
    try {
      const res = await api('/api/sessions/open', { method: 'POST', body: { agent: t.agent, sessionId: t.sessionId } });
      if (!res.ok) { toast(res.reason || '无法打开会话', true); return; }
      const name = agentName(res.agent || t.agent);
      toast(res.action === 'deep-link' ? ('已在 ' + name + ' 中打开任务会话') : ('已前置 ' + name + ' 窗口'));
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete(key);
    }
  }

  function taskLoadPrefs() {
    let cwd = '';
    try { cwd = localStorage.getItem(TASK_CWD_KEY) || ''; } catch (err) { cwd = ''; }
    const cwdEl = $('task-cwd');
    if (cwdEl && cwd && !cwdEl.value) cwdEl.value = cwd;
    taskAgentChanged();
  }

  function taskAgentChanged() {
    const agentEl = $('task-agent');
    const modeEl = $('task-mode');
    const modelField = $('task-model-field');
    if (!agentEl || !modeEl) return;
    const agent = agentEl.value === 'zcode' ? 'zcode' : 'codex';
    const prev = modeEl.value;
    const opts = agent === 'zcode'
      ? [['plan', '规划（plan）'], ['build', '构建（build）'], ['edit', '编辑（edit）'], ['guarded', '受保护（guarded）'], ['yolo', '自动（yolo）']]
      : [['read-only', '只读（read-only）'], ['workspace-write', '可写工作区（workspace-write）']];
    modeEl.replaceChildren(...opts.map(([value, label]) => el('option', { value: value, text: label })));
    modeEl.value = opts.some(([value]) => value === prev) ? prev : opts[0][0];
    setHidden(modelField, agent === 'zcode');
  }

  function toggleTaskForm(open) {
    const form = $('task-new-form');
    const btn = $('task-new-toggle');
    taskFormOpen = open === undefined ? !taskFormOpen : !!open;
    if (form) setHidden(form, !taskFormOpen);
    if (btn) {
      btn.setAttribute('aria-expanded', taskFormOpen ? 'true' : 'false');
      setText(btn, taskFormOpen ? '收起新建' : '+ 新建任务');
    }
    if (taskFormOpen) {
      taskAgentChanged();
      const promptEl = $('task-prompt');
      if (promptEl && document.activeElement !== promptEl) promptEl.focus();
    }
  }

  async function submitTaskForm(e) {
    if (e) e.preventDefault();
    const promptEl = $('task-prompt');
    const agentEl = $('task-agent');
    const cwdEl = $('task-cwd');
    const modeEl = $('task-mode');
    const modelEl = $('task-model');
    const timeoutEl = $('task-timeout');
    if (!promptEl || !agentEl || !cwdEl || !modeEl || !modelEl || !timeoutEl) return;
    const prompt = (promptEl.value || '').trim();
    const agent = agentEl.value;
    if (!['codex','zcode'].includes(agent) || !installedIDs().includes(agent)) return;
    const cwd = (cwdEl.value || '').trim();
    if (!prompt) { toast('请填写任务意图 / 提示词', true); promptEl.focus(); return; }
    if (!cwd) { toast('请填写已存在的工作目录', true); cwdEl.focus(); return; }
    const timeoutSec = Number(timeoutEl.value);
    if (!Number.isInteger(timeoutSec) || timeoutSec < 1 || timeoutSec > 3600) {
      toast('超时需为 1–3600 的整数秒', true);
      timeoutEl.focus();
      return;
    }
    const payload = { agent: agent, prompt: prompt, cwd: cwd, mode: modeEl.value, timeoutSec: timeoutSec };
    const model = (modelEl.value || '').trim();
    if (agent === 'codex' && model) payload.model = model;
    const btn = $('task-submit');
    if (btn && btn.disabled) return;
    if (btn) { btn.disabled = true; setText(btn, '提交中…'); }
    try {
      const created = await api('/api/agent-tasks', { method: 'POST', body: payload });
      try { localStorage.setItem(TASK_CWD_KEY, cwd); } catch (err) { /* ignore */ }
      promptEl.value = '';
      taskHighlightId = created && created.id ? created.id : '';
      toast('任务已提交，正在后台运行');
      toggleTaskForm(false);
      await refreshTasks();
      scheduleTaskScroll(taskHighlightId);
    } catch (err) {
      toast(err.message, true);
    } finally {
      if (btn) { btn.disabled = false; setText(btn, '开始任务'); }
    }
  }

  function scheduleTaskScroll(id) {
    if (!id) return;
    requestAnimationFrame(() => {
      const card = Array.from(document.querySelectorAll('.task-card')).find(n => n.dataset.taskId === id);
      if (card && typeof card.scrollIntoView === 'function') card.scrollIntoView({ block: 'nearest' });
    });
  }

  /* ---------- approvals ---------- */

  function approvalSnippet(raw) {
    if (raw == null || raw === '') return '';
    let value = raw;
    if (typeof raw === 'string') {
      const trimmed = raw.trim();
      if (!trimmed) return '';
      if (trimmed[0] !== '{' && trimmed[0] !== '[') return trimmed.replace(/\s+/g, ' ').slice(0, 160);
      try { value = JSON.parse(trimmed); } catch (err) { return trimmed.replace(/\s+/g, ' ').slice(0, 160); }
    }
    if (typeof value === 'string') return value.replace(/\s+/g, ' ').slice(0, 160);
    if (Array.isArray(value)) {
      return value.map(v => (typeof v === 'string' ? v : JSON.stringify(v))).join(' ').replace(/\s+/g, ' ').slice(0, 160);
    }
    if (value && typeof value === 'object') {
      const keys = ['command', 'cmd', 'path', 'file', 'file_path', 'query', 'pattern', 'url', 'description', 'prompt'];
      for (const k of keys) {
        const v = value[k];
        if (typeof v === 'string' && v.trim()) return v.replace(/\s+/g, ' ').trim().slice(0, 160);
        if (Array.isArray(v) && v.length) {
          const joined = v.map(x => (typeof x === 'string' ? x : JSON.stringify(x))).join(' ').replace(/\s+/g, ' ').trim();
          if (joined) return joined.slice(0, 160);
        }
      }
      for (const v of Object.values(value)) {
        if (typeof v === 'string' && v.trim()) return v.replace(/\s+/g, ' ').trim().slice(0, 160);
      }
      try { return JSON.stringify(value).slice(0, 160); } catch (err) { return ''; }
    }
    return String(value).slice(0, 160);
  }

  function approvalWaitText(ts) {
    if (!ts) return '';
    const diff = Math.max(0, Date.now() - ts);
    if (diff < 60000) return '刚刚';
    if (diff < 3600000) return '已等 ' + Math.floor(diff / 60000) + ' 分钟';
    if (diff < 86400000) return '已等 ' + Math.floor(diff / 3600000) + ' 小时';
    return relTime(ts);
  }

  function applyApprovalOpen(card) {
    const r = card && card._refs;
    if (!r) return;
    const open = !!card._open && !!card._hasFull;
    card.classList.toggle('is-open', open);
    setHidden(r.full, !open);
    setHidden(r.toggleBtn, !card._hasFull);
    setText(r.toggleBtn, open ? '收起 ▴' : '详情 ▾');
    r.toggleBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
  }

  function createApproval(a) {
    const card = el('article', { class: 'apbar' });
    const pill = el('span', { class: 'pill waiting_approval' });
    const agentEl = el('strong', { class: 'ap-agent' });
    const toolEl = el('code', { class: 'ap-tool' });
    const reqWrap = el('span', { class: 'ap-req' }, el('span', { text: '请求执行 ' }), toolEl);
    const descEl = el('span', { class: 'ap-desc' });
    const cmdEl = el('span', { class: 'cmd' });
    const waitEl = el('span', { class: 'apbar-wait' });
    const main = el('div', { class: 'apbar-main' }, pill, agentEl, reqWrap, descEl, cmdEl, waitEl);
    const actions = el('div', { class: 'apbar-actions' });
    const buttons = [];
    if (a.resolvable) {
      const options = (a.options && a.options.length)
        ? a.options
        : [{ id: 'allow_once', name: '允许一次', kind: 'allow_once' }, { id: 'deny', name: '拒绝', kind: 'reject_once' }];
      for (const opt of options) {
        const kind = String(opt.kind || opt.id || '').toLowerCase();
        const allow = kind.startsWith('allow');
        const persistent = kind.indexOf('always') !== -1 || kind.indexOf('session') !== -1 || kind.indexOf('persist') !== -1;
        const label = opt.name || opt.id;
        const btn = el('button', {
          class: 'btn sm ' + (allow ? (persistent ? '' : 'primary') : 'danger'),
          type: 'button', text: label,
          on: { click: () => resolveApproval(card.dataset.approvalId || a.id, opt.id) }
        });
        btn._label = label;
        buttons.push(btn);
        actions.append(btn);
      }
    }
    const toggleBtn = el('button', { class: 'btn sm ap-detail-toggle', type: 'button', text: '详情 ▾', 'aria-expanded': 'false' });
    toggleBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      card._open = !card._open;
      applyApprovalOpen(card);
    });
    const viewBtn = el('button', { class: 'link-btn ap-view', type: 'button', text: '看会话 ↗', title: '查看这个会话的对话与审批' });
    viewBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      const key = card.dataset.sessionKey || '';
      if (!key) return;
      if (key === selectedKey) setDetailTab('talk');
      else selectSession(key);
    });
    actions.append(toggleBtn, viewBtn);
    const note = el('div', { class: 'apbar-note' });
    const full = el('pre', { class: 'apbar-full hidden' });
    card.append(main, actions, note, full);
    card._open = false;
    card._hasFull = false;
    card._refs = { pill, agentEl, reqWrap, toolEl, descEl, cmdEl, waitEl, note, full, buttons, toggleBtn, viewBtn };
    card.dataset.approvalId = a.id || '';
    return card;
  }

  function updateApproval(card, a) {
    const r = card._refs;
    const sess = a.sessionKey ? sessionByKey(a.sessionKey) : null;
    const external = !a.resolvable;
    card.classList.toggle('is-external', external);
    setText(r.pill, external ? '外部审批' : '需要你决定');
    setText(r.agentEl, agentName(a.agent));
    const toolName = a.toolName || '';
    setText(r.toolEl, toolName);
    setHidden(r.reqWrap, !toolName);
    const descText = (a.description && a.description !== a.toolName) ? a.description : '';
    setText(r.descEl, descText);
    setHidden(r.descEl, !descText);
    const inputText = formatInput(a.toolInput);
    const snippet = approvalSnippet(a.toolInput);
    setText(r.cmdEl, snippet);
    setHidden(r.cmdEl, !snippet);
    if (snippet) r.cmdEl.title = inputText || snippet;
    setText(r.waitEl, approvalWaitText(a.createdAt));
    r.waitEl.title = exactTime(a.createdAt);
    setText(r.note, external ? ('此请求需要在 ' + agentName(a.agent) + ' 自己的界面中审批，这里只同步显示状态。') : '');
    setHidden(r.note, !external);
    setText(r.full, inputText);
    card._hasFull = !!inputText;
    if (!card._hasFull) card._open = false;
    applyApprovalOpen(card);
    const canView = !!(sess && a.sessionKey);
    setHidden(r.viewBtn, !canView);
    card.dataset.sessionKey = canView ? a.sessionKey : '';
    const isBusy = busy.has('apr:' + a.id);
    for (const btn of r.buttons) {
      btn.disabled = isBusy;
      setText(btn, isBusy ? '处理中…' : btn._label);
    }
  }

  async function resolveApproval(id, decision) {
    if (!state?.approvals?.some(a => a.id === id && a.resolvable)) return;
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

  function renderApprovalsPanel(listEl, apprs) {
    if (!listEl) return;
    if (!apprs.length) {
      listEl.replaceChildren(el('div', { class: 'xempty' },
        el('strong', { text: '这个会话当前没有待审批请求。' }),
        el('span', { text: '需要你决定的工具调用或外部审批出现时，会显示在这里。' })));
      return;
    }
    if (listEl.querySelector('.xempty')) listEl.replaceChildren();
    reconcile(listEl, apprs, a => 'apr:' + a.id + ':' + !!a.resolvable, createApproval, updateApproval);
  }

  /* ---------- sessions / detail ---------- */

  function shortSessionId(sid) {
    if (!sid) return '';
    if (sid.length <= 14) return sid;
    return sid.slice(0, 8) + '…' + sid.slice(-4);
  }

  function applyDetailInfoOpen() {
    if (!detail) return;
    setHidden(detail.infoPanel, !detailInfoOpen);
    detail.infoBtn.setAttribute('aria-expanded', detailInfoOpen ? 'true' : 'false');
    setText(detail.infoBtn, detailInfoOpen ? '收起会话信息' : '会话信息');
  }

  function ensureDetail() {
    if (detail) return detail;
    const body = $('detail-body');
    const backBtn = el('button', { class: 'th-back', type: 'button', text: '← 返回列表', 'aria-label': '返回会话列表' });
    backBtn.addEventListener('click', clearSelection);
    const capsule = el('button', { class: 'capsule wb-capsule', type: 'button' });
    capsule.addEventListener('click', showList);
    const botHost = el('span', { class: 'th-bot' });
    const title = el('h3', { class: 'th-title' });
    const sub = el('div', { class: 'th-sub' });
    const titles = el('div', { class: 'th-titles' }, title, sub);
    const markBtn = el('button', {
      class: 'btn sm th-mark', type: 'button', text: '◆ 标记',
      'aria-haspopup': 'dialog', 'aria-expanded': 'false'
    });
    markBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      if (selectedKey) openMarkPop(selectedKey, { anchor: markBtn, toggle: true });
    });
    const openBtn = el('button', { class: 'btn primary th-open', type: 'button' });
    openBtn.addEventListener('click', () => { if (selectedKey) openSession(selectedKey); });
    const actions = el('div', { class: 'th-actions' }, markBtn, openBtn);
    const head = el('div', { class: 'th-head' }, backBtn, capsule, botHost, titles, actions);

    const tabBtns = {};
    const tabB = {};
    const tabs = el('div', { class: 'tabs', role: 'tablist', 'aria-label': '会话视图切换' });
    for (const name of DETAIL_TABS) {
      const b = el('b');
      const label = name === 'talk' ? '对话' : (name === 'flows' ? '交互记录' : '审批');
      const btn = el('button', {
        class: 'tab', type: 'button', role: 'tab', dataset: { detailTab: name }, 'aria-selected': 'false'
      }, el('span', { text: label }));
      if (name !== 'talk') btn.append(b);
      btn.addEventListener('click', () => setDetailTab(name));
      tabBtns[name] = btn;
      tabB[name] = b;
      tabs.append(btn);
    }
    const transcriptBtn = el('button', {
      class: 'btn sm th-transcript-btn', type: 'button', text: '展开完整对话',
      title: '从本机 Agent 记录读取完整对话'
    });
    transcriptBtn.addEventListener('click', () => { if (selectedKey) toggleTranscript(selectedKey); });
    const tabActions = el('div', { class: 'tabs-actions' }, transcriptBtn);
    tabs.append(tabActions);

    const cwdEl = el('span', { class: 'th-info-cwd' });
    const cwdCopy = el('button', { class: 'copy-btn', type: 'button', text: '复制', title: '复制文件夹路径' });
    cwdCopy.addEventListener('click', (e) => {
      e.stopPropagation();
      copyText(cwdEl.title || cwdEl.textContent, '已复制文件夹路径');
    });
    const sidEl = el('span', { class: 'th-info-sid' });
    const sidCopy = el('button', { class: 'copy-btn', type: 'button', text: '复制', title: '复制会话 ID' });
    sidCopy.addEventListener('click', (e) => {
      e.stopPropagation();
      copyText(sidEl.dataset.full || '', '已复制会话 ID');
    });
    const infoBtn = el('button', { class: 'link-btn th-info-btn', type: 'button', text: '会话信息', 'aria-expanded': 'false' });
    infoBtn.addEventListener('click', () => {
      detailInfoOpen = !detailInfoOpen;
      applyDetailInfoOpen();
    });
    const infoBar = el('div', { class: 'th-info' },
      cwdEl, cwdCopy,
      el('span', { class: 'th-info-sep', text: '·' }),
      el('span', { class: 'th-info-label', text: '会话' }),
      sidEl, sidCopy,
      el('span', { class: 'spacer' }),
      infoBtn);

    const infoCwd = el('span', { class: 'mono' });
    const infoModel = el('span');
    const infoSid = el('span', { class: 'mono' });
    const infoActivity = el('span');
    const infoSource = el('span');
    const infoRow = (label, node) => el('div', { class: 'th-info-row' },
      el('dt', { text: label }), el('dd', {}, node));
    const infoGrid = el('dl', { class: 'th-info-grid' },
      infoRow('所属文件夹', infoCwd),
      infoRow('模型', infoModel),
      infoRow('会话 ID', el('span', {}, infoSid,
        el('small', { class: 'sid-note', text: '仅用于标识该会话，不是可跳转的链接' }))),
      infoRow('最近活动', infoActivity),
      infoRow('接入方式', infoSource));
    const infoPanel = el('div', { class: 'th-info-panel hidden' }, infoGrid);

    const pinList = el('div', { class: 'ap-list' });
    const pinMore = el('button', { class: 'link-btn pin-more', type: 'button' });
    pinMore.addEventListener('click', () => setDetailTab('approvals'));
    const pin = el('div', { class: 'th-pin hidden' }, pinList, pinMore);

    const stream = el('div', { class: 'th-stream', role: 'log', 'aria-label': '对话内容' });
    const flowsPanel = el('div', { class: 'flows-panel hidden', role: 'tabpanel', 'aria-label': '交互记录' });
    const approvalsList = el('div', { class: 'ap-list' });
    const approvalsPanel = el('div', { class: 'approvals-panel hidden', role: 'tabpanel', 'aria-label': '审批' }, approvalsList);

    const input = el('input', {
      type: 'text', placeholder: '给这个会话回复…', class: 'th-reply-input',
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
    const sendBtn = el('button', { class: 'btn primary th-send', type: 'button', text: '发送', title: '发送（Enter）' });
    sendBtn.addEventListener('click', () => { if (selectedKey) sendMessage(selectedKey); });
    const reply = el('div', { class: 'th-reply' },
      el('div', { class: 'reply-row' }, input, sendBtn));

    body.append(head, tabs, infoBar, infoPanel, pin, stream, flowsPanel, approvalsPanel, reply);
    body.addEventListener('click', (e) => {
      const t = e.target;
      if (!t || !t.closest) return;
      const jump = t.closest('[data-detail-tab-jump]');
      if (jump) {
        setDetailTab(jump.dataset.detailTabJump || 'talk');
        return;
      }
      const copyBtn = t.closest('[data-copy-id]');
      if (copyBtn) { copyText(copyBtn.dataset.copyId || '', '已复制消息 ID'); return; }
      const expBtn = t.closest('[data-export-thread]');
      if (expBtn) { exportThreadById(expBtn.dataset.exportThread); return; }
      const gotoBtn = t.closest('[data-goto-session]');
      if (gotoBtn) {
        const key = gotoBtn.dataset.gotoSession || '';
        if (key && sessionByKey(key)) selectSession(key);
        else toast('这个会话已不在当前列表中', true);
      }
    });
    detail = {
      body, backBtn, capsule, botHost, title, sub, markBtn, openBtn, head,
      tabBtns, tabB, tabActions, transcriptBtn,
      infoBar, cwdEl, cwdCopy, sidEl, sidCopy, infoBtn, infoPanel,
      infoVals: { cwd: infoCwd, model: infoModel, sid: infoSid, activity: infoActivity, source: infoSource },
      pin, pinList, pinMore, stream, flowsPanel, approvalsPanel, approvalsList,
      input, sendBtn, reply,
      bot: null, agent: '', streamSig: '', streamSessionKey: '',
      flowsSig: '', approvalsSig: '', talkScroll: null,
      jumpBottom: false, prependAnchor: null
    };
    return detail;
  }

  function setDetailTab(tab) {
    if (!DETAIL_TABS.includes(tab)) return;
    const d = detail;
    if (tab === detailTab) {
      if (d && tab === 'flows') d.flowsPanel.scrollTop = 0;
      else if (d && tab === 'approvals') d.approvalsPanel.scrollTop = 0;
      return;
    }
    if (detailTab === 'talk' && d) d.talkScroll = d.stream.scrollTop;
    detailTab = tab;
    closePops();
    if (state) render();
    if (d) {
      if (tab === 'flows') d.flowsPanel.scrollTop = 0;
      else if (tab === 'approvals') d.approvalsPanel.scrollTop = 0;
      else if (d.talkScroll != null) d.stream.scrollTop = d.talkScroll;
    }
  }

  function renderDetail(model) {
    const d = ensureDetail();
    const s = selectedKey ? model.sessMap.get(selectedKey) : null;
    const workspace = $('workspace');
    const viewEl = $('view-workbench');
    const emptyBox = $('detail-empty');
    if (!s) {
      if (selectedKey) selectedKey = '';
      d.sendBtn.disabled = d.input.disabled = true;
      if (workspace) workspace.classList.remove('has-selection');
      if (viewEl) viewEl.classList.remove('has-selection');
      setHidden(d.body, true);
      setHidden(emptyBox, model.sessionCount > 0);
      d.streamSig = '';
      d.flowsSig = '';
      d.approvalsSig = '';
      d.markBtn.setAttribute('aria-expanded', 'false');
      return;
    }
    const entry = model.entryByKey.get(s.key);
    const switched = d.streamSessionKey !== s.key;
    if (switched) {
      d.streamSessionKey = s.key;
      detailInfoOpen = false;
      detailTab = 'talk';
      d.streamSig = '';
      d.flowsSig = '';
      d.approvalsSig = '';
      d.talkScroll = null;
      d.jumpBottom = false;
      d.prependAnchor = null;
    }
    if (workspace) workspace.classList.add('has-selection');
    if (viewEl) viewEl.classList.add('has-selection');
    setHidden(emptyBox, true);
    setHidden(d.body, false);

    if (d.agent !== s.agent) {
      d.agent = s.agent;
      d.bot = HudBot.create(s.agent || 'generic', s.status || 'idle');
      d.botHost.replaceChildren(d.bot);
    }
    if (d.bot) HudBot.setState(d.bot, s.status || 'idle');

    const titleText = sessionLabel(s);
    setText(d.title, titleText);
    d.title.title = titleText;

    d.sub.replaceChildren();
    if (entry && entry.tagLabel && entry.markColor) {
      d.sub.append(el('span', { class: 'tag c-' + entry.markColor, text: entry.tagLabel, title: '标签：' + entry.tagLabel }));
    }
    d.sub.append(el('b', { class: 'th-agent', text: agentName(s.agent) }));
    if (s.model) {
      d.sub.append(el('span', { class: 'th-dot', text: '·' }), el('span', { class: 'th-model', text: s.model }));
    }
    const sd = statusDisplay(s.status);
    d.sub.append(el('span', { class: 'pill ' + sd.cls, text: sd.label }));
    const mailbox = mailboxIDs.has(s.agent);
    if (mailbox) d.sub.append(el('span', { class: 'pill mailbox-delivery ' + (s.inboxPending ? 'working' : 'done'), text: s.inboxPending ? s.inboxPending + ' 条待取' : '收件箱已配对', title: mailboxStatus(s) }));
    else if (s.acpManaged) d.sub.append(el('span', { class: 'pill violet', text: 'ACP 托管' }));
    if (entry && entry.turnCount > 0) d.sub.append(el('span', { class: 'pill accent', text: '轮次 ' + entry.turnCount }));
    if (s.currentTool && s.status === 'working') d.sub.append(el('span', { class: 'pill working', text: '正在执行 ' + s.currentTool }));

    const openMeta = DETAIL_OPEN[s.agent];
    setHidden(d.openBtn, !openMeta);
    if (openMeta) {
      setText(d.openBtn, '进入 ' + agentName(s.agent) + ' 继续 ↗');
      d.openBtn.title = openMeta.title;
      d.openBtn.disabled = busy.has('open:' + s.key);
    }
    const marked = !!(entry && entry.markColor);
    d.markBtn.className = 'btn sm th-mark' + (marked ? ' is-marked c-' + entry.markColor : '');
    d.markBtn.title = marked ? ('已标记：' + entry.tagLabel + '（点击修改、置顶或清除）') : '给这个会话设置颜色、标签或置顶';
    d.markBtn.setAttribute('aria-expanded', (markPop && markPop.key === s.key) ? 'true' : 'false');

    setText(d.cwdEl, s.cwd || '未上报');
    d.cwdEl.title = s.cwd || '';
    d.cwdEl.classList.toggle('is-empty', !s.cwd);
    setHidden(d.cwdCopy, !s.cwd);
    const sid = s.sessionId || '';
    setText(d.sidEl, sid ? shortSessionId(sid) : '未上报');
    d.sidEl.dataset.full = sid;
    d.sidEl.title = sid;
    d.sidEl.classList.toggle('is-empty', !sid);
    setHidden(d.sidCopy, !sid);
    const ts = entry ? entry.ts : sessionRecency(s);
    setText(d.infoVals.cwd, s.cwd || '未上报');
    setText(d.infoVals.model, s.model || '未上报');
    setText(d.infoVals.sid, sid || '未上报');
    setText(d.infoVals.activity, (relTime(ts) || '—') + (ts ? ' · ' + exactTime(ts) : ''));
    setText(d.infoVals.source, mailbox ? 'MCP 收件箱 · ' + mailboxStatus(s) : s.acpManaged
      ? 'ACP 托管'
      : (s.source === 'mcp' ? 'Agent 通过 Orbit MCP 创建' : '本地 Agent 会话（hooks 旁听）'));
    applyDetailInfoOpen();

    setHidden(d.tabBtns.approvals, mailbox);
    const tab = DETAIL_TABS.includes(detailTab) && !(mailbox && detailTab === 'approvals') ? detailTab : 'talk';
    detailTab = tab;
    for (const name of DETAIL_TABS) {
      const btn = d.tabBtns[name];
      const active = name === tab;
      btn.classList.toggle('is-active', active);
      btn.setAttribute('aria-selected', active ? 'true' : 'false');
      if (name === 'flows') setText(d.tabB.flows, String(entry ? entry.flowCount : 0));
      if (name === 'approvals') setText(d.tabB.approvals, String(entry ? entry.approvals.length : 0));
    }
    updateTranscriptButton(d, s, tab);
    setHidden(d.stream, tab !== 'talk');
    setHidden(d.flowsPanel, tab !== 'flows');
    setHidden(d.approvalsPanel, tab !== 'approvals');

    const apprs = entry ? entry.approvals : [];
    const pinShow = tab === 'talk' && apprs.length > 0;
    setHidden(d.pin, !pinShow);
    if (pinShow) {
      reconcile(d.pinList, apprs.slice(0, 2), a => 'apr:' + a.id + ':' + !!a.resolvable, createApproval, updateApproval);
      const rest = apprs.length - 2;
      setHidden(d.pinMore, rest <= 0);
      if (rest > 0) setText(d.pinMore, '还有 ' + rest + ' 条，查看全部审批');
    } else {
      if (d.pinList.children.length) d.pinList.replaceChildren();
      setHidden(d.pinMore, true);
    }

    if (tab === 'flows') {
      renderFlowsPanel(d.flowsPanel, s, model, entry ? entry.flows : []);
    }
    if (tab === 'approvals') {
      const sig = apprs.map(a => [a.id || '', a.status || '', a.toolName || '', a.description || '',
        a.createdAt || 0, a.resolvable ? '1' : '0', busy.has('apr:' + a.id) ? '1' : '0'].join(':')).join('|') + '#' + s.key;
      if (sig !== d.approvalsSig) {
        d.approvalsSig = sig;
        renderApprovalsPanel(d.approvalsList, apprs);
      }
    }

    if (d.input.dataset.sessionKey !== s.key) {
      d.input.dataset.sessionKey = s.key;
      d.input.value = drafts.get(s.key) || '';
      d.input.setAttribute('aria-label', '回复 ' + titleText);
    } else if (document.activeElement !== d.input && d.input.value !== (drafts.get(s.key) || '')) {
      d.input.value = drafts.get(s.key) || '';
    }
    const sending = busy.has('msg:' + s.key);
    const writable = canReply(s);
    d.sendBtn.disabled = sending || !writable;
    d.input.disabled = !writable;
    d.input.placeholder = !writable ? '当前未接入消息发送，历史会话只读' :
      mailbox ? '写入收件箱，等待客户端调用 read_inbox 拉取…' :
      s.agent === 'codex' && inventory && !inventory.get('codex')?.hooksInstalled ?
        '通过 codex queue 回复…' : '给这个会话回复…';
    setText(d.sendBtn, sending ? '发送中…' : '发送');

    ensureTurnsLoaded(s.key);
    const entries = buildDetailEntries(s, model, entry);
    const sig = buildDetailStreamSig(s, entries, entry);
    if (sig !== d.streamSig) {
      d.streamSig = sig;
      const prevScroll = d.stream.scrollTop;
      const prevHeight = d.stream.scrollHeight;
      const nearBottom = prevHeight - prevScroll - d.stream.clientHeight < 60;
      renderDetailStream(d.stream, entries, s, model);
      if (d.prependAnchor) {
        const anchor = d.prependAnchor;
        d.prependAnchor = null;
        d.jumpBottom = false;
        d.stream.scrollTop = anchor.top + (d.stream.scrollHeight - anchor.height);
      } else if (d.jumpBottom) {
        d.jumpBottom = false;
        d.stream.scrollTop = d.stream.scrollHeight;
      } else if (switched || nearBottom || d.stream.scrollHeight <= d.stream.clientHeight + 2) {
        d.stream.scrollTop = d.stream.scrollHeight;
      } else {
        d.stream.scrollTop = prevScroll;
      }
    } else if (d.prependAnchor) {
      d.prependAnchor = null;
    }
  }

  function updateTranscriptButton(d, s, tab) {
    const btn = d.transcriptBtn;
    if (!btn) return;
    const onTalk = tab === 'talk' && !mailboxIDs.has(s.agent);
    setHidden(btn, !onTalk);
    if (!onTalk) return;
    const open = transcriptOpen.has(s.key);
    const tr = transcriptCache.get(s.key);
    let label = '展开完整对话';
    let title = '从本机 Agent 记录读取完整对话';
    let disabled = false;
    let isOpen = false;
    if (open) {
      if (!tr || tr.loading) {
        label = '加载中…';
        title = '正在读取本机 Agent 记录';
        disabled = true;
      } else if (tr.available) {
        label = '收起完整对话';
        title = '收起完整对话，只显示 Orbit 记录的轮次';
        isOpen = true;
      }
    }
    setText(btn, label);
    btn.title = title;
    btn.disabled = disabled;
    btn.classList.toggle('is-open', isOpen);
  }

  function toggleTranscript(key) {
    if (mailboxIDs.has(sessionByKey(key)?.agent)) return;
    if (!key) return;
    const d = detail;
    if (transcriptOpen.has(key)) {
      transcriptOpen.delete(key);
      if (d) {
        d.jumpBottom = true;
        d.prependAnchor = null;
      }
      render();
      return;
    }
    const cached = transcriptCache.get(key);
    if (cached && !cached.loading && !cached.available) {
      toast(cached.reason || '该会话暂不支持读取完整对话', true);
      return;
    }
    transcriptOpen.add(key);
    if (cached && !cached.loading && cached.available) {
      if (d) d.jumpBottom = true;
      render();
      return;
    }
    transcriptCache.set(key, {
      loading: true, available: true, source: '', reason: '',
      items: [], total: 0, hasMore: false, nextOffset: 0, loadingMore: false
    });
    if (d) d.jumpBottom = true;
    render();
    loadTranscriptPage(key);
  }

  function loadTranscriptPage(key) {
    if (!key || transcriptLoading.has(key)) return;
    transcriptLoading.add(key);
    api('/api/sessions/transcript?sessionKey=' + encodeURIComponent(key) + '&offset=0&limit=' + TRANSCRIPT_PAGE)
      .then((res) => {
        transcriptLoading.delete(key);
        if (!res || res.available === false) {
          const reason = (res && res.reason) || '该会话暂不支持读取完整对话';
          transcriptCache.set(key, {
            loading: false, available: false, source: '', reason: reason,
            items: [], total: 0, hasMore: false, nextOffset: 0, loadingMore: false
          });
          transcriptOpen.delete(key);
          toast(reason, true);
        } else {
          const items = Array.isArray(res.items) ? res.items : [];
          transcriptCache.set(key, {
            loading: false, available: true, source: res.source || '', reason: '',
            total: typeof res.total === 'number' ? res.total : items.length,
            items: items,
            hasMore: !!res.hasMore,
            nextOffset: typeof res.nextOffset === 'number' ? res.nextOffset : items.length,
            loadingMore: false
          });
          if (detail && detail.streamSessionKey === key) detail.jumpBottom = true;
        }
        if (selectedKey === key && state) render();
      })
      .catch((err) => {
        transcriptLoading.delete(key);
        transcriptCache.delete(key);
        transcriptOpen.delete(key);
        const reason = (err && err.message) || '读取完整对话失败';
        toast(reason, true);
        if (selectedKey === key && state) render();
      });
  }

  function loadOlderTranscript(key) {
    const tr = transcriptCache.get(key);
    if (!tr || tr.loading || tr.loadingMore || !tr.available || !tr.hasMore) return;
    tr.loadingMore = true;
    if (selectedKey === key && state) render();
    api('/api/sessions/transcript?sessionKey=' + encodeURIComponent(key) + '&offset=' + tr.nextOffset + '&limit=' + TRANSCRIPT_PAGE)
      .then((res) => {
        tr.loadingMore = false;
        if (!res || res.available === false) {
          toast((res && res.reason) || '读取更早记录失败', true);
        } else {
          const older = Array.isArray(res.items) ? res.items : [];
          const seen = new Set(tr.items.map((it) => it && it.i));
          const fresh = older.filter((it) => it && !seen.has(it.i));
          if (detail && detail.streamSessionKey === key && fresh.length) {
            detail.prependAnchor = { height: detail.stream.scrollHeight, top: detail.stream.scrollTop };
            detail.jumpBottom = false;
          }
          tr.items = fresh.concat(tr.items);
          if (typeof res.total === 'number') tr.total = res.total;
          tr.hasMore = !!res.hasMore;
          tr.nextOffset = typeof res.nextOffset === 'number' ? res.nextOffset : (tr.nextOffset + older.length);
        }
        if (selectedKey === key && state) render();
        else if (detail) detail.prependAnchor = null;
      })
      .catch((err) => {
        tr.loadingMore = false;
        toast((err && err.message) || '读取更早记录失败', true);
        if (selectedKey === key && state) render();
      });
  }

  function buildTranscriptEntries(s, tr) {
    const entries = [];
    let seq = 0;
    const push = (e) => { e.seq = seq++; entries.push(e); return e; };
    push({
      kind: 'sys', id: 'tr-head', ts: 0, tone: '',
      text: '完整对话 · 来自 ' + agentName(tr.source || s.agent) + ' 本地记录 · 共 ' + tr.total + ' 条'
    });
    if (tr.hasMore) {
      push({
        kind: 'more', id: 'tr-more', ts: 0,
        remaining: Math.max(0, tr.total - tr.items.length),
        loading: !!tr.loadingMore
      });
    } else if (tr.items.length) {
      push({ kind: 'sys', id: 'tr-earliest', ts: 0, tone: '', text: '已到最早记录' });
    }
    for (const it of tr.items) {
      if (!it || !it.text) continue;
      push({
        kind: it.role === 'user' ? 'user' : 'assistant',
        id: 'tr:' + (typeof it.i === 'number' ? it.i : seq),
        ts: it.at || 0,
        text: it.text,
        truncated: false,
        fallback: false
      });
    }
    return entries;
  }

  function turnsForDetail(key) {
    const cached = turnCache.get(key);
    const rev = (state && state.turnsRev) || 0;
    if (cached && cached.rev >= rev) {
      return {
        turns: (cached.turns || []).filter(t => !(t && t.role === 'user' && isRuntimeNoticeText(t.text))),
        full: !cached.previewOnly
      };
    }
    return {
      turns: ((state && state.turns) || []).filter(t => t && t.sessionKey === key && !(t.role === 'user' && isRuntimeNoticeText(t.text))),
      full: false
    };
  }

  function ensureTurnsLoaded(key) {
    if (!key || !state) return;
    const rev = state.turnsRev || 0;
    const cached = turnCache.get(key);
    if (cached && cached.rev >= rev) return;
    if (turnLoading.has(key)) return;
    turnLoading.add(key);
    api('/api/sessions/turns?sessionKey=' + encodeURIComponent(key))
      .then((res) => {
        turnLoading.delete(key);
        const list = Array.isArray(res.turns) ? res.turns : [];
        const gotRev = typeof res.turnsRev === 'number' ? res.turnsRev : rev;
        turnCache.set(key, { rev: gotRev, turns: list, previewOnly: false });
        if (selectedKey === key && state) render();
      })
      .catch(() => {
        turnLoading.delete(key);
        const snap = ((state && state.turns) || []).filter(t => t && t.sessionKey === key);
        turnCache.set(key, { rev: rev, turns: snap, previewOnly: true });
      });
  }

  function buildDetailEntries(s, model, entry) {
    const key = s.key;
    if (transcriptOpen.has(key)) {
      const tr = transcriptCache.get(key);
      if (tr && tr.available && !tr.loading) return buildTranscriptEntries(s, tr);
    }
    const entries = [];
    let seq = 0;
    const push = (e) => { e.seq = seq++; entries.push(e); return e; };

    const tf = turnsForDetail(key);
    for (const t of tf.turns) {
      if (!t || !t.id) continue;
      if (t.role === 'user' && isRuntimeNoticeText(t.text)) continue;
      push({
        kind: t.role === 'user' ? 'user' : 'assistant',
        id: t.id,
        ts: t.at || 0,
        text: t.text || '',
        truncated: !!t.truncated,
        fallback: false
      });
    }

    const flows = (entry && entry.flows) ? entry.flows.slice() : [];
    for (const t of flows) {
      push({
        kind: 'flow',
        id: 'flow:' + t.id,
        ts: t.ts || t.sentAtMs || 0,
        thread: t
      });
    }

    if (!tf.turns.length && !flows.length) {
      const rawMsg = (s.lastMessage || '').trim();
      const msg = isRuntimeNoticeText(rawMsg) ? '' : rawMsg;
      const toolMsg = (s.status === 'working' && s.currentTool) ? ('正在执行 ' + s.currentTool) : '';
      const text = msg || toolMsg;
      if (text) {
        const rec = sessionRecency(s) || Date.now();
        push({ kind: 'sys', id: 'sys:fallback', ts: rec - 1, text: '还没有记录到完整轮次，先显示最近一条消息摘要', tone: '' });
        push({ kind: 'assistant', id: 'fallback:' + key, ts: rec, text: text, truncated: false, fallback: true });
      }
    }

    entries.sort((a, b) => (a.ts - b.ts) || (a.seq - b.seq));
    return entries;
  }

  function buildDetailStreamSig(s, entries, entry) {
    const parts = [s.key, s.status || '', s.currentTool || '', s.model || '', s.agent || '', sessionLabel(s)];
    if (entry) parts.push('m:' + (entry.markColor || '') + ':' + (entry.tagLabel || ''));
    if (transcriptOpen.has(s.key)) {
      const tr = transcriptCache.get(s.key);
      if (tr && tr.available && !tr.loading) {
        parts.push('tr:' + (tr.source || '') + ':' + tr.total + ':' + tr.items.length + ':' +
          (tr.hasMore ? '1' : '0') + ':' + (tr.loadingMore ? '1' : '0'));
      }
    }
    for (const e of entries) {
      if (e.kind === 'sys') {
        parts.push('s:' + e.id + ':' + e.tone + ':' + e.text);
      } else if (e.kind === 'more') {
        parts.push('more:' + (e.remaining || 0) + ':' + (e.loading ? '1' : '0'));
      } else if (e.kind === 'flow') {
        const t = e.thread;
        const st = t.status || flowThreadStatus(t);
        const reps = t.allReplies || [];
        const last = reps.length ? reps[reps.length - 1] : null;
        parts.push('f:' + t.id + ':' + (e.ts || 0) + ':' + st.key + ':' + (t.text || '').length + ':' +
          reps.length + ':' + (last ? (last.sentAtMs || 0) : 0));
      } else {
        parts.push(e.kind + ':' + e.id + ':' + (e.ts || 0) + ':' + (e.text || '').length + ':' +
          (e.truncated ? '1' : '0') + ':' + (e.fallback ? '1' : '0'));
      }
    }
    return parts.join('|');
  }

  function detailBot(agent) {
    const host = el('span', { class: 'th-msg-bot' });
    try { host.append(HudBot.create(agent || 'generic', 'idle')); } catch (err) { /* keep empty slot */ }
    return host;
  }

  function detailFlowLine(e, key) {
    const t = e.thread;
    const pi = flowPillInfo(t);
    const sent = t.fromKey === key && t.toKey !== key;
    let text;
    if (t.orphan) {
      const fromMe = t.fromKey === key;
      const other = agentName(fromMe ? t.toAgent : t.fromAgent) || '对方';
      const title = (fromMe ? (t.toTitle || t.toSessionId) : (t.fromTitle || t.fromSessionId)) || '';
      text = (fromMe ? '向 ' : '来自 ') + other + (title ? ' ·「' + title + '」' : '') +
        (fromMe ? ' 发出 1 条回复 · ' : ' 收到 1 条回复 · ') + pi.label;
    } else if (sent) {
      const other = agentName(t.toAgent) || '对方';
      const title = t.toTitle || t.toSessionId || '';
      text = '向 ' + other + (title ? ' ·「' + title + '」' : '') + ' 发出 1 条请求 · ' + pi.label;
    } else if (t.toKey === key && t.fromKey !== key) {
      const other = agentName(t.fromAgent) || '对方';
      const title = t.fromTitle || t.fromSessionId || '';
      text = other + (title ? ' ·「' + title + '」' : '') + ' 发来 1 条请求 · ' + pi.label;
    } else {
      const fromMe = t.fromKey === key;
      const other = agentName(fromMe ? t.toAgent : t.fromAgent) || '对方';
      const title = (fromMe ? (t.toTitle || t.toSessionId) : (t.fromTitle || t.fromSessionId)) || '';
      text = '与 ' + other + (title ? ' ·「' + title + '」' : '') + ' 的交互 · ' + pi.label;
    }
    const full = rmClock(e.ts) + ' ' + text;
    return el('div', { class: 'th-flowline' },
      el('span', { class: 'th-flowline-text', title: full, text: full }),
      el('button', {
        class: 'link-btn', type: 'button', dataset: { detailTabJump: 'flows' },
        text: '查看', title: '查看这个会话的全部交互记录'
      }));
  }

  function renderDetailStream(container, entries, s, model) {
    container.replaceChildren();
    if (!entries.length) {
      container.append(el('div', { class: 'th-empty' },
        el('span', { class: 'empty-orb', 'aria-hidden': 'true' }),
        el('span', { text: mailboxIDs.has(s.agent) ? '可在下方发送文字。客户端调用 read_inbox 后才会收到消息。' :
          '这个会话还没有对话记录。可进入 ' + agentName(s.agent) + ' 开始对话。' })));
      return;
    }
    const now = Date.now();
    const agent = s.agent || 'generic';
    let lastAssistantIdx = -1;
    for (let i = 0; i < entries.length; i++) {
      if (entries[i].kind === 'assistant') lastAssistantIdx = i;
    }
    let lastDay = '';
    const frag = document.createDocumentFragment();
    for (let i = 0; i < entries.length; i++) {
      const e = entries[i];
      const day = daySepLabel(e.ts, now);
      if (day && day !== lastDay) {
        lastDay = day;
        frag.append(el('div', { class: 'th-day' },
          el('span', { text: day + (e.ts ? ' ' + rmClock(e.ts) : '') })));
      }
      if (e.kind === 'sys') {
        frag.append(el('div', { class: 'th-sysline' + (e.tone ? ' is-' + e.tone : ''), text: e.text }));
        continue;
      }
      if (e.kind === 'flow') {
        frag.append(detailFlowLine(e, s.key));
        continue;
      }
      if (e.kind === 'more') {
        const moreBtn = el('button', {
          class: 'btn sm th-load-earlier', type: 'button',
          text: e.loading ? '加载中…' : ('加载更早（还有 ' + e.remaining + ' 条）')
        });
        moreBtn.disabled = !!e.loading;
        moreBtn.addEventListener('click', () => { if (selectedKey) loadOlderTranscript(selectedKey); });
        frag.append(el('div', { class: 'th-more-row' }, moreBtn));
        continue;
      }
      if (e.kind === 'user') {
        frag.append(el('div', { class: 'th-msg right' },
          el('div', { class: 'th-msg-head' },
            el('span', { class: 'who me', text: '我' }),
            el('span', { class: 'th-msg-time', title: exactTime(e.ts), text: rmClock(e.ts) })),
          el('div', { class: 'th-bubble', text: e.text })));
        continue;
      }
      if (e.kind === 'assistant') {
        const pills = [];
        if (i === lastAssistantIdx && (s.status === 'done' || s.status === 'error')) {
          const sd = statusDisplay(s.status);
          pills.push(el('span', { class: 'pill ' + sd.cls, text: sd.label }));
        }
        const bubble = el('div', { class: 'th-bubble md' });
        renderMarkdown(bubble, e.text, { truncated: e.truncated });
        const lines = String(e.text || '').split(/\r?\n/).length;
        let bodyNode = bubble;
        if (lines > MD_CLIP_LINES) {
          const wrap = el('div', { class: 'th-md-wrap' });
          const mdKey = 'md:' + e.id;
          const more = el('button', { class: 'link-btn md-more', type: 'button' });
          const apply = () => {
            const open = detailMdOpen.has(mdKey);
            bubble.classList.toggle('is-clipped', !open);
            setText(more, open ? '收起' : ('展开全部（' + lines + ' 行）'));
            more.setAttribute('aria-expanded', open ? 'true' : 'false');
          };
          more.addEventListener('click', () => {
            if (detailMdOpen.has(mdKey)) detailMdOpen.delete(mdKey);
            else detailMdOpen.add(mdKey);
            apply();
          });
          apply();
          wrap.append(bubble, more);
          bodyNode = wrap;
        }
        frag.append(el('div', { class: 'th-msg left' },
          el('div', { class: 'th-msg-head' },
            detailBot(agent),
            el('span', { class: 'th-msg-name', text: agentName(agent) }),
            el('span', { class: 'th-msg-time', title: exactTime(e.ts), text: rmClock(e.ts) }),
            ...pills),
          bodyNode));
      }
    }
    container.append(frag);
  }

  function flowItemNode(t, key, model) {
    const st = t.status || flowThreadStatus(t);
    const pi = flowPillInfo(t);
    const isFrom = t.fromKey === key;
    const isTo = t.toKey === key;
    let arrow, dirLabel, otherAgent, otherTitle, otherKey, whoTag;
    if (t.orphan && isFrom) {
      arrow = '→'; dirLabel = '发出'; whoTag = '回复';
      otherAgent = t.toAgent; otherTitle = t.toTitle || t.toSessionId || ''; otherKey = t.toKey;
    } else if (t.orphan && isTo) {
      arrow = '←'; dirLabel = '收到'; whoTag = '回复';
      otherAgent = t.fromAgent; otherTitle = t.fromTitle || t.fromSessionId || ''; otherKey = t.fromKey;
    } else if (isFrom && !isTo) {
      arrow = '→'; dirLabel = '发出'; whoTag = '请求';
      otherAgent = t.toAgent; otherTitle = t.toTitle || t.toSessionId || ''; otherKey = t.toKey;
    } else if (isTo && !isFrom) {
      arrow = '←'; dirLabel = '收到'; whoTag = '请求';
      otherAgent = t.fromAgent; otherTitle = t.fromTitle || t.fromSessionId || ''; otherKey = t.fromKey;
    } else {
      arrow = '→'; dirLabel = '回复'; whoTag = '回复';
      otherAgent = isFrom ? t.toAgent : t.fromAgent;
      otherTitle = (isFrom ? (t.toTitle || t.toSessionId) : (t.fromTitle || t.fromSessionId)) || '';
      otherKey = isFrom ? t.toKey : t.fromKey;
    }
    const dir = el('div', { class: 'dir' }, document.createTextNode(arrow), el('br'), document.createTextNode(dirLabel));
    const otherName = agentName(otherAgent) || '对方';
    const line1 = el('div', { class: 'line1' },
      el('b', { text: otherName + (otherTitle ? ' ·「' + otherTitle + '」' : '') }),
      el('span', { class: 'pill ' + pi.cls, text: pi.label, title: pi.title || pi.label }),
      el('span', { class: 'who x', text: whoTag }));
    const line2 = el('div', { class: 'line2' });
    const reqText = t.orphan ? '' : (t.text || '（空消息）');
    let mainText;
    if (t.orphan) {
      mainText = '请求原文已超过保留期';
    } else if (st.key === 'failed') {
      mainText = '未送达' + (t.reason ? '：' + t.reason : '：发送失败');
    } else if (st.key === 'cancelled') {
      mainText = '已取消' + (t.reason ? '：' + t.reason : '');
    } else if (st.key === 'queued') {
      mainText = '排队中 · 等 ' + (agentName(t.toAgent) || '对方') + ' 下一回合结束时注入 · ' + reqText;
    } else if (st.key === 'delivering') {
      mainText = '发送中 · 正在投递给 ' + (agentName(t.toAgent) || '对方') + ' · ' + reqText;
    } else if (st.key === 'waiting') {
      mainText = '等待 ' + (agentName(t.toAgent) || '对方') + ' 回复' +
        (flowWaitLabel(t.sentAtMs) ? ' · ' + flowWaitLabel(t.sentAtMs) : '') + ' · ' + reqText;
    } else {
      mainText = reqText;
    }
    line2.append(document.createTextNode(mainText));
    const reps = t.allReplies || [];
    if (reps.length) {
      const last = reps[reps.length - 1];
      const del = rmReplyDelivery(last);
      line2.append(el('span', {
        class: 'xreply',
        text: '回复' + (del ? '（' + del.label + '）' : '') + '：' + (last.text || '（空回复）')
      }));
    } else if (t.replied) {
      line2.append(el('span', { class: 'xreply', text: '已回复（回复原文已超过保留期）' }));
    }
    const side = el('div', { class: 'side' },
      el('span', { title: exactTime(t.ts || t.sentAtMs), text: rmClock(t.ts || t.sentAtMs) }));
    if (otherKey && otherKey !== key && model.sessMap.has(otherKey)) {
      const other = model.sessMap.get(otherKey);
      side.append(el('button', {
        class: 'link-btn', type: 'button', dataset: { gotoSession: otherKey },
        title: '查看 ' + sessionLabel(other) + ' 的对话', text: '打开 ↗'
      }));
    }
    const foot = el('div', { class: 'xfoot' },
      el('span', { class: 'xid', text: 'ID ' + (t.id || '') }),
      el('button', { class: 'link-btn', type: 'button', dataset: { copyId: t.id || '' }, text: '复制 ID' }),
      el('button', { class: 'link-btn', type: 'button', dataset: { exportThread: t.id || '' }, text: '导出文本' }));
    return el('div', { class: 'xitem' + (st.key === 'failed' ? ' is-failed' : '') }, dir, line1, line2, side, foot);
  }

  function renderFlowsPanel(panel, s, model, flows) {
    const key = s.key;
    const list = (flows || []).slice().sort((a, b) =>
      (a.ts || a.sentAtMs || 0) - (b.ts || b.sentAtMs || 0) || String(a.id).localeCompare(String(b.id)));
    const sig = key + '|' + list.map((t) => {
      const st = t.status || flowThreadStatus(t);
      const reps = t.allReplies || [];
      const last = reps.length ? reps[reps.length - 1] : null;
      return [
        t.id || '', t.ts || 0, st.key, t.state || '', t.replied ? '1' : '0', t.reason || '', (t.text || '').length,
        reps.length, last ? [(last.id || ''), (last.sentAtMs || 0), (last.text || '').length,
          last.autoPending ? '1' : '0', last.autoDelivered ? '1' : '0', last.read ? '1' : '0'].join(':') : ''
      ].join(':');
    }).join('|');
    const d = detail;
    if (d && d.flowsSig === sig) return;
    if (d) d.flowsSig = sig;
    panel.replaceChildren();
    if (!list.length) {
      panel.append(el('div', { class: 'xempty' },
        el('strong', { text: '这个会话还没有与其他会话的交互记录。' }),
        el('span', { text: 'Agent 通过 Orbit MCP 互发消息后，相关请求与回复会显示在这里。' })));
      return;
    }
    const frag = document.createDocumentFragment();
    for (const t of list) frag.append(flowItemNode(t, key, model));
    panel.append(frag);
  }

  function selectSession(key) {
    if (!key) return;
    const s = sessionByKey(key);
    if (!s) { toast('该会话已不在列表中', true); return; }
    const changed = selectedKey !== key;
    selectedKey = key;
    wbAutoSelected = false;
    if (changed) {
      detailTab = 'talk';
      detailInfoOpen = false;
    }
    closePops();
    ensureDetail();
    markRead(key, Date.now());
    render();
    if (isNarrowLayout()) {
      const ws = $('workspace');
      if (ws && typeof ws.scrollIntoView === 'function') ws.scrollIntoView({ block: 'start' });
    }
  }

  function clearSelection() {
    selectedKey = '';
    wbAutoSelected = false;
    detailTab = 'talk';
    closePops();
    render();
    if (isNarrowLayout()) {
      const ws = $('workspace');
      if (ws && typeof ws.scrollIntoView === 'function') ws.scrollIntoView({ block: 'start' });
    }
  }

  async function openSession(key) {
    if (!DETAIL_OPEN[sessionByKey(key)?.agent]) return;
    const busyKey = 'open:' + key;
    if (busy.has(busyKey)) return;
    busy.add(busyKey);
    render();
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
      render();
    }
  }

  async function sendMessage(key) {
    const target = sessionByKey(key);
    if (!canReply(target)) return;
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
      toast(mailboxIDs.has(target.agent) ? '文字已写入收件箱，等待客户端调用 read_inbox 拉取' : '消息已加入发送队列');
      await refresh();
    } catch (err) {
      toast(err.message, true);
    } finally {
      busy.delete(busyKey);
      render();
    }
  }

  /* ---------- markdown rendering (DOM-only, no raw HTML) ---------- */

  function isSafeUrl(url) {
    const u = String(url || '').trim();
    if (!u) return false;
    return /^https?:\/\//i.test(u) || /^mailto:/i.test(u);
  }

  function matchLink(src, i) {
    if (src[i] !== '[') return null;
    let j = i + 1;
    let depth = 0;
    for (; j < src.length; j++) {
      const c = src[j];
      if (c === '\\') { j++; continue; }
      if (c === '[') depth++;
      else if (c === ']') {
        if (depth === 0) break;
        depth--;
      } else if (c === '\n') return null;
    }
    if (j >= src.length || src[j] !== ']' || src[j + 1] !== '(') return null;
    let k = j + 2;
    let pdepth = 0;
    let url = '';
    for (; k < src.length; k++) {
      const c = src[k];
      if (c === '(') { pdepth++; url += c; continue; }
      if (c === ')') {
        if (pdepth === 0) break;
        pdepth--; url += c; continue;
      }
      if (c === '\n' || /\s/.test(c)) return null;
      url += c;
    }
    if (k >= src.length || src[k] !== ')') return null;
    return { label: src.slice(i + 1, j), url: url.trim(), end: k + 1 };
  }

  function appendInline(parent, text, opts) {
    const preview = !!(opts && opts.preview);
    const inLink = !!(opts && opts.inLink);
    const src = String(text == null ? '' : text);
    let i = 0;
    const n = src.length;
    let buf = '';
    const flush = () => {
      if (buf) { parent.append(document.createTextNode(buf)); buf = ''; }
    };
    while (i < n) {
      const ch = src[i];
      if (ch === '\n') {
        flush();
        if (preview) parent.append(document.createTextNode(' '));
        else parent.append(document.createElement('br'));
        i++;
        continue;
      }
      if (ch === '!' && src[i + 1] === '[') {
        const m = matchLink(src, i + 1);
        if (m) {
          flush();
          const alt = m.label || '图片';
          parent.append(document.createTextNode(alt));
          if (!preview) parent.append(el('span', { class: 'md-img', text: '图片', title: m.url }));
          i = m.end;
          continue;
        }
      }
      if (ch === '[' && !inLink) {
        const m = matchLink(src, i);
        if (m) {
          flush();
          const label = m.label || m.url;
          if (!preview && isSafeUrl(m.url)) {
            const a = el('a', { href: m.url, target: '_blank', rel: 'noopener noreferrer' });
            appendInline(a, label, { preview: false, inLink: true });
            parent.append(a);
          } else {
            appendInline(parent, label, { preview, inLink });
          }
          i = m.end;
          continue;
        }
      }
      if (ch === '`') {
        let run = 0;
        while (src[i + run] === '`') run++;
        const fence = '`'.repeat(run);
        const close = src.indexOf(fence, i + run);
        if (close !== -1) {
          flush();
          parent.append(el('code', { text: src.slice(i + run, close) }));
          i = close + run;
          continue;
        }
      }
      if (ch === '*' || ch === '_') {
        const marker3 = ch.repeat(3);
        const marker2 = ch.repeat(2);
        let marker = ch;
        if (src.substr(i, 3) === marker3) marker = marker3;
        else if (src.substr(i, 2) === marker2) marker = marker2;
        const end = src.indexOf(marker, i + marker.length);
        if (end > i + marker.length) {
          let ok = true;
          if (marker === '_' || marker === '__' || marker === '___') {
            const before = i > 0 ? src[i - 1] : ' ';
            const after = src[end + marker.length] || ' ';
            if (/[A-Za-z0-9]/.test(before) && /[A-Za-z0-9]/.test(after)) ok = false;
          }
          if (ok) {
            flush();
            const inner = src.slice(i + marker.length, end);
            const node = marker.length >= 2 ? el('strong') : el('em');
            appendInline(node, inner, { preview, inLink });
            parent.append(node);
            i = end + marker.length;
            continue;
          }
        }
      }
      buf += ch;
      i++;
    }
    flush();
  }

  function appendCodeBlock(parent, codeText, lang) {
    const pre = el('pre');
    const head = el('div', { class: 'code-head' });
    head.append(el('span', { class: 'code-lang', text: lang || 'text' }));
    const copyBtn = el('button', { class: 'copy-btn code-copy', type: 'button', text: '复制', title: '复制代码' });
    copyBtn.addEventListener('click', () => copyText(codeText, '已复制代码'));
    head.append(copyBtn);
    const code = el('code', { text: codeText });
    pre.append(head, code);
    parent.append(pre);
  }

  function isMdBlockStart(line) {
    if (!line) return false;
    if (/^\s{0,3}(#{1,6})\s+/.test(line)) return true;
    if (/^\s{0,3}(```+|~~~+)/.test(line)) return true;
    if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) return true;
    if (/^\s{0,3}>\s?/.test(line)) return true;
    if (/^\s{0,3}[-*+]\s+/.test(line)) return true;
    if (/^\s{0,3}\d+[.)]\s+/.test(line)) return true;
    return false;
  }

  // GFM pipe-table helpers: split cells while keeping escaped pipes and
  // pipes inside inline code spans intact; raw HTML is never interpreted.
  function splitTableRow(line) {
    const raw = String(line == null ? '' : line).trim();
    if (!raw) return [];
    const cells = [];
    let cur = '';
    for (let i = 0; i < raw.length; i++) {
      const ch = raw[i];
      if (ch === '\\' && raw[i + 1] === '|') {
        cur += '|';
        i++;
        continue;
      }
      if (ch === '`') {
        let run = 1;
        while (raw[i + run] === '`') run++;
        const fence = '`'.repeat(run);
        const close = raw.indexOf(fence, i + run);
        if (close !== -1) {
          cur += raw.slice(i, close + run);
          i = close + run - 1;
          continue;
        }
        cur += fence;
        i += run - 1;
        continue;
      }
      if (ch === '|') {
        cells.push(cur.trim());
        cur = '';
        continue;
      }
      cur += ch;
    }
    cells.push(cur.trim());
    if (raw.startsWith('|') && cells.length && cells[0] === '') cells.shift();
    if (raw.endsWith('|') && cells.length && cells[cells.length - 1] === '') cells.pop();
    return cells;
  }

  function tableDelimiterAligns(line) {
    if (!line || line.indexOf('|') === -1) return null;
    const cells = splitTableRow(line);
    if (!cells.length) return null;
    const aligns = [];
    for (const c of cells) {
      if (!/^:?-+:?$/.test(c)) return null;
      const left = c.startsWith(':');
      const right = c.endsWith(':');
      aligns.push(left && right ? 'center' : (right ? 'right' : 'left'));
    }
    return aligns;
  }

  function isMdTableStart(lines, idx) {
    if (!lines || idx < 0 || idx + 1 >= lines.length) return false;
    const head = lines[idx];
    const delim = lines[idx + 1];
    if (!head || head.indexOf('|') === -1 || !delim || delim.indexOf('|') === -1) return false;
    if (/^\s{0,3}(`{3,}|~{3,})/.test(head)) return false;
    const aligns = tableDelimiterAligns(delim);
    if (!aligns) return false;
    const headCells = splitTableRow(head);
    return headCells.length > 0 && headCells.length === aligns.length;
  }

  function appendMarkdownTable(container, lines, start) {
    const aligns = tableDelimiterAligns(lines[start + 1]) || [];
    const headCells = splitTableRow(lines[start]);
    const n = lines.length;
    let i = start + 2;
    const bodyRows = [];
    while (i < n) {
      const raw = lines[i];
      if (!raw.trim()) break;
      if (raw.indexOf('|') === -1) break;
      if (isMdBlockStart(raw)) break;
      bodyRows.push(splitTableRow(raw));
      i++;
    }
    const wrap = el('div', {
      class: 'md-table-wrap', role: 'group', 'aria-label': '表格（可横向滚动）', tabindex: '0'
    });
    const table = el('table');
    const thead = el('thead');
    const headRow = el('tr');
    headCells.forEach((cell, c) => {
      const th = el('th', { scope: 'col' });
      if (aligns[c]) th.className = 'md-al-' + aligns[c];
      appendInline(th, cell, {});
      headRow.append(th);
    });
    thead.append(headRow);
    table.append(thead);
    const tbody = el('tbody');
    for (const row of bodyRows) {
      const tr = el('tr');
      for (let c = 0; c < headCells.length; c++) {
        const td = el('td');
        if (aligns[c]) td.className = 'md-al-' + aligns[c];
        const cell = c < row.length ? row[c] : '';
        if (cell) appendInline(td, cell, {});
        tr.append(td);
      }
      tbody.append(tr);
    }
    table.append(tbody);
    wrap.append(table);
    container.append(wrap);
    return i;
  }

  function renderMarkdown(container, text, opts) {
    const src = String(text == null ? '' : text).replace(/\r\n?/g, '\n');
    const lines = src.split('\n');
    const n = lines.length;
    let i = 0;
    while (i < n) {
      const line = lines[i];
      if (!line.trim()) { i++; continue; }
      const fence = line.match(/^\s{0,3}(`{3,}|~{3,})\s*([^\s`]*)\s*$/);
      if (fence) {
        const fchar = fence[1][0];
        const flen = fence[1].length;
        const lang = (fence[2] || '').trim();
        i++;
        const codeLines = [];
        while (i < n) {
          const close = lines[i].match(/^\s{0,3}(`{3,}|~{3,})\s*$/);
          if (close && close[1][0] === fchar && close[1].length >= flen) { i++; break; }
          codeLines.push(lines[i]);
          i++;
        }
        appendCodeBlock(container, codeLines.join('\n'), lang);
        continue;
      }
      const heading = line.match(/^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/);
      if (heading) {
        const level = Math.min(4, heading[1].length);
        const h = el('h' + level);
        appendInline(h, heading[2], {});
        container.append(h);
        i++;
        continue;
      }
      if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) {
        container.append(el('hr'));
        i++;
        continue;
      }
      if (/^\s{0,3}>\s?/.test(line)) {
        const qLines = [];
        while (i < n && /^\s{0,3}>\s?/.test(lines[i])) {
          qLines.push(lines[i].replace(/^\s{0,3}>\s?/, ''));
          i++;
        }
        const bq = el('blockquote');
        renderMarkdown(bq, qLines.join('\n'), {});
        container.append(bq);
        continue;
      }
      if (/^\s{0,3}[-*+]\s+/.test(line)) {
        const ul = el('ul');
        while (i < n && /^\s{0,3}[-*+]\s+/.test(lines[i])) {
          const li = el('li');
          appendInline(li, lines[i].replace(/^\s{0,3}[-*+]\s+/, ''), {});
          ul.append(li);
          i++;
        }
        container.append(ul);
        continue;
      }
      if (/^\s{0,3}\d+[.)]\s+/.test(line)) {
        const m = line.match(/^\s{0,3}(\d+)[.)]\s+/);
        const ol = el('ol');
        if (m && Number(m[1]) !== 1) ol.setAttribute('start', m[1]);
        while (i < n && /^\s{0,3}\d+[.)]\s+/.test(lines[i])) {
          const li = el('li');
          appendInline(li, lines[i].replace(/^\s{0,3}\d+[.)]\s+/, ''), {});
          ol.append(li);
          i++;
        }
        container.append(ol);
        continue;
      }
      if (isMdTableStart(lines, i)) {
        i = appendMarkdownTable(container, lines, i);
        continue;
      }
      const pLines = [line];
      i++;
      while (i < n && lines[i].trim() && !isMdBlockStart(lines[i]) && !isMdTableStart(lines, i)) {
        pLines.push(lines[i]);
        i++;
      }
      const p = el('p');
      appendInline(p, pLines.join('\n'), {});
      container.append(p);
    }
    if (opts && opts.truncated) {
      container.append(el('div', { class: 'md-trunc', text: '…（已截断）' }));
    }
  }

  function appendPreviewMd(parent, text) {
    let src = String(text == null ? '' : text).replace(/\r\n?/g, '\n');
    if (src.length > 600) src = src.slice(0, 600);
    const lines = src.split('\n');
    let inFence = false;
    let fenceFirst = '';
    let first = true;
    const gap = () => {
      if (!first) parent.append(document.createTextNode(' '));
      first = false;
    };
    for (let i = 0; i < lines.length; i++) {
      const line = lines[i];
      if (/^\s*(```+|~~~+)/.test(line)) {
        if (!inFence) {
          inFence = true;
          fenceFirst = '';
        } else {
          inFence = false;
          if (fenceFirst) { gap(); parent.append(document.createTextNode(fenceFirst)); }
        }
        continue;
      }
      if (inFence) {
        if (!fenceFirst && line.trim()) fenceFirst = line.trim();
        continue;
      }
      if (!line.trim()) continue;
      if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(line)) continue;
      if (/^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(line)) continue;
      if (/^\s{0,3}#{1,6}\s+/.test(line)) {
        gap();
        const span = el('span', { class: 'pv-h' });
        span.append(document.createTextNode('▍'));
        appendInline(span, line.replace(/^\s{0,3}#{1,6}\s+/, '').replace(/\s+#+\s*$/, ''), { preview: true });
        parent.append(span);
        continue;
      }
      if (/^\s{0,3}>\s?/.test(line)) {
        gap();
        parent.append(el('span', { class: 'pv-li', text: '｜' }));
        appendInline(parent, line.replace(/^\s{0,3}>\s?/, ''), { preview: true });
        continue;
      }
      if (/^\s{0,3}[-*+]\s+/.test(line)) {
        gap();
        parent.append(el('span', { class: 'pv-li', text: '· ' }));
        appendInline(parent, line.replace(/^\s{0,3}[-*+]\s+/, ''), { preview: true });
        continue;
      }
      if (/^\s{0,3}\d+[.)]\s+/.test(line)) {
        gap();
        parent.append(el('span', { class: 'pv-li', text: '· ' }));
        appendInline(parent, line.replace(/^\s{0,3}\d+[.)]\s+/, ''), { preview: true });
        continue;
      }
      gap();
      appendInline(parent, line, { preview: true });
    }
    if (inFence && fenceFirst) {
      gap();
      parent.append(document.createTextNode(fenceFirst));
    }
  }

  /* ---------- clipboard / thread export ---------- */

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

  function threadText(m) {
    const st = flowThreadStatus(m);
    const lines = [];
    lines.push((m.orphan ? 'Orbit 回复线程 ' : 'Orbit 消息线程 ') + (m.id || ''));
    lines.push('状态: ' + st.label);
    lines.push('时间: ' + (exactTime(m.sentAtMs) || '—'));
    lines.push('发送方: ' + agentName(m.fromAgent) + ' · ' + (m.fromTitle || m.fromSessionId || m.fromKey || ''));
    lines.push('接收方: ' + agentName(m.toAgent) + ' · ' + (m.toTitle || m.toSessionId || m.toKey || ''));
    if (m.reason) lines.push('失败原因: ' + m.reason);
    lines.push('');
    lines.push('=== 请求 ===');
    lines.push(m.orphan ? '（请求原文已超过保留期，仅保留回复）' : (m.text || '（空消息）'));
    const replies = Array.isArray(m.replies) ? m.replies : [];
    if (replies.length) {
      for (const r of replies) {
        lines.push('');
        lines.push('=== 回复 · ' + agentName(r.fromAgent || m.toAgent) + ' · ' + (exactTime(r.sentAtMs) || '—') + ' ===');
        const del = rmReplyDelivery(r);
        if (del) lines.push('投递状态: ' + del.label);
        lines.push(r.text || '（空回复）');
      }
    } else if (m.replied) {
      lines.push('');
      lines.push('=== 回复 ===');
      lines.push('（已回复，但回复内容已超过 1 小时保留期，未保留原文）');
    }
    lines.push('');
    return lines.join('\r\n');
  }

  function downloadText(filename, text) {
    try {
      const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename;
      document.body.append(a);
      a.click();
      a.remove();
      setTimeout(() => { try { URL.revokeObjectURL(url); } catch (err) { /* ignore */ } }, 1000);
      return true;
    } catch (err) {
      return false;
    }
  }

  function exportThreadById(id) {
    if (!id) return;
    let m = (wbModel && wbModel.threadById && wbModel.threadById.get(id)) || null;
    if (!m) {
      const list = (state && state.agentMessages) || [];
      m = list.find(x => x && x.id === id && !x.replyTo) || null;
      if (!m) {
        for (const x of list) {
          if (x && (x.replies || []).some(r => r && r.id === id)) { m = x; break; }
        }
      }
    }
    if (!m) { toast('找不到这条线程', true); return; }
    const text = threadText(m);
    const safe = String(m.id).replace(/[^a-zA-Z0-9_-]/g, '_').slice(-24) || 'thread';
    const name = 'orbit-thread-' + safe + '.txt';
    if (downloadText(name, text)) toast('已导出 ' + name);
    else copyText(text, '已复制线程文本');
  }

  /* ---------- agent clients ---------- */

  function clientStatus(c) {
    if (!c.count) return c.hooksInstalled || c.mcpInstalled ? '待机' : '未接入';
    return c.activity === 'idle' ? '待机' : STATUS[c.activity].label;
  }

  function renderLocalAgents(clients) {
    const group = $('local-agents');
    setHidden(group, !clients.length);
    const signature = clients.map(c => [c.agent, c.count, c.pairedCount, c.pendingMail, clientStatus(c)]).join('|');
    if (group.dataset.list === signature) return;
    group.dataset.list = signature;
    setText($('local-summary'), '本机 Agent · ' + clients.length + ' 个已检测');
    $('local-list').replaceChildren(...clients.map(c =>
      el('div', {class:'local-agent', dataset:{agent:c.agent}},
        HudBot.create(c.agent, c.activity),
        el('span', {text:AGENT_LABEL[c.agent]}),
        el('small', {text:(c.limited ? mailboxSummary(c) + ' · ' : '') + clientStatus(c)}))));
  }

  function mailboxSummary(c) {
    if (c.pendingMail) return c.pendingMail + ' 条待取';
    return c.pairedCount ? c.pairedCount + ' 个已配对' : '仅状态';
  }

  function mailboxStatus(s) {
    if (!hasMailbox(s)) return '未配对';
    return '已配对' + (s.inboxPending ? ' · ' + s.inboxPending + ' 条待取' : '') + (s.mailboxUntil ? ' · ' + exactTime(s.mailboxUntil) + ' 到期' : '');
  }

  function mailboxExample(agent) {
    const location = el('div', { class: 'meta-line' });
    const snippet = el('pre', { class: 'mono', tabindex: '0' });
    const example = el('details', { class: 'mailbox-config' },
      el('summary', { text: '查看 MCP 配置示例（手动编辑）' }),
      el('div', { class: 'meta-line', text: '在编辑器中合并以下配置，保留已有条目。Orbit 不会自动写入。' }),
      location, snippet);
    example.addEventListener('toggle', async () => {
      if (!example.open || snippet.textContent || example.hasAttribute('aria-busy')) return;
      example.setAttribute('aria-busy', 'true');
      setText(location, '正在读取示例…');
      try {
        const data = await api('/api/mailbox/config/' + encodeURIComponent(agent));
        if (typeof data.location !== 'string' || typeof data.snippet !== 'string' || !data.snippet) throw new Error();
        setText(location, '配置位置：' + data.location);
        setText(snippet, data.snippet);
      } catch {
        setText(location, '读取示例失败，请收起后重新展开。');
      } finally {
        example.removeAttribute('aria-busy');
      }
    });
    return example;
  }

  function createMailbox(agent) {
    const select = el('select', { class: 'mailbox-session', 'aria-label': '选择 ' + AGENT_LABEL[agent] + ' 状态会话' });
    const code = el('input', { class: 'mailbox-code', type: 'password', autocomplete: 'off',
      placeholder: '8 位配对码', 'aria-label': '8 位配对码', spellcheck: 'false' });
    const pair = el('button', { class: 'btn primary mailbox-pair', type: 'button', text: '配对' });
    const revoke = el('button', { class: 'btn danger mailbox-revoke', type: 'button', text: '解除配对' });
    const view = el('button', { class: 'btn mailbox-view', type: 'button', text: '在工作台查看' });
    const status = el('div', { class: 'meta-line mailbox-status', role: 'status' });
    const node = el('section', { class: 'mailbox' },
      el('strong', { text: 'MCP 收件箱' }), mailboxExample(agent),
      el('div', { class: 'meta-line', text: '选择状态会话，在对应客户端调用 request_pairing 获取 8 位码，2 分钟内完成配对。' }),
      select, status, el('div', { class: 'actions' }, code, pair, view, revoke),
      el('div', { class: 'meta-line', text: '客户端可调用 read_inbox 立即取件，或传入 wait: 20 等信最多 20 秒。来信即返回，不会启动已关闭的客户端。每个连接可有多个收件箱，每个会话只能配对一个。配对最长 8 小时，退出后需重新配对。' }));

    let optionsKey = '';
    let pending = false;
    const sessions = () => inventory?.get(agent)?.statusSessions || [];
    const selected = () => sessions().find(s => s.key === select.value);
    const ended = s => s.lastEvent === 'SessionEnd' || s.lastEventAt === 0;
    function update() {
      const list = sessions();
      const signature = JSON.stringify(list.map(s => [s.key, s.sessionId, hasMailbox(s), ended(s)]));
      if (optionsKey !== signature) {
        optionsKey = signature;
        const previous = select.value;
        select.replaceChildren(el('option', { value: '', text: list.length ? '选择状态会话' : '尚未检测到状态会话' }),
          ...list.map(s => el('option', { value: s.key,
            text: (hasMailbox(s) ? '已配对 · ' : ended(s) ? '需更新状态 · ' : '') + s.sessionId })));
        if (list.some(s => s.key === previous)) select.value = previous;
      }
      const s = selected();
      const paired = s && hasMailbox(s);
      const inactive = s && !paired && ended(s);
      if (!s || paired || inactive) code.value = '';
      select.disabled = pending || !list.length;
      code.disabled = pair.disabled = pending || !s || paired || inactive;
      revoke.disabled = view.disabled = pending || !paired;
      setHidden(code, paired);
      setHidden(pair, paired);
      setHidden(revoke, !paired);
      setHidden(view, !paired);
      setHidden(status, !s);
      setText(status, inactive ? '请先在客户端产生新的会话事件，再申请配对码。' : s ? mailboxStatus(s) : '');
    }

    async function changePairing(remove) {
      const s = selected();
      if (pending || !node.isConnected || !s || hasMailbox(s) !== remove) return;
      if (!remove && ended(s)) return;
      const body = { sessionKey: s.key };
      if (!remove) {
        if (!/^[A-Za-z0-9]{8}$/.test(code.value.trim())) {
          toast('请输入 8 位配对码', true);
          code.focus();
          return;
        }
        body.code = code.value.trim();
        code.value = '';
      }
      pending = true;
      update();
      try {
        const result = await api(remove ? '/api/mailbox/revoke' : '/api/mailbox/pair', { method: 'POST', body });
        if (result?.ok !== true) throw new Error();
        toast(remove ? '已解除收件箱配对' : '收件箱已配对，可在工作台发送文字');
        await refresh();
      } catch {
        // 配对请求的错误响应可能回显输入，不展示原文。
        toast(remove ? '解除配对失败，请刷新状态后重试' : '配对失败，请核对会话并重新获取配对码', true);
      } finally {
        pending = false;
        update();
      }
    }
    select.addEventListener('change', () => { code.value = ''; update(); });
    pair.addEventListener('click', () => changePairing(false));
    revoke.addEventListener('click', () => changePairing(true));
    code.addEventListener('keydown', e => {
      if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); changePairing(false); }
    });
    view.addEventListener('click', () => {
      const s = selected();
      if (!node.isConnected || !s || !hasMailbox(s)) return;
      selectSession(s.key);
      setView('workbench', true);
    });
    return { node, update, code };
  }

  function configuration(c) {
    return [c.supportsHook && 'Hooks', c.supportsMcp && 'MCP'].filter(Boolean).join(' + ');
  }

  function isConnected(c) {
    return !!(c.hooksInstalled || c.mcpInstalled) && (!c.supportsHook || c.hooksInstalled) &&
      (!c.supportsMcp || c.mcpInstalled);
  }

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
    const bot = HudBot.create(c.agent, c.activity);
    botHost.append(bot);
    const title = el('strong', { class: 'title' });
    const sub = el('span', { class: 'client-sub' });
    const titleBox = el('span', { class: 'client-title' }, title, sub);
    const statePill = el('span', { class: 'pill' });
    const chevron = el('span', { class: 'client-chevron', text: '›', 'aria-hidden': 'true' });
    const head = el('button', {
      class: 'client-head', type: 'button', 'aria-expanded': 'false'
    }, botHost, titleBox, statePill, chevron);
    const capabilities = el('div', {class:'client-capabilities'});
    const path = el('div', { class: 'meta mono config-path' });
    const chips = el('div', { class: 'chips' });
    const note = el('div', { class: 'meta-line note' });
    const installBtn = el('button', { class: 'btn primary', on: { click: () => clientAction(c, 'install') } });
    const uninstallBtn = el('button', { class: 'btn danger', text: '卸载', on: { click: () => clientAction(c, 'uninstall') } });
    const actions = el('div', { class: 'actions' }, installBtn, uninstallBtn);
    const body = el('div', { class: 'client-body hidden' }, capabilities, path, chips, note, actions);
    const mailbox = c.limited ? createMailbox(c.agent) : null;
    if (mailbox) body.append(mailbox.node);
    const bodyId = 'client-body-' + String(c.agent || '').replace(/[^a-zA-Z0-9_-]/g, '_');
    body.id = bodyId;
    head.setAttribute('aria-controls', bodyId);
    card.append(head, body);
    card._refs = { bot, title, sub, statePill, capabilities, path, chips, note, installBtn, uninstallBtn, actions, head, body, mailbox };
    card._chipsKey = '';
    card._open = false;
    head.addEventListener('click', () => {
      card._open = !card._open;
      if (!card._open && mailbox) mailbox.code.value = '';
      applyClientOpen(card);
    });
    return card;
  }

  function updateClient(card, c) {
    const r = card._refs;
    setText(r.title, AGENT_LABEL[c.agent]);
    const manual = manualIDs.has(c.agent);
    const config = configuration(c);
    const connected = isConnected(c);
    const partial = !connected && (!!c.hooksInstalled || !!c.mcpInstalled);
    setText(r.statePill, c.pairedCount ? '已配对' : connected ? '已接入' : partial ? '部分接入' : manual && c.count ? '已收到状态' : '未接入');
    r.statePill.className = 'pill ' + (connected || c.pairedCount ? 'done' : 'idle');
    HudBot.setState(r.bot, c.activity);
    const activity = c.count ? clientStatus(c) + ' · ' + c.count + ' 个会话' :
      (connected || partial ? '待机 · 暂无会话' : '暂无会话');
    setText(r.sub, [activity, c.limited && mailboxSummary(c), manual ? '手动模板' : config].filter(Boolean).join(' · '));
    const parts = [];
    if (manual) parts.push('按示例模板手动配置，Orbit 不自动写入');
    else if (c.supportsHook) parts.push(c.hooksInstalled ? 'Hooks 已安装' : c.otherHookPath ? 'Hooks 指向其他 Orbit 路径，仍可显示收到的状态' : 'Hooks 未安装');
    if (c.limited) {
      parts.push('未配对时仅同步状态。配对后也不支持审批、后台任务或跳转到客户端。');
      r.mailbox.update();
    } else {
      if (c.supportsMcp) parts.push(c.mcpInstalled ? 'MCP 已配置' : 'MCP 未配置');
      parts.push(c.supportsHook && c.supportsBlock ? '可处理支持的审批请求' : 'Hooks 不提供面板审批');
    }
    setText(r.capabilities, parts.join(' · '));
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
    const note = (c.note || '').replace('本机未安装 Claude Code，尚未真机实测；', '')
      .replace('仅上报状态，不支持审批、续写或 MCP。', '')
      .replace('Hook 只上报状态，可另行配对 MCP 收件箱。不处理审批或自动续写。', '');
    setText(r.note, note);
    setHidden(r.note, !note);
    const installKey = 'client:' + c.agent + ':install';
    const uninstallKey = 'client:' + c.agent + ':uninstall';
    const blocked = busy.has(installKey) || busy.has(uninstallKey);
    setHidden(r.actions, !config);
    setHidden(r.installBtn, !config);
    setHidden(r.uninstallBtn, !config || !(c.hooksInstalled || c.mcpInstalled));
    r.installBtn.className = 'btn ' + (connected ? '' : 'primary');
    r.installBtn.disabled = blocked || !config;
    const installLabel = (connected ? '重新安装 ' : '安装 ') + config;
    setText(r.installBtn, busy.has(installKey) ? '处理中…' : installLabel);
    r.uninstallBtn.disabled = blocked || r.uninstallBtn.hidden;
    const uninstallLabel = '移除 ' + config;
    setText(r.uninstallBtn, busy.has(uninstallKey) ? '处理中…' : uninstallLabel);
    applyClientOpen(card);
  }

  async function clientAction(c, action) {
    c = inventory?.get(c.agent);
    if (!c || !configuration(c) || (action === 'uninstall' && !c.hooksInstalled && !c.mcpInstalled)) return;
    const key = 'client:' + c.agent + ':' + action;
    if (busy.has(key)) return;
    busy.add(key);
    render();
    try {
      await api('/api/clients/' + encodeURIComponent(c.agent) + '/' + action, { method: 'POST', body: {} });
      toast(AGENT_LABEL[c.agent] + ' · 已' + (action === 'install' ? '写入 ' : '移除 ') + configuration(c) + ' 配置');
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
    if (!inventory?.has('minimax-code')) return;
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

  /* ---------- desktop HUD ---------- */

  let refreshHUD;

  function initHUD() {
    const card = $('hud-card');
    const controls = $('hud-controls');
    const monitor = $('hud-monitor');
    const status = $('hud-status');
    const ranges = [
      ['scale', '缩放', 70, 140], ['offset', '沿边位置', 5, 95],
      ['icons', '角色不透明度', 35, 100], ['text', '文字不透明度', 0, 100],
      ['opacity', '底板不透明度', 0, 100], ['outline', '描边不透明度', 0, 100]
    ];
    for (const [value, text] of Object.entries(THEMES)) $('hud-theme').append(el('option', { value, text }));
    for (const [name, label, min, max] of ranges) {
      const id = 'hud-' + name;
      $('hud-ranges').append(el('div', { class: 'hud-range' },
        el('label', { class: 'field-label', for: id, text: label }),
        el('output', { id: id + '-value', for: id }),
        el('input', { id, name, type: 'range', min, max })
      ));
    }
    const fields = controls.querySelectorAll('select, input');
    let desktop = null;
    let screenKey = '';
    let pending = {};
    let sending = null;
    let timer = null;

    function percentField(name) { return name === 'scale' || name === 'offset'; }

    function showStatus(text, tone) {
      setText(status, text);
      status.className = 'pill ' + tone;
    }

    let roleSignature = '';
    let roleHidden = new Set();
    function pinRole(id) {
      if (id && !installedIDs().includes(id)) return;
      const patch = {firstAgent: id};
      if (roleHidden.has(id)) patch.hiddenAgents = agentIDs.filter(key => key !== id && roleHidden.has(key)).join(',');
      change(patch);
    }
    $('resetRoles').onclick = () => change({firstAgent: '', agentOrder: '',
      hiddenAgents: agentIDs.filter(id => roleHidden.has(id) && !installedIDs().includes(id)).join(',')});

    function paintRoles(dock) {
      const enabled = typeof dock.agentOrder === 'string' && typeof dock.hiddenAgents === 'string';
      $('roleSettings').hidden = !enabled || !state;
      const installed = installedIDs();
      const presence = installed.map(id => inventory ? clientStatus(inventory.get(id)) : '');
      const signature = JSON.stringify([dock.agentOrder, dock.hiddenAgents, dock.firstAgent, installed, presence, !!state]);
      if (signature === roleSignature) return;
      roleSignature = signature;
      const catalog = inventory ? agentIDs : legacyIDs;
      const pin = installed.includes(dock.firstAgent) ? dock.firstAgent : '';
      const full = [...new Set([pin, ...(dock.agentOrder || '').split(','), ...catalog])].filter(id => catalog.includes(id));
      const ids = full.filter(id => installed.includes(id));
      $('hud-firstAgent').replaceChildren(el('option',{value:'', text:'按列表顺序'}),
        ...installed.map(value => el('option',{value, text:AGENT_LABEL[value]})));
      setHidden($('hud-firstAgent').parentElement, !ids.length || !state);
      roleHidden = new Set((dock.hiddenAgents || '').split(',').filter(Boolean));
      if (!enabled) return;
      const list = $('roleList');
      const focused = document.activeElement;
      const focusID = focused?.closest('.role-row')?.dataset.role;
      const focusAction = focused?.dataset.action;
      list.replaceChildren();
      ids.forEach((id, i) => {
        const name = AGENT_LABEL[id];
        const visible = !roleHidden.has(id);
        const row = document.createElement('div');
        row.dataset.role = id;
        row.className = 'role-row' + (visible ? '' : ' is-hidden');
        const client = inventory?.get(id);
        const label = el('span', {class: 'role-name', text: name});
        if (client) label.append(el('small', {class:'role-presence', text:clientStatus(client)}));
        row.append(HudBot.create(id, client?.activity || 'idle'), label);
        function button(action, title, text, run, disabled = false) {
          const b = document.createElement('button');
          b.type = 'button';
          b.className = 'btn sm';
          b.dataset.action = action;
          b.textContent = text;
          b.title = title + name;
          b.setAttribute('aria-label', b.title);
          b.disabled = disabled;
          b.onclick = run;
          row.append(b);
          return b;
        }
        const toggle = button('toggle', '显示', visible ? '显示' : '隐藏', () => {
          const hidden = agentIDs.filter(key => key === id ? visible : roleHidden.has(key));
          change({hiddenAgents: hidden.join(',')});
        });
        toggle.setAttribute('aria-pressed', String(visible));
        toggle.title = (visible ? '隐藏' : '显示') + name;
        function move(to) {
          const next = ids.slice();
          [next[i], next[to]] = [next[to], next[i]];
          let index = 0;
          const order = full.map(key => installed.includes(key) ? next[index++] : key);
          change({firstAgent: '', agentOrder: order.join(',')});
        }
        button('up', '上移', '↑', () => move(i - 1), i === 0);
        button('down', '下移', '↓', () => move(i + 1), i === ids.length - 1);
        list.append(row);
        if (focusID === id) (row.querySelector('[data-action="' + focusAction + '"]:enabled') || toggle).focus({preventScroll:true});
      });
      $('resetRoles').hidden = !ids.length;
      $('resetRoles').disabled = !(installed.includes(dock.firstAgent) || dock.agentOrder || ids.some(id => roleHidden.has(id)));
      $('roleHint').textContent = !ids.length ? '未检测到已安装的 Agent。' :
        (ids.every(id => roleHidden.has(id)) ? '已全部隐藏，平时显示待机机器人。' : '只调整桌面角色，会话列表保持不变。') + '待审批或出错时会临时显示。手动排序会取消首位固定。';
    }

    function paint() {
      if (!desktop) return;
      const screens = desktop.screens || [];
      const dock = { monitor: '', ...desktop.dock, ...sending, ...pending };
      paintRoles(dock);
      $('hud-firstAgent').disabled = !Object.hasOwn(dock, 'firstAgent') || !installedIDs().length;
      if (!installedIDs().includes(dock.firstAgent)) dock.firstAgent = '';
      const missing = dock.monitor && !screens.some(s => s.id === dock.monitor);
      const key = JSON.stringify([screens, missing ? dock.monitor : '']);
      if (key !== screenKey) {
        screenKey = key;
        monitor.replaceChildren(el('option', { value: '', text: '跟随主屏' }));
        for (const s of screens) {
          if (s.id) monitor.append(el('option', { value: s.id, text: s.name }));
        }
        if (missing) monitor.append(el('option', { value: dock.monitor, text: '指定屏幕已断开', disabled: true }));
      }
      for (const input of fields) {
        const name = input.name;
        const value = dock[name];
        if (input.type === 'radio') input.checked = input.value === value;
        else if (input.type === 'checkbox') input.checked = value;
        else if (input.type === 'range') {
          const pct = percentField(name) ? Math.round(value * 100) : value;
          if (input.valueAsNumber !== pct) input.value = pct;
          setText($(input.id + '-value'), pct + '%');
          input.setAttribute('aria-valuetext', pct + '%');
        } else if (input.value !== value) input.value = value;
      }
      const plate = ['glass', 'mini', 'edge'].includes(dock.mode);
      $('hud-quietIdle').disabled = dock.still;
      setHidden($('hud-opacity').parentElement, !plate);
      setHidden($('hud-outline').parentElement, !plate);
      setHidden($('hud-text').parentElement, dock.mode !== 'classic');
      const vertical = dock.edge === 'left' || dock.edge === 'right';
      setText(controls.querySelector('label[for="hud-offset"]'), vertical ? '沿边位置（从上到下）' : '沿边位置（从左到右）');
      const mode = controls.querySelector('input[name="mode"]:checked + strong');
      const screen = screens.find(s => s.id === desktop.active);
      const edge = $('hud-edge').selectedOptions[0];
      setText($('hud-summary'), [mode && mode.textContent, THEMES[dock.theme], edge && edge.textContent, screen && screen.name].filter(Boolean).join(' · '));
      if (sending || Object.keys(pending).length) showStatus('保存中…', 'working');
      else if (dock.hidden) showStatus('已隐藏', 'idle');
      else if (dock.through) showStatus('点击穿透', 'waiting_approval');
      else showStatus('可交互', 'done');
    }

    // Serialize reads and writes. Keep newer input overlaid until its own response arrives.
    async function sync() {
      if (!token || sending || timer) return;
      const write = Object.keys(pending).length > 0;
      if (!write && (!$('view-setup').classList.contains('is-active') || document.hidden)) return;
      sending = pending;
      pending = {};
      if (!desktop) showStatus('读取中…', 'working');
      try {
        const data = await api('/api/hud', write ? { method: 'POST', body: sending } : {});
        if (!data.dock) throw new Error();
        desktop = data;
        setHidden(controls, false);
        setHidden($('hud-feedback'), true);
        sending = null;
        paint();
      } catch (err) {
        sending = null;
        const offline = err.status === 503;
        if (offline) desktop = null;
        setHidden(controls, !desktop);
        paint();
        const message = offline ? '桌面灵动岛暂不可用。请确认已启动带灵动岛的 Orbit 桌面版。'
          : (write ? '设置未能保存，请重新读取后再试。' : '读取灵动岛设置失败，请稍后重试。');
        if (!desktop) setText($('hud-summary'), message);
        showStatus(offline ? '暂不可用' : (write ? '保存失败' : '读取失败'), offline ? 'idle' : 'error');
        setText($('hud-message'), message);
        setHidden($('hud-feedback'), false);
      }
      if (Object.keys(pending).length && !timer) sync();
    }

    function change(patch) {
      Object.assign(pending, patch);
      paint();
      clearTimeout(timer);
      timer = setTimeout(() => { timer = null; sync(); }, 140);
    }
    for (const input of fields) {
      input.addEventListener(input.type === 'range' ? 'input' : 'change', () => {
        const name = input.name;
        if (name === 'firstAgent') return pinRole(input.value);
        let value = input.value;
        if (input.type === 'checkbox') value = input.checked;
        if (input.type === 'range') value = input.valueAsNumber / (percentField(name) ? 100 : 1);
        change({ [name]: value });
      });
    }
    $('hud-restore').addEventListener('click', () => change({ hidden: false, through: false }));
    $('hud-retry').addEventListener('click', sync);
    $('hud-toggle').addEventListener('click', () => {
      const open = card.classList.toggle('is-open');
      $('hud-toggle').setAttribute('aria-expanded', String(open));
      setHidden($('hud-body'), !open);
      if (open) {
        sync();
        card.scrollIntoView({ block: 'nearest' });
      }
    });
    window.addEventListener('focus', sync);
    setInterval(() => {
      if (desktop && card.classList.contains('is-open')) sync();
    }, 4000);
    repaintRoles = paint;
    return sync;
  }

  /* ---------- shared time helpers ---------- */

  function pad2(n) { return n < 10 ? '0' + n : String(n); }

  function rmClock(ts, withSeconds) {
    if (!ts) return '';
    const d = new Date(ts);
    const hm = pad2(d.getHours()) + ':' + pad2(d.getMinutes());
    return withSeconds ? hm + ':' + pad2(d.getSeconds()) : hm;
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

  function rmReplyDelivery(rep) {
    if (rep.autoPending && !rep.autoDelivered && !rep.read) {
      return { key: 'delivering', label: '投递中', tone: 'working', glyph: FLOW_GLYPH.delivering };
    }
    if (rep.read) return { key: 'replied', label: '已读', tone: 'ok', glyph: FLOW_GLYPH.replied };
    if (rep.autoDelivered) return { key: 'delivered', label: '已送达', tone: 'ok', glyph: FLOW_GLYPH.delivered };
    return null;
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
    if (name !== 'setup' && name !== 'tasks') name = 'workbench';
    if (name !== 'setup') document.querySelectorAll('.mailbox-code').forEach(input => { input.value = ''; });
    document.querySelectorAll('.nav-tab').forEach(tab => {
      tab.classList.toggle('is-active', tab.dataset.view === name);
    });
    document.querySelectorAll('.view').forEach(v => {
      v.classList.toggle('is-active', v.id === 'view-' + name);
    });
    if (persist) {
      window.scrollTo(0, 0);
      const mainEl = document.querySelector('main');
      if (mainEl) mainEl.scrollTop = 0;
    }
    layoutGlider();
    if (persist) {
      try { sessionStorage.setItem('orbit.view', name); } catch (err) { /* ignore */ }
    }
    if (name !== 'workbench') {
      closePops();
    }
    if (name === 'workbench' && state) {
      if (wbModel) render();
    }
    if (name === 'tasks') refreshTasks();
    if (name === 'setup') {
      refreshHUD();
      if (persist && token) refresh();
    }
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
    ensureMarkPop();
    wbLastNarrow = isNarrowLayout();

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

    const emptyCapsule = document.querySelector('#detail-empty .wb-capsule');
    if (emptyCapsule) emptyCapsule.addEventListener('click', showList);

    const wbSearch = $('wb-search-input');
    if (wbSearch) {
      wbSearch.addEventListener('input', (e) => {
        wbQuery = e.target.value || '';
        wbSyncSelection = true;
        if (state) render();
      });
      wbSearch.addEventListener('keydown', (e) => {
        if (e.key === 'Escape' && wbSearch.value) {
          wbSearch.value = '';
          wbQuery = '';
          wbSyncSelection = true;
          e.stopPropagation();
          if (state) render();
        }
      });
    }
    const filterBtn = $('wb-filter-btn');
    if (filterBtn) {
      filterBtn.addEventListener('click', (e) => {
        e.stopPropagation();
        closeMarkPop();
        filterPopOpen = !filterPopOpen;
        if (state) render();
        else filterBtn.setAttribute('aria-expanded', filterPopOpen ? 'true' : 'false');
      });
    }
    const filterPop = $('wb-filter-pop');
    if (filterPop) {
      filterPop.addEventListener('click', (e) => {
        const t = e.target;
        if (!t || !t.closest) return;
        const stateBtn = t.closest('[data-wb-state]');
        if (stateBtn) { setWbFilter(stateBtn.dataset.wbState); return; }
        const tagBtn = t.closest('[data-wb-tag]');
        if (tagBtn) {
          const c = tagBtn.dataset.wbTag;
          if (wbTags.has(c)) wbTags.delete(c); else wbTags.add(c);
          wbSyncSelection = true;
          if (state) render();
          return;
        }
        const agentBtn = t.closest('[data-wb-agent]');
        if (agentBtn) {
          const ag = agentBtn.dataset.wbAgent || '';
          if (wbAgents.has(ag)) wbAgents.delete(ag); else wbAgents.add(ag);
          wbSyncSelection = true;
          if (state) render();
          return;
        }
        if (t.closest('[data-wb-clear]')) resetWbFilters();
      });
    }
    const hideBtn = $('wb-hide-btn');
    if (hideBtn) hideBtn.addEventListener('click', hideList);
    const styleSeg = $('wb-style-seg');
    if (styleSeg) {
      styleSeg.addEventListener('click', (e) => {
        const btn = e.target && e.target.closest ? e.target.closest('[data-list-style]') : null;
        if (btn) setListStyle(btn.dataset.listStyle || '');
      });
    }
    const wbMarkRead = $('wb-mark-read');
    if (wbMarkRead) wbMarkRead.addEventListener('click', markAllRead);
    const wbEmptyReset = $('wb-empty-reset');
    if (wbEmptyReset) wbEmptyReset.addEventListener('click', resetWbFilters);
    const listBody = $('wb-list-body');
    if (listBody) {
      listBody.addEventListener('scroll', () => {
        // Only the mark popover is anchored to a list row; the filter popover
        // sits under the pane head and must stay open while picks re-render the list.
        if (markPop) closeMarkPop();
      }, { passive: true });
    }

    document.addEventListener('click', (e) => {
      const t = e.target;
      const path = (typeof e.composedPath === 'function') ? e.composedPath() : [];
      if (filterPopOpen) {
        const pop = $('wb-filter-pop');
        const btn = $('wb-filter-btn');
        const inPop = pop && (pop.contains(t) || path.indexOf(pop) !== -1);
        const inBtn = btn && (btn.contains(t) || path.indexOf(btn) !== -1);
        if (pop && !inPop && !inBtn) closeFilterPop();
      }
      if (markPop) {
        const pop = $('wb-mark-pop');
        const inPop = pop && (pop.contains(t) || path.indexOf(pop) !== -1);
        const onBtn = t && t.closest && t.closest('.mark-btn, .th-mark');
        if (!inPop && !onBtn) closeMarkPop();
      }
    });
    document.addEventListener('keydown', (e) => {
      if (e.defaultPrevented || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === 'Escape') {
        if (markPop) { closeMarkPop(); return; }
        if (filterPopOpen) { closeFilterPop(); return; }
        return;
      }
      const viewEl = $('view-workbench');
      if (!viewEl || !viewEl.classList.contains('is-active')) return;
      const t = e.target;
      if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)) return;
      if (t && t.closest && t.closest('.pop')) return;
      const markKey = (markPop && markPop.key) ? markPop.key : selectedKey;
      if (!markKey) return;
      if (e.key >= '1' && e.key <= '6') {
        e.preventDefault();
        setMarkColor(markKey, TAG_COLORS[Number(e.key) - 1]);
      } else if (e.key === '0') {
        e.preventDefault();
        clearMarkColor(markKey);
      } else if (e.key === 'p' || e.key === 'P') {
        e.preventDefault();
        togglePin(markKey);
      }
    });

    const taskToggle = $('task-new-toggle');
    if (taskToggle) taskToggle.addEventListener('click', () => toggleTaskForm());
    const taskForm = $('task-new-form');
    if (taskForm) taskForm.addEventListener('submit', submitTaskForm);
    const taskAgentSel = $('task-agent');
    if (taskAgentSel) taskAgentSel.addEventListener('change', taskAgentChanged);
    const taskCancel = $('task-cancel');
    if (taskCancel) taskCancel.addEventListener('click', () => toggleTaskForm(false));
    taskLoadPrefs();

    $('acp-cwd').addEventListener('input', (e) => { acpForm.cwd = e.target.value; });
    $('acp-command-input').addEventListener('input', (e) => { acpForm.command = e.target.value; });
    $('acp-start').addEventListener('click', startACP);
    $('acp-stop').addEventListener('click', stopACP);
    $('acp-toggle').addEventListener('click', toggleACP);
    applyACPOpen();
    refreshHUD = initHUD();
    const detect = $('detect-agents');
    detect.addEventListener('click', async () => {
      if (!token || detect.disabled) return;
      detect.disabled = true;
      setText(detect, '检测中…');
      try { await refresh(); }
      finally { detect.disabled = false; setText(detect, '重新检测'); }
    });

    let initialView = 'workbench';
    try {
      const hashView = { '#setup': 'setup', '#tasks': 'tasks' }[location.hash];
      const saved = sessionStorage.getItem('orbit.view');
      if (hashView) initialView = hashView;
      else if (saved === 'setup' || saved === 'tasks') initialView = saved;
    } catch (err) { /* ignore */ }
    setView(initialView, false);
    if (initialView === 'workbench' && wbSearch && wbQuery) wbSearch.value = wbQuery;

    window.addEventListener('resize', () => {
      layoutGlider();
      if (!state) return;
      const narrow = isNarrowLayout();
      if (narrow !== wbLastNarrow) {
        wbLastNarrow = narrow;
        closePops();
        if (narrow && wbAutoSelected && selectedKey) {
          selectedKey = '';
          wbAutoSelected = false;
        }
        render();
        return;
      }
      if (markPop || filterPopOpen) render();
    });
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(layoutGlider).catch(() => {});
    }
    setTimeout(layoutGlider, 60);

    const guide = document.getElementById('hooks-guide');
    document.getElementById('hooks-guide-open')?.addEventListener('click', () => {
      if (!guide || guide.open) return;
      const frame = document.createElement('iframe');
      frame.title = 'Agent、Harness 和 Hooks 交互图解';
      frame.setAttribute('sandbox', 'allow-scripts');
      frame.referrerPolicy = 'no-referrer';
      frame.src = '/hooks-harness.html';
      guide.append(frame);
      guide.addEventListener('close', () => frame.remove(), {once:true});
      guide.showModal();
    });
    connect();
  }

  init();
})();
