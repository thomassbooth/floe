// Installed by floe: tells the floe window that OpenCode runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.
//
// What OpenCode 2 asks, in full, and how to answer it. OpenCode's own dialog
// leaves out what does not fit, such as all but the first file of an edit. So
// what cannot be told in full here gets no items, and floe then leaves it to the
// window.

// GONE are the errors for a request that was settled before the answer came.
const GONE = /NotFoundError|AlreadySettledError/

const result = async (reply) => {
  try {
    await reply
    return { how: "accepted" }
  } catch (error) {
    if (GONE.test(error?._tag ?? error?.name)) return { how: "gone" }
    throw error
  }
}

export function permission(ctx, p) {
  const about = whole(ctx, p)
  const choices = [
    { id: "once", label: "Allow once" },
    ...(narrow(p) ? [{ id: "always", label: "Always allow", description: `In this project, from now on: ${p.save.join(", ")}` }] : []),
    { id: "reject", label: "Reject", description: "Also turns down whatever else this step is asking for" },
  ]
  return {
    kind: "permission",
    text: p.message || [p.action, p.resources?.join(" ")].filter(Boolean).join(": "),
    call: p.source?.id,
    items: about && [
      {
        header: about.header,
        text: [p.message, about.text].filter(Boolean).join("\n\n"),
        options: choices.map(({ label, description }) => ({ label, description })),
      },
    ],
    reply: ([{ picks }]) =>
      result(
        ctx.client.permission.reply({ sessionID: p.sessionID, requestID: p.id, decision: choices[picks[0] - 1].id }),
      ),
  }
}

// narrow reports whether to allow it always is no more than what is shown. What
// OpenCode saves for a file is every file, and for many tools all they can do.
export const narrow = (p) =>
  p.save?.length > 0 && !["edit", "read"].includes(p.action) && p.save.every((pattern) => /[^*?\s]/.test(pattern))

// whole returns all there is to know of what is to be allowed, or nothing.
function whole(ctx, p) {
  const call = callOf(ctx, p)
  const lines = p.resources?.map((resource) => `- ${resource}`).join("\n")
  switch (p.action) {
    case "shell": {
      // Its resources are only the commands that were found in the command.
      if (call?.name !== "shell" || typeof call.input.command !== "string") return
      const { command, ...rest } = call.input
      return { header: "Shell command", text: [`$ ${command}`, listed(rest)].filter(Boolean).join("\n") }
    }
    case "edit": {
      const files = p.metadata?.files
      if (!files?.length || !files.every((f) => f.file && f.patch && !f.more)) return
      // One that moves names only one of its places.
      if (!p.resources?.every((resource) => files.some((f) => f.file === resource))) return
      return {
        header: files.length === 1 ? `Edit ${files[0].file}` : `Edit ${files.length} files`,
        text: files.map((f) => [`${DOES[f.status] ?? "Edit"} ${f.file}`, hunks(f.patch)].filter(Boolean).join("\n")).join("\n\n"),
      }
    }
    case "external_directory": {
      if (!lines) return
      const by = call && (call.name === "shell" ? `$ ${call.input.command}` : call.name)
      return { header: "Access external directory", text: [lines, by && `For ${by}`].filter(Boolean).join("\n\n") }
    }
  }
  // A call made by a program has the ID of the call that runs the program, which
  // is not what is asked for. Those to MCP servers say what they are given.
  const own = call?.name === p.action
  if (!own && !p.metadata?.input) return
  const text = [lines === "- *" ? "" : lines, listed({ ...p.metadata, ...(own ? call.input : {}) })]
  return { header: `Call tool ${p.action}`, text: text.filter(Boolean).join("\n") || p.action }
}

const DOES = { added: "Create", deleted: "Delete" }

// hunks leaves out the lines of a patch that only name the file.
export const hunks = (patch) => patch.slice(patch.search(/^@@ /m) >>> 0).trimEnd()

// callOf returns the tool call that asks, once its input is complete.
function callOf(ctx, p) {
  const { messageID, id } = p.source ?? {}
  if (!messageID) return
  const { message } = ctx.data.session
  const found = message?.get(p.sessionID, messageID)
  // Only the session on the screen has them for certain.
  if (!found) void Promise.resolve(message?.sync(p.sessionID)).catch(() => {})
  const part = found?.content?.find?.((part) => part.type === "tool" && part.id === id)
  const input = part?.state?.input
  if (!input || typeof input !== "object" || part.state.status === "streaming") return
  return { name: part.name, input }
}

// listed has a value's further lines indented, so that none passes for another.
export const listed = (input) =>
  Object.entries(input)
    .map(([name, value]) => `${name}: ${typeof value === "string" ? value : JSON.stringify(value, null, 2)}`)
    .map((entry) => entry.replaceAll("\n", "\n  "))
    .join("\n")

// ASKED are the properties of a field that floe can ask for. Any other could say
// something about the answer that it would not show.
const ASKED = new Set(["key", "title", "description", "type", "options", "custom", "required"])

export function question(ctx, f) {
  const fields = f.fields ?? []
  const whole =
    f.metadata?.kind === "question" &&
    fields.length > 0 &&
    fields.every(
      (field) => ["string", "multiselect"].includes(field.type) && Object.keys(field).every((name) => ASKED.has(name)),
    )
  return {
    kind: "input",
    text: fields[0]?.description || fields[0]?.title || f.title,
    call: f.metadata?.tool?.id,
    items: whole
      ? fields.map((field) => ({
          header: field.title,
          text: field.description || field.title,
          multi: field.type === "multiselect",
          free_text: Boolean(field.custom) || !field.options,
          options: field.options?.map(({ label, description }) => ({ label, description })),
        }))
      : undefined,
    reply: (answers) => {
      const answer = {}
      fields.forEach(({ key, type, options }, i) => {
        const { picks, text } = answers[i]
        const given = text ? [text] : picks.map((pick) => options[pick - 1].value)
        answer[key] = type === "multiselect" ? given : given[0]
      })
      return result(ctx.client.session.form.reply({ sessionID: f.sessionID, formID: f.id, answer }))
    },
  }
}
