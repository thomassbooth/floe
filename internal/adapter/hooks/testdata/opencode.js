// Runs a plugin of floe's as OpenCode does, on what a recording has it hear:
//   opencode.js PLUGINS tui|server RECORDING
// A tui knows by itself which session it shows and what the sessions do.

import { readFileSync, writeSync } from "node:fs"
import { join } from "node:path"

const [plugins, side, recording] = process.argv.slice(2)
const heard = readFileSync(recording, "utf8").trim().split("\n").map((line) => JSON.parse(line))

// The plugin looks after each line, not by the clock.
const looks = []
globalThis.setInterval = (look) => (looks.push(look), {})

const sides = {
  async tui() {
    const { default: plugin } = await import(join(plugins, "floe", "tui.js"))
    let route = { type: "home" }
    let listener = () => {}
    const sessions = new Map()
    const running = new Set()
    const asked = { permission: new Map(), form: new Map() }
    const of = (requests) => ({ list: (id) => [...requests.values()].filter((r) => r.sessionID === id) })
    const root = (id) => (sessions.get(id)?.parentID ? root(sessions.get(id).parentID) : id)
    const take = ({ type, data: d }) => {
      if (type === "session.created") sessions.set(d.sessionID, d)
      if (type === "session.execution.started") running.add(d.sessionID)
      else if (type.startsWith("session.execution.")) running.delete(d.sessionID)
      if (type === "permission.asked") asked.permission.set(d.id, d)
      if (type === "permission.replied") asked.permission.delete(d.requestID)
      if (type === "form.created") asked.form.set(d.form.id, d.form)
      if (type === "form.replied" || type === "form.cancelled") asked.form.delete(d.id)
    }
    plugin.setup({
      ui: { router: { current: () => route } },
      data: {
        listen: (f) => ((listener = f), () => {}),
        session: {
          get: (id) => sessions.get(id),
          sync: async () => {},
          status: (id) => (running.has(id) ? "running" : "idle"),
          family: (id) => [...sessions.keys()].filter((other) => root(other) === id),
          permission: of(asked.permission),
          form: of(asked.form),
        },
      },
    })
    return (line) => {
      if (line.route) route = line.route
      else take(line)
      if (line.type && !line.lost) listener({ details: line })
      for (let i = 0; i < (line.looks ?? 1); i++) looks.forEach((look) => look())
    }
  },
  async server() {
    const { default: plugin } = await import(join(plugins, "floe.js"))
    const hooks = await plugin.server({})
    return (line) =>
      line.prompt
        ? hooks["chat.message"]?.({ sessionID: line.prompt }, { parts: [{ type: "text", synthetic: line.synthetic }] })
        : hooks.event?.({ event: line })
  },
}

const hear = await sides[side]()
for (const line of heard) await hear(line)
writeSync(1, "heard all\n")
// The test ends it by closing this.
process.stdin.on("end", () => process.exit()).resume()
