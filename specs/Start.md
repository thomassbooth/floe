# Start: can someone who starts floe end up without a server?

Clients that find or start the server while another server ends, and a `floe kill-server`
that waits for that end. They share a state directory, but one client has another runtime
directory, as with another `TMPDIR`. Several processes share sockets and lock files, so no
test of one process reaches it.

| Action | Code | Atomic because |
| --- | --- | --- |
| `Dial` | `cmd/floe/start.go:41`, `:52`, `internal/adapter/socket/place.go:70` | merges finding the server and one connect call |
| `Spawn`, `HearReady` | `cmd/floe/start.go:73` | starting the process, then the end of the pipe |
| `Acquire` | `internal/adapter/socket/socket.go:99` | one flock call; writing the PID after it is left out |
| `AcquireState`, `Yield`, `Write` | `internal/adapter/socket/place.go:168`, `:187`, `:226` | one flock call, closing the other lock, one write |
| `Listen` | `cmd/floe/server.go:103`, `:164` | nobody is told before the server listens |
| `Greet` | `internal/adapter/remote/client.go:85`, `server.go:285` | merges the greeting and the first request |
| `End` | `cmd/floe/server.go:171-172` | from here on the socket takes no one |
| `ReleaseState`, `Release` | `internal/adapter/socket/socket.go:132` | closing two lock files, the last of what `serve` defers |
| `Kill` | `cmd/floe/killserver.go:14-23` | merges reading the PID and the signal |
| `Look`, `LetGo` | `internal/adapter/socket/place.go:152`, `:264` | taking the lock shared, then closing the file. The lock in the state directory is only looked at, as `tryLock` tries again |

A floe with another state directory, whose server can be at a socket that the last one had,
is left out: `place_test.go` has that.

`StateLock` is whether the server has a lock in the state directory, as the code does.
`SameServer` too: `Ended` goes by the process ID. `Again` and `Redial` are fixes that the code
does not have: it is as with those two FALSE. The ten seconds that a client
goes on dialing are left out: a client is stuck if nothing that is under way can still bring it a server.

`make specs` runs these too, or one by itself:

    java -cp tla2tools.jar tlc2.TLC -metadir "$(mktemp -d)" -config specs/Start.cfg specs/Start.tla

`Start.cfg` has all of them and passes, in about a minute. `StartNoStateLock` fails, with
two servers on one state directory. `StartNoAgain`, `StartNoRedial` and `StartNoSame`
each leave one fix out and fail, so each is needed. The two `StartProbe` configs have to fail too:
they show that a second server comes after the first, and that a `kill-server` that only looks
can be in the way of one that starts.
