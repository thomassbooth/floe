// Installed by floe: tells the floe window that Kilo Code runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.
//
// What Kilo Code asks, in full, and how to answer it. What cannot be told in full
// gets no items, and floe then leaves it to the window.

import { isAbsolute, relative } from "node:path"
import { hunks, listed, narrow } from "./asks.js"

// GONE are the errors for a request that was settled before the answer came.
const GONE = /NotFoundError/

// result goes by what Kilo Code returns: it says false where the request still
// waits, and returns its errors.
const result = async (reply) => {
  const { data, error } = (await reply) ?? {}
  if (data === true) return { how: "accepted" }
  if (GONE.test(error?._tag ?? error?.name)) return { how: "gone" }
  if (data === false) return { how: "refused", why: "Kilo Code takes this answer only in its window" }
  throw new Error(error?.message ?? error?.data?.message ?? "Kilo Code did not say whether it took the answer")
}

export function permission(client, p, { call, dir }) {
  const reply = client?.postSessionIdPermissionsPermissionId
  const about = reply && !guarded(p) && whole(p, call && { tool: call.tool, input: call.output.args ?? {} }, dir)
  if (!about) return {}
  const always = p.approval?.capabilities?.always !== false && narrow({ action: p.permission, save: p.always })
  const choices = [
    { id: "once", label: "Allow once" },
    ...(always ? [{ id: "always", label: "Allow always", description: `In every project, from now on: ${p.always.join(", ")}` }] : []),
    { id: "reject", label: "Reject", description: "Also turns down everything else this session is asking for" },
  ]
  return {
    items: [{ ...about, options: choices.map(({ label, description }) => ({ label, description })) }],
    reply: ([{ picks }]) =>
      result(
        client.postSessionIdPermissionsPermissionId({
          path: { id: p.sessionID, permissionID: p.id },
          body: { response: choices[picks[0] - 1].id },
        }),
      ),
  }
}

// guarded is for what Kilo Code lets only a person approve. It would take floe's
// word that one did, but a script can answer through floe as well.
const guarded = ({ approval, managed, metadata }) =>
  Boolean(approval?.capabilities?.automatic === false || managed || metadata?.skillShell || metadata?.sandboxEscalation)

// whole returns all there is to know of what is to be allowed, or nothing.
function whole(p, call, dir) {
  const { permission, metadata = {} } = p
  const patterns = p.patterns?.map((pattern) => `- ${pattern}`).join("\n")
  // One that runs again says nothing of where, or of what else it was given.
  if (call?.tool === "background_process" && call.input.action !== "start") return
  switch (permission) {
    case "edit":
      return edit(p, dir)
    case "bash":
      if (call?.tool === "background_process") return { header: "Start background process", text: given(call) }
      return call?.tool === "bash" ? { header: "Shell command", text: given(call) } : undefined
    case "external_directory":
      // Nothing more is asked where the call itself is allowed.
      if (!patterns || !call) return
      return { header: "Access external directory", text: `${patterns}\n\nFor ${given(call)}` }
  }
  const { mcpInput, disableAlways, configProtected, rules, ...details } = metadata
  // A call made by a program has the ID of the call that runs the program, which
  // is not what is asked for. Those to MCP servers say what they are given.
  const input = call?.tool === permission ? { ...details, ...call.input } : mcpInput
  if (!input) return
  const text = [patterns === "- *" ? "" : patterns, listed(known(input))].filter(Boolean).join("\n")
  return { header: `Call tool ${permission}`, text: text || permission }
}

// given is a call with all that it was given.
function given({ tool, input }) {
  const { command, ...rest } = input
  return [typeof command === "string" ? `$ ${command}` : tool, listed(known(typeof command === "string" ? rest : input))]
    .filter(Boolean)
    .join("\n")
}

const known = (input) => Object.fromEntries(Object.entries(input).filter(([, value]) => value !== undefined))

const DOES = { add: "Create", delete: "Delete", update: "Edit", move: "Move" }

// edit takes the patches with their lines as they are where it can: in the others
// Kilo Code leaves out the indentation that all lines share.
function edit({ metadata, patterns }, dir) {
  const { files, filediff } = metadata ?? {}
  const name = (file) => {
    const near = dir ? relative(dir, file) : ""
    return !near || near.startsWith("..") || isAbsolute(near) ? file : near
  }
  const changes = files
    ? files.map((f) => ({ does: DOES[f.type], file: f.filePath, to: f.movePath, patch: f.patch }))
    : [{ does: "Edit", file: filediff?.file, patch: filediff?.patch }]
  // A patch is empty if the file is too large for one.
  if (!changes.length || !changes.every(({ does, file, patch }) => does && file && patch)) return
  const places = changes.flatMap(({ file, to }) => (to ? [file, to] : [file]))
  if (!patterns || patterns.length > new Set(places).size) return
  const titles = changes.map(({ does, file, to }) => `${does} ${name(file)}${to ? ` to ${name(to)}` : ""}`)
  const texts = changes.map(({ patch }) => hunks(patch) || "No lines change")
  if (changes.length === 1) return { header: titles[0], text: texts[0] }
  return { header: `Edit ${changes.length} files`, text: texts.map((text, i) => `${titles[i]}\n${text}`).join("\n\n") }
}

// ASKED and OFFERED are the properties of a question and an option that floe knows.
// Any other could say something about the answer that it would not show.
const ASKED = new Set(["question", "questionKey", "header", "headerKey", "options", "multiple", "custom", "default"])
const OFFERED = new Set(["label", "labelKey", "description", "descriptionKey", "mode"])
const only = (names, of) => Object.keys(of).every((name) => names.has(name))

export function question(client, { id, questions = [] }) {
  // The client that plugins are given has no method for this, only one within that
  // takes any route.
  const inner = client?._client
  const whole =
    typeof inner?.post === "function" &&
    questions.length > 0 &&
    questions.every(
      (q) =>
        only(ASKED, q) &&
        (q.question || q.header)?.trim() &&
        (q.options?.length || q.custom !== false) &&
        (q.options ?? []).every((o) => only(OFFERED, o) && o.label?.trim()),
    )
  if (!whole) return {}
  return {
    items: questions.map((q) => ({
      header: q.header,
      text: q.question || q.header,
      multi: q.multiple === true,
      free_text: q.custom !== false,
      options: q.options?.map(({ label, description }) => ({ label, description })),
    })),
    reply: (answers) => {
      // Kilo Code would take whatever it is given.
      if (answers.length !== questions.length) throw new Error("that does not answer every question")
      const labels = questions.map(({ options }, i) => {
        const { picks = [], text } = answers[i]
        return text ? [text] : picks.map((pick) => options[pick - 1].label)
      })
      return result(
        inner.post({
          url: "/question/{requestID}/reply",
          path: { requestID: id },
          body: { answers: labels },
          headers: { "Content-Type": "application/json" },
        }),
      )
    },
  }
}
