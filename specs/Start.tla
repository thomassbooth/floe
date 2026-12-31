------------------------------- MODULE Start -------------------------------
(* Clients that find or start the server while another one ends, and a floe
   kill-server that waits for that. Start.md maps each action to the code. *)
EXTENDS Naturals, FiniteSets

CONSTANTS
  Clients, Servers, None,
  MaxEnds,    \* how many servers may end
  Killers,    \* kill-server runs, or commands that look who holds the lock
  Again,      \* fix: a client that finds no server while it dials starts one again
  Redial,     \* fix: a client whose server ends as it is greeted begins anew
  SameServer  \* fix: kill-server is done once another server holds the lock

VARIABLES
  state,   \* of each server
  lock,    \* the server that holds the lock file, or None
  looking, \* the killers that hold it shared, for as long as they look
  pc, at,  \* of each client, and the server it started or was accepted by
  kpc, aim, \* of each killer, and the server it told to stop
  ends

vars == <<state, lock, looking, pc, at, kpc, aim, ends>>

Init ==
  /\ state = [s \in Servers |-> "unborn"]
  /\ lock = None
  /\ looking = {}
  /\ pc = [c \in Clients |-> "dial"]
  /\ at = [c \in Clients |-> None]
  /\ kpc = [k \in Killers |-> "idle"]
  /\ aim = [k \in Killers |-> None]
  /\ ends = 0

Listening == {s \in Servers : state[s] = "listening"}

\* ---- clients ----

Dial(c) ==
  /\ pc[c] \in {"dial", "redial"}
  /\ \/ \E s \in Listening :
          /\ pc' = [pc EXCEPT ![c] = "greeting"]
          /\ at' = [at EXCEPT ![c] = s]
     \/ /\ Listening = {}
        /\ pc[c] = "dial" \/ Again
        /\ pc' = [pc EXCEPT ![c] = "spawn"]
        /\ UNCHANGED at
  /\ UNCHANGED <<state, lock, looking, kpc, aim, ends>>

Spawn(c) ==
  /\ pc[c] = "spawn"
  /\ \E s \in Servers :
       /\ state[s] = "unborn"
       /\ state' = [state EXCEPT ![s] = "born"]
       /\ at' = [at EXCEPT ![c] = s]
  /\ pc' = [pc EXCEPT ![c] = "await"]
  /\ UNCHANGED <<lock, looking, kpc, aim, ends>>

\* A server that was refused leaves nothing behind, so its name is free again.
HearReady(c) ==
  /\ pc[c] = "await"
  /\ state[at[c]] \in {"refused", "listening", "closing", "ended"}
  /\ pc' = [pc EXCEPT ![c] = "redial"]
  /\ state' = [state EXCEPT ![at[c]] = IF @ = "refused" THEN "unborn" ELSE @]
  /\ UNCHANGED <<at, lock, looking, kpc, aim, ends>>

Greet(c) ==
  /\ pc[c] = "greeting"
  /\ pc' = [pc EXCEPT ![c] = IF state[at[c]] = "listening" THEN "served"
                             ELSE IF Redial THEN "dial" ELSE "failed"]
  /\ UNCHANGED <<state, lock, looking, at, kpc, aim, ends>>

\* ---- servers ----

Acquire(s) ==
  /\ state[s] = "born"
  /\ IF lock = None /\ looking = {}
       THEN lock' = s /\ state' = [state EXCEPT ![s] = "locked"]
       ELSE state' = [state EXCEPT ![s] = "refused"] /\ UNCHANGED lock
  /\ UNCHANGED <<looking, pc, at, kpc, aim, ends>>

Listen(s) ==
  /\ state[s] = "locked"
  /\ state' = [state EXCEPT ![s] = "listening"]
  /\ UNCHANGED <<lock, looking, pc, at, kpc, aim, ends>>

Release(s) ==
  /\ state[s] = "closing"
  /\ state' = [state EXCEPT ![s] = "ended"]
  /\ lock' = None
  /\ UNCHANGED <<looking, pc, at, kpc, aim, ends>>

\* The last session ends.
End(s) ==
  /\ state[s] = "listening"
  /\ ends < MaxEnds
  /\ ends' = ends + 1
  /\ state' = [state EXCEPT ![s] = "closing"]
  /\ UNCHANGED <<lock, looking, pc, at, kpc, aim>>

\* ---- kill-server ----

Kill(k) ==
  /\ kpc[k] = "idle"
  /\ ends < MaxEnds
  /\ lock # None
  /\ state[lock] = "listening"
  /\ ends' = ends + 1
  /\ aim' = [aim EXCEPT ![k] = lock]
  /\ state' = [state EXCEPT ![lock] = "closing"]
  /\ kpc' = [kpc EXCEPT ![k] = "waiting"]
  /\ UNCHANGED <<lock, looking, pc, at>>

\* Looking takes the lock shared if it can, and lets go of it a moment later.
Look(k) ==
  /\ kpc[k] = "waiting"
  /\ \/ /\ lock = None
        /\ looking' = looking \cup {k}
        /\ kpc' = [kpc EXCEPT ![k] = "letgo"]
     \/ /\ SameServer
        /\ lock \notin {None, aim[k]}
        /\ kpc' = [kpc EXCEPT ![k] = "done"]
        /\ UNCHANGED looking
  /\ UNCHANGED <<state, lock, pc, at, aim, ends>>

LetGo(k) ==
  /\ kpc[k] = "letgo"
  /\ looking' = looking \ {k}
  /\ kpc' = [kpc EXCEPT ![k] = "done"]
  /\ UNCHANGED <<state, lock, pc, at, aim, ends>>

System ==
  \/ \E c \in Clients : Dial(c) \/ Spawn(c) \/ HearReady(c) \/ Greet(c)
  \/ \E s \in Servers : Acquire(s) \/ Listen(s) \/ Release(s)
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
OneServer     == Cardinality({s \in Servers : state[s] \in {"locked", "listening", "closing"}}) <= 1

\* ---- probes, each of which must fail ----

ProbeSecondServer  == \A s \in Servers : state[s] = "ended" => Listening = {}
ProbeRefusedByLook == \A s \in Servers : state[s] = "born" /\ lock = None => looking = {}
=============================================================================
