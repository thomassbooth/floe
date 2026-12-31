-------------------------------- MODULE Trip --------------------------------
(* Going to window 3 of a session on another machine, whose other window is  *)
(* 4, while someone else there turns to 4 or closes 3, and the user clicks   *)
(* again or goes back. Trip.md says which action stands for which code.      *)
EXTENDS Naturals, Sequences

CONSTANTS MaxClicks, MaxOthers, MaxLeaves,
          AnyFocus,   \* fix: a trip ends once its session shows, whatever has focus, or its window is gone
          ByName,     \* fix: what was typed on the way goes to the window by its number
          KeepNews,   \* fix: a new trip keeps the layout that is being fetched
          LateNews    \* fix: a newer layout replaces the one being fetched, trip or not

None == 0
Target == 3
Closed == 5   \* the layout in which 4 has the focus and 3 is no more
Turn == 0     \* what is asked on arriving at another window, for which nobody waits

VARIABLES focus, attached,                 \* the server there
          asks, news, replies, screens,    \* on their way: news is the last layout not read
          trip, accepted, heard, incoming, fetching, known, layout, shown, \* the client
          typed,                           \* the window that got what was typed on the way
          said,                            \* floe says that the window is gone
          clicks, others, leaves

server == <<focus, attached>>
bounds == <<clicks, others, leaves>>
vars == <<focus, attached, asks, news, replies, screens, trip, accepted, heard, incoming,
          fetching, known, layout, shown, typed, said, clicks, others, leaves>>

Init == /\ focus = 4 /\ attached = FALSE
        /\ asks = <<>> /\ news = None /\ replies = {} /\ screens = 0
        /\ trip = 0 /\ accepted = FALSE /\ heard = FALSE /\ incoming = None /\ fetching = FALSE
        /\ known = FALSE /\ layout = None /\ shown = FALSE /\ typed = None /\ said = FALSE
        /\ clicks = 0 /\ others = 0 /\ leaves = 0

\* since is whether l, or one before it, came on the way. In an older one, another
\* window has the focus only if a newer one is still to come.
Arrives(l, since) == l = Target \/ (AnyFocus /\ since /\ l # None)
Gone(l, since) == AnyFocus /\ since /\ l = Closed

\* What endTrip leaves: a layout whose screens are here is taken over.
Settled == trip # 0 /\ incoming # None /\ ~fetching

Click ==
    /\ clicks < MaxClicks /\ ~shown
    /\ clicks' = clicks + 1
    /\ trip' = clicks + 1 /\ accepted' = FALSE /\ heard' = FALSE /\ said' = FALSE
    /\ asks' = Append(asks, clicks + 1)
    /\ known' = (known \/ Settled)
    /\ layout' = IF Settled THEN incoming ELSE layout
    /\ incoming' = IF KeepNews /\ ~Settled THEN incoming ELSE None
    /\ fetching' = (KeepNews /\ fetching)
    /\ UNCHANGED <<server, news, replies, screens, shown, typed, others, leaves>>

Leave ==
    /\ leaves < MaxLeaves /\ (trip # 0 \/ shown)
    /\ leaves' = leaves + 1
    /\ trip' = 0 /\ accepted' = FALSE /\ shown' = FALSE
    /\ known' = (known \/ Settled)
    /\ layout' = IF Settled THEN incoming ELSE layout
    /\ incoming' = IF Settled THEN None ELSE incoming
    /\ UNCHANGED <<server, asks, news, replies, screens, heard, fetching, typed, said, clicks, others>>

Other ==
    /\ others < MaxOthers
    /\ others' = others + 1
    /\ \/ focus = Target /\ focus' = 4
       \/ focus # Closed /\ focus' = Closed
    /\ news' = IF attached THEN focus' ELSE news
    /\ UNCHANGED <<attached, asks, replies, screens, trip, accepted, heard, incoming, fetching, known, layout, shown, typed, said, clicks, leaves>>

\* A reply is the trip and whether the server took it there. Floe says of the
\* window that is asked for on arriving, too, that it is gone.
Serve ==
    /\ asks # <<>>
    /\ asks' = Tail(asks)
    /\ LET ok == focus # Closed IN
       /\ replies' = IF Head(asks) = Turn /\ ok THEN replies ELSE replies \cup {<<Head(asks), ok>>}
       /\ news' = IF ok /\ (focus # Target \/ ~attached) THEN Target ELSE news
       /\ focus' = IF ok THEN Target ELSE focus
       /\ attached' = (attached \/ ok)
    /\ UNCHANGED <<screens, trip, accepted, heard, incoming, fetching, known, layout, shown, typed, said, bounds>>

\* What endTrip leaves of l, the newest layout, with its screens here or not.
Keep(l, has) ==
    /\ known' = (known \/ (l # None /\ has))
    /\ layout' = IF l # None /\ has THEN l ELSE layout
    /\ incoming' = IF has THEN None ELSE l
    /\ fetching' = (l # None /\ ~has)

\* The client after it has taken in l, with its screens here or not.
Finish(l, has) ==
    IF trip # 0 /\ accepted' /\ Gone(l, heard')
    THEN trip' = 0 /\ said' = TRUE /\ Keep(l, has) /\ UNCHANGED <<asks, shown, typed>>
    ELSE IF trip # 0 /\ accepted' /\ has /\ Arrives(l, heard')
    THEN /\ trip' = 0 /\ shown' = TRUE /\ Keep(IF ByName THEN Target ELSE l, TRUE)
         /\ typed' = IF ByName THEN Target ELSE l
         /\ asks' = IF ByName /\ l # Target THEN Append(asks, Turn) ELSE asks
         /\ UNCHANGED said
    ELSE /\ incoming' = l /\ fetching' = (l # None /\ ~has)
         /\ UNCHANGED <<asks, trip, shown, known, layout, typed, said>>

HearNews ==
    /\ news # None
    /\ news' = None
    /\ accepted' = accepted
    /\ heard' = (heard \/ trip # 0)
    /\ IF ~shown /\ (~known \/ (trip # 0 /\ (incoming # None \/ Arrives(news, TRUE))) \/ (LateNews /\ incoming # None))
       THEN /\ Finish(news, FALSE)
            /\ screens' = IF fetching THEN screens ELSE screens + 1
       ELSE /\ layout' = news
            /\ UNCHANGED <<asks, trip, incoming, fetching, screens, known, shown, typed, said>>
    /\ UNCHANGED <<server, replies, bounds>>

HearReply ==
    \E r \in replies :
        /\ replies' = replies \ {r}
        /\ heard' = heard
        /\ IF r[1] = Turn
           THEN said' = TRUE /\ UNCHANGED <<asks, screens, trip, accepted, incoming, fetching, known, layout, shown, typed>>
           ELSE IF r[1] # trip
           THEN UNCHANGED <<asks, screens, trip, accepted, incoming, fetching, known, layout, shown, typed, said>>
           ELSE IF ~r[2]
           THEN /\ trip' = 0 /\ said' = TRUE /\ accepted' = FALSE
                /\ Keep(incoming, incoming # None /\ ~fetching)
                /\ UNCHANGED <<asks, screens, shown, typed>>
           ELSE /\ accepted' = TRUE
                /\ IF known /\ incoming = None /\ Arrives(layout, heard)
                   THEN /\ incoming' = layout /\ fetching' = TRUE /\ screens' = screens + 1
                        /\ UNCHANGED <<asks, trip, known, layout, shown, typed, said>>
                   ELSE Finish(incoming, incoming # None /\ ~fetching) /\ UNCHANGED screens
        /\ UNCHANGED <<server, news, bounds>>

HearScreens ==
    /\ screens > 0
    /\ screens' = screens - 1
    /\ accepted' = accepted /\ heard' = heard
    /\ IF incoming = None
       THEN UNCHANGED <<asks, trip, incoming, fetching, known, layout, shown, typed, said>>
       ELSE IF trip # 0 THEN Finish(incoming, TRUE)
       ELSE Keep(incoming, TRUE) /\ UNCHANGED <<asks, trip, shown, typed, said>>
    /\ UNCHANGED <<server, news, replies, bounds>>

System == Serve \/ HearNews \/ HearReply \/ HearScreens
Next == Click \/ Leave \/ Other \/ System
Spec == Init /\ [][Next]_vars
-----------------------------------------------------------------------------
Quiet == ~ENABLED System

TripsEnd == Quiet => trip = 0
NewestLayout == Quiet /\ known => layout = focus
TypedInTarget == typed \in {None, Target}
\* A user who did not go back is there, or knows why not.
ArrivesOrSays == Quiet /\ clicks > 0 /\ leaves = 0 => shown \/ said

ProbeNeverArrives == ~shown
ProbeNeverTurnsBack == ~(shown /\ \E i \in DOMAIN asks : asks[i] = Turn)
ProbeNoOldScreens == ~(screens > 1)
ProbeNoLayoutLeftBehind == ~(trip = 0 /\ incoming # None)
=============================================================================
