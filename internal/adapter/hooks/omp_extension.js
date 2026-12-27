
// asker is the session here that floe can answer.
const asker = {};
const link = openLink("omp", asker);

// questionOf finds what an ask call asks first, in its form or, as older
// versions have it, its list.
function questionOf(args) {
	const listed = args?.questions?.[0]?.question;
	const form = typeof args === "string" ? args : args?.html;
	if (listed || typeof form !== "string") return listed;
	const found = /<legend[^>]*>(.*?)<\/legend>/is.exec(form) ?? /<p[^>]*>(.*?)<\/p>/is.exec(form);
	return found?.[1].replace(/<[^>]*>/g, "").trim();
}

// ERRORS are the flags of an errorId that has IS_FLAGS, from error/flags.ts of
// @oh-my-pi/pi-ai. Any other errorId is an HTTP status.
const IS_FLAGS = 0x1000;
const ERRORS = {
	// Too long, refused, malformed or stopped: the same again fails again.
	hopeless: 0x800000 | 0x80000000 | 0x8000 | 0x200000 | 0x10000 | 0x400000 | 0x2000 | 0x100000 | 0x10000000 | 0x20000000 | 0x800 | 0x8000000 | 0x4000000 | 0x2000000,
	usageLimit: 0x80000,
	account: 0x1000000 | 0x40000000 | 0x4000,
	passing: 0x20000 | 0x40000,
	// The server said not to try again, or it was tried often enough.
	spent: 0x400,
};

function kindOf({ errorId, errorStatus, errorMessage, errorFromAgentLoop, errorInternal }) {
	if (errorFromAgentLoop || errorInternal || typeof errorId !== "number" || !(errorId & IS_FLAGS)) return {};
	const is = (flags) => (errorId & flags) !== 0;
	if (is(ERRORS.hopeless)) return {};
	if (is(ERRORS.usageLimit)) {
		if (errorStatus === 402) return { failure: "needs_person" };
		// The flag is there for money that ran out too, which has no such end.
		const [, wait, at] = / retry-after(?:-ms=([\d.]+)|=(\S+))$/.exec(errorMessage ?? "") ?? [];
		const resets = timeIn(wait ? Number(wait) : Date.parse(at) - Date.now());
		return resets ? { failure: "limited", resets } : {};
	}
	if (is(ERRORS.account)) return { failure: "needs_person" };
	// A 429 without the flag above can still be a plan, in words that OMP does not know.
	if (errorStatus === 429 || /\b429\b|rate.?limit|too many requests/i.test(errorMessage ?? "")) return {};
	return is(ERRORS.passing) && !is(ERRORS.spent) ? { failure: "passing" } : {};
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
	// What was asked and not yet settled, by the ID that floe has for it.
	const open = new Map();
	const calls = new Map();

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
			if (kind !== "main") return;
			Object.assign(asker, { answer, again });
			lead.in(ctx.sessionManager.getSessionId(), ctx.cwd);
		}),
	);
	const moved = (_event, ctx) => lead.in(ctx.sessionManager.getSessionId(), ctx.cwd);
	on("main", "session_switch", moved);
	on("main", "session_branch", moved);

	on("main", "before_agent_start", (event) => lead.prompted(event.prompt));
	on("main", "agent_start", () => {
		onlyAsks = false;
		lead.work();
	});
	on("main", "agent_end", (event) => {
		// A run that waits for work in the background goes on by itself once that
		// is done, and ends as any other if the user will not wait.
		if (!event.willContinue) lead.rest(endOf(event.messages));
	});

	on("any", "tool_execution_start", (event) => {
		if (child !== undefined) {
			sayOfChild({ event: "tool_started", call: idOf(event.toolCallId), tool: event.toolName });
			return;
		}
		lead.toolBegan(event.toolCallId, event.toolName);
		// Of two at once by the same ID, either could be the one that asks.
		calls.set(event.toolCallId, calls.has(event.toolCallId) ? undefined : { tool: event.toolName, args: event.args });
		for (const ask of open.values()) if (ask.call === event.toolCallId && !ask.reply) ask.tell();
		// The end of the call settles it.
		if (event.toolName === "ask") lead.ask("input", questionOf(event.args), event.toolCallId);
	});
	on("any", "tool_execution_end", (event) => {
		if (child !== undefined) sayOfChild({ event: "tool_ended", call: idOf(event.toolCallId), tool: event.toolName });
		else lead.toolEnded(event.toolCallId, event.toolName);
		calls.delete(event.toolCallId);
	});

	// ask has all return what is asked in full and its reply, or nothing.
	const ask = (id, kind, text, call, all) => {
		const request = idOf(id);
		const it = {
			call,
			tell() {
				const { items, reply } = all() ?? {};
				it.reply = reply;
				it.settle = lead.ask(kind, text, call, request, items);
			},
		};
		open.set(request, it);
		it.tell();
	};
	const settle = (id) => {
		const request = idOf(id);
		open.get(request)?.settle();
		open.delete(request);
	};
	const again = () => {
		for (const it of open.values()) it.tell();
	};
	const answer = ({ answer, request, answers }) => {
		const it = open.get(request);
		let result = { how: "gone" };
		try {
			if (it?.reply) result = it.reply(answers);
		} catch (error) {
			result = { how: "refused", why: brief(String(error?.message || error)) };
		}
		link.say({ event: "answer_result", answer, how: result.how, why: result.why });
		if (result.again) it.tell();
	};
	// A subagent has nobody to ask: OMP refuses at once what needs permission.
	on("main", "tool_approval_requested", (event, ctx) => {
		const text = `OMP needs your permission to use ${event.toolName}`;
		ask(event.approvalId ?? event.toolCallId, "permission", text, event.toolCallId, () =>
			approval(ctx, event, calls.get(event.toolCallId)),
		);
	});
	on("main", "tool_approval_resolved", (event) => settle(event.approvalId ?? event.toolCallId));
	on("main", "plan_review_requested", (event, ctx) => {
		if (!lead.busy) {
			onlyAsks = true;
			lead.work();
		}
		ask(event.reviewId, "input", `Review the plan: ${event.title}`, undefined, () => review(ctx, event));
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
		if (serves === "main") {
			delete asker.answer;
			delete asker.again;
		}
		if (typeof unsubscribe === "function") unsubscribe();
		link.leave(owner);
		release(owner);
		serves = undefined;
	});
}
