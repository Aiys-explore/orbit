(() => {
  'use strict';
  const $ = id => document.getElementById(id);
  const api = window.orbit;
  const views = document.querySelectorAll('[data-view]');
  const modes = document.querySelectorAll('[data-mode]');
  const names = {
    claude: 'Claude Code', codex: 'Codex', zcode: 'ZCode', 'minimax-code': 'MiniMax Code', deepseek: 'DeepSeek Harness',
    gemini: 'Gemini CLI', cursor: 'Cursor', opencode: 'OpenCode', copilot: 'GitHub Copilot CLI', qwen: 'Qwen Code'
  };
  const roleIDs = Object.keys(names);
  const legacyIDs = roleIDs.slice(0, 5);
  function installedIDs() {
    if (!Object.hasOwn(state, 'agents')) return legacyIDs;
    const installed = new Set(Array.isArray(state.agents) ? state.agents.map(a => a?.agent) : []);
    return roleIDs.filter(id => installed.has(id));
  }
  const statuses = {
    idle: '空闲', working: '工作中', waiting_approval: '待审批', error: '出错', done: '已完成',
    queued: '排队中', running: '运行中', succeeded: '已完成', failed: '失败', timeout: '超时', cancelled: '已取消'
  };
  const descriptions = {
    classic: '完整胶囊，横向停靠时显示状态文字。', glass: '保留角色和半透明底板，隐藏状态文字。',
    float: '只显示角色，隐藏底板、描边和文字。', mini: '收成一枚小气泡，节省桌面空间。', edge: '藏在屏幕边缘，鼠标靠近时展开。'
  };
  let state = {};
  let opening = false;
  let autoPending = null;
  let editTimer, errorTimer;
  let edits = {}, sending = null;

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text != null) node.textContent = text;
    if (className) node.className = className;
    return node;
  }

  function report(message, cause) {
    clearTimeout(errorTimer);
    $('error').textContent = cause?.message ? `${message} · ${cause.message}` : message;
    $('error').hidden = false;
    errorTimer = setTimeout(() => { $('error').hidden = true; }, 7000);
  }

  views.forEach(button => button.onclick = () => {
    views.forEach(item => {
      item.setAttribute('aria-pressed', item === button);
      $(item.dataset.view).hidden = item !== button;
    });
    if (!$('usage').hidden) loadUsage();
    else request++;
  });

  function duration(ms) {
    if (!Number.isFinite(ms) || ms < 0) return '—';
    if (ms < 1000) return `${ms} 毫秒`;
    const seconds = Math.floor(ms / 1000);
    if (seconds < 60) return `${seconds} 秒`;
    if (seconds < 3600) return `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
    return `${Math.floor(seconds / 3600)} 小时 ${Math.floor(seconds / 60) % 60} 分`;
  }

  function presence(agent) {
    if (!agent.count) return agent.connected === false ? '未接入' : '待机';
    return Object.hasOwn(statuses, agent.status) ? statuses[agent.status] : '未知';
  }

  function renderList(id, items, empty) {
    const agents = id === 'agents';
    const rows = items.map(item => {
      const row = element('li');
      const name = element('div');
      name.append(element('b', Object.hasOwn(names, item.agent) ? names[item.agent] : item.agent || '未知 Agent'));
      const idle = agents && !item.count;
      const limited = !legacyIDs.includes(item.agent);
      if (agents) {
        const manual = ['opencode','copilot'].includes(item.agent);
        const paired = limited && Number.isSafeInteger(item.paired) && item.paired > 0 && item.paired <= item.count;
        const info = [paired ? item.paired + ' 个收件箱已配对' : limited ? '仅状态' : '',
          paired ? '' : manual ? '手动模板' : !idle && item.connected === false ? '未接入' : '',
          idle ? '暂无会话' : item.model || (limited ? '' : '模型未上报')];
        name.append(element('small', info.filter(Boolean).join(' · ')));
      }
      const key = idle ? 'idle' : agents ? item.status : item.state;
      const label = agents ? presence(item) : Object.hasOwn(statuses, key) ? statuses[key] : '未知';
      const badge = element('span', label, 'badge');
      badge.dataset.status = key;
      row.append(name, badge, element('span', agents ? `${item.count ?? 0} 个` : duration(item.durationMs)));
      return row;
    });
    $(id).replaceChildren(...(rows.length ? rows : [element('li', empty, 'empty')]));
  }

  function renderEntry() {
    $('workbench').disabled = opening || !api || state.online == null;
    $('workbench').textContent = opening ? '请稍候…' : state.online === false ? '启动 Orbit' : '打开本机工作台 ↗';
    $('setup').disabled = opening || !state.online;
  }

  async function openPanel(setup) {
    const action = state.online ? 'open' : 'start';
    opening = true;
    renderEntry();
    try {
      await api.send(action);
      if (setup) $('workbenchHint').textContent = '请在本机工作台顶部选择「接入与设置」。';
    } catch (err) {
      report(action === 'open' ? '未能打开工作台' : '未能启动 Orbit', err);
    } finally {
      opening = false;
      renderEntry();
    }
  }
  $('workbench').onclick = () => openPanel(false);
  $('setup').onclick = () => openPanel(true);

  function overview() {
    const {online, working, pending, version, problem, sampledAt} = state;
    const ids = online ? installedIDs() : [];
    const agents = ids.map(id => state.agents?.find(a => a?.agent === id)).filter(Boolean);
    const tasks = (state.tasks || []).filter(t => ids.includes(t.agent) && legacyIDs.includes(t.agent));
    const crew = $('installedCrew');
    const key = agents.map(a => a.agent).join(',');
    if (crew.dataset.ids !== key) {
      crew.dataset.ids = key;
      const logo = element('img');
      logo.src = 'icon.svg';
      logo.alt = '';
      crew.replaceChildren(...(agents.length ? agents.map(a => roleIcon(a.agent)) : [logo]));
    }
    $('version').textContent = version ? `v${version.replace(/^v/, '')}` : '';
    $('connection').textContent = online ? '本机在线' : '本机离线';
    $('connection').classList.toggle('online', online);
    $('problem').hidden = !problem;
    $('problem').textContent = problem || '';
    $('hostHint').hidden = !online || !state.hostStarted;
    const sessions = agents.reduce((sum, a) => sum + (a.count || 0), 0);
    const active = sessions ? working || 0 : 0;
    const approvals = sessions ? pending || 0 : 0;
    $('headline').textContent = !online ? 'Orbit 尚未连接' : approvals ? '有审批等你处理' : active ? 'Agent 正在工作' :
      !agents.length ? '未检测到 Agent' : !sessions && agents.every(a => a.connected === false) ? '等待接入' : '等待新任务';
    $('sample').textContent = online && sampledAt ? `${new Date(sampledAt).toLocaleTimeString('zh-CN', {hour12: false})} 更新` : '';
    $('sessions').textContent = online ? sessions : '—';
    $('working').textContent = online ? active : '—';
    $('pending').textContent = online ? approvals : '—';
    $('pending').classList.toggle('attention', online && approvals > 0);
    $('roleStatus').textContent = approvals ? '待审批' : active ? '工作中' : '待机';
    renderEntry();
    renderList('agents', agents, online ? '未检测到已安装的 Agent。' : '连接后显示本机 Agent。');
    renderList('tasks', tasks, online ? '暂无最近任务。' : '连接后显示最近任务。');
  }

  function slider(group, key, title, min = 0, max = 100, step = 1) {
    const row = element('label', null, 'slider');
    const input = element('input');
    Object.assign(input, {type: 'range', min, max, step, id: key});
    input.dataset.field = key;
    row.append(element('span', title), input, element('span', '', 'value'));
    $(group).append(row);
  }
  slider('alpha', 'icons', '角色图标', 35);
  slider('alpha', 'text', '状态文字');
  slider('alpha', 'opacity', '底板');
  slider('alpha', 'outline', '描边');
  slider('geometry', 'offset', '沿边位置', 5, 95);
  slider('geometry', 'scale', '缩放', 70, 140, 5);
  const fields = document.querySelectorAll('[data-field]');
  const factor = key => key === 'offset' || key === 'scale' ? 100 : 1;

  function screens(monitor) {
    const {screens, active} = state.desktop;
    const list = (screens || []).filter(screen => screen.id);
    const missing = monitor && !list.some(screen => screen.id === monitor);
    const select = $('monitor');
    const signature = JSON.stringify([list, missing && monitor]);
    if (signature !== select.dataset.list) {
      select.dataset.list = signature;
      select.replaceChildren(new Option('跟随主屏', ''), ...list.map(s => new Option(s.name, s.id)));
      if (missing) select.add(new Option('已断开的显示器', monitor));
    }
    const current = list.find(screen => screen.id === active);
    $('screenHint').textContent = missing ? '原显示器已断开，暂用主屏。' : current ? `当前 · ${current.name}` : '';
  }


  let roleSignature = '';
  let roleHidden = new Set();
  function pinRole(id) {
    if (id && !installedIDs().includes(id)) return;
    const patch = {firstAgent: id};
    if (roleHidden.has(id)) patch.hiddenAgents = roleIDs.filter(key => key !== id && roleHidden.has(key)).join(',');
    change(patch);
  }
  $('resetRoles').onclick = () => change({firstAgent: '', agentOrder: '',
    hiddenAgents: roleIDs.filter(id => roleHidden.has(id) && !installedIDs().includes(id)).join(',')});

  // Only the original five have artwork on the crew strip.
  function roleIcon(id) {
    const icon = element('span', null, 'role-icon');
    icon.dataset.agent = id;
    icon.setAttribute('aria-hidden','true');
    const pos = [27, 43, 59, 75, 90.67][legacyIDs.indexOf(id)];
    if (pos != null) icon.style.setProperty('--x', pos + '%');
    else {
      icon.classList.add('status-icon');
      icon.style.setProperty('--x', (roleIDs.indexOf(id) - legacyIDs.length) * 25 + '%');
    }
    return icon;
  }

  function paintRoles(dock) {
    const enabled = typeof dock.agentOrder === 'string' && typeof dock.hiddenAgents === 'string';
    $('roleSettings').hidden = !enabled;
    $('resetRoles').hidden = !enabled || !installedIDs().length;
    const installed = installedIDs();
    const signature = JSON.stringify([dock.agentOrder, dock.hiddenAgents, dock.firstAgent, installed,
      state.agents?.map(a => [a.agent, a.status, !!a.count, a.connected])]);
    if (signature === roleSignature) return;
    roleSignature = signature;
    const catalog = Object.hasOwn(state, 'agents') ? roleIDs : legacyIDs;
    const pin = installed.includes(dock.firstAgent) ? dock.firstAgent : '';
    const full = [...new Set([pin, ...(dock.agentOrder || '').split(','), ...catalog])].filter(id => catalog.includes(id));
    const ids = full.filter(id => installed.includes(id));
    $('firstAgent').replaceChildren(new Option('按列表顺序', ''), ...installed.map(id => new Option(names[id], id)));
    $('firstAgent').parentElement.hidden = !ids.length;
    roleHidden = new Set((dock.hiddenAgents || '').split(',').filter(Boolean));
    const alerts = new Set((state.agents || []).filter(a => a.count && ['waiting_approval', 'error'].includes(a.status)).map(a => a.agent));
    $('rolePreview').replaceChildren(...ids.filter(id => !roleHidden.has(id) || alerts.has(id)).map(roleIcon));
    if (!enabled) return;
    const list = $('roleList');
    const focused = document.activeElement;
    const focusID = focused?.closest('.role-row')?.dataset.role;
    const focusAction = focused?.dataset.action;
    list.replaceChildren();
    ids.forEach((id, i) => {
      const name = names[id];
      const visible = !roleHidden.has(id);
      const row = document.createElement('div');
      row.dataset.role = id;
      row.className = 'role-row' + (visible ? '' : ' is-hidden');
      const label = element('span', name, 'role-name');
      const agent = state.agents?.find(a => a.agent === id);
      if (agent) label.append(element('small', presence(agent), 'role-presence'));
      row.append(roleIcon(id), label);
      function button(action, title, text, run, disabled = false) {
        const b = document.createElement('button');
        b.type = 'button';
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
        const hidden = roleIDs.filter(key => key === id ? visible : roleHidden.has(key));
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

  function appearance() {
    $('autoStart').disabled = !api || autoPending !== null || typeof state.autoStart !== 'boolean';
    $('autoStart').checked = autoPending ?? state.autoStart ?? false;
    const available = state.online && state.desktop?.dock;
    $('dock').hidden = $('dock').disabled = !available;
    $('noDock').hidden = !!available;
    if (!available) {
      $('noDock').textContent = state.online ? '悬浮窗不可用，请检查本机是否已启用悬浮窗。' : '连接 Orbit 后可调整悬浮窗。';
      return;
    }
    const dock = {monitor: '', ...state.desktop.dock, ...sending, ...edits};
    const {mode, icons, text, opacity, outline} = dock;
    screens(dock.monitor);
    paintRoles(dock);
    $('firstAgent').disabled = !Object.hasOwn(dock, 'firstAgent') || !installedIDs().length;
    if (!installedIDs().includes(dock.firstAgent)) dock.firstAgent = '';
    document.querySelector('[data-field=quietIdle]').disabled = dock.still || !Object.hasOwn(dock, 'quietIdle');
    modes.forEach(button => button.setAttribute('aria-pressed', button.dataset.mode === mode));
    const paused = dock.hidden || dock.through;
    const hint = $('modeHint');
    const message = dock.hidden
      ? `悬浮窗已隐藏${dock.through ? '，鼠标穿透已开启' : ''}。恢复显示后可看到所选样式。`
      : dock.through ? '鼠标穿透已开启。按住 Alt 可暂时操作悬浮窗。' : descriptions[mode];
    if (hint.textContent !== message) hint.textContent = message;
    hint.classList.toggle('attention', !!paused);
    $('restore').disabled = $('restoreBehavior').disabled = !paused;
    $('text').disabled = mode !== 'classic';
    $('opacity').disabled = $('outline').disabled = mode === 'classic' || mode === 'float';
    const preview = $('preview');
    preview.dataset.mode = mode;
    preview.dataset.edge = dock.edge || 'top';
    preview.style.setProperty('--offset', `${(dock.offset ?? 0.5) * 100}%`);
    preview.dataset.theme = dock.theme;
    preview.style.setProperty('--icons', icons / 100);
    preview.style.setProperty('--text', text / 100);
    preview.style.setProperty('--plate', opacity / 100);
    preview.style.setProperty('--outline', outline / 100);
    fields.forEach(input => {
      const key = input.dataset.field;
      if (input.type === 'checkbox') input.checked = dock[key];
      else if (input.type === 'range') {
        const value = Math.round(dock[key] * factor(key));
        input.value = value;
        input.nextElementSibling.textContent = `${value}%`;
        input.setAttribute('aria-valuetext', `${value}%`);
        input.parentElement.hidden = input.disabled;
      } else input.value = dock[key] ?? '';
    });
  }

  // Keep local changes on screen while older snapshots or writes are in flight.
  function change(patch, delay = 0) {
    Object.assign(edits, patch);
    appearance();
    clearTimeout(editTimer);
    editTimer = setTimeout(flush, delay);
  }
  async function flush() {
    if (sending || !Object.keys(edits).length) return;
    sending = edits;
    edits = {};
    try {
      await api.send('apply', sending);
      if (state.desktop) Object.assign(state.desktop.dock, sending);
    } catch (err) {
      report('悬浮窗设置未保存', err);
    } finally {
      sending = null;
      appearance();
      if (Object.keys(edits).length) {
        clearTimeout(editTimer);
        editTimer = setTimeout(flush, 120);
      }
    }
  }
  modes.forEach(button => button.onclick = () => change({mode: button.dataset.mode}));
  fields.forEach(input => input.oninput = () => {
    const key = input.dataset.field;
    if (key === 'firstAgent') return pinRole(input.value);
    if (input.type === 'range') change({[key]: input.valueAsNumber / factor(key)}, 150);
    else change({[key]: input.type === 'checkbox' ? input.checked : input.value});
  });
  $('restore').onclick = $('restoreBehavior').onclick = () => change({hidden: false, through: false});
  $('autoStart').onchange = async event => {
    autoPending = event.target.checked;
    appearance();
    try {
      await api.send('autostart', {enabled: autoPending});
      state.autoStart = autoPending;
    } catch (err) {
      report('自动启动设置未保存', err);
    } finally {
      autoPending = null;
      appearance();
    }
  };

  const periods = document.querySelectorAll('[data-period]');
  let period = 'today';
  let request = 0, lastAttempt = 0, summary = null;
  const valid = value => Number.isFinite(value) && value >= 0;
  const count = value => valid(value) && Number.isSafeInteger(value);
  const number = value => count(value) ? value.toLocaleString('zh-CN') : '—';
  function dollars(value) {
    if (!valid(value)) return '—';
    if (value > 0 && value < 0.0001) return '< $0.0001';
    return `$${value.toLocaleString('en-US', {minimumFractionDigits: 2, maximumFractionDigits: 4})}`;
  }

  // Avoid rounding an almost exhausted window up to a warning threshold.
  function percent(value) {
    if (value > 0 && value < 0.01) return '<0.01%';
    const rounded = Math.round(value * 100) / 100;
    if ((rounded === 80 || rounded === 100) && value < rounded) return `<${rounded}%`;
    return `${rounded.toLocaleString('zh-CN')}%`;
  }

  function renderModels() {
    if (!summary) return;
    const key = $('modelSort').value;
    const known = key === 'cost' ? valid : count;
    const total = summary[key];
    const models = summary.models;
    $('modelSort').hidden = models.length < 2;
    const label = {cost:'估算费用', calls:'调用次数', input:'输入', output:'输出'}[key];
    const comparable = known(total) && total > 0;
    $('modelHint').textContent = [
      comparable && models.length ? `占本期${label}总量的比例` : '',
      models.length === 20 ? '仅含输入与输出合计前 20 个模型' : ''
    ].filter(Boolean).join(' · ');
    const score = model => known(model[key]) ? model[key] : -1;
    const rows = [...models].sort((a, b) => score(b) - score(a)).map(model => {
      const row = element('div', null, 'model');
      const name = typeof model.model === 'string' && model.model.trim() || '模型未上报';
      const head = element('div', null, 'heading');
      head.append(element('b', name), element('strong', dollars(model.cost)));
      row.append(head);
      const details = element('div', null, 'modelStats');
      details.append(element('span', `${number(model.calls)} 次调用`), element('span', `输入 ${number(model.input)}`),
        element('span', `输出 ${number(model.output)}`));
      row.append(details);
      // The host trims the list to 20. Never use the visible subtotal.
      if (comparable && known(model[key]) && model[key] <= total) {
        const share = model[key] / total * 100;
        const line = element('div', null, 'share');
        const bar = element('progress');
        bar.max = 100;
        bar.value = share;
        bar.setAttribute('aria-label', `${name} ${label}占比`);
        line.append(bar, element('b', percent(share)));
        row.append(line);
      }
      return row;
    });
    $('models').replaceChildren(...(rows.length ? rows : [element('p', '暂无模型明细', 'empty')]));
  }
  $('modelSort').onchange = renderModels;

  function message(text) {
    summary = null;
    $('summary').hidden = true;
    $('usageTime').textContent = '';
    $('usageMessage').hidden = false;
    $('usageMessage').textContent = text;
  }

  function renderUsage(data) {
    if (!data || data.period !== period || data.error || (data.models != null && !Array.isArray(data.models))) throw new Error();
    const fields = ['calls', 'errors', 'input', 'output', 'cacheRead'];
    const models = (data.models || []).filter(m => m && (valid(m.cost) || ['calls','input','output'].some(k => count(m[k]))));
    if (!models.length && !fields.some(k => count(data[k]) && data[k] > 0) && !(valid(data.cost) && data.cost > 0)) {
      if (data.calls === 0 && !data.models?.length && fields.every(k => data[k] == null || data[k] === 0)
          && (data.cost == null || data.cost === 0)) return message('这段时间暂无用量记录。');
      throw new Error();
    }
    summary = {...data, models};
    for (const field of fields) $(field).textContent = number(data[field]);
    $('cost').textContent = dollars(data.cost);
    renderModels();
    $('summary').hidden = false;
    $('usageMessage').hidden = true;
    $('usageTime').textContent = `${new Date().toLocaleTimeString('zh-CN', {hour12:false})} 读取`;
  }

  let historyData, historyBusy = false, historyIssue = '', historyKey, historyAttempt = 0;
  const localDay = (at, offset = 0) => {
    const d = new Date(at);
    d.setDate(d.getDate() + offset);
    return [d.getFullYear(), String(d.getMonth()+1).padStart(2,'0'), String(d.getDate()).padStart(2,'0')].join('-');
  };
  function acceptHistory(next) {
    if (!next || !Array.isArray(next.days) || next.revision < historyData?.revision) return;
    if (historyData?.epoch !== next.epoch) {
      historyIssue = '';
      historyAttempt = 0;
      $('historyConfirm').hidden = true;
    }
    historyData = next;
  }
  function renderHistory() {
    const h = historyData;
    const enabled = $('historyEnabled');
    if (!historyBusy) enabled.checked = !!h?.enabled;
    enabled.disabled = !h || h.failed || historyBusy;
    $('historyCancel').disabled = $('historyErase').disabled = historyBusy;
    $('historyClear').hidden = (!h?.days.length && !h?.failed) || !$('historyConfirm').hidden;
    $('historyClear').disabled = historyBusy;
    const status = $('historyStatus');
    const problem = historyIssue || (h?.failed ? '本机历史读取失败，已暂停记录。可重新打开插件重试或清除历史。' : '');
    status.dataset.error = String(!!problem);
    status.textContent = problem || (historyBusy ? '正在保存…' : !h ? '等待本机插件服务。'
      : !h.enabled ? (h.days.length ? '记录已暂停。已有读数到期后移除。' : '')
      : !h.days.length ? '等待首次今日读数。' : '');
    $('historyPlot').hidden = !h?.days.length;
    if (!h?.days.length) { $('historyRows').replaceChildren(); historyKey = null; return; }
    const metric = $('historyMetric').value, range = Number($('historyRange').value);
    const now = Date.now();
    const key = [h.revision, localDay(now), range, metric].join('/');
    if (key === historyKey) return;
    historyKey = key;
    const dates = Array.from({length:range}, (_, i) => localDay(now, -i));
    const days = new Map(h.days.map(day => [day.date, day]));
    const values = dates.map(date => days.get(date)?.[metric]);
    const peak = Math.max(0, ...values.filter(valid));
    const latest = h.days.at(-1);
    const stamp = new Date(latest.at).toLocaleTimeString('zh-CN', {hour12:false,hour:'2-digit',minute:'2-digit'});
    $('historyCaption').textContent = `有读数 ${values.filter(valid).length}/${range} 天 · 最近记录 ${latest.date.slice(5).replace('-','/')} ${stamp}`;
    const rows = dates.map((date, i) => {
      const row = element('li');
      const label = element('time', i === 0 ? '今日' : date.slice(5).replace('-','/'));
      label.dateTime = date;
      row.append(label);
      const value = values[i];
      if (valid(value)) {
        const bar = element('progress');
        bar.max = peak || 1;
        bar.value = value;
        bar.setAttribute('aria-hidden','true');
        row.append(bar, element('b', metric === 'cost' ? dollars(value) : number(value)));
      } else {
        row.append(element('span', days.has(date) ? '—' : '未记录', 'missing'));
      }
      return row;
    });
    $('historyRows').replaceChildren(...rows);
  }
  $('historyMetric').onchange = $('historyRange').onchange = renderHistory;
  $('historyClear').onclick = () => {
    $('historyConfirm').hidden = false;
    renderHistory();
    $('historyCancel').focus();
  };
  $('historyCancel').onclick = () => {
    $('historyConfirm').hidden = true;
    renderHistory();
    $('historyClear').focus();
  };
  async function setHistory(action, value) {
    if (!historyData || historyBusy) return;
    historyBusy = true;
    historyIssue = '';
    renderHistory();
    try {
      const result = await api.send(action, {...value, epoch:historyData.epoch});
      acceptHistory(result.history);
    } catch {
      historyIssue = '未能确认更改，请检查本机历史状态后重试。';
    } finally {
      historyBusy = false;
      renderHistory();
      pollHistory();
    }
  }
  $('historyEnabled').onchange = event => setHistory('historyToggle', {enabled:event.target.checked});
  $('historyErase').onclick = () => setHistory('historyClear', {confirm:true});

  function dailyTotals(data) {
    const totals = {};
    if (data?.period === 'today' && !data.error && (data.models == null || Array.isArray(data.models))) {
      for (const k of ['calls','input','output']) if (count(data[k])) totals[k] = data[k];
      if (valid(data.cost) && data.cost <= 1e12) totals.cost = data.cost;
    }
    return totals;
  }
  async function recordDaily(work, at, epoch) {
    historyAttempt = at;
    const current = () => historyData?.epoch === epoch && !historyBusy && historyAttempt === at;
    try {
      const data = await work;
      const totals = dailyTotals(data);
      if (!current() || document.hidden) return;
      const malformed = ['calls','input','output','cost'].some(k => data?.[k] != null && totals[k] == null);
      if (malformed || !Object.keys(totals).length || localDay(at) !== localDay(Date.now()) || Date.now()-at >= 90000) throw new Error();
      const result = await api.send('historySample', {period:'today', at, epoch, totals});
      if (!current()) return;
      acceptHistory(result.history);
      historyIssue = '';
    } catch {
      if (!current()) return;
      historyIssue = '未能更新今日记录，将自动重试。';
    }
    renderHistory();
  }
  function pollHistory() {
    if (document.hidden || historyBusy || !historyData?.enabled || !api?.usage) return;
    const now = Date.now();
    if (now >= historyAttempt && now-historyAttempt < 55000 && localDay(now) === localDay(historyAttempt)) return;
    // Share the in-flight read even when the visibility timer beats the state poll.
    sendToday();
    if (!$('usage').hidden && period === 'today') loadUsage(localDay(now) === localDay(lastAttempt));
    else readDaily().catch(() => {});
  }
  let daily, dailyDay, publishing = false, lastPush = 0, generation = 0, toggling = false;
  function readDaily() {
    const at = Date.now(), day = localDay(at);
    if (!daily || day !== dailyDay) {
      dailyDay = day;
      const work = (async () => api.usage('today'))().finally(() => { if (daily === work) daily = null; });
      daily = work;
      if (historyData?.enabled && !historyBusy && !document.hidden) void recordDaily(work, at, historyData.epoch);
    }
    return daily;
  }
  async function sendToday(force = false) {
    const now = Date.now();
    if (!state.glance || !state.online || document.hidden || !api?.usage || publishing || toggling ||
        (!force && now >= lastPush && now - lastPush < 55000 && localDay(now) === localDay(lastPush))) return;
    publishing = true;
    lastPush = now;
    const revision = generation;
    let value = {};
    try {
      value = dailyTotals(await readDaily());
    } catch { /* A failed read withdraws old figures. */ }
    try {
      if (generation !== revision || !state.glance || localDay(now) !== localDay(Date.now()) || Date.now()-now >= 90000) return;
      const result = await api.send('today', value);
      if (!result?.synced) lastPush = Date.now() - 40000;
    } catch { lastPush = Date.now() - 40000; }
    finally { publishing = false; }
  }
  function renderGlance() {
    $('glance').disabled = toggling || !api || typeof state.glance !== 'boolean';
    if (!toggling) $('glance').checked = !!state.glance;
    $('glanceHint').textContent = !state.glance ? '在悬浮窗和快捷盘底部查看今日用量及最高套餐使用率。'
      : !state.online ? '等待本机 Orbit 启动。'
      : !state.synced ? '等待同步。若持续未连接，请检查本机 Orbit 版本。'
      : '点击底栏切换今日用量和额度。此页可见时每分钟更新今日用量，90 秒未更新即隐藏。额度取自本机缓存。';
  }
  $('glance').onchange = async event => {
    const enabled = event.target.checked;
    toggling = true;
    generation++;
    lastPush = 0;
    renderGlance();
    try {
      const result = await api.send('glance', {enabled});
      state.glance = enabled;
      state.synced = result?.synced;
      if (!enabled && state.online && !state.synced) report('未收到关闭确认，桌面读数最多 90 秒后消失');
    } catch (err) { report('未能更改桌面用量速览', err); }
    finally { toggling = false; renderGlance(); sendToday(true); }
  };

  async function loadUsage(background = false) {
    const token = ++request;
    lastAttempt = Date.now();
    renderQuotas();
    if (!background || !summary) message('正在读取用量…');
    $('refresh').disabled = true;
    try {
      if (!api?.usage) return message('未连接 Magpie，请从插件页重新打开 Orbit。');
      const started = lastAttempt;
      const data = await (period === 'today' ? readDaily() : api.usage(period));
      if (request === token && localDay(started) !== localDay(Date.now())) return loadUsage();
      if (request === token) renderUsage(data);
    } catch {
      if (request === token) message('暂时无法读取 Magpie 用量，请稍后刷新。');
    } finally {
      if (request === token) $('refresh').disabled = false;
    }
  }
  $('refresh').onclick = () => loadUsage();
  periods.forEach(button => button.onclick = () => {
    if (period === button.dataset.period) return;
    period = button.dataset.period;
    periods.forEach(item => item.setAttribute('aria-pressed', item === button));
    loadUsage();
  });

  function countdown(resetAt) {
    if (!Number.isFinite(resetAt)) return '重置时间未知';
    const minutes = Math.ceil((resetAt - Date.now()) / 60000);
    if (minutes <= 0) return '已到重置时间，等待更新';
    const days = Math.floor(minutes / 1440);
    const hours = Math.floor(minutes / 60) % 24;
    return `距重置 ${days ? `${days} 天 ` : ''}${hours ? `${hours} 小时 ` : ''}${minutes % 60} 分钟`;
  }

  let quotaSignature;
  function renderQuotas() {
    if ($('usage').hidden) return;
    const quotas = state.quotas;
    const now = Date.now();
    // State arrives every 3.5 s. Rebuild only when the reading or countdown changes.
    const signature = JSON.stringify([quotas, quotas === null, !!state.problem, Math.floor(now / 60000),
      Array.isArray(quotas) && quotas.map(q => Number.isFinite(q.resetAt) && Math.ceil((q.resetAt - now) / 60000))]);
    if (signature === quotaSignature) return;
    quotaSignature = signature;
    if (!Array.isArray(quotas)) {
      const hint = quotas === null ? '额度缓存读取失败，等待更新。' :
        !api || state.problem ? '插件连接不可用，无法读取额度。' : '正在读取额度…';
      $('quotas').replaceChildren(element('p', hint, 'empty'));
      return;
    }
    if (!quotas.length) {
      $('quotas').replaceChildren(element('p', '暂无可显示的套餐比例。仅提供余额时不计算使用率。', 'empty'));
      return;
    }
    const rows = quotas.map(({provider, label, usedPercent, resetAt, readAt, pending, stale}) => {
      const row = element('div', null, 'quota');
      const title = [provider, label].filter(Boolean).join(' · ') || '未知套餐';
      const expired = pending || (Number.isFinite(resetAt) && resetAt <= now);
      const known = !expired && valid(usedPercent);
      const old = stale || !Number.isFinite(readAt) || readAt > now || now - readAt >= 86400000;
      const warning = !known ? '' : usedPercent >= 100 ? '已用尽' : usedPercent >= 80 ? '即将用尽' : '';
      const heading = element('div', null, 'heading');
      heading.append(element('b', title), element('strong', known ? percent(usedPercent) : '等待读取'));
      row.append(heading);
      if (known) {
        const bar = element('progress');
        bar.max = 100;
        bar.value = Math.min(usedPercent, 100);
        bar.setAttribute('aria-label', title + '已用');
        row.append(bar);
      }
      if (warning && !old) row.classList.add(usedPercent >= 100 ? 'exhausted' : 'warning');
      const reset = element('small', pending ? '重置后尚未读取' : countdown(resetAt));
      if (known && old) reset.prepend('历史缓存' + (warning ? '（当时' + warning + '）' : '') + ' · ');
      else if (warning) reset.prepend(element('b', warning + ' · '));
      if (Number.isFinite(readAt)) {
        const date = new Date(readAt);
        const day = date.toDateString() === new Date(now).toDateString() ? '' : date.toLocaleDateString('zh-CN') + ' ';
        reset.append(` · ${day}${date.toLocaleTimeString('zh-CN', {hour12: false, hour:'2-digit', minute:'2-digit'})} 读取`);
      }
      row.append(reset);
      return row;
    });
    $('quotas').replaceChildren(...rows);
  }
  function tickUsage() {
    if (!document.hidden) { renderHistory(); pollHistory(); }
    if (document.hidden || $('usage').hidden) return;
    renderQuotas();
    const now = Date.now();
    const sameDay = new Date(lastAttempt).toDateString() === new Date(now).toDateString();
    if (api?.usage && !$('refresh').disabled && (!sameDay || now - lastAttempt >= 60000 || now < lastAttempt)) {
      loadUsage(sameDay && now >= lastAttempt && now - lastAttempt < 90000);
    }
  }
  setInterval(tickUsage, 15000);
  document.addEventListener('visibilitychange', tickUsage);

  if (api) api.onState(next => {
    if (state.glance !== next.glance || state.online !== next.online) {
      generation++;
      lastPush = 0;
    }
    state = {...next};
    acceptHistory(next.history);
    renderHistory();
    renderGlance();
    pollHistory();
    sendToday();
    if (next.desktop) state.desktop = {...next.desktop, dock: {...next.desktop.dock}};
    overview();
    appearance();
    renderQuotas();
  });
  else {
    $('connection').textContent = '未连接';
    $('headline').textContent = '本机连接不可用';
    $('noDock').textContent = '未连接，无法调整悬浮窗。';
  }
})();
