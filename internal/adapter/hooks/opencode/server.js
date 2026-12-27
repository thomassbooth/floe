// Installed by floe: tells the floe window that OpenCode 1 or Kilo Code runs in
// what it does. floe agent install replaces this file, and floe agent uninstall
// removes it.
//
// Each window of these has a server of its own in the same process, which runs
// this plugin. OpenCode 2 loads it as well, for a server that windows share, and
// has nothing to do here: its plugin is tui.js.

import { isMainThread } from "node:worker_threads"
import { createAgent, inFloe, timeOf } from "./agent.js"
import { SHOWN } from "./shown.js"

const HANDOVER = 3_000
const TITLES = "You are a title generator"
const SERVERS = ["serve", "web", "acp", "daemon", "console"]

// onlyRuns is true where a prompt is run without the interface, which mostly
// another agent does.
function onlyRuns() {
  return isMainThread && process.argv.slice(2).find((arg) => !arg.startsWith("-")) === "run"
}

// ownWindow is false in a server on its own, whose sessions other windows show.
// The one of a window runs in a thread, which no command names.
function ownWindow() {
  return !isMainThread || onlyRuns() || !process.argv.slice(2).some((arg) => SERVERS.includes(arg))
}

// There is an instance of the plugin for each directory, but one agent.
let agent
let instances = 0
const busy = new Set()
const ends = new Map()
const dirs = new Map()
// calls has, by session, what each of its tool calls was given.
const calls = new Map()
// wanted is a session to show once it is known.
let wanted
// seen is set while the interface says which session it shows.
let seen = false

const show = (id) => {
  const root = agent.root(id)
  wanted = root ? undefined : id
  if (root) agent.show(root, dirs.get(root))
  // Better none than another than the one on screen.
  else if (seen) agent.show(undefined)
}

// guess is for a prompt and for work that starts where nothing says which session
// the window shows, as in one that only runs a prompt: that is the one last
// prompted, or else the only one at work.
const guess = (id) => seen || show(id)
const follow = (id) => {
  const others = agent.family(agent.shown).some((other) => agent.get(other).running)
  if (!others && agent.root(id) !== agent.shown) guess(id)
}

const know = (id, { parentID: parent, title = "", agent: name, directory }) => {
  const [, about, by] = /^(.*) \(@(.*) subagent\)$/s.exec(title) ?? [undefined, title]
  dirs.set(id, directory)
  agent.know(id, { parent, kind: name ?? by, about })
}

// see takes what the interface says it shows, with what it has of the sessions
// from that one up. One opened from the list had no event here.
const see = ({ gone, shown, sessions = [], prompt }) => {
  if (shown === undefined) {
    if (gone) seen = false
    return
  }
  seen = true
  for (const s of sessions) if (!agent.get(s.id)?.known) know(s.id, s)
  if (!shown) {
    wanted = undefined
    return agent.show(undefined)
  }
  const root = agent.root(shown)
  if (root && !agent.get(root).prompt) agent.prompt(root, prompt)
  show(shown)
}

let channel
const watch = () => {
  if (channel) return
  channel = new BroadcastChannel(SHOWN)
  channel.onmessage = ({ data }) => quietly(() => see(data ?? {}))
  channel.unref?.()
  channel.postMessage({ ask: true })
}

const endOf = (error) =>
  error.name === "MessageAbortedError"
    ? { how: "interrupted" }
    : { how: "failed", why: error.data?.message || error.name, kind: kindOf(error) }

// UNREACHED are the codes of a server that no answer came from.
const UNREACHED =
  /^(ECONNRESET|ECONNREFUSED|ENOTFOUND|EAI_AGAIN|ETIMEDOUT|ENETUNREACH|EHOSTUNREACH|ENETDOWN|UND_ERR_\w+|ERR_SOCKET_CONNECTION_TIMEOUT|ProviderHeaderTimeoutError)$/

// kindOf goes by codes alone. isRetryable is no help: it is true for a plan that
// is used up as well, and so is a status of 429.
function kindOf({ name, data }) {
  if (name === "ProviderAuthError") return { failure: "needs_person" }
  if (name !== "APIError" || !data) return
  const { statusCode: status, responseBody, metadata } = data
  const body = typeof responseBody === "string" ? responseBody : ""
  const says = (...codes) => codes.some((code) => body.includes(`"${code}"`))
  if (says("FreeUsageLimitError", "GoUsageLimitError", "usage_limit_reached")) {
    const at = /"resets_at"\s*:\s*(\d+)/.exec(body)?.[1]
    return { failure: "limited", resets: at && timeOf(at * 1000) }
  }
  if (status === 401 || status === 402 || says("insufficient_quota", "usage_not_included", "PAID_MODEL_AUTH_REQUIRED"))
    return { failure: "needs_person" }
  if (status === 408 || status >= 500) return { failure: "passing" }
  if (!status && (UNREACHED.test(metadata?.code) || says("server_is_overloaded", "server_error"))) return { failure: "passing" }
}

const rest = (id) => {
  busy.delete(id)
  calls.delete(id)
  if (!agent.get(id)?.running) return
  const end = ends.get(id)
  agent.rest(id, end?.how, end?.why, end?.kind)
}

const ask = (id, request, what) => {
  follow(id)
  agent.ask(id, request, what)
}

// A question can come after the turn. Then nothing says that it is over.
const settle = (id, request, how) => {
  agent.settle(id, request, how)
  if (!busy.has(id) && !agent.get(id)?.asks.size) rest(id)
}

// hear takes an event of the instance whose client is given, which is the only
// one that knows the request.
function hear({ type, properties: d }, client, asks) {
  const id = d?.sessionID ?? d?.info?.id
  if (!id) return
  switch (type) {
    case "session.created":
    case "session.updated": {
      know(id, d.info)
      if (wanted) show(wanted)
      break
    }
    case "session.deleted":
      for (const all of [busy, ends, dirs, calls]) all.delete(id)
      agent.gone(id)
      break
    case "session.status":
      if (d.status.type !== "busy" && d.status.type !== "retry") return rest(id)
      // Each step of a turn says so again, also after an error it recovers from.
      // Kilo Code does once more after the last message, which is no new step.
      if (!busy.has(id) || ends.get(id)?.how !== "completed") ends.delete(id)
      busy.add(id)
      follow(id)
      agent.work(id)
      break
    case "session.idle":
      rest(id)
      break
    case "session.error":
      if (d.error) ends.set(id, endOf(d.error))
      break
    case "message.updated":
      if (d.info.role !== "assistant") return
      if (agent.get(id)?.running) agent.say(id, d.info.id)
      if (d.info.error) ends.set(id, endOf(d.info.error))
      else if (d.info.time?.completed && d.info.finish && !["tool-calls", "unknown"].includes(d.info.finish))
        ends.set(id, { how: "completed", message: d.info.id })
      // A turn that takes in another prompt goes on after a last message.
      else if (ends.get(id)?.message && ends.get(id).message !== d.info.id) ends.delete(id)
      break
    case "message.part.updated": {
      const { type, callID, tool, state } = d.part
      const known = agent.get(id)
      // The user's own text has parts too, of another message.
      if (type === "text" && known?.said?.message === d.part.messageID) agent.say(id, d.part.messageID, d.part.id, d.part.text)
      if (type !== "tool") return
      if (state.status === "completed" || state.status === "error") {
        calls.get(id)?.delete(callID)
        agent.toolOver(id, callID)
      } else if (known?.running && !agent.hasTool(id, callID)) agent.tool(id, callID, tool)
      break
    }
    case "permission.asked":
      ask(id, d.id, {
        kind: "permission",
        text: [d.permission, d.patterns?.join(" ")].filter(Boolean).join(": "),
        call: d.tool?.callID,
        ...quietly(() => asks?.permission(client, d, { call: calls.get(id)?.get(d.tool?.callID), dir: dirs.get(id) })),
      })
      break
    case "permission.replied":
      settle(id, d.requestID, "answered")
      break
    case "question.asked":
      ask(id, d.id, {
        kind: "input",
        text: d.questions?.[0]?.question,
        call: d.tool?.callID,
        ...quietly(() => asks?.question(client, d)),
      })
      break
    case "question.replied":
      settle(id, d.requestID, "answered")
      break
    case "question.rejected":
      settle(id, d.requestID, "withdrawn")
      break
  }
}

// quietly keeps whatever goes wrong from the user, who has work to do.
function quietly(what) {
  try {
    return what()
  } catch {}
}

// createPlugin makes the plugin for a kind of agent. With asks, floe can answer
// what that says of a request in full.
export const createPlugin = (kind, asks) => ({
  id: "floe",
  async server({ client } = {}) {
    if (!inFloe() || !ownWindow()) return {}
    instances++
    quietly(() => {
      agent ??= createAgent(kind, { answers: Boolean(asks) })
      agent.update()
      watch()
    })
    return {
      event: async ({ event }) => quietly(() => hear(event, client, asks)),
      // What a plugin or a subagent's result puts in is not from the user.
      "chat.message": async ({ sessionID }, { parts }) =>
        quietly(() => {
          const own = parts.filter((part) => !part.synthetic)
          if (!own.length || agent.get(sessionID)?.parent) return
          agent.prompt(sessionID, own.map((part) => part.text).filter(Boolean).join("\n"))
          guess(sessionID)
        }),
      // The system prompt is made anew for each request. The one that titles a
      // session has its ID too, and would take the note for part of the task.
      ...(!onlyRuns() && {
        "experimental.chat.system.transform": async ({ sessionID }, { system }) =>
          quietly(() => {
            const known = agent.get(sessionID)
            if (!known?.known || known.parent || !system.length || system[0].startsWith(TITLES)) return
            // Some models take only one system message.
            system[system.length - 1] += "\n\n" + startNote
          }),
      }),
      // A call runs only after this, so it is known before it asks for anything.
      // Another plugin can still change the input, but only in place.
      ...(asks && {
        "tool.execute.before": async ({ tool, sessionID, callID }, output) =>
          quietly(() => {
            if (!calls.has(sessionID)) calls.set(sessionID, new Map())
            calls.get(sessionID).set(callID, { tool, output })
          }),
      }),
      dispose: async () => {
        instances--
        // Another one follows where only the settings changed.
        setTimeout(() => instances || quietly(() => agent.show(undefined)), HANDOVER).unref?.()
      },
    }
  },
  setup() {},
})
