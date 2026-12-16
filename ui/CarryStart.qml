import QtQuick

// The moment between a take row recognising a drag and the platform drag
// starting.
//
// The panel has to get out of the way first, and part of that is the shell
// deleting the click-catchers it keeps over the other monitors. Those deletes
// are deferred, and the platform drag runs a nested event loop that holds them
// back until it returns, so a drag started in the same turn still hits the
// catchers. Ask the panel to yield, then start from a later turn.
QtObject {
  id: root

  // The function that starts the drag. Plain rather than a signal: it does not
  // return until the drop, a history refresh can destroy the row meanwhile, and
  // Qt aborts the process when an object dies inside one of its own handlers.
  property var start: null
  property bool waiting: false

  // true: step aside for a drag. false: the drag never started, come back.
  // Nothing is sent once start() has been called; the row owns the carry then.
  signal yieldRequested(bool yielding)

  function request() {
    if (root.waiting) return
    root.waiting = true
    root.yieldRequested(true)
    delay.start()
  }

  function cancel() {
    if (!root.waiting) return
    root.waiting = false
    delay.stop()
    root.yieldRequested(false)
  }

  function launch() {
    if (!root.waiting) return
    root.waiting = false
    if (root.start) root.start()
  }

  property Timer delay: Timer {
    id: delay
    interval: 1
    // Leaves this handler before the drag begins, for the reason above.
    onTriggered: Qt.callLater(root.launch)
  }

  // A history refresh can replace the row while it waits.
  Component.onDestruction: root.cancel()
}
