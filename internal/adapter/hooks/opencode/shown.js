// Installed by floe: tells the floe window that the agent runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.
//
// The terminal interface of OpenCode 1 and Kilo Code loads this, as tui.json
// names it. Only that knows which session the window shows, and the plugin that
// tells floe runs in the server, another thread of the same process. So this
// tells that one.

import { inFloe } from "./agent.js"

export const SHOWN = "floe.shown"
const LOOK = 250

export async function tui(api) {
  if (!inFloe()) return
  const channel = new BroadcastChannel(SHOWN)
  channel.unref?.()
  let last
  const look = (again) => {
    const at = api.route.current
    // Any other page is a plugin's, over the session that was shown.
    if (at?.name !== "home" && at?.name !== "session") return
    const shown = (at.name === "session" && at.params?.sessionID) || null
    const sessions = []
    const get = (id) => id && api.state.session.get(id)
    for (let s = get(shown); s && sessions.length < 100; s = get(s.parentID))
      sessions.push({ id: s.id, parentID: s.parentID, title: s.title, agent: s.agent, directory: s.directory })
    const root = sessions.at(-1)
    const now = { shown, sessions, prompt: root && !root.parentID ? prompt(api, root.id) : undefined }
    const text = JSON.stringify(now)
    if (text === last && !again) return
    last = text
    channel.postMessage(now)
  }
  // A server that comes later, as after a change of settings, asks.
  channel.onmessage = ({ data }) => data?.ask && quietly(() => look(true))
  quietly(look)
  const timer = setInterval(() => quietly(look), LOOK)
  timer.unref?.()
  api.lifecycle.onDispose(() => {
    clearInterval(timer)
    quietly(() => channel.postMessage({ gone: true }))
    channel.close()
  })
}

// prompt is what the user last asked for in a session, as far as it is loaded.
function prompt(api, id) {
  const last = api.state.session.messages(id).findLast((m) => m.role === "user")
  if (!last) return
  const own = api.state.part(last.id).filter((part) => part.type === "text" && !part.synthetic && !part.ignored)
  return own.map((part) => part.text).filter(Boolean).join("\n") || undefined
}

// quietly keeps whatever goes wrong from the user, who has work to do.
function quietly(what) {
  try {
    return what()
  } catch {}
}

export default { id: "floe", tui }
