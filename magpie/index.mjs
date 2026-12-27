import { serveOrbit } from './lib/service.mjs'

let active
let pending = Promise.resolve()

function serialize(operation) {
  const result = pending.then(operation)
  pending = result.catch(() => {})
  return result
}

function close(server) {
  return new Promise(resolve => {
    server.close(resolve)
    server.closeAllConnections?.()
  })
}

export const OrbitPlugin = (_input, options = {}) => serialize(async () => {
  const port = options?.port ?? 38471
  if (active?.server.listening && active.port === port) return active.hooks
  const server = await serveOrbit(options)
  const previous = active
  const hooks = {
    dispose: () => serialize(async () => {
      if (active?.server !== server) return
      active = undefined
      await close(server)
    })
  }
  active = { server, port, hooks }
  if (previous?.server.listening) await close(previous.server)
  return hooks
})
