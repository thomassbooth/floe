// Plays what an agent says to its extensions, a line each, to one of floe's.
// "in" is the session it is said in, each with an extension of its own as Pi and
// OMP have it, "on" the event and "bus" a channel of the session's event bus.
import { readFileSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const [extension, script] = process.argv.slice(2);
const { default: factory } = await import(pathToFileURL(extension).href);
const sessions = new Map();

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
	const key = said.in ?? "main";
	if (!sessions.has(key)) sessions.set(key, open());
	const ctx = { cwd: "/tmp", sessionManager: { getSessionId: () => said.id ?? "s1" }, agent: said.agent };
	for (const handler of sessions.get(key).get(said.on ?? `bus ${said.bus}`) ?? []) {
		const got = handler(said.event ?? {}, ctx);
		if (got !== undefined) throw new Error(`${said.on} got an answer: ${got}`);
	}
	await sleep(2);
}
// Nothing ends the process here: it has to come to its end by itself.
