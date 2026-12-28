package hooks

import (
	"strings"
	"testing"
)

// settingsTexts are ways in which a user may have laid out their settings.
var settingsTexts = map[string]string{
	"empty object":     `{}`,
	"one line":         `{"a": 1, "hooks": {"Stop": [{"hooks": [{"type": "command", "command": "mine"}]}]}}`,
	"no hooks":         "{\n  \"a\": [1, 2 , 3]\n}\n",
	"tabs, no newline": "{\n\t\"hooks\": {\n\t\t\"Other\": []\n\t},\n\t\"b\":  \"x\"\n}",
	"windows":          "{\r\n    \"a\": 1\r\n}\r\n",
	"comments": `// Mine, "all" of it.
{
    "url": "http://x//y", // where { it, is
    /* "hooks": {"Stop": 1}, */
    "hooks": { // see "docs"
        // First.
        "Stop": [
            {"hooks": [{"command": "say \"// no\" \\"} /* , */]} // last, one
            // The end ]
        ],
        "Mine": [ /* none */ ] // }
        // and more
    } /* } */, // ok
    "z": 0.10 // zed
    // bye
}
// done`,
	"comments in what floe fills": "{\n  \"hooks\": {\n    \"Stop\": [ // here\n      {\"command\": \"mine\"} // note\n    ],\n    \"More\": 1 // two\n  } // three\n}",
	"escapes":                     "{\"a\\\"//\": \"\\\\\", \"b\": \"/*\"}",
	"comments that touch":         "{\"hooks\":{\"More\":1}/**/,\"\":0//\n}",
}

func TestSettingsKeepEveryByteThatIsNotFloes(t *testing.T) {
	t.Parallel()
	const command = `[ -z "$FLOE_PANE" ] || floe agent report --hook`
	for name, text := range settingsTexts {
		for kind, f := range map[string]hookFile{
			"grouped": {events: []string{"Start", "Stop", "End"}, command: command},
			"flat":    {events: []string{"Start", "Stop", "End"}, command: command, flat: true},
		} {
			t.Run(name+", "+kind, func(t *testing.T) {
				got, err := f.add([]byte(text), nil)
				if err != nil {
					t.Fatal(err)
				}
				if st, err := f.statusOf(got); err != nil || !st.Current() {
					t.Errorf("status: %+v, %v in\n%s", st, err, got)
				}
				back, n, err := f.takeOut(got, nil)
				if err != nil || n != 3 || string(back) != text {
					t.Errorf("%d taken out, %v, left\n%s\nof\n%s", n, err, back, got)
				}
			})
		}
	}
}

func TestSettingsGetHooksThatFitTheirLayout(t *testing.T) {
	t.Parallel()
	f := hookFile{events: []string{"Stop"}, command: "floe agent report --hook $FLOE_PANE"}
	got, err := f.add([]byte("{\n\t\"a\": 1, // one\n\t\"b\": 2 // two\n}\n"), nil)
	want := `{
	"a": 1, // one
	"b": 2, // two
	"hooks": {
		"Stop": [
			{
				"hooks": [
					{
						"type": "command",
						"command": "floe agent report --hook $FLOE_PANE",
						"timeout": 5
					}
				]
			}
		]
	}
}
`
	if err != nil || string(got) != want {
		t.Errorf("%v\n%s", err, got)
	}
}

func TestTakingHooksOutLeavesTheUsersAround(t *testing.T) {
	t.Parallel()
	const ours = `{"type": "command", "command": "floe agent report --hook $FLOE_PANE"}`
	f := hookFile{events: []string{"Stop"}, command: "x"}
	for in, want := range map[string]string{
		`{"hooks": {"Stop": [{"hooks": [OURS, {"command": "mine"}]}]}}`:                `{"hooks": {"Stop": [{"hooks": [ {"command": "mine"}]}]}}`,
		`{"hooks": {"Stop": [{"hooks": [{"command": "mine"}, OURS]}]}}`:                `{"hooks": {"Stop": [{"hooks": [{"command": "mine"}]}]}}`,
		`{"hooks": {"Stop": [{"matcher": "x", "hooks": [OURS]}, {"hooks": []}]}}`:      `{"hooks": {"Stop": [ {"hooks": []}]}}`,
		`{"hooks": {"Stop": [{"hooks": [OURS]}], "Old": [{"hooks": [OURS]}]}, "a": 1}`: `{ "a": 1}`,
		"{\"hooks\": {\"Stop\": [{\"hooks\": [ // note\n OURS ]}]}, \"a\": 1}":         `{ "a": 1}`,
		"{\"hooks\": {\"Stop\": [{\"hooks\": [1, // note\n OURS ]}]}}":                 "{\"hooks\": {\"Stop\": [{\"hooks\": [1 // note\n  ]}]}}",
	} {
		got, _, err := f.takeOut([]byte(strings.ReplaceAll(in, "OURS", ours)), nil)
		if err != nil || string(got) != want {
			t.Errorf("%s\ngave %v\n%s\nwant\n%s", in, err, got, want)
		}
	}
}

func FuzzSettingsKeepEveryByteThatIsNotFloes(f *testing.F) {
	for _, text := range settingsTexts {
		f.Add(text)
	}
	f.Add("// ")
	h := hookFile{events: []string{"Stop", "Start"}, command: "floe agent report --hook $FLOE_PANE"}
	f.Fuzz(func(t *testing.T, text string) {
		if strings.Contains(text, "agent report") {
			t.Skip()
		}
		got, err := h.add([]byte(text), nil)
		if err != nil {
			t.Skip()
		}
		if st, err := h.statusOf(got); err != nil || !st.Current() {
			t.Fatalf("%q gave %q: %+v, %v", text, got, st, err)
		}
		back, n, err := h.takeOut(got, nil)
		if err != nil || n != 2 {
			t.Fatalf("%q gave %q and then %q: %d, %v", text, got, back, n, err)
		}
		if _, _, err := parseText(back); err != nil {
			t.Fatalf("%q gave %q and then %q: %v", text, got, back, err)
		}
		if back, _, err := h.restore(got, []byte(text)); err != nil || text != "" && string(back) != text {
			t.Fatalf("%q came back as %q, %v", text, back, err)
		}
	})
}
