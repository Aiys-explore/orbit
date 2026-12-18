(() => {
  'use strict';

  // Each agent is a head-only mascot whose logo is fused into a solid colour
  // block with grokbot-style pill/arch eyes painted straight onto it. Status
  // drives the aura, block motion, eye expression and badge around the mark;
  // clicking a mascot plays a short poke reaction (hop, block wiggle, happy
  // eyes).
  const META = {
    'claude': { color: '#d97757', accent: '#f9d6c8', deep: '#b75a3e', label: 'Claude Code' },
    'codex': { color: '#10a37f', accent: '#b4ecd9', deep: '#0b785e', label: 'Codex' },
    'zcode': { color: '#7666ff', accent: '#d6d0ff', deep: '#5242cc', label: 'ZCode' },
    'minimax-code': { color: '#f13d78', accent: '#ffbea0', deep: '#cd2c76', label: 'MiniMax Code' },
    'deepseek': { color: '#4d6bfe', accent: '#c5d2ff', deep: '#2d48cc', label: 'DeepSeek Harness' }
  };
  const GENERIC = { color: '#7c8aa5', accent: '#cbd5f5', deep: '#53607a', label: 'Agent' };
  const STATES = ['idle', 'working', 'waiting_approval', 'done', 'error'];
  let uidSeq = 0;

  function svgWrap(inner) {
    return '<svg class="bot-char" viewBox="0 0 72 72" aria-hidden="true">' + inner + '</svg>';
  }

  // Grokbot-style eyes drawn around (0,0), placed with translate/scale.
  // CSS swaps one expression group per status.
  function eyesMarkup(cx, cy, fs) {
    let tr = 'translate(' + cx + ' ' + cy + ')';
    if (fs && fs !== 1) tr += ' scale(' + fs + ')';
    return '<g class="bot-eyes" transform="' + tr + '">' +
        '<g class="eyes-open">' +
          '<rect class="eye eye-l" x="-8" y="-4.7" width="5.2" height="9.4" rx="2.6"/>' +
          '<rect class="eye eye-r" x="2.8" y="-4.7" width="5.2" height="9.4" rx="2.6"/>' +
        '</g>' +
        '<g class="eyes-happy">' +
          '<path d="M-8.4 0.6 Q-5.4 -3.6 -2.4 0.6 M2.4 0.6 Q5.4 -3.6 8.4 0.6"/>' +
        '</g>' +
        '<g class="eyes-x">' +
          '<path d="M-7.9 -2.4 L-2.9 2.4 M-7.9 2.4 L-2.9 -2.4 M2.9 -2.4 L7.9 2.4 M2.9 2.4 L7.9 -2.4"/>' +
        '</g>' +
      '</g>';
  }

  const CLAUDE_RAYS = [25.5, 23.0, 27.4, 24.2, 28.0, 23.4, 27.0, 22.8, 27.6, 24.0, 28.2, 24.6];
  const MINIMAX_BARS = [
    [14.5, 39, 26], [25.25, 32, 48], [36, 45, 42], [46.75, 33, 48], [57.5, 35, 30]
  ];

  function charMarkup(agent) {
    const uid = ++uidSeq;
    switch (agent) {
      case 'claude': {
        let rays = '<g class="char-logo char-rays shape">';
        for (let i = 0; i < 12; i++) {
          const len = CLAUDE_RAYS[i];
          rays += '<rect x="32.3" y="' + (36 - len).toFixed(2) + '" width="7.4" height="' + (len - 4).toFixed(2) +
            '" rx="3.7" transform="rotate(' + (-90 + i * 30) + ' 36 36)"/>';
        }
        rays += '<circle cx="36" cy="36" r="14"/></g>';
        return svgWrap(rays + eyesMarkup(36, 36, 1));
      }
      case 'codex': {
        let lobes = '<g class="char-logo char-codex shape">';
        for (let i = 0; i < 6; i++) {
          const a = Math.PI / 2 + i * Math.PI / 3;
          lobes += '<circle cx="' + (36 + 15 * Math.cos(a)).toFixed(2) + '" cy="' + (36 + 15 * Math.sin(a)).toFixed(2) + '" r="13.2"/>';
        }
        lobes += '<circle cx="36" cy="36" r="17"/></g>';
        return svgWrap(lobes + eyesMarkup(36, 36, 1));
      }
      case 'zcode':
        return svgWrap(
          '<g class="char-logo char-zshape shape">' +
            '<rect x="9" y="8.05" width="54" height="17.5" rx="8.75"/>' +
            '<rect x="9" y="46.45" width="54" height="17.5" rx="8.75"/>' +
            '<rect x="9.2" y="27.25" width="53.6" height="17.5" rx="8.75" transform="rotate(-45.73 36 36)"/>' +
          '</g>' +
          eyesMarkup(36, 36.3, 0.86));
      case 'minimax-code': {
        const gradId = 'mm-grad-' + uid;
        let bars = '';
        for (const [cx, cy, h] of MINIMAX_BARS) {
          bars += '<rect x="' + (cx - 5.75).toFixed(2) + '" y="' + (cy - h / 2).toFixed(2) +
            '" width="11.5" height="' + h.toFixed(2) + '" rx="5.75"/>';
        }
        return svgWrap(
          '<defs><linearGradient id="' + gradId + '" gradientUnits="userSpaceOnUse" x1="8.75" y1="0" x2="63.25" y2="0">' +
            '<stop offset="0" stop-color="#e82c7a"/><stop offset=".55" stop-color="#f83e64"/><stop offset="1" stop-color="#ff7a3c"/>' +
          '</linearGradient></defs>' +
          '<g class="char-logo char-wave" fill="url(#' + gradId + ')">' + bars + '</g>' +
          eyesMarkup(36, 36, 0.97));
      }
      case 'deepseek':
        return svgWrap(
          '<g class="char-logo char-whale">' +
            '<image href="/logo/deepseek" x="2" y="2" width="68" height="68" preserveAspectRatio="xMidYMid meet"/>' +
            '<circle cx="42.2" cy="34.9" r="7.1" fill="#4d6bfe"/>' +
          '</g>' +
          eyesMarkup(35.6, 32.2, 0.92));
      default:
        return svgWrap(
          '<g class="char-logo char-bot shape">' +
            '<rect x="32.8" y="8" width="6.4" height="13" rx="3.2"/>' +
            '<circle cx="36" cy="7.6" r="4.6"/>' +
            '<rect x="9.5" y="12" width="53" height="53" rx="18"/>' +
          '</g>' +
          eyesMarkup(36, 38.5, 1));
    }
  }

  function create(agent, status) {
    const meta = META[agent] || GENERIC;
    const el = document.createElement('span');
    el.className = 'bot';
    el.dataset.agent = META[agent] ? agent : 'generic';
    el.dataset.status = STATES.indexOf(status) >= 0 ? status : 'idle';
    el.style.setProperty('--bot-color', meta.color);
    el.style.setProperty('--bot-accent', meta.accent);
    el.style.setProperty('--bot-deep', meta.deep);
    el.setAttribute('aria-hidden', 'true');
    el.innerHTML =
      '<span class="bot-aura"></span>' +
      '<span class="bot-frame">' +
        '<span class="bot-art">' + charMarkup(agent) + '</span>' +
        '<svg class="bot-overlay" viewBox="0 0 72 72" aria-hidden="true">' +
          '<g class="bot-orbit">' +
            '<circle cx="36" cy="2.5" r="2.4"/>' +
            '<circle cx="66" cy="54" r="2"/>' +
            '<circle cx="6" cy="54" r="2"/>' +
          '</g>' +
          '<g class="bot-badge">' +
            '<circle class="badge-bg" cx="58" cy="15" r="9.5"/>' +
            '<text class="badge-text" x="58" y="19.4" text-anchor="middle">!</text>' +
            '<path class="badge-check" d="M53.4 15 l3.2 3.2 l5.6 -6"/>' +
          '</g>' +
          '<g class="bot-talk-bubble">' +
            '<rect x="46" y="1" width="25" height="15" rx="7.5"/>' +
            '<circle class="td td1" cx="52" cy="8.6" r="1.8"/>' +
            '<circle class="td td2" cx="58.5" cy="8.6" r="1.8"/>' +
            '<circle class="td td3" cx="65" cy="8.6" r="1.8"/>' +
          '</g>' +
        '</svg>' +
      '</span>';
    el.addEventListener('click', (e) => {
      e.stopPropagation();
      poke(el);
      talk(el, 850);
    });
    return el;
  }

  function setState(el, status) {
    if (!el) return;
    el.dataset.status = STATES.indexOf(status) >= 0 ? status : 'idle';
  }

  function talk(el, ms) {
    if (!el) return;
    el.classList.remove('is-talking');
    // Force the class change to be observed so repeated messages retrigger the animation.
    void el.offsetWidth;
    el.classList.add('is-talking');
    if (el._talkTimer) clearTimeout(el._talkTimer);
    el._talkTimer = setTimeout(() => {
      el.classList.remove('is-talking');
      el._talkTimer = null;
    }, ms || 1800);
  }

  function poke(el, ms) {
    if (!el) return;
    el.classList.remove('is-poked');
    // Restart the reaction even when clicked repeatedly while it is playing.
    void el.offsetWidth;
    el.classList.add('is-poked');
    if (el._pokeTimer) clearTimeout(el._pokeTimer);
    el._pokeTimer = setTimeout(() => {
      el.classList.remove('is-poked');
      el._pokeTimer = null;
    }, ms || 660);
  }

  let lookRaf = null;
  let lastPointer = null;
  window.addEventListener('pointermove', (e) => {
    lastPointer = e;
    if (lookRaf) return;
    lookRaf = requestAnimationFrame(() => {
      lookRaf = null;
      if (!lastPointer) return;
      const x = Math.max(-1, Math.min(1, (lastPointer.clientX / Math.max(1, window.innerWidth)) * 2 - 1));
      const y = Math.max(-1, Math.min(1, (lastPointer.clientY / Math.max(1, window.innerHeight)) * 2 - 1));
      document.documentElement.style.setProperty('--look-x', x.toFixed(2));
      document.documentElement.style.setProperty('--look-y', y.toFixed(2));
    });
  }, { passive: true });

  window.HudBot = { META: META, create: create, setState: setState, talk: talk, poke: poke };
})();
