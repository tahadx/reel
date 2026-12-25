.pragma library

// Pure helpers for the shortcut overlay. Matching happens in the Hyprland Lua
// hook; this module only turns `hyprctl binds -j` and `xkbcli compile-keymap`
// into the small TSV the hook reads, and parses the one-line event it writes.

function clean(value, limit) {
  var text = String(value === undefined || value === null ? "" : value)
  text = text.replace(/[\t\r\n]+/g, " ").replace(/ +/g, " ").trim()
  if (limit > 0 && text.length > limit) text = text.slice(0, limit)
  return text
}

// Keysyms whose keyboard face is a printed symbol, as Omarchy's keybindings
// menu shows them (bin/omarchy-menu-keybindings). Applied to the displayed
// keys only; the hook still matches the keysym name.
var printedSymbols = {
  GRAVE: "~",
  DEAD_GRAVE: "~",
  ASCIICIRCUM: "^",
  DEAD_CIRCUMFLEX: "^",
  ONEHALF: "½",
  SECTION: "§",
  TWOSUPERIOR: "²",
  MASCULINE: "º",
  BAR: "|",
  PLUS: "+",
  ASTERISK: "*",
  PARENRIGHT: ")",
  DEAD_ACUTE: "´",
  EXCLAMDOWN: "¡",
  GUILLEMOTLEFT: "«",
  SSHARP: "ß",
  IGRAVE: "Ì",
  UDIAERESIS: "Ü",
  OACUTE: "Ó",
  EXCLAM: "!"
}

function displayKey(key) {
  var name = clean(key, 40).toUpperCase()
  if (Object.prototype.hasOwnProperty.call(printedSymbols, name))
    return printedSymbols[name]
  return name
}

function comboKeys(mask, key) {
  var bits = Number(mask)
  if (!isFinite(bits) || bits < 0) bits = 0
  var mods = []
  // Omarchy lists modifiers in this order: SUPER SHIFT CTRL + KEY.
  if (bits & 64) mods.push("SUPER")
  if (bits & 1) mods.push("SHIFT")
  if (bits & 4) mods.push("CTRL")
  if (bits & 8) mods.push("ALT")
  // ASCII uppercase only: a printed symbol such as ß must keep its case.
  var name = clean(key, 40).replace(/[a-z]/g, function (c) {
    return c.toUpperCase()
  })
  if (name === "") return ""
  return (mods.length > 0 ? mods.join(" ") + " + " : "") + name
}

function parseBinds(text, symbols) {
  var data
  try {
    data = JSON.parse(String(text || ""))
  } catch (e) {
    return []
  }
  if (!Array.isArray(data)) return []

  var out = []
  for (var i = 0; i < data.length; i++) {
    var bind = data[i] || {}
    if (bind.mouse === true) continue
    if (String(bind.submap || "") !== "") continue
    var mask = Number(bind.modmask)
    if (!isFinite(mask) || mask < 0) mask = 0
    // The toast fires on key press, so a bind's release half is not the
    // shortcut the user just pressed.
    if (bind.release === true) continue
    // A non-consuming bare key belongs to the focused app, not the desktop:
    // Superwhisper's Escape cancel is one. Modified non-consuming binds, such
    // as CTRL + SPACE, are still real desktop shortcuts and stay visible.
    if (bind.non_consuming === true && mask === 0) continue

    // Hyprland reports keycode binds (Lua `code:N`, including Reel's zoom and
    // pan block) with an empty key and the code in keycode. Resolve them
    // through the compiled keymap so the hook matches the symbol table and the
    // toast shows the name the Super+K menu prints for the leading layout.
    var rawKey = clean(bind.key, 40)
    if (rawKey.indexOf(" + ") >= 0) rawKey = rawKey.split(" + ").pop()
    var code = 0
    var codeMatch = rawKey.match(/^code:([0-9]+)$/i)
    if (codeMatch) {
      code = parseInt(codeMatch[1], 10)
    } else if (rawKey === "") {
      code = Number(bind.keycode)
      if (!isFinite(code) || code <= 0) code = 0
    }
    var key = ""
    if (code > 0) {
      // The Copilot key duplicates a real key, as Omarchy's menu hides it.
      if (code === 201) continue
      if (!symbols) continue
      var symbol = symbols[code]
      if (symbol === undefined || symbol === null) continue
      key = clean(symbol, 40).toUpperCase()
      if (key === "" || key === "NOSYMBOL") continue
    } else {
      key = clean(rawKey, 40).toUpperCase()
      if (key === "") continue
    }
    var label = clean(bind.description, 100)
    if (label === "") continue
    var keys = comboKeys(mask, displayKey(key))
    if (keys === "") continue
    out.push({
      mask: Math.floor(mask),
      key: key,
      keys: keys,
      label: label
    })
  }
  return out
}

function parseKeymap(text) {
  var codeByName = {}
  var symbolByCode = {}
  var lines = String(text || "").split("\n")
  var section = ""
  var openKey = ""

  for (var i = 0; i < lines.length; i++) {
    var line = lines[i]
    if (/xkb_keycodes/.test(line)) {
      section = "codes"
      continue
    }
    if (/xkb_symbols/.test(line)) {
      section = "syms"
      continue
    }
    if (section === "codes") {
      var codeMatch = line.match(/<([A-Za-z0-9_]+)>\s*=\s*(\d+)\s*;/)
      if (codeMatch) codeByName[codeMatch[1]] = parseInt(codeMatch[2], 10)
    } else if (section === "syms") {
      var keyMatch = line.match(/key\s*<([A-Za-z0-9_]+)>\s*\{\s*\[\s*([A-Za-z0-9_]+)/)
      if (keyMatch) {
        openKey = ""
        var code = codeByName[keyMatch[1]]
        if (code) symbolByCode[code] = clean(keyMatch[2], 40).toUpperCase()
      } else if (/key\s*<[A-Za-z0-9_]+>/.test(line)) {
        // Some layouts put the first symbol on the following line.
        var pending = line.match(/key\s*<([A-Za-z0-9_]+)>/)
        openKey = pending ? pending[1] : ""
      } else if (openKey !== "") {
        var symMatch = line.match(/symbols\[[^\]]*\]\s*=\s*\[\s*([A-Za-z0-9_]+)/)
        if (symMatch) {
          var pendingCode = codeByName[openKey]
          if (pendingCode) symbolByCode[pendingCode] = clean(symMatch[1], 40).toUpperCase()
          openKey = ""
        }
      }
    }
  }
  return { symbolByCode: symbolByCode }
}

// Hyprland reports XKB keycodes, the same space xkbcli compiles. Publishing
// an evdev-shifted duplicate would collide with a different real key, so the
// map uses only the XKB spelling.
function buildMap(bindsText, keymapText) {
  var keymap = parseKeymap(keymapText)
  var symbols = keymap.symbolByCode
  var binds = parseBinds(bindsText, symbols)
  var lines = []

  // XKB modifier keycodes, with their Hyprland modmask bits.
  var modifiers = [
    [50, 1], [62, 1], [66, 2], [37, 4], [105, 4],
    [64, 8], [108, 8], [85, 16], [133, 64], [134, 64]
  ]
  for (var m = 0; m < modifiers.length; m++) {
    var code = modifiers[m][0]
    var bit = modifiers[m][1]
    lines.push("M\t" + code + "\t" + bit)
  }

  for (var key in symbols) {
    if (!Object.prototype.hasOwnProperty.call(symbols, key)) continue
    var value = symbols[key]
    lines.push("S\t" + key + "\t" + value)
  }

  var seen = {}
  for (var i = 0; i < binds.length; i++) {
    var bind = binds[i]
    var combo = bind.mask + "\t" + bind.key
    if (seen[combo]) continue
    seen[combo] = true
    lines.push("B\t" + bind.mask + "\t" + bind.key + "\t"
      + clean(bind.keys, 80) + "\t" + clean(bind.label, 120))
  }
  return lines.join("\n") + "\n"
}

function parseEvent(text) {
  var fields = String(text || "").split("\t")
  return {
    seq: clean(fields[0], 20),
    keys: clean(fields[1], 80),
    label: clean(fields[2], 120)
  }
}
