# Changelog

What changed in each release of floe. This file is generated from the
GitHub release notes; do not edit it by hand.

## [v0.30.0](https://github.com/thomassbooth/floe/releases/tag/v0.30.0) - 2027-01-02

<!-- Release notes generated using configuration in .github/release.yml at v0.30.0 -->

### Fixes
* End every program with floe kill-server by @thomassbooth in https://github.com/thomassbooth/floe/pull/278
### Changes
* Recognise a coding agent started through fsb by @thomassbooth in https://github.com/thomassbooth/floe/pull/281
* Run agents, windows and jobs inside the fsb sandbox by @thomassbooth in https://github.com/thomassbooth/floe/pull/282
* Have a reviewer hand in all its findings at once by @thomassbooth in https://github.com/thomassbooth/floe/pull/283

## [v0.29.0](https://github.com/thomassbooth/floe/releases/tag/v0.29.0) - 2026-12-31

<!-- Release notes generated using configuration in .github/release.yml at v0.29.0 -->

### Fixes
* End the task whose check failed, not the agent's newer one by @thomassbooth in https://github.com/thomassbooth/floe/pull/241
* Take an answer only once all of the question was on the screen by @thomassbooth in https://github.com/thomassbooth/floe/pull/242
* Print only the answer to one's own question in floe agent ask by @thomassbooth in https://github.com/thomassbooth/floe/pull/243
* Find the running server also where TMPDIR is another by @thomassbooth in https://github.com/thomassbooth/floe/pull/244
* Keep split windows in sight and undo every split that is closed by @thomassbooth in https://github.com/thomassbooth/floe/pull/247
* Keep what was printed before a full-screen program when its window gets lower by @thomassbooth in https://github.com/thomassbooth/floe/pull/248
* Arrive at an agent on another machine whatever happens on the way by @thomassbooth in https://github.com/thomassbooth/floe/pull/251
* Do no more than the question said when updating floe on another machine by @thomassbooth in https://github.com/thomassbooth/floe/pull/252
* Let alt with a capital letter reach programs and run what is bound to it by @thomassbooth in https://github.com/thomassbooth/floe/pull/253
* Keep floe run from typing into the command of the run before it by @thomassbooth in https://github.com/thomassbooth/floe/pull/254
* Give each window on Linux a terminal of its own, whatever Go does meanwhile by @thomassbooth in https://github.com/thomassbooth/floe/pull/256
* Keep focus on a window that is moved after focus fell to it by @thomassbooth in https://github.com/thomassbooth/floe/pull/259
* Never save over a machines.json that floe cannot read in full by @thomassbooth in https://github.com/thomassbooth/floe/pull/260
* Do not open a session that is just being killed by @thomassbooth in https://github.com/thomassbooth/floe/pull/261
* Bring windows back where they were after a shutdown by @thomassbooth in https://github.com/thomassbooth/floe/pull/262
* Let floe wait-output find a prompt that ends in a space by @thomassbooth in https://github.com/thomassbooth/floe/pull/263
* Refuse a job file whose texts would lose a line that starts with #12 by @thomassbooth in https://github.com/thomassbooth/floe/pull/264
* Know more of tmux's names of keys in floe send-keys by @thomassbooth in https://github.com/thomassbooth/floe/pull/265
* Tell a window that closed from a lost server in floe agent wait by @thomassbooth in https://github.com/thomassbooth/floe/pull/266
* Tell in a job's receipt when a task changed what an earlier job froze too by @thomassbooth in https://github.com/thomassbooth/floe/pull/267
* Let shift with backspace, space and escape reach programs by @thomassbooth in https://github.com/thomassbooth/floe/pull/268
* Let Home and End work in less, man and git log by @thomassbooth in https://github.com/thomassbooth/floe/pull/269
* Show a window's title that has a semicolon in it by @thomassbooth in https://github.com/thomassbooth/floe/pull/270
* Never answer an agent that may not have read the last key yet by @thomassbooth in https://github.com/thomassbooth/floe/pull/271
* Show an agent as blocked until all that it asked at once is answered by @thomassbooth in https://github.com/thomassbooth/floe/pull/272
* Know agents written in Python on a Mac by @thomassbooth in https://github.com/thomassbooth/floe/pull/273
### Changes
* Pause a job and resume it by @thomassbooth in https://github.com/thomassbooth/floe/pull/232
* Carry jobs on after floe restarts by @thomassbooth in https://github.com/thomassbooth/floe/pull/233
* Upgrade floe without ending the programs in its windows by @thomassbooth in https://github.com/thomassbooth/floe/pull/257
* Keep agents and jobs going when floe is upgraded by @thomassbooth in https://github.com/thomassbooth/floe/pull/274
* Run at most three checks of jobs at once, at low priority by @thomassbooth in https://github.com/thomassbooth/floe/pull/275

## [v0.28.2](https://github.com/thomassbooth/floe/releases/tag/v0.28.2) - 2026-12-29

<!-- Release notes generated using configuration in .github/release.yml at v0.28.2 -->

### Fixes
* Go home when floe on another machine ends, also while it is written to by @thomassbooth in https://github.com/thomassbooth/floe/pull/226
* Keep what is typed while floe starts by @thomassbooth in https://github.com/thomassbooth/floe/pull/229
* Open every window when many terminals open at once on macOS by @thomassbooth in https://github.com/thomassbooth/floe/pull/230

## [v0.28.1](https://github.com/thomassbooth/floe/releases/tag/v0.28.1) - 2026-12-28

<!-- Release notes generated using configuration in .github/release.yml at v0.28.1 -->

### Fixes
* Keep pages in their order in the status bar by @thomassbooth in https://github.com/thomassbooth/floe/pull/223

## [v0.28.0](https://github.com/thomassbooth/floe/releases/tag/v0.28.0) - 2026-12-28

<!-- Release notes generated using configuration in .github/release.yml at v0.28.0 -->

### Fixes
* Keep a reviewer to what its task may change and have it confirm its own finding by @thomassbooth in https://github.com/thomassbooth/floe/pull/219
* Keep an agent from getting a task past a reviewer's finding by @thomassbooth in https://github.com/thomassbooth/floe/pull/221
### Changes
* Show the user proof that the work of a job works by @thomassbooth in https://github.com/thomassbooth/floe/pull/220
* Keep the windows of a session on pages, with a status bar that is never cut off by @thomassbooth in https://github.com/thomassbooth/floe/pull/222

## [v0.27.0](https://github.com/thomassbooth/floe/releases/tag/v0.27.0) - 2026-12-28

<!-- Release notes generated using configuration in .github/release.yml at v0.27.0 -->

### Fixes
* Drop the sidebar row of a finished task once its window is closed by @thomassbooth in https://github.com/thomassbooth/floe/pull/207
* Keep a late interrupt from ending floe after an installation is stopped by @thomassbooth in https://github.com/thomassbooth/floe/pull/208
* Show an agent as at work while floe checks its task by @thomassbooth in https://github.com/thomassbooth/floe/pull/210
* Open a window in the directory of the one beside it on a busy Mac too by @thomassbooth in https://github.com/thomassbooth/floe/pull/212
* Do not send a task back for a file that two earlier tasks changed by @thomassbooth in https://github.com/thomassbooth/floe/pull/214
### Changes
* Say in a job file what has to hold in the end, and how to tell by @thomassbooth in https://github.com/thomassbooth/floe/pull/205
* Say in a job file what its tasks may not change by @thomassbooth in https://github.com/thomassbooth/floe/pull/206
* Let only the user change what a job is held to by @thomassbooth in https://github.com/thomassbooth/floe/pull/209
* Let a task merge the work it builds on without being charged with it by @thomassbooth in https://github.com/thomassbooth/floe/pull/213
* Show a receipt of what floe itself knows of a job by @thomassbooth in https://github.com/thomassbooth/floe/pull/216
* Have a leader keep to its plan and show what a job has taken by @thomassbooth in https://github.com/thomassbooth/floe/pull/217
* Have another agent review a task before it is done by @thomassbooth in https://github.com/thomassbooth/floe/pull/218

## [v0.26.0](https://github.com/thomassbooth/floe/releases/tag/v0.26.0) - 2026-12-28

<!-- Release notes generated using configuration in .github/release.yml at v0.26.0 -->

### Changes
* Let agents share a goal as a job, written in a YAML file by @thomassbooth in https://github.com/thomassbooth/floe/pull/196
* Start an agent's helpers minimized by @thomassbooth in https://github.com/thomassbooth/floe/pull/197
* Count a task or job as done only once its check passes by @thomassbooth in https://github.com/thomassbooth/floe/pull/198
* Try a task again by itself after a failure that passes by @thomassbooth in https://github.com/thomassbooth/floe/pull/199
* Send the questions of a job's agents to the agent that leads it by @thomassbooth in https://github.com/thomassbooth/floe/pull/200
* Ship the license texts of the libraries in floe by @thomassbooth in https://github.com/thomassbooth/floe/pull/201
* Leave it to the leader to call you when a task is done by @thomassbooth in https://github.com/thomassbooth/floe/pull/203

## [v0.25.1](https://github.com/thomassbooth/floe/releases/tag/v0.25.1) - 2026-12-27

<!-- Release notes generated using configuration in .github/release.yml at v0.25.1 -->

### Fixes
* Keep an agent's first prompt while it asks something as it starts by @thomassbooth in https://github.com/thomassbooth/floe/pull/194

## [v0.25.0](https://github.com/thomassbooth/floe/releases/tag/v0.25.0) - 2026-12-27

<!-- Release notes generated using configuration in .github/release.yml at v0.25.0 -->

### Fixes
* Keep an agent's floe commands and skill from affecting another's by @thomassbooth in https://github.com/thomassbooth/floe/pull/176
* Clear what Codex asked once it is answered on its screen by @thomassbooth in https://github.com/thomassbooth/floe/pull/179
* Keep a job open while its agent waits for a command in the background by @thomassbooth in https://github.com/thomassbooth/floe/pull/182
* Keep a sandboxed Codex's floe commands off another window on Linux by @thomassbooth in https://github.com/thomassbooth/floe/pull/177
* Follow Pi's steers, permission gates and a second subagents package, and keep OMP at work while it waits by @thomassbooth in https://github.com/thomassbooth/floe/pull/189
* End a Codex turn that fails and a subagent of its that does by @thomassbooth in https://github.com/thomassbooth/floe/pull/183
* Show Gemini's subagents and keep Qwen's and Qoder's windows true to them by @thomassbooth in https://github.com/thomassbooth/floe/pull/184
* Show Kimi Code's background questions and name the subagents of its swarm by @thomassbooth in https://github.com/thomassbooth/floe/pull/181
* Name Droid's subagents after their task and keep them when the turn ends by @thomassbooth in https://github.com/thomassbooth/floe/pull/180
* Show Letta's subagents, and Maki's in a session switched to by @thomassbooth in https://github.com/thomassbooth/floe/pull/185
* Keep Copilot's background and general-purpose subagents in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/186
* Keep a Claude Code teammate at work when its lead rests, and show an MCP form as it opens by @thomassbooth in https://github.com/thomassbooth/floe/pull/187
* Follow the session on screen in OpenCode 1 and Kilo Code, and answer OpenCode 1 by @thomassbooth in https://github.com/thomassbooth/floe/pull/188
### Changes
* Show the subagents that pi-subagents runs in Pi by @thomassbooth in https://github.com/thomassbooth/floe/pull/178
* Group agents under the leader they are assigned by @thomassbooth in https://github.com/thomassbooth/floe/pull/192
* Tell more agents, as a session starts, that they run in floe by @thomassbooth in https://github.com/thomassbooth/floe/pull/193

## [v0.24.0](https://github.com/thomassbooth/floe/releases/tag/v0.24.0) - 2026-12-26

<!-- Release notes generated using configuration in .github/release.yml at v0.24.0 -->

### Changes
* Share one border between windows that are side by side by @thomassbooth in https://github.com/thomassbooth/floe/pull/174
* Name a helper in the sidebar after its job by @thomassbooth in https://github.com/thomassbooth/floe/pull/175

## [v0.23.1](https://github.com/thomassbooth/floe/releases/tag/v0.23.1) - 2026-12-26

<!-- Release notes generated using configuration in .github/release.yml at v0.23.1 -->

### Fixes
* Refuse an empty window target instead of using this window by @thomassbooth in https://github.com/thomassbooth/floe/pull/168
* Say when a sandbox keeps floe from its server by @thomassbooth in https://github.com/thomassbooth/floe/pull/171
* Have floe commands from Codex act on its own window by @thomassbooth in https://github.com/thomassbooth/floe/pull/173
### Changes
* Name a job once when its agent is called the same by @thomassbooth in https://github.com/thomassbooth/floe/pull/166
* Tell subagents from agents in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/167
* Teach agents to give jobs and end their turn, in a guide any agent can follow by @thomassbooth in https://github.com/thomassbooth/floe/pull/169
* Teach every agent to use floe when its hooks are installed by @thomassbooth in https://github.com/thomassbooth/floe/pull/170
* Tell agents about floe once a session, not with each prompt by @thomassbooth in https://github.com/thomassbooth/floe/pull/172

## [v0.23.0](https://github.com/thomassbooth/floe/releases/tag/v0.23.0) - 2026-12-26

<!-- Release notes generated using configuration in .github/release.yml at v0.23.0 -->

### Changes
* Keep agents from giving each other permission by @thomassbooth in https://github.com/thomassbooth/floe/pull/160
* Give agents jobs that follow on from each other by @thomassbooth in https://github.com/thomassbooth/floe/pull/161
* Show which agents work for which, and how far their jobs are by @thomassbooth in https://github.com/thomassbooth/floe/pull/162
* Keep agents under the one that opened them until their windows close by @thomassbooth in https://github.com/thomassbooth/floe/pull/163
* Share work between agents in floe windows without being told to use floe by @thomassbooth in https://github.com/thomassbooth/floe/pull/164
### Fixes
* Keep agents' jobs from being mixed up by @thomassbooth in https://github.com/thomassbooth/floe/pull/165

## [v0.22.1](https://github.com/thomassbooth/floe/releases/tag/v0.22.1) - 2026-12-26

<!-- Release notes generated using configuration in .github/release.yml at v0.22.1 -->

### Changes
* Show only the keys of use at the moment in copy mode by @thomassbooth in https://github.com/thomassbooth/floe/pull/159

## [v0.22.0](https://github.com/thomassbooth/floe/releases/tag/v0.22.0) - 2026-12-26

<!-- Release notes generated using configuration in .github/release.yml at v0.22.0 -->

### Fixes
* Keep a scrolled window on its text once its history is full by @thomassbooth in https://github.com/thomassbooth/floe/pull/155
### Changes
* Copy text with the keyboard with ctrl+b [ by @thomassbooth in https://github.com/thomassbooth/floe/pull/156
* Search a window's history with ctrl+b / by @thomassbooth in https://github.com/thomassbooth/floe/pull/157

## [v0.21.0](https://github.com/thomassbooth/floe/releases/tag/v0.21.0) - 2026-12-26

<!-- Release notes generated using configuration in .github/release.yml at v0.21.0 -->

### Fixes
* Keep the windows running when floe fails to prompt or answer an agent by @thomassbooth in https://github.com/thomassbooth/floe/pull/146
* Keep what a crashed server logged when the next one starts by @thomassbooth in https://github.com/thomassbooth/floe/pull/147
* Have saved files reach the disk before they replace the old ones by @thomassbooth in https://github.com/thomassbooth/floe/pull/148
* Leave the last of several quick copies on the clipboard by @thomassbooth in https://github.com/thomassbooth/floe/pull/149
* Recognize an agent that is a shell script however early floe looks by @thomassbooth in https://github.com/thomassbooth/floe/pull/150
* Build floe with a Go free of known vulnerabilities by @thomassbooth in https://github.com/thomassbooth/floe/pull/152
### Changes
* Say how to contribute and how to report a security problem by @thomassbooth in https://github.com/thomassbooth/floe/pull/153

## [v0.20.0](https://github.com/thomassbooth/floe/releases/tag/v0.20.0) - 2026-12-25

<!-- Release notes generated using configuration in .github/release.yml at v0.20.0 -->

### Fixes
* Show what every kind of agent was asked to do in the lists of agents by @thomassbooth in https://github.com/thomassbooth/floe/pull/126
* Stop the server keeping every script's connection for good by @thomassbooth in https://github.com/thomassbooth/floe/pull/128
* Keep a terminal that falls behind only the newest list of sessions and agents by @thomassbooth in https://github.com/thomassbooth/floe/pull/129
* Tell a blocked agent from a broken command however the server words it by @thomassbooth in https://github.com/thomassbooth/floe/pull/130
* Close only the window whose output floe fails to read by @thomassbooth in https://github.com/thomassbooth/floe/pull/131
* Stop window commands landing on another session's window by @thomassbooth in https://github.com/thomassbooth/floe/pull/132
* Refuse an agent's report that says nothing before it changes anything by @thomassbooth in https://github.com/thomassbooth/floe/pull/133
* Keep the newest rows on screen when a window gets lower by @thomassbooth in https://github.com/thomassbooth/floe/pull/136
* Refuse to connect to a server in a directory others can enter by @thomassbooth in https://github.com/thomassbooth/floe/pull/138
* Keep the server running when it cannot take a connection for a moment by @thomassbooth in https://github.com/thomassbooth/floe/pull/139
* Stop pasted text ending its own paste by @thomassbooth in https://github.com/thomassbooth/floe/pull/140
* Keep escape sequences in window names and agent text out of your terminal by @thomassbooth in https://github.com/thomassbooth/floe/pull/141
* Keep the windows running when floe fails to follow an agent by @thomassbooth in https://github.com/thomassbooth/floe/pull/142
* Find the server again after logging out of a Linux machine by @thomassbooth in https://github.com/thomassbooth/floe/pull/144
### Changes
* Ask another agent a question with floe agent ask by @thomassbooth in https://github.com/thomassbooth/floe/pull/125
* Shorten the README and show floe in screenshots by @thomassbooth in https://github.com/thomassbooth/floe/pull/135
* List the supported agents in the README by @thomassbooth in https://github.com/thomassbooth/floe/pull/137

## [v0.19.1](https://github.com/thomassbooth/floe/releases/tag/v0.19.1) - 2026-12-25

<!-- Release notes generated using configuration in .github/release.yml at v0.19.1 -->

### Changes
* Show what each agent is doing in the lists of agents by @thomassbooth in https://github.com/thomassbooth/floe/pull/123
* Show each agent's state in the sidebar instead of its number by @thomassbooth in https://github.com/thomassbooth/floe/pull/124

## [v0.19.0](https://github.com/thomassbooth/floe/releases/tag/v0.19.0) - 2026-12-25

<!-- Release notes generated using configuration in .github/release.yml at v0.19.0 -->

### Changes
* Answer OpenCode's permissions and questions by @thomassbooth in https://github.com/thomassbooth/floe/pull/114
* Answer Codex when it asks to run a command by @thomassbooth in https://github.com/thomassbooth/floe/pull/115
* Answer Grok's commands and questions by @thomassbooth in https://github.com/thomassbooth/floe/pull/116
* Answer MastraCode's approvals and questions by @thomassbooth in https://github.com/thomassbooth/floe/pull/117
* Answer Kimi Code's commands, edits and questions by @thomassbooth in https://github.com/thomassbooth/floe/pull/118
* Follow Maki, and answer its prompts and questions by @thomassbooth in https://github.com/thomassbooth/floe/pull/119
* Answer Kilo Code's permissions and questions by @thomassbooth in https://github.com/thomassbooth/floe/pull/120
* Answer OMP's approvals and plans by @thomassbooth in https://github.com/thomassbooth/floe/pull/121
* Answer Qwen Code and Gemini CLI by @thomassbooth in https://github.com/thomassbooth/floe/pull/122

## [v0.18.0](https://github.com/thomassbooth/floe/releases/tag/v0.18.0) - 2026-12-24

<!-- Release notes generated using configuration in .github/release.yml at v0.18.0 -->

### Changes
* Show what your agents did while you were away with ctrl+b e by @thomassbooth in https://github.com/thomassbooth/floe/pull/110
* Zoom out to every agent on every machine with ctrl+b o by @thomassbooth in https://github.com/thomassbooth/floe/pull/111
* Answer the agents that ask something with ctrl+b a by @thomassbooth in https://github.com/thomassbooth/floe/pull/112
* Give each agent one line in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/113

## [v0.17.1](https://github.com/thomassbooth/floe/releases/tag/v0.17.1) - 2026-12-24

<!-- Release notes generated using configuration in .github/release.yml at v0.17.1 -->

### Changes
* Give session names in the sidebar a color of their own by @thomassbooth in https://github.com/thomassbooth/floe/pull/109

## [v0.17.0](https://github.com/thomassbooth/floe/releases/tag/v0.17.0) - 2026-12-24

<!-- Release notes generated using configuration in .github/release.yml at v0.17.0 -->

### Changes
* Give floe a calmer look and answer agents from their list by @thomassbooth in https://github.com/thomassbooth/floe/pull/108

## [v0.16.0](https://github.com/thomassbooth/floe/releases/tag/v0.16.0) - 2026-12-24

<!-- Release notes generated using configuration in .github/release.yml at v0.16.0 -->

### Changes
* Draw without waiting for the server by @thomassbooth in https://github.com/thomassbooth/floe/pull/94
* Let a client and server of the same release talk across platforms by @thomassbooth in https://github.com/thomassbooth/floe/pull/95
* Show the floe that runs on another machine with floe --remote by @thomassbooth in https://github.com/thomassbooth/floe/pull/96
* Open the floe of your other machines from a list with ctrl+b r by @thomassbooth in https://github.com/thomassbooth/floe/pull/97
* Show the agents of all your machines in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/98
* Have Claude run dev servers in windows of their own by @thomassbooth in https://github.com/thomassbooth/floe/pull/102
* Open plain web addresses with a click by @thomassbooth in https://github.com/thomassbooth/floe/pull/103
* Offer to install or update floe on another machine by @thomassbooth in https://github.com/thomassbooth/floe/pull/101
* Go straight to a machine with a click on its name by @thomassbooth in https://github.com/thomassbooth/floe/pull/105
* Suggest machines when you add one by @thomassbooth in https://github.com/thomassbooth/floe/pull/106
* Copy this machine's IP address with ctrl+b i by @thomassbooth in https://github.com/thomassbooth/floe/pull/107

## [v0.15.0](https://github.com/thomassbooth/floe/releases/tag/v0.15.0) - 2026-12-24

<!-- Release notes generated using configuration in .github/release.yml at v0.15.0 -->

### Fixes
* Use far less CPU while programs print without pause by @thomassbooth in https://github.com/thomassbooth/floe/pull/88
* Show typing sooner, and draw as often as the fps setting says by @thomassbooth in https://github.com/thomassbooth/floe/pull/89
* Use far less CPU to read what busy programs print by @thomassbooth in https://github.com/thomassbooth/floe/pull/90
* Redraw for far less when only some windows change by @thomassbooth in https://github.com/thomassbooth/floe/pull/91
### Changes
* Find out why floe is slow with floe profile by @thomassbooth in https://github.com/thomassbooth/floe/pull/93

## [v0.14.0](https://github.com/thomassbooth/floe/releases/tag/v0.14.0) - 2026-12-23

<!-- Release notes generated using configuration in .github/release.yml at v0.14.0 -->

### Fixes
* Keep agents' states right when their reports contradict, repeat or go missing by @thomassbooth in https://github.com/thomassbooth/floe/pull/87
### Changes
* Replace an old server when a newer floe starts by @thomassbooth in https://github.com/thomassbooth/floe/pull/85
* Bring Claude Code back to its conversations after a restart by @thomassbooth in https://github.com/thomassbooth/floe/pull/86

## [v0.13.0](https://github.com/thomassbooth/floe/releases/tag/v0.13.0) - 2026-12-23

<!-- Release notes generated using configuration in .github/release.yml at v0.13.0 -->

### Changes
* Show failed turns, and follow agents that report only part of what they do by @thomassbooth in https://github.com/thomassbooth/floe/pull/82
* Wait for the turn a prompt starts, and let any agent say what it does by @thomassbooth in https://github.com/thomassbooth/floe/pull/83
* Follow many more coding agents, and any other by whether its screen moves by @thomassbooth in https://github.com/thomassbooth/floe/pull/84

## [v0.12.0](https://github.com/thomassbooth/floe/releases/tag/v0.12.0) - 2026-12-23

<!-- Release notes generated using configuration in .github/release.yml at v0.12.0 -->

### Fixes
* Show a stopped subagent as finished at once by @thomassbooth in https://github.com/thomassbooth/floe/pull/68
* Keep every character when wide text wraps by @thomassbooth in https://github.com/thomassbooth/floe/pull/70
* Grow squashed windows back after a restart by @thomassbooth in https://github.com/thomassbooth/floe/pull/71
* Show lists and prompts in a terminal of any size by @thomassbooth in https://github.com/thomassbooth/floe/pull/72
* Show Codex as waiting when it asks to sign in or trust a folder by @thomassbooth in https://github.com/thomassbooth/floe/pull/73
* Keep windows going when the server log cannot be written by @thomassbooth in https://github.com/thomassbooth/floe/pull/75
* Show what agents and their subagents are really doing by @thomassbooth in https://github.com/thomassbooth/floe/pull/78
### Changes
* Install floe's hooks for Codex with floe agent install codex by @thomassbooth in https://github.com/thomassbooth/floe/pull/79
* Name an agent's window after what it works on by @thomassbooth in https://github.com/thomassbooth/floe/pull/80
* Follow Codex's subagents while its windows share a server by @thomassbooth in https://github.com/thomassbooth/floe/pull/81

## [v0.11.0](https://github.com/thomassbooth/floe/releases/tag/v0.11.0) - 2026-12-23

<!-- Release notes generated using configuration in .github/release.yml at v0.11.0 -->

### Fixes
* Repeat the right character when a program draws a line by @thomassbooth in https://github.com/thomassbooth/floe/pull/35
* Submit an agent's first prompt even while it is starting by @thomassbooth in https://github.com/thomassbooth/floe/pull/36
* Keep floe agent prompt from approving a permission dialog by @thomassbooth in https://github.com/thomassbooth/floe/pull/44
* Open new windows in the directory the shell reports by @thomassbooth in https://github.com/thomassbooth/floe/pull/43
* Stop the server even while clients are connecting by @thomassbooth in https://github.com/thomassbooth/floe/pull/46
* Say when sessions stop being saved by @thomassbooth in https://github.com/thomassbooth/floe/pull/47
* Run an agent in its worktree even after the worktree was deleted by @thomassbooth in https://github.com/thomassbooth/floe/pull/48
* Keep a maximized window's old size when it is nudged by @thomassbooth in https://github.com/thomassbooth/floe/pull/49
* Return windows to where they were when the terminal grows back by @thomassbooth in https://github.com/thomassbooth/floe/pull/50
* End floe agent wait when the agent exits by @thomassbooth in https://github.com/thomassbooth/floe/pull/51
* Keep an agent's window its own when it runs another agent by @thomassbooth in https://github.com/thomassbooth/floe/pull/52
* Stop showing an interrupted agent's subagents as busy or blocked by @thomassbooth in https://github.com/thomassbooth/floe/pull/53
* Keep typing quick while a program floods a window with output by @thomassbooth in https://github.com/thomassbooth/floe/pull/54
* Paste into the prompt that is open, not the window behind it by @thomassbooth in https://github.com/thomassbooth/floe/pull/55
* Click only what the status bar shows by @thomassbooth in https://github.com/thomassbooth/floe/pull/56
* Keep wide characters and whole words in a selection by @thomassbooth in https://github.com/thomassbooth/floe/pull/57
* Scroll session and theme lists that are taller than the screen by @thomassbooth in https://github.com/thomassbooth/floe/pull/58
### Changes
* Install the newer Claude Code hooks where its version knows them by @thomassbooth in https://github.com/thomassbooth/floe/pull/65

## [v0.10.0](https://github.com/thomassbooth/floe/releases/tag/v0.10.0) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.10.0 -->

### Fixes
* Show a subagent as finished as soon as it hands back its report by @thomassbooth in https://github.com/thomassbooth/floe/pull/30
### Changes
* Say where agents work and what they started in floe agent's JSON by @thomassbooth in https://github.com/thomassbooth/floe/pull/31
* Answer a blocked agent's question from outside its window by @thomassbooth in https://github.com/thomassbooth/floe/pull/32
* Tell Claude which other agents work in its repository by @thomassbooth in https://github.com/thomassbooth/floe/pull/33

## [v0.9.5](https://github.com/thomassbooth/floe/releases/tag/v0.9.5) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.9.5 -->

### Changes
* Double-click a session in the sidebar to rename it by @thomassbooth in https://github.com/thomassbooth/floe/pull/28
* Show an agent's directory when it has no branch by @thomassbooth in https://github.com/thomassbooth/floe/pull/29

## [v0.9.4](https://github.com/thomassbooth/floe/releases/tag/v0.9.4) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.9.4 -->

### Changes
* Drag sessions in the sidebar to reorder them by @thomassbooth in https://github.com/thomassbooth/floe/pull/23
* Have Claude keep its git worktrees inside the repository by @thomassbooth in https://github.com/thomassbooth/floe/pull/25
* Let focus-window --switch take a terminal to the window's session by @thomassbooth in https://github.com/thomassbooth/floe/pull/24
* Tell Claude when to open a floe window by @thomassbooth in https://github.com/thomassbooth/floe/pull/26
* Let focus-window --json say which terminal shows the window by @thomassbooth in https://github.com/thomassbooth/floe/pull/27

## [v0.9.3](https://github.com/thomassbooth/floe/releases/tag/v0.9.3) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.9.3 -->

### Fixes
* Refuse to prompt an agent in a window that is back at its shell by @thomassbooth in https://github.com/thomassbooth/floe/pull/19
* Keep saved sessions that floe cannot restore instead of overwriting them by @thomassbooth in https://github.com/thomassbooth/floe/pull/20
* Keep finished subagents in the sidebar for a minute by @thomassbooth in https://github.com/thomassbooth/floe/pull/21
### Changes
* Show each agent's status in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/22

## [v0.9.2](https://github.com/thomassbooth/floe/releases/tag/v0.9.2) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.9.2 -->

### Changes
* Show an agent the same way from every session in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/18

## [v0.9.1](https://github.com/thomassbooth/floe/releases/tag/v0.9.1) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.9.1 -->

### Changes
* Keep sessions in the order of their numbers in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/16
* Remind Claude Code of its window's name with each prompt by @thomassbooth in https://github.com/thomassbooth/floe/pull/17

## [v0.9.0](https://github.com/thomassbooth/floe/releases/tag/v0.9.0) - 2026-12-22

<!-- Release notes generated using configuration in .github/release.yml at v0.9.0 -->

### Fixes
* Wait for a new window's shell before floe run types into it by @thomassbooth in https://github.com/thomassbooth/floe/pull/12
* Keep sessions in order in the sidebar by @thomassbooth in https://github.com/thomassbooth/floe/pull/15
### Changes
* Show what coding agents are doing and jump to the one that needs you by @thomassbooth in https://github.com/thomassbooth/floe/pull/10
* Drive floe from scripts and agents, see each agent's branch, and make your own themes by @thomassbooth in https://github.com/thomassbooth/floe/pull/11
* Show each agent and its branch in the sidebar, and agents in other sessions by @thomassbooth in https://github.com/thomassbooth/floe/pull/14

## [v0.8.0](https://github.com/thomassbooth/floe/releases/tag/v0.8.0) - 2026-12-14

### Changes
* Drive floe from scripts with floe msg by @thomassbooth in https://github.com/thomassbooth/floe/pull/2
* Apply config changes as soon as you save by @thomassbooth in https://github.com/thomassbooth/floe/pull/3
* Open new windows and cycle sessions on the server by @thomassbooth in https://github.com/thomassbooth/floe/pull/6
* Keep floe responsive while a new window's shell starts by @thomassbooth in https://github.com/thomassbooth/floe/pull/8

## [v0.7.0](https://github.com/thomassbooth/floe/releases/tag/v0.7.0) - 2026-11-02

### Changes
* Always run the end-to-end tests instead of reusing cached results
* Give UI overlays one interface and split mouse handling by job
* Keep the rename prompt open when the name is taken
* Let a command's sender wait for its result
* Make the clipboard and selection tests independent of runner speed
* Make the scrolled-view test independent of runner speed
* Name a window with ctrl+b , or a double-click
* Open links with a click
* Pin windows on top and dim the ones without focus
* Split the session by concern and make save round trips cover every field

## [v0.6.0](https://github.com/thomassbooth/floe/releases/tag/v0.6.0) - 2026-10-27

### Changes
* Move and resize windows with ctrl+drag outside arrange mode

## [v0.5.0](https://github.com/thomassbooth/floe/releases/tag/v0.5.0) - 2026-10-27

### Changes
* Minimize windows with ctrl+b m or the title bar
* Show a dot on every tab whose pane is busy

## [v0.4.0](https://github.com/thomassbooth/floe/releases/tag/v0.4.0) - 2026-10-27

### Changes
* Change the prefix and any key in keybinds.conf
* Glide windows into place when the layout changes
* Update README by removing terminal example

## [v0.3.0](https://github.com/thomassbooth/floe/releases/tag/v0.3.0) - 2026-10-27

### Changes
* Add a README
* Add an AGENTS.md for coding agents, and stop tracking .DS_Store
* Add arrange mode for moving and resizing windows
* Add ctrl+b c to open a window centered on the terminal
* Add eight themes and a theme picker with live preview
* Add floe version, and name both versions when they differ
* Add multiple named sessions with a switcher
* Add the wire protocol between a client and a server
* Carry the service to clients in other processes
* Describe the architecture with diagrams
* Detach with ctrl+b d
* Focus a window by clicking its tab in the status bar
* Give cells plain color values the domain owns
* Ignore the locally built mux binary
* Initial Commit - generic workspace
* Install with one command on Linux and macOS, or with make from source
* Keep a snapped window's size when dragging it away
* Let a failed release be re-run
* Let programs copy to the system clipboard
* License under MIT
* Make the end-to-end tests pass on CI runners
* Make windows movable and resizable with the mouse
* Mark tabs of windows with new output or a bell
* Open the switcher from the session badge, close windows by middle click
* Pass mouse clicks, drags and the wheel through to programs
* Publish .deb, .rpm and .apk packages for Linux with each release
* Release with GoReleaser to GitHub and a Homebrew tap, and run CI on macOS and Linux
* Rename mux to floe
* Rename the wire package to protocol
* Retract v0.1.0 and v0.2.0 ahead of a fresh v0.3.0
* Run sessions in a background server that outlives the terminal
* Save sessions and bring them back after a restart
* Scroll back through a window's history with the mouse wheel
* Select text with the mouse and copy it
* Show the command list in a popup after the prefix key
* Show the running program in window titles and open windows where you are
* Snap windows to screen edges and tidy them with ctrl+b =
* Stop a plain click from undoing a snap or maximize
* Stop restored windows showing the title of a program that is gone

