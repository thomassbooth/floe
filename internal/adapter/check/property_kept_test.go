package check

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
)

// printed is what a check may print, of a size, in which every place looks different.
func printed(size int) []byte {
	var out bytes.Buffer
	for i := 0; out.Len() < size; i++ {
		fmt.Fprintf(&out, "%d is a line\n", i)
	}
	return out.Bytes()[:size]
}

// inPieces writes all of it, in pieces of up to a size.
func inPieces(t *testing.T, w io.Writer, all []byte, most int, r *rand.Rand) {
	t.Helper()
	for len(all) > 0 {
		n := min(len(all), 1+r.IntN(most))
		if got, err := w.Write(all[:n]); got != n || err != nil {
			t.Fatalf("wrote %d of %d, %v", got, n, err)
		}
		all = all[n:]
	}
}

// What is kept of a run is all of it, or its start and its end with a line between them
// that says how much is missing, whatever pieces it came in.
func TestWhatIsKeptIsAllOrBothEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const both = 2 * keptEnds
	for seed, size := range []int{0, 1, keptEnds - 1, keptEnds, keptEnds + 1, both - 1, both, both + 1, both + 7, both + keptEnds - 1, both + keptEnds + 1, 2*both + 3, 5*keptEnds + 9} {
		all := printed(size)
		k := keep(dir, time.Now())
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		most := 32 << 10
		if size < both {
			most = 3 << 20
		}
		inPieces(t, k, all, most, r)
		where, n, cut := k.close()
		got, err := os.ReadFile(where)
		if err != nil {
			t.Fatal(err)
		}
		want := all
		if size > both {
			note := fmt.Sprintf("\n[floe: the %d bytes that it printed here are not kept]\n", size-both)
			want = append(append(append([]byte(nil), all[:keptEnds]...), note...), all[size-keptEnds:]...)
		}
		if !bytes.Equal(got, want) || n != int64(size) || cut != (size > both) {
			t.Errorf("of %d bytes %d are kept, where %d should be, and it says %d and %v", size, len(got), len(want), n, cut)
		}
	}
}

// What an agent is told is the end of what was printed, from the start of a line on, and
// all that maxRaw leaves room for.
func TestTheEndOfWhatWasPrintedBeginsWithALine(t *testing.T) {
	t.Parallel()
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 2))
		all := printed(r.IntN(5 * maxRaw))
		var end tail
		inPieces(t, &end, all, []int{1000, 32 << 10, 3 << 20}[r.IntN(3)], r)
		got := end.String()
		before, ok := strings.CutSuffix(string(all), got)
		if !ok || before != "" && !strings.HasSuffix(before, "\n") || before != "" && len(got) < maxRaw-100 || len(got) > 2*maxRaw {
			t.Fatalf("seed %d: of %d bytes it has %d, from %.40q", seed, len(all), len(got), got)
		}
	}
}
