// Installed by floe: tells the floe window that the agent runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.
//
// This is what the plugins have in common: which sessions there are, what they
// do, and telling floe of the one that the window shows, with its subagents.

import { spawn } from "node:child_process"
import { createHash } from "node:crypto"

const FIRST_RETRY = 10_000
const LAST_RETRY = 600_000
// A floe that does not read is of no use, and must not cost memory.
const MOST_UNREAD = 1 << 20

// floe refuses lines and IDs beyond a length. Some models name their calls with
// hundreds of characters.
const LONGEST_ID = 200
const LONGEST_TEXT = 1000
const short = (id) => (id?.length > LONGEST_ID ? createHash("sha256").update(id).digest("hex") : id)
const cut = (text) => (typeof text === "string" ? text.slice(0, LONGEST_TEXT) : undefined)

export const inFloe = () => Boolean(process.env.FLOE_PANE)

// pipe keeps one floe running to write lines to. If that fails or ends, it tries
// again, ever less often, when something is to be said.
function pipe(kind) {
  let floe
  let tried = 0
  let wait = 0
  const drop = (p) => {
    if (floe !== p) return
    floe = undefined
    if (Date.now() - tried > LAST_RETRY) wait = 0
  }
  return {
    // open reports whether there is a new floe, which knows nothing yet.
    open() {
      if (floe || Date.now() - tried < wait) return false
      tried = Date.now()
      wait = Math.min(wait ? wait * 2 : FIRST_RETRY, LAST_RETRY)
      try {
        const args = ["agent", "observe", "--quiet", "--kind", kind, "--pid", String(process.pid)]
        const p = spawn(process.env.FLOE_BIN || "floe", args, { stdio: ["pipe", "ignore", "ignore"] })
        floe = p
        p.on("error", () => drop(p))
        p.on("exit", () => drop(p))
        p.stdin.on("error", () => drop(p))
        // It ends with its input, so neither holds the agent up.
        p.unref()
        p.stdin.unref?.()
      } catch {
        floe = undefined
      }
      return floe !== undefined
    },
    write(line) {
      const p = floe
      if (!p) return
      try {
        p.stdin.write(JSON.stringify(line) + "\n")
        if (p.stdin.writableLength > MOST_UNREAD) {
          drop(p)
          p.kill()
        }
      } catch {
        drop(p)
      }
    },
    close() {
      const p = floe
      floe = undefined
      wait = Infinity
      tried = Date.now()
      try {
        p?.stdin.end()
      } catch {}
    },
  }
}

// createAgent follows all sessions it is told of, and tells floe of the one shown.
export function createAgent(kind) {
  const floe = pipe(kind)
  const sessions = new Map()
  let shown
  let dir
  // told has the sessions that floe takes to be at work.
  let told = new Set()

  const session = (id) => {
    let s = sessions.get(id)
    if (!s) sessions.set(id, (s = { running: false, tools: new Map(), asks: new Map() }))
    return s
  }
  // root is undefined as long as not all sessions above are known.
  const root = (id) => {
    const seen = new Set()
    while (sessions.get(id)?.known && !seen.has(id)) {
      const { parent } = sessions.get(id)
      if (!parent) return id
      seen.add(id)
      id = parent
    }
  }
  const depth = (id) => {
    let n = 0
    for (let s = sessions.get(id); s?.parent && n < 100; s = sessions.get(s.parent)) n++
    return n
  }
  const family = (top) =>
    top ? [...sessions.keys()].filter((id) => root(id) === top).sort((a, b) => depth(a) - depth(b)) : []

  const write = (id, event, more) => {
    const line = { event, conversation: shown, ...more }
    if (id !== shown) {
      line.child = id
      const { parent } = sessions.get(id)
      if (parent !== shown) line.parent = parent
    }
    floe.write(line)
  }
  const begun = () => floe.write({ event: "started", conversation: shown, dir })

  // update tells of all that floe does not know to be at work.
  const update = () => {
    if (floe.open()) {
      told = new Set()
      begun()
    }
    if (!shown) return
    for (const id of family(shown)) {
      const s = sessions.get(id)
      if (!s.running || told.has(id)) continue
      told.add(id)
      if (id === shown) write(id, "turn_started")
      else write(id, "child_started", { kind: s.kind, about: s.about, background: true })
      for (const [call, tool] of s.tools) write(id, "tool_started", { call, tool })
      for (const [request, ask] of s.asks) write(id, "asked", { request, ...ask })
    }
  }

  const work = (id) => {
    session(id).running = true
    update()
  }
  const rest = (id, how, why) => {
    const s = session(id)
    s.running = false
    s.tools.clear()
    s.asks.clear()
    if (told.delete(id)) write(id, id === shown ? "turn_ended" : "child_ended", { how, why: cut(why) })
    // floe takes what a subagent started to be stopped along with it.
    if (id !== shown && how !== "completed" && how !== "failed")
      for (const other of [...told]) if (above(other, id)) told.delete(other)
    update()
  }
  const above = (id, top) => {
    for (let s = sessions.get(id), n = 0; s?.parent && n < 100; s = sessions.get(s.parent), n++)
      if (s.parent === top) return true
    return false
  }

  const agent = {
    root,
    family,
    work,
    rest,
    get shown() {
      return shown
    },
    get: (id) => sessions.get(id),
    // know takes in who a session is. A root has no parent.
    know(id, { parent, kind, about }) {
      Object.assign(session(id), { known: true, parent, kind, about: cut(about) })
      update()
    },
    // show says which root session the window shows, if any, and where that works.
    show(id, where) {
      if (id !== shown) {
        // What goes on there goes on unseen.
        if (told.delete(shown)) write(shown, "turn_ended")
        if (told.size) write(shown, "children_left", { running: [] })
        told = new Set()
        shown = id
        dir = where
        if (shown) {
          floe.open()
          begun()
        }
      } else if (shown && where !== dir) {
        dir = where
        begun()
      }
      update()
    },
    hasTool: (id, call) => Boolean(sessions.get(id)?.tools.has(short(call))),
    tool(id, call, tool) {
      call = short(call)
      if (!session(id).running) work(id)
      session(id).tools.set(call, tool)
      if (told.has(id)) write(id, "tool_started", { call, tool })
    },
    toolOver(id, call) {
      call = short(call)
      const s = session(id)
      const tool = s.tools.get(call)
      s.tools.delete(call)
      for (const [request, ask] of s.asks) if (ask.call === call) s.asks.delete(request)
      if (told.has(id)) write(id, "tool_ended", { call, tool })
    },
    ask(id, request, { kind, text, call }) {
      const ask = { kind, text: cut(text), call: short(call) }
      if (!session(id).running) work(id)
      if (session(id).asks.has(request)) return
      session(id).asks.set(request, ask)
      if (told.has(id)) write(id, "asked", { request, ...ask })
    },
    settle(id, request, how) {
      if (session(id).asks.delete(request) && told.has(id)) write(id, "settled", { request, how })
    },
    gone(id) {
      if (sessions.get(id)?.running) rest(id)
      if (id === shown) agent.show(undefined)
      sessions.delete(id)
    },
    update,
    close: floe.close,
  }
  return agent
}
