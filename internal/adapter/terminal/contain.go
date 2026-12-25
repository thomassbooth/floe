package terminal

import (
	"fmt"
	"log"
	"runtime/debug"
)

// contain is deferred at the top of each goroutine a pane owns. A panic in
// one, as from a bug in reading some program's output, then ends that pane
// alone, where it would end the server and with it every window's programs.
func (p *pane) contain(doing string) {
	if v := recover(); v != nil {
		p.fail(doing, v)
	}
}

// fail ends the pane as kill does. Its run then returns the failure in place
// of how the program ended.
func (p *pane) fail(doing string, v any) {
	logPanic(doing+" of "+p.name, v)
	p.mu.Lock()
	first := p.failure == nil
	if first {
		p.failure = fmt.Errorf("floe failed %s of %s and closed its window: %v (server.log has more)", doing, p.name, v)
	}
	p.mu.Unlock()
	if first && p.failed != nil {
		p.failed()
	}
	p.kill()
}

func (p *pane) failedWith() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failure
}

// logPanic must be called while panicking, for the stack to be that of v.
func logPanic(doing string, v any) {
	log.Printf("panic %s: %v\n%s", doing, v, debug.Stack())
}
