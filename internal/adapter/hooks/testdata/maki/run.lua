-- Plays the events of a script to floe's plugin as Maki does, and prints what the
-- plugin has floe told, a line each.
local plugin, script = arg[1], arg[2]

local function encode(v)
  if type(v) == "string" then
    return '"' .. v:gsub('[%c"\\]', function(c)
      return string.format("\\u%04x", c:byte())
    end) .. '"'
  elseif type(v) ~= "table" then
    return tostring(v)
  elseif #v > 0 then
    local items = {}
    for i, item in ipairs(v) do
      items[i] = encode(item)
    end
    return "[" .. table.concat(items, ",") .. "]"
  end
  local keys, fields = {}, {}
  for key in pairs(v) do
    keys[#keys + 1] = key
  end
  table.sort(keys)
  for i, key in ipairs(keys) do
    fields[i] = encode(key) .. ":" .. encode(v[key])
  end
  return "{" .. table.concat(fields, ",") .. "}"
end

-- shown is the session on screen, and tasks what each session's list has.
local shown, tasks = nil, {}
local handlers, exits, hints = {}, {}, {}
local headless = false

maki = {
  uv = {
    os_getenv = function(name)
      return name == "FLOE_PANE" and "1" or nil
    end,
    cwd = function()
      return "/srv"
    end,
  },
  json = { encode = encode },
  fn = {
    -- A job ends later, never while it is started.
    jobstart = function(_, opts)
      io.write(opts.env.FLOE_SAYS, "\n")
      exits[#exits + 1] = opts.on_exit
      return #exits
    end,
  },
  api = {
    create_autocmd = function(event, opts)
      handlers[event] = opts.callback
    end,
    set_slot = function() end,
    register_prompt_hint = function(spec)
      hints[#hints + 1] = spec
    end,
  },
  session = {
    live = function()
      if headless then
        return nil, "no interactive UI attached"
      end
      return {}
    end,
    current = function()
      return shown
    end,
  },
  task = {
    list = function()
      return tasks[shown]
    end,
  },
}

dofile(plugin)

for _, step in ipairs(dofile(script)) do
  local event, data = step[1], step[2]
  tasks = step.tasks or tasks
  if event == "hints" then
    for _, hint in ipairs(hints) do
      io.write(hint.slot, " ", hint.prompt, " ", hint.content(), "\n")
      headless = true
      io.write("without an interface: ", hint.content(), "\n")
    end
  end
  if event == "SessionFocusChanged" then
    shown = data.session_id
  end
  if handlers[event] then
    handlers[event]({ data = data })
  end
  while #exits > 0 do
    table.remove(exits, 1)()
  end
end
