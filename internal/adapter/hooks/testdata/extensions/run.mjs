// Plays what an agent says to its extensions, a line each, to one of floe's.
// "in" is the session it is said in, each with an extension of its own as Pi and
// OMP have it, "on" the event and "bus" a channel of the session's event bus.
//
// From a line with "answers" on, OMP can be answered as since 19.5.0. A line with
// "results" waits until the extension has said as often to floe, in the file SAID,
// what came of an answer. One with "file" writes "text" to that, in the directory
// ARTIFACTS, which the session has for its own. One with "until" is said again and
// again until SAID has that so many "times". The answers are kept in REPLIES, and the messages
// that go with a prompt in NOTES. The session by an "id" keeps those too, as Pi
// does for whichever extension is given it next, until a line has the "entries"
// that are left of it.
import { appendFileSync, existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const [extension, script] = process.argv.slice(2);
const { default: factory } = await import(pathToFileURL(extension).href);
const sessions = new Map();
const { ARTIFACTS, NOTES, REPLIES, SAID } = process.env;
let answers = false;
const pending = new Map();
const entries = new Map();

// answer takes one as OMP does: the first for a request that is open, if it offers that.
function answer(id, given, ok) {
	const took = pending.has(id) && ok(pending.get(id));
	appendFileSync(REPLIES, `${JSON.stringify([id, ...given, took])}\n`);
	if (took) pending.delete(id);
	return took;
}
const api = {
	resolveToolApproval: (id, choice) => answer(id, [choice], (e) => e.answerable && ["once", "deny"].includes(choice)),
	resolvePlanReview: (id, choice, input) =>
		answer(id, [choice, input], (e) =>
			choice === "refine" ? Boolean(input?.feedback?.trim()) : e.options.some((o) => o.id === choice && !o.disabled),
		),
	getPendingPlanReview: () => [...pending.values()].find((e) => e.type === "plan_review_requested"),
};

function open() {
	const handlers = new Map();
	const listen = (name, handler) => {
		handlers.set(name, [...(handlers.get(name) ?? []), handler]);
		return () => handlers.set(name, handlers.get(name).filter((h) => h !== handler));
	};
	factory({
		on: (name, handler) => void listen(name, handler),
		events: { on: (channel, handler) => listen(`bus ${channel}`, handler) },
		registerEntryRenderer() {},
	});
	return handlers;
}

for (const line of readFileSync(script, "utf8").trim().split("\n")) {
	const said = JSON.parse(line);
	answers ||= Boolean(said.answers);
	if (said.results) {
		while (!existsSync(SAID) || readFileSync(SAID, "utf8").split('"answer_result"').length <= said.results) await sleep(5);
		continue;
	}
	if (said.file) {
		writeFileSync(join(ARTIFACTS, said.file), said.text);
		continue;
	}
	const { type, approvalId, reviewId } = said.event ?? {};
	if (type?.endsWith("_requested")) pending.set(approvalId ?? reviewId, said.event);
	if (type?.endsWith("_resolved")) pending.delete(approvalId ?? reviewId);
	const id = said.id ?? "s1";
	if (said.entries) entries.set(id, said.entries);
	const key = said.in ?? "main";
	if (!sessions.has(key)) sessions.set(key, open());
	const sessionManager = {
		getSessionId: () => id,
		getArtifactsDir: () => ARTIFACTS ?? null,
		...(said.old ? {} : { buildContextEntries: () => [...(entries.get(id) ?? [])] }),
	};
	const ctx = { cwd: "/tmp", mode: said.mode ?? "tui", sessionManager, agent: said.agent, ...(answers && api) };
	do {
		for (const handler of sessions.get(key).get(said.on ?? `bus ${said.bus}`) ?? []) {
			const got = handler(said.event ?? {}, ctx);
			if (got?.message && said.on === "before_agent_start") {
				if (NOTES) appendFileSync(NOTES, `${JSON.stringify(got.message)}\n`);
				entries.set(id, [...(entries.get(id) ?? []), { type: "custom_message", ...got.message }]);
				continue;
			}
			if (got !== undefined) throw new Error(`${said.on} got an answer: ${got}`);
		}
		await sleep(2);
	} while (said.until && readFileSync(SAID, "utf8").split(said.until).length <= said.times);
}
// Nothing ends the process here: it has to come to its end by itself.
