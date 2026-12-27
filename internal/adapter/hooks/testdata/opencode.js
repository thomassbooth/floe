// Runs a plugin of floe's as OpenCode does, on what a recording has it hear:
//   opencode.js PLUGINS tui|server|window RECORDING
// A tui knows by itself which session it shows and what the sessions do. Its
// client keeps the replies it is given in the file REPLIES. A line with results
// waits until the plugin has said as often to floe, in the file SAID, what came
// of an answer. One to keep has what the hook made of its output put in the file
// KEPT. A server gives the plugin a client only if there is such a file, and
// one without its inner client if BARE is set. That does not know a request whose
// line says unknown. A window is a server with the terminal interface of OpenCode 1
// in the same process, which loads the plugins that tui.json names. Its lines
// with a route say where the user goes, and those with known what the interface
// has of a session that no event told of.

import { appendFileSync, existsSync, readFileSync, statSync, writeSync } from "node:fs"
import { dirname, join, resolve } from "node:path"

const [plugins, side, recording] = process.argv.splice(2, 3)
const heard = readFileSync(recording, "utf8").trim().split("\n").map((line) => JSON.parse(line))

// The plugin looks after each line, not by the clock.
const looks = []
globalThis.setInterval = (look) => (looks.push(look), {})

// Threads of one process hear each other at once here, not some time later.
const channels = new Map()
globalThis.BroadcastChannel = class {
  constructor(name) {
    this.name = name
    channels.set(name, [...(channels.get(name) ?? []), this])
  }
  postMessage(data) {
    for (const other of channels.get(this.name)) if (other !== this) other.onmessage?.({ data: structuredClone(data) })
  }
  close() {
    channels.set(this.name, channels.get(this.name).filter((other) => other !== this))
  }
  unref() {}
}

// interfacePlugins are found as OpenCode 1.19.6 and Kilo Code 7.11.3 find them: by
// the paths in tui.json, where one to a package means what that exports for it.
async function interfacePlugins() {
  const config = dirname(plugins)
  const file = ["tui.json", "tui.jsonc"].map((name) => join(config, name)).find(existsSync)
  if (!file) return []
  const specs = JSON.parse(readFileSync(file, "utf8").replace(/^\s*\/\/.*$/gm, "")).plugin ?? []
  return Promise.all(
    specs.map(async (spec) => {
      let target = resolve(config, spec)
      const dir = statSync(target).isDirectory() ? target : dirname(target)
      const pkg = join(dir, "package.json")
      const entry = existsSync(pkg) && JSON.parse(readFileSync(pkg, "utf8")).exports?.["./tui"]
      if (entry) target = resolve(dir, entry)
      const { default: plugin } = await import(target)
      if (typeof plugin?.id !== "string" || typeof plugin.tui !== "function" || plugin.server)
        throw new TypeError(`Plugin ${spec} must default export an object with an id and tui(), and no server()`)
      return plugin
    }),
  )
}

const results = async (n) => {
  while (!existsSync(process.env.SAID) || readFileSync(process.env.SAID, "utf8").split('"answer_result"').length <= n)
    await new Promise((resolve) => setTimeout(resolve, 5))
}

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
    const messages = new Map()
    const prompts = new Map()
    const reply = (requests, id, input, event) => {
      if (process.env.REPLIES) appendFileSync(process.env.REPLIES, JSON.stringify(input) + "\n")
      if (!requests.has(id)) return Promise.reject({ _tag: "PermissionNotFoundError", message: "not found" })
      if (input.decision === "reject") return Promise.reject(new Error("not today"))
      take(event)
      listener({ details: event })
      return Promise.resolve()
    }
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
      client: {
        permission: {
          reply: (r) =>
            reply(asked.permission, r.requestID, r, {
              type: "permission.replied",
              data: { sessionID: r.sessionID, requestID: r.requestID, reply: r.decision },
            }),
        },
        session: {
          form: {
            reply: (r) =>
              reply(asked.form, r.formID, r, { type: "form.replied", data: { sessionID: r.sessionID, id: r.formID } }),
          },
        },
      },
      ui: { router: { current: () => route } },
      data: {
        listen: (f) => ((listener = f), () => {}),
        session: {
          get: (id) => sessions.get(id),
          sync: async () => {},
          status: (id) => (running.has(id) ? "running" : "idle"),
          family: (id) => [...sessions.keys()].filter((other) => root(other) === id),
          message: { list: (id) => prompts.get(id) ?? [], get: (session, id) => messages.get(session + id), sync: async () => {} },
          permission: of(asked.permission),
          form: of(asked.form),
        },
      },
    })
    return async (line) => {
      if (line.results) return results(line.results)
      if (line.route) route = line.route
      else if (line.user) prompts.set(line.user, [...(prompts.get(line.user) ?? []), { type: "user", text: line.text }, { type: "assistant" }])
      else if (line.message) messages.set(line.session + line.message.id, line.message)
      else take(line)
      if (line.type && !line.lost) listener({ details: line })
      for (let i = 0; i < (line.looks ?? 1); i++) looks.forEach((look) => look())
    }
  },
  async server() {
    const { default: plugin } = await import(join(plugins, "floe.js"))
    const asked = new Set()
    // As Kilo Code 7.11.3 does: false for what only a person may approve, and an
    // error that is returned, not thrown.
    const reply = async (id, input, type, guarded) => {
      appendFileSync(process.env.REPLIES, JSON.stringify(input) + "\n")
      if (!asked.has(id)) return { error: { _tag: "RequestNotFoundError", requestID: id, message: "not found" } }
      if (guarded) return { data: false }
      asked.delete(id)
      await hooks.event({ event: { type, properties: { sessionID: "a", requestID: id } } })
      return { data: true }
    }
    const client = process.env.REPLIES && {
      postSessionIdPermissionsPermissionId(input) {
        return reply(input.path.permissionID, input, "permission.replied", input.path.permissionID === "guarded")
      },
      ...(!process.env.BARE && {
        _client: { post: (input) => reply(input.path.requestID, input, "question.replied") },
      }),
    }
    const hooks = await plugin.server({ client })
    return (line) => {
      if (line.results) return results(line.results)
      if (line.hook) {
        const done = hooks[line.hook]?.(line.input, line.output)
        if (line.keep) appendFileSync(process.env.KEPT, JSON.stringify(line.output) + "\n")
        return done
      }
      if (line.type?.endsWith(".asked") && !line.unknown) asked.add(line.properties.id)
      return line.prompt
        ? hooks["chat.message"]?.({ sessionID: line.prompt }, { parts: [{ type: "text", text: line.text, synthetic: line.synthetic }] })
        : hooks.event?.({ event: line })
    }
  },
  async window() {
    let route = { name: "home" }
    const sessions = new Map()
    const messages = new Map()
    const parts = new Map()
    const say = (session, role, part) => {
      const id = `msg_${parts.size}`
      messages.set(session, [...(messages.get(session) ?? []), { id, sessionID: session, role }])
      parts.set(id, [{ id: `prt_${parts.size}`, messageID: id, ...part }])
    }
    const hear = await sides.server()
    const loaded = await interfacePlugins()
    if (!loaded.length) throw new Error("tui.json names no plugin")
    for (const plugin of loaded)
      await plugin.tui({
        route: { get current() { return route } },
        state: {
          session: { get: (id) => sessions.get(id), messages: (id) => messages.get(id) ?? [] },
          part: (id) => parts.get(id) ?? [],
        },
        lifecycle: { onDispose: () => () => {} },
      })
    return async (line) => {
      if (line.route) route = line.route
      else if (line.known) {
        sessions.set(line.known.id, line.known)
        if (line.user) say(line.known.id, "user", { type: "text", text: line.user })
      } else {
        const info = line.properties?.info
        if (line.type === "session.created" || line.type === "session.updated") sessions.set(info.id, info)
        if (line.prompt) say(line.prompt, "user", { type: "text", text: line.text, synthetic: line.synthetic })
        if (line.type === "message.updated" && info.role === "assistant") say(info.sessionID, "assistant", { type: "text", text: "" })
        await hear(line)
      }
      looks.forEach((look) => look())
    }
  },
}

const hear = await sides[side]()
for (const line of heard) await hear(line)
writeSync(1, "heard all\n")
// The test ends it by closing this.
process.stdin.on("end", () => process.exit()).resume()
