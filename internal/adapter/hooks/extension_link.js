import { spawn } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { isAbsolute, join } from "node:path";

// Everything here runs inside the agent. So nothing may throw, wait, print, keep
// the agent from ending or outlive it.

// MOST_ASKED is more than floe takes for an answer, and less than a line can hold.
const MOST_ASKED = 1 << 16;

const inFloe = Boolean(process.env.FLOE_PANE);

// openLink returns what passes events on to floe, by one floe that runs for as
// long as any session here uses it. With an asker, that is told what floe answers,
// and to say again all that is still asked to a floe that knows nothing of it.
function openLink(kind, asker) {
	const maxStarts = 5;
	const maxUnread = 1 << 20;
	const users = new Set();
	let floe;
	let starts = 0;

	const start = () => {
		if (starts >= maxStarts) return undefined;
		starts++;
		const child = spawn(
			process.env.FLOE_BIN || "floe",
			["agent", "observe", "--kind", kind, "--pid", String(process.pid), "--quiet"],
			// The agent's directory can be gone, which would fail the start.
			{ cwd: "/", stdio: ["pipe", asker ? "pipe" : "ignore", "ignore"] },
		);
		const gone = () => {
			if (floe === child) floe = undefined;
		};
		child.on("error", () => {
			starts = maxStarts;
			gone();
		});
		child.on("exit", gone);
		child.stdin.on("error", gone);
		child.unref();
		child.stdin.unref?.();
		if (asker) listen(child.stdout, asker);
		return child;
	};

	return {
		say(event) {
			try {
				if (users.size === 0) return;
				if (!floe) {
					floe = start();
					if (floe && starts > 1) asker?.again?.();
				}
				// A floe that is stuck must not fill the agent's memory.
				if (!floe || floe.stdin.writableLength > maxUnread) return;
				floe.stdin.write(`${JSON.stringify({ ...event, at: new Date().toISOString() })}\n`);
			} catch {}
		},
		join(user) {
			users.add(user);
		},
		leave(user) {
			users.delete(user);
			if (users.size > 0) return;
			try {
				floe?.stdin.end();
			} catch {}
			floe = undefined;
		},
	};
}

function listen(stdout, asker) {
	let rest = "";
	stdout.unref?.();
	stdout.setEncoding("utf8");
	stdout.on("error", () => {});
	stdout.on("data", (text) => {
		const lines = (rest + text).split("\n");
		rest = lines.pop();
		for (const line of lines) {
			try {
				const said = JSON.parse(line);
				if (said.event === "answer") asker.answer?.(said);
			} catch {}
		}
	});
}

// claim makes the first session of the process the one its window shows, until
// that releases it. Others, as another extension can start, are not for floe.
const shown = Symbol.for("floe.session");

function claim(owner) {
	globalThis[shown] ??= owner;
	return globalThis[shown] === owner;
}

function release(owner) {
	if (globalThis[shown] === owner) globalThis[shown] = undefined;
}

// safely runs a handler such that the agent never hears of it: what one returns
// or throws can change what the agent does.
const safely = (handler) => (event, ctx) => {
	try {
		handler(event, ctx);
	} catch {}
};

// idOf keeps an ID within what floe takes, as some providers' are very long.
const idOf = (id) => {
	const text = String(id);
	return text.length <= 200 ? text : createHash("sha256").update(text).digest("hex");
};

const brief = (text) => (typeof text === "string" && text ? text.slice(0, 1000) : undefined);

const absolute = (dir) => (typeof dir === "string" && isAbsolute(dir) ? dir : undefined);

// timeIn is the moment some milliseconds from now, as floe takes it.
function timeIn(ms) {
	// No limit lasts longer, and floe refuses a line with a year of five digits.
	return ms >= 0 && ms < 400 * 24 * 3600_000 ? new Date(Date.now() + ms).toISOString() : undefined;
}

// endOf tells how a run ended by its last answer. The kindOf of a failure is the
// agent's own.
function endOf(messages) {
	const last = (messages ?? []).findLast((m) => m?.role === "assistant");
	switch (last?.stopReason) {
		case "error":
			return { how: "failed", why: brief(last.errorMessage), ...kindOf(last) };
		case "aborted":
			return { how: "interrupted" };
	}
	return { how: "completed", said: saidIn(last) };
}

// MOST_SAID keeps a line within what floe takes, however its text is escaped.
const MOST_SAID = 1 << 15;

function saidIn(message) {
	const parts = Array.isArray(message?.content) ? message.content : [];
	const text = parts.filter((p) => p?.type === "text").map((p) => p.text);
	return text.join("\n").slice(0, MOST_SAID) || undefined;
}

// follow keeps track of what floe was told of the session a window shows.
function follow(link) {
	// Turns have no IDs of their own. Another process can go on with a
	// conversation, so these are for this one.
	const turns = `${process.pid}-${Date.now()}`;
	let count = 0;
	let conversation;
	let turn;
	let asks = 0;
	const say = (event) => link.say({ conversation, ...event });

	const lead = {
		get busy() {
			return turn !== undefined;
		},
		in(id, dir) {
			if (conversation !== undefined && id !== conversation) lead.rest({ how: "interrupted" });
			conversation = id;
			say({ event: "started", dir: absolute(dir) });
		},
		prompted(text) {
			if (brief(text)) say({ event: "prompted", text: brief(text) });
		},
		work() {
			if (turn !== undefined) return;
			turn = `${turns}-${++count}`;
			say({ event: "turn_started", turn });
		},
		rest(end) {
			if (turn === undefined) return;
			say({ event: "turn_ended", turn, ...end });
			turn = undefined;
		},
		toolBegan(call, tool) {
			lead.work();
			say({ event: "tool_started", turn, call: idOf(call), tool });
		},
		toolEnded(call, tool) {
			say({ event: "tool_ended", turn, call: idOf(call), tool });
		},
		// ask returns what settles the request. With items, all that is asked, floe can
		// answer it. They can come later, for the same request.
		ask(kind, text, call, request = `${turns}-ask-${++asks}`, items = undefined) {
			const all = items && JSON.stringify(items).length <= MOST_ASKED ? { answerable: true, items } : {};
			say({ event: "asked", turn, request, kind, text: brief(text), call: call && idOf(call), ...all });
			return (how) => say({ event: "settled", request, how });
		},
		// child, childDescribed and childEnded tell of an agent that this one started.
		child(id, details) {
			say({ event: "child_started", child: idOf(id), ...details });
		},
		childDescribed(id, details) {
			say({ event: "child_described", child: idOf(id), ...details });
		},
		childEnded(id, how, why) {
			say({ event: "child_ended", child: idOf(id), how, why: how === "failed" ? brief(why) : undefined });
		},
	};
	return lead;
}
