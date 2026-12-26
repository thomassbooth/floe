
const link = openLink("pi");

export default function floe(pi) {
	// Versions before 0.80.5 have no agent_settled, so they cannot say when a run
	// is over: agent_end also comes before a retry. This came with it.
	if (!inFloe || typeof pi.registerEntryRenderer !== "function") return;

	const owner = {};
	const lead = follow(link);
	let ours = false;
	let end;
	let answered;
	// Pi has the note in the session, so it is given again only once it is lost.
	let noted = false;

	const on = (name, handler) =>
		pi.on(
			name,
			safely((event, ctx) => {
				if (ours) handler(event, ctx);
			}),
		);

	pi.on(
		"session_start",
		safely((_event, ctx) => {
			// OMP can load Pi's extensions, and has one of its own from floe.
			if (ctx.agent?.kind || !claim(owner)) return;
			ours = true;
			link.join(owner);
			lead.in(ctx.sessionManager.getSessionId(), ctx.cwd);
		}),
	);
	// One that another extension starts has no prompt.
	on("before_agent_start", (event) => lead.prompted(event.prompt));
	pi.on("before_agent_start", (_event, ctx) => {
		// Without a screen it is mostly another agent that runs it, whose window
		// it would rename.
		if (!ours || noted || ctx.mode !== "tui") return;
		noted = true;
		return { message: { customType: "floe", content: startNote, display: false } };
	});
	on("session_compact", () => {
		noted = false;
	});
	on("agent_start", () => {
		end = undefined;
		lead.work();
	});
	on("agent_end", (event) => {
		end = endOf(event.messages);
	});
	on("agent_settled", (event) => {
		lead.rest(event.aborted ? { how: "interrupted" } : (end ?? endOf()));
	});
	on("tool_execution_start", (event) => lead.toolBegan(event.toolCallId, event.toolName));
	on("tool_execution_end", (event) => lead.toolEnded(event.toolCallId, event.toolName));
	on("ui_prompt_start", (event) => {
		// Someone who opens an extension's screen while Pi rests is not asked
		// anything by it.
		if (lead.busy) answered = lead.ask("input", event.title);
	});
	on("ui_prompt_end", () => {
		answered?.();
		answered = undefined;
	});
	on("session_shutdown", () => {
		// The next session gets an extension of its own.
		lead.rest({ how: "interrupted" });
		link.leave(owner);
		release(owner);
		ours = false;
	});
}
