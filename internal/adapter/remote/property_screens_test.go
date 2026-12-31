package remote

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/protocol"
)

// printingLocal has one pane, which prints numbered lines and keeps only the last of them,
// and hands out screens as the terminal does.
type printingLocal struct {
	*fakeLocal
	size                   domain.Size
	printed, dropped, bold int
}

func (p *printingLocal) state() domain.PaneState {
	return domain.PaneState{Scrollback: p.printed - p.dropped, Dropped: p.dropped}
}

func (p *printingLocal) View(_ domain.PaneID, top int) (domain.Grid, domain.PaneState, bool) {
	state := p.state()
	top = min(max(top, state.Dropped), state.LiveTop())
	g := domain.Grid{Size: p.size, Top: top}
	for y := range p.size.H {
		text := fmt.Sprintf("%0*d", p.size.W, top+y)
		for x := range p.size.W {
			c := domain.Cell{Content: text[x : x+1], Width: 1}
			if top+y == p.bold {
				c.Style.Attrs = domain.AttrBold
			}
			g.Cells = append(g.Cells, c)
		}
	}
	return g, state, true
}

type loopBuffer struct{ bytes.Buffer }

func (*loopBuffer) Close() error { return nil }

// After every update, the screen that a client keeps is the one that the server would give
// it, for the line it asked for and for any other that the client takes it for.
func TestPropertyAKeptScreenIsWhatTheServerWouldGive(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		pane := &printingLocal{fakeLocal: newFakeLocal(), size: domain.Size{W: 4, H: 1 + r.IntN(4)}}
		conn := protocol.NewConn(&loopBuffer{})
		server := newScreens(conn, pane)
		client := &Client{screens: map[domain.PaneID]screen{}, asked: map[domain.PaneID]asked{}, changed: make(chan struct{}, 1)}
		now := time.Unix(1, 0)
		var did []string
		ask := func(top int) {
			if err := server.take(protocol.GridRequest{Pane: 1, Top: top}); err != nil {
				t.Fatal(err)
			}
			m, err := conn.Receive()
			if err != nil {
				t.Fatal(err)
			}
			client.keep(m.(protocol.GridReply))
			did = append(did, fmt.Sprint("ask ", top))
		}
		ask(domain.Live)
		for range r.IntN(30) {
			switch r.IntN(6) {
			case 0:
				ask([]int{domain.Live, 0, pane.dropped, pane.printed, r.IntN(pane.printed + 2)}[r.IntN(5)])
				continue
			case 1:
				pane.size.H = 1 + r.IntN(4)
			case 2:
				pane.bold = r.IntN(pane.printed + 4)
			case 3: // the oldest lines go
				pane.dropped += r.IntN(pane.printed - pane.dropped + 1)
			default:
				pane.printed += r.IntN(6)
			}
			did = append(did, fmt.Sprintf("%d printed, %d dropped, %d rows, %d bold", pane.printed, pane.dropped, pane.size.H, pane.bold))
			server.views[1].changed = true
			now = now.Add(time.Second)
			if _, err := server.update(now); err != nil {
				t.Fatal(err)
			}
			m, err := conn.Receive()
			if err != nil {
				t.Fatal(err)
			}
			if err := client.update(m.(protocol.ScreenUpdate)); err != nil {
				t.Fatalf("seed %d: %v: %v", seed, did, err)
			}
			if err := server.take(protocol.Seen{Pane: 1, Seq: client.screens[1].seq}); err != nil {
				t.Fatal(err)
			}
			kept := client.screens[1]
			for _, top := range []int{kept.top, domain.Live, 0, pane.dropped - 1, pane.dropped, pane.dropped + 1, pane.printed} {
				if want, state, _ := pane.View(1, top); kept.isFrom(top) && (!reflect.DeepEqual(kept.grid, want) || kept.state != state) {
					t.Fatalf("seed %d: %v: for line %d the client has\n%+v\nand the server\n%+v", seed, did, top, kept.grid, want)
				}
			}
		}
	}
}
