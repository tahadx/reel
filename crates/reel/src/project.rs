//! The `project.json` v1 contract.
//!
//! A save writes this file in the hidden `.reel` folder beside the take when
//! the take has telemetry. `reel render` reads it and never re-derives the look
//! from live settings, so a project can be edited by hand and rendered again
//! without opening the panel. Unknown fields are kept when a project is loaded
//! and written back.

use crate::autozoom::{self, CaptureBounds, CaptureMode, Press, ScrollTick};
use anyhow::{bail, Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use std::fs;
use std::path::{Component, Path, PathBuf};

pub const PROJECT_VERSION: u32 = 1;

/// The canvas padding choices a project may carry. A percentage string is also
/// accepted and normalized by `Canvas::normalize`.
pub const CANVAS_PADDINGS: [&str; 4] = ["none", "small", "medium", "large"];
/// The canvas shadow choices a project may carry.
pub const CANVAS_SHADOWS: [&str; 4] = ["none", "small", "medium", "large"];
/// The export presets the engine understands. `custom` is the fallback for an
/// older project that only recorded an aspect and a size.
pub const EXPORT_PRESETS: [&str; 9] = [
    "custom", "vertical", "square", "portrait", "wide", "mp4", "mkv", "web", "gif",
];
/// A canvas radius larger than this is a malformed project, not a design.
pub const MAX_CANVAS_RADIUS: u32 = 96;
/// The largest export edge the engine will accept. A project is still private
/// data, but it should not be able to ask ffmpeg for a 100k frame.
pub const MAX_EXPORT_EDGE: u32 = 16_384;

/// Clicks closer than this in time become one zoom block.
pub const CLUSTER_GAP_SECS: f64 = 2.5;
/// Clicks closer than this to the running centroid become one zoom block.
pub const CLUSTER_RADIUS_PX: f64 = 350.0;
/// The shortest time spent easing into a zoom. Blocks closer than
/// `2 * EASE_MIN_SECS` stay zoomed and pan instead, as they always have.
pub const EASE_MIN_SECS: f64 = 0.5;
/// The manual wheel spring's natural settle time. The save pass gives a move
/// up to this long, so auto zoom glides like the hand-driven camera instead
/// of finishing the last quarter of the move in the final 100 ms.
pub const SPRING_MOVE_SECS: f64 = 1.2;
/// Zoom is held for this long after the last click of a block.
pub const HOLD_AFTER_LAST_SECS: f64 = 0.9;
/// A still moment at 1x between blocks when the gap has room for one.
const REST_BETWEEN_BLOCKS_SECS: f64 = 0.2;
/// Time spent panning between overlapping zoom targets.
pub const PAN_SECS: f64 = 0.45;
/// Ignore pans smaller than this fraction of the visible frame. A click inside
/// the current view does not need its own tiny camera move.
pub const PAN_DEADBAND: f64 = 0.12;
/// Half-life of the save-pass auto zoom spring. This is the manual wheel
/// spring from `zoom.rs`, so auto zoom follows the same curve as a
/// hand-driven zoom.
pub const SPRING_EASE_HALF_LIFE_SECS: f64 = 0.11;
/// A hand-edited long gap would otherwise settle almost immediately. Cap the
/// spring factor so a long segment still has a visible, finite settle.
const SPRING_EASE_MAX_FACTOR: f64 = 12.0;
/// The zoom depths the contract allows.
pub const DEPTHS: [f64; 3] = [1.5, 2.0, 2.5];
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Project {
    pub version: u32,
    /// File name of the saved take, relative to the project unless absolute.
    pub take: String,
    #[serde(rename = "createdAt")]
    pub created_at: String,
    #[serde(rename = "trimStart")]
    pub trim_start: f64,
    pub source: Source,
    pub capture: Capture,
    /// Telemetry file name, relative to the project, or empty.
    pub telemetry: String,
    pub camera: Camera,
    pub cursor: Cursor,
    pub ripples: Ripples,
    pub canvas: Canvas,
    pub webcam: Webcam,
    pub exports: Vec<Export>,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Project {
    fn default() -> Self {
        Project {
            version: PROJECT_VERSION,
            take: String::new(),
            created_at: String::new(),
            trim_start: 0.0,
            source: Source::default(),
            capture: Capture::default(),
            telemetry: String::new(),
            camera: Camera::default(),
            cursor: Cursor::default(),
            ripples: Ripples::default(),
            canvas: Canvas::default(),
            webcam: Webcam::default(),
            exports: Vec::new(),
            extra: Map::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Source {
    pub width: u32,
    pub height: u32,
    pub fps: f64,
    pub duration: f64,
    #[serde(rename = "frameCount")]
    pub frame_count: u64,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Source {
    fn default() -> Self {
        Source {
            width: 0,
            height: 0,
            fps: 60.0,
            duration: 0.0,
            frame_count: 0,
            extra: Map::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Capture {
    pub kind: String,
    pub target: String,
    pub monitor: String,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Capture {
    fn default() -> Self {
        Capture {
            kind: String::new(),
            target: String::new(),
            monitor: String::new(),
            extra: Map::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Camera {
    /// `off` or `auto`; older projects may say `subtle`, `cinematic`, or
    /// `close`, which all read as `auto`.
    pub style: String,
    pub depth: f64,
    /// `spring` for new auto zoom, `smoothstep` for older projects.
    pub easing: String,
    pub keyframes: Vec<Keyframe>,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Camera {
    fn default() -> Self {
        Camera {
            style: "off".into(),
            depth: 2.0,
            easing: "smoothstep".into(),
            keyframes: Vec::new(),
            extra: Map::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Keyframe {
    /// Saved-take time in seconds.
    pub t: f64,
    pub zoom: f64,
    /// Viewport centre in source capture pixels.
    pub x: f64,
    pub y: f64,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Keyframe {
    fn default() -> Self {
        Keyframe {
            t: 0.0,
            zoom: 1.0,
            x: 0.0,
            y: 0.0,
            extra: Map::new(),
        }
    }
}

impl Keyframe {
    pub fn new(t: f64, zoom: f64, x: f64, y: f64) -> Keyframe {
        Keyframe {
            t,
            zoom,
            x,
            y,
            extra: Map::new(),
        }
    }

    /// Keep the viewport inside a `width` by `height` source.
    pub fn clamp_center(&mut self, width: f64, height: f64) {
        if !(width.is_finite() && height.is_finite()) || width <= 0.0 || height <= 0.0 {
            return;
        }
        if !self.zoom.is_finite() || self.zoom < 1.0 {
            self.zoom = 1.0;
        }
        if !self.x.is_finite() {
            self.x = width / 2.0;
        }
        if !self.y.is_finite() {
            self.y = height / 2.0;
        }
        let bounds = CaptureBounds::frame(width, height);
        let (x, y) = bounds.clamp_center(self.x, self.y, self.zoom);
        self.x = x;
        self.y = y;
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Cursor {
    pub enabled: bool,
    pub size: String,
    #[serde(rename = "hideIdle")]
    pub hide_idle: bool,
    pub smooth: bool,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Cursor {
    fn default() -> Self {
        Cursor {
            enabled: false,
            size: "medium".into(),
            hide_idle: true,
            smooth: true,
            extra: Map::new(),
        }
    }
}

/// The click effects burned into the take by the save pass. `enabled` and
/// `style` are the user's choice; `clicks` is the same click set the camera
/// saw, kept here so a re-render never needs the raw telemetry again.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Ripples {
    pub enabled: bool,
    /// `ripple`, `halo`, or `pulse`.
    pub style: String,
    /// Accent color as `#rrggbb`. Empty resolves the active Omarchy theme at
    /// render time; the save pass writes the resolved value into new projects.
    pub color: String,
    pub clicks: Vec<RippleClick>,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Ripples {
    fn default() -> Self {
        Ripples {
            enabled: false,
            style: "ripple".into(),
            color: String::new(),
            clicks: Vec::new(),
            extra: Map::new(),
        }
    }
}

impl Ripples {
    /// True when the render pass has to run for the effects alone.
    pub fn needs_render(&self) -> bool {
        self.enabled && self.style != "off" && !self.clicks.is_empty()
    }

    /// Drop malformed clicks, put them in saved-take order, and keep every
    /// position inside the source frame.
    pub fn normalize(&mut self, width: f64, height: f64) {
        self.style = crate::effects::valid_style(&self.style).to_string();
        self.color = crate::effects::valid_color(&self.color).unwrap_or_default();
        let bounds = CaptureBounds::frame(width, height);
        let mut clicks: Vec<RippleClick> = self
            .clicks
            .drain(..)
            .filter(|click| {
                click.t.is_finite()
                    && click.x.is_finite()
                    && click.y.is_finite()
                    && bounds.contains(click.x, click.y)
            })
            .map(|mut click| {
                click.t = click.t.max(0.0);
                click
            })
            .collect();
        clicks.sort_by(|a, b| a.t.total_cmp(&b.t));
        self.clicks = clicks;
    }
}

/// One click position in saved-take time for the effects pass.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct RippleClick {
    pub t: f64,
    /// Source capture pixels.
    pub x: f64,
    pub y: f64,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for RippleClick {
    fn default() -> Self {
        RippleClick {
            t: 0.0,
            x: 0.0,
            y: 0.0,
            extra: Map::new(),
        }
    }
}

impl RippleClick {
    pub fn new(t: f64, x: f64, y: f64) -> RippleClick {
        RippleClick {
            t,
            x,
            y,
            extra: Map::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Canvas {
    /// Off unless a project was written by the export pass. Every older project
    /// therefore keeps rendering exactly the take it recorded.
    pub enabled: bool,
    pub background: String,
    pub padding: String,
    pub radius: u32,
    pub shadow: String,
    pub image: String,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Canvas {
    fn default() -> Self {
        Canvas {
            enabled: false,
            background: "theme".into(),
            padding: "medium".into(),
            radius: 24,
            shadow: "medium".into(),
            image: String::new(),
            extra: Map::new(),
        }
    }
}

impl Canvas {
    /// Keep the canvas inside the values the renderer understands. A malformed
    /// field falls back to the default rather than failing the project.
    pub fn normalize(&mut self) {
        let background = self.background.trim().to_ascii_lowercase();
        self.background = if background == "theme" {
            "theme".into()
        } else {
            crate::effects::valid_color(&background).unwrap_or_else(|| "theme".into())
        };
        self.padding = normalize_padding(&self.padding);
        self.radius = self.radius.min(MAX_CANVAS_RADIUS);
        let shadow = self.shadow.trim().to_ascii_lowercase();
        self.shadow = if CANVAS_SHADOWS.contains(&shadow.as_str()) {
            shadow
        } else {
            "medium".into()
        };
        self.image = clean_path_text(&self.image);
    }
}

fn normalize_padding(value: &str) -> String {
    let value = value.trim().to_ascii_lowercase();
    if CANVAS_PADDINGS.contains(&value.as_str()) {
        return value;
    }
    let percent = value.strip_suffix('%').unwrap_or(&value);
    match percent.parse::<f64>() {
        Ok(number) if number.is_finite() => {
            format!("{}", number.clamp(0.0, 20.0))
        }
        _ => "medium".into(),
    }
}

fn clean_path_text(value: &str) -> String {
    let value = value.trim();
    if value.contains(['\0', '\n', '\r']) {
        String::new()
    } else {
        value.to_string()
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Webcam {
    pub enabled: bool,
    pub file: String,
    pub size: String,
    pub corner: String,
    pub shape: String,
    pub mirror: bool,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Webcam {
    fn default() -> Self {
        Webcam {
            enabled: false,
            file: String::new(),
            size: "medium".into(),
            corner: "bottom_right".into(),
            shape: "circle".into(),
            mirror: false,
            extra: Map::new(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Export {
    /// The preset that produced this variant. `custom` covers an older project
    /// that only recorded an aspect and a size.
    pub preset: String,
    pub aspect: String,
    pub width: u32,
    pub height: u32,
    /// The published file, relative to the take unless absolute.
    pub path: String,
    #[serde(rename = "createdAt")]
    pub created_at: String,
    #[serde(flatten)]
    pub extra: Map<String, Value>,
}

impl Default for Export {
    fn default() -> Self {
        Export {
            preset: "custom".into(),
            aspect: "16:9".into(),
            width: 1920,
            height: 1080,
            path: String::new(),
            created_at: String::new(),
            extra: Map::new(),
        }
    }
}

impl Export {
    /// A variant is a record of a finished render, so normalization only keeps
    /// the fields usable by the panel and the trash/rename paths.
    pub fn normalize(&mut self) {
        let preset = self.preset.trim().to_ascii_lowercase();
        self.preset = if EXPORT_PRESETS.contains(&preset.as_str()) {
            preset
        } else {
            "custom".into()
        };
        self.aspect = self.aspect.trim().to_string();
        if self.aspect.is_empty() {
            self.aspect = "16:9".into();
        }
        self.width = even_edge(self.width);
        self.height = even_edge(self.height);
        self.path = clean_path_text(&self.path);
        self.created_at = self.created_at.trim().to_string();
    }
}

fn even_edge(value: u32) -> u32 {
    let value = value.clamp(2, MAX_EXPORT_EDGE);
    value + (value % 2)
}

/// One click in telemetry time. The telemetry module owns the wire format;
/// auto zoom only needs the time and the capture-local position.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Click {
    pub t: f64,
    pub x: f64,
    pub y: f64,
    /// The compositor zoom that was live at the press. `1.0` for a take
    /// recorded without manual zoom and for older logs.
    pub zoom: f64,
}

/// The parts of a telemetry file the save pass needs: the clicks that drive the
/// camera and the `start` facts that fill the project's capture block.
#[derive(Debug, Clone, PartialEq)]
pub struct Telemetry {
    /// Every button press in telemetry time, in the order it arrived. Auto
    /// zoom uses these: a press starts a block, so a drag is followed from
    /// where it began instead of waiting for a release.
    pub presses: Vec<Click>,
    /// Short press/release pairs. Click effects use these; a drag is not a tap.
    pub clicks: Vec<Click>,
    /// Every pointer position in telemetry time: `(t, x, y)`. Used to follow a
    /// drag instead of snapping between reported clicks.
    pub samples: Vec<(f64, f64, f64)>,
    /// Compositor zoom samples in telemetry time: `(t, factor)`. Empty for a
    /// take recorded without manual zoom and for older logs.
    pub zooms: Vec<(f64, f64)>,
    /// Seconds between encoder launch and the first captured frame. Telemetry
    /// times are shifted by this when the file is read, so every event is in
    /// video time. Zero for older logs and recorders without frame timestamps.
    pub video_start: f64,
    /// Scroll-wheel and touchpad scroll reports. A scroll inside a zoomed block
    /// keeps the camera in place while the user reads.
    pub scrolls: Vec<ScrollTick>,
    pub capture: Capture,
    /// Encoded video dimensions from the `start` record. `0` when absent.
    pub width: u32,
    pub height: u32,
    pub fps: f64,
    /// End of the recording in telemetry time. `0` when no `stop` record.
    pub stop_t: f64,
}

/// Read a telemetry file into the clicks and capture facts the camera needs.
///
/// Malformed lines are skipped rather than failing the save: a truncated log
/// still has usable clicks, and a take must never be lost to a bad telemetry
/// line. A file with no `start` record still yields its clicks.
pub fn read_telemetry(path: &Path) -> Result<Telemetry> {
    let text = fs::read_to_string(path)
        .with_context(|| format!("cannot read the telemetry at {}", path.display()))?;
    let mut telemetry = Telemetry {
        presses: Vec::new(),
        clicks: Vec::new(),
        samples: Vec::new(),
        zooms: Vec::new(),
        video_start: 0.0,
        scrolls: Vec::new(),
        capture: Capture::default(),
        width: 0,
        height: 0,
        fps: 0.0,
        stop_t: 0.0,
    };
    // Only left and right clicks arm a zoom. Middle-click paste and browser
    // shortcuts are not something the viewer should be pulled toward.
    let mut pending: [Option<Press>; 2] = [None, None];
    // The compositor zoom carried by the press, so the release can hand it to
    // the click even though only the press records it.
    let mut pending_zoom: [f64; 2] = [1.0, 1.0];
    for line in text.lines() {
        let line = line.trim();
        if line.is_empty() {
            continue;
        }
        let Ok(record) = serde_json::from_str::<Value>(line) else {
            continue;
        };
        // New logs carry the live compositor zoom on syncs and presses. It is
        // what lets the save pass place a click in a frame that was already
        // magnified by manual zoom.
        let record_zoom = record
            .get("zoom")
            .and_then(Value::as_f64)
            .filter(|zoom| zoom.is_finite() && *zoom >= 1.0);
        if let (Some(t), Some(zoom)) = (record.get("t").and_then(Value::as_f64), record_zoom) {
            if t.is_finite() {
                telemetry.zooms.push((t, zoom));
            }
        }
        match record.get("type").and_then(Value::as_str) {
            Some("start") => {
                telemetry.width = number(&record, "capture", "width");
                telemetry.height = number(&record, "capture", "height");
                telemetry.fps = record.get("fps").and_then(Value::as_f64).unwrap_or(0.0);
                if let Some(capture) = record.get("capture").and_then(Value::as_object) {
                    telemetry.capture = Capture {
                        kind: string(capture, "kind"),
                        target: string(capture, "target"),
                        monitor: string(capture, "monitor"),
                        extra: Map::new(),
                    };
                }
            }
            Some("button") => {
                let Some(t) = record.get("t").and_then(Value::as_f64) else {
                    continue;
                };
                let Some(x) = record.get("x").and_then(Value::as_f64) else {
                    continue;
                };
                let Some(y) = record.get("y").and_then(Value::as_f64) else {
                    continue;
                };
                let zoom = record_zoom.unwrap_or(1.0);
                let state = record.get("state").and_then(Value::as_str);
                if state == Some("down") && t.is_finite() && x.is_finite() && y.is_finite() {
                    // Auto zoom starts on the press. A drag has no short
                    // release, but its block must exist so the pointer can be
                    // followed from the first frame.
                    telemetry.presses.push(Click { t, x, y, zoom });
                }
                // Older logs wrote a press without a button name; those are
                // left clicks by construction.
                let button = record
                    .get("button")
                    .and_then(Value::as_str)
                    .unwrap_or("left");
                let Some(index) = click_button_index(button) else {
                    continue;
                };
                let point = Press::new(t, x, y);
                match state {
                    Some("down") => {
                        pending[index] = Some(point);
                        pending_zoom[index] = zoom;
                    }
                    Some("up") => {
                        let Some(press) = pending[index].take() else {
                            continue;
                        };
                        if autozoom::qualifies_as_click(press, point) {
                            telemetry.clicks.push(Click {
                                t: press.t,
                                x: press.x,
                                y: press.y,
                                zoom: pending_zoom[index],
                            });
                        }
                    }
                    _ => {}
                }
            }
            Some("move") | Some("sync") => {
                let Some(t) = record.get("t").and_then(Value::as_f64) else {
                    continue;
                };
                let Some(x) = record.get("x").and_then(Value::as_f64) else {
                    continue;
                };
                let Some(y) = record.get("y").and_then(Value::as_f64) else {
                    continue;
                };
                if t.is_finite() && x.is_finite() && y.is_finite() {
                    telemetry.samples.push((t, x, y));
                }
            }
            Some("scroll") => {
                let Some(t) = record.get("t").and_then(Value::as_f64) else {
                    continue;
                };
                let Some(x) = record.get("x").and_then(Value::as_f64) else {
                    continue;
                };
                let Some(y) = record.get("y").and_then(Value::as_f64) else {
                    continue;
                };
                let delta = record.get("delta").and_then(Value::as_f64).unwrap_or(0.0);
                if t.is_finite() && x.is_finite() && y.is_finite() && delta.is_finite() {
                    telemetry.scrolls.push(ScrollTick { t, x, y, delta });
                }
            }
            Some("stop") => {
                telemetry.stop_t = record.get("t").and_then(Value::as_f64).unwrap_or(0.0);
            }
            Some("video") => {
                if let Some(offset) = record.get("offset").and_then(Value::as_f64) {
                    if offset.is_finite() && offset >= 0.0 {
                        telemetry.video_start = offset;
                    }
                }
            }
            _ => {}
        }
    }
    // The encoder starts before its first frame. Telemetry starts at launch,
    // so every event is ahead of the video by that gap. Shift the whole
    // timeline once, here, and the rest of the save pass can treat telemetry
    // times as video times.
    if telemetry.video_start > 0.0 {
        let offset = telemetry.video_start;
        for click in &mut telemetry.presses {
            click.t -= offset;
        }
        for click in &mut telemetry.clicks {
            click.t -= offset;
        }
        for sample in &mut telemetry.samples {
            sample.0 -= offset;
        }
        for zoom in &mut telemetry.zooms {
            zoom.0 -= offset;
        }
        for scroll in &mut telemetry.scrolls {
            scroll.t -= offset;
        }
        for press in pending.iter_mut().flatten() {
            press.t -= offset;
        }
        telemetry.stop_t -= offset;
    }
    // Events during encoder startup have no video frame. Clicks and scrolls
    // there must not be replayed onto frame zero; samples stay, because the
    // pointer can already be moving and the first frame inherits that path.
    telemetry.presses.retain(|click| click.t >= 0.0);
    telemetry.clicks.retain(|click| click.t >= 0.0);
    telemetry.scrolls.retain(|scroll| scroll.t >= 0.0);
    telemetry.samples.sort_by(|a, b| a.0.total_cmp(&b.0));
    telemetry.zooms.sort_by(|a, b| a.0.total_cmp(&b.0));
    telemetry.scrolls.sort_by(|a, b| a.t.total_cmp(&b.t));
    // A log cut in the middle of a click has no release line. Keep the press
    // only when the recorded pointer never left the click slop, so a truncated
    // drag is still a drag.
    for (index, press) in pending.into_iter().enumerate() {
        let Some(press) = press else {
            continue;
        };
        if autozoom::unpaired_press_is_click(press, &telemetry.samples) {
            if press.t < 0.0 {
                continue;
            }
            telemetry.clicks.push(Click {
                t: press.t,
                x: press.x,
                y: press.y,
                zoom: pending_zoom[index],
            });
        }
    }
    telemetry.clicks.sort_by(|a, b| a.t.total_cmp(&b.t));
    telemetry.presses.sort_by(|a, b| a.t.total_cmp(&b.t));
    Ok(telemetry)
}

impl Telemetry {
    /// The compositor zoom that was live at telemetry time `t`. The timeline is
    /// sparse (syncs and presses), so the last sample at or before `t` wins.
    /// Older logs and takes without manual zoom have no timeline and read 1x.
    ///
    /// The rigid camera remaps each click through the zoom live at its press,
    /// and pointer samples use this timeline to land in the same frame space.
    pub fn zoom_at(&self, t: f64) -> f64 {
        if !t.is_finite() {
            return 1.0;
        }
        self.zooms
            .iter()
            .rev()
            .find(|(stamp, _)| *stamp <= t + 1e-9)
            .map(|(_, zoom)| *zoom)
            .unwrap_or(1.0)
    }
}

fn click_button_index(button: &str) -> Option<usize> {
    match button {
        "left" => Some(0),
        "right" => Some(1),
        _ => None,
    }
}

fn number(record: &Value, object: &str, key: &str) -> u32 {
    record
        .get(object)
        .and_then(|value| value.get(key))
        .and_then(Value::as_f64)
        .filter(|value| value.is_finite() && *value > 0.0)
        .map(|value| value.round() as u32)
        .unwrap_or(0)
}

fn string(record: &Map<String, Value>, key: &str) -> String {
    record
        .get(key)
        .and_then(Value::as_str)
        .unwrap_or_default()
        .to_string()
}

/// Optional hook that may move a block's centre over time. It receives the
/// block's saved-take window (`enter`, `hold`) and the click centroid, and
/// returns a camera track of `(saved-take time, x, y)` points starting at
/// `enter`, or `None` to keep the click.
pub type TargetRefiner<'a> = &'a dyn Fn(f64, f64, f64, f64) -> Option<Vec<(f64, f64, f64)>>;

/// Clamp a camera centre to a capture rectangle at a depth.
fn clamp_center_in(bounds: CaptureBounds, x: f64, y: f64, depth: f64) -> (f64, f64) {
    bounds.clamp_center(x, y, depth)
}

/// The click set the save pass works from: only clicks inside the capture, in
/// saved-take time, in order. The camera and the click effects share it so a
/// click can never zoom the take but be invisible, or the other way round.
pub fn clicks_in_capture(clicks: &[Click], bounds: CaptureBounds, trim_start: f64) -> Vec<Click> {
    let trim = trim_start.max(0.0);
    let mut clicks: Vec<Click> = clicks
        .iter()
        .filter(|click| click.t.is_finite() && bounds.contains(click.x, click.y))
        .map(|click| Click {
            t: (click.t - trim).max(0.0),
            x: click.x,
            y: click.y,
            zoom: click.zoom,
        })
        .collect();
    clicks.sort_by(|a, b| a.t.total_cmp(&b.t));
    clicks
}

/// The camera for a project, built from clicks.
///
/// This is the monitor-only entry point used by the camera tests. The save pass
/// uses [`build_camera_for_capture`] so window and area bounds are explicit.
///
/// `refine` can re-aim a block at the part of the picture that actually
/// changed. The save pass uses it to follow the caret when a click lands on an
/// empty area; callers that only have clicks pass `None`.
#[cfg(test)]
pub fn build_camera(
    clicks: &[Click],
    enabled: bool,
    depth: f64,
    width: f64,
    height: f64,
    trim_start: f64,
    refine: Option<TargetRefiner>,
) -> Camera {
    build_camera_for_capture(
        clicks,
        enabled,
        depth,
        CaptureBounds::frame(width, height),
        CaptureMode::Monitor,
        trim_start,
        &[],
        refine,
    )
}

/// The save pass entry point. `bounds` is the encoded frame in capture-local
/// pixels; `mode` names the monitor, window, or area take so a window/area click
/// outside its rectangle is rejected instead of pulling the camera off-frame.
#[allow(clippy::too_many_arguments)]
pub fn build_camera_for_capture(
    clicks: &[Click],
    enabled: bool,
    depth: f64,
    bounds: CaptureBounds,
    mode: CaptureMode,
    trim_start: f64,
    _scrolls: &[ScrollTick],
    refine: Option<TargetRefiner>,
) -> Camera {
    let style = if enabled { "auto" } else { "off" };
    let mut camera = Camera {
        style: style.into(),
        depth: valid_depth(depth),
        easing: "spring".into(),
        keyframes: Vec::new(),
        extra: Map::new(),
    };

    if !enabled {
        return camera;
    }

    // The monitor frame is the encoded video. Window and area takes carry their
    // own rectangle; a caller that cannot resolve it falls back to the frame.
    let bounds = match mode {
        CaptureMode::Monitor => CaptureBounds::frame(bounds.width, bounds.height),
        CaptureMode::Window | CaptureMode::Area if bounds.is_valid() => bounds,
        CaptureMode::Window | CaptureMode::Area => {
            CaptureBounds::frame(bounds.width, bounds.height)
        }
    };
    let width = bounds.width;
    let height = bounds.height;
    if width <= 0.0 || height <= 0.0 {
        return camera;
    }

    // Telemetry time is raw take time; keyframes use saved-take time.
    let clicks = clicks_in_capture(clicks, bounds, trim_start);

    if clicks.is_empty() {
        return camera;
    }

    // One block per click cluster. A block is active from its first click
    // until its hold ends; the movement around it is fitted later.
    struct Block {
        enter: f64,
        hold: f64,
        /// `(saved-take time, x, y)` points; the first is at `enter`.
        targets: Vec<(f64, f64, f64)>,
    }

    let blocks: Vec<Block> = cluster_clicks(&clicks)
        .iter()
        .map(|cluster| {
            let first = cluster[0];
            let last = *cluster.last().unwrap();
            let count = cluster.len() as f64;
            let enter = first.t.max(0.0);
            let hold = (last.t + HOLD_AFTER_LAST_SECS).max(enter);
            let click_x = cluster.iter().map(|click| click.x).sum::<f64>() / count;
            let click_y = cluster.iter().map(|click| click.y).sum::<f64>() / count;
            // The pointer is not always where the work is: a tap that only
            // focuses a window lands wherever the pointer was parked. If the
            // block's own window shows more change somewhere else, follow it.
            // A long block can move more than once, so the hook returns a
            // track rather than a single centre.
            let mut targets = refine
                .and_then(|refine| refine(enter, hold, click_x, click_y))
                .unwrap_or_default();
            targets.retain(|(t, x, y)| t.is_finite() && x.is_finite() && y.is_finite());
            targets.sort_by(|a, b| a.0.total_cmp(&b.0));
            for target in &mut targets {
                target.0 = target.0.max(enter);
            }
            if targets.is_empty() {
                targets.push((enter, click_x, click_y));
            } else {
                // The block must be aimed when it eases in, not part-way.
                targets[0].0 = enter;
            }
            // A continuing change (a selection being dragged, a typing burst)
            // can outlast the usual hold; keep the block alive for it.
            let last = targets.last().map(|target| target.0).unwrap_or(enter);
            let hold = if last > hold + 0.01 {
                last + HOLD_AFTER_LAST_SECS / 2.0
            } else {
                hold
            };
            Block {
                enter,
                hold,
                targets,
            }
        })
        .collect();

    // Keep the historical grouping rule: blocks whose old half-second windows
    // would overlap stay zoomed and pan. The motion inside a group is longer
    // now, but which clicks share one zoom block does not change.
    let mut groups: Vec<(usize, usize)> = Vec::new();
    let mut index = 0;
    while index < blocks.len() {
        let first = index;
        let mut last = index;
        while last + 1 < blocks.len()
            && blocks[last + 1].enter - blocks[last].hold <= 2.0 * EASE_MIN_SECS
        {
            last += 1;
        }
        groups.push((first, last));
        index = last + 1;
    }

    // A group eases in over the gap from the previous group and eases out into
    // the gap before the next one. Give each side the manual spring's full
    // settle time when the take has room, and split shorter gaps in half.
    let mut eases: Vec<(f64, f64)> = Vec::with_capacity(groups.len());
    for (group, &(first, last)) in groups.iter().enumerate() {
        let entry = if group == 0 {
            blocks[first].enter.min(SPRING_MOVE_SECS)
        } else {
            let gap = blocks[first].enter - blocks[groups[group - 1].1].hold;
            transition_secs(gap)
        };
        let exit = if group + 1 == groups.len() {
            SPRING_MOVE_SECS
        } else {
            let gap = blocks[groups[group + 1].0].enter - blocks[last].hold;
            transition_secs(gap)
        };
        eases.push((entry, exit));
    }

    let (centre_x, centre_y) = (bounds.x + width / 2.0, bounds.y + height / 2.0);
    let deadband = width.min(height) / camera.depth * PAN_DEADBAND;
    let mut frames: Vec<Keyframe> = Vec::new();
    for (group, &(first, last)) in groups.iter().enumerate() {
        let (entry, exit) = eases[group];
        let first_block = &blocks[first];
        let start = (first_block.enter - entry).max(0.0);
        push_frame(&mut frames, Keyframe::new(start, 1.0, centre_x, centre_y));
        let at = first_block.enter.max(start + 0.001);
        let (_, first_x, first_y) = *first_block.targets.first().expect("targets is never empty");
        let mut current = clamp_center_in(bounds, first_x, first_y, camera.depth);
        push_frame(
            &mut frames,
            Keyframe::new(at, camera.depth, current.0, current.1),
        );
        let mut last_t = at;
        push_targets(
            &mut frames,
            &first_block.targets,
            &mut current,
            &mut last_t,
            bounds,
            camera.depth,
            deadband,
        );

        for next in &blocks[first + 1..=last] {
            let next_enter = next.enter.max(last_t + 0.001);
            let (_, next_x, next_y) = *next.targets.first().expect("targets is never empty");
            let next_centre = clamp_center_in(bounds, next_x, next_y, camera.depth);
            let dx = next_centre.0 - current.0;
            let dy = next_centre.1 - current.1;
            if (dx * dx + dy * dy).sqrt() > deadband {
                let pan_start = next_enter - PAN_SECS;
                if pan_start > last_t + 0.001 {
                    // Hold the old view until the pan begins, so the camera
                    // does not drift across the whole block.
                    push_frame(
                        &mut frames,
                        Keyframe::new(pan_start, camera.depth, current.0, current.1),
                    );
                }
                push_frame(
                    &mut frames,
                    Keyframe::new(next_enter, camera.depth, next_centre.0, next_centre.1),
                );
                current = next_centre;
                last_t = next_enter;
            }
            push_targets(
                &mut frames,
                &next.targets,
                &mut current,
                &mut last_t,
                bounds,
                camera.depth,
                deadband,
            );
        }

        let final_block = &blocks[last];
        let hold = final_block.hold.max(last_t + 0.001);
        push_frame(
            &mut frames,
            Keyframe::new(hold, camera.depth, current.0, current.1),
        );
        push_frame(
            &mut frames,
            Keyframe::new(hold + exit, 1.0, centre_x, centre_y),
        );
    }

    camera.keyframes = frames;
    camera.normalize_in(bounds);
    camera
}

/// Time for one side of the move between two separate blocks. The gap runs
/// from the first block's hold to the next block's first click; half of it,
/// minus a short rest at 1x, belongs to the ease-out and half to the ease-in.
/// A gap too short for the full manual spring keeps the old 500 ms minimum.
fn transition_secs(gap: f64) -> f64 {
    ((gap - REST_BETWEEN_BLOCKS_SECS) / 2.0).clamp(EASE_MIN_SECS, SPRING_MOVE_SECS)
}

/// Append the later points of one block, panning between them.
///
/// `targets[0]` is the block's entry point and is handled by the caller.
/// Times are clamped forward so a keyframe can never run backwards.
#[allow(clippy::too_many_arguments)]
fn push_targets(
    frames: &mut Vec<Keyframe>,
    targets: &[(f64, f64, f64)],
    current: &mut (f64, f64),
    last_t: &mut f64,
    bounds: CaptureBounds,
    depth: f64,
    deadband: f64,
) {
    for &(t, x, y) in targets.iter().skip(1) {
        let at = t.max(*last_t + 0.001);
        let next = clamp_center_in(bounds, x, y, depth);
        let dx = next.0 - current.0;
        let dy = next.1 - current.1;
        let moved = (dx * dx + dy * dy).sqrt();
        // Dense points come from a drag and must move continuously. A sparse
        // point is a click/jump: hold the old view, then pan over PAN_SECS.
        if at - *last_t > PAN_SECS + 0.02 {
            if moved <= deadband {
                continue;
            }
            let pan_start = at - PAN_SECS;
            if pan_start > *last_t + 0.001 {
                push_frame(
                    frames,
                    Keyframe::new(pan_start, depth, current.0, current.1),
                );
            }
            push_frame(frames, Keyframe::new(at, depth, next.0, next.1));
        } else {
            if moved <= 1.0 {
                continue;
            }
            push_frame(frames, Keyframe::new(at, depth, next.0, next.1));
        }
        *current = next;
        *last_t = at;
    }
}

fn push_frame(frames: &mut Vec<Keyframe>, frame: Keyframe) {
    if let Some(last) = frames.last() {
        if (last.t - frame.t).abs() < 1e-9 {
            return;
        }
    }
    frames.push(frame);
}

/// Greedy time-ordered clustering: a click joins the open cluster when it is
/// within `CLUSTER_GAP_SECS` of the previous click and within
/// `CLUSTER_RADIUS_PX` of the running centroid.
pub fn cluster_clicks(clicks: &[Click]) -> Vec<Vec<Click>> {
    let mut sorted: Vec<Click> = clicks
        .iter()
        .copied()
        .filter(|click| click.t.is_finite() && click.x.is_finite() && click.y.is_finite())
        .collect();
    sorted.sort_by(|a, b| a.t.total_cmp(&b.t));

    let mut clusters: Vec<Vec<Click>> = Vec::new();
    let mut centroid = (0.0, 0.0);
    for click in sorted {
        let joins = clusters.last().and_then(|cluster| {
            let last = cluster.last()?;
            let close_in_time = click.t - last.t <= CLUSTER_GAP_SECS + 1e-9;
            let dx = click.x - centroid.0;
            let dy = click.y - centroid.1;
            let close_in_space = (dx * dx + dy * dy).sqrt() <= CLUSTER_RADIUS_PX + 1e-9;
            Some(close_in_time && close_in_space)
        });
        if joins == Some(true) {
            let cluster = clusters.last_mut().expect("checked above");
            cluster.push(click);
            let count = cluster.len() as f64;
            centroid.0 += (click.x - centroid.0) / count;
            centroid.1 += (click.y - centroid.1) / count;
        } else {
            clusters.push(vec![click]);
            centroid = (click.x, click.y);
        }
    }
    clusters
}

impl Camera {
    /// True when at least one keyframe actually magnifies the frame.
    pub fn needs_zoom(&self) -> bool {
        self.style != "off" && self.keyframes.iter().any(|frame| frame.zoom > 1.0 + 1e-9)
    }

    /// Sort keyframes, enforce zoom >= 1, and clamp every centre to the source.
    pub fn normalize(&mut self, width: f64, height: f64) {
        self.normalize_in(CaptureBounds::frame(width, height));
    }

    /// The same normalization inside a capture rectangle. A window or area
    /// take can carry a non-zero origin, and the camera must clamp to that
    /// rectangle rather than to a zero-based frame.
    fn normalize_in(&mut self, bounds: CaptureBounds) {
        self.style = valid_style(&self.style).to_string();
        self.depth = valid_depth(self.depth);
        self.easing = valid_easing(&self.easing).to_string();
        let mut frames: Vec<Keyframe> = self
            .keyframes
            .drain(..)
            .filter(|frame| frame.t.is_finite() && frame.zoom.is_finite())
            .collect();
        frames.sort_by(|a, b| a.t.total_cmp(&b.t));
        let mut folded: Vec<Keyframe> = Vec::with_capacity(frames.len());
        for mut frame in frames {
            frame.t = frame.t.max(0.0);
            frame.zoom = frame.zoom.max(1.0);
            if bounds.is_valid() {
                let (x, y) = bounds.clamp_center(frame.x, frame.y, frame.zoom);
                frame.x = x;
                frame.y = y;
            }
            if let Some(last) = folded.last_mut() {
                if (last.t - frame.t).abs() < 1e-9 {
                    // The last keyframe at a timestamp wins; hand edits often
                    // append a correction at the same time.
                    *last = frame;
                    continue;
                }
            }
            folded.push(frame);
        }
        self.keyframes = folded;
    }

    /// The eased viewport at saved-take time `t`. A spring-project camera uses
    /// the critically damped spring curve; older projects keep smoothstep.
    /// Either curve is still at every keyframe. The centre is clamped again
    /// after interpolation because a lower zoom between keyframes widens the
    /// viewport.
    pub fn viewport_at(&self, t: f64, width: f64, height: f64) -> (f64, f64, f64) {
        if self.keyframes.is_empty() {
            return (1.0, width / 2.0, height / 2.0);
        }
        if t <= self.keyframes[0].t {
            let frame = &self.keyframes[0];
            let mut copy = frame.clone();
            copy.clamp_center(width, height);
            return (copy.zoom, copy.x, copy.y);
        }
        for pair in self.keyframes.windows(2) {
            let (a, b) = (&pair[0], &pair[1]);
            if t <= b.t {
                let span = b.t - a.t;
                let raw = if span > 0.0 { (t - a.t) / span } else { 1.0 };
                let u = if self.easing == "spring" {
                    spring_ease(raw, span)
                } else {
                    smoothstep(raw)
                };
                let zoom = a.zoom + (b.zoom - a.zoom) * u;
                let x = a.x + (b.x - a.x) * u;
                let y = a.y + (b.y - a.y) * u;
                let mut frame = Keyframe::new(t, zoom, x, y);
                frame.clamp_center(width, height);
                return (frame.zoom, frame.x, frame.y);
            }
        }
        let frame = self.keyframes.last().expect("not empty");
        let mut copy = frame.clone();
        copy.clamp_center(width, height);
        (copy.zoom, copy.x, copy.y)
    }
}

pub fn smoothstep(u: f64) -> f64 {
    let u = u.clamp(0.0, 1.0);
    u * u * (3.0 - 2.0 * u)
}

/// The shape of one spring-eased segment: `(factor, norm, correction)`.
///
/// The underlying curve is the exact critically damped step response
/// `1 - (1 + x) * e^-x` with `x = factor * u`, normalized so it reaches 1 at
/// the end of the segment. A small `u^2 * (1 - u)` term removes the terminal
/// velocity, so the camera lands on the keyframe instead of stopping dead.
pub fn spring_shape(span: f64) -> Option<(f64, f64, f64)> {
    if !span.is_finite() || span <= 0.0 {
        return None;
    }
    let factor =
        (span * std::f64::consts::LN_2 / SPRING_EASE_HALF_LIFE_SECS).min(SPRING_EASE_MAX_FACTOR);
    if factor < 0.05 {
        return None;
    }
    let tail = (-factor).exp();
    let norm = 1.0 - (1.0 + factor) * tail;
    if !norm.is_finite() || norm < 1e-9 {
        return None;
    }
    let correction = factor * factor * tail / norm;
    Some((factor, norm, correction))
}

/// Progress through a spring-eased segment. `span` is the segment duration in
/// seconds; a non-spring caller uses [`smoothstep`] directly.
pub fn spring_ease(u: f64, span: f64) -> f64 {
    let u = u.clamp(0.0, 1.0);
    if u <= 0.0 {
        return 0.0;
    }
    if u >= 1.0 {
        return 1.0;
    }
    let Some((factor, norm, correction)) = spring_shape(span) else {
        return smoothstep(u);
    };
    let x = factor * u;
    let base = (1.0 - (1.0 + x) * (-x).exp()) / norm;
    (base + correction * u * u * (1.0 - u)).clamp(0.0, 1.0)
}

/// The camera easing a project actually supports. Unknown or missing values
/// keep the historical smoothstep path.
pub fn valid_easing(easing: &str) -> &'static str {
    if easing == "spring" {
        "spring"
    } else {
        "smoothstep"
    }
}

/// A camera style from the contract, or `off` for anything else. Projects
/// written before the modes were folded away carry `subtle`, `cinematic`, or
/// `close`; all of them mean the single automatic camera that is on.
pub fn valid_style(style: &str) -> &'static str {
    match style {
        "auto" | "subtle" | "cinematic" | "close" => "auto",
        _ => "off",
    }
}

pub fn valid_depth(depth: f64) -> f64 {
    DEPTHS
        .iter()
        .copied()
        .find(|allowed| (allowed - depth).abs() < 1e-9)
        .unwrap_or(2.0)
}

/// `<take-stem>.project.json` in the hidden sidecar folder.
pub fn project_path(take: &Path) -> PathBuf {
    let stem = take
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    crate::paths::sidecar_dir(take).join(format!("{stem}.project.json"))
}

/// Old visible project path, beside the take. Only used for cleanup.
pub fn legacy_project_path(take: &Path) -> PathBuf {
    let parent = take.parent().unwrap_or_else(|| Path::new(""));
    let stem = take
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    parent.join(format!("{stem}.project.json"))
}

/// The take name as stored in a project that lives one level below it.
pub(crate) fn relative_take(take: &Path) -> String {
    take.file_name()
        .map(|name| format!("../{}", name.to_string_lossy()))
        .unwrap_or_default()
}

/// Resolve `.` and `..` without touching the filesystem.
fn lexical_normalize(path: &Path) -> PathBuf {
    let mut out = PathBuf::new();
    for component in path.components() {
        match component {
            Component::CurDir => {}
            Component::ParentDir => {
                if out.file_name().is_some() {
                    out.pop();
                } else if !out.has_root() {
                    out.push("..");
                }
            }
            other => out.push(other.as_os_str()),
        }
    }
    out
}

/// `<take-stem>.rendered.<ext>`, next to the take.
pub fn rendered_path(take: &Path) -> PathBuf {
    let parent = take.parent().unwrap_or_else(|| Path::new(""));
    let stem = take
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    let ext = take
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    if ext.is_empty() {
        parent.join(format!("{stem}.rendered"))
    } else {
        parent.join(format!("{stem}.rendered.{ext}"))
    }
}

impl Project {
    pub fn load(path: &Path) -> Result<Project> {
        let text = fs::read_to_string(path)
            .with_context(|| format!("cannot read the project at {}", path.display()))?;
        let mut project: Project = serde_json::from_str(&text)
            .with_context(|| format!("cannot parse the project at {}", path.display()))?;
        if project.version != PROJECT_VERSION {
            bail!(
                "unsupported project version {} at {} (expected {})",
                project.version,
                path.display(),
                PROJECT_VERSION
            );
        }
        project.normalize();
        Ok(project)
    }

    pub fn save(path: &Path, project: &Project) -> Result<()> {
        let body = serde_json::to_string_pretty(project)?;
        crate::paths::write_atomic(path, &body)
    }

    pub fn normalize(&mut self) {
        if !self.trim_start.is_finite() || self.trim_start < 0.0 {
            self.trim_start = 0.0;
        }
        self.camera
            .normalize(self.source.width as f64, self.source.height as f64);
        self.ripples
            .normalize(self.source.width as f64, self.source.height as f64);
        self.canvas.normalize();
        for export in &mut self.exports {
            export.normalize();
        }
    }

    /// The saved take this project points at.
    pub fn take_path(&self, project_path: &Path) -> PathBuf {
        let take = Path::new(&self.take);
        if take.is_absolute() {
            take.to_path_buf()
        } else {
            lexical_normalize(
                &project_path
                    .parent()
                    .unwrap_or_else(|| Path::new(""))
                    .join(take),
            )
        }
    }

    /// A project with the v1 defaults filled in. The save pass adds the capture
    /// block, the telemetry name, and the camera.
    pub fn for_take(take: &Path, width: u32, height: u32, fps: f64, duration: f64) -> Project {
        Project {
            take: relative_take(take),
            created_at: iso8601_now(),
            source: Source {
                width,
                height,
                fps,
                duration,
                frame_count: (duration * fps).round().max(0.0) as u64,
                extra: Map::new(),
            },
            ..Project::default()
        }
    }
}

pub(crate) fn iso8601_now() -> String {
    // SAFETY: gmtime_r writes into a tm owned by this call and both pointers
    // are valid for its whole duration.
    unsafe {
        let now = libc::time(std::ptr::null_mut());
        let mut tm: libc::tm = std::mem::zeroed();
        libc::gmtime_r(&now, &mut tm);
        format!(
            "{:04}-{:02}-{:02}T{:02}:{:02}:{:02}Z",
            tm.tm_year + 1900,
            tm.tm_mon + 1,
            tm.tm_mday,
            tm.tm_hour,
            tm.tm_min,
            tm.tm_sec
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn click(t: f64, x: f64, y: f64) -> Click {
        Click { t, x, y, zoom: 1.0 }
    }

    fn telemetry_fixture() -> PathBuf {
        Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/telemetry-basic.jsonl")
    }

    #[test]
    fn a_video_offset_moves_telemetry_into_video_time() {
        let root = std::env::temp_dir().join(format!(
            "reel-telemetry-video-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ));
        std::fs::create_dir_all(&root).unwrap();
        let path = root.join("take.telemetry.jsonl");
        std::fs::write(
            &path,
            concat!(
                "{\"v\":1,\"type\":\"start\",\"t\":0.0,\"capture\":{\"kind\":\"monitor\",\"target\":\"monitor:DP-1\",\"monitor\":\"DP-1\",\"width\":1000,\"height\":800},\"fps\":60}\n",
                // The encoder took two seconds to produce its first frame.
                "{\"v\":1,\"type\":\"video\",\"offset\":2.0}\n",
                "{\"v\":1,\"type\":\"sync\",\"t\":2.5,\"x\":100.0,\"y\":100.0,\"source\":\"hyprctl\",\"zoom\":2.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":3.0,\"button\":\"left\",\"state\":\"down\",\"x\":100.0,\"y\":100.0,\"zoom\":2.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":3.05,\"button\":\"left\",\"state\":\"up\",\"x\":100.0,\"y\":100.0}\n",
                // A press during encoder startup has no frame; it must not become
                // a click on frame zero.
                "{\"v\":1,\"type\":\"button\",\"t\":0.5,\"button\":\"right\",\"state\":\"down\",\"x\":50.0,\"y\":50.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":0.55,\"button\":\"right\",\"state\":\"up\",\"x\":50.0,\"y\":50.0}\n",
                "{\"v\":1,\"type\":\"stop\",\"t\":4.0,\"reason\":\"stopped\",\"error\":null}\n"
            ),
        )
        .unwrap();

        let telemetry = read_telemetry(&path).unwrap();
        assert_eq!(telemetry.video_start, 2.0);
        assert_eq!(telemetry.clicks.len(), 1);
        assert!((telemetry.clicks[0].t - 1.0).abs() < 1e-9);
        assert_eq!(telemetry.samples[0].0, 0.5);
        assert_eq!(telemetry.zoom_at(0.0), 1.0);
        assert_eq!(telemetry.zoom_at(0.5), 2.0);
        assert_eq!(telemetry.zoom_at(0.6), 2.0);
        assert!((telemetry.stop_t - 2.0).abs() < 1e-9);
        std::fs::remove_dir_all(root).ok();
    }

    #[test]
    fn a_press_carries_its_compositor_zoom_and_the_timeline_fills_the_rest() {
        let root = std::env::temp_dir().join(format!(
            "reel-telemetry-zoom-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ));
        std::fs::create_dir_all(&root).unwrap();
        let path = root.join("take.telemetry.jsonl");
        std::fs::write(
            &path,
            concat!(
                "{\"v\":1,\"type\":\"start\",\"t\":0.0,\"capture\":{\"kind\":\"monitor\",\"target\":\"monitor:DP-1\",\"monitor\":\"DP-1\",\"width\":1000,\"height\":800},\"fps\":60}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":1.0,\"button\":\"right\",\"state\":\"down\",\"x\":100.0,\"y\":100.0,\"zoom\":2.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":1.01,\"button\":\"right\",\"state\":\"up\",\"x\":100.0,\"y\":100.0}\n",
                "{\"v\":1,\"type\":\"sync\",\"t\":1.2,\"x\":200.0,\"y\":200.0,\"source\":\"hyprctl\",\"zoom\":1.5}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":2.0,\"button\":\"left\",\"state\":\"down\",\"x\":200.0,\"y\":200.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":2.01,\"button\":\"left\",\"state\":\"up\",\"x\":200.0,\"y\":200.0}\n"
            ),
        )
        .unwrap();

        let telemetry = read_telemetry(&path).unwrap();
        assert_eq!(telemetry.clicks.len(), 2);
        assert_eq!(telemetry.clicks[0].zoom, 2.0);
        assert_eq!(telemetry.clicks[1].zoom, 1.0, "old logs read as 1x");
        assert_eq!(telemetry.zoom_at(0.5), 1.0);
        assert_eq!(telemetry.zoom_at(1.05), 2.0);
        assert_eq!(telemetry.zoom_at(1.5), 1.5);
        assert_eq!(telemetry.zoom_at(2.5), 1.5);

        std::fs::remove_dir_all(root).ok();
    }

    #[test]
    fn telemetry_reader_keeps_downs_and_the_capture_block() {
        let telemetry = read_telemetry(&telemetry_fixture()).unwrap();
        assert_eq!(telemetry.width, 2560);
        assert_eq!(telemetry.height, 1440);
        assert_eq!(telemetry.fps, 60.0);
        assert_eq!(telemetry.capture.kind, "monitor");
        assert_eq!(telemetry.capture.target, "monitor:DP-1");
        assert_eq!(telemetry.capture.monitor, "DP-1");
        assert_eq!(telemetry.stop_t, 10.0);
        // One short press/release in the fixture: the release confirms it is a
        // click, and the `move` and `sync` records are kept as pointer samples.
        assert_eq!(telemetry.clicks.len(), 1);
        assert_eq!(telemetry.clicks[0].t, 1.5);
        assert_eq!(telemetry.clicks[0].x, 100.5);
        assert_eq!(telemetry.clicks[0].y, 200.25);
        assert_eq!(
            telemetry.samples,
            vec![(1.234, 100.5, 200.25), (2.0, 100.0, 200.0)]
        );
        assert_eq!(
            telemetry.scrolls,
            vec![autozoom::ScrollTick {
                t: 2.5,
                x: 100.0,
                y: 200.0,
                delta: 1.0,
            }]
        );
    }

    #[test]
    fn telemetry_reader_keeps_short_clicks_and_drops_drags_and_holds() {
        let dir = std::env::temp_dir().join(format!("reel-clicks-{}", std::process::id()));
        let path = dir.join("take.telemetry.jsonl");
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(
            &path,
            concat!(
                "{\"v\":1,\"type\":\"start\",\"t\":0.0,\"capture\":{\"kind\":\"monitor\",\"width\":1000,\"height\":800},\"fps\":60}\n",
                // A normal click.
                "{\"v\":1,\"type\":\"button\",\"t\":1.0,\"button\":\"left\",\"state\":\"down\",\"x\":100.0,\"y\":100.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":1.1,\"button\":\"left\",\"state\":\"up\",\"x\":103.0,\"y\":102.0}\n",
                // A long hold.
                "{\"v\":1,\"type\":\"button\",\"t\":2.0,\"button\":\"left\",\"state\":\"down\",\"x\":200.0,\"y\":200.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":2.4,\"button\":\"left\",\"state\":\"up\",\"x\":200.0,\"y\":200.0}\n",
                // A drag across a pane or a slider.
                "{\"v\":1,\"type\":\"button\",\"t\":3.0,\"button\":\"left\",\"state\":\"down\",\"x\":300.0,\"y\":300.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":3.1,\"button\":\"left\",\"state\":\"up\",\"x\":360.0,\"y\":300.0}\n",
                // A short right click is still a click.
                "{\"v\":1,\"type\":\"button\",\"t\":4.0,\"button\":\"right\",\"state\":\"down\",\"x\":400.0,\"y\":400.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":4.05,\"button\":\"right\",\"state\":\"up\",\"x\":401.0,\"y\":401.0}\n"
            ),
        )
        .unwrap();

        let telemetry = read_telemetry(&path).unwrap();
        assert_eq!(
            telemetry.clicks,
            vec![click(1.0, 100.0, 100.0), click(4.0, 400.0, 400.0)]
        );
        std::fs::remove_dir_all(&dir).ok();
    }

    #[test]
    fn telemetry_reader_skips_broken_lines() {
        let dir = std::env::temp_dir().join(format!("reel-telemetry-{}", std::process::id()));
        let path = dir.join("take.telemetry.jsonl");
        std::fs::create_dir_all(&dir).unwrap();
        std::fs::write(
            &path,
            concat!(
                "{\"v\":1,\"type\":\"start\",\"t\":0.0,\"capture\":{\"kind\":\"window\",\"target\":\"window:1\",\"monitor\":\"DP-2\",\"width\":1920,\"height\":1080},\"fps\":30}\n",
                "not json\n",
                "\n",
                "{\"v\":1,\"type\":\"button\",\"t\":3.0,\"state\":\"down\",\"x\":10.0}\n",
                "{\"v\":1,\"type\":\"button\",\"t\":4.0,\"state\":\"down\",\"x\":10.0,\"y\":20.0}\n"
            ),
        )
        .unwrap();

        let telemetry = read_telemetry(&path).unwrap();
        assert_eq!(telemetry.capture.kind, "window");
        assert_eq!(telemetry.width, 1920);
        assert_eq!(telemetry.fps, 30.0);
        // The record without `y` is dropped; the valid one survives.
        assert_eq!(telemetry.clicks, vec![click(4.0, 10.0, 20.0)]);
        std::fs::remove_dir_all(&dir).ok();
    }

    #[test]
    fn telemetry_reader_fails_on_a_missing_file() {
        let missing = std::env::temp_dir().join("reel-telemetry-does-not-exist.jsonl");
        assert!(read_telemetry(&missing).is_err());
    }

    #[test]
    fn project_roundtrip_preserves_unknown_fields() {
        let text = r#"{
            "version": 1,
            "take": "reel-1.mp4",
            "createdAt": "2026-11-03T12:00:00Z",
            "source": { "width": 2560, "height": 1440, "fps": 60, "duration": 12.345, "frameCount": 741 },
            "capture": { "kind": "monitor", "target": "monitor:DP-1", "monitor": "DP-1" },
            "telemetry": "reel-1.telemetry.jsonl",
            "camera": {
                "style": "cinematic", "depth": 2.0, "easing": "smoothstep",
                "futureCameraOption": true,
                "keyframes": [{ "t": 0.0, "zoom": 1.0, "x": 1280.0, "y": 720.0, "extraKf": 7 }]
            },
            "cursor": { "enabled": false, "size": "medium", "hideIdle": true, "smooth": true },
            "ripples": { "enabled": false },
            "canvas": { "background": "theme", "padding": "medium", "radius": 24, "shadow": "medium", "image": "" },
            "webcam": { "enabled": false, "file": "", "size": "medium", "corner": "bottom_right", "shape": "circle", "mirror": false },
            "exports": [{ "aspect": "16:9", "width": 1920, "height": 1080 }],
            "futureTopLevel": { "keep": "me" }
        }"#;
        let mut project: Project = serde_json::from_str(text).unwrap();
        project.normalize();
        let written = serde_json::to_value(&project).unwrap();

        assert_eq!(written["futureTopLevel"]["keep"], "me");
        assert_eq!(written["camera"]["futureCameraOption"], true);
        assert_eq!(written["camera"]["keyframes"][0]["extraKf"], 7);
        assert_eq!(written["take"], "reel-1.mp4");
        assert_eq!(written["source"]["frameCount"], 741);
    }

    #[test]
    fn missing_fields_take_the_v1_defaults() {
        let mut project: Project = serde_json::from_str(r#"{"version": 1}"#).unwrap();
        project.normalize();
        assert_eq!(project.take, "");
        assert_eq!(project.trim_start, 0.0);
        assert_eq!(project.camera.style, "off");
        assert_eq!(project.camera.depth, 2.0);
        assert_eq!(project.camera.easing, "smoothstep");
        assert!(!project.canvas.enabled);
        assert_eq!(project.canvas.background, "theme");
        assert_eq!(project.canvas.radius, 24);
        assert!(project.exports.is_empty());
        assert_eq!(project.webcam.corner, "bottom_right");
        assert_eq!(project.source.fps, 60.0);
        assert_eq!(project.cursor.size, "medium");
        assert!(project.cursor.hide_idle);
    }

    #[test]
    fn canvas_and_export_fields_normalize_and_roundtrip() {
        let mut project = Project::default();
        project.canvas.enabled = true;
        project.canvas.background = " #AABBCC ".into();
        project.canvas.padding = "8%".into();
        project.canvas.radius = 500;
        project.canvas.shadow = "LARGE".into();
        project.canvas.image = " frame.png ".into();
        project.exports.push(Export {
            preset: " Vertical ".into(),
            aspect: " 9:16 ".into(),
            width: 1081,
            height: 1919,
            path: " take.vertical.mp4 ".into(),
            created_at: " 2026-12-01T12:00:00Z ".into(),
            extra: Map::new(),
        });

        project.normalize();

        assert!(project.canvas.enabled);
        assert_eq!(project.canvas.background, "#aabbcc");
        assert_eq!(project.canvas.padding, "8");
        assert_eq!(project.canvas.radius, MAX_CANVAS_RADIUS);
        assert_eq!(project.canvas.shadow, "large");
        assert_eq!(project.canvas.image, "frame.png");
        let export = &project.exports[0];
        assert_eq!(export.preset, "vertical");
        assert_eq!(export.aspect, "9:16");
        assert_eq!(export.width, 1082);
        assert_eq!(export.height, 1920);
        assert_eq!(export.path, "take.vertical.mp4");
        assert_eq!(export.created_at, "2026-12-01T12:00:00Z");

        let text = serde_json::to_string(&project).unwrap();
        let reloaded: Project = serde_json::from_str(&text).unwrap();
        assert_eq!(reloaded, project);
    }

    #[test]
    fn canvas_and_export_normalization_rejects_bad_values() {
        let mut canvas = Canvas {
            background: "not-a-color".into(),
            padding: "huge".into(),
            radius: 0,
            shadow: "hard".into(),
            image: "bad\npath.png".into(),
            ..Canvas::default()
        };
        canvas.normalize();
        assert_eq!(canvas.background, "theme");
        assert_eq!(canvas.padding, "medium");
        assert_eq!(canvas.shadow, "medium");
        assert_eq!(canvas.image, "");

        let mut export = Export {
            preset: "cinema".into(),
            aspect: "   ".into(),
            width: 0,
            height: 99_999,
            path: "bad\0path.mp4".into(),
            ..Export::default()
        };
        export.normalize();
        assert_eq!(export.preset, "custom");
        assert_eq!(export.aspect, "16:9");
        assert_eq!(export.width, 2);
        assert_eq!(export.height, MAX_EXPORT_EDGE);
        assert_eq!(export.path, "");
    }

    #[test]
    fn loading_a_fixture_sorts_and_clamps_the_camera() {
        let path = Path::new(env!("CARGO_MANIFEST_DIR")).join("tests/fixtures/project-basic.json");
        let project = Project::load(&path).unwrap();

        assert_eq!(project.version, 1);
        assert_eq!(project.take, "reel-2026-11-03_12-00-00.mp4");
        assert_eq!(project.trim_start, 0.0);
        assert_eq!(project.source.width, 2560);
        assert_eq!(project.source.height, 1440);
        assert_eq!(project.camera.depth, 2.0);
        assert!(project.camera.needs_zoom());
        assert!(project
            .camera
            .keyframes
            .windows(2)
            .all(|pair| pair[0].t <= pair[1].t));
        for frame in &project.camera.keyframes {
            assert!(frame.zoom >= 1.0);
            assert!(frame.x >= 0.0 && frame.x <= 2560.0);
            assert!(frame.y >= 0.0 && frame.y <= 1440.0);
        }
    }

    #[test]
    fn ripples_normalize_keeps_only_usable_clicks() {
        let mut project: Project = serde_json::from_str(
            r##"{
                "version": 1,
                "source": { "width": 100, "height": 50 },
                "ripples": {
                    "enabled": true,
                    "style": "HALO",
                    "color": "#AABBCC",
                    "clicks": [
                        { "t": 1.0, "x": 10.0, "y": 10.0 },
                        { "t": -1.0, "x": 20.0, "y": 20.0 },
                        { "t": 2.0, "x": 200.0, "y": 10.0 }
                    ]
                }
            }"##,
        )
        .unwrap();
        project.normalize();
        assert_eq!(project.ripples.style, "halo");
        assert_eq!(project.ripples.color, "#aabbcc");
        assert_eq!(project.ripples.clicks.len(), 2);
        assert_eq!(project.ripples.clicks[0].t, 0.0);
        assert!(project.ripples.needs_render());
    }

    #[test]
    fn an_unknown_effect_style_is_off() {
        let mut project: Project = serde_json::from_str(
            r#"{
                "version": 1,
                "source": { "width": 100, "height": 50 },
                "ripples": { "enabled": true, "style": "sparkle", "clicks": [{ "t": 1.0, "x": 10.0, "y": 10.0 }] }
            }"#,
        )
        .unwrap();
        project.normalize();
        assert_eq!(project.ripples.style, "off");
        assert!(!project.ripples.needs_render());
    }

    #[test]
    fn a_newer_project_version_is_rejected() {
        let root = std::env::temp_dir().join(format!(
            "reel-project-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ));
        fs::create_dir_all(&root).unwrap();
        let path = root.join("take.project.json");
        fs::write(&path, r#"{"version": 2}"#).unwrap();
        let err = Project::load(&path).unwrap_err().to_string();
        assert!(err.contains("unsupported project version 2"));
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn keyframe_centres_are_clamped_to_the_source() {
        let mut camera = Camera {
            style: "cinematic".into(),
            depth: 2.0,
            keyframes: vec![
                Keyframe::new(0.0, 2.0, 0.0, 0.0),
                Keyframe::new(1.0, 2.0, 9999.0, 9999.0),
            ],
            ..Camera::default()
        };
        camera.normalize(2560.0, 1440.0);

        assert_eq!(camera.keyframes[0].x, 640.0);
        assert_eq!(camera.keyframes[0].y, 360.0);
        assert_eq!(camera.keyframes[1].x, 1920.0);
        assert_eq!(camera.keyframes[1].y, 1080.0);
    }

    #[test]
    fn viewport_never_leaves_the_source_between_keyframes() {
        // Low zoom in the middle widens the viewport, so a centre that was
        // safe at both ends must be clamped again after interpolation.
        let camera = Camera {
            style: "cinematic".into(),
            depth: 2.0,
            keyframes: vec![
                Keyframe::new(0.0, 2.0, 200.0, 200.0),
                Keyframe::new(1.0, 1.0, 200.0, 200.0),
                Keyframe::new(2.0, 2.0, 200.0, 200.0),
            ],
            ..Camera::default()
        };
        for step in 0..=200 {
            let t = step as f64 / 100.0;
            let (zoom, x, y) = camera.viewport_at(t, 1280.0, 720.0);
            let half_w = 1280.0 / (2.0 * zoom);
            let half_h = 720.0 / (2.0 * zoom);
            assert!(zoom >= 1.0);
            assert!(x >= half_w - 1e-9 && x <= 1280.0 - half_w + 1e-9);
            assert!(y >= half_h - 1e-9 && y <= 720.0 - half_h + 1e-9);
        }
    }

    #[test]
    fn smoothstep_is_flat_at_both_ends() {
        assert_eq!(smoothstep(0.0), 0.0);
        assert_eq!(smoothstep(1.0), 1.0);
        assert!((smoothstep(0.5) - 0.5).abs() < 1e-12);
        assert!((smoothstep(0.01) - 0.000298).abs() < 1e-6);
        assert!((smoothstep(0.99) - 0.999702).abs() < 1e-6);
    }

    #[test]
    fn spring_easing_is_still_at_both_ends_and_matches_the_manual_curve() {
        assert_eq!(spring_ease(0.0, SPRING_MOVE_SECS), 0.0);
        assert_eq!(spring_ease(1.0, SPRING_MOVE_SECS), 1.0);
        // A 0.11 s half-life over the manual spring's 1.2 s settle time. At
        // 0.4 s, 0.6 s, and 0.9 s the save pass should be where a hand-driven
        // wheel zoom is, not compressed into a 500 ms snap.
        let omega = std::f64::consts::LN_2 / SPRING_EASE_HALF_LIFE_SECS;
        for secs in [0.4, 0.6, 0.9] {
            let manual = 1.0 - (1.0 + omega * secs) * (-omega * secs).exp();
            let auto = spring_ease(secs / SPRING_MOVE_SECS, SPRING_MOVE_SECS);
            assert!(
                (auto - manual).abs() < 0.01,
                "{secs} s: auto {auto}, manual {manual}"
            );
        }
        assert!(spring_ease(0.5, SPRING_MOVE_SECS) > smoothstep(0.5));
        assert!(
            (spring_ease(0.999, SPRING_MOVE_SECS) - 1.0).abs() < 1e-3,
            "the spring should be nearly settled at the end"
        );
        let mut last = 0.0;
        for step in 0..=1000 {
            let value = spring_ease(step as f64 / 1000.0, PAN_SECS);
            assert!(value + 1e-9 >= last, "spring went backwards at {step}");
            last = value;
        }
        assert_eq!(valid_easing("spring"), "spring");
        assert_eq!(valid_easing("linear"), "smoothstep");
        assert_eq!(valid_easing(""), "smoothstep");
    }

    #[test]
    fn auto_zoom_uses_the_spring_easing_without_moving_its_keyframes() {
        let camera = build_camera(
            &[click(1.0, 500.0, 400.0)],
            true,
            2.0,
            1000.0,
            800.0,
            0.0,
            None,
        );
        assert_eq!(camera.easing, "spring");
        // The click still lands on the zoomed keyframe; only the path to it
        // uses the spring.
        let enter = camera
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        assert_eq!(enter.t, 1.0);
        let (before, _, _) = camera.viewport_at(0.5, 1000.0, 800.0);
        assert!(before > 1.5, "spring should lead smoothstep: {before}");
        assert!((camera.viewport_at(1.0, 1000.0, 800.0).0 - 2.0).abs() < 1e-9);
    }

    #[test]
    fn a_block_with_room_gets_the_full_manual_spring_lead_in() {
        let camera = build_camera(
            &[click(5.0, 500.0, 400.0)],
            true,
            2.0,
            1000.0,
            800.0,
            0.0,
            None,
        );
        assert_eq!(camera.keyframes[0].t, 5.0 - SPRING_MOVE_SECS);
        assert_eq!(camera.keyframes[0].zoom, 1.0);
        let enter = camera
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        assert_eq!(enter.t, 5.0);
        // Half way through the lead-in the zoom is already well under way,
        // exactly like the manual wheel spring.
        let (mid, _, _) = camera.viewport_at(5.0 - SPRING_MOVE_SECS / 2.0, 1000.0, 800.0);
        assert!(mid > 1.8, "mid spring zoom: {mid}");
    }

    #[test]
    fn separate_blocks_share_the_gap_and_rest_at_one() {
        // A 3 s gap leaves 2.1 s between the first block's hold and the
        // second click. Each side gets 0.95 s and the camera rests for 0.2 s.
        let camera = build_camera(
            &[click(1.0, 1280.0, 720.0), click(4.0, 1280.0, 720.0)],
            true,
            2.0,
            2560.0,
            1440.0,
            0.0,
            None,
        );
        let times: Vec<f64> = camera.keyframes.iter().map(|frame| frame.t).collect();
        let near = |want: f64| times.iter().any(|actual| (actual - want).abs() < 1e-9);
        assert!(near(1.0 + HOLD_AFTER_LAST_SECS + 0.95));
        assert!(near(4.0 - 0.95));
        assert!(near(4.0));
    }

    #[test]
    fn a_spring_camera_keeps_its_easing_through_normalize() {
        let mut project = Project {
            camera: Camera {
                easing: "spring".into(),
                keyframes: vec![Keyframe::new(0.0, 1.0, 500.0, 400.0)],
                ..Camera::default()
            },
            source: Source {
                width: 1000,
                height: 800,
                ..Source::default()
            },
            ..Project::default()
        };
        project.normalize();
        assert_eq!(project.camera.easing, "spring");
    }

    #[test]
    fn clicks_merge_at_two_and_a_half_seconds_and_350_px() {
        let clusters = cluster_clicks(&[
            click(0.0, 100.0, 100.0),
            click(2.4, 240.0, 100.0),
            click(4.9, 260.0, 100.0),
            click(7.4, 700.0, 100.0),
        ]);
        assert_eq!(clusters.len(), 2);
        assert_eq!(clusters[0].len(), 3);
        assert_eq!(clusters[1].len(), 1);
    }

    #[test]
    fn clicks_far_apart_in_space_start_a_new_cluster() {
        let clusters = cluster_clicks(&[
            click(0.0, 100.0, 100.0),
            click(1.0, 100.0, 100.0),
            click(2.0, 600.0, 100.0),
        ]);
        assert_eq!(clusters.len(), 2);
        assert_eq!(clusters[0].len(), 2);
        assert_eq!(clusters[1].len(), 1);
    }

    #[test]
    fn a_click_produces_a_zoom_block_centred_on_that_area() {
        let width = 2560.0;
        let height = 1440.0;
        let camera = build_camera(
            &[click(1.0, 1800.0, 500.0)],
            true,
            2.0,
            width,
            height,
            0.0,
            None,
        );

        assert_eq!(camera.style, "auto");
        assert!(camera.needs_zoom());
        let peak = camera
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        assert_eq!(peak.x, 1800.0);
        assert_eq!(peak.y, 500.0);
        assert_eq!(camera.keyframes.first().unwrap().zoom, 1.0);
        assert_eq!(camera.keyframes.last().unwrap().zoom, 1.0);
    }

    #[test]
    fn the_camera_uses_the_cluster_centroid() {
        let camera = build_camera(
            &[click(1.0, 1000.0, 400.0), click(1.2, 1200.0, 600.0)],
            true,
            2.5,
            2560.0,
            1440.0,
            0.0,
            None,
        );
        let peak = camera
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.5)
            .unwrap();
        assert_eq!(peak.x, 1100.0);
        assert_eq!(peak.y, 500.0);
    }

    #[test]
    fn a_refiner_can_aim_a_block_at_the_work() {
        // A tap that only focused the window lands in an empty area; the screen
        // changed at the prompt instead, so the block follows the change.
        let refine = |enter: f64, _hold: f64, _x: f64, _y: f64| Some(vec![(enter, 2000.0, 600.0)]);
        let camera = build_camera(
            &[click(2.0, 1000.0, 1200.0)],
            true,
            2.0,
            2880.0,
            1620.0,
            0.0,
            Some(&refine),
        );
        let peak = camera
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        assert_eq!(peak.x, 2000.0);
        assert_eq!(peak.y, 600.0);
    }

    #[test]
    fn a_refiner_that_declines_keeps_the_click() {
        let refine = |_enter: f64, _hold: f64, _x: f64, _y: f64| None;
        let camera = build_camera(
            &[click(2.0, 1000.0, 1200.0)],
            true,
            2.0,
            2880.0,
            1620.0,
            0.0,
            Some(&refine),
        );
        let peak = camera
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        assert_eq!(peak.x, 1000.0);
        assert_eq!(peak.y, 1200.0);
    }

    #[test]
    fn a_refiner_can_follow_a_moving_target() {
        // The work moves from the left to the right while the block plays.
        // The camera must pan instead of holding the first target.
        let refine = |enter: f64, _hold: f64, _x: f64, _y: f64| {
            Some(vec![(enter, 1000.0, 1200.0), (enter + 0.8, 2200.0, 300.0)])
        };
        let camera = build_camera(
            &[click(2.0, 1000.0, 1200.0)],
            true,
            2.0,
            2880.0,
            1620.0,
            0.0,
            Some(&refine),
        );

        assert!(camera
            .keyframes
            .windows(2)
            .all(|pair| pair[0].t <= pair[1].t));
        let first = camera
            .keyframes
            .iter()
            .find(|frame| frame.t == 2.0)
            .expect("the block eases in");
        assert_eq!(first.zoom, 2.0);
        assert_eq!(first.x, 1000.0);
        let pan = camera
            .keyframes
            .iter()
            .find(|frame| (frame.t - 2.8).abs() < 1e-9)
            .expect("the block pans to the later target");
        assert_eq!(pan.zoom, 2.0);
        assert_eq!(pan.x, 2160.0);
        assert_eq!(pan.y, 405.0);
    }

    #[test]
    fn a_drag_holds_inside_the_deadzone_then_glides_to_the_edge() {
        // A pointer drag that starts near the click: the camera must stay put
        // while the pointer is inside the inner 55% box, then glide just enough
        // to keep it in frame. It must not micro-pan on every sample.
        let refine = |enter: f64, _hold: f64, _x: f64, _y: f64| {
            let mut points = vec![(enter, 720.0, 660.0)];
            for step in 1..=10 {
                let t = enter + step as f64 * 0.23;
                points.push((t, 720.0 + step as f64 * 60.0, 660.0 + step as f64 * 40.0));
            }
            Some(points)
        };
        let camera = build_camera(
            &[click(2.0, 292.0, 660.0)],
            true,
            2.0,
            2880.0,
            1620.0,
            0.0,
            Some(&refine),
        );

        let zoomed: Vec<&Keyframe> = camera
            .keyframes
            .iter()
            .filter(|frame| frame.zoom == 2.0)
            .collect();
        assert!(zoomed.len() >= 5, "keyframes were {zoomed:?}");
        assert!(zoomed.windows(2).all(|pair| pair[0].t < pair[1].t));
        // The first samples are inside the deadzone, so the camera is still at
        // the click centre when the drag begins.
        assert_eq!(zoomed[0].x, 720.0);
        assert!(zoomed
            .iter()
            .any(|frame| frame.x > 720.0 && frame.x < 1080.0));
        // Every followed point stays inside the source frame.
        assert!(zoomed
            .iter()
            .all(|frame| frame.x >= 720.0 && frame.x <= 2160.0));
    }

    #[test]
    fn a_target_past_the_hold_extends_the_block() {
        // A drag that outlasts the usual 0.9 s hold keeps the zoom alive.
        let refine = |enter: f64, _hold: f64, _x: f64, _y: f64| {
            Some(vec![(enter, 1000.0, 1200.0), (enter + 2.0, 2200.0, 300.0)])
        };
        let camera = build_camera(
            &[click(2.0, 1000.0, 1200.0)],
            true,
            2.0,
            2880.0,
            1620.0,
            0.0,
            Some(&refine),
        );

        let pan = camera
            .keyframes
            .iter()
            .find(|frame| (frame.t - 4.0).abs() < 1e-9)
            .expect("the block keeps following past the click hold");
        assert_eq!(pan.x, 2160.0);
        let out = camera
            .keyframes
            .last()
            .expect("the block eases out at the end");
        assert_eq!(out.zoom, 1.0);
        assert!(
            (out.t - (4.0 + HOLD_AFTER_LAST_SECS / 2.0 + SPRING_MOVE_SECS)).abs() < 1e-9,
            "ease-out was at {}",
            out.t
        );
    }

    #[test]
    fn overlapping_blocks_pan_instead_of_cutting_back_to_one() {
        // Two clicks too far apart to cluster, but close enough in time that
        // their eased windows overlap. The camera must stay zoomed and pan.
        let camera = build_camera(
            &[click(1.0, 1800.0, 500.0), click(1.3, 300.0, 1200.0)],
            true,
            2.0,
            2560.0,
            1440.0,
            0.0,
            None,
        );

        let zooms: Vec<f64> = camera.keyframes.iter().map(|frame| frame.zoom).collect();
        assert_eq!(zooms, vec![1.0, 2.0, 2.0, 2.0, 1.0]);
        assert!(camera
            .keyframes
            .windows(2)
            .all(|pair| pair[0].t < pair[1].t));
        // The pan goes from the first centre to the clamped second one.
        assert_eq!(camera.keyframes[1].x, 1800.0);
        assert_eq!(camera.keyframes[2].x, 640.0);
    }

    #[test]
    fn overlapping_blocks_pan_over_a_short_window() {
        // The pan must happen just before the second click, not drift from
        // the first click's centre across the whole block.
        let camera = build_camera(
            &[click(5.0, 1800.0, 500.0), click(6.5, 300.0, 1200.0)],
            true,
            2.0,
            2560.0,
            1440.0,
            0.0,
            None,
        );

        let frames: Vec<(f64, f64, f64)> = camera
            .keyframes
            .iter()
            .map(|frame| (frame.t, frame.zoom, frame.x))
            .collect();
        assert_eq!(frames[1], (5.0, 2.0, 1800.0));
        assert_eq!(frames[2].0, 6.5 - PAN_SECS);
        assert_eq!(frames[2].1, 2.0);
        assert_eq!(frames[2].2, 1800.0);
        assert_eq!(frames[3], (6.5, 2.0, 640.0));
    }

    #[test]
    fn a_small_clamped_shift_does_not_move_the_camera() {
        // Both clicks sit in the same clamped top-right corner: the raw click
        // distance is large, but the camera would only twitch by a few pixels.
        let camera = build_camera(
            &[click(5.0, 2800.0, 100.0), click(6.5, 2114.0, 312.0)],
            true,
            2.0,
            2880.0,
            1620.0,
            0.0,
            None,
        );

        for frame in camera.keyframes.iter().filter(|frame| frame.zoom > 1.0) {
            assert_eq!(frame.x, 2160.0);
            assert_eq!(frame.y, 405.0);
        }
        assert!(
            camera.keyframes.iter().all(|frame| frame.t != 6.5),
            "the suppressed block must not add a pan keyframe"
        );
    }

    #[test]
    fn separate_blocks_return_to_one_between_clicks() {
        let camera = build_camera(
            &[click(1.0, 1280.0, 720.0), click(6.0, 1280.0, 720.0)],
            true,
            2.0,
            2560.0,
            1440.0,
            0.0,
            None,
        );
        let zooms: Vec<f64> = camera.keyframes.iter().map(|frame| frame.zoom).collect();
        assert_eq!(zooms, vec![1.0, 2.0, 2.0, 1.0, 1.0, 2.0, 2.0, 1.0]);
    }

    #[test]
    fn trim_start_moves_clicks_into_saved_take_time() {
        let camera = build_camera(
            &[click(1.0, 1280.0, 720.0)],
            true,
            2.0,
            2560.0,
            1440.0,
            3.0,
            None,
        );
        // The click happened before the saved part of the take, so it is
        // clamped to zero rather than producing a negative keyframe.
        assert!(camera.keyframes.iter().all(|frame| frame.t >= 0.0));
        assert_eq!(camera.keyframes[0].t, 0.0);
    }

    #[test]
    fn area_and_window_clicks_outside_the_capture_are_ignored() {
        let area = build_camera_for_capture(
            &[click(1.0, 900.0, 300.0)],
            true,
            2.0,
            CaptureBounds::frame(800.0, 600.0),
            CaptureMode::Area,
            0.0,
            &[],
            None,
        );
        assert!(area.keyframes.is_empty());

        let window = build_camera_for_capture(
            &[click(1.0, 100.0, 300.0)],
            true,
            2.0,
            CaptureBounds::new(200.0, 100.0, 640.0, 480.0),
            CaptureMode::Window,
            0.0,
            &[],
            None,
        );
        assert!(window.keyframes.is_empty());

        // A click inside the window is clamped to the window's own edges, not
        // to the monitor behind it.
        let inside = build_camera_for_capture(
            &[click(1.0, 210.0, 110.0)],
            true,
            2.0,
            CaptureBounds::new(200.0, 100.0, 640.0, 480.0),
            CaptureMode::Window,
            0.0,
            &[],
            None,
        );
        let peak = inside
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        assert_eq!((peak.x, peak.y), (360.0, 220.0));

        let right = build_camera_for_capture(
            &[click(1.0, 830.0, 110.0)],
            true,
            2.0,
            CaptureBounds::new(200.0, 100.0, 640.0, 480.0),
            CaptureMode::Window,
            0.0,
            &[],
            None,
        );
        let peak = right
            .keyframes
            .iter()
            .find(|frame| frame.zoom == 2.0)
            .expect("a zoomed keyframe");
        // The right edge of the window, not the monitor: 200 + 640 - 160.
        assert_eq!((peak.x, peak.y), (680.0, 220.0));
    }

    #[test]
    fn a_click_on_the_corner_or_edge_never_crops_outside_the_source() {
        let width = 1000.0;
        let height = 800.0;
        for (x, y, expected) in [
            (0.0, 0.0, Some((250.0, 200.0))),
            (999.0, 799.0, Some((750.0, 600.0))),
            // The right/bottom edge is outside the half-open capture.
            (width, height, None),
        ] {
            let camera = build_camera_for_capture(
                &[click(1.0, x, y)],
                true,
                2.0,
                CaptureBounds::frame(width, height),
                CaptureMode::Monitor,
                0.0,
                &[],
                None,
            );
            match expected {
                Some((cx, cy)) => {
                    let peak = camera
                        .keyframes
                        .iter()
                        .find(|frame| frame.zoom == 2.0)
                        .expect("a zoomed keyframe");
                    assert_eq!((peak.x, peak.y), (cx, cy));
                    for step in 0..=40 {
                        let t = step as f64 / 20.0;
                        let (zoom, x, y) = camera.viewport_at(t, width, height);
                        let bounds = CaptureBounds::frame(width, height);
                        let (left, top, crop_w, crop_h) = bounds.crop((x, y), zoom);
                        assert!(left >= 0.0 && top >= 0.0);
                        assert!(left + crop_w <= width + 1e-9);
                        assert!(top + crop_h <= height + 1e-9);
                    }
                }
                None => assert!(camera.keyframes.is_empty()),
            }
        }
    }

    #[test]
    fn a_double_click_near_the_first_click_keeps_one_camera() {
        let camera = build_camera_for_capture(
            &[click(1.0, 500.0, 400.0), click(1.15, 520.0, 410.0)],
            true,
            2.0,
            CaptureBounds::frame(1000.0, 800.0),
            CaptureMode::Monitor,
            0.0,
            &[],
            None,
        );
        let peak: Vec<&Keyframe> = camera
            .keyframes
            .iter()
            .filter(|frame| frame.zoom == 2.0)
            .collect();
        // One block, one centre: no micro-pan between the two clicks and no
        // dip back to 1x in the middle.
        assert!(!peak.is_empty());
        assert!(peak.windows(2).all(|pair| pair[0].x == pair[1].x));
        assert!(peak.windows(2).all(|pair| pair[0].y == pair[1].y));
        let first = peak.first().unwrap().t;
        let last = peak.last().unwrap().t;
        for step in 0..=20 {
            let t = first + (last - first) * step as f64 / 20.0;
            let (zoom, _, _) = camera.viewport_at(t, 1000.0, 800.0);
            assert!(zoom >= 2.0 - 1e-9);
        }
    }

    #[test]
    fn a_click_during_zoom_out_holds_the_camera_zoomed() {
        let camera = build_camera_for_capture(
            &[click(1.0, 500.0, 400.0), click(2.6, 900.0, 500.0)],
            true,
            2.0,
            CaptureBounds::frame(1000.0, 800.0),
            CaptureMode::Monitor,
            0.0,
            &[],
            None,
        );
        // The first block's ease-out would otherwise reach 1x at 2.4 s. The
        // second click lands inside that window, so the camera stays zoomed and
        // pans instead of dipping to 1x and snapping back.
        for step in 24..=28 {
            let t = step as f64 / 10.0;
            let (zoom, x, y) = camera.viewport_at(t, 1000.0, 800.0);
            assert!(zoom >= 2.0 - 1e-9, "zoom at {t} was {zoom}");
            assert!(x.is_finite() && y.is_finite());
        }
    }

    #[test]
    fn clicks_outside_the_capture_are_ignored() {
        let camera = build_camera(
            &[
                click(1.0, -10.0, 100.0),
                click(1.1, 3000.0, 100.0),
                click(1.2, 100.0, -1.0),
            ],
            true,
            2.0,
            2560.0,
            1440.0,
            0.0,
            None,
        );
        assert!(camera.keyframes.is_empty());
        assert!(!camera.needs_zoom());
    }

    #[test]
    fn auto_zoom_off_keeps_the_project_still() {
        let camera = build_camera(
            &[click(1.0, 1280.0, 720.0)],
            false,
            2.0,
            2560.0,
            1440.0,
            0.0,
            None,
        );
        assert!(!camera.needs_zoom());
        assert!(camera.keyframes.is_empty());
        assert_eq!(camera.style, "off");
    }

    #[test]
    fn legacy_styles_read_as_the_single_auto_mode() {
        assert_eq!(valid_style("auto"), "auto");
        assert_eq!(valid_style("subtle"), "auto");
        assert_eq!(valid_style("cinematic"), "auto");
        assert_eq!(valid_style("close"), "auto");
        assert_eq!(valid_style("off"), "off");
        assert_eq!(valid_style("dramatic"), "off");
    }

    #[test]
    fn depth_and_times_are_sanitized() {
        assert_eq!(valid_depth(1.5), 1.5);
        assert_eq!(valid_depth(2.0), 2.0);
        assert_eq!(valid_depth(2.5), 2.5);
        assert_eq!(valid_depth(9.0), 2.0);
        assert_eq!(valid_depth(f64::NAN), 2.0);

        let mut project = Project {
            trim_start: -4.0,
            camera: Camera {
                depth: 9.0,
                easing: "linear".into(),
                keyframes: vec![
                    Keyframe::new(2.0, 0.5, 1280.0, 720.0),
                    Keyframe::new(1.0, 2.0, 1280.0, 720.0),
                    Keyframe::new(1.0, 3.0, 1280.0, 720.0),
                ],
                ..Camera::default()
            },
            source: Source {
                width: 2560,
                height: 1440,
                ..Source::default()
            },
            ..Project::default()
        };
        project.normalize();
        assert_eq!(project.trim_start, 0.0);
        assert_eq!(project.camera.depth, 2.0);
        assert_eq!(project.camera.easing, "smoothstep");
        assert_eq!(project.camera.keyframes.len(), 2);
        assert_eq!(project.camera.keyframes[0].t, 1.0);
        assert_eq!(project.camera.keyframes[0].zoom, 3.0);
        assert_eq!(project.camera.keyframes[1].t, 2.0);
        assert_eq!(project.camera.keyframes[1].zoom, 1.0);
    }

    #[test]
    fn take_and_output_paths_follow_the_contract() {
        let take = Path::new("/videos/Reel/reel-2026-11-03_12-00-00.mp4");
        assert_eq!(
            project_path(take),
            Path::new("/videos/Reel/.reel/reel-2026-11-03_12-00-00.project.json")
        );
        assert_eq!(
            rendered_path(take),
            Path::new("/videos/Reel/reel-2026-11-03_12-00-00.rendered.mp4")
        );

        let mut project = Project {
            take: "../reel-1.mp4".into(),
            ..Project::default()
        };
        assert_eq!(
            project.take_path(Path::new("/videos/Reel/.reel/reel-1.project.json")),
            Path::new("/videos/Reel/reel-1.mp4")
        );
        project.take = "/elsewhere/reel-2.mp4".into();
        assert_eq!(
            project.take_path(Path::new("/videos/Reel/.reel/reel-1.project.json")),
            Path::new("/elsewhere/reel-2.mp4")
        );
    }
}
