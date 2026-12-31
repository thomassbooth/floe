# Trip: going to an agent on another machine

Question: does a trip always end, with the newest layout and what was typed in the right window, whatever else happens on the way?

| Action | Code | One step because |
| --- | --- | --- |
| `Click` | `internal/adapter/ui/trip.go` `goTo`, `endTrip`, `travel` | one `Update` of the UI |
| `Leave` | `trip.go` `endTrip`, after a click elsewhere | one `Update` |
| `Serve` | `internal/service/agent_commands.go` `showWindow`, and `publish` in `actor.go` | the actor does nothing else in between |
| `Other` | any command that moves the focus: `FocusWindow`, a new window, a closed one | the same |
| `HearNews` | `internal/adapter/ui/view.go` `aside` with a `LayoutChanged`, `arrived` | one `Update` |
| `HearReply` | `trip.go` `tripAnswered`, `finishTrip` | one `Update` |
| `HearScreens` | `view.go` `ready`, `adopt` | one `Update` |

`news` is one layout, as a newer one takes the place of one not read yet (`domain.Supersedes`). Events, replies and
screens come over goroutines of their own, so any can be first.

Left out: other sessions, a lost connection, the limit of 5 seconds (a trip that hangs is one that runs into it),
and windows that close. For a trip, a target that closes is the same as one that loses the focus.

| Config | Fixes | Result |
| --- | --- | --- |
| `Trip` | none, as the code is | a trip hangs once another window gets the focus |
| `TripFixFocus` | a trip ends once its session shows | a trip still hangs if the user clicks again while the screens come |
| `TripFixKeep` | a new trip keeps the layout being fetched | still hangs as in `Trip` |
| `TripTyped` | both, but what was typed goes to the window with focus | it lands in the wrong window |
| `TripFixButLate` | both, and typed by the window's number | an old layout replaces a newer one |
| `TripFixed` | all four | holds, no states left |
| `TripProbe...` | | fail, as they should |

`make specs` runs them all. Run one with Java 11 or newer and `tla2tools.jar`, from https://github.com/tlaplus/tlaplus/releases:

```sh
java -cp tla2tools.jar tlc2.TLC -metadir "$(mktemp -d)" -config specs/TripFixed.cfg specs/Trip.tla
```
