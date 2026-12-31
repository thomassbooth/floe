package archtest

import (
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
)

const (
	diagramBegins = "<!-- Written by make diagram from internal/archtest/rules_test.go. Do not edit. -->\n"
	diagramEnds   = "<!-- End of what make diagram writes. -->\n"
)

// With FLOE_WRITE_DIAGRAM set, as make diagram does, it is written instead.
func TestTheDiagramShowsTheRules(t *testing.T) {
	const file = top + "/ARCHITECTURE.md"
	doc, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	before, rest, begins := strings.Cut(string(doc), diagramBegins)
	have, after, ends := strings.Cut(rest, diagramEnds)
	if !begins || !ends {
		t.Fatal("ARCHITECTURE.md lacks the lines that the diagram goes between")
	}
	want := diagram()
	if have == want {
		return
	}
	if os.Getenv("FLOE_WRITE_DIAGRAM") == "" {
		t.Fatal("the diagram in ARCHITECTURE.md is out of date: run make diagram")
	}
	if err := os.WriteFile(file, []byte(before+diagramBegins+want+diagramEnds+after), 0o644); err != nil {
		t.Fatal(err)
	}
}

// diagram is the layers of floe as Markdown, from the outermost in.
func diagram() string {
	var chart, table, beside strings.Builder
	in := map[layer][]string{}
	for _, name := range slices.Sorted(maps.Keys(rules)) {
		in[rules[name].layer] = append(in[rules[name].layer], name)
	}
	// Words such as "class" mean something to Mermaid, so no node is named by its package alone.
	node := func(pkg string) string { return "p_" + path.Base(pkg) }
	nodes := func(pkgs []string) string {
		var out []string
		for _, p := range slices.Sorted(slices.Values(pkgs)) {
			out = append(out, node(p))
		}
		return strings.Join(out, " & ")
	}
	var arrows strings.Builder
	for l := root; l >= base; l-- {
		fmt.Fprintf(&chart, "    subgraph l%d[\"%s\"]\n", l, layers[l].name)
		var names []string
		for _, name := range in[l] {
			label := "<b>" + path.Base(name) + "</b>"
			if name == "cmd/floe" {
				label = "<b>" + name + "</b>"
			}
			if says := rules[name].says; says != "" {
				label += "<br/>" + says
			}
			fmt.Fprintf(&chart, "        %s[\"%s\"]\n", node(name), label)
			names = append(names, "`"+strings.TrimPrefix(name, "internal/")+"`")
			if deps := rules[name].imports; len(deps) > 0 {
				fmt.Fprintf(&arrows, "    %s --> %s\n", node(name), nodes(deps))
			}
			if deps := slices.Collect(maps.Keys(rules[name].sideways)); len(deps) > 0 {
				fmt.Fprintf(&arrows, "    %s -.-> %s\n", node(name), nodes(deps))
				for _, dep := range slices.Sorted(slices.Values(deps)) {
					fmt.Fprintf(&beside, "| `%s` | `%s` | %s |\n", strings.TrimPrefix(name, "internal/"), strings.TrimPrefix(dep, "internal/"), rules[name].sideways[dep])
				}
			}
		}
		chart.WriteString("    end\n")
		fmt.Fprintf(&table, "| %s | %s | %s |\n", layers[l].name, strings.Join(names, ", "), layers[l].says)
	}
	return "\n```mermaid\nflowchart TB\n" + chart.String() + arrows.String() + "```\n\n" +
		"| Layer | Packages | Job |\n|---|---|---|\n" + table.String() + "\n" +
		"The dashed arrows go sideways, within a layer:\n\n" +
		"| Package | Imports | Why |\n|---|---|---|\n" + beside.String() + "\n"
}
