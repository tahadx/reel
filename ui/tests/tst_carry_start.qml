import QtQuick
import QtTest
import ".." as Reel

// What a take row relies on before it starts a drag: the panel has stepped
// aside, and whatever that deleted is really gone.
TestCase {
  id: testCase
  name: "CarryStart"

  property bool yielding: false
  property var log: []
  property var catcher: null
  property bool catcherGone: false
  // Stands in for the platform drag, which does not return until the drop.
  property var duringDrag: null

  Component {
    id: startComponent
    Reel.CarryStart {
      onYieldRequested: function(yielding) {
        testCase.yielding = yielding
        testCase.log.push(yielding ? "yield" : "return")
        // As the shell does: the catcher's delete is deferred, not immediate.
        if (yielding && testCase.catcher) testCase.catcher.destroy()
      }
      start: function() {
        testCase.log.push(testCase.catcher === null || testCase.catcherGone
          ? "start" : "start with the catcher still up")
        if (testCase.duringDrag) testCase.duringDrag()
      }
    }
  }

  Component {
    id: catcherComponent
    QtObject { Component.onDestruction: testCase.catcherGone = true }
  }

  Repeater {
    id: rows
    model: []
    Item {
      id: row
      property var carry: startComponent.createObject(row)
    }
  }

  // A drag is recognised inside an event, never from the test's own stack.
  Timer {
    id: inEvent
    property var run: null
    interval: 0
    onTriggered: inEvent.run()
  }

  function runInEvent(callback) {
    inEvent.run = callback
    inEvent.start()
    tryCompare(inEvent, "running", false)
  }

  function init() {
    testCase.yielding = false
    testCase.log = []
    testCase.catcher = null
    testCase.catcherGone = false
    testCase.duringDrag = null
  }

  function test_yieldsFirstAndStartsInALaterTurn() {
    var start = createTemporaryObject(startComponent, testCase)
    var sameTurn = []
    runInEvent(function() {
      start.request()
      sameTurn = testCase.log.slice()
    })
    compare(sameTurn, ["yield"])
    tryVerify(function() { return testCase.log.length === 2 })
    compare(testCase.log, ["yield", "start"])
    verify(testCase.yielding)
  }

  function test_theCatcherIsGoneWhenTheDragStarts() {
    var start = createTemporaryObject(startComponent, testCase)
    testCase.catcher = catcherComponent.createObject(testCase)
    runInEvent(function() { start.request() })
    tryVerify(function() { return testCase.log.length === 2 })
    compare(testCase.log, ["yield", "start"])
  }

  function test_aReleaseBeforeTheStartBringsThePanelBack() {
    var start = createTemporaryObject(startComponent, testCase)
    runInEvent(function() {
      start.request()
      start.cancel()
    })
    wait(30)
    compare(testCase.log, ["yield", "return"])
    verify(!testCase.yielding)
  }

  function test_aRowReplacedWhileWaitingBringsThePanelBack() {
    var start = startComponent.createObject(testCase)
    runInEvent(function() {
      start.request()
      start.destroy()
    })
    tryVerify(function() { return testCase.log.length === 2 })
    wait(30)
    compare(testCase.log, ["yield", "return"])
    verify(!testCase.yielding)
  }

  function test_aLateReleaseLeavesTheCarryAlone() {
    var start = createTemporaryObject(startComponent, testCase)
    runInEvent(function() { start.request() })
    tryVerify(function() { return testCase.log.length === 2 })
    start.cancel()
    compare(testCase.log, ["yield", "start"])
    verify(testCase.yielding)
  }

  function test_aCancelDuringTheDragLeavesTheCarryAlone() {
    var start = createTemporaryObject(startComponent, testCase)
    testCase.duringDrag = function() { start.cancel() }
    runInEvent(function() { start.request() })
    tryVerify(function() { return testCase.log.length === 2 })
    compare(testCase.log, ["yield", "start"])
    verify(testCase.yielding)
  }

  // A take that finishes saving rebuilds the history rows, the dragged one
  // included. Starting the drag from a signal handler makes this abort.
  function test_rowsReplacedDuringTheDragAreHarmless() {
    var returned = false
    rows.model = [1, 2]
    testCase.duringDrag = function() {
      rows.model = [1, 2, 3]
      wait(50)
      returned = true
    }
    runInEvent(function() { rows.itemAt(0).carry.request() })
    tryVerify(function() { return returned })
    compare(testCase.log, ["yield", "start"])
    compare(rows.count, 3)
  }

  function test_moreMovementDoesNotAskTwice() {
    var start = createTemporaryObject(startComponent, testCase)
    runInEvent(function() {
      start.request()
      start.request()
    })
    wait(30)
    compare(testCase.log, ["yield", "start"])
  }
}
