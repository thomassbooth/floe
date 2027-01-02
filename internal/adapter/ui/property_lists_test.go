package ui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// propMark is the two characters that the name of thing n begins with, and that no
// other has. Names are cut in the middle or at the end, so they show whenever it does.
func propMark(n int) string { return fmt.Sprintf("%c%d", 'A'+n/10, n%10) }

// propCrowd is so many agents in up to three sessions.
func propCrowd(r *rand.Rand, n int) []domain.WindowInfo {
	var out []domain.WindowInfo
	session := 1
	for i := range n {
		if session < 3 && r.IntN(4) == 0 {
			session++
		}
		a := agentIn(domain.SessionID(session), fmt.Sprint("s", session), domain.WindowID(i+1), domain.PaneID(i+1), propAgent(r))
		a.Label = heard.Outside(propMark(i) + propText(r, 40))
		a.Agent.Branch = heard.Outside(propText(r, 20))
		if r.IntN(2) == 0 {
			a.Agent.About = heard.Outside(propText(r, 60))
		}
		out = append(out, a)
	}
	return out
}

// propList is what the tests below ask of a list: which thing, by its place, each
// row of the screen leads to, the place of the selected one, and its lines.
type propList struct {
	rows     map[int]int
	selected int
	n        int
	lines    []string
	box      domain.Rect
}

var propLists = map[string]func(t *testing.T, r *rand.Rand, w, h int) (*client, func() propList){
	"agents": func(t *testing.T, r *rand.Rand, w, h int) (*client, func() propList) {
		c, _ := asking(t, w, h)
		c.m.agents = propCrowd(r, r.IntN(16))
		o := newAgentList(&c.m)
		c.m.openOverlay(o)
		return c, func() propList {
			v := o.layout(c.m)
			out := propList{rows: map[int]int{}, n: len(v.items), lines: v.lines, box: v.box}
			for y, i := range v.rows {
				out.rows[y] = int(v.items[i].Pane) - 1
			}
			if len(v.items) > 0 {
				out.selected = int(v.items[o.index(v.items)].Pane) - 1
			}
			return out
		}
	},
	"zoomed out": func(t *testing.T, r *rand.Rand, w, h int) (*client, func() propList) {
		c, _ := asking(t, w, h)
		c.m.agents = propCrowd(r, r.IntN(16))
		c.m.snap.Session, c.m.snap.Windows = 9, nil
		o := &zoomedOut{}
		c.m.openOverlay(o)
		return c, func() propList {
			v := o.layout(c.m)
			out := propList{rows: map[int]int{}, n: len(v.agents), lines: v.lines, box: domain.Rect{W: c.m.width, H: len(v.lines)}}
			for y, i := range v.rows {
				out.rows[y] = int(v.agents[i].Pane) - 1
			}
			if len(v.agents) > 0 {
				out.selected = int(o.selected.pane) - 1
			}
			return out
		}
	},
	"the past": func(t *testing.T, r *rand.Rand, w, h int) (*client, func() propList) {
		var agents []domain.PastAgent
		for i, a := range propCrowd(r, r.IntN(12)) {
			p := did(domain.WindowID(i+1), a.Label.ForUser(), r.IntN(60), works, 60+r.IntN(30), asksThis, 95, rests)
			p.Session, p.SessionName = a.Session, a.SessionName
			agents = append(agents, p)
		}
		c := pastClient(t, w, h, agents...)
		o := c.m.overlay.(*pastPage)
		return c, func() propList {
			v := o.layout(c.m)
			out := propList{rows: map[int]int{}, n: len(v.rows), box: domain.Rect{W: c.m.width, H: len(v.lines)}}
			for y, l := range v.lines {
				out.lines = append(out.lines, l.text)
				if l.row >= 0 {
					out.rows[y] = int(v.rows[l.row].Pane) - 1
				}
			}
			if len(v.rows) > 0 {
				out.selected = int(o.selected.pane) - 1
			}
			return out
		}
	},
	"jobs": func(t *testing.T, r *rand.Rand, w, h int) (*client, func() propList) {
		c, _ := asking(t, w, h)
		n := 0
		for j := range 1 + r.IntN(3) {
			job := domain.Job{ID: domain.JobID(j + 1), Name: fmt.Sprint("job", j)}
			for range 1 + r.IntN(5) {
				n++
				job.Tasks = append(job.Tasks, domain.Task{
					ID: domain.TaskID(n), Name: propMark(n-1) + propText(r, 30), Prompt: "do it", Report: heard.Outside(propText(r, 30)),
					State: []domain.TaskState{domain.TaskWaiting, domain.TaskWorking, domain.TaskDone, domain.TaskStuck}[r.IntN(4)],
					Agent: domain.Party{Name: heard.Outside("x" + propText(r, 20))}, Since: c.m.now(), Given: c.m.now().Add(time.Duration(n)),
				})
			}
			c.m.jobs = append(c.m.jobs, job)
		}
		o := newJobList(&c.m)
		c.m.openOverlay(o)
		return c, func() propList {
			v := o.layout(c.m)
			out := propList{rows: map[int]int{}, n: len(v.tasks), lines: v.lines, box: v.box}
			for y, i := range v.rows {
				out.rows[y] = int(v.tasks[i].ID) - 1
			}
			out.selected = int(v.tasks[o.index(v.tasks)].ID) - 1
			return out
		}
	},
	"machines": func(t *testing.T, r *rand.Rand, w, h int) (*client, func() propList) {
		var names []string
		for i := range r.IntN(12) {
			names = append(names, propMark(i)+propText(r, 20))
		}
		f := newFleet(t, names...)
		for _, name := range names {
			if state := []MachineState{MachineAway, MachineStuck, MachineNeedsLogin, MachineConnecting}[r.IntN(4)]; r.IntN(2) == 0 {
				f.set(name, state, nil)
			}
		}
		f.send(tea.WindowSizeMsg{Width: w, Height: h})
		f.m.openMachineList()
		o := f.m.overlay.(*machineList)
		return f.client, func() propList {
			v := o.layout(f.m)
			place := map[string]int{"": len(names), addMachine: len(names) + 1}
			for i, name := range names {
				place[name] = i
			}
			out := propList{rows: map[int]int{}, n: len(names) + 2, lines: v.lines, box: v.box, selected: place[o.selected]}
			for y, id := range v.rows {
				out.rows[y] = place[id]
			}
			return out
		}
	},
}

// Whatever is in a list and however small the screen, its box is on the screen, its
// lines are as wide as that, the selected one shows, and a click on a row goes to
// what is drawn there.
func TestPropertyAClickOnAListIsOnWhatIsDrawnThere(t *testing.T) {
	t.Parallel()
	for name, open := range propLists {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fails, n := propFails{t: t}, 0
			for seed := range uint64(25) {
				r := rand.New(rand.NewPCG(seed, 11))
				w, h := minOverlayWidth+r.IntN(140), 1+r.IntN(45)
				c, look := open(t, r, w, h)
				for step := range 12 {
					n++
					canvas, _ := c.m.paint()
					v := look()
					about := func() string {
						return fmt.Sprintf("seed %d, step %d, %dx%d", seed, step, c.m.width, c.m.height)
					}
					if len(v.lines) != v.box.H || v.box.X < 0 || v.box.Y < 0 || v.box.Right() > c.m.width || v.box.Bottom() > c.m.height {
						fails.add("%s: %d lines in %+v:\n%s", about(), len(v.lines), v.box, c.text())
					}
					for _, l := range v.lines {
						if ansi.StringWidth(l) != v.box.W {
							fails.add("%s: a line is %d wide, not %d: %q", about(), ansi.StringWidth(l), v.box.W, ansi.Strip(l))
							break
						}
					}
					// A narrower one has no room for the two characters.
					named := c.m.width >= 24
					// The first of these can have its name above the rows that show.
					first := name == "jobs" || name == "the past"
					shows, last := v.n == 0, -1
					for y := range c.m.height {
						i, ok := v.rows[y]
						if ok && i != last && named && !first && !strings.Contains(row(canvas, y), propMark(i)) && !(name == "machines" && i >= v.n-2) {
							fails.add("%s: row %d leads to %s and says %q", about(), y, propMark(i), row(canvas, y))
						}
						if last = -1; ok {
							last, first = i, false
							shows = shows || i == v.selected
						}
					}
					if !shows {
						fails.add("%s: the selected one, %s, does not show:\n%s", about(), propMark(v.selected), c.text())
					}
					switch r.IntN(5) {
					case 0:
						c.send(tea.WindowSizeMsg{Width: minOverlayWidth + r.IntN(140), Height: 1 + r.IntN(45)})
					case 1:
						c.typed("k")
					default:
						c.typed("j")
					}
				}
			}
			fails.done(n)
		})
	}
}
