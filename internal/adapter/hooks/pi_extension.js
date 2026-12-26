
const link = openLink("pi");

export default function floe(pi) {
	// Versions before 0.80.5 have no agent_settled, so they cannot say when a run
	// is over: agent_end also comes before a retry. This came with it.
	if (!inFloe || typeof pi.registerEntryRenderer !== "function") return;
	// The package pi-subagents runs its background agents in a Pi of their own,
	// which loads this in the window of the Pi that started them.
	if (process.env.PI_SUBAGENT_CHILD === "1") return;

	const owner = {};
	const lead = follow(link);
	// What the subagent tool was asked, for as long as its call runs.
	const asked = new Map();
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
	on("tool_execution_start", (event) => {
		if (event.toolName === "subagent") asked.set(event.toolCallId, event.args);
		lead.toolBegan(event.toolCallId, event.toolName);
	});
	on("tool_execution_end", (event) => {
		asked.delete(event.toolCallId);
		lead.toolEnded(event.toolCallId, event.toolName);
	});
	const unsubscribe = Object.entries(subagents(lead, asked)).map(([channel, handler]) =>
		pi.events?.on(
			channel,
			safely((run) => {
				if (ours) handler(run);
			}),
		),
	);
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
		for (const off of unsubscribe) if (typeof off === "function") off();
		link.leave(owner);
		release(owner);
		ours = false;
	});
}

// subagents returns what to hear on Pi's event bus to follow the agents that the
// package pi-subagents runs. A workflow is a run that only holds others, and says
// which of its tasks each is.
function subagents(lead, asked) {
	const running = new Set();
	const workflows = new Map();
	const tasks = new Map();
	// only is the call that asked for a run, if it is the one that could have.
	const only = (fits) => {
		const calls = [...asked].filter(([, args]) => fits(args ?? {}));
		return calls.length === 1 ? calls[0] : [];
	};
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
				const [call, args] = only((a) => a.agent === run.agent && typeof a.task === "string");
				began(run, call, args?.task, false);
			} else if (Object.hasOwn(ends, run.status)) {
				ended(run.id, ends[run.status]);
			}
		},
		"subagent:async-started": (run) => {
			if (typeof run?.id !== "string") return;
			if (run.mode === "workflow") {
				const [, args] = only((a) => Array.isArray(a.tasks));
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
