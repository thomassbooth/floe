// Installed by floe: tells the floe window that Kilo Code runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.
//
// What Kilo Code asks other than OpenCode 1, of which it is a fork.

import { narrow } from "./asks.js"
import { createAsks, given } from "./v1-asks.js"

export const { permission, question } = createAsks({
  name: "Kilo Code",
  // guarded is for what Kilo Code lets only a person approve. It would take floe's
  // word that one did, but a script can answer through floe as well.
  guarded: ({ approval, managed, metadata }) =>
    Boolean(approval?.capabilities?.automatic === false || managed || metadata?.skillShell || metadata?.sandboxEscalation),
  always: (p) =>
    p.approval?.capabilities?.always !== false &&
    narrow({ action: p.permission, save: p.always }) &&
    `In every project, from now on: ${p.always.join(", ")}`,
  own({ permission }, call) {
    if (call?.tool !== "background_process") return
    // One that runs again says nothing of where, or of what else it was given.
    if (call.input.action !== "start") return false
    if (permission === "bash") return { header: "Start background process", text: given(call) }
  },
  // The patch of one edit has its lines as they are.
  edited: ({ filediff }) => ({ file: filediff?.file, patch: filediff?.patch }),
  // Calls to MCP servers by a program say what they are given.
  told: ({ mcpInput, disableAlways, configProtected, rules, ...details }) => ({ details, input: mcpInput }),
})
