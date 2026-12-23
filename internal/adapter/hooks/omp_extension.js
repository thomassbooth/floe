
const link = openLink("omp");

// questionOf finds what an ask call asks first, in its form or, as older
// versions have it, its list.
function questionOf(args) {
	const listed = args?.questions?.[0]?.question;
	const form = typeof args === "string" ? args : args?.html;
	if (listed || typeof form !== "string") return listed;
	const found = /<legend[^>]*>(.*?)<\/legend>/is.exec(form) ?? /<p[^>]*>(.*?)<\/p>/is.exec(form);
	return found?.[1].replace(/<[^>]*>/g, "").trim();
}

// OMP runs this once for each session, its subagents' included, which can be in
// a thread of their own.
export default function floe(omp) {
	if (!inFloe) return;

	const owner = {};
	const lead = follow(link);
	let serves;
	let child;
	// The turn is only there for a review, which OMP asks for at rest.
	let onlyAsks = false;
	const answered = new Map();

	const on = (who, name, handler) =>
		omp.on(
			name,
			safely((event, ctx) => {
				if (serves === who || (who === "any" && serves)) handler(event, ctx);
			}),
		);
	// Of a subagent floe hears whose it is and what for from its parent. Events
	// without a conversation are about the one this process shows.
	const sayOfChild = (event) => link.say({ child, ...event });

	omp.on(
		"session_start",
		safely((_event, ctx) => {
			// Pi has no such thing, and has an extension of its own from floe.
			const kind = ctx.agent?.kind;
			if (serves || !kind) return;
			if (kind === "sub") child = idOf(ctx.agent.id);
			else if (!claim(owner)) return;
			serves = kind;
			link.join(owner);
			if (kind === "main") lead.in(ctx.sessionManager.getSessionId(), ctx.cwd);
		}),
	);
	const moved = (_event, ctx) => lead.in(ctx.sessionManager.getSessionId(), ctx.cwd);
	on("main", "session_switch", moved);
	on("main", "session_branch", moved);

	on("main", "agent_start", () => {
		onlyAsks = false;
		lead.work();
	});
	on("main", "agent_end", (event) => {
		// While it only waits for work in the background, it rests.
		if (!event.willContinue || event.awaitingAsyncWork) lead.rest(endOf(event.messages));
	});

	on("any", "tool_execution_start", (event) => {
		if (child !== undefined) {
			sayOfChild({ event: "tool_started", call: idOf(event.toolCallId), tool: event.toolName });
			return;
		}
		lead.toolBegan(event.toolCallId, event.toolName);
		// The end of the call settles it.
		if (event.toolName === "ask") lead.ask("input", questionOf(event.args), event.toolCallId);
	});
	on("any", "tool_execution_end", (event) => {
		if (child !== undefined) sayOfChild({ event: "tool_ended", call: idOf(event.toolCallId), tool: event.toolName });
		else lead.toolEnded(event.toolCallId, event.toolName);
	});

	const settle = (id) => {
		answered.get(id)?.();
		answered.delete(id);
	};
	// A subagent has nobody to ask: OMP refuses at once what needs permission.
	on("main", "tool_approval_requested", (event) => {
		const text = `OMP needs your permission to use ${event.toolName}`;
		answered.set(event.approvalId, lead.ask("permission", text, event.toolCallId));
	});
	on("main", "tool_approval_resolved", (event) => settle(event.approvalId));
	on("main", "plan_review_requested", (event) => {
		if (!lead.busy) {
			onlyAsks = true;
			lead.work();
		}
		answered.set(event.reviewId, lead.ask("input", `Review the plan: ${event.title}`));
	});
	on("main", "plan_review_resolved", (event) => {
		settle(event.reviewId);
		if (onlyAsks) lead.rest({ how: "completed" });
		onlyAsks = false;
	});

	// Each session hears of the subagents that it starts itself.
	const ends = { completed: "completed", failed: "failed", aborted: "interrupted" };
	const unsubscribe = omp.events?.on(
		"task:subagent:lifecycle",
		safely((run) => {
			if (!serves || typeof run?.id !== "string") return;
			const about = { child: idOf(run.id), parent: child };
			if (run.status === "started") {
				link.say({
					event: "child_started",
					...about,
					call: run.parentToolCallId && idOf(run.parentToolCallId),
					kind: run.agent,
					about: brief(run.description),
					background: Boolean(run.detached),
				});
			} else if (Object.hasOwn(ends, run.status)) {
				link.say({ event: "child_ended", ...about, how: ends[run.status] });
			}
		}),
	);

	on("any", "session_shutdown", () => {
		if (serves === "main") lead.rest({ how: "interrupted" });
		if (typeof unsubscribe === "function") unsubscribe();
		link.leave(owner);
		release(owner);
		serves = undefined;
	});
}
