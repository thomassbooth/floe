package terminal

import (
	"strings"
	"testing"
)

func TestParseProcArgs(t *testing.T) {
	t.Parallel()
	raw := []byte{3, 0, 0, 0}
	raw = append(raw, "/usr/local/bin/node\x00\x00\x00\x00"...)
	raw = append(raw, "node\x00/usr/local/bin/claude\x00--resume\x00"...)
	raw = append(raw, "HOME=/Users/me\x00FLOE_AGENT=claude\x00\x00junk"...)
	p, ok := parseProcArgs(raw)
	if !ok || p.Exe != "/usr/local/bin/node" || strings.Join(p.Args, " ") != "node /usr/local/bin/claude --resume" || p.Agent != "claude" {
		t.Fatalf("parsed %+v, %v", p, ok)
	}
	for _, bad := range [][]byte{nil, {1, 0}, {2, 0, 0, 0, '/', 'x', 0, 'a', 0}} {
		if p, ok := parseProcArgs(bad); ok {
			t.Errorf("%q should not parse, got %+v", bad, p)
		}
	}
}
