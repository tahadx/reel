# Reel design system

Reel is a precision instrument that happens to be beautiful. The surface is
monochrome, dense, and quiet, with a single accent used as a signal. Nothing is
decorated for its own sake: hierarchy comes from spacing, type, hairline
structure, and short motion.

This is the shared reference for Reel's interface. It describes the design
system that Reel ships today, and `ui/Panel.qml` and `ui/Countdown.qml` are the
reference implementation. When the code and this guide drift, update both in
the same change.

The system is built on Omarchy's shared shell layer (`qs.Commons.Style`,
`qs.Commons.Color`, `qs.Commons.Border`, and `qs.Ui.*`). Reel owns no private
palette or chrome tokens, so changing a theme, transparency/glass preset,
Hyprland border/rounding setting, or font scale updates the entire plugin
without restarts or special-case overrides.

---

## 1. How to use this document

### Source of truth

| Concern                           | File                                              |
| :-------------------------------- | :------------------------------------------------ |
| Panel, bar widget, all components | `ui/Panel.qml`                                    |
| Countdown overlay                 | `ui/Countdown.qml` (instantiated inside the panel) |
| Runtime state and history shaping | `ui/Service.qml`, `ui/Model.js`                   |
| Plugin registration               | `manifest.json`                                   |
| Deployment and keybinds           | `install.sh`                                      |

---

## 2. Principles

1. **Theme is the brand.** Color comes from the active Omarchy theme. Reel
   contributes layout, rhythm, and restraint, never hues.
2. **Accent is a signal.** Accent marks live state, the primary action, the
   active tab, or focus. It may appear in several roles at once, but never
   twice for the same role, and never as decoration.
3. **Fixed frame, moving content.** The primary actions, navigation strip, and
   footer (hints + compact update cue) never scroll. Only the page body
   scrolls.
4. **Density is respect.** A recorder is a tool. Show more, scroll less, and
   use `Style.space()` for every gap.
5. **Motion explains.** Transitions are short, one-shot, and quiet. Motion
   never delays an action.
6. **Keyboard first, one cursor.** Every surface is reachable and operable
   without a pointer. Hover and keyboard share one visual cursor.
7. **Flat, not boxy.** Fill and hairlines create depth. Shadows belong only to
   floating layers, never to rows or buttons.
8. **No layout shift.** Dynamic values get reserved space. State changes never
   move the title, the actions, the tabs, or the scroll origin.
9. **Destruction is explicit.** A destructive action stays neutral until it
   arms, then relabels itself and warns. Urgent color is the warning, not the
   default.
10. **Remove before adding.** If a new feature needs a new surface, delete an
    existing one first or prove it belongs in the current hierarchy.

---

## 3. Omarchy integration & tokens

Reel inherits Omarchy's live appearance stack from `theme/colors.toml`,
`theme/shell.toml`, and Hyprland options (`decoration:rounding`,
`general:gaps_out`). Every surface adapts automatically to light/dark themes,
translucent or glassy backgrounds, gradient/asymmetric borders, sharp (`0` px)
vs rounded corners, and font/DPI scaling.

### Transparency, glass & popup backdrop

- **Popup surface (`KeyboardPanel` → `BorderSurface`):** Background binds to
  `Commons.Color.popups.background` (`[popups] background` +
  `popups.background-alpha` in `shell.toml`). Under transparent or glassy
  Omarchy presets with compositor blur, the entire panel inherits the translucent
  glass surface automatically.
- **No opaque inner walls:** Section cards (`0.03` foreground), rest controls
  (`0.04`), hover/cursor washes (`0.08`/`0.09`), dividers (`0.06`), and
  hairlines (`0.12`) use pure translucent `foreground` alphas instead of opaque
  tinted fills, preserving glass depth across the whole panel.
- **Floating layers inside the panel:** Transient overlays (`toastCard`,
  `takeMenuCard`) and `KeyHintChip` bases use `Commons.Color.background` so
  stacked text and keycap shadows stay legible on both opaque and translucent
  glass backdrops. The desktop `Countdown` ring uses `Commons.Color.background`
  at `0.94` opacity.
- **Transparent & light/dark bars:** The bar widget binds to `bar.barForeground`
  (`omarchy-bar-text-color`, sampled from the strip behind transparent bars) and
  renders bare drawings (`idleMark` + bare `● 0:12` timer) with no pill box so
  transparent, blurred, light, and dark bars stay cohesive.

### Theme borders & corners

- **Popup frame (`BorderSurface`):** `KeyboardPanel` resolves
  `Border.surfaceSpec("popups", "border", Commons.Color.popups.border, Math.max(1, Style.space(2)))`,
  honoring per-theme border colors, `popups.border-alpha`, asymmetric per-side
  widths (`border-width-*`), and `border-gradient` specs from `shell.toml`.
- **Corner geometry (`Style.cornerRadius`):** Mirrors Hyprland's
  `decoration:rounding`. When `0` px (sharp mode), cards, buttons, inputs,
  thumbnails, keycaps, and switches render machined right angles;
  when `> 0`, components scale cleanly (`Style.cornerRadius`,
  `Model.scaledRadius`, and `Model.pillRadius`).
- **Clearance & padding:** Outer desktop clearance reads `Style.gapsOut` (half
  of Hyprland `general:gaps_out`) and inner popup inset reads
  `Style.spacing.popupPadding` (`14` px default).

### Core tokens

Use these. Do not introduce numeric literals for color, radius, spacing, or type
in layout code.

| Purpose                       | Token                                                                                   |
| :---------------------------- | :-------------------------------------------------------------------------------------- |
| Spacing, padding, gaps, sizes | `Style.space(n)`, `Style.spacing.popupPadding`, `Style.gapsOut`                         |
| Fractional spacing            | `Style.spaceReal(n)`                                                                    |
| Corner radius                 | `Style.cornerRadius`, `Model.scaledRadius(...)`, `Model.pillRadius(...)`                |
| Type scale & family           | `Style.font.caption` … `Style.font.display`, `bar.fontFamily` / `Style.font.family`     |
| Icon size                     | `Style.font.icon`, `Style.font.iconLarge`                                               |
| Bar geometry                  | `Style.bar.iconSlot`, `Style.bar.iconCanvas`, `Style.bar.iconFont`                      |
| Surface colors                | `Commons.Color.popups.*`, `Commons.Color.{foreground,background,accent,urgent,muted}`   |
| Interactive fills             | `Style.hoverFillFor(...)`, `Style.selectedFillFor(...)`, `Style.pressedFillFor(...)`    |
| Borders                       | `Border.surfaceSpec(...)`, `Border.controlSpec(...)`, `Border.flat(...)`, `Border.none()` |
| Alpha helper                  | `Util.alpha(color, alpha)`                                                              |
| Motion duration & opt-out     | `Style.duration(ms)`, `Style.reduceMotion`                                              |

Panel surfaces read text color from the bar when hosted there:

```qml
readonly property color foreground: root.bar ? root.bar.foreground : Commons.Color.foreground
```

Raw `1` is allowed for hairlines and optical geometry. Custom marks such as the
bar glyph may use unit math (`width / 24`) because they are drawings, not
layout.

### Color roles

| Role       | Alias        | Value                                        | Use                                                   |
| :--------- | :----------- | :------------------------------------------- | :---------------------------------------------------- |
| Foreground | `foreground` | bar foreground or `Commons.Color.foreground` | Text, icons, active controls                          |
| Muted      | `dim`        | `Commons.Color.muted`                        | Meta, hints, inactive labels                          |
| Secondary  | `secondary`  | foreground at `0.72`                         | Readable body text at rest                            |
| Accent     | `accent`     | `Commons.Color.accent`                       | Live state, primary action (Record/Stop/Cancel), active tab, cursor, bar dot |
| Urgent     | `urgent`     | `Commons.Color.urgent`                       | Destructive confirmation, errors, update failure      |

### State aliases

These live on the panel root and are used instead of local expressions.

| Alias          | Value                | Use                         |
| :------------- | :------------------- | :-------------------------- |
| `restFill`     | foreground at `0.04` | Row and control rest fill   |
| `hoverFill`    | foreground at `0.08` | Pointer hover               |
| `selectedFill` | foreground at `0.14` | Current / pressed-strong    |
| `hairline`     | foreground at `0.12` | Normal border and separator |
| `strongBorder` | foreground at `0.24` | Emphasized border           |
| `accentSoft`   | accent at `0.16`     | Accent-tinted confirmation  |
| `urgentSoft`   | urgent at `0.16`     | Destructive, update failure |
| `onAccent`     | `inkOn(accent)`      | Ink over accent fills       |
| `onUrgent`     | `inkOn(urgent)`      | Ink over urgent fills       |

`inkOn()` chooses theme background or foreground by contrast ratio. Use it for
any text, glyph, or thumb placed on an accent/urgent fill. Never assume white.

### Alpha ladder

| Surface                 | Alpha  |
| :---------------------- | :----- |
| Rest fill               | `0.04` |
| Hover / keyboard cursor | `0.08` |
| Selected                | `0.14` |
| Pressed                 | `0.22` |
| Hairline                | `0.12` |
| Strong border           | `0.24` |
| Body at rest            | `0.72` |
| Disabled ink            | `0.35` |

Rules:

- No pure black or pure white for content. Black is allowed only for depth:
  keycap shadow, floating-layer shadow, or overlay scrim, never for text, fills,
  or borders on content.
- Never use accent for static headings, ordinary dividers, or decorative icons.
- Never use urgent unless the surface destroys, stops, fails, or warns.
- Do not hardcode the popup backdrop; `KeyboardPanel` supplies
  `Commons.Color.popups.background` and `[popups]` border specs from Omarchy.
- Floating inner cards (`toastCard`, `takeMenuCard`) use
  `Commons.Color.background` with accent/urgent/hairline borders so they remain
  readable over translucent popup glass.
- Light and dark themes must both pass. Test by switching theme, not by
  inverting values.

---

## 4. Typography & Copy

### Typography

The theme font is monospace by default, which suits clocks, values, and keys.

| Token       | Size | Use                                           |
| :---------- | :--- | :-------------------------------------------- |
| `caption`   | 10   | Meta, timestamps, hints, keycaps              |
| `bodySmall` | 11   | Section labels, tab labels, values, shortcuts |
| `body`      | 12   | Default text, rows, buttons, menu items       |
| `subtitle`  | 13   | Reserved for emphasized rows                  |
| `title`     | 14   | Panel title, tooltip icon size                |
| `heading`   | 16   | Empty-state headline                          |
| `display`   | 24   | Countdown base size                           |

Rules:

- Body text is regular weight. Bold is for values, clocks, active tabs, the
  primary action, and the active state, never for paragraphs.
- Section headers are tracked uppercase micro-labels (`caption` + bold +
  `letterSpacing: 1.0`, `foreground` at `0.48`), introducing grouped section cards.
- The countdown number is `display × 2.2`. It is the only oversized text.
- Numbers that change must not shift width. Use monospace and fixed slots for
  clocks and counters.
- Truncate with `Text.ElideRight`. Use `Text.ElideMiddle` only for paths and
  filenames where both ends matter.
- No text below `caption`. No text above the countdown number inside the panel.
- Wrap text only in prose blocks such as setting help and toast bodies.

### Copy

- Sentence case for row labels and controls. “Record”, “Stop”, “Discard?”,
  “Open the recordings folder”.
- Labels are nouns or short verbs. Values are nouns: `30 fps`, `2.0x`, `Off`.
- Shortcut hints are lowercase key names: `r`, `o`, `enter`. Exception:
  `Shift+U` in shortcut tables/tooltips and `Space` / `Enter` / `Esc` / `Tab`
  in inline and footer keycaps.
- Uppercase copy is reserved for tracked section micro-headers (`AUDIO`, `VIDEO`,
  `CAPTURE`, `DEVICES`, `SAVING`, `ZOOM`, `POINTER`, `INPUT DEVICES`).
- Errors state cause + fix, one line. “No microphone found. Pick one in Audio.”
- No exclamation marks. No “Please”. No marketing voice inside the tool.
- Toasts are one sentence and never modal.
- The countdown label is exactly `Recording starts`.
- Empty state is exactly `No takes yet` + `Record something and it will appear
here.`
- Do not name technical internals in the UI (no `warmup`, `trim-start`, `stage`).

---

## 5. Layout, Spacing & Surfaces

### Spacing scale

`Style.space(n)` is the only spacing unit. The panel is dense by design.

| Step     | Value | Use                              |
| :------- | :---- | :------------------------------- |
| Hairline | 1     | Separators, borders              |
| XXS      | 2     | Icon-to-label, cursor edge inset |
| XS       | 4     | Tight stacks                     |
| SM       | 6     | Row inner padding, glyph gaps    |
| MD       | 8     | Control gap, action gap          |
| LG       | 10    | Panel content gap, toast inset   |
| XL       | 12    | Section gap                      |
| XXL      | 14    | Large gaps                       |
| XXL+     | 16    | Tab underline inset              |
| XXXL     | 18    | Empty-state and large gaps       |

### Panel geometry

- Content: **440 × 436** logical pixels (`fittedContentWidth(Style.space(440))`,
  `Style.space(436)`).
- Fixed header: primary actions (38 high) + `10` gap +
  navigation strip (30 high, `4` above, `0` below) + `1` px hairline. The strip
  holds four equal pages (`Recording`, `Visuals`, `History`, `Shortcuts`).
- Fixed footer: `1` px hairline + `8` px top/bottom margin around the `16` px
  keyhint row and trailing `20 × 16` Update chip below the scroll region,
  centered between hairline and card edge.
- The scroll region receives the remaining height and never changes size.
- The scrollbar is always hidden. Wheel, trackpad, and keyboard cursor are the
  only scroll inputs; moving the pointer never scrolls the page.
- Page body spacing: `12` between section groups, `0` between rows inside a
  section card (separated by `1` px dividers). History list spacing: `8`.
- Never add a horizontal margin to the fixed header or footer that the scroll
  body does not share.

### Fixed frame rule

`ui/Panel.qml` uses this structure and must keep it:

```qml
ColumnLayout {
  anchors.fill: parent
  spacing: Style.space(10)

  Row { Layout.fillWidth: true /* Record / Pause / Discard */ }

  Item { Layout.fillWidth: true /* fixed navigation strip */ }

  ScrollView {
    Layout.fillWidth: true
    Layout.fillHeight: true
    // settings, devices, history
  }

  Item { Layout.fillWidth: true /* fixed keyhint footer + compact update cue */ }
}
```

Do not put primary actions, the tab strip, or the footer strip inside the
`ScrollView`. Do not give the `ScrollView` `anchors.fill: parent` inside the
layout. Do not set `implicitHeight` on the key catcher. The top actions, tabs,
and footer are the fixed frame.

### Layout rules

- Align labels on one left edge. Values and inline
  steppers are right-aligned and never push a label into wrapping.
- Settings row height: `34` (`42` with a device subtitle). Action height: `38`.
  Tab height: `30`. Footer keyhint row: `16` with `8` px top/bottom margin below `1` px hairline.
- Take row height: `56`. Thumbnail: `84 × 48`.
- Toggle: `32 × 16`, thumb `12`.
- Icon buttons: at least `22 × 22`, whole and odd where possible.
- Separators are `1` px at `0.06` foreground inside section cards, and `0.12`
  foreground for the navigation and footer hairlines.
- Media and thumbnails sit on a 2 px grid.
- Reserve space for every dynamic value. The bar width expands from
  `Style.bar.iconSlot` when recording to fit the elapsed clock without moving
  the bar.

### Surfaces and corners

All radii derive from `Style.cornerRadius` so `0` px sharp mode stays machined
and rounded mode scales proportionally across every component:

| Surface                                        | Radius                                            |
| :--------------------------------------------- | :------------------------------------------------ |
| Section cards, buttons, inputs, takes, menu, toast | `Style.cornerRadius`                          |
| Key hint chips, thumbnails                     | `Model.scaledRadius(Style.cornerRadius, 4)` (`0` when sharp) |
| Footer keycaps, compact update chip            | `Model.scaledRadius(Style.cornerRadius, 3)` (`0` when sharp) |
| Toggle, toggle thumb                           | `Model.pillRadius(Style.cornerRadius, height)` (`0` when sharp, pill when ≥ 6) |
| Countdown                                      | circle (`width / 2`)                              |
| Cursor accent edge                             | `0` (flush inside clipped card)                   |

Rules:

- Toggles, keycaps, section cards, and buttons all follow the
  user's `Style.cornerRadius` choice (`0` px sharp vs rounded).
- Bordered boxes are reserved strictly for keycaps; static row and action icons
  sit bare on their surfaces without borders.
- Section cards elevate over the canvas with `0.03` foreground fill and a `1` px
  `0.07` foreground border.
- Shadows are allowed only on floating layers (toast, take menu, countdown) and
  keycap chips, and only as soft black shadows. Never on rows, tabs, or buttons.
- The primary action is the only permitted gradient in the panel: a two-stop
  vertical accent shade plus a top highlight. Do not add gradients anywhere
  else.

---

## 6. Panel anatomy

### 6.1 Bar widget

The bar answers “what is happening?” cleanly with no outer pills: the resting
mark when nothing runs, and a bare dot + clock while a take is live.

| State            | Bar                                                    |
| :--------------- | :----------------------------------------------------- |
| Idle             | Drawn screen with a record dot, in the bar's ink       |
| Replay armed     | The same mark plus a small accent dot at its top-right |
| Take             | Bare pulsing dot + elapsed clock, in bar ink           |
| Disabled / error | Never render logs or error text in the bar             |

Rules:

- The resting mark is drawn, not borrowed from the icon font: a `19 × 15`
  screen outline with a `6.4` record dot inside, on a 24-unit coordinate space
  sized from `Style.bar.iconCanvas`. Its size is clamped to the bar's own
  thickness (`min(iconCanvas, barSize - 4)`), so a thin or scaled bar never
  clips it, and it stays upright on a vertical bar.
- The outline and the dot are two paths of one `Shape` with
  `Shape.CurveRenderer`, not a `Canvas` or an image: the paths stay vector in
  the scene graph, so the mark is sharp at every bar size, display scale, and
  press animation, and both paths share one coordinate system so the dot never
  drifts off the screen's centre. A rasterised mark softens once the compositor
  scales it, which reads as low quality beside the shell's font glyphs.
- The mark is bar ink: outline at `0.9`, dot at full, so it reads like the
  bar's own label on a transparent strip. A press shrinks it with the widget,
  so the click is felt.
- The live timer is `Style.space(20)` tall with no capsule fill or border —
  just the `6` px dot, `4` px gap, and clock text with `6` px horizontal
  padding. Its width comes from the clock's advance, so the timer never clips.
  The bar widens from `Style.bar.iconSlot` to the timer when a take starts and
  keeps that width for the whole take, so the clock never moves the bar.
- The panel centres its card on the widget, but never hangs it from the live
  slot: the widget's slot is as wide as its drawing, so a take landing narrows
  it and slides the whole section sideways, and a card anchored to the slot
  would be dragged along in one frame. The card instead hangs from a point
  pinned to the widget's centre when the panel opens, parked in the bar's own
  surface. The bar may reflow under it; the card stays where it was raised,
  under the mark if opened at rest and under the timer if opened mid-take.
- A left or right bar is vertical, and the live timer turns with it: the same
  readout now `Style.space(20)` wide and running down the bar for the clock's
  advance, dot at the top, clock reading down the strip. The bar's own
  thickness sets the slot, so the mark never hangs past the strip and clips.
- The bar can be transparent, so it has no surface colour of its own. Both
  drawings use `bar.barForeground` — the ink Omarchy picks against the wallpaper
  strip behind the bar (`omarchy-bar-text-color`) — never the theme's raw
  foreground, which knows nothing about the wallpaper.
- The clock carries the take: `0:00` while the take is armed (the countdown is
  already on screen, so the bar does not echo it), the live time while frames
  run, the frozen time while paused, and the take's last time while the encoder
  is shutting down. Save jobs run outside the bar's state, so the resting mark
  returns as soon as the next take is not recording; a save landing beside a
  live take never borrows the timer.
- The clock and the dot read exactly like the hour label: full
  `bar.barForeground`, never `muted` or an alpha of the ink. Accent belongs to
  frames running: the dot turns accent and pulses between `0.55` and full while
  recording or capturing.
- Closing keeps the same timer at full ink while the encoder stops and its save
  job is published. There is no dim or disabled state: a new record press is
  accepted immediately and the engine waits out the short shutdown.
- The mark and the timer swap in place with no entrance animation: the bar's
  width change is the state change, and the dot pulse is the only bar loop.
- Bar text centres on the figure height, not the line box, which keeps room
  for descenders and lifts the clock above the line the dot sits on.
- Updates belong to the panel, not the bar: the compact footer cue carries
  the signal. The bar stays two drawings with one meaning.
- `Style.reduceMotion` disables the dot loop rather than shortening it: the dot
  holds full.
- Hover uses one shared bar hover fill. No per-state hover color.
- Click opens the panel. Right-click records or pauses, and saves the replay
  buffer while it is armed. Middle-click opens the recordings folder. Tooltips
  spell this out.

### 6.2 Top frame & primary actions

There is no separate hero status bar above the primary actions, keeping the top
edge dedicated to controls (`Record` / `Stop` / `Cancel`, `Pause` / `Resume`,
`Discard` / `Discard?`) while freeing 32 px for the scroll viewport.

### 6.3 Primary actions (fixed)

Three equal buttons, one row, gap `Style.space(8)`, height `38`.

| Slot | Label                        | Glyph                  | Tone                         | Key |
| :--- | :--------------------------- | :--------------------- | :--------------------------- | :-- |
| 1    | `Record` / `Stop` / `Cancel` | record / stop / cancel | accent                       | `r` |
| 2    | `Pause` / `Resume`, or `Save` while the buffer is armed | pause / play, or replay | neutral                      | `p`, or `b` |
| 3    | `Discard` / `Discard?`       | trash                  | neutral, relabels when armed | `d` |

Rules:

- Primary is the only solid accent surface. It keeps the theme `accent` tone
  across `Record`, `Stop`, and `Cancel` with a subtle vertical shade and a `1` px
  top highlight.
- All three buttons use bare `Style.font.icon` monochrome glyphs (no icon box)
  and always show their `KeyHintChip` (`r`, `p`, `d`).
- Secondary buttons use `restFill` + `0.10` foreground border; cursor uses
  `hoverFill` + `accent` border.
- Disabled buttons sit at opacity `0.38` on `cardFill`, keep their slot, and
  never move.
- Pressed state scales to `0.985` over `90` ms.
- Discard is a two-step action: first press arms and relabels, second press
  discards.
- While the replay buffer is armed and no take is live, slot 2 is the save
  action instead of a disabled `Pause`; it relabels to `Saving…` while the
  request is in flight and returns to `Pause` as soon as a take starts.
- The row stays visible on every destination, History included.

### 6.4 Separator

- `1` px, `0.12` foreground, full content width.
- Fixed hairlines sit at the bottom of the navigation strip and the top of the
  footer strip on every destination.
- Inside grouped section cards, consecutive rows are separated by `1` px
  `0.06` foreground dividers.

### 6.5 Navigation strip

The strip sits above the scroll area and stays fixed on **every** destination,
History included, while the body scrolls underneath it.

- Height `30`; four equal tabs across the strip (`Recording`, `Visuals`,
  `History`, `Shortcuts`).
- Label `bodySmall`; active `foreground` + bold; inactive `foreground` (no dim);
  hover only adds the underline, the label color does not change.
- Active underline: `2` px accent, inset `Style.space(14)` from each side.
- Hover underline: `1` px at `0.5` foreground, no fill.
- `Tab` / `Shift+Tab` cycles left to right across the four strip pages
  (`Recording`, `Visuals`, `History`, `Shortcuts`).
- Each panel open returns to `Recording` and starts without a visible
  keyboard cursor on any destination until the user presses an arrow key or
  `j` / `k` / `h` / `l`.

### 6.5.1 Settings taxonomy

The three workflow pages lead (`Recording`, `Visuals`, `History`), followed by
the read-only `Shortcuts` reference on the trailing end.

| Destination | Belongs here                                                          | Does not belong                  |
| :---------- | :-------------------------------------------------------------------- | :------------------------------- |
| Recording   | Audio section: desktop audio, microphone, noise reduction. Video section: frame rate, quality, codec, resolution cap, container. Capture section: countdown, webcam corner. Replay section: replay buffer, buffer length (with a custom field), buffer storage. Devices section: Input devices, opening the Devices page. Saving section: saved notification, filename prefix, recordings path | Zoom, pointer appearance, or shortcuts |
| Visuals     | Manual zoom, auto zoom, click effects, pointer capture, pointer appearance, show shortcuts | Anything unrelated to how the picture looks |
| History     | Takes, the recordings folder, take actions                            | Settings of any kind             |
| Shortcuts   | Read-only shortcut reference (top-level tab in the strip)             | Editable key bindings            |

Rules:

- Four top-level strip pages (`Recording`, `Visuals`, `History`, `Shortcuts`),
  switched uniformly via `Tab` / `Shift+Tab` (`s` remains a keyboard-only
  shortcut to focus settings rows).
- If a setting fits nowhere, challenge the setting before adding a surface.
- Put the most frequently changed setting first inside a tab. In Recording,
  Audio and Video lead; Capture and Saving follow.
- Visuals is the home for zoom and pointer. Manual zoom comes first: it is the
  live, on-by-default control and is disabled while the pointer is off. Auto
  zoom is the optional save-pass switch and is off by default. Click effects
  follow it: they are the optional save-pass suffix to auto zoom, off by
  default. Pointer capture and pointer appearance follow. Show shortcuts is the
  last, switch-only row in its own Overlay section; it is off by default and
  only takes effect while a take is live.
- Zoom depth and pan step are config-only engine defaults (2× and 60 px); do
  not add rows for them.
- Click effect style is a cycle row (`Off`, `Ripple`, `Halo`). Never a second
  switch or a nested menu.
- Recording uses section labels so the audio, video, capture, and saving groups
  still scan quickly.

The Replay section sits between Capture and Devices, off by default. It has
four rows: **Replay buffer** (a switch), **Buffer length** (a cycle row with a
`Custom` option), **Buffer frame rate** (`Default` / `30` / `60` / `120`, default
`Default`), and **Buffer storage** (`RAM` / `Disk`). A default buffer follows the
Recording frame rate, shown in the row as `Default (60 fps)` so the resolved
value is visible; pinning a rate keeps the buffer lighter or heavier than takes. The buffer encodes continuously, so a
pinned `30` is the lever when the display GPU should not compete with a game.
When `Custom` is
selected, a focused numeric field appears under the card for `2–3600` seconds.
The section is disabled as a whole, with `Needs gpu-screen-recorder`, when that
tool is missing; the length and storage rows stay visible but disabled while the
switch is off. The armed summary lives under the switch (`Last 30s · 60 fps ·
RAM · DP-1`), so the buffer's live rate and state are visible without a separate
status card.

The Devices page is a detail page inside Recording, not a fourth destination.
The `Input devices` row sits in its own Devices section above Saving and opens
the page with the current value `Manage`. The page groups `Desktop audio`,
`Microphone`, and `Camera`; every group starts with the system default (or
`First available camera`), then the connected devices, and keeps a stored but
unplugged device visible with an `(unplugged)` label. Each row is full width
with a glyph tile, a middle-elided name, and an accent check on the current
choice; hovering a truncated name shows the full name in a tooltip. `esc`
returns to the `Input devices` row. The page refreshes both audio and camera
lists when it opens.

### 6.6 Settings rows

- Height `34` (`42` when showing a device subtitle); grouped inside elevated
  section cards (`0.03` fill, `0.07` `1` px border, `Style.cornerRadius`,
  `clip: true`) with `1` px `0.06` dividers between rows.
- Structure: bare monochrome `Style.font.icon` glyph (no icon box), label
  (+ optional `caption` subtitle for audio/camera routing), contextual inline
  keyhint (`Space` / `←/→` / `Enter` shown only on the active row), and value
  control.
- Dependent sub-rows (`Noise reduction` under `Microphone`) stay aligned flush
  with the rest of the section (`12` px left margin, transparent resting row
  fill). When their parent switch is off, they dim (`0.36` opacity), show a
  quiet `Mic off` hint, keep their toggle neutral, and are non-interactive
  (skipped by keyboard navigation and ignoring hover/clicks). Rows that need
  the pointer (`Manual zoom`, `Click effects`) use the same treatment with a
  `Pointer off` hint.
- Cycle rows use an unboxed inline stepper (`‹  value  ›`) where `‹` and `›`
  can be clicked directly to step backward/forward.
- Page rows (`Input devices`) show `Manage ›`.
- Toggle rows: `32 × 16` track + `12 × 12` thumb, both scaled from
  `Style.cornerRadius` via `Model.pillRadius` (`0` px sharp when `cornerRadius`
  is `0`, pill when `≥ 6`). On: accent fill, thumb `onAccent`. Off: foreground
  at `0.16`, thumb foreground at `0.68`. Thumb moves in `120` ms.
- Shortcut rows (Shortcuts tab): height `32`, grouped in a section card,
  `KeyHintChip` + description.
- The cursor accent edge is `3` px (`Math.max(2, Style.space(3))`), flush left
  over the full row height, paired with `0.09` accent surface fill.
- Clicking a cycle row moves forward. Right-click moves backward.
- Long-press is not used.

### 6.7 Filename prefix input

- Height `30`, radius `Style.cornerRadius`, `restFill`, `hairline`.
- Focus border becomes accent in `120` ms.
- Text `body`, foreground; left/right inset `9`; selection uses accent with
  `onAccent` text.
- Helper line below: `caption`, `dim`, wrapped, explains the default filename.
- This is the only persistent text field in the panel; the take actions menu
  opens a transient rename field (6.11).

### 6.8 History page

**Open folder row**

- Height `34`, radius `Style.cornerRadius`, `cardFill` + `cardBorder`.
- Bare folder glyph (`Style.font.icon`), label `body`: `Open the recordings
  folder`.
- Shows its `[o]` `KeyHintChip` on hover or keyboard cursor, plus the `3` px left
  accent edge on cursor.

**Saving row**

One row per live save job, shown above the finished takes, so a take is never
missing from history between Stop and the saved file. Several rows stack while
earlier takes are written beside a new recording.

- Height `56`, radius `Style.cornerRadius`, transparent fill, clipped.
- Thumbnail slot `84 × 48`, square, `0.04` foreground fill and a hairline. Three
  `3` px accent dots pulse inside it as the loading mark, on one shared 1050 ms
  phase and frozen at `0.6` opacity when motion is reduced.
- Title: the name the take will be published as (`.capture` dropped) in
  secondary, `body`, `ElideMiddle`. Falls back to `Saving take`.
- Meta: `Saving · trimming and normalizing audio`, `caption` + `dim`.
- Placeholder only: no hover fill, no row cursor, no take menu, no drag, and no
  key of its own. It is replaced in place by the finished take when the save
  ends: the row is held until the refreshed history carries the take, so the
  swap has no gap and nothing jumps.
- Export jobs use the same row shape. The title is the output file and the meta
  is `Exporting vertical` (or the preset); several export rows stack in start
  order. The row is replaced by the finished clip when it lands, so an export
  never appears as a normal row before it is complete.

**Take row**

- Height `56`, radius `Style.cornerRadius`, clipped.
- Thumbnail `84 × 48`, square, `PreserveAspectCrop`, async.
- Fallback thumbnail: `0.08` foreground fill + play glyph at `title` size,
  `dim`.
- Title: `body`, foreground, bold only on cursor, `ElideMiddle`.
- Meta: `caption`, `dim` (`progress · size · relative time`). Armed trash uses
  `urgent`.
- Overflow button: `PanelActionButton`, glyph `󰇘`, `dim` at rest, accent when
  its menu is open. It is always present but quiet.
- Cursor accent edge: `2` px, inset `2`, height row minus `12`.
- Drag: press and move past the platform drag threshold to copy the video file.
  The payload is `text/uri-list` plus `text/plain`. The panel mask becomes empty
  for the carry so the drop reaches the window below, and the panel yields so
  the shell's click-catchers on other monitors do not take it (Omarchy 4.6+).
  The panel keeps its keyboard focus mode while it yields: Hyprland releases
  held mouse buttons when a focused panel gives up the keyboard. A drag never
  opens the take. A finished carry closes the panel so it cannot
  cover the target window.
- Trash animation: fade `120` ms, then collapse height `160` ms. No spinner, no
  confirmation dialog.
- Click opens the video and closes the panel. Right-click opens the actions menu.

### 6.9 Empty state

- Shown only on the history page with no visible takes.
- Centered in the scroll viewport below the fixed actions and tabs.
- Icon: `46` circle with `0.45` accent border and `10` accent dot.
- Headline: `No takes yet`, `heading`, bold, foreground.
- Body: `Record something and it will appear here.`, `bodySmall`, secondary,
  centered, wrapped.
- No action button. The open-folder row is not shown in this state.
- No illustration, no emoji, no mascot.

### 6.10 Toast (notice)

The toast is the only notification surface. It floats over the body.

- Position: bottom of the panel, `10` inset on left, right, and bottom.
- Width: `min(panel width, Style.space(450))`; height: text + `22`.
- Card: `Commons.Color.background`, radius `Style.cornerRadius`, border accent
  at `0.38` (info) or urgent at `0.55` (error).
- Leading bar: `3` px accent or urgent, full height, animates width in `180` ms.
- Medallion: `22` circle, `0.45` accent/urgent ring, `6` dot.
- Text: `body`, foreground or urgent, wrapped, left inset `46`, right inset `38`.
- Close: `22 × 22` icon button at the top-right, `6` right inset and `5` top
  inset, glyph `󰅖`. Secondary ink at rest; accent or urgent on hover. It stops
  the timer and dismisses the toast immediately.
- Progress: `2` px bottom bar, `0.55` opacity, linear, matches the `1900` ms
  lifetime.
- Show: opacity `160` ms, y `200` ms, scale `200` ms with a gentle `OutBack`
  (`1.06` scale overshoot, `1.12` y overshoot). This is the only overshoot in
  the product.
- Hide: opacity `120` ms, y/scale `150` ms, `InCubic`.
- Only one toast at a time. A new notice replaces the old one.
- Live saves show placeholder `SavingRow` entries inside History (§6.8); other
  feedback (errors, renames, copies, updates) reports through the toast.
- Toast is above content (`z: 900`) and below the take menu (`z: 1000`).

### 6.11 Take actions menu

- Width `220`; row height `30`; padding `Style.space(5)`.
- Card: theme background, hairline border, radius `Style.cornerRadius`.
- Depth: two black offset layers, `0.28` and `0.18`, no blur.
- Row: glyph `20` wide, label `body`, shortcut `caption` secondary.
- Items: `Open` (`enter`), `Cut in Omacut` (`t`), `Export` (`e`), `Share`
  (`u`), `Rename` (`n`), `Delete` (`x`). Delete arms first, then relabels to
  `Confirm delete` in urgent ink.
- Export opens a second card beside the action card, so the action list stays
  visible behind it. It appears when the `Export` row is hovered, and it flips
  to the left when the right edge has no room. Hovering another action closes
  the export card without closing the action card. `←` returns to the action
  card. `Esc` and `q` always close the whole menu, including rename and the
  export card; with no menu open they close the panel.
- `e` with the action card already open shows the export card beside it. `e`
  with no menu open shows the export card **alone**, anchored where the action
  card would be; `Esc` closes it. Its caption is `Enter to export · ← back`
  beside the action card and `Enter to export · Esc to close` when alone.
- The preset rows are `Vertical` `9:16`, `Square` `1:1`, `Portrait` `4:5`,
  the opposite container (`MP4` or `MKV`), and `GIF` `15 fps`.
- A finished export is a leaf: its card shows only the other container and
  `GIF`, never its own container and never a canvas. The caption becomes
  `Convert to MKV or GIF · Esc` (or `MP4 or GIF` for an MKV export, `MP4 or MKV`
  for a GIF). Source takes keep the canvas presets, the opposite container and
  `GIF`; a row whose output already exists, or whose job is running, is dimmed
  and its shortcut reads `Exists` or `Exporting`. Up/down skips dimmed rows, and
  the card height follows the remaining choices.
- Rename replaces the item rows with one text field in the same card. The field
  is prefilled with the take's stem and selected; the recording extension never
  changes. `Enter` renames, `Esc` cancels the edit and returns to the rows.
  The row takes the new name immediately while the engine renames on disk; a
  failed rename reverts the row and reports through the toast.
- `c` copies the selected take's path without opening the menu.
- Cursor row: `selectedFill` + `2` px accent leading edge; destructive rows use
  `urgentSoft` + urgent ink.
- Menu appears and dismisses instantly. No slide, fade, or bounce.
- Dismiss on outside click, `esc`, or after an action.

### 6.12 Countdown

The countdown is a visual, non-blocking overlay hosted **inside `ui/Panel.qml`**.
It must never become a separate overlay plugin kind.

- Overlay window: `reel-countdown`, no keyboard focus, empty input mask.
- Ring: `200 × 200` circle, theme background at `0.94`, border `0.16`
  foreground at `2` px, accent progress arc `3` px with round caps.
- Depth: two black circular shadows at `0.24` and `0.18`.
- Number: accent, `display × 2.2`, bold, pulse from `1.12 → 1` in `190` ms.
- Label: `Recording starts`, `bodySmall`, foreground at `0.68`.
- Ring progress animates in `240` ms `OutCubic`.
- Countdown default is **Off**. Options are `0`, `3`, `5`, `10` seconds.
- The UI must not imply that capture starts after the ring.

### 6.12.1 Shortcut toast

A visual-only overlay hosted in `ui/Service.qml`, never a separate plugin kind and
never a keyboard-focus surface. It arms only while a take is recording (or
paused) and Visuals -> Show shortcuts is on.

- One `reel-shortcuts` layer window per screen, `Overlay` layer, no keyboard
  focus, empty input region, `Ignore` exclusion.
- Card: bottom-centred with a `40` px bottom gap, theme background at `0.94`,
  foreground border at `0.16`, `Style.cornerRadius`, one accent rule on the
  leading edge.
- Keys: accent, `body`, bold, in Omarchy's own order and casing (`SUPER SHIFT +
  RETURN`). Keycode binds show the symbol the leading layout prints (`SUPER + ^`
  for `code:21` on JIS), as the Super+K menu labels them. Action: foreground at
  `0.82`, `bodySmall`, from the same bind list the Super+K keybindings menu
  reads.
- Entries and exits share a path: slide up `10` px and fade in, then back down
  and out. `160` ms opacity and `200` ms translate with `Style.easeOut`, both
  through `Style.duration()` so reduced motion removes the movement. They are
  retargeted from the current value, never restarted, because several shortcuts
  can land inside one hold interval.
- A shortcut stays `1200` ms; a new press replaces the card and restarts that
  window. The hook writes only matched shortcuts, one line at a time, and is
  removed the moment recording stops or the setting turns off.

### 6.13 Footer, compact update cue & tooltips

- **Footer:** Height `16` keyhint row below the `1` px hairline (`8` px top gap
  from hairline, `8` px bottom margin to card edge). Context-aware hints hide
  row-action caps while `cursorActive` is `false` and add `o Folder` on
  History.
- **Update cue:** Compact `20 × 16` chip (`Model.scaledRadius(Style.cornerRadius,
  3)`) pinned to the right edge of the footer.
  - Up to date / idle: dimmed `󰑐` (`0.34` foreground ink, `0.08` border,
    transparent fill) — click or press `Shift+U` to check manually.
  - Update waiting: `↑` in `accent` on `0.14` accent fill and `0.45` accent
    border.
  - Checking: `󰑐` in `secondary` with an animated `2` px `accent` bottom sweep.
  - Failed check: `󰑐` in `urgent` on `urgentSoft` with `0.45` urgent border.
  - Hover/cursor raises fill to `hoverFill` and border to `accent` (or `urgent`
    on error).
- **Tooltips:** Use `PanelToolTip` from `qs.Ui` (never build a custom tooltip).
  Include the shortcut when one exists (e.g. `3 new commits available
  (Shift+U)`, `Check for updates`). Hover only, one line, `caption`,
  sentence case.

---

## 7. Interaction model

### One cursor

The panel root owns all cursor state:

- `cursorActive`
- `focusSection`: `primary`, `settings`, `recents`, `footer`
- `selectedIndex` / `settingsIndex`
- `hoverSection` / `hoverIndex`

Every interactive row wraps its content in `CursorSurface` or consumes
`hasCursor` from the root. A component **must not** read `containsMouse` for its
own color or border. Hover updates the same root state as the keyboard, which
guarantees exactly one highlight on screen.

The shared cursor paint is:

- fill `Style.hoverFillFor(foreground, accent)`
- border `Border.controlSpec("hover-cursor", foreground, accent)`
- leading accent edge `2` px on list rows

### States

| State                   | Treatment                                                |
| :---------------------- | :------------------------------------------------------- |
| Rest                    | `restFill` for buttons/fields; transparent for list rows |
| Hover                   | `hoverFill`                                              |
| Keyboard cursor         | Same as hover, plus a `1` px accent border               |
| Current / selected      | `selectedFill`, accent leading edge                      |
| Pressed                 | `selectedFill` (buttons also scale `0.985`)              |
| Disabled                | opacity `0.35`, no hover, no cursor change               |
| Focus ring (text input) | accent border, `120` ms                                  |

Rules:

- Keyboard cursor and hover must be visually identical except for the accent
  border.
- Focus is always visible. Never remove a border without replacing it.
- Hit targets are at least `22 × 22`; row targets are `30` or `38` high.
- Pointer cursors: pointing hand for actions, arrow for info rows and text.

### Keyboard

| Key               | Action                               |
| :---------------- | :----------------------------------- |
| `Shift+U`         | Update Reel in a terminal            |
| `↑` `↓` / `j` `k` | Move between rows (wakes cursor first) |
| `←` `→`           | Move horizontally or step options    |
| `h` `l`           | Move horizontally or cycle an option |
| `enter` / `space` | Activate, toggle, or open (when cursor active) |
| `tab`             | Cycle `Recording` / `Visuals` / `History` / `Shortcuts` (`Shift+Tab` reverses) |
| `r`               | Start or stop a take                 |
| `Shift+R`         | Record the focused monitor, no picker |
| `p`               | Pause or resume                      |
| `d`               | Discard the current take             |
| `Ctrl+Scroll`     | Zoom during a take                   |
| `s`               | Focus the settings rows              |
| `t`               | Cut the selected take in Omacut      |
| `a`               | Open the take actions menu           |
| `x` / `delete`    | Trash the selected take              |
| `u`               | Share the selected take              |
| `n`               | Rename the selected take             |
| `c`               | Copy the selected take's path        |
| `o`               | Open the recordings folder and close |
| `q`               | Close the panel                      |
| `esc`             | Go back, cancel countdown, or close  |

Rules:

- `esc` cancels a selection or countdown, but never stops an active take.
- The panel may close while recording without stopping the take.
- Movement triggers `ensureCursorVisible()` so the cursor never hides behind
  the fixed header or the panel edge.
- Typing in the filename prefix blocks single-key shortcuts.
- Letter shortcuts follow the key, not the script: on a Cyrillic, Greek,
  Hebrew or Arabic layout, the key where `r` sits on US QWERTY still starts a
  take. Latin layouts (Dvorak, AZERTY) keep their own letters.

### Scrolling

- Hidden scrollbar. Wheel and trackpad work normally.
- Hovering within `64` px of the top or bottom edge starts silent auto-scroll
  while the pointer stays in that zone. There is **no visible edge indicator
  line**.
- Auto-scroll runs on a `16` ms timer and accelerates from `3` to `7` px per
  tick. It stops at the content bounds.
- The primary actions, navigation strip, and footer are not part of the scroll
  region.
- Opening the panel, entering history, and switching settings tabs reset the
  scroll to the top.

---

## 8. Motion

| Moment                                  | Duration           | Easing             |
| :-------------------------------------- | :----------------- | :----------------- |
| Hover / cursor color (shell primitives) | `60` ms            | OutCubic           |
| Button press scale                      | `90` ms            | OutCubic           |
| Hover, focus, border, chip              | `120` ms           | OutCubic           |
| Tab hover underline, trash fade         | `120` ms           | OutCubic           |
| Tab active underline                    | `150` ms           | OutCubic           |
| Toast hide                              | `120`–`150` ms     | InCubic            |
| Trash row collapse                      | `160` ms           | OutCubic           |
| Toast show                              | `160`–`200` ms     | OutCubic / OutBack |
| Leading toast bar                       | `180` ms           | OutCubic           |
| Countdown pulse                         | `190` ms           | OutCubic           |
| Countdown ring                          | `240` ms           | OutCubic           |
| Bar take dot pulse                      | `1000` ms each way | InOutQuad          |

Rules:

- Animate opacity, color, small offsets, and small scale only.
- Never animate width, height, or font size — except the trash row collapse,
  which removes a row without a jump, and the tab underline width, which tracks
  the active tab.
- No spring, no generic bounce. The toast is the only overshoot, and it is
  capped at `1.06` scale / `1.12` y.
- Wrap every duration in `Style.duration(ms)`.
- The bar recording dot is the only looping animation.
- Respect `Style.reduceMotion`. Infinite loops must be disabled, not shortened.
- No animation on scroll.
- No spinner. Progress is shown by a ring, a bar, or a state label.

### Signature moments

Spend polish only here:

1. **Start.** The resting mark gives way to the live bar timer as frames run.
2. **Open.** The panel fades and lifts once; nothing inside jumps.
3. **Save.** The toast confirms the save and the new take appears at the top of
   history.

If a fourth signature animation is proposed, remove one of these instead.

### 8.1 Click effects (rendered)

Click effects are burned into the saved take by the save pass, not painted by
the panel. They do not spend the panel's motion budget and are not one of the
signature moments above.

- Off by default. Styles: **Ripple**, **Halo**.
- Color: the active theme accent. The ring, glow, echo, and core are all the
  accent or a lighter accent, never a white fill. A dark hairline carries
  contrast on both light and dark content, so the effect is never carried by
  hue alone.
- Scale: the base radius is about 3.6% of the shorter source side, clamped to
  22–66 px. The ring grows to roughly 1.5× that radius. Because the shapes are
  composited before the camera pass, an auto-zoom block scales and moves them
  with the picture instead of leaving them floating at screen size.
- Ripple: a soft accent halo, a crisp accented ring, a thin trailing accent
  echo, and a lighter accent core. Ring 620 ms, halo 940 ms.
- Halo: a soft accent bloom with a lighter accent inner glow and a short accent
  core. No hard ring. 940 ms.
- Easing is ease-out over two or three scale stages. No spring, no bounce, no
  overshoot, no loop.
- The resolved accent is saved in `project.json`, so a re-render keeps the look
  the take was recorded with. Turning the row Off is the opt-out; the panel's
  reduce-motion setting governs interface motion, not recorded output.

---

## 9. Iconography

- Nerd Font glyphs only in the panel. No emoji, no mixed icon sets.
- The bar has two states, never icon-font glyphs: the resting screen mark, and
  the bare dot + elapsed clock.
- One glyph per row, optical size `12`–`14`, `muted` or `secondary` at rest.
- Every row and action gets its own glyph. Never reuse one glyph for two
  different meanings, even across tabs: a camera is not a camera device, a
  microphone is not noise reduction, and manual zoom is not auto zoom.
- Glyph tiles are `24 × 24`, square, `restFill`, `hairline`.
- A glyph never replaces a text label for a primary action.
- Icon-only buttons are allowed for history, overflow, and tooltip-backed
  actions. Every one needs a tooltip and a keyboard path.
- Optical centering beats mathematical centering. Nudge inside the slot when a
  glyph looks low.

---

## 10. Accessibility

- Body and labels must remain readable at `caption` and above. `muted` is for
  meta only, never for a label the user must read to act.
- State is never carried by color alone: pair accent with a dot, weight, glyph,
  label, or position.
- Everything reachable by pointer is reachable by keyboard, in the same order.
- Respect `Style.reduceMotion`, `Style.font` scale, and spacing scale. No fixed
  pixel font sizes in UI text.
- Use `inkOn()` for text on accent/urgent fills.
- Test at `base-size` 10, 12, and 16, in a light theme, and with reduced motion.
- The countdown never takes focus and never blocks the desktop.
- Trash is reversible (system trash) and optimistic. Save is confirmed by toast.
- Keep the panel usable while recording. Closing the panel never stops a take.

---

## 11. Engineering contract

### Do

- Use `Style.*`, `Commons.Color.*`, and `Util.alpha()`.
- Use `CursorSurface`, `PanelActionButton`, `PanelSectionHeader`,
  `BorderSurface`, `KeyboardPanel`, and `PanelToolTip` from `qs.Ui`.
- Keep one source of cursor state on the panel root.
- Keep the fixed header structure from §5.
- Keep `contentHeight: Style.space(436)` and
  `fittedContentWidth(Style.space(440))`.
- Add a `Behavior` for every color/border/opacity change that has a state.
- Update this document in the same change as any visual change.

### Do not

- Do not introduce a private palette or hardcoded hex for UI color.
- Do not add a second hover style, focus style, or highlight.
- Do not put dynamic content in the fixed header without a reserved slot.
- Do not add a live preview, slow motion, or a second overlay window.
- Do not add spinners, skeletons, shimmer, or loading illustrations.
- Do not add nested modals. Use the take menu or a toast.
- Do not add a visible scroll-edge indicator.
- Do not restyle Omarchy primitives locally. Fix the shared component instead.
- Do not use emoji or marketing copy.
