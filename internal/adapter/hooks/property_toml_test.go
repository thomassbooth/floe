package hooks

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// tomlWriter writes TOML and keeps what its hooks say.
type tomlWriter struct{ r *rand.Rand }

func (w tomlWriter) pick(from ...string) string { return from[w.r.IntN(len(from))] }

// text writes a string in one of the four ways, and returns what it says. Each has
// in it what would be something else outside a string.
func (w tomlWriter) text() (written, says string) {
	kinds := []struct {
		quote string
		parts [][2]string
	}{
		{`"`, [][2]string{{"a", "a"}, {"# é", "# é"}, {"[[hooks]]", "[[hooks]]"}, {`\"`, `"`}, {`\\`, `\`}, {`\n`, "\n"}, {`\u00e9`, "é"}, {`\U0001F600`, "😀"}, {"'", "'"}, {"]}", "]}"}}},
		{`'`, [][2]string{{"a", "a"}, {"#", "#"}, {`\`, `\`}, {`"`, `"`}, {"[x]", "[x]"}}},
		{`"""`, [][2]string{{"a", "a"}, {"\n[[hooks]]\n", "\n[[hooks]]\n"}, {`"a`, `"a`}, {`""a`, `""a`}, {`\"`, `"`}, {`\\`, `\`}, {"\\\n  \t\n a", "a"}, {"'''", "'''"}}},
		{`'''`, [][2]string{{"a", "a"}, {"\n[x]\n", "\n[x]\n"}, {"'a", "'a"}, {"''a", "''a"}, {`\`, `\`}, {`"""`, `"""`}}},
	}
	k := kinds[w.r.IntN(len(kinds))]
	for range w.r.IntN(4) {
		p := k.parts[w.r.IntN(len(k.parts))]
		written, says = written+p[0], says+p[1]
	}
	if len(k.quote) == 3 {
		if w.r.IntN(2) == 0 || strings.HasPrefix(written, "\n") {
			written = "\n" + written // which is not part of the text
		}
		// Up to two quotes before the last three are.
		if n := w.r.IntN(3); written != "" && n > 0 {
			more := strings.Repeat(k.quote[:1], n)
			written, says = written+more, says+more
		}
	}
	return k.quote + written + k.quote, says
}

func (w tomlWriter) value(deep int) string {
	gap := func() string { return w.pick("", "", " ", "\n", " # c ] }\n") }
	switch n := w.r.IntN(5); {
	case deep > 0 && n == 0:
		out := "[" + gap()
		for range w.r.IntN(3) {
			out += w.value(deep-1) + gap() + "," + gap()
		}
		return out + "]"
	case deep > 0 && n == 1:
		return "{ a = " + w.value(deep-1) + ", 'b }' = " + w.value(deep-1) + " }"
	case n == 2:
		return w.pick("1", "-3.5e2", "true", "1979-05-27 07:32:00", "0xff", "inf")
	}
	written, _ := w.text()
	return written
}

func (w tomlWriter) end() string {
	return w.pick("", " ", ` # " '''`) + w.pick("\n", "\n", "\n\n", "\r\n")
}

func (w tomlWriter) settings() (text string, hooks []map[string]string) {
	var b strings.Builder
	for i := range w.r.IntN(3) {
		fmt.Fprintf(&b, "k%d = %s%s", i, w.value(2), w.end())
	}
	for i := range w.r.IntN(5) {
		if w.r.IntN(2) == 0 {
			fmt.Fprintf(&b, w.pick("[t%d]", `["a ]".t%d]`, "[[u%d]]"), i)
			fmt.Fprintf(&b, "%sx.%s = %s%s", w.pick("\n", " # [\n "), w.pick("y", `"[z]"`), w.value(2), w.end())
			continue
		}
		b.WriteString(w.pick("[[hooks]]", `[["hooks"]]`, "  [[ hooks ]]") + w.end())
		hook := map[string]string{}
		for _, key := range []string{"event", "command", "matcher"} {
			if w.r.IntN(4) > 0 {
				written, says := w.text()
				b.WriteString(w.pick(key, `"`+key+`"`) + w.pick("=", " =\t") + written + w.end())
				hook[key] = says
			}
		}
		fmt.Fprintf(&b, "timeout = %s%s", w.value(2), w.end())
		hooks = append(hooks, hook)
	}
	text = b.String()
	if w.r.IntN(2) == 0 {
		text = strings.TrimRight(text, "\r\n")
	}
	return text, hooks
}

// floe "reads as much as it takes to never mistake what is in a string or a list for a table".
func TestAnyHooksInTOMLAreReadAsTheyAre(t *testing.T) {
	t.Parallel()
	for seed := range uint64(2000) {
		mine, want := tomlWriter{rand.New(rand.NewPCG(seed, 1))}.settings()
		tables, err := readTables([]byte(mine))
		if err != nil {
			t.Fatalf("seed %d: %q: %v", seed, mine, err)
		}
		var got []map[string]string
		for _, table := range tables {
			if table.list && table.named("hooks") {
				delete(table.texts, "timeout")
				got = append(got, table.texts)
			}
		}
		if !slices.EqualFunc(got, want, maps.Equal) {
			t.Fatalf("seed %d: %q has the hooks\n%q, want\n%q", seed, mine, got, want)
		}
		home := Home{floe: []string{"", testFloe}[seed%2]}
		installed, err := AddKimi(home, []byte(mine))
		if err != nil {
			t.Fatalf("seed %d: %q: %v", seed, mine, err)
		}
		if st, err := KimiStatus(home, installed); err != nil || !st.Current() {
			t.Fatalf("seed %d: %q became %q: %+v, %v", seed, mine, installed, st, err)
		}
		if back, _, err := RemoveKimi(installed); err != nil || string(back) != mine {
			t.Fatalf("seed %d: %q came back as %q, %v", seed, mine, back, err)
		}
	}
}
