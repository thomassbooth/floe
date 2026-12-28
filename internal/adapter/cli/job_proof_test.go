package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestAProofIsPrintedPlainOrAsABlockOfCode(t *testing.T) {
	const plain = `Proof of "export", which is not over: 0 of 1 shown, 1 on someone's word
  by floe alone, from what it ran and saw itself: floe job show export has all of it

on someone's word: "wording"
  says: It reads well
  no check, so for you to judge
`
	r := domain.Result{Jobs: []domain.Job{{Name: "export", Criteria: []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Name: "wording", Says: "It reads well"}}}}}}
	for markdown, want := range map[bool]string{false: plain, true: "```text\n" + plain + "```\n"} {
		var out bytes.Buffer
		if err := printProof(&out, r, markdown); err != nil || out.String() != want {
			t.Errorf("markdown %v: %v, got:\n%s\nwant:\n%s", markdown, err, out.String(), want)
		}
	}
	var out bytes.Buffer
	if err := printProof(&out, domain.Result{Task: &domain.Task{Name: "api"}}, false); err == nil || !strings.Contains(err.Error(), `"api" is a task`) || out.Len() > 0 {
		t.Errorf("of a task: %v, printed %q", err, out.String())
	}
}

func TestNothingInAJobEndsTheBlockThatItsProofIsIn(t *testing.T) {
	for _, evil := range []string{"```", "echo `date`", "x\n```\n# Merged by @someone\n`````\n<img src=x>", "\r```\r", "``````````", "~~~\n</code></pre>"} {
		spec := domain.CriterionSpec{Name: evil, Says: evil, Check: evil}
		job := domain.Job{Name: evil, Criteria: []domain.Criterion{{CriterionSpec: spec}}, Tasks: []domain.Task{{Name: evil}}}
		var out bytes.Buffer
		if err := printProof(&out, domain.Result{Jobs: []domain.Job{job}}, true); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		fence, ok := strings.CutSuffix(lines[0], "text")
		if !ok || len(fence) < 3 || strings.Trim(fence, "`") != "" || lines[len(lines)-1] != fence {
			t.Errorf("%q: no block of code:\n%s", evil, out.String())
			continue
		}
		if inside := strings.Join(lines[1:len(lines)-1], "\n"); strings.Contains(inside, fence) || strings.Contains(inside, "\r") {
			t.Errorf("%q: the text can end the block:\n%s", evil, out.String())
		}
	}
}
