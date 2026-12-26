-- A session with two subagents at work, left for another and come back to.
local main = { id = "main", session = "s1", name = "main", focused = true }
return {
  { "SessionFocusChanged", { session_id = "s1" } },
  { "TurnStart", { session_id = "s1", text = "Look into it" } },
  { "TaskStatusChanged", { session_id = "s1", id = "t1", name = "Look around", status = "working" } },
  { "SessionFocusChanged", { session_id = "s2", previous_session_id = "s1" }, tasks = { s2 = { main } } },
  { "TaskStatusChanged", { session_id = "s1", id = "t2", name = "Read the docs", status = "working" } },
  {
    "SessionFocusChanged",
    { session_id = "s1", previous_session_id = "s2" },
    tasks = {
      s1 = {
        main,
        { id = "t1", session = "k1", name = "Look around", status = "working", tool = "task" },
        { id = "t2", session = "k2", name = "Read the docs", status = "working", tool = "task" },
        { id = "t3", session = "k3", name = "Count the tests", status = "done", tool = "task" },
        { id = "b1", session = "s1", name = "make watch", status = "working", tool = "bash" },
        { id = "w1", session = "s1", name = "Both", status = "working", tool = "task", wrapper = true },
        { id = "p1", session = "p1", name = "Review", status = "working", plugin = "reviewer" },
      },
    },
  },
}
