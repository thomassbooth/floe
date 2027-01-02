package store

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// Jobs is the file with the jobs that agents were given. It is not safe for
// concurrent use.
type Jobs struct {
	kept
	// outputs is the folder with what the checks of jobs printed, a file for each run.
	outputs string
	now     func() time.Time
	// sandboxed are the names of jobs that were ever in a sandbox: what Load read, and
	// what Save writes.
	sandboxed []string
}

// NewJobs returns the jobs file that goes with the sessions file at path,
// without reading it.
func NewJobs(sessions string) *Jobs {
	return &Jobs{kept: kept{path: filepath.Join(filepath.Dir(sessions), "jobs.json"), what: "jobs"}, outputs: OutputsDir(sessions), now: time.Now}
}

// OutputsDir is the folder, beside the sessions file at a path, that has a file for each
// run of a check of a job, with what it printed. Whoever runs the checks writes them, and
// the files of runs that no job names any more go when the jobs are saved.
func OutputsDir(sessions string) string { return filepath.Join(filepath.Dir(sessions), "checks") }

// ScratchDir is the folder, beside the sessions file at a path, for the checkouts that
// floe makes for the reviews of tasks. All in it is floe's to remove.
func ScratchDir(sessions string) string { return filepath.Join(filepath.Dir(sessions), "reviews") }

// outputGrace is how long a file of what a check printed stays that no saved job names.
// A run is over before the job knows of it, and one from before a job's work is over
// before there is the job.
const outputGrace = 24 * time.Hour

// sweep removes what checks printed in runs that none of the jobs names any more, as they
// ran again since or their job was dropped. It leaves alone what it cannot tell is such a
// file, and what it cannot remove stays until the next time.
func (f *Jobs) sweep(jobs []domain.Job) {
	entries, err := os.ReadDir(f.outputs)
	if err != nil {
		return
	}
	named := make(map[string]bool)
	name := func(runs ...domain.CheckRun) {
		for _, r := range runs {
			if filepath.Dir(r.Output) == f.outputs {
				named[filepath.Base(r.Output)] = true
			}
		}
	}
	for _, j := range jobs {
		for _, c := range j.Criteria {
			name(c.Trial, c.Run)
		}
		for _, t := range j.Tasks {
			name(t.Run)
			for _, f := range t.Reviews.Findings {
				name(f.Run)
			}
		}
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || filepath.Ext(e.Name()) != ".log" || named[e.Name()] || f.now().Sub(info.ModTime()) < outputGrace {
			continue
		}
		_ = os.Remove(filepath.Join(f.outputs, e.Name()))
	}
}

// jobsVersion is that of the file of jobs. In version 1 what is a task now was a
// job, and which of them belonged together was not saved. In version 2 a job had one
// check at most, and no criteria.
const jobsVersion = 3

type (
	jobsData struct {
		Version int       `json:"version"`
		Jobs    []fileJob `json:"jobs"`
		// Sandboxed are the names of jobs that were ever in a sandbox, those that are gone
		// included. It is missing in files from before jobs could be.
		Sandboxed []string `json:"sandboxed,omitempty"`
	}
	fileJob struct {
		ID   int    `json:"id"`
		Name string `json:"name,omitempty"`
		Goal string `json:"goal,omitempty"`
		// Leader is missing for a job without one.
		Leader *fileParty `json:"leader,omitempty"`
		// State is "paused", for the reason Paused, or missing for a job that runs, as it is in
		// files from before a job could be paused. Since is when it was last paused or resumed.
		State    string          `json:"state,omitempty"`
		Paused   string          `json:"paused,omitempty"`
		Since    time.Time       `json:"since,omitzero"`
		Criteria []fileCriterion `json:"criteria,omitempty"`
		// Check, CheckState and Failure are only read, from version 2.
		Check      string       `json:"check,omitempty"`
		CheckState string       `json:"check_state,omitempty"`
		Failure    *fileFailure `json:"check_failure,omitempty"`
		// Told is missing in files from before it was saved. A job that was over counts as told then.
		Told *bool  `json:"told,omitempty"`
		Dir  string `json:"dir,omitempty"`
		// Sandbox is set for a job that is in a sandbox, for good.
		Sandbox bool     `json:"sandbox,omitempty"`
		Frozen  []string `json:"frozen,omitempty"`
		// Decisions are what was settled before the work.
		Decisions []string `json:"decisions,omitempty"`
		// SetBy is missing for a job that has none of the three, and for one from before it was saved.
		SetBy *fileAuthors `json:"set_by,omitempty"`
		// Bases are the commits that tasks which were dropped began from, by worktree.
		Bases []fileBase `json:"bases,omitempty"`
		// Answers are the questions that an agent answered in place of the user, and
		// AnswersLost how many older ones were not kept.
		Answers     []fileAnswered `json:"answers,omitempty"`
		AnswersLost int            `json:"answers_lost,omitempty"`
		// Dropped are its tasks that were dropped, with what floe had found of each.
		Dropped     []fileDropped `json:"dropped,omitempty"`
		DroppedLost int           `json:"dropped_lost,omitempty"`
		// Begun, Planned, Crew and Regiven are what floe counts of a job with a name. They
		// are missing in files from before it did, and such a job counts from what it has.
		Begun   time.Time   `json:"begun,omitzero"`
		Planned int         `json:"planned,omitempty"`
		Crew    []fileParty `json:"crew,omitempty"`
		Regiven int         `json:"regiven,omitempty"`
		Tasks   []fileTask  `json:"tasks"`
	}
	// fileAnswered has Did for what an agent did for a task that was stuck, which is
	// "gave again", "dropped" or "applied", with why its agent said that it was, and no
	// Items then.
	fileAnswered struct {
		At      time.Time          `json:"at"`
		Task    string             `json:"task"`
		Asker   string             `json:"asker"`
		By      string             `json:"by"`
		Items   []fileAnsweredItem `json:"items"`
		Did     string             `json:"did,omitempty"`
		Added   []string           `json:"added,omitempty"`
		Changed []string           `json:"changed,omitempty"`
		Stuck   string             `json:"stuck,omitempty"`
		StuckAt time.Time          `json:"stuck_at,omitzero"`
	}
	fileAnsweredItem struct {
		Text    string   `json:"text"`
		Options []string `json:"options,omitempty"`
		More    int      `json:"more,omitempty"`
		Answer  string   `json:"answer"`
	}
	fileFreeze struct {
		Job   string   `json:"job"`
		Globs []string `json:"globs"`
	}
	// fileLooked is missing for a task that floe never looked at.
	fileLooked struct {
		At      time.Time    `json:"at"`
		Changed int          `json:"changed"`
		Clean   bool         `json:"clean,omitempty"`
		Frozen  []string     `json:"frozen,omitempty"`
		Others  []fileFreeze `json:"others,omitempty"`
	}
	// fileBreaches is missing if floe never found one.
	fileBreaches struct {
		Frozen  int `json:"frozen,omitempty"`
		Others  int `json:"others,omitempty"`
		Touches int `json:"touches,omitempty"`
		Links   int `json:"links,omitempty"`
	}
	fileDropped struct {
		At    time.Time `json:"at"`
		Name  string    `json:"name"`
		State string    `json:"state"`
		Tries int       `json:"tries,omitempty"`
		// NeverBegan is missing for one that had begun, and in files from before it was saved.
		NeverBegan bool          `json:"never_began,omitempty"`
		Sandbox    bool          `json:"sandbox,omitempty"`
		Breaches   *fileBreaches `json:"breaches,omitempty"`
		Reviews    *fileReviews  `json:"reviews,omitempty"`
	}
	// fileRun is missing for a check of which no run is kept. Code is that of one that
	// exited, and How says how one ended that did not.
	fileRun struct {
		Ended   time.Time `json:"ended"`
		TookMS  int64     `json:"took_ms"`
		Exited  bool      `json:"exited,omitempty"`
		Code    int       `json:"code,omitempty"`
		How     string    `json:"how,omitempty"`
		Output  string    `json:"output,omitempty"`
		Printed int64     `json:"printed,omitempty"`
		Cut     bool      `json:"cut,omitempty"`
		Sandbox bool      `json:"sandbox,omitempty"`
	}
	fileBase struct {
		Worktree string `json:"worktree"`
		Dir      string `json:"dir,omitempty"`
		Base     string `json:"base"`
	}
	// fileAuthors says who last set each, "user" or "agent".
	fileAuthors struct {
		Criteria  string `json:"criteria,omitempty"`
		Frozen    string `json:"frozen,omitempty"`
		Decisions string `json:"decisions,omitempty"`
	}
	fileTask struct {
		ID     int             `json:"id"`
		Name   string          `json:"name"`
		Prompt string          `json:"prompt"`
		State  string          `json:"state"`
		Agent  fileParty       `json:"agent"`
		After  []domain.TaskID `json:"after,omitempty"`
		Since  time.Time       `json:"since"`
		Given  time.Time       `json:"given,omitzero"`
		Begun  time.Time       `json:"begun,omitzero"`
		Report string          `json:"report,omitempty"`
		// Unheard is set for one that ended and whose leader has yet to be told. It is missing in
		// files from before it was saved, whose leaders are told nothing. Revivals is as in
		// domain.Task.
		Unheard  bool `json:"unheard,omitempty"`
		Revivals int  `json:"revivals,omitempty"`
		// The rest are of a task from a job file. Retry is missing if that left it out.
		Filed   string   `json:"filed,omitempty"`
		Command []string `json:"command,omitempty"`
		// CommandArgs is Command with its program found.
		CommandArgs []string `json:"command_args,omitempty"`
		Worktree    string   `json:"worktree,omitempty"`
		Dir         string   `json:"dir,omitempty"`
		// Boxed is set if its check runs in a sandbox, and Inside if it was given from one.
		Boxed   bool         `json:"in_sandbox,omitempty"`
		Inside  bool         `json:"from_inside,omitempty"`
		Check   string       `json:"check,omitempty"`
		Retry   *int         `json:"retry,omitempty"`
		Tries   int          `json:"tries,omitempty"`
		Failure *fileFailure `json:"check_failure,omitempty"`
		Touches []string     `json:"touches,omitempty"`
		// Base is the commit that its worktree was at when it began.
		Base string `json:"base,omitempty"`
		// First is the commit that the work in its worktree began from, if a task before it did.
		First string `json:"first,omitempty"`
		// Tip is the commit that its branch was at when floe found it done.
		Tip string `json:"tip,omitempty"`
		// Sandbox is the one that the report comes from, or 0. It only means something to a
		// server that has the same windows.
		Sandbox int `json:"sandbox,omitempty"`
		// Run is the last run of its check, and Looked what floe found when it last
		// looked at what the task changed.
		Run      *fileRun      `json:"check_run,omitempty"`
		Looked   *fileLooked   `json:"looked,omitempty"`
		Breaches *fileBreaches `json:"breaches,omitempty"`
		// GivenAgain, EarlierTries and EarlierNeverBegan are of the tasks that it took the
		// place of. The last is missing in files from before it was saved.
		GivenAgain        int  `json:"given_again,omitempty"`
		EarlierTries      int  `json:"earlier_tries,omitempty"`
		EarlierNeverBegan bool `json:"earlier_never_began,omitempty"`
		// Review is the command of its reviewer as the job file has it, and ReviewArgs that
		// with its program found. Reviewer is the window of one that was at work when this
		// was saved, and Reviews what came of the reviews that ended.
		// Committed, Left, LeftMore and ReviewBegan are as in domain.Task.
		Committed   bool         `json:"committed,omitempty"`
		Left        []string     `json:"check_left,omitempty"`
		LeftMore    int          `json:"check_left_more,omitempty"`
		ReviewBegan *time.Time   `json:"review_began,omitempty"`
		Review      []string     `json:"review,omitempty"`
		ReviewArgs  []string     `json:"review_args,omitempty"`
		Reviewer    *fileParty   `json:"reviewer,omitempty"`
		Reviews     *fileReviews `json:"reviews,omitempty"`
		// Finder is the window of the reviewer that waited to confirm a finding of its own.
		Finder *fileParty `json:"finder,omitempty"`
	}
	// fileReviews has the outcome of the last review as "passed", "found", "waived" or
	// "missed", or none if no review has ended.
	fileReviews struct {
		Rounds    int           `json:"rounds,omitempty"`
		Outcome   string        `json:"outcome,omitempty"`
		At        *time.Time    `json:"at,omitempty"`
		Commit    string        `json:"commit,omitempty"`
		Why       string        `json:"why,omitempty"`
		Counted   int           `json:"counted,omitempty"`
		Dismissed int           `json:"dismissed,omitempty"`
		Findings  []fileFinding `json:"findings,omitempty"`
		Refused   int           `json:"refused,omitempty"`
		Refusals  []fileRefusal `json:"refusals,omitempty"`
	}
	// fileFinding is without Paths and Fate in files from before floe kept them.
	fileFinding struct {
		Problem string    `json:"problem"`
		Command string    `json:"command"`
		Commit  string    `json:"commit,omitempty"`
		Run     *fileRun  `json:"run,omitempty"`
		Output  string    `json:"output,omitempty"`
		Paths   []string  `json:"paths,omitempty"`
		Fate    *fileFate `json:"fate,omitempty"`
	}
	// fileFate has How as "passed later", "passed as it was" or "never passed", or none for a
	// finding that no review has settled.
	fileFate struct {
		How     string    `json:"how,omitempty"`
		Commit  string    `json:"commit,omitempty"`
		At      time.Time `json:"at,omitzero"`
		Same    bool      `json:"same,omitempty"`
		Regiven int       `json:"regiven,omitempty"`
		ByUser  bool      `json:"by_user,omitempty"`
		Stuck   bool      `json:"stuck,omitempty"`
	}
	fileRefusal struct {
		Problem string    `json:"problem"`
		Paths   []string  `json:"paths"`
		Commit  string    `json:"commit,omitempty"`
		At      time.Time `json:"at"`
	}
	fileCriterion struct {
		Name   string `json:"name,omitempty"`
		Says   string `json:"says,omitempty"`
		Check  string `json:"check,omitempty"`
		Before string `json:"before,omitempty"`
		// CheckState is missing for a check that is still to run, or that no floe ran.
		CheckState string       `json:"check_state,omitempty"`
		Failure    *fileFailure `json:"check_failure,omitempty"`
		// Trial is the run before the work, and Run the last one after it.
		Trial *fileRun `json:"trial,omitempty"`
		Run   *fileRun `json:"check_run,omitempty"`
	}
	// fileFailure is missing for a check that did not fail.
	fileFailure struct {
		How    string `json:"how"`
		Output string `json:"output,omitempty"`
		// Sandbox is as in fileTask, for Output.
		Sandbox int  `json:"sandbox,omitempty"`
		Scope   bool `json:"scope,omitempty"`
		Review  bool `json:"review,omitempty"`
	}
	// fileParty has no session or window once that has closed.
	fileParty struct {
		// Sandbox is as in fileTask, for Name.
		Sandbox int    `json:"sandbox,omitempty"`
		Name    string `json:"name"`
		Session string `json:"session,omitempty"`
		Window  int    `json:"window,omitempty"`
	}
)

var checkStates = map[domain.CheckState]string{
	domain.CheckRunning: "running", domain.CheckFailed: "failed", domain.CheckOver: "over",
}

func parseCheckState(s string) (domain.CheckState, error) {
	if s == "" {
		return domain.CheckDue, nil
	}
	for state, name := range checkStates {
		if name == s {
			return state, nil
		}
	}
	return 0, fmt.Errorf("unknown check state %q", s)
}

func toFileFailure(f domain.CheckFailure) *fileFailure {
	if !f.Failed() {
		return nil
	}
	output, from := f.Output.ForFile()
	return &fileFailure{How: f.How, Output: output, Sandbox: int(from), Scope: f.Scope, Review: f.Review}
}

func (f *fileFailure) domain() domain.CheckFailure {
	if f == nil {
		return domain.CheckFailure{}
	}
	return domain.CheckFailure{How: f.How, Output: heard.From(heard.Sandbox(f.Sandbox), f.Output), Scope: f.Scope, Review: f.Review}
}

var reviewOutcomes = map[domain.ReviewOutcome]string{
	domain.ReviewPassed: "passed", domain.ReviewFound: "found", domain.ReviewWaived: "waived", domain.ReviewMissed: "missed",
}

var settlings = map[domain.Settling]string{
	domain.PassedLater: "passed later", domain.PassedAsItWas: "passed as it was", domain.NeverPassed: "never passed",
}

var jobStates = map[domain.JobState]string{domain.JobPaused: "paused"}

var decisions = map[domain.Decision]string{
	domain.GaveAgain: "gave again", domain.DroppedIt: "dropped", domain.AppliedFile: "applied",
}

// named is the key of a value among the names that a file has for them.
func named[K comparable](names map[K]string, name, what string) (K, error) {
	var none K
	if name == "" {
		return none, nil
	}
	for k, n := range names {
		if n == name {
			return k, nil
		}
	}
	return none, fmt.Errorf("unknown %s %q", what, name)
}

func toFileFate(f domain.Fate) *fileFate {
	if f == (domain.Fate{}) {
		return nil
	}
	return &fileFate{How: settlings[f.How], Commit: f.Commit, At: f.At, Same: f.Same, Regiven: f.Regiven, ByUser: f.ByUser, Stuck: f.Stuck}
}

func (f *fileFate) domain() (domain.Fate, error) {
	if f == nil {
		return domain.Fate{}, nil
	}
	how, err := named(settlings, f.How, "fate of a finding")
	return domain.Fate{How: how, Commit: f.Commit, At: f.At, Same: f.Same, Regiven: f.Regiven, ByUser: f.ByUser, Stuck: f.Stuck}, err
}

func toFileAnswered(a domain.Answered) fileAnswered {
	out := fileAnswered{At: a.At, Task: a.Task, Asker: a.Asker, By: a.By, Did: decisions[a.Decided.How], Added: a.Decided.Added, Changed: a.Decided.Changed, Stuck: a.Stuck, StuckAt: a.StuckAt}
	for _, it := range a.Items {
		out.Items = append(out.Items, fileAnsweredItem(it))
	}
	return out
}

func (a fileAnswered) domain() (domain.Answered, error) {
	did, err := named(decisions, a.Did, "decision for a task")
	out := domain.Answered{At: a.At, Task: a.Task, Asker: a.Asker, By: a.By, Decided: domain.Decided{How: did, Added: a.Added, Changed: a.Changed}, Stuck: a.Stuck, StuckAt: a.StuckAt}
	for _, it := range a.Items {
		out.Items = append(out.Items, domain.AnsweredItem(it))
	}
	return out, err
}

func toFileReviews(r domain.Reviews) *fileReviews {
	if r.Rounds == 0 && r.Outcome == domain.ReviewOpen {
		return nil
	}
	out := &fileReviews{Rounds: r.Rounds, Outcome: reviewOutcomes[r.Outcome], Commit: r.Commit, Why: r.Why, Counted: r.Counted, Dismissed: r.Dismissed, Refused: r.Refused}
	if !r.At.IsZero() {
		out.At = &r.At
	}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, fileFinding{Problem: f.Problem, Command: f.Command, Commit: f.Commit, Run: toFileRun(f.Run), Output: f.Output, Paths: f.Paths, Fate: toFileFate(f.Fate)})
	}
	for _, f := range r.Refusals {
		out.Refusals = append(out.Refusals, fileRefusal(f))
	}
	return out
}

func (r *fileReviews) domain() (domain.Reviews, error) {
	if r == nil {
		return domain.Reviews{}, nil
	}
	out := domain.Reviews{Rounds: r.Rounds, Commit: r.Commit, Why: r.Why, Counted: r.Counted, Dismissed: r.Dismissed, Refused: r.Refused}
	if r.At != nil {
		out.At = *r.At
	}
	for outcome, name := range reviewOutcomes {
		if name == r.Outcome {
			out.Outcome = outcome
		}
	}
	if r.Outcome != "" && out.Outcome == domain.ReviewOpen {
		return domain.Reviews{}, fmt.Errorf("unknown outcome of a review %q", r.Outcome)
	}
	for _, f := range r.Findings {
		fate, err := f.Fate.domain()
		if err != nil {
			return domain.Reviews{}, err
		}
		out.Findings = append(out.Findings, domain.Finding{Problem: f.Problem, Command: f.Command, Commit: f.Commit, Run: f.Run.domain(), Output: f.Output, Paths: f.Paths, Fate: fate})
	}
	for _, f := range r.Refusals {
		out.Refusals = append(out.Refusals, domain.Refusal(f))
	}
	return out, nil
}

func toFileLooked(l domain.Looked) *fileLooked {
	if l.At.IsZero() {
		return nil
	}
	out := &fileLooked{At: l.At, Changed: l.Changed, Clean: l.Clean, Frozen: l.Frozen}
	for _, o := range l.Others {
		out.Others = append(out.Others, fileFreeze(o))
	}
	return out
}

func (l *fileLooked) domain() domain.Looked {
	if l == nil {
		return domain.Looked{}
	}
	out := domain.Looked{At: l.At, Changed: l.Changed, Clean: l.Clean, Frozen: l.Frozen}
	for _, o := range l.Others {
		out.Others = append(out.Others, domain.Freeze(o))
	}
	return out
}

func toFileBreaches(b domain.Breaches) *fileBreaches {
	if b == (domain.Breaches{}) {
		return nil
	}
	return (*fileBreaches)(&b)
}

func (b *fileBreaches) domain() domain.Breaches {
	if b == nil {
		return domain.Breaches{}
	}
	return domain.Breaches(*b)
}

func toFileRun(r domain.CheckRun) *fileRun {
	if !r.Known() {
		return nil
	}
	return &fileRun{
		Ended: r.Ended, TookMS: r.Took.Milliseconds(), Exited: r.Exited, Code: r.Code, How: r.How,
		Output: r.Output, Printed: r.Printed, Cut: r.Cut, Sandbox: r.Sandbox,
	}
}

func (r *fileRun) domain() domain.CheckRun {
	if r == nil {
		return domain.CheckRun{}
	}
	return domain.CheckRun{
		Ended: r.Ended, Took: time.Duration(r.TookMS) * time.Millisecond, Exited: r.Exited, Code: r.Code, How: r.How,
		Output: r.Output, Printed: r.Printed, Cut: r.Cut, Sandbox: r.Sandbox,
	}
}

func toFileParty(p domain.Party) fileParty {
	name, from := p.Name.ForFile()
	if p.Pane == 0 {
		return fileParty{Name: name, Sandbox: int(from)}
	}
	return fileParty{Name: name, Sandbox: int(from), Session: p.Session, Window: int(p.Window)}
}

func (p fileParty) domain() domain.Party {
	return domain.Party{Name: heard.From(heard.Sandbox(p.Sandbox), p.Name), Session: p.Session, Window: domain.WindowID(p.Window)}
}

func toFileAuthors(a domain.Authors) *fileAuthors {
	if a == (domain.Authors{}) {
		return nil
	}
	return &fileAuthors{Criteria: a.Criteria.String(), Frozen: a.Frozen.String(), Decisions: a.Decisions.String()}
}

func (a *fileAuthors) domain() (domain.Authors, error) {
	if a == nil {
		return domain.Authors{}, nil
	}
	var out domain.Authors
	into := []*domain.Author{&out.Criteria, &out.Frozen, &out.Decisions}
	for i, name := range []string{a.Criteria, a.Frozen, a.Decisions} {
		by, ok := domain.ParseAuthor(name)
		if !ok {
			return domain.Authors{}, fmt.Errorf("unknown author %q", name)
		}
		*into[i] = by
	}
	return out, nil
}

// toFileLeader is nil for the user.
func toFileLeader(p domain.Party) *fileParty {
	if p.IsUser() {
		return nil
	}
	leader := toFileParty(p)
	return &leader
}

func (p *fileParty) leader() domain.Party {
	if p == nil {
		return domain.Party{}
	}
	return p.domain()
}

func (t fileTask) domain() (domain.Task, error) {
	state, err := domain.ParseTaskState(t.State)
	var retry domain.Retry
	if t.Retry != nil {
		retry = domain.Retry{Set: true, Times: *t.Retry}
	}
	out := domain.Task{
		ID: domain.TaskID(t.ID), Name: t.Name, Prompt: t.Prompt, State: state,
		Agent: t.Agent.domain(), After: t.After,
		Since: t.Since, Given: t.Given, Begun: t.Begun, Report: heard.From(heard.Sandbox(t.Sandbox), t.Report),
		Filed: t.Filed, Command: t.Command, CommandArgs: t.CommandArgs, Worktree: t.Worktree, Dir: t.Dir, Sandbox: t.Boxed, Inside: t.Inside, Check: t.Check, Retry: retry,
		Revivals: t.Revivals,
		Tries:    t.Tries, Failure: t.Failure.domain(), Touches: t.Touches, Base: t.Base, First: t.First, Tip: t.Tip,
		Run: t.Run.domain(), Looked: t.Looked.domain(), Breaches: t.Breaches.domain(),
		Past:   domain.Past{Times: t.GivenAgain, Tries: t.EarlierTries, NeverBegan: t.EarlierNeverBegan},
		Review: t.Review, ReviewArgs: t.ReviewArgs, Committed: t.Committed, Left: t.Left, LeftMore: t.LeftMore,
	}
	out.Heard = out.Ended() && !t.Unheard
	if t.ReviewBegan != nil {
		out.ReviewBegan = *t.ReviewBegan
	}
	if t.Reviewer != nil {
		out.Round.Reviewer = t.Reviewer.domain()
	}
	if t.Finder != nil {
		out.Finder = t.Finder.domain()
	}
	reviews, reviewsErr := t.Reviews.domain()
	out.Reviews, err = reviews, cmp.Or(err, reviewsErr)
	return out, err
}

// Load reads the saved jobs. A missing file means there were none.
func (f *Jobs) Load() ([]domain.Job, error) {
	var out []domain.Job
	_, err := f.load(func(raw []byte) (err error) {
		if out, err = DecodeJobs(raw); err != nil {
			return err
		}
		var d struct {
			Sandboxed []string `json:"sandboxed"`
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			return err
		}
		f.sandboxed = d.Sandboxed
		return nil
	})
	return out, err
}

// Sandboxed returns the names, as Load read them, of the jobs that were ever in a sandbox.
func (f *Jobs) Sandboxed() []string { return f.sandboxed }

// KeepSandboxed has Save write those names from now on.
func (f *Jobs) KeepSandboxed(names []string) { f.sandboxed = names }

// DecodeJobs reads what EncodeJobs, or Save, wrote.
func DecodeJobs(raw []byte) ([]domain.Job, error) {
	var d struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	switch d.Version {
	case 1:
		return parseJobsV1(raw)
	case 2, jobsVersion:
		return parseJobs(raw)
	}
	return nil, fmt.Errorf("unknown version %d", d.Version)
}

func parseJobs(raw []byte) ([]domain.Job, error) {
	var d jobsData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	jobs := make([]domain.Job, len(d.Jobs))
	for i, j := range d.Jobs {
		if j.Check != "" && len(j.Criteria) == 0 {
			j.Criteria = []fileCriterion{{Check: j.Check, CheckState: j.CheckState, Failure: j.Failure}}
		}
		jobs[i] = domain.Job{
			ID: domain.JobID(j.ID), Name: j.Name, Goal: j.Goal, Leader: j.Leader.leader(), Dir: j.Dir, Sandbox: j.Sandbox,
			Told: j.Told == nil || *j.Told, Frozen: j.Frozen, Decisions: j.Decisions, AnswersLost: j.AnswersLost, DroppedLost: j.DroppedLost,
			Begun: j.Begun, Planned: j.Planned, Regiven: j.Regiven, Since: j.Since, Why: j.Paused,
		}
		for _, p := range j.Crew {
			jobs[i].Crew = append(jobs[i].Crew, p.domain())
		}
		for _, dr := range j.Dropped {
			state, err := domain.ParseTaskState(dr.State)
			if err != nil {
				return nil, err
			}
			reviews, err := dr.Reviews.domain()
			if err != nil {
				return nil, err
			}
			jobs[i].Dropped = append(jobs[i].Dropped, domain.Dropped{At: dr.At, Name: dr.Name, State: state, Tries: dr.Tries, NeverBegan: dr.NeverBegan, Sandbox: dr.Sandbox, Breaches: dr.Breaches.domain(), Reviews: reviews})
		}
		for _, a := range j.Answers {
			answered, err := a.domain()
			if err != nil {
				return nil, err
			}
			jobs[i].Answers = append(jobs[i].Answers, answered)
		}
		var err error
		if jobs[i].State, err = named(jobStates, j.State, "state of a job"); err != nil {
			return nil, err
		}
		if jobs[i].Authors, err = j.SetBy.domain(); err != nil {
			return nil, err
		}
		for _, b := range j.Bases {
			jobs[i].Bases = append(jobs[i].Bases, domain.TreeBase(b))
		}
		for _, c := range j.Criteria {
			state, err := parseCheckState(c.CheckState)
			if err != nil {
				return nil, err
			}
			before, ok := domain.ParseBefore(c.Before)
			if !ok && c.Before != "" {
				return nil, fmt.Errorf("unknown before %q", c.Before)
			}
			jobs[i].Criteria = append(jobs[i].Criteria, domain.Criterion{
				CriterionSpec: domain.CriterionSpec{Name: c.Name, Says: c.Says, Check: c.Check, Before: before},
				State:         state, Failure: c.Failure.domain(), Trial: c.Trial.domain(), Run: c.Run.domain(),
			})
		}
		for _, t := range j.Tasks {
			task, err := t.domain()
			if err != nil {
				return nil, err
			}
			task.Job = jobs[i].ID
			jobs[i].Tasks = append(jobs[i].Tasks, task)
		}
	}
	return jobs, nil
}

// Save replaces the saved jobs.
func (f *Jobs) Save(jobs []domain.Job) error {
	d := toJobsData(jobs)
	d.Sandboxed = f.sandboxed
	if err := f.save(d); err != nil {
		return err
	}
	f.sweep(jobs)
	return nil
}

// EncodeJobs returns what Save would write.
func EncodeJobs(jobs []domain.Job) ([]byte, error) { return json.Marshal(toJobsData(jobs)) }

func toJobsData(jobs []domain.Job) jobsData {
	d := jobsData{Version: jobsVersion, Jobs: make([]fileJob, len(jobs))}
	for i, j := range jobs {
		d.Jobs[i] = fileJob{
			ID: int(j.ID), Name: j.Name, Goal: j.Goal, Leader: toFileLeader(j.Leader), Dir: j.Dir, Sandbox: j.Sandbox, Tasks: make([]fileTask, len(j.Tasks)),
			Told: &jobs[i].Told, Frozen: j.Frozen, Decisions: j.Decisions, SetBy: toFileAuthors(j.Authors), AnswersLost: j.AnswersLost, DroppedLost: j.DroppedLost,
			Begun: j.Begun, Planned: j.Planned, Regiven: j.Regiven, Since: j.Since, State: jobStates[j.State], Paused: j.Why,
		}
		for _, p := range j.Crew {
			d.Jobs[i].Crew = append(d.Jobs[i].Crew, toFileParty(p))
		}
		for _, dr := range j.Dropped {
			d.Jobs[i].Dropped = append(d.Jobs[i].Dropped, fileDropped{At: dr.At, Name: dr.Name, State: dr.State.String(), Tries: dr.Tries, NeverBegan: dr.NeverBegan, Sandbox: dr.Sandbox, Breaches: toFileBreaches(dr.Breaches), Reviews: toFileReviews(dr.Reviews)})
		}
		for _, a := range j.Answers {
			d.Jobs[i].Answers = append(d.Jobs[i].Answers, toFileAnswered(a))
		}
		for _, b := range j.Bases {
			d.Jobs[i].Bases = append(d.Jobs[i].Bases, fileBase(b))
		}
		for _, c := range j.Criteria {
			d.Jobs[i].Criteria = append(d.Jobs[i].Criteria, fileCriterion{
				Name: c.Name, Says: c.Says, Check: c.Check, Before: c.Before.String(),
				CheckState: checkStates[c.State], Failure: toFileFailure(c.Failure), Trial: toFileRun(c.Trial), Run: toFileRun(c.Run),
			})
		}
		for k, t := range j.Tasks {
			report, from := t.Report.ForFile()
			d.Jobs[i].Tasks[k] = fileTask{
				ID: int(t.ID), Name: t.Name, Prompt: t.Prompt, State: t.State.String(),
				Agent: toFileParty(t.Agent), After: t.After,
				Since: t.Since, Given: t.Given, Begun: t.Begun, Report: report,
				Filed: t.Filed, Command: t.Command, CommandArgs: t.CommandArgs, Worktree: t.Worktree, Dir: t.Dir, Boxed: t.Sandbox, Inside: t.Inside, Check: t.Check,
				Unheard: t.Ended() && !t.Heard, Revivals: t.Revivals,
				Tries: t.Tries, Failure: toFileFailure(t.Failure), Touches: t.Touches, Base: t.Base, First: t.First, Tip: t.Tip,
				Sandbox: int(from), Run: toFileRun(t.Run), Looked: toFileLooked(t.Looked), Breaches: toFileBreaches(t.Breaches),
				GivenAgain: t.Past.Times, EarlierTries: t.Past.Tries, EarlierNeverBegan: t.Past.NeverBegan,
				Review: t.Review, ReviewArgs: t.ReviewArgs, Reviews: toFileReviews(t.Reviews),
				Committed: t.Committed, Left: t.Left, LeftMore: t.LeftMore,
			}
			if !t.ReviewBegan.IsZero() {
				d.Jobs[i].Tasks[k].ReviewBegan = &t.ReviewBegan
			}
			if t.Round.Reviewer.Pane != 0 {
				reviewer := toFileParty(t.Round.Reviewer)
				d.Jobs[i].Tasks[k].Reviewer = &reviewer
			}
			if t.Finder.Pane != 0 {
				finder := toFileParty(t.Finder)
				d.Jobs[i].Tasks[k].Finder = &finder
			}
			if t.Retry.Set {
				d.Jobs[i].Tasks[k].Retry = &t.Retry.Times
			}
		}
	}
	return d
}
