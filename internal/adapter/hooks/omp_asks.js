
// What OMP asks, in full, and how to answer it. OMP's own dialog cuts a long
// command, and of an edit shows only the file. So this goes by the arguments of
// the tool call. What it cannot tell in full from those gets no items, and floe
// then leaves it to the window.

// What bash does by. It ignores anything else that a model makes up, such as
// "cwd", and to show that would promise what does not happen.
const BASH = ["command", "timeout", "pty", "notify", "name", "ready"];

const only = (given, names) => Object.keys(given).every((name) => names.includes(name));
const isText = (value) => typeof value === "string";
// The names of files stand on a line of their own.
const isName = (value) => isText(value) && value.trim() !== "" && !/[\r\n]/.test(value);

const indented = (text) => text.replace(/^(?=.)/gm, "  ");

// listed has a value's further lines indented, so that none passes for another.
const listed = (args) =>
	Object.entries(args)
		.map(([name, value]) => `${name}: ${isText(value) ? value : JSON.stringify(value, null, 2)}`)
		.map((entry) => entry.replaceAll("\n", "\n  "))
		.join("\n");

// approval returns what a tool is to be allowed, with the call that asks. "Approve
// for this session" is left out, as it covers whatever else the tool is used for.
function approval(ctx, event, call) {
	// A tool that another one runs may be allowed for what that one does.
	if (!event.answerable || event.parentToolCallId !== undefined || typeof ctx.resolveToolApproval !== "function") return;
	const about = whole(event, call);
	if (!about) return;
	const answers = ["once", "deny"];
	return {
		items: [
			{
				header: about.header,
				text: [event.reason && `Reason: ${event.reason}`, about.text].filter(Boolean).join("\n\n"),
				options: [{ label: "Approve" }, { label: "Deny" }],
			},
		],
		reply: ([{ picks }]) => ({
			how: ctx.resolveToolApproval(event.approvalId, answers[picks[0] - 1]) ? "accepted" : "gone",
		}),
	};
}

function whole({ toolName, prompt }, call) {
	// A model can know the edit tool by another name.
	const same = call?.tool === toolName || (call?.tool === "apply_patch" && toolName === "edit");
	const args = call?.args;
	if (!same || !args || typeof args !== "object" || Array.isArray(args)) return;
	switch (toolName) {
		case "bash":
			return command(args, prompt);
		case "edit":
			return edit(args, prompt);
		case "write": {
			const { path, content } = args;
			if (!only(args, ["path", "content"]) || !isName(path) || !isText(content)) return;
			// OMP cuts what is longer.
			if (!prompt?.full?.includes(`Path: ${path}\nContent:\n${content.slice(0, 2000)}`)) return;
			const blank = content === "" ? "No content" : `Only ${content.length} blank characters`;
			return { header: `Write ${path}`, text: content.trim() ? content : blank };
		}
	}
	const given = listed(args) || "Without arguments";
	const about = detailsOf(prompt);
	const told = given.toLowerCase().split("\n");
	if (about.every((row) => told.includes(row.toLowerCase()))) return { header: `Use ${toolName}`, text: given };
	return { header: `Use ${toolName}`, text: [...about, "Arguments:", indented(given)].join("\n") };
}

// detailsOf returns what OMP itself tells of a call, such as what it uses where
// an argument is left out.
const detailsOf = (prompt) =>
	(prompt?.full ?? "")
		.split(/^Arguments:$/m)[0]
		.split("\n")
		.filter((row) => row && !/^(?:Allow tool|Reason): /.test(row));

function command(args, prompt) {
	const { command, ...rest } = args;
	// What it shows is the command that runs, but for secrets that it masks.
	if (!isText(command) || !command.trim() || (prompt?.shellCommand ?? command) !== command) return;
	if (!only(args, BASH)) return;
	return {
		header: rest.name ? `Start the service ${rest.name}` : "Shell command",
		text: [`$ ${command}`, listed(rest)].filter(Boolean).join("\n"),
	};
}

function edit(args, prompt) {
	const text = changes(args);
	const files = [...(prompt?.full ?? "").matchAll(/^File: (.*)$/gm)].map((found) => found[1]);
	if (!text || files.length === 0 || !files.every((file) => text.includes(file))) return;
	const { size } = new Set(files);
	const header = size === 1 ? `Edit ${files[0]}` : `Edit ${size} files`;
	return { header, text: text.startsWith(`${header}\n`) ? text.slice(header.length + 1) : text };
}

// changes tells what an edit does, or nothing for the ways to put it that leave
// some of it out: by the numbers of lines, or in words for another model.
function changes(args) {
	const { path, edits, input } = args;
	if (isText(input)) {
		if (!only(args, ["input"])) return;
		if (input.startsWith("@@:open ")) return script(input);
		return /^\*\*\* Begin Patch\n\*\*\* (?:Add|Update|Delete) File: /.test(input) ? input : undefined;
	}
	if (!isName(path)) return;
	if (Array.isArray(edits)) {
		const parts = only(args, ["path", "edits"]) ? edits.map((entry) => patched(path, entry)) : [];
		return parts.every(Boolean) ? parts.join("\n\n") : undefined;
	}
	const { old_string: before, new_string: after, replace_all: all = false } = args;
	if (!only(args, ["path", "old_string", "new_string", "replace_all"]) || !isText(before) || !before || !isText(after)) return;
	return [`Edit ${path}`, "Find:", indented(before), ...(after ? [all ? EVERY : ONE, indented(after)] : [all ? NO_EVERY : NO_ONE])].join("\n");
}

function patched(path, entry) {
	if (!entry || !only(entry, ["op", "rename", "diff"])) return;
	const { op = "update", rename, diff } = entry;
	const does = { create: "Create", update: "Edit", delete: "Delete" }[op];
	if (!does || (rename && !isName(rename)) || (op !== "delete" && !isText(diff))) return;
	return [`${does} ${path}`, rename && `Move it to ${rename}`, diff].filter(Boolean).join("\n");
}

const ONE = "Replace with:";
const EVERY = "Replace every match with:";
const NO_ONE = "Take it out";
const NO_EVERY = "Take out every match";
const HEADERS = {
	"@@:find": ["Find:"],
	"@@:rep": [ONE, NO_ONE],
	"@@:repn": [EVERY, NO_EVERY],
	"@@:before": ["Insert before it:"],
	"@@:after": ["Insert after it:"],
};

// script puts OMP's own language for edits in words, with the text of the file
// indented so that none of it passes for those.
function script(input) {
	const out = [];
	let at;
	for (const row of input.replace(/\n$/, "").split("\n")) {
		if (row.startsWith("@@:open ")) {
			if (!isName(row.slice(8))) return;
			out.push({ says: [`${out.length ? "\n" : ""}Edit ${row.slice(8).trim()}`], rows: [] });
			at = "@@:open";
		} else if (Object.hasOwn(HEADERS, row)) {
			// Each text to find has one thing done with it.
			if ((row === "@@:find") === (at === "@@:find")) return;
			out.push({ says: HEADERS[row], rows: [] });
			at = row;
		} else if (row.startsWith("@@:") || (at === "@@:open" && row.trim())) {
			return;
		} else {
			// This stands for text that is not told.
			if (at === "@@:find" && row.includes("…")) return;
			if (at !== "@@:open") out.at(-1).rows.push(row);
		}
	}
	if (at === "@@:find") return;
	return out
		.map(({ says: [label, none], rows }) => (rows.length || !none ? [label, ...rows.map(indented)].join("\n") : none))
		.join("\n");
}

const REVIEW = {
	execute: "Starts afresh with just the plan",
	compact: "Sums up the conversation first, then starts",
	keep: "Goes on in this conversation",
};

// review returns a plan to approve, as its file has it: that is what OMP goes by
// if it was changed in the window.
function review(ctx, event) {
	if (typeof ctx.resolvePlanReview !== "function") return;
	const plan = planIn(ctx, event);
	if (!plan?.trim()) return;
	const choices = (event.options ?? []).filter(({ id, disabled }) => Object.hasOwn(REVIEW, id) && !disabled);
	if (choices.length === 0) return;
	const model = event.tiers ? ", with the model picked in its window" : "";
	return {
		plan,
		items: [
			{
				header: `Plan: ${event.title}`,
				text: plan,
				// What to change in it.
				free_text: event.options.some(({ id }) => id === "refine"),
				options: choices.map(({ id, label }) => ({ label, description: REVIEW[id] + model })),
			},
		],
		reply: ([{ picks, text }]) => {
			if (planIn(ctx, event) !== plan) return { how: "refused", why: "the plan has changed since", again: true };
			const took = text
				? ctx.resolvePlanReview(event.reviewId, "refine", { feedback: text })
				: ctx.resolvePlanReview(event.reviewId, choices[picks[0] - 1].id);
			if (took) return { how: "accepted" };
			return ctx.getPendingPlanReview?.()?.reviewId === event.reviewId
				? { how: "refused", why: "OMP does not offer that any more" }
				: { how: "gone" };
		},
	};
}

function planIn(ctx, { planFilePath }) {
	const local = /^local:\/\/(.+)$/.exec(planFilePath)?.[1];
	const dir = ctx.sessionManager.getArtifactsDir?.();
	const file = local ? dir && join(dir, "local", local) : absolute(planFilePath);
	try {
		return file && readFileSync(file, "utf8");
	} catch {}
}
