// Installed by floe: tells the floe window that OpenCode 1 runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.

import { createPlugin } from "./floe/server.js"
import { createAsks } from "./floe/v1-asks.js"

export default createPlugin("opencode", createAsks())
