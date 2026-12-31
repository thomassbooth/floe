-------------------------------- MODULE Trip --------------------------------
(* Going to window 3 of a session on another machine, whose other window is  *)
(* 4, while someone else there turns to 4 and the user clicks again or goes  *)
(* back. Trip.md says which action stands for which code.                    *)
EXTENDS Naturals, Sequences

CONSTANTS MaxClicks, MaxOthers, MaxLeaves,
          AnyFocus,   \* fix: a trip ends once its session shows, whatever has focus
          ByName,     \* fix: what was typed on the way goes to the window by its number
          KeepNews,   \* fix: a new trip keeps the layout that is being fetched
          LateNews    \* fix: a newer layout replaces the one being fetched, trip or not

None == 0
Target == 3

VARIABLES focus, attached,                 \* the server there
          asks, news, replies, screens,    \* on their way: news is the last layout not read
          trip, accepted, incoming, fetching, known, layout, shown, \* the client
          typed,                           \* the window that got what was typed on the way
          clicks, others, leaves

server == <<focus, attached>>
bounds == <<clicks, others, leaves>>
vars == <<focus, attached, asks, news, replies, screens, trip, accepted, incoming,
          fetching, known, layout, shown, typed, clicks, others, leaves>>

Init == /\ focus = 4 /\ attached = FALSE
        /\ asks = <<>> /\ news = None /\ replies = {} /\ screens = 0
        /\ trip = 0 /\ accepted = FALSE /\ incoming = None /\ fetching = FALSE
        /\ known = FALSE /\ layout = None /\ shown = FALSE /\ typed = None
        /\ clicks = 0 /\ others = 0 /\ leaves = 0

Arrives(l) == l # None /\ (AnyFocus \/ l = Target)

\* What endTrip leaves: a layout whose screens are here is taken over.
Settled == trip # 0 /\ incoming # None /\ ~fetching

Click ==
    /\ clicks < MaxClicks /\ ~shown
    /\ clicks' = clicks + 1
    /\ trip' = clicks + 1 /\ accepted' = FALSE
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
    /\ UNCHANGED <<server, asks, news, replies, screens, fetching, typed, clicks, others>>

Other ==
    /\ others < MaxOthers /\ focus # 4
    /\ others' = others + 1
    /\ focus' = 4
    /\ news' = IF attached THEN 4 ELSE news
    /\ UNCHANGED <<attached, asks, replies, screens, trip, accepted, incoming, fetching, known, layout, shown, typed, clicks, leaves>>

Serve ==
    /\ asks # <<>>
    /\ asks' = Tail(asks)
    /\ replies' = replies \cup {Head(asks)}
    /\ news' = IF focus # Target \/ ~attached THEN Target ELSE news
    /\ focus' = Target /\ attached' = TRUE
    /\ UNCHANGED <<screens, trip, accepted, incoming, fetching, known, layout, shown, typed, bounds>>

\* The client after it has taken in l, with its screens here or not.
Finish(l, has) ==
    IF trip # 0 /\ accepted' /\ has /\ Arrives(l)
    THEN /\ trip' = 0 /\ shown' = TRUE /\ known' = TRUE /\ layout' = l
         /\ incoming' = None /\ fetching' = FALSE
         /\ typed' = IF ByName THEN Target ELSE l
    ELSE /\ incoming' = l /\ fetching' = (l # None /\ ~has)
         /\ UNCHANGED <<trip, shown, known, layout, typed>>

HearNews ==
    /\ news # None
    /\ news' = None
    /\ IF ~shown /\ (~known \/ (trip # 0 /\ (incoming # None \/ Arrives(news))) \/ (LateNews /\ incoming # None))
       THEN /\ incoming' = news /\ fetching' = TRUE
            /\ screens' = IF fetching THEN screens ELSE screens + 1
            /\ UNCHANGED layout
       ELSE /\ layout' = news
            /\ UNCHANGED <<incoming, fetching, screens>>
    /\ UNCHANGED <<server, asks, replies, trip, accepted, known, shown, typed, bounds>>

HearReply ==
    \E id \in replies :
        /\ replies' = replies \ {id}
        /\ IF id # trip
           THEN UNCHANGED <<screens, trip, accepted, incoming, fetching, known, layout, shown, typed>>
           ELSE /\ accepted' = TRUE
                /\ IF known /\ incoming = None /\ Arrives(layout)
                   THEN /\ incoming' = layout /\ fetching' = TRUE /\ screens' = screens + 1
                        /\ UNCHANGED <<trip, known, layout, shown, typed>>
                   ELSE Finish(incoming, incoming # None /\ ~fetching) /\ UNCHANGED screens
        /\ UNCHANGED <<server, asks, news, bounds>>

HearScreens ==
    /\ screens > 0
    /\ screens' = screens - 1
    /\ accepted' = accepted
    /\ IF incoming = None
       THEN UNCHANGED <<trip, incoming, fetching, known, layout, shown, typed>>
       ELSE IF trip # 0 THEN Finish(incoming, TRUE)
       ELSE /\ known' = TRUE /\ layout' = incoming
            /\ incoming' = None /\ fetching' = FALSE
            /\ UNCHANGED <<trip, shown, typed>>
    /\ UNCHANGED <<server, asks, news, replies, bounds>>

System == Serve \/ HearNews \/ HearReply \/ HearScreens
Next == Click \/ Leave \/ Other \/ System
Spec == Init /\ [][Next]_vars
-----------------------------------------------------------------------------
Quiet == ~ENABLED System

TripsEnd == Quiet => trip = 0
NewestLayout == Quiet /\ known => layout = focus
TypedInTarget == typed \in {None, Target}

ProbeNeverArrives == ~shown
ProbeNoOldScreens == ~(screens > 1)
ProbeNoLayoutLeftBehind == ~(trip = 0 /\ incoming # None)
=============================================================================
