# Start: can someone who starts floe end up without a server?

Clients that find or start the server while another server ends, and a `floe kill-server`
that waits for that end. Several processes share a socket and a lock file, so no test of one
process reaches it.

| Action | Code | Atomic because |
| --- | --- | --- |
| `Dial` | `cmd/floe/start.go:30`, `:41`, `internal/adapter/socket/socket.go:132` | one connect call |
| `Spawn`, `HearReady` | `cmd/floe/start.go:59-105` | starting the process, then the end of the pipe |
| `Acquire` | `internal/adapter/socket/socket.go:93` | one flock call; writing the PID after it is left out |
| `Listen` | `cmd/floe/server.go:99`, `:160` | nobody is told before the server listens |
| `Greet` | `internal/adapter/remote/client.go:118`, `server.go:285` | merges the greeting and the first request |
| `End` | `cmd/floe/server.go:167-169` | from here on the socket takes no one |
| `Release` | the deferred calls of `serve`, `cmd/floe/server.go:96-134` | closing the lock file is the last of them |
| `Kill` | `cmd/floe/killserver.go:17-21` | merges reading the PID and the signal |
| `Look`, `LetGo` | `internal/adapter/socket/socket.go:154` | taking the lock shared, then closing the file |

`Again`, `Redial` and `SameServer` are fixes that the code does not have: the code is as with
all three FALSE. The ten seconds that a client goes on dialing are left out: a client is stuck
if nothing that is under way can still bring it a server.

    java -cp tla2tools.jar tlc2.TLC -metadir "$(mktemp -d)" -config specs/Start.cfg specs/Start.tla

`Start.cfg` has all three fixes and passes. `StartNoAgain`, `StartNoRedial` and `StartNoSame`
each leave one out and fail, so each is needed. The two `StartProbe` configs have to fail too:
they show that a second server comes after the first, and that a `kill-server` that only looks
can be in the way of one that starts.
