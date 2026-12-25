// Installed by floe: tells the floe window that Kilo Code runs in what it does.
// floe agent install replaces this file, and floe agent uninstall removes it.

import * as asks from "./floe/kilo-asks.js"
import { createPlugin } from "./floe/server.js"

export default createPlugin("kilo", asks)
