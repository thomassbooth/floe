package terminal

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/agentscreen"
)

// resumeEnv gives the programs in a pane a secret of the pane's own. Those that
// can be resumed tell the terminal how with OSC 7577, and sign it with that, so
// that nothing else a program prints is taken for such a report.
//
// floe runs none of these commands. An agent names its conversation in it.
const resumeEnv = "OSC7577_TOKEN"

// PaneOnly names the variables that are about the program in one pane alone, so that
// they mean nothing to one that runs elsewhere.
func PaneOnly() []string { return []string{resumeEnv, agentscreen.Env} }

// resumeAge is how old, or how far ahead, a report may be.
const resumeAge = time.Minute

func newResumeToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// resumeReport is how to resume the program with a pid. It has no command once
// the program has taken that back.
type resumeReport struct {
	pid  int
	argv []string
}

// readResume reads "pid=1:time=2:argv=BASE64,BASE64:mac=HEX", or clear=1 for
// argv. The mac is the SHA-256 of all before it, a colon and the token.
func readResume(report []byte, token string, now time.Time) (resumeReport, bool) {
	i := bytes.LastIndex(report, []byte(":mac="))
	if i < 0 {
		return resumeReport{}, false
	}
	body, mac := string(report[:i]), report[i+len(":mac="):]
	sum := sha256.Sum256([]byte(body + ":" + token))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), mac) != 1 {
		return resumeReport{}, false
	}
	fields := map[string]string{}
	for _, pair := range strings.Split(body, ":") {
		key, value, _ := strings.Cut(pair, "=")
		if _, twice := fields[key]; twice {
			return resumeReport{}, false
		}
		fields[key] = value
	}
	pid, err := strconv.Atoi(fields["pid"])
	at, timeErr := strconv.ParseInt(fields["time"], 10, 64)
	if err != nil || timeErr != nil || pid < 1 || now.Sub(time.Unix(at, 0)).Abs() > resumeAge {
		return resumeReport{}, false
	}
	if fields["clear"] == "1" {
		return resumeReport{pid: pid}, true
	}
	var argv []string
	for _, arg := range strings.Split(fields["argv"], ",") {
		b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(arg, "="))
		if err != nil {
			return resumeReport{}, false
		}
		argv = append(argv, string(b))
	}
	return resumeReport{pid: pid, argv: argv}, true
}
