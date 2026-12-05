import QtQuick
import QtTest
import "../Model.js" as Model

TestCase {
  name: "HistoryActions"

  function test_playsInMpvWhenPresent() {
    compare(Model.playCommand("/videos/reel.mp4"), [
      "mpv", "--force-window=yes", "--", "/videos/reel.mp4"
    ])
  }

  function test_playIgnoresRowsWithoutAPath() {
    compare(Model.playCommand(""), [])
    compare(Model.playCommand(null), [])
  }

  function test_cutAlwaysUsesOmacut() {
    compare(Model.cutCommand("/videos/reel.mp4", true), [
      "omacut", "/videos/reel.mp4"
    ])
  }

  function test_cutNeedsOmacut() {
    compare(Model.cutCommand("/videos/reel.mp4", false), [])
    compare(Model.cutCommand("", true), [])
    compare(Model.cutCommand(null, true), [])
  }

  function test_exportCommandUsesAPreset() {
    compare(Model.exportCommand("/videos/reel.mp4", "vertical"), [
      "reel", "export", "/videos/reel.mp4", "--preset", "vertical", "--detach", "--json"
    ])
    compare(Model.exportCommand("/videos/reel.mp4", " GIF "), [
      "reel", "export", "/videos/reel.mp4", "--preset", "gif", "--detach", "--json"
    ])
    compare(Model.exportCommand("", "vertical"), [])
    compare(Model.exportCommand("/videos/reel.mp4", ""), [])
  }

  function test_exportPresetsCarryThePanelLabels() {
    compare(Model.exportPresets.length, 6)
    compare(Model.exportPresets[0].key, "vertical")
    compare(Model.exportPresets[0].label, "Vertical")
    compare(Model.exportPresets[0].detail, "9:16")
    compare(Model.exportPresets[3].key, "mp4")
    compare(Model.exportPresets[3].label, "MP4")
    compare(Model.exportPresets[4].key, "mkv")
    compare(Model.exportPresets[4].label, "MKV")
    compare(Model.exportLabel("vertical"), "Vertical")
    compare(Model.exportLabel("mp4"), "MP4")
    compare(Model.exportLabel("mkv"), "MKV")
    compare(Model.exportLabel("gif"), "GIF")
    compare(Model.exportLabel("unknown"), "Take")
  }

  function test_exportVariantReadsTheFileName() {
    compare(Model.exportVariant("/videos/reel.vertical.mp4"), "vertical")
    compare(Model.exportVariant("/videos/reel.square.mp4"), "square")
    compare(Model.exportVariant("/videos/reel.portrait.mp4"), "portrait")
    compare(Model.exportVariant("/videos/reel.wide.mp4"), "wide")
    compare(Model.exportVariant("/videos/reel.web.mp4"), "web")
    compare(Model.exportVariant("/videos/reel.vertical.mkv"), "vertical")
    compare(Model.exportVariant("/videos/reel.mp4.mkv"), "mkv")
    compare(Model.exportVariant("/videos/reel.mkv.mp4"), "mp4")
    compare(Model.exportVariant("/videos/reel.gif"), "gif")
    compare(Model.exportVariant("/videos/reel.mp4"), "")
    compare(Model.exportVariant("/videos/reel.mkv"), "")
  }

  function test_exportOptionsKeepEverySourcePreset() {
    var options = Model.exportOptions(
      { path: "/videos/reel.mp4", variant: "", exports: [] }, [])
    compare(options.length, 5)
    compare(options[0].key, "vertical")
    compare(options[0].enabled, true)
    compare(options[3].key, "mkv")
    compare(options[4].key, "gif")
  }

  function test_exportOptionsOfferTheOtherContainerForASource() {
    var mp4 = Model.exportOptions(
      { path: "/videos/reel.mp4", variant: "", exports: [] }, [])
    compare(mp4[3].key, "mkv")
    for (var i = 0; i < mp4.length; i++) compare(mp4[i].key !== "mp4", true)

    var mkv = Model.exportOptions(
      { path: "/videos/reel.mkv", variant: "", exports: [] }, [])
    compare(mkv[3].key, "mp4")
    for (var j = 0; j < mkv.length; j++) compare(mkv[j].key !== "mkv", true)
  }

  function test_exportOptionsDisableExistingSourceVariants() {
    var options = Model.exportOptions({
      path: "/videos/reel.mp4",
      variant: "",
      exports: ["vertical", "gif"]
    }, [])
    compare(options[0].key, "vertical")
    compare(options[0].enabled, false)
    compare(options[0].detail, "Exists")
    compare(options[1].key, "square")
    compare(options[1].enabled, true)
    compare(options[3].key, "mkv")
    compare(options[3].enabled, true)
    compare(options[4].key, "gif")
    compare(options[4].enabled, false)
  }

  function test_exportOptionsAcceptListLikeExports() {
    // QVariantList from the service bridge is array-like, not a JS Array.
    var options = Model.exportOptions({
      path: "/videos/reel.mp4",
      variant: "",
      exports: { 0: "vertical", length: 1 }
    }, [])
    compare(options[0].key, "vertical")
    compare(options[0].enabled, false)
  }

  function test_exportOptionsTurnAVerticalIntoTheOtherContainerOrGif() {
    var options = Model.exportOptions({
      path: "/videos/reel.vertical.mp4",
      variant: "vertical",
      exports: ["gif"]
    }, [])
    compare(options.length, 2)
    compare(options[0].key, "mkv")
    compare(options[0].enabled, true)
    compare(options[1].key, "gif")
    compare(options[1].enabled, false)
  }

  function test_exportOptionsNeverRepeatAContainer() {
    var web = Model.exportOptions({
      path: "/videos/reel.web.mp4", variant: "web", exports: []
    }, [])
    compare(web.length, 2)
    compare(web[0].key, "mkv")
    compare(web[1].key, "gif")

    var mkv = Model.exportOptions({
      path: "/videos/reel.vertical.mkv", variant: "vertical", exports: []
    }, [])
    compare(mkv.length, 2)
    compare(mkv[0].key, "mp4")
    compare(mkv[1].key, "gif")

    var mp4 = Model.exportOptions({
      path: "/videos/reel.mp4.mkv", variant: "mkv", exports: []
    }, [])
    compare(mp4.length, 2)
    compare(mp4[0].key, "mp4")
    compare(mp4[1].key, "gif")

    var gif = Model.exportOptions({
      path: "/videos/reel.gif", variant: "gif", exports: []
    }, [])
    compare(gif.length, 2)
    compare(gif[0].key, "mp4")
    compare(gif[1].key, "mkv")
  }

  function test_exportOptionsDisableALiveJob() {
    var options = Model.exportOptions({
      path: "/videos/reel.mp4", variant: "", exports: []
    }, [{
      kind: "export",
      file: "/videos/reel.mp4",
      preset: "vertical"
    }])
    compare(options[0].key, "vertical")
    compare(options[0].enabled, false)
    compare(options[0].detail, "Exporting")
    compare(options[1].enabled, true)
  }

  function test_savingRowShowsThePublishedName() {
    compare(Model.savingTitle("/videos/reel-2026-11-06_17-00-00.capture.mp4"),
      "reel-2026-11-06_17-00-00.mp4")
    compare(Model.savingTitle("/videos/reel-2026-11-06_17-00-00.mp4"),
      "reel-2026-11-06_17-00-00.mp4")
    compare(Model.publishedPath("/videos/reel-2026-11-06_17-00-00.capture.mp4"),
      "/videos/reel-2026-11-06_17-00-00.mp4")
    compare(Model.publishedPath(""), "")
    compare(Model.savingTitle(""), "Saving take")
    compare(Model.savingTitle(null), "Saving take")
  }

  function test_savingPlaceholderWaitsForThePublishedTake() {
    var path = "/videos/reel-2026-11-06_17-00-00.mp4"
    var take = { path: path, preview: "/previews/reel.jpg" }
    // A stale refresh with no take, or a different row count, must not release
    // the placeholder: only the published path is proof the take landed.
    compare(Model.savingLanded([], path), false)
    compare(Model.savingLanded([{ path: "/videos/older.mp4" }], path), false)
    compare(Model.savingLanded([take], path), true)
    compare(Model.savingLanded([take, { path: "/videos/older.mp4" }], path), true)
    compare(Model.savingLanded([take], ""), false)
    compare(Model.savingLanded(null, path), false)
  }

  function test_saveJobsKeepExportMetadata() {
    var exports = Model.saves({
      saves: [
        { id: "e", kind: "export", preset: "vertical", output: "/videos/a.vertical.mp4" },
        { id: "s", file: "/videos/b.capture.mp4", output: "/videos/b.mp4" }
      ]
    })
    compare(exports[0].kind, "export")
    compare(exports[0].preset, "vertical")
    compare(exports[1].kind, "save")
    compare(exports[1].preset, "")
  }

  function test_saveJobsAreIndependentOfTheRecordingState() {
    var jobs = Model.saves({
      status: "recording",
      saves: [
        { id: "a", file: "/videos/a.capture.mp4", output: "/videos/a.mp4", startedAt: 5 },
        { id: "b-output-only", output: "/videos/b.mp4" },
        { id: "empty" }
      ]
    })
    compare(jobs.length, 2)
    compare(jobs[0].output, "/videos/a.mp4")
    compare(jobs[1].output, "/videos/b.mp4")
    compare(Model.isSaving({ status: "recording", saves: jobs }), true)
    compare(Model.isSaving({ status: "idle", saves: [] }), false)
    compare(Model.isSaving({ status: "finalizing" }), true)
  }

  function test_takeStemDropsOnlyTheExtension() {
    compare(Model.takeStem("/videos/reel-2026-11-06_17-00-00.mp4"),
      "reel-2026-11-06_17-00-00")
    compare(Model.takeStem("/videos/demo.mp4"), "demo")
    compare(Model.takeStem("/videos/no-extension"), "no-extension")
    compare(Model.takeStem(".hidden"), ".hidden")
    compare(Model.takeStem(""), "")
    compare(Model.takeStem(null), "")
  }

  function test_renamedPathKeepsTheExtension() {
    compare(Model.renamedPath("/videos/old.mp4", "demo"), "/videos/demo.mp4")
    compare(Model.renamedPath("/videos/old.mp4", "demo.mp4"), "/videos/demo.mp4")
    compare(Model.renamedPath("/videos/old.mp4", "demo.MP4"), "/videos/demo.mp4")
    compare(Model.renamedPath("/videos/old.mkv", "demo"), "/videos/demo.mkv")
    compare(Model.renamedPath("/videos/old.mp4", "  demo  "), "/videos/demo.mp4")
    compare(Model.renamedPath("/videos/old.mp4", ""), "/videos/old.mp4")
    compare(Model.renamedPath("", "demo"), "")
  }

  function test_withPathOnlyChangesTheDisplayedPath() {
    var row = { path: "/videos/old.mp4", preview: "/previews/old.jpg", duration: 4 }
    var renamed = Model.withPath(row, "/videos/demo.mp4")
    compare(renamed.path, "/videos/demo.mp4")
    compare(renamed.preview, "/previews/old.jpg")
    compare(renamed.duration, 4)
    compare(row.path, "/videos/old.mp4")
  }

  function test_visibleRecentsAppliesRenamesAndHidesPendingTrash() {
    var rows = [
      { path: "/videos/a.mp4", preview: "/previews/a.jpg" },
      { path: "/videos/b.mp4" },
      { path: "/videos/c.mp4" }
    ]
    var out = Model.visibleRecents(rows,
      { "/videos/b.mp4": true },
      { "/videos/a.mp4": "/videos/demo.mp4" })
    compare(out.length, 2)
    compare(out[0].path, "/videos/demo.mp4")
    compare(out[0].preview, "/previews/a.jpg")
    compare(out[1].path, "/videos/c.mp4")
    compare(rows[0].path, "/videos/a.mp4")
  }
}
