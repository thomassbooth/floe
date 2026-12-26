-- A subagent in the background says something between the agent's answer and
-- the end of its turn.
local function said(text)
  return { role = "assistant", content = { { type = "text", text = text } } }
end
return {
  { "SessionFocusChanged", { session_id = "s1" } },
  { "TurnStart", { session_id = "s1", text = "Look into it" } },
  { "TurnComplete", { session_id = "s1", message = said("It is the cache.") } },
  { "TurnComplete", { session_id = "s1", id = "t1", message = said("I read three files.") } },
  { "TurnEnd", { session_id = "s1", reason = "finished" } },
}
