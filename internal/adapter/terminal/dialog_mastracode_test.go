package terminal

import (
	"strconv"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Screens of MastraCode 0.52.3, captured as it asked what a stand-in for its model
// had it ask, without its banner. Only directories were changed.
const (
	mastraRuns = `
╭────────────────────────────────────────────────╮
│ $ ~/proj                                       │
├────────────────────────────────────────────────┤
│ ⠦ Saying hi                                 1s │
╰────────────────────────────────────────────────╯
▎ Allow execute_command?
▎   description: Saying hi
▎   command: echo hi

 • working  1s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 y yes  ·  a always allow Execute  ·  Y YOLO
 n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraWraps = `
▎ Allow execute_command?
▎   description: Saying hi
▎   command: echo word1 word2 word3 word4 word5
▎   word6 word7 word8 word9 word10 word11 word12
▎   word13 word14 word15 word16 word17 word18
▎   word19 word20 word21 word22 word23 word24
▎   word25 word26 word27 word28 word29 word30
▎   word31 word32 word33 word34 word35 word36
▎   word37 word38 word39 word40

 • working  1s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 y yes  ·  a always allow Execute  ·  Y YOLO
 n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraCreates = `
▐write▌new.txt▌
  │ two
  │ three
  ╰──
▎ Allow write_file?
▎   path: new.txt
▎   content: one
▎   two
▎   three
▎

 • working  1s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 y yes  ·  a always allow Edit  ·  Y YOLO  ·  n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraEdits = `
  │ world
  ╰──

▐edit▌b.txt▌
  │ goodbye
  ╰──
▎ Allow string_replace_lsp?
▎   path: b.txt
▎   old_string: hello
▎   new_string: goodbye

 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 y yes  ·  a always allow Edit  ·  Y YOLO  ·  n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraCutShort = `
▎   the command' 'step number 46 of the command'
▎   'step number 47 of the command' 'step number
▎   48 of the command' 'step number 49 of the
▎   command' 'step number 50 of the command' 'step
▎   number 51 of the command' 'step number 52 of
▎   the command' 'step number 53 of the command'
▎   'step number 54 of the command' 'step number
▎   55 of the command' 'step number 56 of the
▎   … 3 more lines · ctrl+e to show all

 • working  1s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 y yes  ·  a always allow Execute  ·  Y YOLO
 n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraScrolled = `
▎   echo step 21
▎   echo step 22
▎   echo step 23
▎   echo step 24
▎   echo step 25
▎   echo step 26
▎   echo step 27
▎   echo step 28
▎   echo step 29

 • working  1s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 y yes  ·  a always allow Execute  ·  Y YOLO
 n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraMayAsk = `
 bab234b4-424f-4032-8797-f8b6cc6eff8f

▎ Which caches do you want?
▎
▎   Redis
▎   Valkey
▎   None
▎ …

 • working  1s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 Allow?
 y yes  ·  a always allow category  ·  Y YOLO
 n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraMayAskWide = `
▄▄▄▄▄▄▄▄▄
  S:mix
▀▀▀▀▀▀▀▀▀

 Created thread: cbb489a2-9c6f-4aad-8faa-2918beb9e24c

▎ Which database should the service use?
▎
▎   Postgres
▎   SQLite
▎ …

╭──────────────────────────────────────────────────────────────────────────────╮
│ $ ~/proj                                       │
├──────────────────────────────────────────────────────────────────────────────┤
│ ⠴ Saying hi                                                               2s │
╰──────────────────────────────────────────────────────────────────────────────╯

 • working  2s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 Allow?   y yes  ·  a always allow category  ·  Y YOLO  ·  n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/mastra/proj (main)
`
	mastraAsksOne = `
 Created thread:
 52c0abff-b101-499f-a759-bc0857ca91ec

▎ Which database should the service use?
▎
▎ Pick an answer below

 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Postgres  What the rest of the stack uses
   SQLite  (recommended)  A single file
   ✎ Custom response...

 Enter to select · Esc to skip
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraAsksWith = `
▄▄▄▄▄▄▄▄▄
  S:mix
▀▀▀▀▀▀▀▀▀

 Created thread: cbb489a2-9c6f-4aad-8faa-2918beb9e24c

▎ Which database should the service use?
▎
▎ Pick an answer below

╭──────────────────────────────────────────────────────────────────────────────╮
│ $ ~/proj                                       │
├──────────────────────────────────────────────────────────────────────────────┤
│ ⠙ Saying hi                                                               4s │
╰──────────────────────────────────────────────────────────────────────────────╯

 • working  4s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Postgres  What the rest of the stack uses
   SQLite  A single file
   ✎ Custom response...

 Enter to select · Esc to skip
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/mastra/proj (main)
`
	mastraAsksSeveral = `
▄▄▄▄▄▄▄▄
  S:qm
▀▀▀▀▀▀▀▀

 Created thread: 90e6efc0-2c98-454c-b668-cb5512236da5

▎ Which caches do you want?
▎
▎ Pick an answer below

 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
   ●   Redis  In memory
 → ●   Valkey  A fork of Redis
   ○   None  No cache at all

 Space to toggle · Enter to confirm · Esc to skip
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/mastra/proj (main)


`
	mastraTypes = `
▄▄▄▄▄▄▄▄
  S:q1
▀▀▀▀▀▀▀▀

 Created thread: 058c739d-3a64-4dfa-855a-15a6d20e2776

▎ Which database should the service use?
▎
▎ Type your answer below · Esc to skip

 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → my own db
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/mastra/proj (main)






`
	mastraTypeNothing = `
▀▀▀▀▀▀▀▀

 Created thread:
 a4d913ba-5704-45fe-ba0a-844e5752d73d

▎ What should it be called?
▎
▎ Type your answer below · Esc to skip

 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 →
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)


`
	mastraAccess = `
▐request_access▌path="/etc", …▌
▎ Grant sandbox access to "/etc"?
▎ Reason: To read hosts
▎
▎ Pick an answer below

 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Yes  Allow access to this directory
   No  Deny access
   ✎ Custom response...

 Enter to select · Esc to skip
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
	mastraLong = `
 • working  3s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Option 1 with a fairly long label that wraps  Description 1 which also goes
   on for quite a while so that it needs more than one row
   Option 2 with a fairly long label that wraps  Description 2 which also goes
   on for quite a while so that it needs more than one row
   Option 3 with a fairly long label that wraps  Description 3 which also goes
   on for quite a while so that it needs more than one row
   Option 4 with a fairly long label that wraps  Description 4 which also goes
   on for quite a while so that it needs more than one row
   Option 5 with a fairly long label that wraps  Description 5 which also goes
   on for quite a while so that it needs more than one row
   Option 6 with a fairly long label that wraps  Description 6 which also goes
   on for quite a while so that it needs more than one row
   Option 7 with a fairly long label that wraps  Description 7 which also goes
   on for quite a while so that it needs more than one row
   Option 8 with a fairly long label that wraps  Description 8 which also goes
   on for quite a while so that it needs more than one row
   (1/12)

 Enter to select · Esc to skip
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/mastra/proj (main)
`
	mastraLongShort = `
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Option 1 with a fairly long label that wraps
   Description 1 which also goes on for quite a
   while so that it needs more than one row
   Option 2 with a fairly long label that wraps
   Description 2 which also goes on for quite a
   while so that it needs more than one row
   Option 3 with a fairly long label that wraps
   Description 3 which also goes on for quite a
   while so that it needs more than one row
   Option 4 with a fairly long label that wraps
   Description 4 which also goes on for quite a
   while so that it needs more than one row
   Option 5 with a fairly long label that wraps
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake/fake · 0/70k 0% · /…/proj (main)
`
)

func mastraRows(screen string) []string {
	return strings.Split(strings.TrimPrefix(screen, "\n"), "\n")
}

// mastraCall is what MastraCode's hook says as it asks.
func mastraCall(t *testing.T, kind, tool, input string) domain.ToolCall {
	t.Helper()
	in, err := hooks.ParseMastraInput([]byte(`{"hook_event_name":"PermissionRequest","session_id":"s","run_id":"r","cwd":"/srv/proj","tool_call_id":"c1","permission_kind":"` +
		kind + `","tool_name":"` + tool + `","tool_input":` + input + `}`))
	if err != nil {
		t.Fatal(err)
	}
	c := hooks.MastraCall(in)
	if c == nil {
		t.Fatalf("%s of %s: no call", kind, tool)
	}
	return *c
}

const (
	mastraQ1 = `{"question":"Which database should the service use?","options":[{"label":"Postgres","description":"What the rest of the stack uses"},{"label":"SQLite","description":"A single file","recommended":true}],"selectionMode":"single_select"}`
	// Of the question that came with a command, nothing was recommended.
	mastraQ1Plain = `{"question":"Which database should the service use?","options":[{"label":"Postgres","description":"What the rest of the stack uses"},{"label":"SQLite","description":"A single file"}]}`
	mastraQM      = `{"question":"Which caches do you want?","options":[{"label":"Redis","description":"In memory"},{"label":"Valkey","description":"A fork of Redis"},{"label":"None","description":"No cache at all"}],"selectionMode":"multi_select"}`
)

func TestWhatMastraCodeAsksIsReadInFull(t *testing.T) {
	words := "echo"
	for i := range 40 {
		words += " word" + strconv.Itoa(i+1)
	}
	for name, tc := range map[string]struct {
		screen, kind, tool, input string
		header, text, dir         string
		options                   int
	}{
		"a command": {mastraRuns, "tool_approval", "execute_command", `{"description":"Saying hi","command":"echo hi"}`,
			"Allow execute_command?", "description: Saying hi\ncommand: echo hi", "/srv/proj", 3},
		"a command that wraps": {mastraWraps, "tool_approval", "execute_command", `{"description":"Saying hi","command":"` + words + `"}`,
			"Allow execute_command?", "description: Saying hi\ncommand: " + words, "/srv/proj", 3},
		"a new file": {mastraCreates, "tool_approval", "write_file", `{"path":"new.txt","content":"one\ntwo\nthree\n"}`,
			"Allow write_file?", "path: new.txt\ncontent: one\ntwo\nthree\n", "", 3},
		"an edit": {mastraEdits, "tool_approval", "string_replace_lsp", `{"path":"b.txt","old_string":"hello","new_string":"goodbye"}`,
			"Allow string_replace_lsp?", "path: b.txt\nold_string: hello\nnew_string: goodbye", "", 3},
		"whether it may ask": {mastraMayAsk, "tool_approval", "ask_user", mastraQM,
			"Allow?", "Which caches do you want?\n\n  Redis\n  Valkey\n  None", "", 3},
		"whether it may ask, beside a command": {mastraMayAskWide, "tool_approval", "ask_user", mastraQ1Plain,
			"Allow?", "Which database should the service use?\n\n  Postgres\n  SQLite", "", 3},
		"a question":                  {mastraAsksOne, "ask_question", "ask_user", mastraQ1, "", "Which database should the service use?", "", 2},
		"a question beside a command": {mastraAsksWith, "ask_question", "ask_user", mastraQ1Plain, "", "Which database should the service use?", "", 2},
		"several answers":             {mastraAsksSeveral, "ask_question", "ask_user", mastraQM, "", "Which caches do you want?", "", 3},
		"an answer being typed":       {mastraTypes, "ask_question", "ask_user", mastraQ1, "", "Which database should the service use?", "", 2},
		"an answer to type":           {mastraTypeNothing, "ask_question", "ask_user", `{"question":"What should it be called?"}`, "", "What should it be called?", "", 0},
		"a directory": {mastraAccess, "sandbox_access", "request_access", `{"kind":"sandbox_access_request","path":"/etc","reason":"To read hosts"}`,
			"", "Grant sandbox access to \"/etc\"?\nReason: To read hosts", "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			d := mastraCodeDialog(mastraRows(tc.screen))
			if d == nil {
				t.Fatal("no dialog")
			}
			driver, _ := agentdialog.For(harness.MastraCode)
			q, ok := driver.Question(mastraCall(t, tc.kind, tc.tool, tc.input), *d)
			if !ok {
				t.Fatalf("no question from %+v", d)
			}
			it := q.Items[0]
			if it.Header != tc.header || it.Text != tc.text || it.Dir != tc.dir || len(it.Options) != tc.options {
				t.Errorf("got %+v", it)
			}
			for _, o := range it.Options {
				if strings.Contains(strings.ToLower(o.Label), "yolo") {
					t.Errorf("it offers %q", o.Label)
				}
			}
		})
	}
}

func TestMastraCodeDialogReadsItsRows(t *testing.T) {
	for name, tc := range map[string]struct {
		screen string
		want   domain.Dialog
	}{
		"keys on two rows": {mastraRuns, domain.Dialog{
			Action: domain.CallUse, New: "Allow execute_command?\ndescription: Saying hi\ncommand: echo hi",
			Rows: []domain.DialogRow{{Key: "y", Text: "yes"}, {Key: "a", Text: "always allow Execute"}, {Key: "n", Text: "no"}},
		}},
		"several ticked": {mastraAsksSeveral, domain.Dialog{
			Text: "Which caches do you want?", Multi: true, Cursor: 2,
			Rows: []domain.DialogRow{{Text: "Redis  In memory", Checked: true}, {Text: "Valkey  A fork of Redis", Checked: true}, {Text: "None  No cache at all"}},
		}},
		"typed": {mastraTypes, domain.Dialog{
			Text: "Which database should the service use?", Rows: []domain.DialogRow{{Text: "my own db"}},
		}},
	} {
		if got := mastraCodeDialog(mastraRows(tc.screen)); !got.Equal(&tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, tc.want)
		}
	}
}

// What is not all on the screen still counts as asking.
func TestWhatMastraCodeCannotShowInFullIsLeftToItsWindow(t *testing.T) {
	var options []string
	for i := range 12 {
		n := strconv.Itoa(i + 1)
		options = append(options, `{"label":"Option `+n+` with a fairly long label that wraps","description":"Description `+n+` which also goes on for quite a while so that it needs more than one row"}`)
	}
	long := `{"question":"Which of these layouts reads best to you when a question is long enough that it has to wrap over several rows of a narrow window?","options":[` + strings.Join(options, ",") + `]}`
	for name, tc := range map[string]struct{ screen, kind, tool, input string }{
		"a command cut short":            {mastraCutShort, "tool_approval", "execute_command", `{"command":"ls"}`},
		"a command that scrolled off":    {mastraScrolled, "tool_approval", "execute_command", `{"command":"ls"}`},
		"a list that scrolls":            {mastraLong, "ask_question", "ask_user", long},
		"a list that fills its window":   {mastraLongShort, "ask_question", "ask_user", long},
		"another command than was said":  {mastraRuns, "tool_approval", "execute_command", `{"description":"Saying hi","command":"echo ho"}`},
		"arguments that are not shown":   {mastraRuns, "tool_approval", "execute_command", `{"description":"Saying hi","command":"echo hi","background":true}`},
		"a question it may not ask yet":  {mastraMayAsk, "ask_question", "ask_user", mastraQM},
		"a question that it already may": {mastraAsksOne, "tool_approval", "ask_user", mastraQ1},
	} {
		rows := mastraRows(tc.screen)
		if !asks(harness.MastraCode, rows, "") {
			t.Errorf("%s: it does not count as asking", name)
		}
		if d := mastraCodeDialog(rows); d != nil {
			driver, _ := agentdialog.For(harness.MastraCode)
			if q, ok := driver.Question(mastraCall(t, tc.kind, tc.tool, tc.input), *d); ok {
				t.Errorf("%s: it can be answered: %+v", name, q)
			}
		}
	}
}

func TestMastraCodesOtherPanelsAreNoDialogs(t *testing.T) {
	for name, screen := range map[string]string{
		"at its prompt": mastraCodePrompt,
		// Not captured.
		"a menu that fills its window": `▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 › select model

 → one
   two
   three
   four
   five
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake`,
		"a long prompt": `▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → one
   two
   three
   four
   five
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · fake`,
		"more keys than are known": strings.Replace(mastraRuns, "n no", "n no  ·  e edit", 1),
	} {
		if d := mastraCodeDialog(mastraRows(screen)); d != nil {
			t.Errorf("%s: %+v", name, d)
		}
	}
}
