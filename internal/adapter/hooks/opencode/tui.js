// Installed by floe: tells the floe window that OpenCode runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.
//
// OpenCode 2 has one server for all its windows, so only a plugin of the terminal
// interface knows which session its window shows. It hears of all of them, and
// can answer what they ask by the ID of the request. OpenCode 1 finds this file
// as the interface's plugin of the directory too, and runs tui.

import { existsSync } from "node:fs"
import { createAgent, inFloe, timeOf } from "./agent.js"
import { permission, question } from "./asks.js"
import { tui } from "./shown.js"

const LOOK = 250
// PATIENCE is for how many looks OpenCode's own list may contradict an event,
// as it can lag behind.
const PATIENCE = 8
const HANDOVER = 3_000
const latest = Symbol.for("floe.opencode")

// FAILURES has the types of an error that leave no doubt. A rate limit does, as a
// provider can call a plan's limit that.
const FAILURES = {
  "provider.transport": "passing",
  "provider.timeout": "passing",
  "provider.chatgpt-limit": "limited",
  "provider.go-limit": "limited",
  "provider.free-limit": "limited",
  "provider.budget-limit": "limited",
  "provider.auth": "needs_person",
  "provider.go-access": "needs_person",
  "provider.go-active": "needs_person",
  "provider.chatgpt-workspace-limit": "needs_person",
}

function kindOf(error) {
  const wait = error?.retryAfterMs
  let failure = FAILURES[error?.type]
  // A quota is a plan's or money, and only a plan's comes back by itself.
  if (error?.type === "provider.quota" && wait > 0) failure = "limited"
  // It has this type for a quota as well, if a provider says so without a status.
  if (error?.type === "provider.internal") {
    const { status, message, response } = error
    const failed = status ? status === 408 || status >= 500 : !/exhausted/i.test(`${message} ${response?.body}`)
    if (failed) failure = "passing"
  }
  return { failure, resets: failure === "limited" && wait > 0 ? timeOf(Date.now() + wait) : undefined }
}

function follow(ctx) {
  const agent = createAgent("opencode", { answers: Boolean(ctx.client) })
  const { data, ui } = ctx
  // heard has the sessions whose work events told of, and settled the requests.
  const heard = new Set()
  const settled = new Set()
  const looked = new Map()
  const odd = new Map()
  const fetched = new Set()

  // learn reports whether a session and all above it are known.
  const learn = (id) => {
    for (const seen = new Set(); id && !seen.has(id); id = agent.get(id).parent) {
      seen.add(id)
      if (agent.get(id)?.known) continue
      const info = data.session.get(id)
      if (!info) {
        if (!fetched.has(id)) {
          fetched.add(id)
          Promise.resolve(data.session.sync(id)).catch(() => {})
        }
        return false
      }
      agent.know(id, { parent: info.parentID, kind: info.agent, about: info.title })
    }
    return true
  }

  const look = () => {
    const at = ui.router.current()
    if (at.type === "home") agent.show(undefined)
    if (at.type === "session" && learn(at.sessionID)) {
      const root = agent.root(at.sessionID)
      const dir = data.session.get(root)?.location?.directory
      agent.prompt(root, data.session.message.list?.(root)?.findLast((m) => m.type === "user")?.text)
      agent.show(root, dir && existsSync(dir) ? dir : undefined)
    }
  }

  // differs reports whether a contradiction has lasted.
  const differs = (key, is) => {
    if (!is) {
      odd.delete(key)
      return false
    }
    odd.set(key, (odd.get(key) ?? 0) + 1)
    if (odd.get(key) < PATIENCE) return false
    odd.delete(key)
    return true
  }

  // asks tells of a request, and for a while looks again for what was not known of
  // it yet.
  const asks = (id, request, about) => {
    const known = agent.get(id)?.asks.get(request)
    if (known?.answerable) return
    const n = looked.get(request) ?? 0
    if (known && n >= PATIENCE) return
    looked.set(request, n + 1)
    agent.ask(id, request, about())
  }

  // compare finds what no event told of: what was so before the plugin came, and
  // what happened while there was no connection to the server.
  const compare = (id) => {
    if (!learn(id)) return
    const running = data.session.status(id) === "running"
    const known = agent.get(id)
    const changed = differs(id, running !== known.running)
    if (running && !known.running && (changed || !heard.has(id))) agent.work(id)
    if (!running && changed) agent.rest(id)
    if (!known.running) return
    const permissions = data.session.permission.list(id) ?? []
    const forms = data.session.form.list(id) ?? []
    for (const p of permissions) if (!settled.has(p.id)) asks(id, p.id, () => permission(ctx, p))
    for (const f of forms) if (!settled.has(f.id)) asks(id, f.id, () => question(ctx, f))
    const open = new Set([...permissions, ...forms].map((r) => r.id))
    for (const request of [...known.asks.keys()])
      if (differs(request, !open.has(request))) agent.settle(id, request, "withdrawn")
  }

  const hear = ({ type, data: d }) => {
    const id = d?.sessionID ?? d?.form?.sessionID
    // A question that belongs to no session is shown by every window.
    if (!id || id === "global") return
    switch (type) {
      case "session.created":
        agent.know(id, { parent: d.parentID, kind: d.agent, about: d.title })
        break
      case "session.deleted":
        heard.delete(id)
        agent.gone(id)
        break
      case "session.execution.started":
        heard.add(id)
        learn(id)
        agent.work(id)
        break
      case "session.execution.succeeded":
        heard.add(id)
        agent.rest(id, "completed")
        break
      case "session.execution.failed":
        heard.add(id)
        agent.rest(id, "failed", d.error?.message, kindOf(d.error))
        break
      case "session.execution.interrupted":
        heard.add(id)
        agent.rest(id, "interrupted")
        break
      case "session.text.ended":
        agent.say(id, d.assistantMessageID, d.ordinal, d.text)
        break
      case "session.tool.input.started":
        agent.tool(id, d.id, d.name)
        break
      case "session.tool.success":
      case "session.tool.failed":
        agent.toolOver(id, d.id)
        break
      case "permission.asked":
        asks(id, d.id, () => permission(ctx, d))
        break
      case "permission.replied":
        settled.add(d.requestID)
        agent.settle(id, d.requestID, "answered")
        break
      case "form.created":
        asks(id, d.form.id, () => question(ctx, d.form))
        break
      case "form.replied":
        settled.add(d.id)
        agent.settle(id, d.id, "answered")
        break
      case "form.cancelled":
        settled.add(d.id)
        agent.settle(id, d.id, "withdrawn")
        break
      default:
        return
    }
    look()
  }

  const off = data.listen((x) => quietly(() => hear(x.details ?? x)))
  const every = () => {
    look()
    const seen = agent.shown ? data.session.family(agent.shown) : []
    for (const id of new Set([...seen, ...agent.family(agent.shown)])) compare(id)
    agent.update()
  }
  quietly(every)
  const timer = setInterval(() => quietly(every), LOOK)
  timer.unref?.()

  const me = (globalThis[latest] = {})
  return () => {
    off()
    clearInterval(timer)
    // An update of the plugin loads the new one next. Without one, nobody would
    // say when what goes on now is over.
    setTimeout(() => {
      if (globalThis[latest] === me) agent.show(undefined)
      agent.close()
    }, HANDOVER).unref?.()
  }
}

// quietly keeps whatever goes wrong from the user, who has work to do.
function quietly(what) {
  try {
    return what()
  } catch {}
}

export default {
  id: "floe",
  setup(ctx) {
    if (inFloe()) return quietly(() => follow(ctx))
  },
  tui,
}
