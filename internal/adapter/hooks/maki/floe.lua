-- Installed by floe: "floe agent install maki" writes this file again, and
-- "floe agent uninstall maki" takes it out.

-- This runs inside Maki, so nothing here may throw, wait or answer for the user.

local pane = maki.uv.os_getenv("FLOE_PANE")
if not pane or pane == "" then
  return
end

-- A job of Maki's has no stdin, and Linux limits how long one variable can be.
local REPORT = 'printf %s "$FLOE_SAYS" | "${FLOE_BIN:-floe}" agent report --hook --kind maki'
local MAX_SAID = 64 * 1024
local MAX_QUEUED = 1000

local queue, passing = {}, false

-- One at a time, as floe goes by the order in which it hears.
local function pass_on()
  while #queue > 0 do
    local ok, job = pcall(maki.fn.jobstart, { "/bin/sh", "-c", REPORT }, {
      cwd = "/",
      env = { FLOE_SAYS = table.remove(queue, 1) },
      scope = "plugin",
      stdout = false,
      stderr = false,
      on_exit = pass_on,
    })
    if ok and job then
      return
    end
  end
  passing = false
end

local function send(event)
  local said = maki.json.encode(event)
  if #said > MAX_SAID then
    event.input, event.text = nil, nil
    said = maki.json.encode(event)
  end
  if #queue >= MAX_QUEUED then
    return
  end
  queue[#queue + 1] = said
  if not passing then
    passing = true
    pass_on()
  end
end

-- Maki runs several sessions at once and shows one, which is the one that floe
-- hears of. shown is its ID, and sessions has what each would have to say
-- if it came to show: whether it works, and what it has asked, by the call, until
-- that is done.
local shown
local sessions = {}

local function session(id)
  sessions[id] = sessions[id] or { asks = {} }
  return sessions[id]
end

local function say(event)
  shown = shown or maki.session.current()
  if event.session_id == shown then
    send(event)
  end
end

local function show(id)
  if not id or id == shown then
    return
  end
  shown = id
  send({ event = "SessionFocusChanged", session_id = id, cwd = maki.uv.cwd() })
  local now = session(id)
  if now.works then
    send({ event = "TurnStart", session_id = id, text = now.text })
  end
  -- What its subagents did while it did not show was not told, nor that those of
  -- the session before are no longer on screen.
  local listed, tasks = pcall(function()
    local tasks = {}
    for _, task in ipairs(maki.session.current() == id and maki.task.list() or {}) do
      if task.status == "working" and task.tool == "task" and not task.plugin and not task.wrapper then
        tasks[#tasks + 1] = { id = task.id, name = task.name }
      end
    end
    return tasks
  end)
  if listed then
    send({ event = "TasksShown", session_id = id, tasks = #tasks > 0 and tasks or nil })
  end
  for _, event in pairs(now.asks) do
    if not event.answered then
      send(event.said)
    end
  end
end

-- Maki gives no ID to the calls that a batch or a script makes, nor says when
-- they end, which is before that of the batch.
local nameless = 0

local function ask(event)
  if event.tool_id == "" then
    nameless = nameless + 1
    event.tool_id = "floe-" .. nameless
  end
  session(event.session_id).asks[event.tool_id] = { said = event }
  say(event)
end

-- questions has what the question tool was given, by the call.
local questions = {}

local on = {
  SessionFocusChanged = function(data)
    show(data.session_id)
  end,
  SessionEnd = function(data)
    sessions[data.session_id] = nil
  end,
  TurnStart = function(data)
    session(data.session_id).works = true
    session(data.session_id).text = data.text
    say({ event = "TurnStart", session_id = data.session_id, text = data.text })
  end,
  TurnEnd = function(data)
    local said = session(data.session_id).said
    sessions[data.session_id] = nil
    say({ event = "TurnEnd", session_id = data.session_id, reason = data.reason, text = said })
  end,
  TurnError = function(data)
    sessions[data.session_id] = nil
    say({ event = "TurnError", session_id = data.session_id, text = data.message })
  end,
  TurnComplete = function(data)
    -- A subagent's has its task here, and is no part of what the session answers.
    if data.id then
      return
    end
    local texts = {}
    for _, part in ipairs(data.message and data.message.content or {}) do
      if part.type == "text" and type(part.text) == "string" then
        texts[#texts + 1] = part.text
      end
      if part.type == "tool_use" and part.name == "question" then
        questions[part.id] = part.input
      end
    end
    -- Each step of a turn ends with this, and the last one's text is the answer.
    session(data.session_id).said = #texts > 0 and table.concat(texts, "\n") or nil
  end,
  ToolStart = function(data)
    local event = { event = "ToolStart", session_id = data.session_id, tool_id = data.tool_id, tool = data.tool, cwd = maki.uv.cwd() }
    if data.tool == "question" then
      event.input, questions[data.tool_id] = questions[data.tool_id], nil
      ask(event)
    else
      say(event)
    end
  end,
  ToolDone = function(data)
    local asks = session(data.session_id).asks
    asks[data.tool_id] = nil
    for id, event in pairs(asks) do
      if event.answered and id:find("^floe%-") then
        asks[id] = nil
        say({ event = "ToolDone", session_id = data.session_id, task_id = event.said.task_id, tool_id = id, tool = event.said.tool })
      end
    end
    say({ event = "ToolDone", session_id = data.session_id, tool_id = data.tool_id, tool = data.tool })
  end,
  -- Nothing else tells that a prompt was answered, or that the user stopped a
  -- turn. Which of several prompts it was is not told, and Maki stops waiting for
  -- an instant between two, so with nothing new asked, whatever is not done may
  -- wait again. A new one has a prompt that is yet to show.
  SessionStatusChanged = function(data)
    local now = session(data.session_id)
    if data.status == "needs_input" then
      local new = false
      for _, event in pairs(now.asks) do
        new = new or not event.showed
      end
      for _, event in pairs(now.asks) do
        event.showed = true
        if event.answered and not new then
          event.answered = nil
          say(event.said)
        end
      end
    else
      for id, event in pairs(now.asks) do
        if event.showed and not event.answered then
          event.answered = true
          say({ event = "Answered", session_id = data.session_id, task_id = event.said.task_id, tool_id = id })
        end
      end
    end
    if data.status == "idle" and now.works then
      sessions[data.session_id] = nil
      say({ event = "TurnEnd", session_id = data.session_id, reason = "cancelled" })
    end
  end,
  TaskStatusChanged = function(data)
    if not data.plugin then
      say({ event = "TaskStatusChanged", session_id = data.session_id, task_id = data.id, name = data.name, status = data.status })
    end
  end,
}

-- It goes into the system prompt of a session's own agent, not of its subagents.
-- Without an interface, as with maki -p, it is mostly another agent that runs Maki,
-- whose window it would rename. Then no session is live.
pcall(maki.api.register_prompt_hint, {
  slot = "after_instructions",
  prompt = "system",
  content = function()
    local ok, live = pcall(maki.session.live)
    return ok and live and START_NOTE or ""
  end,
})

for event, handle in pairs(on) do
  maki.api.create_autocmd(event, {
    callback = function(ev)
      pcall(handle, ev.data)
    end,
  })
end

maki.api.set_slot("permission.prompt", function(prev, req, ctx)
  local answer = prev(req, ctx)
  if answer == nil then
    pcall(function()
      local task = ctx:task_id()
      ask({
        event = "PermissionPrompt",
        session_id = ctx:session_id(),
        task_id = task ~= "main" and task or nil,
        tool_id = req.tool_id,
        tool = req.tool,
        input = req.input,
        scopes = req.scopes,
        cwd = maki.uv.cwd(),
      })
    end)
  end
  return answer
end)
