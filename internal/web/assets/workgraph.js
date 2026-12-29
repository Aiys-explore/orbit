// Read-only projection of deskData and public model.Session snapshots.
(function () {
  'use strict';
  const HALF = 1800000;
  const clean = x => String(x ?? '').trim();
  const key = x => clean(x).toLowerCase().replace(/[\s_-]+/g, '');
  const time = x => Number.isSafeInteger(+x) && +x > 0 ? +x : 0;
  const pathKey = x => clean(x).replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase();
  const split = x => clean(x).split(/[\n；;。]+|(?:^|\s)\d+[、.)]\s*/).map(clean).filter(Boolean);
  const states = new Set(['working','idle','waiting_approval','error','done']);
  const dependency = /(?:依赖于?|等待|等到|取决于|前置(?:任务)?|depends? on|blocked by)\s*[:：]?\s*/i;
  const release = /(?:解除(?:了)?(?:依赖|阻塞)|无需等待|不再依赖|已解锁|已恢复|unblocked)/i;
  const decision = /(?:待|等待|需要?|请|等你)(?:你|您|用户)?(?:确认|决定|审批|批准|选择|拍板)|需要决策|pending approval/i;
  const block = /受阻|阻塞|卡住|等待|缺少|待提供|待回复|待反馈|待审批|等通知|等回复|等反馈|暂停|先别动|先不要动|blocked|waiting for|on hold/i;
  const complete = /^(?:完成|已完成|已交付|已结束|done|completed)[!！.]*$|(?:全部|任务|工作)已完成/i;
  const resume = /已确认|已批准|已收到|已解决|已通过|继续(?:执行|处理|工作)|恢复工作|重新打开|重新开始|已解除/;
  const isPaused = text => !release.test(text) && !resume.test(text) &&
    (decision.test(text) || block.test(text) || dependency.test(text));
  const artifacts = /(?:[a-z]:[\\/]|\.{0,2}\/|[\w.-]+[\\/])(?:[^\\/:*?"<>|\r\n，。；、()（）]+[\\/])*[^\\/:*?"<>|\r\n，。；、()（）]+?\.[a-z0-9]{1,12}(?=$|[\s，。；、)）"'<>.,])/gi;

  function deadline(text, at) {
    text = text.replace(/((?:\d{4}[-/.年]\d{1,2}[-/.月]\d{1,2}日?|今天|今日|明天|明日|后天)(?:[ T]*\d{1,2}[:：]\d{2})?)\s*(?:截止|到期)/g,'截止 $1');
    const m = text.match(/(?:截止(?:时间|日期)?|最晚|到期|due(?: by)?)\s*[:：]?\s*(?:(\d{4})[-/.年](\d{1,2})[-/.月](\d{1,2})日?|(今天|今日|明天|明日|后天))(?:[ T]*(\d{1,2})[:：](\d{2}))?/i);
    if (!m || (m[4] && !at)) return 0;
    const d = new Date(at);
    if (m[4]) d.setDate(d.getDate() + ('今明后'.indexOf(m[4][0])));
    else {
      d.setFullYear(+m[1], +m[2]-1, +m[3]);
      if (d.getMonth() !== +m[2]-1 || d.getDate() !== +m[3]) return 0;
    }
    if (+m[5] > 23 || +m[6] > 59) return 0;
    return time(d.setHours(+(m[5] ?? 23), +(m[6] ?? 59), 0, 0));
  }

  // Personal effort is a proxy for interactions, never elapsed agent time.
  // A rolling window avoids double charging across sessions or clock boundaries.
  function effort(events) {
    let until = 0, count = 0;
    for (const {at,kind,text} of events) {
      if (!at || at < until) continue;
      const prompt = ['user','request','prompt'].includes(kind);
      if (!prompt) continue;
      if (isPaused(text)) continue;
      count++;
      until = at + HALF;
    }
    return count / 2;
  }

  function projectWorks(p, sessions) {
    const tasks = new Map(), works = [], links = new Map();
    const folders = (p.Folders || []).map(pathKey).filter(Boolean);
    const events = [...(p.Events || [])].sort((a,b) => a.At-b.At);
    const signals = [...(p.Signals || [])].sort((a,b) => a.at-b.at);
    const snapshots = new Map(sessions.filter(s => s?.key && !s.internal).map(s => [s.key,s]));
    function create(title, task = '') {
      const id = p.ID + ':' + (task || 'title:' + key(title));
      const w = {id, projectId:p.ID, project:clean(p.Name), title, status:'active',
        importance:1, due:0, estimate:0, hours:0, waiting:'', depends:[],
        events:[], sessions:[], deliverables:[], reason:''};
      works.push(w);
      if (task) tasks.set(task,w);
      return w;
    }
    function add(w, at, kind, text, session, agent) {
      session = clean(session);
      if (session) {
        if (!links.has(session)) links.set(session,new Set());
        links.get(session).add(w);
        if (!w.sessions.includes(session)) w.sessions.push(session);
      }
      w.events.push({at:time(at), kind:clean(kind), text:clean(text), session,
        agent:clean(agent) || clean(snapshots.get(session)?.agent)});
    }
    for (const e of events) {
      if (!e.Task) continue;
      const w = tasks.get(e.Task) || create(clean(e.Title) || e.Task,e.Task);
      if (e.Title) w.title = clean(e.Title);
      add(w,e.At,e.Kind,e.Body || e.Title,e.Session,e.Actor);
      if (snapshots.has(e.Target)) {
        if (!links.has(e.Target)) links.set(e.Target,new Set());
        links.get(e.Target).add(w);
        if (!w.sessions.includes(e.Target)) w.sessions.push(e.Target);
      }
    }
    const pins=new Map();
    for(const [session,link] of Object.entries(p.Linked||{})){
      if(!snapshots.has(session))continue;
      if(link.Work){
       let w=works.find(j=>j.id===link.Work);
       if(!w){w=create(link.Label);w.id=link.Work}
       pins.set(session,w);
       add(w,snapshots.get(session).lastEventAt,'linked','手动关联会话',session,snapshots.get(session).agent);
      }
    }
    const known = new Set([...links.keys(), ...signals.map(e => e.session), ...(p.Changes || []).map(e => e.Session)]);
    const local = [...snapshots.values()].filter(s => {
      const cwd = pathKey(s.cwd);
      return !!p.Linked?.[s.key]||(!cwd || !folders.length) && known.has(s.key) || folders.some(f => cwd === f || cwd.startsWith(f+'/'));
    });
    function match(text, session) {
      const k = key(text);
      const exact = works.filter(w => key(w.title) === k);
      const found = exact.length ? exact : works.filter(w => key(w.title).length >= 2 && k.includes(key(w.title)));
      if (found.length <= 1) return found;
      const linked = found.filter(w => links.get(session)?.has(w));
      if (linked.length && exact.length) return linked;
      if (exact.length) return [exact.at(-1)];
      return found.filter(w => !found.some(v => v !== w && key(v.title).length > key(w.title).length && key(v.title).includes(key(w.title))));
    }
    function route(text, session, at, kind, agent, allowTitle) {
      if(pins.has(session)){
        add(pins.get(session),at,kind,text,session,agent);
        return;
      }
      for (const part of split(text)) {
        const subject = (release.test(part) ? part.split(release)[0] : part.split(dependency)[0]).replace(/^(?:任务|工作|待办|请帮我|请|继续|开始)\s*[:：]?\s*/,'').trim();
        let selected = match(subject,session);
        const label = subject.split(/[，,：]|(?:已完成|进行中|待确认|已交付|截止|受阻)/)[0].trim();
        const explicit = !isPaused(part) && (/^(任务|工作|待办)[:：]/.test(part) ||
          (kind === 'user' && /^(?:请|帮我|新增|制作|编写|整理|修复|开发|实现|检查|核对|生成|导出)/.test(part)));
        if (!selected.length && label && (explicit || allowTitle) && !/^(?:新对话|新会话|untitled|new chat|继续|好的|谢谢|已完成)$/i.test(label)) {
          selected = match(label,session);
          if (!selected.length) selected = [create(label)];
        }
        if (!selected.length && links.has(session)) {
          let latest = -1;
          for (const w of links.get(session)) {
            for (const e of w.events) {
              if (e.session !== session || e.at > at || e.at < latest) continue;
              if (e.at > latest) selected = [];
              latest = e.at;
              selected.push(w);
            }
          }
          selected = [...new Set(selected)];
        }
        for (const w of selected) add(w,at,kind,part,session,agent);
      }
    }
    for (const s of local) {
      const title = s.appTitle || s.title || (p.Linked?.[s.key]&&!signals.some(v=>v.session===s.key&&v.kind!=='status')?'关联会话 '+s.key.slice(-7):'');
      if (title) route(title,s.key,0,'title',s.agent,!links.has(s.key));
    }
    for (const e of signals) {
      if (e.kind === 'status') continue;
      route(e.text,e.session,e.at,e.kind || 'signal',e.agent,
        !links.has(e.session) && /^(user|request|task|prompt|assistant)$/.test(e.kind));
    }
    for (const s of local) {
      const at = s.lastEventAt || s.updatedAt;
      if (s.lastMessage && !signals.some(e => e.session === s.key && e.at === at &&
          e.kind !== 'status' && (e.text.startsWith(s.lastMessage) || s.lastMessage.startsWith(e.text)))) {
        const kind = s.lastEvent === 'UserPromptSubmit' ? 'user' : s.lastEvent === 'Stop' ? 'assistant' : 'message';
        route(s.lastMessage,s.key,at,kind,s.agent,!links.has(s.key));
      }
    }
    function state(session,at,kind,agent) {
      const linked = links.get(session);
      if (!linked || !states.has(kind)) return;
      // A shared session's state belongs to the most recently evidenced work.
      let last = -1, targets = [];
      for (const w of linked) {
        for (const e of w.events) {
          if (e.session !== session || states.has(e.kind) || e.at > at || e.at < last) continue;
          if (e.at > last) targets = [];
          last = e.at;
          targets.push(w);
        }
      }
      if (linked.size === 1) targets = [...linked];
      for (const w of new Set(targets)) add(w,at,kind,'',session,agent);
    }
    for (const e of signals) if (e.kind === 'status') state(e.session,e.at,e.text,e.agent);
    for (const e of p.Changes || []) state(e.Session,e.At,e.Kind,e.Actor);
    for (const s of local) state(s.key,s.lastEventAt || s.updatedAt,s.status,s.agent);

    const notices = new Map((p.Notices || []).map(n => [n.ID,time(Date.parse(n.At))]));
    const pending = new Map(), explicitTasks = new Set(tasks.values());
    for (const w of works) {
      // The title is metadata. Use the snapshot timestamp only for display,
      // after chronological attribution, never as a personal interaction.
      for (const e of w.events) {
        if (e.kind !== 'title' || e.at) continue;
        const s = snapshots.get(e.session);
        e.at = time(s?.lastEventAt || s?.updatedAt);
      }
      const seen = new Set(), files = new Map(), deps = new Set();
      w.events = w.events.sort((a,b) => a.at-b.at).filter(e => {
        const k = JSON.stringify(e);
        if (seen.has(k)) return false;
        seen.add(k);
        return true;
      });
      let finished = false;
      function set(status, waiting = '') {
        w.status = status;
        w.waiting = waiting;
      }
      function inspect(text,kind,at,session) {
        w.due = deadline(text,at) || w.due;
        if (/紧急|最高优先|加急|urgent|\bP[01]\b/i.test(text)) w.importance = 3;
        else if (/重要|优先|high priority|\bP2\b/i.test(text)) w.importance = Math.max(2,w.importance);
        for (const path of text.replace(/https?:\/\/[^\s，。；]+/gi,'').match(artifacts) || []) {
          files.set(pathKey(path),path);
        }
        if (finished) return;
        if (kind === 'finish') {
          finished = true;
          set('done');
          return;
        }
        if (release.test(text) || resume.test(text)) {
          if (release.test(text)) deps.clear();
          set('active');
          if (release.test(text)) return;
        }
        const dep = dependency.exec(text);
        if (dep) {
          const tail = text.slice(dep.index + dep[0].length);
          for (const v of match(tail,session)) if (v !== w) deps.add(v);
          for (const [id,v] of tasks) if (v !== w && tail.split(/[\s，,、。]+/).includes(id)) deps.add(v);
        }
        if (kind === 'waiting_approval' || kind === 'decision' || decision.test(text)) {
          set('decision',text || '等待审批');
        } else if (kind === 'error' || kind === 'blocked' || kind === 'wait' ||
          (!deps.size && (dep || block.test(text)))) {
          set('blocked',text || (kind === 'error' ? '会话出错' : '等待中'));
        } else if (kind === 'handoff') {
          set('blocked','等待接手');
        } else if (kind === 'claim' || (kind === 'working' && ['等待审批','会话出错','等待接手'].includes(w.waiting))) {
          set('active');
        } else if (!explicitTasks.has(w) && complete.test(text.replace(w.title,'').trim())) {
          set('done');
        } else if (w.status === 'done' && ['working','user','request'].includes(kind)) set('active');
      }
      inspect(w.title,'title',w.events[0]?.at, '');
      for (const e of w.events) if (e.kind !== 'title') inspect(e.text,e.kind,e.at,e.session);
      w.deliverables = [...files.values()];
      w.hours = effort(w.events);
      pending.set(w,deps);
    }
    for (const [task,w] of tasks) w.due = notices.get(task) || w.due;
    for (const [w,deps] of pending) {
      if (w.status === 'done') continue;
      const open = [...deps].filter(v => v.status !== 'done');
      w.depends = open.map(v => v.id);
      if (open.length && w.status === 'active') {
        w.status = 'blocked';
        w.waiting = '等待' + open.map(v => v.title).join('、');
      }
    }
    return works;
  }

  // Compare recurring work within one project, ignoring period/version numbers.
  function family(title) {
    return key(title).replace(/\d+/g,'#');
  }
  function build(projects, sessions) {
    const now = Date.now();
    const result = [];
    for (const p of projects || []) {
      if (!p?.ID) continue;
      const works = projectWorks(p,sessions || []);
      const history = new Map();
      for (const w of works) {
        if (w.status !== 'done' || !w.hours) continue;
        const k = family(w.title);
        if (!history.has(k)) history.set(k,[]);
        history.get(k).push(w.hours);
      }
      for (const samples of history.values()) samples.sort((a,b) => a-b);
      for (const w of works) {
        const samples = history.get(family(w.title)) || [];
        const n = samples.length;
        const median = n ? (samples[(n-1)>>1] + samples[n>>1])/2 : 0;
        if (w.status === 'done') {
          w.estimate = w.hours;
          w.reason = w.hours ? '已完成，按个人互动计时' : '已完成，无可计时的个人互动';
        } else {
          w.estimate = Math.max(w.hours, Math.ceil(median*2)/2);
          w.reason = n ? '同项目同类工作 '+n+' 项，中位数 '+median+' 小时' :
            '无同类完成记录，按个人互动估算';
          if (w.due && w.due <= now+86400000) w.importance = 3;
          else if ((w.due && w.due <= now+7*86400000) || w.status === 'decision') w.importance = Math.max(2,w.importance);
          if (w.waiting) w.reason += '；'+w.waiting;
        }
        result.push(w);
      }
    }
    return result;
  }
  window.OrbitGraph = {build,effort};
})();
