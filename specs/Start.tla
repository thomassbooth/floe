------------------------------- MODULE Start -------------------------------
(* Clients that find or start the server while another one ends or is handed over
   to a newer release, and a floe kill-server that waits for its end. Not all have
   the same runtime directory, but all have one state directory. Start.md maps each
   action to the code. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Clients, Servers, None,
  Far,        \* the clients whose runtime directory is the other one
  Newer,      \* the clients of a newer release, to which an older server is to hand over
  MaxEnds,    \* how many servers may end
  Killers,    \* kill-server runs, or commands that look who holds the lock
  StateLock,  \* the server has a lock in the state directory too, and says there where it is
  Again,      \* fix: a client that finds no server while it dials starts one again
  Redial,     \* fix: a client whose server ends as it is greeted begins anew
  SameServer, \* fix: kill-server is done once another server holds the lock
  HeedsEnd    \* fix: a server that is told to end while it is handed over does

VARIABLES
  state,   \* of each server
  new,     \* the servers of the newer release
  told,    \* the servers that were told to end while they were handed over
  dir,     \* of each server, the runtime directory it was started with
  lock,    \* of each runtime directory, the server that holds the lock there, or None
  home,    \* the server that holds the lock in the state directory, or None
  looking, \* the killers that hold a lock in a runtime directory shared, as they look
  pc, at,  \* of each client, and the server it started or was accepted by
  kpc, aim, \* of each killer, and the server it told to stop
  ends

locks == <<dir, lock, home, looking>>
own == <<new, told>>
vars == <<state, own, dir, lock, home, looking, pc, at, kpc, aim, ends>>

Dirs == {"near", "far"}
DirOf(c) == IF c \in Far THEN "far" ELSE "near"

Init ==
  /\ state = [s \in Servers |-> "unborn"]
  /\ new = {}
  /\ told = {}
  /\ dir = [s \in Servers |-> "near"]
  /\ lock = [d \in Dirs |-> None]
  /\ home = None
  /\ looking = {}
  /\ pc = [c \in Clients |-> "dial"]
  /\ at = [c \in Clients |-> None]
  /\ kpc = [k \in Killers |-> "idle"]
  /\ aim = [k \in Killers |-> None]
  /\ ends = 0

\* While a server is handed over its socket takes connections, which wait there.
Listening == {s \in Servers : state[s] \in {"listening", "handing"}}
\* The servers that a client finds: the one that holds the lock in the state directory
\* and has written there where it is, or else one in the client's own directory.
Found(c) ==
  IF home # None /\ state[home] # "unwritten"
    THEN Listening \cap {home}
    ELSE {s \in Listening : dir[s] = DirOf(c)}

\* ---- clients ----

Dial(c) ==
  /\ pc[c] \in {"dial", "redial"}
  /\ \/ \E s \in Found(c) :
          /\ pc' = [pc EXCEPT ![c] = "greeting"]
          /\ at' = [at EXCEPT ![c] = s]
     \/ /\ Found(c) = {}
        /\ pc[c] = "dial" \/ Again
        /\ pc' = [pc EXCEPT ![c] = "spawn"]
        /\ UNCHANGED at
  /\ UNCHANGED <<own, state, locks, kpc, aim, ends>>

Spawn(c) ==
  /\ pc[c] = "spawn"
  /\ \E s \in Servers :
       /\ state[s] = "unborn"
       /\ state' = [state EXCEPT ![s] = "born"]
       /\ new' = IF c \in Newer THEN new \cup {s} ELSE new \ {s}
       /\ dir' = [dir EXCEPT ![s] = DirOf(c)]
       /\ at' = [at EXCEPT ![c] = s]
  /\ pc' = [pc EXCEPT ![c] = "await"]
  /\ UNCHANGED <<told, lock, home, looking, kpc, aim, ends>>

\* A server that was refused leaves nothing behind, so its name is free again.
HearReady(c) ==
  /\ pc[c] = "await"
  /\ state[at[c]] \in {"refused", "listening", "closing", "loose", "ended"}
  /\ pc' = [pc EXCEPT ![c] = "redial"]
  /\ state' = [state EXCEPT ![at[c]] = IF @ = "refused" THEN "unborn" ELSE @]
  /\ UNCHANGED <<own, at, locks, kpc, aim, ends>>

\* One that is refused as the server is newer than it, is told so.
Greet(c) ==
  /\ pc[c] = "greeting"
  /\ state[at[c]] # "handing"
  /\ pc' = [pc EXCEPT ![c] = IF state[at[c]] = "listening"
                               THEN IF (c \in Newer) = (at[c] \in new) THEN "served"
                                    ELSE IF c \in Newer THEN "asking" ELSE "told"
                             ELSE IF Redial THEN "dial" ELSE "failed"]
  /\ UNCHANGED <<state, own, locks, at, kpc, aim, ends>>

\* Who was refused as the server is older asks it to hand over. Whatever comes of that,
\* it dials again, also if the server has ended or someone else was first.
Ask(c) ==
  /\ pc[c] = "asking"
  /\ state[at[c]] # "handing"
  /\ IF state[at[c]] = "listening" /\ at[c] \notin new
       THEN /\ state' = [state EXCEPT ![at[c]] = "handing"]
            /\ pc' = [pc EXCEPT ![c] = "asked"]
       ELSE /\ pc' = [pc EXCEPT ![c] = "dial"]
            /\ UNCHANGED state
  /\ UNCHANGED <<own, locks, at, kpc, aim, ends>>

\* ---- servers ----

Acquire(s) ==
  /\ state[s] = "born"
  /\ IF lock[dir[s]] = None /\ \A k \in looking : dir[aim[k]] # dir[s]
       THEN /\ lock' = [lock EXCEPT ![dir[s]] = s]
            /\ state' = [state EXCEPT ![s] = IF StateLock THEN "half" ELSE "locked"]
       ELSE state' = [state EXCEPT ![s] = "refused"] /\ UNCHANGED lock
  /\ UNCHANGED <<own, dir, home, looking, pc, at, kpc, aim, ends>>

\* Whoever only looks is not in the way here, as the server tries for a moment.
AcquireState(s) ==
  /\ state[s] = "half"
  /\ IF home = None
       THEN home' = s /\ state' = [state EXCEPT ![s] = "unwritten"]
       ELSE state' = [state EXCEPT ![s] = "yielding"] /\ UNCHANGED home
  /\ UNCHANGED <<own, dir, lock, looking, pc, at, kpc, aim, ends>>

Yield(s) ==
  /\ state[s] = "yielding"
  /\ state' = [state EXCEPT ![s] = "refused"]
  /\ lock' = [lock EXCEPT ![dir[s]] = None]
  /\ UNCHANGED <<own, dir, home, looking, pc, at, kpc, aim, ends>>

Write(s) ==
  /\ state[s] = "unwritten"
  /\ state' = [state EXCEPT ![s] = "locked"]
  /\ UNCHANGED <<own, dir, lock, home, looking, pc, at, kpc, aim, ends>>

Listen(s) ==
  /\ state[s] = "locked"
  /\ state' = [state EXCEPT ![s] = "listening"]
  /\ UNCHANGED <<own, locks, pc, at, kpc, aim, ends>>

ReleaseState(s) ==
  /\ state[s] = "closing"
  /\ state' = [state EXCEPT ![s] = "loose"]
  /\ home' = IF home = s THEN None ELSE home
  /\ UNCHANGED <<own, dir, lock, looking, pc, at, kpc, aim, ends>>

Release(s) ==
  /\ state[s] = "loose"
  /\ state' = [state EXCEPT ![s] = "ended"]
  /\ lock' = [lock EXCEPT ![dir[s]] = None]
  /\ UNCHANGED <<own, dir, home, looking, pc, at, kpc, aim, ends>>

\* The last session ends.
End(s) ==
  /\ state[s] = "listening"
  /\ ends < MaxEnds
  /\ ends' = ends + 1
  /\ state' = [state EXCEPT ![s] = "closing"]
  /\ UNCHANGED <<own, locks, pc, at, kpc, aim>>

\* The newer floe goes on in the same process, with the same locks and socket. It cuts
\* the connections that the older one had accepted, but not those that wait.
TakenOver(s) ==
  /\ state[s] = "handing"
  /\ HeedsEnd => s \notin told
  /\ state' = [state EXCEPT ![s] = "listening"]
  /\ new' = new \cup {s}
  /\ told' = told \ {s}
  /\ \E cut \in SUBSET {c \in Clients : pc[c] = "greeting" /\ at[c] = s} :
       pc' = [c \in Clients |-> IF at[c] = s /\ pc[c] = "asked" THEN "dial"
                                ELSE IF c \in cut THEN IF Redial THEN "dial" ELSE "failed"
                                ELSE pc[c]]
  /\ UNCHANGED <<locks, at, kpc, aim, ends>>

\* The newer floe cannot take over, or the server was told to end before the last step.
\* Its client asks the user what to do, who leaves things as they are.
NotTakenOver(s) ==
  /\ state[s] = "handing"
  /\ state' = [state EXCEPT ![s] = IF s \in told THEN "closing" ELSE "listening"]
  /\ told' = told \ {s}
  /\ pc' = [c \in Clients |-> IF at[c] = s /\ pc[c] = "asked" THEN "told" ELSE pc[c]]
  /\ UNCHANGED <<new, locks, at, kpc, aim, ends>>

\* Told to end at the last step, the process ends at once, and lets go of all it holds.
EndedAtOnce(s) ==
  /\ state[s] = "handing"
  /\ s \in told
  /\ HeedsEnd
  /\ state' = [state EXCEPT ![s] = "ended"]
  /\ told' = told \ {s}
  /\ lock' = [lock EXCEPT ![dir[s]] = None]
  /\ home' = IF home = s THEN None ELSE home
  /\ pc' = [c \in Clients |-> IF at[c] = s /\ pc[c] = "asked" THEN "dial" ELSE pc[c]]
  /\ UNCHANGED <<new, dir, looking, at, kpc, aim, ends>>

\* ---- kill-server ----

Kill(k) ==
  /\ kpc[k] = "idle"
  /\ ends < MaxEnds
  /\ \E s \in Listening :
       /\ s \in {home, lock["near"]}
       /\ aim' = [aim EXCEPT ![k] = s]
       /\ IF state[s] = "handing"
            THEN told' = told \cup {s} /\ UNCHANGED state
            ELSE state' = [state EXCEPT ![s] = "closing"] /\ UNCHANGED told
  /\ ends' = ends + 1
  /\ kpc' = [kpc EXCEPT ![k] = "waiting"]
  /\ UNCHANGED new
  /\ UNCHANGED <<locks, pc, at>>

\* Looking takes the lock shared if it can, and lets go of it a moment later. The
\* server lets go of the one in the state directory first, and has it no more then.
Look(k) ==
  /\ kpc[k] = "waiting"
  /\ home # aim[k]
  /\ LET holder == lock[dir[aim[k]]] IN
     \/ /\ holder = None
        /\ looking' = looking \cup {k}
        /\ kpc' = [kpc EXCEPT ![k] = "letgo"]
     \/ /\ SameServer
        /\ holder \notin {None, aim[k]}
        /\ kpc' = [kpc EXCEPT ![k] = "done"]
        /\ UNCHANGED looking
  /\ UNCHANGED <<own, state, dir, lock, home, pc, at, aim, ends>>

LetGo(k) ==
  /\ kpc[k] = "letgo"
  /\ looking' = looking \ {k}
  /\ kpc' = [kpc EXCEPT ![k] = "done"]
  /\ UNCHANGED <<own, state, dir, lock, home, pc, at, aim, ends>>

System ==
  \/ \E c \in Clients : Dial(c) \/ Spawn(c) \/ HearReady(c) \/ Greet(c) \/ Ask(c)
  \/ \E s \in Servers : Acquire(s) \/ AcquireState(s) \/ Yield(s) \/ Write(s)
                         \/ Listen(s) \/ ReleaseState(s) \/ Release(s)
                         \/ TakenOver(s) \/ NotTakenOver(s) \/ EndedAtOnce(s)
  \/ \E k \in Killers : Look(k) \/ LetGo(k)

Next ==
  \/ System
  \/ \E s \in Servers : End(s)
  \/ \E k \in Killers : Kill(k)

Spec == Init /\ [][Next]_vars

\* ---- rules ----

Quiet == ~ENABLED System

\* Whoever starts floe gets a server.
NoneFails     == \A c \in Clients : pc[c] # "failed"
EveryoneServed == Quiet => \A c \in Clients : pc[c] \in {"served", "failed", "told"}
\* kill-server comes to an end once the server it stopped has.
KillReturns   == Quiet => \A k \in Killers : kpc[k] \in {"idle", "done"}
\* Of those that read and save what is in the state directory.
OneServer     == Cardinality({s \in Servers : state[s] \in {"unwritten", "locked", "listening", "handing", "closing"}}) <= 1

\* ---- probes, each of which must fail ----

ProbeSecondServer  == \A s \in Servers : state[s] = "ended" => Listening = {}
ProbeUpgrade       == ~\E s \in new : \E c, o \in Clients : at[c] = s /\ at[o] = s /\ pc[c] = "served" /\ pc[o] = "served" /\ c \in Newer /\ o \notin Newer
ProbeRefusedByLook == \A s \in Servers : state[s] = "born" /\ lock[dir[s]] = None => looking = {}
=============================================================================
