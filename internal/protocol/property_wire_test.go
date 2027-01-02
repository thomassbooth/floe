package protocol

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// loop is a connection to itself: what is sent can be received.
type loop struct{ bytes.Buffer }

func (*loop) Close() error { return nil }

// wireFiller fills values of any type by reflection, so that a new field or message is
// covered from the day it is added.
type wireFiller struct{ r *rand.Rand }

var (
	wireStrings = []string{"", "a", " ", "é界👍", "two\nlines\t", "\x00\x1b[31m", "\xff\xfe", `"'\`}
	wireInts    = []int64{0, 1, -1, 2, 63, 64, 127, 128, -129, 1 << 31, -1 << 40}
)

func (f wireFiller) fill(v reflect.Value, depth int) {
	switch v.Interface().(type) {
	case time.Time:
		if f.r.IntN(3) > 0 {
			v.Set(reflect.ValueOf(time.Unix(f.r.Int64N(1<<33), f.r.Int64N(1e9)).UTC()))
		}
		return
	case domain.Grid:
		v.Set(reflect.ValueOf(f.grid()))
		return
	case Patch:
		v.Set(reflect.ValueOf(Diff(f.grid(), f.grid())))
		return
	case heard.Text:
		var text string
		f.fill(reflect.ValueOf(&text).Elem(), depth)
		v.Set(reflect.ValueOf(heard.From(f.sandbox(), text)))
		return
	case heard.Heard[*domain.Question]:
		var q *domain.Question
		f.fill(reflect.ValueOf(&q).Elem(), depth)
		v.Set(reflect.ValueOf(heard.From(f.sandbox(), q)))
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				f.fill(v.Field(i), depth)
			}
		}
	case reflect.Pointer:
		if f.r.IntN(3) > 0 && depth < 4 {
			v.Set(reflect.New(v.Type().Elem()))
			f.fill(v.Elem(), depth+1)
		}
	case reflect.Slice:
		if depth >= 4 {
			return
		}
		if n := f.r.IntN(3); n > 0 {
			v.Set(reflect.MakeSlice(v.Type(), n, n))
			for i := range n {
				f.fill(v.Index(i), depth+1)
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			f.fill(v.Index(i), depth)
		}
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		for range f.r.IntN(3) {
			key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			f.fill(key, depth+1)
			f.fill(value, depth+1)
			m.SetMapIndex(key, value)
		}
		if m.Len() > 0 {
			v.Set(m)
		}
	case reflect.Interface:
		f.fillInterface(v, depth)
	case reflect.String:
		v.SetString(wireStrings[f.r.IntN(len(wireStrings))])
	case reflect.Bool:
		v.SetBool(f.r.IntN(2) == 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n := wireInts[f.r.IntN(len(wireInts))]
		if v.OverflowInt(n) {
			n = int64(f.r.IntN(100))
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n := uint64(f.r.IntN(200))
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(f.r.IntN(9)) / 4)
	default:
		panic("the filler knows no " + v.Type().String())
	}
}

func (f wireFiller) sandbox() heard.Sandbox {
	return []heard.Sandbox{heard.Nowhere, heard.Unknown, 7}[f.r.IntN(3)]
}

func (f wireFiller) fillInterface(v reflect.Value, depth int) {
	pick := func(sample any) {
		c := reflect.New(reflect.TypeOf(sample)).Elem()
		if depth < 4 {
			f.fill(c, depth+1)
		}
		v.Set(c)
	}
	switch v.Type() {
	case reflect.TypeFor[domain.Command]():
		pick(commands[f.r.IntN(len(commands))])
	case reflect.TypeFor[domain.Event]():
		pick(events[f.r.IntN(len(events))])
	case reflect.TypeFor[observed.Claim]():
		pick(claims[f.r.IntN(len(claims))])
	case reflect.TypeFor[error]():
		named := domain.NamedErrors()
		switch err := named[f.r.IntN(len(named))]; f.r.IntN(4) {
		case 0:
			v.Set(reflect.ValueOf(fmt.Errorf("%w, after %w", err, named[f.r.IntN(len(named))])))
		case 1:
			v.Set(reflect.ValueOf(errors.New(err.Error())))
		case 2:
			v.Set(reflect.ValueOf(err))
		}
	default:
		panic("the filler knows no " + v.Type().String())
	}
}

// grid is a small screen as the terminal makes them, or an empty one.
func (f wireFiller) grid() domain.Grid {
	g := domain.Grid{
		Size: domain.Size{W: f.r.IntN(4), H: f.r.IntN(4)}, Top: f.r.IntN(300), CursorVisible: f.r.IntN(2) == 0,
		Cursor: domain.Point{X: f.r.IntN(6) - 1, Y: f.r.IntN(6) - 1},
	}
	for range f.r.IntN(3) {
		g.Links = append(g.Links, domain.Link{URL: wireStrings[f.r.IntN(len(wireStrings))], ID: wireStrings[f.r.IntN(len(wireStrings))]})
	}
	styles := make([]domain.Style, 2)
	for i := range styles {
		f.fill(reflect.ValueOf(&styles[i]).Elem(), 0)
	}
	for range g.Size.W * g.Size.H {
		c := domain.Cell{Content: wireStrings[f.r.IntN(4)], Width: f.r.IntN(3), Link: f.r.IntN(len(g.Links) + 1)}
		if n := f.r.IntN(3); n < len(styles) {
			c.Style = styles[n]
		}
		g.Cells = append(g.Cells, c)
	}
	return g
}

// sameOnWire compares what was sent with what came: errors by their text and by which of
// the domain's they are, and all else as it is.
func sameOnWire(sent, got reflect.Value, path string) string {
	differ := func() string { return fmt.Sprintf("%s: sent %#v, got %#v", path, sent, got) }
	if sent.Type() != got.Type() {
		return differ()
	}
	if at, ok := sent.Interface().(time.Time); ok {
		if !at.Equal(got.Interface().(time.Time)) {
			return differ()
		}
		return ""
	}
	switch s := sent.Interface().(type) {
	case heard.Text:
		if s != got.Interface().(heard.Text) {
			return differ()
		}
		return ""
	case heard.Heard[*domain.Question]:
		q, from := s.ForFile()
		r, gotFrom := got.Interface().(heard.Heard[*domain.Question]).ForFile()
		if from != gotFrom {
			return differ()
		}
		return sameOnWire(reflect.ValueOf(q), reflect.ValueOf(r), path)
	}
	switch sent.Kind() {
	case reflect.Struct:
		for i := range sent.NumField() {
			if field := sent.Type().Field(i); field.IsExported() {
				if why := sameOnWire(sent.Field(i), got.Field(i), path+"."+field.Name); why != "" {
					return why
				}
			}
		}
	case reflect.Slice, reflect.Array:
		if sent.Len() != got.Len() {
			return differ()
		}
		for i := range sent.Len() {
			if why := sameOnWire(sent.Index(i), got.Index(i), fmt.Sprintf("%s[%d]", path, i)); why != "" {
				return why
			}
		}
	case reflect.Pointer, reflect.Interface:
		if sent.IsNil() || got.IsNil() {
			if sent.IsNil() != got.IsNil() {
				return differ()
			}
			return ""
		}
		if sent.Type() == reflect.TypeFor[error]() {
			a, b := sent.Interface().(error), got.Interface().(error)
			if a.Error() != b.Error() {
				return differ()
			}
			for _, named := range domain.NamedErrors() {
				if errors.Is(a, named) != errors.Is(b, named) {
					return fmt.Sprintf("%s: %q is %q on one side only", path, a, named)
				}
			}
			return ""
		}
		return sameOnWire(sent.Elem(), got.Elem(), path)
	default:
		if !reflect.DeepEqual(sent.Interface(), got.Interface()) {
			return differ()
		}
	}
	return ""
}

// Every message arrives as it was sent, with every field of every command, event and claim.
func TestPropertyEveryMessageArrivesAsItWasSent(t *testing.T) {
	f := wireFiller{rand.New(rand.NewPCG(1, 5))}
	conn := NewConn(&loop{})
	cross := func(m Message) {
		t.Helper()
		if err := conn.Send(m); err != nil {
			t.Fatalf("send %#v: %v", m, err)
		}
		got, err := conn.Receive()
		if err != nil {
			t.Fatalf("receive %#v: %v", m, err)
		}
		if why := sameOnWire(reflect.ValueOf(m), reflect.ValueOf(got), fmt.Sprintf("%T", m)); why != "" {
			t.Errorf("%s", why)
		}
	}
	for range 10 {
		for _, sample := range messages {
			m := reflect.New(reflect.TypeOf(sample)).Elem()
			f.fill(m, 0)
			cross(m.Interface().(Message))
		}
		for _, sample := range commands {
			c := reflect.New(reflect.TypeOf(sample)).Elem()
			f.fill(c, 0)
			cross(Apply{Command: c.Interface().(domain.Command)})
		}
		for _, sample := range events {
			e := reflect.New(reflect.TypeOf(sample)).Elem()
			f.fill(e, 0)
			cross(Event{Event: e.Interface().(domain.Event)})
		}
		if t.Failed() {
			return
		}
	}
}

// Nothing that a message can hold is dropped without a word, as fields without a capital
// are.
func TestPropertyNoFieldIsLeftBehind(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type, path string)
	walk = func(typ reflect.Type, path string) {
		if seen[typ] || typ == reflect.TypeFor[time.Time]() {
			return
		}
		seen[typ] = true
		switch typ {
		case reflect.TypeFor[heard.Text]():
			return // it writes its hidden fields itself
		case reflect.TypeFor[heard.Heard[*domain.Question]]():
			walk(reflect.TypeFor[domain.Question](), path)
			return
		}
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			walk(typ.Elem(), path)
		case reflect.Map:
			walk(typ.Key(), path)
			walk(typ.Elem(), path)
		case reflect.Struct:
			for i := range typ.NumField() {
				field := typ.Field(i)
				if !field.IsExported() {
					t.Errorf("%s.%s, in %s, does not cross", typ, field.Name, path)
				}
				walk(field.Type, path+"."+field.Name)
			}
		}
	}
	for _, m := range messages {
		walk(reflect.TypeOf(m), fmt.Sprintf("%T", m))
	}
	for _, c := range commands {
		walk(reflect.TypeOf(c), fmt.Sprintf("%T", c))
	}
	for _, e := range events {
		walk(reflect.TypeOf(e), fmt.Sprintf("%T", e))
	}
	for _, c := range claims {
		walk(reflect.TypeOf(c), fmt.Sprintf("%T", c))
	}
}

// A chain of patches, each made from the screen before, keeps the far side the same as the
// near one through scrolling, resizing and links that come and go.
func TestPropertyAChainOfPatchesKeepsAScreen(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 6))
		f := wireFiller{r}
		near, far := domain.Grid{}, domain.Grid{}
		for step := range 12 {
			next := near
			next.Cells = append([]domain.Cell(nil), near.Cells...)
			switch w := near.Size.W; {
			case near.Size.H < 2 || r.IntN(6) == 0:
				next = f.grid()
			case r.IntN(2) == 0: // lines scrolled in
				up := 1 + r.IntN(near.Size.H)
				next.Cells = next.Cells[up*w:]
				for range up * w {
					next.Cells = append(next.Cells, domain.Cell{Content: wireStrings[1+r.IntN(2)], Width: 1})
				}
				next.Top += up
			default:
				for range r.IntN(3) {
					if len(next.Cells) > 0 {
						next.Cells[r.IntN(len(next.Cells))].Style.Attrs ^= domain.AttrBold
					}
				}
			}
			raw, err := Diff(near, next).GobEncode()
			var p Patch
			if err == nil {
				err = p.GobDecode(raw)
			}
			if err == nil {
				far, err = p.Apply(far)
			}
			if err != nil {
				t.Fatalf("seed %d, step %d: %v", seed, step, err)
			}
			if why := sameOnWire(reflect.ValueOf(next), reflect.ValueOf(far), "grid"); why != "" {
				t.Fatalf("seed %d, step %d: %s", seed, step, why)
			}
			near = next
		}
	}
}

// readDamaged checks that damaged screens and patches are refused or read as something
// that fits, and never crash the reader.
func readDamaged(t *testing.T, data []byte) {
	t.Helper()
	fits := func(g domain.Grid) {
		t.Helper()
		if len(g.Cells) != g.Size.W*g.Size.H {
			t.Fatalf("%x: %d cells for %v", data, len(g.Cells), g.Size)
		}
		for _, c := range g.Cells {
			if c.Link < 0 || c.Link > len(g.Links) {
				t.Fatalf("%x: link %d of %d", data, c.Link, len(g.Links))
			}
		}
	}
	var r GridReply
	if r.GobDecode(data) == nil {
		fits(r.Grid)
	}
	var p Patch
	if p.GobDecode(data) == nil && p.Size.W*p.Size.H < 1<<16 {
		old := domain.Grid{Size: p.Size, Cells: make([]domain.Cell, p.Size.W*p.Size.H)}
		if g, err := p.Apply(old); err == nil {
			fits(g)
		}
	}
}

// Any one byte of a screen or a patch can be another, or be missing with all after it.
func TestPropertyADamagedScreenNeverCrashesTheReader(t *testing.T) {
	f := wireFiller{rand.New(rand.NewPCG(3, 7))}
	for range 60 {
		reply, err := GridReply{Grid: f.grid(), OK: true}.GobEncode()
		if err != nil {
			t.Fatal(err)
		}
		patch, err := Diff(f.grid(), f.grid()).GobEncode()
		if err != nil {
			t.Fatal(err)
		}
		for _, whole := range [][]byte{reply, patch} {
			for i := range whole {
				readDamaged(t, whole[:i])
				for _, b := range []byte{0, 1, 2, 3, 8, 0x7f, 0x80, 0xff, whole[i] + 1, whole[i] - 1} {
					damaged := bytes.Clone(whole)
					damaged[i] = b
					readDamaged(t, damaged)
				}
			}
		}
	}
}

func FuzzDamagedScreens(f *testing.F) {
	fill := wireFiller{rand.New(rand.NewPCG(3, 7))}
	for range 20 {
		reply, err := GridReply{Grid: fill.grid(), OK: true}.GobEncode()
		if err != nil {
			f.Fatal(err)
		}
		patch, err := Diff(fill.grid(), fill.grid()).GobEncode()
		if err != nil {
			f.Fatal(err)
		}
		f.Add(reply)
		f.Add(patch)
	}
	f.Fuzz(readDamaged)
}
