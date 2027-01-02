# Start: can someone who starts floe end up without a server?

Clients that find or start the server while another server ends or is handed over to a newer
release, and a `floe kill-server` that waits for its end. They share a state directory, but one client has another runtime
directory, as with another `TMPDIR`. Several processes share sockets and lock files, so no
test of one process reaches it.

| Action | Code | Atomic because |
| --- | --- | --- |
| `Dial` | `cmd/floe/start.go:41`, `:52`, `internal/adapter/socket/place.go:81` | merges finding the server and one connect call |
| `Spawn`, `HearReady` | `cmd/floe/start.go:73` | starting the process, then the end of the pipe |
| `Acquire` | `internal/adapter/socket/socket.go:99` | one flock call; writing the PID after it is left out |
| `AcquireState`, `Yield`, `Write` | `internal/adapter/socket/place.go:179`, `:198`, `:237` | one flock call, closing the other lock, one write |
| `Listen` | `cmd/floe/server.go:235`, `:196` | nobody is told before the server listens |
| `Greet` | `internal/adapter/remote/client.go:119`, `server.go:355` | merges the greeting and the first request |
| `Ask` | `internal/adapter/remote/client.go:212`, `server.go:113`, `cmd/floe/replace.go:32` | the server hands over for one request at a time, and accepts nobody from then on. Until that begins it serves as ever, as if not yet asked |
| `TakenOver` | `cmd/floe/handover.go:104`, `:136` | one exec, before which the signal to end is no longer caught |
| `NotTakenOver`, `EndedAtOnce` | `cmd/floe/handover.go:98` | one look whether the signal has come. From there on it ends the process |
| `End` | `cmd/floe/server.go:204` | from here on the socket takes no one |
| `ReleaseState`, `Release` | `internal/adapter/socket/socket.go:174` | closing two lock files, the last of what `serve` defers |
| `Kill` | `cmd/floe/killserver.go:14-23` | merges reading the PID and the signal |
| `Look`, `LetGo` | `internal/adapter/socket/place.go:163`, `:276` | taking the lock shared, then closing the file. The lock in the state directory is only looked at, as `tryLock` tries again |

A floe with another state directory, whose server can be at a socket that the last one had,
is left out: `place_test.go` has that.

`StateLock` is whether the server has a lock in the state directory, as the code does.
`SameServer` too: `Ended` goes by the process ID. `Again` and `Redial` are fixes that the code
does not have: it is as with those two FALSE. For `Redial` there is an exception: who asked a
server to hand over always dials again (`dialToAttach`). `HeedsEnd` is what `endSignal` does. If a
server is not taken over, the user is asked, and here always says no: a yes is a `Kill` and a `Dial`. The ten seconds that a client
goes on dialing are left out: a client is stuck if nothing that is under way can still bring it a server.

`make specs` runs these too, or one by itself:

    java -cp tla2tools.jar tlc2.TLC -metadir "$(mktemp -d)" -config specs/Start.cfg specs/Start.tla

`Start.cfg` has all of them and passes, in a minute or two. `StartNoStateLock` fails, with
two servers on one state directory. `StartNoAgain`, `StartNoRedial`, `StartNoSame` and `StartNoHeed`
each leave one fix out and fail, so each is needed. The `StartProbe` configs have to fail too:
they show that a second server comes after the first, that a `kill-server` that only looks
can be in the way of one that starts, and that a server which served the older release goes on to
serve the newer one.
