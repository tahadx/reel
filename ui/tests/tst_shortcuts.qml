import QtQuick
import QtTest
import "../Shortcuts.js" as Shortcuts

TestCase {
  name: "Shortcuts"

  readonly property string binds: JSON.stringify([
    { mouse: false, submap: "", modmask: 64, key: "K", description: "Keybindings" },
    { mouse: false, submap: "", modmask: 65, key: "RETURN", description: "Browser" },
    { mouse: false, submap: "", modmask: 72, key: "F", description: "Full width" },
    { mouse: false, submap: "", modmask: 0, key: "PRINT", description: "Screenshot" },
    { mouse: false, submap: "", modmask: 64, key: "X", description: "" },
    { mouse: true, submap: "", modmask: 64, key: "Y", description: "Mouse bind" },
    { mouse: false, submap: "resize", modmask: 64, key: "Z", description: "Submap bind" },
    { mouse: false, submap: "", modmask: 0, key: "Escape", non_consuming: true, description: "Superwhisper: cancel" },
    { mouse: false, submap: "", modmask: 4, key: "SPACE", non_consuming: true, description: "Direct input" },
    { mouse: false, submap: "", modmask: 8, key: "Alt_R", release: true, non_consuming: true, description: "Stop dictation" }
  ])

  readonly property string keymap: "xkb_keymap {\nxkb_keycodes \"evdev\" {\n"
    + "  <AC09> = 45;\n  <RTRN> = 36;\n  <LFSH> = 50;\n};\n"
    + "xkb_symbols \"pc\" {\n"
    + "  key <AC09> { [ l, L ] };\n"
    + "  key <RTRN> { [ Return ] };\n"
    + "  key <LFSH> { [ Shift_L ] };\n};\n};\n"

  readonly property string keycodeBinds: JSON.stringify([
    { mouse: false, submap: "", modmask: 64, key: "", keycode: 21, description: "Shrink window left" },
    { mouse: false, submap: "", modmask: 64, key: "code:20", description: "Expand window left" },
    { mouse: false, submap: "", modmask: 12, key: "", keycode: 49, description: "Toggle Quake console" },
    { mouse: false, submap: "", modmask: 64, key: "", keycode: 0, description: "No keycode" },
    { mouse: false, submap: "", modmask: 64, key: "", keycode: 99, description: "Unknown keycode" }
  ])

  readonly property string usKeymap: "xkb_keymap {\nxkb_keycodes \"evdev\" {\n"
    + "  <AE11> = 20;\n  <AE12> = 21;\n  <TLDE> = 49;\n  <LFSH> = 50;\n};\n"
    + "xkb_symbols \"pc\" {\n"
    + "  key <AE11> { [ minus, underscore ] };\n"
    + "  key <AE12> { [ equal, plus ] };\n"
    + "  key <TLDE> { [ grave, asciitilde ] };\n"
    + "  key <LFSH> { [ Shift_L ] };\n};\n};\n"

  readonly property string jpKeymap: "xkb_keymap {\nxkb_keycodes \"evdev\" {\n"
    + "  <AE11> = 20;\n  <AE12> = 21;\n  <TLDE> = 49;\n  <LFSH> = 50;\n};\n"
    + "xkb_symbols \"pc\" {\n"
    + "  key <AE11> { [ minus, equal ] };\n"
    + "  key <AE12> { [ asciicircum, asciitilde ] };\n"
    + "  key <TLDE> {\n    symbols[1]= [ Zenkaku_Hankaku, Kanji ];\n  };\n"
    + "  key <LFSH> { [ Shift_L ] };\n};\n};\n"

  readonly property string deKeymap: "xkb_keymap {\nxkb_keycodes \"evdev\" {\n"
    + "  <TLDE> = 49;\n  <LFSH> = 50;\n};\n"
    + "xkb_symbols \"pc\" {\n"
    + "  key <TLDE> {\n    type= \"PC_ALT_LEVEL2\",\n    symbols[1]= [ dead_circumflex, degree ];\n  };\n"
    + "  key <LFSH> { [ Shift_L ] };\n};\n};\n"

  function test_comboKeysOrdersModifiersLikeOmarchy() {
    compare(Shortcuts.comboKeys(64, "k"), "SUPER + K")
    compare(Shortcuts.comboKeys(69, "SPACE"), "SUPER SHIFT CTRL + SPACE")
    compare(Shortcuts.comboKeys(72, "f"), "SUPER ALT + F")
    compare(Shortcuts.comboKeys(0, "PRINT"), "PRINT")
    compare(Shortcuts.comboKeys(64, "ß"), "SUPER + ß")
    compare(Shortcuts.comboKeys(64, ""), "")
  }

  function test_parseBindsDropsUnusableRows() {
    var list = Shortcuts.parseBinds(binds)
    compare(list.length, 5)
    compare(list[0].keys, "SUPER + K")
    compare(list[0].label, "Keybindings")
    compare(list[1].keys, "SUPER SHIFT + RETURN")
    compare(list[3].keys, "PRINT")
    // Passive bare-key hooks and release halves are app events, not shortcuts.
    compare(list.filter(function(b) { return b.key === "ESCAPE" }).length, 0)
    compare(list.filter(function(b) { return b.key === "ALT_R" }).length, 0)
    // A modified non-consuming bind is still a desktop shortcut.
    compare(list[4].keys, "CTRL + SPACE")
    compare(list[4].label, "Direct input")
  }

  function test_parseBindsSurvivesGarbage() {
    compare(Shortcuts.parseBinds(""), [])
    compare(Shortcuts.parseBinds("{"), [])
    compare(Shortcuts.parseBinds("null"), [])
  }

  function test_keycodeBindsReadTheLeadingLayout() {
    // On US the menu prints the key's own name; on JIS code:21 is the key
    // that prints ^, and on German code:49 prints ^ through dead_circumflex.
    var us = Shortcuts.parseBinds(keycodeBinds, Shortcuts.parseKeymap(usKeymap).symbolByCode)
    compare(us.length, 3)
    compare(us[0].key, "EQUAL")
    compare(us[0].keys, "SUPER + EQUAL")
    compare(us[0].label, "Shrink window left")
    compare(us[1].key, "MINUS")
    compare(us[1].keys, "SUPER + MINUS")
    compare(us[2].key, "GRAVE")
    compare(us[2].keys, "CTRL ALT + ~")

    var jp = Shortcuts.parseBinds(keycodeBinds, Shortcuts.parseKeymap(jpKeymap).symbolByCode)
    compare(jp[0].key, "ASCIICIRCUM")
    compare(jp[0].keys, "SUPER + ^")

    var de = Shortcuts.parseBinds(keycodeBinds, Shortcuts.parseKeymap(deKeymap).symbolByCode)
    compare(de.length, 1)
    compare(de[0].key, "DEAD_CIRCUMFLEX")
    compare(de[0].keys, "CTRL ALT + ^")
  }

  function test_keycodeBindsNeedAKeymap() {
    compare(Shortcuts.parseBinds(keycodeBinds).length, 0)
  }

  function test_parseKeymapReadsBothSections() {
    var map = Shortcuts.parseKeymap(keymap).symbolByCode
    compare(map[45], "L")
    compare(map[36], "RETURN")
    compare(map[50], "SHIFT_L")
  }

  function test_buildMapUsesOnlyXkbKeycodes() {
    var lines = Shortcuts.buildMap(binds, keymap).trim().split("\n")
    verify(lines.indexOf("M\t50\t1") >= 0)
    verify(lines.indexOf("S\t45\tL") >= 0)
    verify(lines.indexOf("B\t64\tK\tSUPER + K\tKeybindings") >= 0)
    verify(lines.indexOf("B\t65\tRETURN\tSUPER SHIFT + RETURN\tBrowser") >= 0)
    // Shifted duplicates would collide with a different real keycode.
    verify(lines.indexOf("S\t37\tL") < 0)
    verify(lines.indexOf("M\t42\t1") < 0)
    // Unlabelled, mouse and submap binds never reach the hook.
    compare(lines.filter(function(line) { return line.indexOf("\tX\t") >= 0 }).length, 0)
    compare(lines.filter(function(line) { return line.indexOf("\tY\t") >= 0 }).length, 0)
    compare(lines.filter(function(line) { return line.indexOf("\tZ\t") >= 0 }).length, 0)
  }

  function test_buildMapResolvesKeycodeBindsForTheHook() {
    var jp = Shortcuts.buildMap(keycodeBinds, jpKeymap).trim().split("\n")
    verify(jp.indexOf("S\t21\tASCIICIRCUM") >= 0)
    verify(jp.indexOf("B\t64\tASCIICIRCUM\tSUPER + ^\tShrink window left") >= 0)
    verify(jp.indexOf("B\t64\tMINUS\tSUPER + MINUS\tExpand window left") >= 0)
    verify(jp.indexOf("B\t12\tZENKAKU_HANKAKU\tCTRL ALT + ZENKAKU_HANKAKU\tToggle Quake console") >= 0)
    // Unknown keycodes and code 0 never reach the hook.
    compare(jp.filter(function(line) {
      return line.indexOf("No keycode") >= 0 || line.indexOf("Unknown keycode") >= 0
    }).length, 0)

    var de = Shortcuts.buildMap(keycodeBinds, deKeymap).trim().split("\n")
    verify(de.indexOf("B\t12\tDEAD_CIRCUMFLEX\tCTRL ALT + ^\tToggle Quake console") >= 0)
  }

  function test_keysymAndKeycodeBindsShareOneMapEntry() {
    var both = JSON.stringify([
      { mouse: false, submap: "", modmask: 12, key: "equal", description: "Reel zoom in" },
      { mouse: false, submap: "", modmask: 12, key: "", keycode: 21, description: "Reel zoom in" }
    ])
    var lines = Shortcuts.buildMap(both, usKeymap).trim().split("\n")
    compare(lines.filter(function(line) {
      return line.indexOf("B\t12\t") === 0
    }).length, 1)
    verify(lines.indexOf("B\t12\tEQUAL\tCTRL ALT + EQUAL\tReel zoom in") >= 0)
  }

  function test_parseEventSplitsKeysAndAction() {
    var event = Shortcuts.parseEvent("7\tSUPER + K\tKeybindings")
    compare(event.seq, "7")
    compare(event.keys, "SUPER + K")
    compare(event.label, "Keybindings")
    compare(Shortcuts.parseEvent("").keys, "")
  }

  function test_cleanCollapsesSeparators() {
    compare(Shortcuts.clean("  a\t\tb\n c ", 10), "a b c")
    compare(Shortcuts.clean("abcdef", 3), "abc")
  }
}
