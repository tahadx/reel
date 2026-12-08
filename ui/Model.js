.pragma library

// Pure helpers for Reel. The panel and the background service both import
// this file, so nothing here touches QML objects or the filesystem.

function emptyState() {
  return { status: "idle", elapsed: 0, active: false }
}

function emptyUpdate() {
  return { current: "", latest: "", available: false, behind: 0, checkedAt: 0, error: "" }
}

function parseUpdate(text) {
  try {
    var raw = object(JSON.parse(String(text || "{}") || "{}"))
    return {
      current: String(raw.current || ""),
      latest: String(raw.latest || ""),
      available: raw.available === true,
      behind: number(raw.behind, 0),
      checkedAt: number(raw.checkedAt, 0),
      error: String(raw.error || "")
    }
  } catch (e) {
    return emptyUpdate()
  }
}

// A clipboard can carry arbitrary text. The name fields only accept one
// printable line that fits in the field; anything else is refused before it is
// inserted.
function pasteText(raw, maxChars) {
  var text = String(raw === undefined || raw === null ? "" : raw)
  var limit = Math.max(1, Math.floor(Number(maxChars) || 1))
  if (text === "") return { ok: true, text: "", error: "" }
  if (/[\u0000-\u001f\u007f]/.test(text)) {
    return { ok: false, text: "", error: "Paste has a line break or control character." }
  }
  if (text.length > limit) {
    return { ok: false, text: "", error: "Paste is longer than " + limit + " characters." }
  }
  return { ok: true, text: text, error: "" }
}

// State text for the compact update cue: Checking…, Retry on error, or Update
// when newer commits are waiting. At rest it reads Update as the quiet manual
// check.
function updateCueLabel(info, checking) {
  if (checking) return "Checking…"
  var update = object(info)
  if (String(update.error || "") !== "") return "Retry"
  if (update.available === true) return "Update"
  return "Update"
}

// How far the checkout is behind its remote, in commits. Used by the tooltip
// and the notice so the cue stays compact while the count stays honest.
function updateBehindLabel(info) {
  var behind = number(object(info).behind, 0)
  if (behind === 1) return "1 new commit"
  if (behind > 1) return behind + " new commits"
  return "an update"
}

function object(value) {
  return value && typeof value === "object" && !Array.isArray(value) ? value : {}
}

// Arrays that cross the QML/C++ boundary can arrive as a list-like object
// rather than a JS Array. Copy them so indexOf and friends keep working.
function list(value) {
  if (Array.isArray(value)) return value
  if (value && typeof value === "object" && typeof value.length === "number") {
    var out = []
    for (var i = 0; i < value.length; i++) out.push(value[i])
    return out
  }
  return []
}

function parseState(text) {
  var raw = object(JSON.parse(String(text || "{}") || "{}"))
  // Old builds stopped at a preflight state; treat it as idle now.
  if (!raw.status || raw.status === "ready") raw.status = "idle"
  return raw
}

function parseStateSafe(text) {
  try {
    return parseState(text)
  } catch (e) {
    return emptyState()
  }
}

function parseRecent(text) {
  try {
    var payload = object(JSON.parse(String(text || "{}") || "{}"))
    var list = payload.recordings
    if (!Array.isArray(list)) return []
    var clean = []
    for (var i = 0; i < list.length; i++) {
      var row = object(list[i])
      if (typeof row.path === "string" && row.path.length > 0) clean.push(row)
    }
    return clean
  } catch (e) {
    return []
  }
}

function number(value, fallback) {
  var n = Number(value)
  return isFinite(n) ? n : (fallback || 0)
}

function status(state) {
  return String(object(state).status || "idle")
}

function isActive(state) {
  var s = status(state)
  return s === "recording" || s === "paused"
}

// Save jobs are independent of the recording state. A new take may run while
// any number of earlier takes are still being written.
function saves(state) {
  var list = object(state).saves
  if (!Array.isArray(list)) return []
  var clean = []
  for (var i = 0; i < list.length; i++) {
    var job = object(list[i])
    var file = String(job.file || "")
    var output = String(job.output || "")
    if (file === "" && output === "") continue
    clean.push({
      id: String(job.id || ""),
      kind: String(job.kind || "save"),
      preset: String(job.preset || ""),
      file: file,
      output: output,
      startedAt: number(job.startedAt, 0)
    })
  }
  return clean
}

function isSaving(state) {
  return saves(state).length > 0 || status(state) === "finalizing"
}

function isBusy(state) {
  var s = status(state)
  return s === "starting" || s === "recording" || s === "paused" || s === "finalizing"
}

function elapsed(state, tick) {
  // `tick` is read only so QML re-evaluates this once a second while the
  // service's clock runs.
  tick = tick || 0
  var s = object(state)
  var now = Math.floor(Date.now() / 1000)
  var started = number(s.startedAt, now)
  var pausedTotal = number(s.pausedTotal, 0)
  var value
  if (status(s) === "paused") value = number(s.pausedAt, now) - started - pausedTotal
  else value = now - started - pausedTotal
  return Math.max(0, Math.floor(value))
}

function pad(value) {
  var n = Math.floor(number(value, 0))
  return n < 10 ? "0" + n : String(n)
}

function clock(seconds) {
  var total = Math.max(0, Math.floor(number(seconds, 0)))
  var hours = Math.floor(total / 3600)
  var minutes = Math.floor((total % 3600) / 60)
  var secs = total % 60
  return hours > 0 ? hours + ":" + pad(minutes) + ":" + pad(secs) : minutes + ":" + pad(secs)
}

function duration(seconds) {
  var total = Math.max(0, Math.floor(number(seconds, 0)))
  var hours = Math.floor(total / 3600)
  var minutes = Math.floor((total % 3600) / 60)
  var secs = total % 60
  return hours > 0 ? hours + ":" + pad(minutes) + ":" + pad(secs) : minutes + ":" + pad(secs)
}

// Replay buffer length: a preset word ("15", "30", "60", ...), "custom", or the
// stored seconds. The engine clamps to 2–3600; mirror it so the panel never
// shows a value the buffer will reject.
function replaySeconds(value, custom) {
  var raw = String(value === undefined || value === null ? "" : value)
  var seconds = raw === "custom" ? number(custom, 30) : number(raw, 30)
  seconds = Math.floor(seconds)
  if (!isFinite(seconds) || seconds <= 0) seconds = 30
  return Math.min(3600, Math.max(2, seconds))
}

function replayLengthLabel(value, custom) {
  var seconds = replaySeconds(value, custom)
  if (seconds >= 60 && seconds % 60 === 0) return (seconds / 60) + "m"
  return seconds + "s"
}

// replayFramesValue maps the stored buffer frame rate onto the row's choices.
// Zero is "default": the buffer follows the recording frame rate, so a stored 0
// must not be shown as a number. Anything the engine does not accept is treated
// as default rather than displayed as a value it would reject.
function replayFramesValue(raw) {
  var fps = number(raw, 0)
  if (fps === 30 || fps === 60 || fps === 120) return String(fps)
  return "default"
}

// replayFramesNumber is the resolved rate to hand the engine for a row choice.
// The panel sends the number rather than "default" so the start that follows a
// setting change cannot read a config file the write has not reached yet.
function replayFramesNumber(choice, recordingFps) {
  if (choice === "default") return number(recordingFps, 60)
  return number(choice, 30)
}

// replayFramesLabel is the row's value. Default shows the rate it resolves to
// so the user can see the buffer is not silently pinned.
function replayFramesLabel(choice, recordingFps) {
  if (choice === "default") return "Default (" + replayFramesNumber(choice, recordingFps) + " fps)"
  return choice + " fps"
}

// parseReplaySeconds is the custom-length field. Only a bare whole number is
// accepted; the range is the one the panel advertises.
function parseReplaySeconds(text) {
  var raw = String(text === undefined || text === null ? "" : text).trim()
  if (raw === "" || !/^\d+$/.test(raw)) return { ok: false, value: 0, error: "Enter whole seconds." }
  var seconds = Math.floor(Number(raw))
  if (seconds < 2 || seconds > 3600) return { ok: false, value: seconds, error: "Use 2–3600 seconds." }
  return { ok: true, value: seconds, error: "" }
}

function bytes(value) {
  var n = Math.max(0, number(value, 0))
  if (n < 1024) return Math.round(n) + " B"
  var units = ["KB", "MB", "GB", "TB"]
  var index = -1
  do {
    n /= 1024
    index++
  } while (n >= 1024 && index < units.length - 1)
  return (n >= 10 ? Math.round(n) : n.toFixed(1)) + " " + units[index]
}

function relative(epoch) {
  var then = number(epoch, 0)
  if (then <= 0) return ""
  var seconds = Math.max(0, Math.floor(Date.now() / 1000) - then)
  if (seconds < 60) return "just now"
  if (seconds < 3600) return Math.floor(seconds / 60) + "m ago"
  if (seconds < 86400) return Math.floor(seconds / 3600) + "h ago"
  if (seconds < 604800) return Math.floor(seconds / 86400) + "d ago"
  return Math.floor(seconds / 604800) + "w ago"
}

function baseName(path) {
  var value = String(path || "")
  var slash = value.lastIndexOf("/")
  return slash >= 0 ? value.slice(slash + 1) : value
}

function shortPath(path, home) {
  var value = String(path || "")
  var base = String(home || "")
  if (base && value === base) return "~"
  if (base && value.indexOf(base + "/") === 0) return "~" + value.slice(base.length)
  return value
}

function takeTitle(row) {
  var name = baseName(object(row).path)
  return name || "Recording"
}

// The editable part of a take name: the file name without its extension.
function takeStem(path) {
  var name = baseName(path)
  var dot = name.lastIndexOf(".")
  return dot > 0 ? name.slice(0, dot) : name
}

// The path a rename would publish. Mirrors the engine so the row can update
// before the disk rename finishes; the engine remains the authority.
function renamedPath(path, name) {
  var value = String(path || "")
  var wanted = String(name || "").trim()
  if (value === "" || wanted === "") return value
  var base = baseName(value)
  var dot = base.lastIndexOf(".")
  var suffix = dot > 0 ? base.slice(dot) : ""
  var stem = wanted
  if (suffix !== "" && stem.length > suffix.length
      && stem.slice(-suffix.length).toLowerCase() === suffix.toLowerCase())
    stem = stem.slice(0, -suffix.length)
  var slash = value.lastIndexOf("/")
  return (slash >= 0 ? value.slice(0, slash + 1) : "") + stem + suffix
}

// A shallow row copy for an optimistic rename; the real path stays available
// until the refreshed history replaces it.
function withPath(row, path) {
  var source = object(row)
  var copy = {}
  for (var key in source) copy[key] = source[key]
  copy.path = String(path || "")
  return copy
}

// Rows shown in history: drop pending trash and apply optimistic renames while
// the engine catches up on disk.
function visibleRecents(rows, pendingTrash, pendingRenames) {
  var list = Array.isArray(rows) ? rows : []
  var trash = object(pendingTrash)
  var renamed = object(pendingRenames)
  var out = []
  for (var i = 0; i < list.length; i++) {
    var row = object(list[i])
    var path = String(row.path || "")
    if (trash[path]) continue
    out.push(renamed[path] ? withPath(row, renamed[path]) : row)
  }
  return out
}

// A take still in the save pass is listed before it has a final name: the state
// points at the hidden capture file, so show the name it will be published as.
function publishedPath(path) {
  return String(path || "").replace(/\.capture(\.[^.]+)$/, "$1")
}

// The saving placeholder is released only once the refreshed history really
// carries the finished take. A changed row count is not proof: a refresh can
// land while the take is still missing, and dropping the placeholder then
// leaves a gap before the row appears. Compare the published path instead.
function savingLanded(rows, path) {
  var wanted = String(path || "")
  if (wanted === "") return false
  var list = Array.isArray(rows) ? rows : []
  for (var i = 0; i < list.length; i++) {
    if (String(object(list[i]).path || "") === wanted) return true
  }
  return false
}

function savingTitle(path) {
  var name = baseName(publishedPath(path))
  return name !== "" ? name : "Saving take"
}

function takeMeta(row, tick) {
  // `tick` is read only so QML re-evaluates the relative time while the
  // history page is open; it carries no value of its own.
  tick = tick || 0
  var r = object(row)
  var parts = []
  if (number(r.duration, 0) > 0) parts.push(duration(r.duration))
  if (number(r.size, 0) > 0) parts.push(bytes(r.size))
  var when = relative(r.mtime || r.finishedAt || 0)
  if (when) parts.push(when)
  return parts.join(" · ")
}

// The panel's single-key shortcuts are Latin letters. On a Cyrillic, Greek,
// Hebrew or Arabic layout the same physical key types another script, so the
// shortcut would never fire. For a non-ASCII character typed on a letter key,
// return the US QWERTY letter at that position instead, keeping its case. A
// key that already types ASCII (any Latin layout, Dvorak and AZERTY included)
// keeps its own text. Keycodes are xkb's: the evdev code plus 8.
var QWERTY_LETTER_ROWS = [[24, "qwertyuiop"], [38, "asdfghjkl"], [52, "zxcvbnm"]]

function shortcutText(text, scanCode) {
  var raw = String(text || "")
  if (raw.length !== 1 || raw.charCodeAt(0) < 0x80) return raw
  for (var i = 0; i < QWERTY_LETTER_ROWS.length; i++) {
    var offset = Number(scanCode) - QWERTY_LETTER_ROWS[i][0]
    var letters = QWERTY_LETTER_ROWS[i][1]
    if (offset >= 0 && offset < letters.length) {
      var latin = letters.charAt(offset)
      return raw !== raw.toLowerCase() ? latin.toUpperCase() : latin
    }
  }
  return raw
}

function truthy(value) {
  if (value === true || value === 1) return true
  var text = String(value === undefined || value === null ? "" : value).toLowerCase()
  return text === "true" || text === "on" || text === "yes" || text === "1" || text === "enabled"
}

function cycle(list, current, direction) {
  if (!Array.isArray(list) || list.length === 0) return current
  var index = list.indexOf(current)
  if (index < 0) index = 0
  var step = direction < 0 ? -1 : 1
  return list[(index + step + list.length) % list.length]
}

function clamp(value, low, high) {
  return Math.max(low, Math.min(high, value))
}

// Derive internal chip/badge radii from Hyprland's cornerRadius so 0px mode
// stays sharply machined while rounded mode scales proportionally.
function scaledRadius(cornerRadius, maxRadius) {
  var r = Number(cornerRadius)
  if (!isFinite(r) || r <= 0) return 0
  var cap = Math.max(0, Number(maxRadius) || 0)
  if (cap <= 0) return 0
  return Math.min(cap, Math.max(1, Math.round(r * 0.5)))
}

// Derive pill/toggle radii from cornerRadius: 0 when sharp, full half-height
// pill once cornerRadius reaches 6px, and smooth intermediate rounding in between.
function pillRadius(cornerRadius, height) {
  var r = Number(cornerRadius)
  if (!isFinite(r) || r <= 0) return 0
  var half = Math.floor(Math.max(0, Number(height) || 0) / 2)
  if (half <= 0) return 0
  return r >= 6 ? half : Math.min(half, Math.max(1, Math.round(r)))
}

// Group a flat row array into section cards while preserving each row's
// original flat index so keyboard cursor indices stay exact.
function groupBySection(rows) {
  var list = Array.isArray(rows) ? rows : []
  var groups = []
  var current = null
  for (var i = 0; i < list.length; i++) {
    var row = object(list[i])
    var sectionName = row.section !== undefined && String(row.section) !== ""
      ? String(row.section) : ""
    if (!current || (sectionName !== "" && sectionName !== current.section)) {
      current = { section: sectionName, rows: [] }
      groups.push(current)
    }
    var item = {}
    for (var key in row) item[key] = row[key]
    item.flatIndex = i
    current.rows.push(item)
  }
  return groups
}

// Find the next selectable row index in `delta` direction (-1 or +1),
// skipping any row whose key is marked disabled in `disabledKeys`.
// Returns -1 when no enabled row exists in that direction.
function nextEnabledIndex(rows, current, delta, disabledKeys) {
  var list = Array.isArray(rows) ? rows : []
  var disabled = object(disabledKeys)
  var step = delta < 0 ? -1 : 1
  for (var i = current + step; i >= 0 && i < list.length; i += step) {
    var row = object(list[i])
    var key = String(row.key || "")
    if (!disabled[key]) return i
  }
  return -1
}

// ---------- capture preview geometry -------------------------------------

// The picker and the compositor both speak logical desktop coordinates.
// ScreencopyView reports the output's physical buffer separately, so keep the
// two spaces apart: geometry below is logical, sourceSize is physical.

function parseTarget(target) {
  var value = String(target || "")
  if (value === "portal") return { kind: "portal", target: value }
  if (value.indexOf("monitor:") === 0) {
    var name = value.slice(8)
    return name === "" ? null : { kind: "monitor", target: value, name: name }
  }
  var match = /^region:(\d+)x(\d+)\+(-?\d+)\+(-?\d+)$/.exec(value)
  if (!match) return null
  var width = Number(match[1])
  var height = Number(match[2])
  var x = Number(match[3])
  var y = Number(match[4])
  if (!(width > 0) || !(height > 0)) return null
  return { kind: "region", target: value, x: x, y: y, width: width, height: height }
}

function screenRect(screen) {
  if (!screen) return null
  var x = Number(screen.x)
  var y = Number(screen.y)
  var width = Number(screen.width)
  var height = Number(screen.height)
  if (!isFinite(x) || !isFinite(y) || !(width > 0) || !(height > 0)) return null
  return {
    name: String(screen.name || ""),
    x: x,
    y: y,
    width: width,
    height: height,
    object: screen
  }
}

function screenRects(screens) {
  var out = []
  // Quickshell.screens is an array-like model, not a JavaScript Array.
  var list = screens && typeof screens.length === "number" ? screens : []
  for (var i = 0; i < list.length; i++) {
    var rect = screenRect(list[i])
    if (rect) out.push(rect)
  }
  return out
}

function screenNamed(screens, name) {
  var list = screenRects(screens)
  for (var i = 0; i < list.length; i++) {
    if (list[i].name === String(name || "")) return list[i]
  }
  return null
}

function rectContains(outer, inner) {
  return !!outer && !!inner
    && inner.x >= outer.x
    && inner.y >= outer.y
    && inner.x + inner.width <= outer.x + outer.width
    && inner.y + inner.height <= outer.y + outer.height
}

function rectIntersection(a, b) {
  if (!a || !b) return null
  var left = Math.max(a.x, b.x)
  var top = Math.max(a.y, b.y)
  var right = Math.min(a.x + a.width, b.x + b.width)
  var bottom = Math.min(a.y + a.height, b.y + b.height)
  if (right <= left || bottom <= top) return null
  return { x: left, y: top, width: right - left, height: bottom - top }
}

function screensIntersecting(screens, area) {
  var out = []
  var list = screenRects(screens)
  for (var i = 0; i < list.length; i++) {
    if (rectIntersection(list[i], area)) out.push(list[i])
  }
  return out
}

function screenContaining(screens, area) {
  var list = screenRects(screens)
  for (var i = 0; i < list.length; i++) {
    if (rectContains(list[i], area)) return list[i]
  }
  return null
}

function unavailablePlan(target, kind, title, area, reason) {
  return {
    mode: "capture",
    kind: String(kind || ""),
    target: String(target || ""),
    title: title,
    area: area || null,
    screenRect: null,
    source: null,
    unavailable: true,
    reason: reason
  }
}

// Resolve the saved recording target against the screens that are connected
// now. A region that is not wholly inside one screen cannot be represented by
// a single source, so it is refused instead of being silently clamped.
function capturePlan(target, screens, kind) {
  var value = String(target || "")
  var parsed = parseTarget(value)
  if (!parsed) {
    return unavailablePlan(value, kind, "Capture target", null,
      "The saved target is malformed. Choose the target again.")
  }
  if (parsed.kind === "portal") {
    return unavailablePlan(value, kind || "portal", "Portal capture", null,
      "Portal capture is chosen in the system picker. An exact live preview is unavailable.")
  }
  if (parsed.kind === "monitor") {
    var monitor = screenNamed(screens, parsed.name)
    if (!monitor) {
      return unavailablePlan(value, kind || "monitor", parsed.name, null,
        parsed.name + " is not connected. Choose another monitor.")
    }
    return {
      mode: "capture",
      kind: kind || "monitor",
      target: value,
      title: monitor.name,
      area: { x: monitor.x, y: monitor.y, width: monitor.width, height: monitor.height },
      screenRect: monitor,
      source: monitor.object,
      unavailable: false,
      reason: ""
    }
  }

  var area = { x: parsed.x, y: parsed.y, width: parsed.width, height: parsed.height }
  var title = kind === "window" ? "Window area" : "Selected area"
  var containing = screenContaining(screens, area)
  if (containing) {
    return {
      mode: "capture",
      kind: kind || "region",
      target: value,
      title: title,
      area: area,
      screenRect: containing,
      source: containing.object,
      unavailable: false,
      reason: ""
    }
  }

  var hits = screensIntersecting(screens, area)
  if (hits.length > 1) {
    return unavailablePlan(value, kind, title, area,
      "Selection crosses monitor boundaries. An exact live preview is unavailable.")
  }
  if (hits.length === 1) {
    return unavailablePlan(value, kind, title, area,
      "Selection extends beyond " + hits[0].name + ". An exact live preview is unavailable.")
  }
  return unavailablePlan(value, kind, title, area,
    "Selected area is not on a connected monitor.")
}

function idlePlan(screens, focusedName) {
  var monitor = screenNamed(screens, focusedName)
  if (!monitor) {
    var list = screenRects(screens)
    monitor = list.length > 0 ? list[0] : null
  }
  if (!monitor) {
    return {
      mode: "idle",
      kind: "monitor",
      target: "",
      title: "Full monitor preview",
      area: null,
      screenRect: null,
      source: null,
      unavailable: true,
      reason: "No connected monitor is available for a preview."
    }
  }
  return {
    mode: "idle",
    kind: "monitor",
    target: "",
    title: "Full monitor preview",
    area: { x: monitor.x, y: monitor.y, width: monitor.width, height: monitor.height },
    screenRect: monitor,
    source: monitor.object,
    unavailable: false,
    reason: ""
  }
}

function fitPreview(width, height, maxWidth, maxHeight) {
  var w = Number(width)
  var h = Number(height)
  var maxW = Number(maxWidth)
  var maxH = Number(maxHeight)
  if (!(w > 0) || !(h > 0) || !(maxW > 0) || !(maxH > 0)) return null
  var scale = Math.min(maxW / w, maxH / h)
  if (!isFinite(scale) || !(scale > 0)) return null
  return { width: w * scale, height: h * scale, scale: scale }
}

// Fit the selected rectangle into the panel, then place the full source screen
// behind it. Both use the same scale, so the viewport is an exact crop rather
// than a stretched image.
function previewLayout(plan, maxWidth, maxHeight) {
  var p = object(plan)
  var area = p.area
  var hasArea = !!area && Number(area.width) > 0 && Number(area.height) > 0
  if (!hasArea) {
    var empty = fitPreview(16, 9, maxWidth, maxHeight)
    if (!empty) return null
    return {
      frameWidth: empty.width,
      frameHeight: empty.height,
      scale: empty.scale,
      sourceX: 0,
      sourceY: 0,
      sourceWidth: 0,
      sourceHeight: 0,
      hasSource: false
    }
  }

  var fit = fitPreview(area.width, area.height, maxWidth, maxHeight)
  if (!fit) return null
  var screen = p.screenRect
  var hasSource = !!screen && !!p.source
  var layout = {
    frameWidth: fit.width,
    frameHeight: fit.height,
    scale: fit.scale,
    sourceX: 0,
    sourceY: 0,
    sourceWidth: 0,
    sourceHeight: 0,
    hasSource: hasSource
  }
  if (hasSource) {
    layout.sourceX = (screen.x - area.x) * fit.scale
    layout.sourceY = (screen.y - area.y) * fit.scale
    layout.sourceWidth = screen.width * fit.scale
    layout.sourceHeight = screen.height * fit.scale
  }
  return layout
}

function span(start, end, scale) {
  return Math.max(0, Math.round(end * scale) - Math.round(start * scale))
}

// Dimensions the compositor will encode for the selected rectangle. The only
// reliable source is the real buffer size: Qt's devicePixelRatio can differ
// from the compositor's fractional scale, so never guess from it.
function captureSize(plan, sourceSize) {
  var p = object(plan)
  var area = p.area
  var screen = p.screenRect
  if (!area || !screen) return null

  var sourceWidth = Number(sourceSize && sourceSize.width)
  var sourceHeight = Number(sourceSize && sourceSize.height)
  if (!(sourceWidth > 0) || !(sourceHeight > 0)) return null
  var scaleX = sourceWidth / screen.width
  var scaleY = sourceHeight / screen.height

  var left = area.x - screen.x
  var top = area.y - screen.y
  return {
    width: span(left, left + area.width, scaleX),
    height: span(top, top + area.height, scaleY)
  }
}

// History playback always uses mpv. Trimming is the explicit Omacut action,
// so a take plays the way the user expects even when Omacut is installed.
function playCommand(path) {
  var value = String(path || "")
  if (value === "") return []
  return ["mpv", "--force-window=yes", "--", value]
}

// Cut is the explicit trimmer action. It is the only history action that
// launches Omacut.
function cutCommand(path, hasOmacut) {
  var value = String(path || "")
  if (value === "" || !hasOmacut) return []
  return ["omacut", value]
}

// The share presets live here so the panel and the tests agree on the labels
// and on the exact argv. The engine owns the sizes; `detail` is only the
// compact cue shown beside the label.
var exportPresets = [
  { key: "vertical", label: "Vertical", detail: "9:16" },
  { key: "square", label: "Square", detail: "1:1" },
  { key: "portrait", label: "Portrait", detail: "4:5" },
  { key: "mp4", label: "MP4", detail: "container" },
  { key: "mkv", label: "MKV", detail: "container" },
  { key: "gif", label: "GIF", detail: "15 fps" }
]

function exportCommand(path, preset) {
  var value = String(path || "")
  var key = String(preset || "").trim().toLowerCase()
  if (value === "" || key === "") return []
  return ["reel", "export", value, "--preset", key, "--detach", "--json"]
}

function exportLabel(preset) {
  var key = String(preset || "").trim().toLowerCase()
  for (var i = 0; i < exportPresets.length; i++) {
    if (exportPresets[i].key === key) return exportPresets[i].label
  }
  return "Take"
}

// The preset a finished export was written with, or "" for a source take.
// Mirrors the engine: canvas variants put the preset before the extension;
// container changes append the target container to the full source name.
function exportVariant(path) {
  var name = baseName(path).toLowerCase()
  var parts = name.split(".")
  var ext = parts.length > 1 ? parts[parts.length - 1] : ""
  if (ext === "gif") return "gif"
  if (ext === "mp4" || ext === "mkv") {
    var previous = parts.length > 2 ? parts[parts.length - 2] : ""
    if (ext === "mkv" && (previous === "mp4" || previous === "gif")) return "mkv"
    if (ext === "mp4" && (previous === "mkv" || previous === "gif")) return "mp4"
    var match = /\.(vertical|square|portrait|wide|web)\.(mp4|mkv)$/.exec(name)
    if (match) return match[1]
  }
  return ""
}

function exportContainer(path) {
  var name = baseName(path).toLowerCase()
  var dot = name.lastIndexOf(".")
  return dot > 0 ? name.slice(dot + 1) : ""
}

// What the export card may offer for this row. A finished export is a leaf:
// only the other container and GIF remain, never its own container and never
// a canvas. A source take keeps its canvas presets, the opposite container,
// and GIF; an existing output or a live job disables the one that collides.
function exportOptions(row, jobs) {
  var data = object(row)
  var path = String(data.path || "")
  var variant = String(data.variant || exportVariant(path))
  var container = exportContainer(path)
  var existing = list(data.exports)
  var saving = list(jobs)
  var options = []

  for (var i = 0; i < exportPresets.length; i++) {
    var preset = exportPresets[i]
    var key = String(preset.key)
    if (variant !== "") {
      var allowed = false
      if (variant === "gif") allowed = key === "mp4" || key === "mkv"
      else if (container === "mp4") allowed = key === "mkv" || key === "gif"
      else if (container === "mkv") allowed = key === "mp4" || key === "gif"
      else allowed = key === "mp4" || key === "mkv" || key === "gif"
      if (!allowed) continue
    } else {
      if (key === "mp4" && container === "mp4") continue
      if (key === "mkv" && container === "mkv") continue
    }

    var enabled = true
    var detail = String(preset.detail || "")
    if (existing.indexOf(key) >= 0) {
      enabled = false
      detail = "Exists"
    }
    for (var j = 0; j < saving.length; j++) {
      var job = object(saving[j])
      if (String(job.kind || "save") !== "export") continue
      if (String(job.file || "") !== path) continue
      if (String(job.preset || "") !== key) continue
      enabled = false
      detail = "Exporting"
    }
    options.push({
      key: key,
      label: String(preset.label || ""),
      detail: detail,
      enabled: enabled
    })
  }
  return options
}

// `reel webcams --json` answers { "cameras": [ { id, path, label } ] }. `id`
// is the stable /dev/v4l/by-id link, `path` the /dev/videoN node it points at
// today. A camera without a label falls back to its id so a row never renders
// empty.
function parseCameras(text) {
    var raw = String(text || "").trim()
    if (raw === "") return []
    var parsed
    try {
        parsed = JSON.parse(raw)
    } catch (e) {
        return []
    }
    var list = parsed && parsed.cameras
    if (!list || list.length === undefined) return []
    var cameras = []
    for (var i = 0; i < list.length; i++) {
        var id = String((list[i] && list[i].id) || "")
        if (id === "") continue
        cameras.push({
            id: id,
            path: String((list[i] && list[i].path) || ""),
            label: String((list[i] && list[i].label) || "") || id
        })
    }
    return cameras
}

function findCamera(cameras, value) {
    for (var i = 0; i < cameras.length; i++)
        if (cameras[i].id === value || (cameras[i].path !== "" && cameras[i].path === value))
            return cameras[i]
    return null
}

// What the Webcam device row cycles: Auto, then every connected camera. The
// stored value always stays on the list, so an unplugged camera is still
// selected (and comes back when plugged in) instead of being overwritten, and
// a node stored by an older config stands in for the camera it points at.
function cameraChoices(cameras, current) {
    var value = String(current || "")
    var choices = [""]
    var matched = false
    for (var i = 0; i < cameras.length; i++) {
        var camera = cameras[i]
        if (value !== "" && (camera.id === value || camera.path === value)) {
            choices.push(value)
            matched = true
        } else {
            choices.push(camera.id)
        }
    }
    if (value !== "" && !matched) choices.push(value)
    return choices
}

// "usb-Insta360_Insta360_Link_2C_Pro-video-index0" reads as
// "Insta360 Insta360 Link 2C Pro" once the udev decoration is gone.
function cameraNameFromId(value) {
    var text = String(value || "")
    var name = text.slice(text.lastIndexOf("/") + 1)
    if (text.indexOf("/by-id/") < 0) return text
    name = name.replace(/^usb-/, "").replace(/-video-index\d+$/, "").replace(/_+/g, " ").trim()
    return name || text
}

function cameraLabel(cameras, value) {
    var text = String(value || "")
    if (text === "") return "Auto"
    var camera = findCamera(cameras, text)
    if (camera) return camera.label
    return cameraNameFromId(text) + " (unplugged)"
}
