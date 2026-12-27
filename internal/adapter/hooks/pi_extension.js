
const link = openLink("pi");

// kindOf goes by the text, as Pi says nothing else of an error: the codes that a
// provider's body has, the status it begins with and Pi's own sentences. Pi's word
// for one that can be tried again is no help, as it takes most limits for that.
function kindOf({ errorMessage }) {
	const text = typeof errorMessage === "string" ? errorMessage : "";
	const status = Number(/^(?:OpenAI API error \()?([45]\d\d)\b/.exec(text)?.[1]);
	// Without the time, the same is said of any 429.
	const wait = /You have hit your ChatGPT usage limit.*Try again in ~(\d+) min\./.exec(text)?.[1];
	if (wait) return { failure: "limited", resets: timeIn(wait * 60_000) };
	if (/\b(GoUsageLimitError|FreeUsageLimitError|usage_limit_reached|subscription_sharing_usage_limit_exceeded)\b/.test(text))
		return { failure: "limited" };
	if (
		status === 401 ||
		status === 402 ||
		/\binsufficient_quota\b|Run \/login to sign in again\.|^No API key for provider:|^Provider is not configured:/.test(text)
	)
		return { failure: "needs_person" };
	if (status === 408 || status >= 500 || /"type"\s*:\s*"overloaded_error"/.test(text)) return { failure: "passing" };
	if (!status && /\b(ECONNRESET|ECONNREFUSED|ETIMEDOUT|ENOTFOUND|EAI_AGAIN)\b/.test(text)) return { failure: "passing" };
	return {};
}

export default function floe(pi) {
	// Versions before 0.80.5 have no agent_settled, so they cannot say when a run
	// is over: agent_end also comes before a retry. This came with it.
	if (!inFloe || typeof pi.registerEntryRenderer !== "function") return;
	// The package pi-subagents runs its background agents in a Pi of their own,
	// which loads this in the window of the Pi that started them.
	if (process.env.PI_SUBAGENT_CHILD === "1") return;

	const owner = {};
	const lead = follow(link);
	// The calls that run, and what those that start subagents were asked.
	const calls = new Set();
	const asked = new Map();
	const inProcess = agents(lead, asked);
	let ours = false;
	let end;
	let answered;
	// For a Pi that cannot say what its session holds.
	let noted = false;
	// Whether it is an extension that asks for the run that starts next.
	let byExtension = false;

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
	// What is typed while Pi works starts no run of its own.
	on("input", (event) => {
		const byUser = event.source !== "extension";
		if (!event.streamingBehavior) byExtension = !byUser;
		else if (byUser) lead.prompted(event.text);
	});
	// One that another extension starts with a message of its own has no prompt.
	on("before_agent_start", (event) => {
		if (!byExtension) lead.prompted(event.prompt);
		byExtension = false;
	});
	pi.on("before_agent_start", (_event, ctx) => {
		// Without a screen it is mostly another agent that runs it, whose window
		// it would rename.
		if (!ours || ctx.mode !== "tui" || hasNote(ctx, noted)) return;
		noted = true;
		return { message: { customType: noteType, content: startNote, display: false } };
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
		calls.clear();
		lead.rest(event.aborted ? { how: "interrupted" } : (end ?? endOf()));
	});
	on("tool_execution_start", (event) => {
		calls.add(event.toolCallId);
		if (["subagent", "Agent"].includes(event.toolName)) asked.set(event.toolCallId, event.args);
		lead.toolBegan(event.toolCallId, event.toolName);
	});
	on("tool_execution_end", (event) => {
		calls.delete(event.toolCallId);
		asked.delete(event.toolCallId);
		lead.toolEnded(event.toolCallId, event.toolName);
	});
	const unsubscribe = Object.entries({ ...subagents(lead, asked), ...inProcess.hears }).map(([channel, handler]) =>
		pi.events?.on(
			channel,
			safely((run) => {
				if (ours) handler(run);
			}),
		),
	);
	on("ui_prompt_start", (event) => {
		// Someone who opens an extension's screen while Pi rests is not asked
		// anything by it, and a screen of the extension's own making can be a
		// viewer or a loader, which Pi cannot tell from one that asks.
		if (!lead.busy || event.kind === "custom") return;
		// Pi takes a confirmation for a request for permission too. It is about
		// the call that runs, if that is the only one.
		const permission = event.kind === "confirm";
		const call = permission && calls.size === 1 ? [...calls][0] : undefined;
		answered = lead.ask(permission ? "permission" : "input", event.title, call);
	});
	on("ui_prompt_end", () => {
		answered?.();
		answered = undefined;
	});
	on("session_shutdown", () => {
		// The next session gets an extension of its own.
		inProcess.stop();
		lead.rest({ how: "interrupted" });
		for (const off of unsubscribe) if (typeof off === "function") off();
		link.leave(owner);
		release(owner);
		ours = false;
	});
}

const noteType = "floe";

// hasNote reports whether the session still holds the note for the model, as one
// that is resumed, reloaded or forked does and one that was compacted may not.
function hasNote(ctx, otherwise) {
	const entries = ctx.sessionManager?.buildContextEntries?.();
	if (!Array.isArray(entries)) return otherwise;
	return entries.some((entry) => entry?.type === "custom_message" && entry.customType === noteType);
}

// only is the call that asked for a run, if it is the one that could have.
function only(asked, fits) {
	const calls = [...asked].filter(([, args]) => fits(args ?? {}));
	return calls.length === 1 ? calls[0] : [];
}

// subagents returns what to hear on Pi's event bus to follow the agents that the
// package pi-subagents runs. A workflow is a run that only holds others, and says
// which of its tasks each is.
function subagents(lead, asked) {
	const running = new Set();
	const workflows = new Map();
	const tasks = new Map();
	const began = (run, call, task, background) => {
		running.add(run.id);
		const about = brief(typeof task === "string" ? task.trim().split("\n")[0] : run.description);
		lead.child(run.id, { call: call && idOf(call), kind: run.agent, about, background });
	};
	const ended = (id, how) => {
		if (running.delete(id)) lead.childEnded(id, how);
	};
	const ends = { completed: "completed", failed: "failed", aborted: "interrupted" };
	const pauses = ["paused", "stopped"];

	return {
		"task:subagent:lifecycle": (run) => {
			if (typeof run?.id !== "string") return;
			if (run.status === "started") {
				const [call, args] = only(asked, (a) => a.agent === run.agent && typeof a.task === "string");
				began(run, call, args?.task, false);
			} else if (Object.hasOwn(ends, run.status)) {
				ended(run.id, ends[run.status]);
			}
		},
		"subagent:async-started": (run) => {
			if (typeof run?.id !== "string") return;
			if (run.mode === "workflow") {
				const [, args] = only(asked, (a) => Array.isArray(a.tasks));
				workflows.set(run.id, args?.tasks ?? []);
				return;
			}
			began(run, undefined, tasks.get(run.id) ?? asked.get(run.toolCallId)?.task, true);
			tasks.delete(run.id);
		},
		"subagent:child-status": (step) => {
			const task = workflows.get(step?.runId)?.[step.stepIndex];
			if (step.status === "started" && task?.agent === step.agent && !running.has(step.childRunId)) {
				tasks.set(step.childRunId, task.task);
			}
		},
		"subagent:async-complete": (run) => {
			const id = run?.id ?? run?.runId;
			if (workflows.delete(id)) return;
			ended(id, run.success ? "completed" : pauses.includes(run.state) ? "interrupted" : "failed");
		},
	};
}

// agents returns what to hear on Pi's event bus to follow the agents that the
// package @tintinweb/pi-subagents runs, as sessions in Pi's own process, and what
// stops them all, as the end of Pi's session does.
function agents(lead, asked) {
	// Each that runs, with the call that waits for it if one does.
	const running = new Map();
	// Those that the package said go on without a call that waits for them.
	const detached = new Set();
	const details = (run, call) => ({
		parent: run.parentAgentId && idOf(run.parentAgentId),
		call: call && idOf(call),
		kind: run.type,
		about: brief(run.description),
		// One that an agent starts ends with it at the latest.
		background: !call && !run.parentAgentId,
	});
	const ended = (run, how, why) => {
		detached.delete(run?.id);
		if (running.delete(run?.id)) lead.childEnded(run.id, how, why);
	};

	return {
		hears: {
			"subagents:started": (run) => {
				if (typeof run?.id !== "string") return;
				// Nothing says which call started it, nor whether that waits: the
				// package's settings decide that too.
				const own = !detached.has(run.id) && !run.parentAgentId && !run.workflowId;
				const [call] = own ? only(asked, (a) => a.resume === run.id || (!a.resume && a.description === run.description)) : [];
				running.set(run.id, call);
				lead.child(run.id, details(run, call));
			},
			// It comes after the start, or before it for one that has to wait its turn,
			// and for one that an agent or a workflow starts without a word of this.
			"subagents:created": (run) => {
				if (typeof run?.id !== "string" || !run.isBackground) return;
				detached.add(run.id);
				if (!running.get(run.id)) return;
				running.set(run.id, undefined);
				lead.childDescribed(run.id, details(run));
			},
			"subagents:completed": (run) => ended(run, "completed"),
			"subagents:failed": (run) => ended(run, run?.status === "error" ? "failed" : "interrupted", run?.error),
		},
		stop() {
			for (const id of [...running.keys()]) ended({ id }, "interrupted");
		},
	};
}
