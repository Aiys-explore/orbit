(() => {
  'use strict'
  const [ticket, instance] = location.hash.slice(1).split('.')
  if (!/^[0-9a-f]{64}$/.test(ticket) || (instance && !/^[0-9a-f]{32}$/.test(instance))) return
  let verified = !instance
  const listeners = new Set()
  let revision = 0, busy = false, sequence = 0, expired = false
  const expiredMessage = '连接已过期，请重新打开 Orbit 插件页。'
  function host(method, params) {
    if (parent === window) return Promise.reject(new Error('请在 Magpie 内打开'))
    return new Promise((resolve, reject) => {
      const id = `orbit-${++sequence}`
      const timer = setTimeout(() => finish(null, '读取超时'), 6000)
      function finish(value, error) {
        clearTimeout(timer)
        removeEventListener('message', receive)
        if (error) reject(new Error(error))
        else resolve(value)
      }
      function receive(event) {
        const msg = event.data
        if (event.source !== parent || msg?.magpie !== 1 || msg.id !== id) return
        finish(msg.result, msg.error)
      }
      addEventListener('message', receive)
      parent.postMessage({ magpie: 1, id, method, params }, '*')
    })
  }
  host('hello', {}).catch(() => {})
  async function request(action, value) {
    if (expired) throw new Error(expiredMessage)
    if (!verified) {
      const ready = await fetch('./ready', {credentials:'omit', cache:'no-store', redirect:'error',
        referrerPolicy:'no-referrer', signal:AbortSignal.timeout(3000)})
      if (!ready.ok) throw new Error('等待本机服务')
      if ((await ready.json()).instance !== instance) {
        expired = true
        clearInterval(poll)
        throw new Error(expiredMessage)
      }
      verified = true
    }
    const response = await fetch('./control', {
      method: 'POST', redirect: 'error', credentials: 'omit', referrerPolicy: 'no-referrer',
      signal: AbortSignal.timeout(action === 'start' ? 16000 : 5500),
      headers: { 'Content-Type': 'application/json', 'X-Orbit-Page': ticket }, body: JSON.stringify({ action, value })
    })
    if (response.status === 403) {
      expired = true
      clearInterval(poll)
      throw new Error(expiredMessage)
    }
    const data = await response.json()
    if (!response.ok) throw new Error(data.error || '无法连接插件服务')
    return data
  }
  async function refresh(force = false) {
    if (!listeners.size || (!force && (busy || document.hidden || expired))) return
    const current = ++revision
    busy = true
    const data = await request('state').catch(() => ({ online: false,
      problem: expired ? expiredMessage : '暂时无法连接插件服务，正在重试。' }))
    if (revision !== current) return
    busy = false
    for (const listener of listeners) listener(data)
  }
  window.orbit = Object.freeze({
    onState(listener) { listeners.add(listener); refresh(true); return () => listeners.delete(listener) },
    async send(action, value) {
      try { return await request(action, value) }
      finally { refresh(true) }
    },
    usage(period) {
      if (!['today', '7d', '30d'].includes(period)) throw new Error('无效的用量周期')
      return host('read', { name: 'usage:summary', params: { period } })
    }
  })
  const poll = setInterval(refresh, 3500)
  document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(true) })
})()
