------------------------------- MODULE Start -------------------------------
(* Clients that find or start the server while another one ends, and a floe
   kill-server that waits for that. Not all have the same runtime directory, but
   all have one state directory. Start.md maps each action to the code. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Clients, Servers, None,
  Far,        \* the clients whose runtime directory is the other one
  MaxEnds,    \* how many servers may end
  Killers,    \* kill-server runs, or commands that look who holds the lock
  StateLock,  \* the server has a lock in the state directory too, and says there where it is
  Again,      \* fix: a client that finds no server while it dials starts one again
  Redial,     \* fix: a client whose server ends as it is greeted begins anew
  SameServer  \* fix: kill-server is done once another server holds the lock

VARIABLES
  state,   \* of each server
  dir,     \* of each server, the runtime directory it was started with
  lock,    \* of each runtime directory, the server that holds the lock there, or None
  home,    \* the server that holds the lock in the state directory, or None
  looking, \* the killers that hold a lock in a runtime directory shared, as they look
  pc, at,  \* of each client, and the server it started or was accepted by
  kpc, aim, \* of each killer, and the server it told to stop
  ends

locks == <<dir, lock, home, looking>>
vars == <<state, dir, lock, home, looking, pc, at, kpc, aim, ends>>

Dirs == {"near", "far"}
DirOf(c) == IF c \in Far THEN "far" ELSE "near"

Init ==
  /\ state = [s \in Servers |-> "unborn"]
  /\ dir = [s \in Servers |-> "near"]
  /\ lock = [d \in Dirs |-> None]
  /\ home = None
  /\ looking = {}
  /\ pc = [c \in Clients |-> "dial"]
  /\ at = [c \in Clients |-> None]
  /\ kpc = [k \in Killers |-> "idle"]
  /\ aim = [k \in Killers |-> None]
  /\ ends = 0

Listening == {s \in Servers : state[s] = "listening"}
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
  /\ UNCHANGED <<state, locks, kpc, aim, ends>>

Spawn(c) ==
  /\ pc[c] = "spawn"
  /\ \E s \in Servers :
       /\ state[s] = "unborn"
       /\ state' = [state EXCEPT ![s] = "born"]
       /\ dir' = [dir EXCEPT ![s] = DirOf(c)]
       /\ at' = [at EXCEPT ![c] = s]
  /\ pc' = [pc EXCEPT ![c] = "await"]
  /\ UNCHANGED <<lock, home, looking, kpc, aim, ends>>

\* A server that was refused leaves nothing behind, so its name is free again.
HearReady(c) ==
  /\ pc[c] = "await"
  /\ state[at[c]] \in {"refused", "listening", "closing", "loose", "ended"}
  /\ pc' = [pc EXCEPT ![c] = "redial"]
  /\ state' = [state EXCEPT ![at[c]] = IF @ = "refused" THEN "unborn" ELSE @]
  /\ UNCHANGED <<at, locks, kpc, aim, ends>>

Greet(c) ==
  /\ pc[c] = "greeting"
  /\ pc' = [pc EXCEPT ![c] = IF state[at[c]] = "listening" THEN "served"
                             ELSE IF Redial THEN "dial" ELSE "failed"]
  /\ UNCHANGED <<state, locks, at, kpc, aim, ends>>

\* ---- servers ----

Acquire(s) ==
  /\ state[s] = "born"
  /\ IF lock[dir[s]] = None /\ \A k \in looking : dir[aim[k]] # dir[s]
       THEN /\ lock' = [lock EXCEPT ![dir[s]] = s]
            /\ state' = [state EXCEPT ![s] = IF StateLock THEN "half" ELSE "locked"]
       ELSE state' = [state EXCEPT ![s] = "refused"] /\ UNCHANGED lock
  /\ UNCHANGED <<dir, home, looking, pc, at, kpc, aim, ends>>

\* Whoever only looks is not in the way here, as the server tries for a moment.
AcquireState(s) ==
  /\ state[s] = "half"
  /\ IF home = None
       THEN home' = s /\ state' = [state EXCEPT ![s] = "unwritten"]
       ELSE state' = [state EXCEPT ![s] = "yielding"] /\ UNCHANGED home
  /\ UNCHANGED <<dir, lock, looking, pc, at, kpc, aim, ends>>

Yield(s) ==
  /\ state[s] = "yielding"
  /\ state' = [state EXCEPT ![s] = "refused"]
  /\ lock' = [lock EXCEPT ![dir[s]] = None]
  /\ UNCHANGED <<dir, home, looking, pc, at, kpc, aim, ends>>

Write(s) ==
  /\ state[s] = "unwritten"
  /\ state' = [state EXCEPT ![s] = "locked"]
  /\ UNCHANGED <<dir, lock, home, looking, pc, at, kpc, aim, ends>>

Listen(s) ==
  /\ state[s] = "locked"
  /\ state' = [state EXCEPT ![s] = "listening"]
  /\ UNCHANGED <<locks, pc, at, kpc, aim, ends>>

ReleaseState(s) ==
  /\ state[s] = "closing"
  /\ state' = [state EXCEPT ![s] = "loose"]
  /\ home' = IF home = s THEN None ELSE home
  /\ UNCHANGED <<dir, lock, looking, pc, at, kpc, aim, ends>>

Release(s) ==
  /\ state[s] = "loose"
  /\ state' = [state EXCEPT ![s] = "ended"]
  /\ lock' = [lock EXCEPT ![dir[s]] = None]
  /\ UNCHANGED <<dir, home, looking, pc, at, kpc, aim, ends>>

\* The last session ends.
End(s) ==
  /\ state[s] = "listening"
  /\ ends < MaxEnds
  /\ ends' = ends + 1
  /\ state' = [state EXCEPT ![s] = "closing"]
  /\ UNCHANGED <<locks, pc, at, kpc, aim>>

\* ---- kill-server ----

Kill(k) ==
  /\ kpc[k] = "idle"
  /\ ends < MaxEnds
  /\ \E s \in Listening :
       /\ s \in {home, lock["near"]}
       /\ aim' = [aim EXCEPT ![k] = s]
       /\ state' = [state EXCEPT ![s] = "closing"]
  /\ ends' = ends + 1
  /\ kpc' = [kpc EXCEPT ![k] = "waiting"]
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
  /\ UNCHANGED <<state, dir, lock, home, pc, at, aim, ends>>

LetGo(k) ==
  /\ kpc[k] = "letgo"
  /\ looking' = looking \ {k}
  /\ kpc' = [kpc EXCEPT ![k] = "done"]
  /\ UNCHANGED <<state, dir, lock, home, pc, at, aim, ends>>

System ==
  \/ \E c \in Clients : Dial(c) \/ Spawn(c) \/ HearReady(c) \/ Greet(c)
  \/ \E s \in Servers : Acquire(s) \/ AcquireState(s) \/ Yield(s) \/ Write(s)
                         \/ Listen(s) \/ ReleaseState(s) \/ Release(s)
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
EveryoneServed == Quiet => \A c \in Clients : pc[c] \in {"served", "failed"}
\* kill-server comes to an end once the server it stopped has.
KillReturns   == Quiet => \A k \in Killers : kpc[k] \in {"idle", "done"}
\* Of those that read and save what is in the state directory.
OneServer     == Cardinality({s \in Servers : state[s] \in {"unwritten", "locked", "listening", "closing"}}) <= 1

\* ---- probes, each of which must fail ----

ProbeSecondServer  == \A s \in Servers : state[s] = "ended" => Listening = {}
ProbeRefusedByLook == \A s \in Servers : state[s] = "born" /\ lock[dir[s]] = None => looking = {}
=============================================================================
