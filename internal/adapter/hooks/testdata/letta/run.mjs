// Plays the events of a script, a line each, to floe's mod as Letta Code does.
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const [mod, script, panels] = process.argv.slice(2);
const { default: activate } = await import(pathToFileURL(mod).href);
const handlers = new Map();
const dispose = activate({
	capabilities: { events: { lifecycle: true, tools: true, turns: true }, ui: { panels: panels === "true" } },
	events: {
		on(name, handler) {
			handlers.set(name, handler);
			return () => handlers.delete(name);
		},
	},
});
if (handlers.size === 0) console.log("idle");
// A line's third part is Letta's list of subagents from then on, and "wait" lets
// time pass with no event.
let subagents;
const ctx = () => (subagents ? { subagents: { list: () => subagents } } : {});
for (const line of readFileSync(script, "utf8").trim().split("\n")) {
	const [name, event, list] = JSON.parse(line);
	subagents = list ?? subagents;
	if (name === "wait") {
		await new Promise((done) => setTimeout(done, 1500));
		continue;
	}
	const got = handlers.get(name)?.(event, ctx());
	if (got !== undefined) throw new Error(`${name} got an answer`);
}
dispose?.();
if (handlers.size > 0) throw new Error("it still listens");
