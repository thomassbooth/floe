// Installed by floe: tells it what Letta Code does. Outside floe it does nothing.
// "floe agent uninstall letta" takes it out again.
import { spawn } from "node:child_process";

// promptOf leaves out what Letta adds to a prompt, in parts of their own.
function promptOf(input) {
	const content = Array.isArray(input) ? input.findLast((m) => m?.role === "user")?.content : undefined;
	const parts = Array.isArray(content) ? content.map((part) => part?.text) : [content];
	const own = parts.filter((text) => typeof text === "string" && !/^\s*<[a-z]+[-_][a-z_-]+>/.test(text));
	return own.join("\n").trim().slice(0, 1000);
}

// This runs inside Letta, so nothing here may throw, wait, print, keep Letta from
// ending or change what it does.
export default function activate(letta) {
	const { FLOE_PANE, FLOE_BIN, LETTA_CODE_AGENT_ROLE } = process.env;
	// Only the terminal's Letta has panels, not one without a screen or a server. A
	// subagent is a Letta of its own.
	if (!FLOE_PANE || LETTA_CODE_AGENT_ROLE === "subagent" || !letta.capabilities?.ui?.panels) return;

	const maxUnread = 1 << 20;
	let floe;
	const gone = () => {
		floe = undefined;
	};
	try {
		floe = spawn(
			FLOE_BIN || "floe",
			["agent", "observe", "--quiet", "--kind", "letta", "--pid", String(process.pid)],
			{ cwd: "/", stdio: ["pipe", "ignore", "ignore"] },
		);
		floe.on("error", gone);
		floe.on("exit", gone);
		floe.stdin.on("error", gone);
		floe.unref();
		floe.stdin.unref();
	} catch {
		return;
	}

	const say = (from, event) => {
		try {
			// A floe that is stuck must not fill Letta's memory.
			if (!floe || floe.stdin.writableLength > maxUnread) return;
			// Each agent has a conversation that is called "default".
			const conversation = [from.agentId, from.conversationId].filter(Boolean).join("/") || undefined;
			floe.stdin.write(`${JSON.stringify({ conversation, ...event, at: new Date().toISOString() })}\n`);
		} catch {}
	};

	const stops = [];
	const on = (able, name, tell) => {
		if (!able) return;
		stops.push(
			letta.events.on(name, (event) => {
				for (const told of [tell(event)].flat()) say(event, told);
			}),
		);
	};
	const events = letta.capabilities.events ?? {};
	const call = (event) => ({ call: event.toolCallId ?? undefined, tool: event.toolName });
	on(events.lifecycle, "conversation_open", () => ({ event: "started" }));
	// Nothing tells of a turn that is interrupted or fails.
	on(events.turns, "turn_start", (event) => {
		const started = { event: "turn_started", end_unsaid: true };
		const text = promptOf(event.input);
		return text ? [started, { event: "prompted", text }] : started;
	});
	on(events.tools, "tool_start", (event) => ({ event: "tool_started", ...call(event) }));
	on(events.tools, "tool_end", (event) => ({ event: "tool_ended", ...call(event) }));
	on(events.turns, "turn_end", (event) => ({
		event: "turn_ended",
		how: event.stopReason === "end_turn" ? "completed" : undefined,
		// floe refuses a line that is too long, and would miss the end of the turn.
		said: event.assistantMessage?.slice(0, 1 << 15),
	}));

	return () => {
		for (const stop of stops) stop?.();
		floe?.stdin.end();
		gone();
	};
}
