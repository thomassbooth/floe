package e2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// benchBase names the floe to compare with; scripts/bench.sh builds it.
const benchBase = "FLOE_BENCH_BASE"

const (
	benchRounds = 3
	// benchSpan is how long each load is measured. macOS counts CPU time in
	// hundredths of a second, so this resolves to less than one percent.
	benchSpan = 1500 * time.Millisecond
	// benchSettle lets starting a load pass before measuring it.
	benchSettle = 300 * time.Millisecond
	benchKeys   = 25
	benchLines  = 1_000_000
)

// metric is one thing measured. A difference has to be larger than floor, and
// than a tenth, to count.
type metric struct {
	name, unit string
	floor      float64
	moreIsGood bool
}

var benchMetrics = []metric{
	{name: "idle: client CPU", unit: "%", floor: 1},
	{name: "idle: server CPU", unit: "%", floor: 1},
	{name: "3 spinners: client CPU", unit: "%", floor: 4},
	{name: "3 spinners: server CPU", unit: "%", floor: 2},
	{name: "3 floods: client CPU", unit: "%", floor: 2},
	{name: "3 floods: server CPU", unit: "%", floor: 5},
	{name: "3 floods: updates", unit: "/s", floor: 3, moreIsGood: true},
	{name: "3 floods: key to screen", unit: "ms", floor: 3},
	{name: "print 23 MB", unit: "s", floor: 0.1},
}

// TestBench compares this floe with another on this machine, now. Both take
// turns, so that whatever else the machine does falls on them alike.
func TestBench(t *testing.T) {
	base := os.Getenv(benchBase)
	if base == "" {
		t.Skip("run it with make bench")
	}
	dir := benchPrograms(t)
	var before, after []map[string]float64
	for round := range benchRounds {
		order := []string{base, binary}
		if round%2 == 1 {
			slices.Reverse(order)
		}
		for _, floe := range order {
			var got map[string]float64
			if !t.Run(fmt.Sprintf("round %d", round+1), func(t *testing.T) { got = benchRound(t, floe, dir) }) {
				t.FailNow()
			}
			if floe == base {
				before = append(before, got)
			} else {
				after = append(after, got)
			}
		}
	}

	var out bytes.Buffer
	tw := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "\tBEFORE\tAFTER\t")
	for _, m := range benchMetrics {
		b, a := valuesOf(before, m.name), valuesOf(after, m.name)
		verdict := compare(m, b, a)
		if verdict == slower {
			t.Fail()
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.name, summary(m, b), summary(m, a), verdict)
	}
	_ = tw.Flush()
	fmt.Printf("\nMedian of %d rounds, and the lowest and highest:\n\n%s\n", benchRounds, out.String())
}

const (
	slower = "WORSE"
	faster = "better"
)

// compare calls a difference real only if every round of one beat every round
// of the other, and by enough to matter.
func compare(m metric, before, after []float64) string {
	diff := median(after) - median(before)
	if max(diff, -diff) < max(m.floor, median(before)/10) {
		return ""
	}
	switch {
	case slices.Min(after) > slices.Max(before):
		if m.moreIsGood {
			return faster
		}
		return slower
	case slices.Max(after) < slices.Min(before):
		if m.moreIsGood {
			return slower
		}
		return faster
	}
	return ""
}

func TestCompareIgnoresNoise(t *testing.T) {
	t.Parallel()
	cpu, rate := metric{floor: 2}, metric{floor: 3, moreIsGood: true}
	for _, c := range []struct {
		name          string
		m             metric
		before, after []float64
		want          string
	}{
		{"every round worse", cpu, []float64{20, 21, 22}, []float64{30, 31, 32}, slower},
		{"every round better", cpu, []float64{30, 31, 32}, []float64{20, 21, 22}, faster},
		{"rounds overlap", cpu, []float64{20, 21, 35}, []float64{30, 31, 32}, ""},
		{"less than a tenth", cpu, []float64{100, 101, 102}, []float64{105, 106, 107}, ""},
		{"below the floor", cpu, []float64{1, 1, 1}, []float64{2, 2, 2}, ""},
		{"a rate that drops", rate, []float64{60, 61, 60}, []float64{50, 51, 50}, slower},
	} {
		if got := compare(c.m, c.before, c.after); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func valuesOf(rounds []map[string]float64, name string) []float64 {
	var out []float64
	for _, r := range rounds {
		out = append(out, r[name])
	}
	return out
}

func median(v []float64) float64 {
	s := slices.Sorted(slices.Values(v))
	return (s[(len(s)-1)/2] + s[len(s)/2]) / 2
}

func summary(m metric, v []float64) string {
	return fmt.Sprintf("%.1f %s (%.1f-%.1f)", median(v), m.unit, slices.Min(v), slices.Max(v))
}

// benchRound measures everything once, in a fresh floe.
func benchRound(t *testing.T, floe, programs string) map[string]float64 {
	config := t.TempDir()
	writeConfig(t, config, "animations off\nfps 60\n")
	tm := launchWith(t, options{w: 240, h: 60, binary: floe, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	server, running := serverRunning(t, tm.runtime())
	if !running {
		t.Fatal("no server")
	}
	got := map[string]float64{}
	// load measures both processes, and returns the updates drawn a second.
	load := func(name string) float64 {
		time.Sleep(benchSettle)
		var updates atomic.Int64
		tm.tapOutput(func(out []byte) { updates.Add(int64(bytes.Count(out, []byte(frameStart)))) })
		client0, server0, start := cpuSeconds(t, tm.cmd.Process.Pid), cpuSeconds(t, server), time.Now()
		time.Sleep(benchSpan)
		client1, server1, took := cpuSeconds(t, tm.cmd.Process.Pid), cpuSeconds(t, server), time.Since(start).Seconds()
		tm.tapOutput(nil)
		got[name+": client CPU"] = 100 * (client1 - client0) / took
		got[name+": server CPU"] = 100 * (server1 - server0) / took
		return float64(updates.Load()) / took
	}

	load("idle")

	start := time.Now()
	tm.typeLine("cat " + filepath.Join(programs, benchText) + "; echo all-'printed'")
	tm.waitFor("all-printed")
	got["print 23 MB"] = time.Since(start).Seconds()
	tm.typeLine("clear")
	tm.waitUntil("a clear screen", func(s string) bool { return !strings.Contains(s, "printed") })

	for n, split := range []string{"|", "-", "-"} {
		tm.prefix(split)
		tm.waitFor(fmt.Sprintf(" %d sh ", n+2))
		tm.waitPrompts(n + 2)
	}
	// Window 1 fills the left half and is typed in. The others are loaded.
	const left, right = 20, 180
	// These rows are inside the windows both with and without a shared border,
	// as the build compared with may be from before borders were shared.
	rows := [][2]int{{2, 28}, {31, 43}, {46, 57}}
	inEach := func(do func(i int)) {
		for i, r := range rows {
			tm.click(right, r[0]+4)
			time.Sleep(50 * time.Millisecond)
			do(i)
		}
	}
	// A load that runs in fewer windows would pass for a faster floe.
	loaded := func(text string) {
		tm.waitUntil(fmt.Sprintf("%q in windows 2 to 4", text), func(string) bool {
			lines := tm.lines()
			return !slices.ContainsFunc(rows, func(r [2]int) bool {
				return !slices.ContainsFunc(lines[r[0]:r[1]], func(l string) bool { return strings.Contains(string([]rune(l)[right-60:]), text) })
			})
		})
	}
	inEach(func(i int) { tm.typeLine(fmt.Sprint(filepath.Join(programs, spinProgram), " ", i)) })
	loaded("working")
	load("3 spinners")
	inEach(func(int) { tm.send("\x03") })
	inEach(func(int) { tm.typeLine("clear; " + filepath.Join(programs, floodProgram)) })
	loaded("line 0")
	got["3 floods: updates"] = load("3 floods")
	if got["3 floods: updates"] == 0 {
		t.Fatal("saw no updates: floe no longer marks where one starts")
	}

	tm.click(left, 20)
	time.Sleep(50 * time.Millisecond)
	tm.typeLine("cat > /dev/null")
	time.Sleep(benchSettle)
	got["3 floods: key to screen"] = median(tm.keyTimes(benchKeys))
	return got
}

// keyTimes types letters nothing else on screen has, and returns how many
// milliseconds each took to show.
func (tm *term) keyTimes(n int) []float64 {
	tm.t.Helper()
	var times []float64
	for i := range n {
		letter := []byte(string(rune('а' + i))) // Cyrillic
		shown := make(chan time.Time, 1)
		tm.tapOutput(func(out []byte) {
			if bytes.Contains(out, letter) {
				select {
				case shown <- time.Now():
				default:
				}
			}
		})
		start := time.Now()
		tm.send(string(letter))
		select {
		case at := <-shown:
			times = append(times, float64(at.Sub(start))/float64(time.Millisecond))
		case <-time.After(5 * time.Second):
			tm.t.Fatalf("a typed key never showed. Screen:\n%s", tm.screen())
		}
		// Not in step with the frames, so the keys land anywhere between two.
		time.Sleep(time.Duration(20+7*i%17) * time.Millisecond)
	}
	tm.tapOutput(nil)
	return times
}

// frameStart begins an update of the terminal floe runs in, which term.show
// puts on the screen as a whole.
const frameStart = ansi.SetModeSynchronizedOutput

// cpuSeconds returns the processor time a process has used.
func cpuSeconds(t *testing.T, pid int) float64 {
	t.Helper()
	if runtime.GOOS == "linux" {
		stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			t.Fatal(err)
		}
		// The name, in brackets, can hold spaces. Times are in ticks, which
		// Linux always reports as hundredths of a second.
		_, rest, _ := strings.Cut(string(stat), ") ")
		f := strings.Fields(rest)
		user, err1 := strconv.ParseFloat(f[11], 64)
		system, err2 := strconv.ParseFloat(f[12], 64)
		if err1 != nil || err2 != nil {
			t.Fatalf("read the CPU time in %q", stat)
		}
		return (user + system) / 100
	}
	out, err := exec.Command("ps", "-o", "time=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	total := 0.0
	for part := range strings.SplitSeq(strings.TrimSpace(string(out)), ":") {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			t.Fatalf("read the CPU time in %q", out)
		}
		total = total*60 + n
	}
	return total
}

const (
	spinProgram  = "floe-spin"
	floodProgram = "floe-flood"
	benchText    = "text"
	benchLine    = "one line of 22 bytes.\n"
)

// benchPrograms returns a directory with the programs that make the load.
func benchPrograms(t *testing.T) string {
	t.Helper()
	dir := runtimeDir(t) // short, to fit on a line
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{spinProgram, floodProgram} {
		if err := os.Symlink(exe, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, benchText), bytes.Repeat([]byte(benchLine), benchLines*23/22), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// runBenchProgram reports whether this process makes load, once it is done.
func runBenchProgram() bool {
	switch filepath.Base(os.Args[0]) {
	case spinProgram:
		// By the clock, each in turn. Started at random, they would sometimes
		// turn together, and cost floe fewer updates.
		turn, _ := strconv.Atoi(os.Args[1])
		const every = 90 * time.Millisecond
		next := time.Now().Truncate(every).Add(time.Duration(turn) * every / 3)
		for i := 0; ; i++ {
			next = next.Add(every)
			time.Sleep(time.Until(next))
			fmt.Printf("\r%c working", `|/-\`[i%4])
		}
	case floodProgram:
		// Numbered, as the same line again would leave nothing to draw.
		for i := 0; ; i++ {
			if _, err := fmt.Printf("line %016d\n", i); err != nil {
				return true
			}
		}
	}
	return false
}
