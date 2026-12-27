(async () => {
  const retry = document.getElementById('retry')
  retry.onclick = () => location.reload()
  try {
    await Promise.race([magpie.ready, new Promise((_, reject) => setTimeout(reject, 8000))])
    const deadline = Date.now() + 10000
    for (let i = 0; i < 20; i++) {
      const script = document.createElement('script')
      script.src = `runtime.js?tick=${Date.now()}`
      await new Promise(resolve => {
        const timer = setTimeout(resolve, 1200)
        script.onload = script.onerror = () => { clearTimeout(timer); resolve() }
        document.head.append(script)
      })
      script.remove()
      const cfg = window.orbitLauncher
      if (cfg && /^[a-f0-9]{64}$/.test(cfg.ticket) && /^[a-f0-9]{32}$/.test(cfg.instance) && Number.isInteger(cfg.port) && cfg.port > 0 && cfg.port <= 65535) {
        const root = magpie.service || `http://127.0.0.1:${cfg.port}/`
        const url = new URL(root, location.href)
        if (!url.pathname.endsWith('/')) url.pathname += '/'
        // Current Magpie sandboxes both launchers with connect-src 'none'.
        // Desktop reports an empty service string for direct loopback.
        // The destination bridge checks /ready before its first control POST.
        if (typeof magpie.service === 'string') {
          url.hash = cfg.ticket + '.' + cfg.instance
          location.replace(url.href)
          return
        }
        // Legacy hosts without the service property allow a preflight here.
        const ready = await fetch(new URL('ready', url), {
          credentials: 'omit', redirect: 'error', cache: 'no-store', referrerPolicy: 'no-referrer',
          signal: AbortSignal.timeout(1000)
        }).then(res => res.ok ? res.json() : null).catch(() => null)
        if (ready?.instance === cfg.instance) {
          url.hash = cfg.ticket
          location.replace(url.href)
          return
        }
      }
      if (Date.now() >= deadline) break
      await new Promise(resolve => setTimeout(resolve, 300))
    }
  } catch {}
  document.getElementById('hint').textContent = 'Orbit 插件服务未就绪。请确认插件目录可写，并在 Magpie 中重新启用插件。'
  retry.hidden = false
})()
