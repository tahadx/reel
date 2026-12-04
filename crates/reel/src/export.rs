//! Share exports: put a finished take on a themed canvas and encode it at the
//! size a chat, a feed, or a slide deck expects.
//!
//! The source-space camera and click effects are built by `render::source_pass`
//! first, so an export keeps the take's look. Canvas compositing happens after
//! that, at output size, and every visual layer degrades independently: an
//! unlucky mask or background never costs the take its video.

use crate::cli::{ExportArgs, ExportJobArgs};
use crate::effects;
use crate::finalize;
use crate::paths::{self, Paths};
use crate::project::{self, Canvas, Export, Project};
use crate::render;
use crate::saves;
use crate::util;
use anyhow::{bail, Context, Result};
use serde_json::{json, Map, Value};
use std::fs::{self, OpenOptions};
use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::Duration;

/// The filesystem share presets the panel and the CLI understand.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Preset {
    Vertical,
    Square,
    Portrait,
    /// Legacy 1080p MP4 preset, kept so old `.wide.mp4` exports stay leaves.
    Wide,
    Mp4,
    Mkv,
    /// Legacy share preset kept for older `.web.mp4` files and CLI calls.
    Web,
    Gif,
}

impl Preset {
    /// The user-facing presets. Wide and Web remain recognized for old files
    /// but are not offered for new exports.
    pub const ALL: [Preset; 6] = [
        Preset::Vertical,
        Preset::Square,
        Preset::Portrait,
        Preset::Mp4,
        Preset::Mkv,
        Preset::Gif,
    ];

    pub fn parse(value: &str) -> Option<Preset> {
        match value.trim().to_ascii_lowercase().as_str() {
            "vertical" => Some(Preset::Vertical),
            "square" => Some(Preset::Square),
            "portrait" => Some(Preset::Portrait),
            "mp4" => Some(Preset::Mp4),
            "mkv" => Some(Preset::Mkv),
            "gif" => Some(Preset::Gif),
            _ => None,
        }
    }

    pub fn key(self) -> &'static str {
        match self {
            Preset::Vertical => "vertical",
            Preset::Square => "square",
            Preset::Portrait => "portrait",
            Preset::Wide => "wide",
            Preset::Mp4 => "mp4",
            Preset::Mkv => "mkv",
            Preset::Web => "web",
            Preset::Gif => "gif",
        }
    }

    pub fn aspect(self) -> &'static str {
        match self {
            Preset::Vertical => "9:16",
            Preset::Square => "1:1",
            Preset::Portrait => "4:5",
            Preset::Wide | Preset::Web => "16:9",
            // Container changes and GIFs keep the take's aspect.
            Preset::Mp4 | Preset::Mkv | Preset::Gif => "source",
        }
    }

    /// The output size a canvas preset asks for. The no-canvas presets use the
    /// source size capped to these bounds instead, except container changes.
    pub fn dimensions(self) -> (u32, u32) {
        match self {
            Preset::Vertical => (1080, 1920),
            Preset::Square => (1080, 1080),
            Preset::Portrait => (1080, 1350),
            Preset::Wide | Preset::Web => (1920, 1080),
            // Container changes preserve the source size; GIF caps at 720.
            Preset::Mp4 | Preset::Mkv => (0, 0),
            Preset::Gif => (720, 720),
        }
    }

    pub fn uses_canvas(self) -> bool {
        matches!(self, Preset::Vertical | Preset::Square | Preset::Portrait)
    }

    /// A container change keeps the picture as it is and writes the other
    /// container.
    pub fn is_container(self) -> bool {
        matches!(self, Preset::Mp4 | Preset::Mkv)
    }

    /// The x264 quality. `web` is the lighter copy for embedding; every other
    /// video preset keeps the full share quality.
    pub fn crf(self) -> &'static str {
        if self == Preset::Web {
            "23"
        } else {
            "20"
        }
    }

    pub fn extension(self) -> &'static str {
        match self {
            Preset::Gif => "gif",
            Preset::Mkv => "mkv",
            _ => "mp4",
        }
    }
}

/// The preset a finished export was written with, when the file name says so.
///
/// Canvas variants are `<stem>.<preset>.mp4` (or `.mkv`); container changes
/// replace the source container (`take.mp4` ↔ `take.mkv`), which the name
/// alone cannot distinguish from a same-stem source recording. Use
/// `variant_of_take` for that case. GIFs are `*.gif`. Renaming a variant by
/// hand hides the suffix; the file then looks like a source take.
pub fn variant_of(take: &Path) -> Option<Preset> {
    let ext = take.extension()?.to_string_lossy().to_ascii_lowercase();
    if ext == "gif" {
        return Some(Preset::Gif);
    }
    if ext != "mp4" && ext != "mkv" {
        return None;
    }
    let stem = take.file_stem()?.to_string_lossy().to_ascii_lowercase();
    let previous = Path::new(&stem)
        .extension()
        .map(|ext| ext.to_string_lossy().to_ascii_lowercase());
    if ext == "mkv" && matches!(previous.as_deref(), Some("mp4" | "gif")) {
        return Some(Preset::Mkv);
    }
    if ext == "mp4" && matches!(previous.as_deref(), Some("mkv" | "gif")) {
        return Some(Preset::Mp4);
    }
    [
        Preset::Vertical,
        Preset::Square,
        Preset::Portrait,
        Preset::Wide,
        Preset::Web,
    ]
    .into_iter()
    .find(|preset| stem.ends_with(&format!(".{}", preset.key())))
}

/// The container a file actually carries.
pub fn container_of(take: &Path) -> Option<&'static str> {
    match take
        .extension()?
        .to_string_lossy()
        .to_ascii_lowercase()
        .as_str()
    {
        "mp4" => Some("mp4"),
        "mkv" => Some("mkv"),
        "gif" => Some("gif"),
        _ => None,
    }
}

fn same_file(one: &Path, other: &Path) -> bool {
    if one == other {
        return true;
    }
    match (fs::canonicalize(one), fs::canonicalize(other)) {
        (Ok(one), Ok(other)) => one == other,
        _ => false,
    }
}

/// A source `take.mp4` and its `take.mkv` conversion share a stem, so the file
/// name alone cannot say which is the recording. The project sidecar points at
/// the source; when there is no sidecar, the newer of the two is the export.
fn container_sibling(take: &Path) -> Option<Preset> {
    let ext = take.extension()?.to_string_lossy().to_ascii_lowercase();
    if ext != "mp4" && ext != "mkv" {
        return None;
    }
    let sibling = take.with_extension(if ext == "mp4" { "mkv" } else { "mp4" });
    if !sibling.is_file() {
        return None;
    }
    let project_path = project::project_path(take);
    if project_path.is_file() {
        if let Ok(project) = Project::load(&project_path) {
            let source = project.take_path(&project_path);
            if same_file(&source, take) {
                return None;
            }
            if same_file(&source, &sibling) {
                return Some(if ext == "mp4" {
                    Preset::Mp4
                } else {
                    Preset::Mkv
                });
            }
        }
    }
    let mtime = fs::metadata(take).and_then(|meta| meta.modified()).ok();
    let sibling_mtime = fs::metadata(&sibling).and_then(|meta| meta.modified()).ok();
    if let (Some(mtime), Some(sibling_mtime)) = (mtime, sibling_mtime) {
        if mtime > sibling_mtime {
            return Some(if ext == "mp4" {
                Preset::Mp4
            } else {
                Preset::Mkv
            });
        }
    }
    None
}

/// The suffix names (`take.vertical.mp4`, `take.gif`) first, then the
/// same-stem container pair.
pub fn variant_of_take(take: &Path) -> Option<Preset> {
    variant_of(take).or_else(|| container_sibling(take))
}

/// Where the take sits inside the canvas.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct CanvasPlan {
    pub canvas_w: u32,
    pub canvas_h: u32,
    pub fit_w: u32,
    pub fit_h: u32,
    pub x: u32,
    pub y: u32,
    pub radius: u32,
}

/// Fit the source inside the canvas with the preset's aspect, then centre it.
/// Every dimension handed to ffmpeg is even so the yuv420p output is legal.
pub fn plan(source_w: u32, source_h: u32, preset: Preset, canvas: &Canvas) -> CanvasPlan {
    let (canvas_w, canvas_h) = preset.dimensions();
    let padding = padding_px(canvas, canvas_w, canvas_h);
    let available_w = canvas_w.saturating_sub(padding * 2).max(2);
    let available_h = canvas_h.saturating_sub(padding * 2).max(2);
    let scale = (available_w as f64 / source_w.max(1) as f64)
        .min(available_h as f64 / source_h.max(1) as f64);
    let fit_w = even((source_w as f64 * scale).round().max(2.0) as u32).min(available_w);
    let fit_h = even((source_h as f64 * scale).round().max(2.0) as u32).min(available_h);
    let x = (canvas_w - fit_w) / 2;
    let y = (canvas_h - fit_h) / 2;
    let radius = canvas
        .radius
        .min(canvas_w.min(canvas_h) / 2)
        .min(fit_w.min(fit_h) / 2);
    CanvasPlan {
        canvas_w,
        canvas_h,
        fit_w,
        fit_h,
        x,
        y,
        radius,
    }
}

/// The size of a plain scale: cap at the preset, never upscale.
pub fn plain_size(source_w: u32, source_h: u32, preset: Preset) -> (u32, u32) {
    if preset.is_container() {
        // A container change keeps the picture at its current size.
        return (even(source_w.max(2)), even(source_h.max(2)));
    }
    let (target_w, target_h) = preset.dimensions();
    let scale = if preset == Preset::Gif {
        // A GIF keeps the take's aspect and caps its long edge at 720.
        (720.0 / source_w.max(source_h).max(1) as f64).min(1.0)
    } else {
        (target_w as f64 / source_w.max(1) as f64)
            .min(target_h as f64 / source_h.max(1) as f64)
            .min(1.0)
    };
    (
        even((source_w as f64 * scale).round().max(2.0) as u32),
        even((source_h as f64 * scale).round().max(2.0) as u32),
    )
}

fn padding_px(canvas: &Canvas, width: u32, height: u32) -> u32 {
    let short = width.min(height) as f64;
    let ratio = match canvas.padding.trim().to_ascii_lowercase().as_str() {
        "none" => 0.0,
        "small" => 0.03,
        "large" => 0.10,
        "medium" => 0.06,
        other => other
            .trim_end_matches('%')
            .parse::<f64>()
            .ok()
            .filter(|value| value.is_finite())
            .map(|value| value.clamp(0.0, 20.0) / 100.0)
            .unwrap_or(0.06),
    };
    (short * ratio).round() as u32
}

fn even(value: u32) -> u32 {
    let value = value.max(2);
    value + (value % 2)
}

/// Run `reel export`.
pub fn run(paths: &Paths, args: ExportArgs) -> Result<()> {
    let preset = Preset::parse(&args.preset)
        .with_context(|| format!("unknown export preset: {}", args.preset))?;
    let (project, project_path, input) = resolve(&args)?;
    let output = args
        .output
        .clone()
        .unwrap_or_else(|| default_output(&input, preset));
    if output == input {
        bail!("an export cannot overwrite the original take");
    }
    ensure_convertible(&input, preset)?;
    if running_export_for(paths, &output) {
        bail!(
            "an export to {} is already running; wait for it to finish",
            output.display()
        );
    }
    if output.exists() && !args.replace {
        bail!(
            "{} already exists; pass --replace to replace it",
            output.display()
        );
    }
    if output.exists() && variant_of_take(&output).is_none() {
        bail!(
            "{} is a source take; choose another export name",
            output.display()
        );
    }
    if preset.is_container() && !args.replace {
        let legacy = legacy_container_output(&input, preset);
        if legacy != output && legacy.is_file() {
            bail!(
                "{} already exists under the old name; delete it or pass --replace to create {}",
                legacy.display(),
                output.display()
            );
        }
    }
    if let Some(parent) = output.parent() {
        if !parent.as_os_str().is_empty() && !parent.is_dir() {
            bail!("the export folder does not exist: {}", parent.display());
        }
    }
    if export_job_count(paths) >= 2 {
        bail!("two exports are already running; wait for one to finish");
    }

    let id = saves::create_export(paths, &input, &output, preset.key(), paths::now_secs())?;
    if args.detach {
        let pid = match spawn_export(
            paths,
            &input,
            &project_path,
            preset,
            &output,
            &id,
            args.replace,
        ) {
            Ok(pid) => pid,
            Err(err) => {
                saves::remove(paths, &id);
                return Err(err);
            }
        };
        saves::set_pid(paths, &id, pid);
        if args.json {
            println!(
                "{}",
                serde_json::to_string(&json!({
                    "job": id,
                    "preset": preset.key(),
                    "output": output.display().to_string(),
                }))?
            );
        } else {
            println!("Exporting {} (job {id})", preset.key());
        }
        return Ok(());
    }

    saves::set_pid(paths, &id, std::process::id());
    let mut project = project;
    let result = render_and_record(paths, &mut project, &project_path, &input, preset, &output);
    saves::remove(paths, &id);
    let (width, height) = result?;

    if args.json {
        println!(
            "{}",
            serde_json::to_string(&json!({
                "job": id,
                "preset": preset.key(),
                "output": output.display().to_string(),
                "width": width,
                "height": height,
            }))?
        );
    } else {
        println!("{}", output.display());
    }
    Ok(())
}

/// Render one detached export job. The job record is removed on both success
/// and failure so the panel never keeps a stale exporting row.
pub fn run_job(paths: &Paths, args: ExportJobArgs) -> Result<()> {
    let preset = Preset::parse(&args.preset)
        .with_context(|| format!("unknown export preset: {}", args.preset))?;
    if !args.source.is_file() {
        saves::remove(paths, &args.job);
        bail!("the take does not exist: {}", args.source.display());
    }
    if args.output == args.source {
        saves::remove(paths, &args.job);
        bail!("an export cannot overwrite the original take");
    }
    if let Err(err) = ensure_convertible(&args.source, preset) {
        saves::remove(paths, &args.job);
        return Err(err);
    }
    if args.output.exists() && !args.replace {
        saves::remove(paths, &args.job);
        bail!(
            "{} already exists; pass --replace to replace it",
            args.output.display()
        );
    }
    if args.output.exists() && variant_of_take(&args.output).is_none() {
        saves::remove(paths, &args.job);
        bail!(
            "{} is a source take; choose another export name",
            args.output.display()
        );
    }
    let (mut project, project_path) = load_project(&args.source, args.project.as_deref())?;
    let result = render_and_record(
        paths,
        &mut project,
        &project_path,
        &args.source,
        preset,
        &args.output,
    );
    saves::remove(paths, &args.job);
    let _ = result?;
    println!("{}", args.output.display());
    Ok(())
}

fn render_and_record(
    paths: &Paths,
    project: &mut Project,
    project_path: &Path,
    input: &Path,
    preset: Preset,
    output: &Path,
) -> Result<(u32, u32)> {
    let (width, height) = render_export(paths, project, input, preset, output)?;
    project.canvas.enabled |= preset.uses_canvas();
    record_export(
        paths,
        project,
        project_path,
        input,
        Variant {
            preset,
            output,
            width,
            height,
        },
    );
    // Make or refresh the cover before the job record clears, so the finished
    // row lands with a real frame instead of the placeholder. A failure is
    // harmless: `reel thumbnails` will retry when history next opens.
    let preview = paths.preview_path(output);
    let _ = fs::remove_file(&preview);
    if !finalize::make_preview(output, &preview, 0.2) {
        paths::log(paths, &format!("export: no cover for {}", output.display()));
    }
    Ok((width, height))
}

fn export_job_count(paths: &Paths) -> usize {
    saves::list(paths)
        .iter()
        .filter(|job| job.get("kind").and_then(Value::as_str) == Some("export"))
        .count()
}

fn ensure_convertible(input: &Path, target: Preset) -> Result<()> {
    let source_container = container_of(input);
    if variant_of_take(input).is_some() {
        let allowed = match source_container {
            Some("mp4") => matches!(target, Preset::Mkv | Preset::Gif),
            Some("mkv") => matches!(target, Preset::Mp4 | Preset::Gif),
            Some("gif") => matches!(target, Preset::Mp4 | Preset::Mkv),
            _ => false,
        };
        if allowed {
            return Ok(());
        }
        let alternatives = match source_container {
            Some("mp4") => "MKV or GIF",
            Some("mkv") => "MP4 or GIF",
            Some("gif") => "MP4 or MKV",
            _ => "the other container or GIF",
        };
        if target.uses_canvas() {
            bail!(
                "{} is already an export; re-canvasing it would add a second frame — convert it to {} instead",
                input.display(),
                alternatives
            );
        }
        bail!(
            "{} is already an {} export; convert it to {} instead",
            input.display(),
            source_container.unwrap_or("unknown"),
            alternatives
        );
    }

    if target.is_container() && Some(target.extension()) == source_container {
        let other = if target == Preset::Mp4 { "MKV" } else { "MP4" };
        bail!(
            "{} is already an {} take; export {} instead",
            input.display(),
            target.extension().to_uppercase(),
            other
        );
    }
    Ok(())
}

/// Whether another detached export already targets this output. Two jobs for
/// the same path would race to replace the same `.part` file.
fn running_export_for(paths: &Paths, output: &Path) -> bool {
    let target = fs::canonicalize(output).ok();
    saves::list(paths).iter().any(|job| {
        if job.get("kind").and_then(Value::as_str) != Some("export") {
            return false;
        }
        let Some(raw) = job.get("output").and_then(Value::as_str) else {
            return false;
        };
        let candidate = Path::new(raw);
        if candidate == output {
            return true;
        }
        match (target.as_ref(), fs::canonicalize(candidate).ok()) {
            (Some(target), Some(candidate)) => &candidate == target,
            _ => false,
        }
    })
}

fn spawn_export(
    paths: &Paths,
    source: &Path,
    project_path: &Path,
    preset: Preset,
    output: &Path,
    job: &str,
    replace: bool,
) -> Result<u32> {
    let exe = std::env::current_exe()?;
    let log = OpenOptions::new()
        .create(true)
        .append(true)
        .open(&paths.log)?;
    let err = log.try_clone()?;
    let mut command = Command::new(exe);
    command
        .arg("__export")
        .arg("--source")
        .arg(source)
        .arg("--preset")
        .arg(preset.key())
        .arg("--output")
        .arg(output)
        .arg("--job")
        .arg(job);
    if replace {
        command.arg("--replace");
    }
    if project_path.is_file() {
        command.arg("--project").arg(project_path);
    }
    let child = command
        .stdin(Stdio::null())
        .stdout(Stdio::from(log))
        .stderr(Stdio::from(err))
        .spawn()?;
    Ok(child.id())
}

fn resolve(args: &ExportArgs) -> Result<(Project, PathBuf, PathBuf)> {
    if let Some(project_path) = &args.project {
        let project = Project::load(project_path)?;
        let input = project.take_path(project_path);
        if !input.is_file() {
            bail!(
                "the take for this project is missing at {}",
                input.display()
            );
        }
        return Ok((project, project_path.clone(), input));
    }

    let Some(take) = &args.take else {
        bail!("give a take to export, or pass --project");
    };
    if !take.is_file() {
        bail!("the take does not exist: {}", take.display());
    }
    let (project, project_path) = load_project(take, None)?;
    Ok((project, project_path, take.clone()))
}

/// Load the sidecar project, an explicit project, or a probed default. A take
/// without pointer telemetry has no sidecar; it can still be exported.
fn load_project(source: &Path, explicit: Option<&Path>) -> Result<(Project, PathBuf)> {
    if let Some(path) = explicit {
        if path.is_file() {
            return Ok((Project::load(path)?, path.to_path_buf()));
        }
    }
    let sidecar = project::project_path(source);
    if sidecar.is_file() {
        return Ok((Project::load(&sidecar)?, sidecar));
    }
    let (width, height, fps, duration) = probe(source)?;
    let mut project = Project::for_take(source, width, height, fps, duration);
    project.normalize();
    Ok((project, sidecar))
}

fn probe(take: &Path) -> Result<(u32, u32, f64, f64)> {
    let output = util::run_stdout_within(
        "ffprobe",
        &[
            "-v",
            "error",
            "-select_streams",
            "v:0",
            "-show_entries",
            "stream=width,height,r_frame_rate:format=duration",
            "-of",
            "json",
            &take.display().to_string(),
        ],
        Duration::from_secs(20),
    )
    .context("ffprobe is needed to export a take without a project")?;
    let value: Value = serde_json::from_str(&output)?;
    let stream = &value["streams"][0];
    let width = stream["width"].as_u64().unwrap_or(0) as u32;
    let height = stream["height"].as_u64().unwrap_or(0) as u32;
    if width == 0 || height == 0 {
        bail!("the take has no video dimensions: {}", take.display());
    }
    let fps = stream["r_frame_rate"]
        .as_str()
        .map(parse_rate)
        .filter(|value| value.is_finite() && *value > 0.0)
        .unwrap_or(60.0);
    let duration = value["format"]["duration"]
        .as_str()
        .and_then(|value| value.parse::<f64>().ok())
        .unwrap_or(0.0);
    Ok((width, height, fps, duration))
}

fn parse_rate(value: &str) -> f64 {
    let Some((num, den)) = value.split_once('/') else {
        return value.parse().unwrap_or(0.0);
    };
    let num = num.parse::<f64>().unwrap_or(0.0);
    let den = den.parse::<f64>().unwrap_or(1.0);
    if den == 0.0 {
        0.0
    } else {
        num / den
    }
}

pub(crate) fn default_output(take: &Path, preset: Preset) -> PathBuf {
    let parent = take.parent().unwrap_or_else(|| Path::new(""));
    if preset.is_container() {
        let source_ext = take
            .extension()
            .map(|ext| ext.to_string_lossy().to_ascii_lowercase())
            .unwrap_or_default();
        if source_ext == "gif" {
            // A GIF has no mp4/mkv marker to remove; keep its name and append
            // the target so it cannot collide with the take's own container.
            let name = take
                .file_name()
                .map(|name| name.to_string_lossy().to_string())
                .unwrap_or_else(|| "take".into());
            return parent.join(format!("{name}.{}", preset.extension()));
        }
        let stem = take
            .file_stem()
            .map(|stem| stem.to_string_lossy().to_string())
            .unwrap_or_else(|| "take".into());
        // Old append names (`take.mp4.mkv`) and natural names both reduce to
        // the same base before the target container is added.
        let stem_path = Path::new(&stem);
        let base = match stem_path
            .extension()
            .map(|ext| ext.to_string_lossy().to_ascii_lowercase())
            .as_deref()
        {
            Some("mp4" | "mkv" | "gif") => stem_path
                .file_stem()
                .map(|base| base.to_string_lossy().to_string())
                .unwrap_or_else(|| stem.clone()),
            _ => stem,
        };
        return parent.join(format!("{base}.{}", preset.extension()));
    }
    let mut stem = take
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_else(|| "take".into());
    // A GIF's stem drops the .gif, which would make `take.gif -> take.web.mp4`
    // collide with the source take's Web export. Keep the marker.
    if take
        .extension()
        .map(|ext| ext.to_string_lossy().eq_ignore_ascii_case("gif"))
        .unwrap_or(false)
    {
        stem.push_str(".gif");
    }
    if preset == Preset::Gif {
        parent.join(format!("{stem}.gif"))
    } else {
        parent.join(format!("{stem}.{}.mp4", preset.key()))
    }
}

/// The append name used before container changes replaced the source suffix.
/// Kept so an existing `take.mp4.mkv` still satisfies the MKV preset.
pub(crate) fn legacy_container_output(take: &Path, preset: Preset) -> PathBuf {
    let parent = take.parent().unwrap_or_else(|| Path::new(""));
    let name = take
        .file_name()
        .map(|name| name.to_string_lossy().to_string())
        .unwrap_or_else(|| "take".into());
    parent.join(format!("{name}.{}", preset.extension()))
}

struct Variant<'a> {
    preset: Preset,
    output: &'a Path,
    width: u32,
    height: u32,
}

fn record_export(
    paths: &Paths,
    project: &mut Project,
    project_path: &Path,
    input: &Path,
    variant: Variant<'_>,
) {
    let path = export_path_field(input, variant.output);
    project
        .exports
        .retain(|entry| entry.preset != variant.preset.key());
    project.exports.push(Export {
        preset: variant.preset.key().into(),
        aspect: if variant.preset.is_container() || variant.preset == Preset::Gif {
            aspect_label(project.source.width, project.source.height)
        } else {
            variant.preset.aspect().into()
        },
        width: variant.width,
        height: variant.height,
        path,
        created_at: project::iso8601_now(),
        extra: Map::new(),
    });
    project.normalize();
    if let Some(parent) = project_path.parent() {
        if !parent.exists() {
            if let Err(err) = fs::create_dir_all(parent) {
                paths::log(
                    paths,
                    &format!("export: cannot create {}: {err}", parent.display()),
                );
                return;
            }
            let _ = fs::set_permissions(parent, fs::Permissions::from_mode(0o700));
        }
    }
    if let Err(err) = Project::save(project_path, project) {
        paths::log(
            paths,
            &format!(
                "export: cannot record {} in {}: {err}",
                variant.preset.key(),
                project_path.display()
            ),
        );
    }
}

/// The encoded size as a reduced aspect label. GIF keeps the take's shape, so
/// it cannot use a fixed preset string.
fn aspect_label(width: u32, height: u32) -> String {
    fn gcd(mut a: u32, mut b: u32) -> u32 {
        while b != 0 {
            let next = a % b;
            a = b;
            b = next;
        }
        a.max(1)
    }
    if width == 0 || height == 0 {
        return "16:9".into();
    }
    let divisor = gcd(width, height);
    format!("{}:{}", width / divisor, height / divisor)
}

fn export_path_field(input: &Path, output: &Path) -> String {
    if output.parent() == input.parent() {
        output
            .file_name()
            .map(|name| name.to_string_lossy().to_string())
            .unwrap_or_else(|| output.display().to_string())
    } else {
        output.display().to_string()
    }
}

/// Render the take into `output`. Returns the actual encoded size, which can be
/// smaller than the preset when a plain scale refuses to upscale.
pub fn render_export(
    paths: &Paths,
    project: &Project,
    input: &Path,
    preset: Preset,
    output: &Path,
) -> Result<(u32, u32)> {
    if !input.is_file() {
        bail!("recording is missing at {}", input.display());
    }
    let source_w = project.source.width;
    let source_h = project.source.height;
    if source_w == 0 || source_h == 0 {
        bail!("the project has no source width and height");
    }
    let fps = if project.source.fps.is_finite() && project.source.fps > 0.0 {
        project.source.fps
    } else {
        60.0
    };
    let duration = if project.source.duration.is_finite() && project.source.duration > 0.0 {
        project.source.duration
    } else {
        util::duration_of(input)
    };
    if duration <= 0.0 {
        bail!("the take has no duration");
    }

    let pass = render::source_pass(paths, project, source_w, source_h, fps)?;
    let mut canvas = project.canvas.clone();
    canvas.enabled = preset.uses_canvas();
    let use_canvas = canvas.enabled;
    let canvas_plan = if use_canvas {
        Some(plan(source_w, source_h, preset, &canvas))
    } else {
        None
    };
    let (plain_w, plain_h) = plain_size(source_w, source_h, preset);
    let (out_w, out_h) = canvas_plan
        .map(|plan| (plan.canvas_w, plan.canvas_h))
        .unwrap_or((plain_w, plain_h));

    let masks = if use_canvas {
        ensure_masks(paths, &canvas, *canvas_plan.as_ref().expect("canvas plan"))
    } else {
        Ok((None, None))
    };
    let (mask, shadow) = match masks {
        Ok(value) => value,
        Err(err) => {
            paths::log(paths, &format!("export: canvas mask skipped: {err:#}"));
            (None, None)
        }
    };

    // The work file must carry the output container, not the take's. A GIF
    // export from an MP4 take would otherwise be muxed as MP4.
    let work = finalize::work_path(output, output);
    let mut args: Vec<String> = vec!["-y".into(), "-i".into(), input.display().to_string()];
    let mut inputs = 1usize;

    let background_image = if use_canvas {
        background_image(&canvas, input)
    } else {
        None
    };
    let background_input = if let Some(path) = &background_image {
        args.extend([
            "-loop".into(),
            "1".into(),
            "-framerate".into(),
            format!("{fps:.3}"),
            "-i".into(),
            path.display().to_string(),
        ]);
        let index = inputs;
        inputs += 1;
        Some(index)
    } else {
        None
    };
    let mask_input = if let Some(path) = &mask {
        args.extend([
            "-loop".into(),
            "1".into(),
            "-framerate".into(),
            format!("{fps:.3}"),
            "-i".into(),
            path.display().to_string(),
        ]);
        let index = inputs;
        inputs += 1;
        Some(index)
    } else {
        None
    };
    let shadow_input = if let Some(path) = &shadow {
        args.extend([
            "-loop".into(),
            "1".into(),
            "-framerate".into(),
            format!("{fps:.3}"),
            "-i".into(),
            path.display().to_string(),
        ]);
        Some(inputs)
    } else {
        None
    };

    let source = pass
        .combined()
        .map(|graph| format!("[0:v]{graph}"))
        .unwrap_or_else(|| "[0:v]".into());
    let mut chains: Vec<String> = Vec::new();
    let mut canvas_out = "out".to_string();

    if let Some(plan) = canvas_plan {
        chains.push(format!(
            "{source}scale={}:{}:flags=lanczos,format=rgba[fg]",
            plan.fit_w, plan.fit_h
        ));

        if let Some(index) = mask_input {
            chains.push(format!("[{index}:v]format=gray[roundmask]"));
            chains.push("[fg][roundmask]alphamerge[rounded]".into());
        } else {
            chains.push("[fg]null[rounded]".into());
        }

        let background = background_hex(&canvas);
        if let Some(index) = background_input {
            chains.push(format!(
                "[{index}:v]scale={}:{}:force_original_aspect_ratio=increase,crop={}:{},setsar=1[bg]",
                plan.canvas_w, plan.canvas_h, plan.canvas_w, plan.canvas_h
            ));
        } else {
            chains.push(format!(
                "color=c=0x{}:s={}x{}:r={fps:.3}:d={duration:.3}[bg]",
                background.trim_start_matches('#'),
                plan.canvas_w,
                plan.canvas_h
            ));
        }

        let shadow_style = shadow_metrics(&canvas.shadow);
        if let (Some(index), Some((blur, dy))) = (shadow_input, shadow_style) {
            let pad = blur + dy;
            // `alphamerge` takes its alpha from the mask, so the shadow's
            // opacity has to live in the mask itself. `color@0.35` drops its
            // alpha on a yuv frame and would paint an opaque black slab.
            chains.push(format!("[{index}:v]format=gray,lut='val*0.35'[shadowmask]"));
            chains.push(format!(
                "color=c=black:s={}x{}:r={fps:.3}:d={duration:.3}[shadowcolor]",
                plan.fit_w + pad * 2,
                plan.fit_h + pad * 2
            ));
            chains.push("[shadowcolor][shadowmask]alphamerge[shadow]".into());
            chains.push(format!(
                "[bg][shadow]overlay=x={}:y={}:shortest=1[base]",
                plan.x as i64 - pad as i64,
                plan.y as i64 + dy as i64 - pad as i64
            ));
        } else {
            chains.push("[bg]null[base]".into());
        }

        chains.push(format!(
            "[base][rounded]overlay=x={}:y={}:shortest=1,format=yuv420p[{canvas_out}]",
            plan.x, plan.y
        ));
    } else {
        chains.push(format!(
            "{source}scale={plain_w}:{plain_h}:flags=lanczos,setsar=1,format=yuv420p[{canvas_out}]"
        ));
    }

    if preset == Preset::Gif {
        // The take was already scaled to the 720 long edge by `plain_size`.
        chains.push(format!("[{canvas_out}]fps=15,split[gif_a][gif_b]"));
        chains.push("[gif_a]palettegen[palette]".into());
        chains.push("[gif_b][palette]paletteuse[gif]".into());
        canvas_out = "gif".into();
    }

    let filter = chains.join(";");
    args.extend(["-filter_complex".into(), filter]);
    args.extend(["-map".into(), format!("[{canvas_out}]")]);
    if preset == Preset::Gif {
        args.push("-an".into());
        args.extend(["-loop".into(), "0".into(), "-c:v".into(), "gif".into()]);
    } else {
        args.extend(["-map".into(), "0:a?".into()]);
        args.extend(["-c:a".into(), "aac".into(), "-b:a".into(), "192k".into()]);
        if preset.extension() == "mp4" {
            args.extend(["-movflags".into(), "+faststart".into()]);
        }
        args.extend([
            "-c:v".into(),
            "libx264".into(),
            "-preset".into(),
            "veryfast".into(),
            "-crf".into(),
            preset.crf().into(),
            "-pix_fmt".into(),
            "yuv420p".into(),
        ]);
    }
    args.extend([
        "-t".into(),
        format!("{duration:.3}"),
        work.display().to_string(),
    ]);

    let ok = finalize::run_ffmpeg(paths, &args);
    pass.cleanup();
    if !ok || !finalize::valid_video(&work) {
        paths::remove_quiet(&work);
        bail!("the export pass failed");
    }
    fs::rename(&work, output)
        .with_context(|| format!("cannot move the export to {}", output.display()))?;
    Ok((out_w, out_h))
}

fn background_hex(canvas: &Canvas) -> String {
    let value = canvas.background.trim();
    if value == "theme" {
        effects::theme_color("background", "#1e1e2e")
    } else {
        effects::valid_color(value).unwrap_or_else(|| "#1e1e2e".into())
    }
}

/// A canvas image is relative to the take unless absolute. A missing image is
/// not an error: the export falls back to the theme color.
fn background_image(canvas: &Canvas, take: &Path) -> Option<PathBuf> {
    let raw = canvas.image.trim();
    if raw.is_empty() {
        return None;
    }
    let path = PathBuf::from(raw);
    let path = if path.is_absolute() {
        path
    } else {
        take.parent().unwrap_or_else(|| Path::new("")).join(path)
    };
    path.is_file().then_some(path)
}

/// The blur radius and downward offset of the shadow, in output pixels.
fn shadow_metrics(style: &str) -> Option<(u32, u32)> {
    match style.trim().to_ascii_lowercase().as_str() {
        "small" => Some((8, 6)),
        "large" => Some((28, 16)),
        "none" => None,
        _ => Some((16, 10)),
    }
}

fn ensure_masks(
    paths: &Paths,
    canvas: &Canvas,
    plan: CanvasPlan,
) -> Result<(Option<PathBuf>, Option<PathBuf>)> {
    let Some((blur, dy)) = shadow_metrics(&canvas.shadow) else {
        return ensure_mask(paths, plan.radius, plan.fit_w, plan.fit_h).map(|mask| (mask, None));
    };
    let mask = ensure_mask(paths, plan.radius, plan.fit_w, plan.fit_h)?;
    let Some(mask_path) = &mask else {
        return Ok((None, None));
    };
    let shadow = shadow_path(paths, plan.fit_w, plan.fit_h, plan.radius, blur, blur + dy);
    let pad = blur + dy;
    if !shadow.is_file() {
        let args = vec![
            "-y".into(),
            "-i".into(),
            mask_path.display().to_string(),
            "-vf".into(),
            format!("pad=iw+2*{pad}:ih+2*{pad}:{pad}:{pad}:color=black,boxblur={blur}:2"),
            "-frames:v".into(),
            "1".into(),
            shadow.display().to_string(),
        ];
        if !finalize::run_ffmpeg(paths, &args) {
            paths::log(paths, "export: shadow mask could not be generated");
            return Ok((mask, None));
        }
        set_owner_only(&shadow);
    }
    Ok((mask, Some(shadow)))
}

fn ensure_mask(paths: &Paths, radius: u32, width: u32, height: u32) -> Result<Option<PathBuf>> {
    if radius == 0 {
        return Ok(None);
    }
    let path = mask_path(paths, width, height, radius);
    if path.is_file() {
        return Ok(Some(path));
    }
    let dir = path.parent().expect("mask path has a parent");
    fs::create_dir_all(dir).with_context(|| format!("cannot create {}", dir.display()))?;
    let _ = fs::set_permissions(dir, fs::Permissions::from_mode(0o700));
    let expression = format!(
        "format=gray,geq=lum='255*if(lte(hypot(max({radius}-X,0)+max(X-({width}-1-{radius}),0),max({radius}-Y,0)+max(Y-({height}-1-{radius}),0)),{radius}),1,0)'"
    );
    let args = vec![
        "-y".into(),
        "-f".into(),
        "lavfi".into(),
        "-i".into(),
        format!("color=c=black:s={width}x{height}:r=1"),
        "-vf".into(),
        expression,
        "-frames:v".into(),
        "1".into(),
        path.display().to_string(),
    ];
    if !finalize::run_ffmpeg(paths, &args) {
        bail!("the rounded mask could not be generated");
    }
    set_owner_only(&path);
    Ok(Some(path))
}

fn mask_path(paths: &Paths, width: u32, height: u32, radius: u32) -> PathBuf {
    paths
        .runtime
        .join("masks")
        .join(format!("{width}x{height}-r{radius}.png"))
}

fn shadow_path(
    paths: &Paths,
    width: u32,
    height: u32,
    radius: u32,
    blur: u32,
    pad: u32,
) -> PathBuf {
    paths.runtime.join("masks").join(format!(
        "{width}x{height}-r{radius}-shadow{blur}-p{pad}.png"
    ))
}

fn set_owner_only(path: &Path) {
    let _ = fs::set_permissions(path, fs::Permissions::from_mode(0o600));
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn presets_parse_and_map_to_their_sizes() {
        assert_eq!(Preset::parse(" Vertical "), Some(Preset::Vertical));
        assert_eq!(Preset::parse("gif"), Some(Preset::Gif));
        assert_eq!(Preset::parse("mp4"), Some(Preset::Mp4));
        assert_eq!(Preset::parse("mkv"), Some(Preset::Mkv));
        assert_eq!(Preset::parse("wide"), None);
        assert_eq!(Preset::parse("web"), None);
        assert_eq!(Preset::parse("cinema"), None);
        assert_eq!(Preset::ALL.len(), 6);
        assert_eq!(Preset::Vertical.dimensions(), (1080, 1920));
        assert_eq!(Preset::Square.dimensions(), (1080, 1080));
        assert_eq!(Preset::Portrait.dimensions(), (1080, 1350));
        assert_eq!(Preset::Wide.aspect(), "16:9");
        assert_eq!(Preset::Mp4.aspect(), "source");
        assert_eq!(Preset::Mkv.aspect(), "source");
        assert!(Preset::Mp4.is_container());
        assert!(Preset::Mkv.is_container());
        assert_eq!(Preset::Mp4.extension(), "mp4");
        assert_eq!(Preset::Mkv.extension(), "mkv");
        assert_eq!(Preset::Gif.extension(), "gif");
        assert!(!Preset::Web.uses_canvas());
        assert!(!Preset::Gif.uses_canvas());
        assert_eq!(Preset::Wide.crf(), "20");
        assert_eq!(Preset::Mkv.crf(), "20");
        assert_eq!(Preset::Web.crf(), "23");
    }

    #[test]
    fn a_landscape_take_is_centred_on_a_vertical_canvas() {
        let canvas = Canvas::default();
        let pad = padding_px(&canvas, 1080, 1920);
        let plan = plan(2560, 1440, Preset::Vertical, &canvas);
        assert_eq!(plan.canvas_w, 1080);
        assert_eq!(plan.canvas_h, 1920);
        assert_eq!(plan.fit_w % 2, 0);
        assert_eq!(plan.fit_h % 2, 0);
        assert!(plan.fit_w <= 1080 - 2 * pad);
        assert_eq!(plan.x, (1080 - plan.fit_w) / 2);
        assert_eq!(plan.y, (1920 - plan.fit_h) / 2);
        assert_eq!(plan.radius, 24);
    }

    #[test]
    fn a_vertical_take_fills_the_padded_height() {
        let canvas = Canvas::default();
        let pad = padding_px(&canvas, 1080, 1920);
        let plan = plan(1080, 1920, Preset::Vertical, &canvas);
        assert_eq!(plan.fit_w, 1080 - 2 * pad);
        assert_eq!(plan.x, pad);
        assert_eq!(plan.radius, 24);
    }

    #[test]
    fn plain_presets_never_upscale() {
        assert_eq!(plain_size(1280, 720, Preset::Wide), (1280, 720));
        assert_eq!(plain_size(2560, 1440, Preset::Wide), (1920, 1080));
        assert_eq!(plain_size(3840, 2160, Preset::Web), (1920, 1080));
    }

    #[test]
    fn gif_keeps_the_take_aspect_and_caps_the_long_edge() {
        assert_eq!(plain_size(1280, 720, Preset::Gif), (720, 406));
        assert_eq!(plain_size(1080, 1920, Preset::Gif), (406, 720));
        assert_eq!(plain_size(640, 360, Preset::Gif), (640, 360));
        assert_eq!(aspect_label(720, 406), "360:203");
        assert_eq!(aspect_label(1080, 1920), "9:16");
    }

    #[test]
    fn container_changes_keep_the_source_size() {
        assert_eq!(plain_size(2880, 1620, Preset::Mkv), (2880, 1620));
        assert_eq!(plain_size(1080, 1920, Preset::Mkv), (1080, 1920));
        assert_eq!(plain_size(3840, 2160, Preset::Mp4), (3840, 2160));
    }

    #[test]
    fn padding_understands_names_and_percentages() {
        let none = Canvas {
            padding: "none".into(),
            ..Canvas::default()
        };
        let ten = Canvas {
            padding: "10%".into(),
            ..Canvas::default()
        };
        let eight = Canvas {
            padding: "8".into(),
            ..Canvas::default()
        };
        assert_eq!(padding_px(&none, 1000, 1000), 0);
        assert_eq!(padding_px(&ten, 1000, 1000), 100);
        assert_eq!(padding_px(&eight, 1000, 1000), 80);
    }

    #[test]
    fn export_variants_are_recognised_by_their_suffix() {
        assert_eq!(
            variant_of(Path::new("/videos/reel.vertical.mp4")),
            Some(Preset::Vertical)
        );
        assert_eq!(
            variant_of(Path::new("/videos/reel.vertical.vertical.mp4")),
            Some(Preset::Vertical)
        );
        assert_eq!(
            variant_of(Path::new("/videos/reel.vertical.mkv")),
            Some(Preset::Vertical)
        );
        assert_eq!(
            variant_of(Path::new("/videos/reel.web.mp4")),
            Some(Preset::Web)
        );
        assert_eq!(variant_of(Path::new("/videos/reel.gif")), Some(Preset::Gif));
        assert_eq!(
            variant_of(Path::new("/videos/reel.mp4.mkv")),
            Some(Preset::Mkv)
        );
        assert_eq!(
            variant_of(Path::new("/videos/reel.mkv.mp4")),
            Some(Preset::Mp4)
        );
        assert_eq!(
            variant_of(Path::new("/videos/reel.vertical.mp4.mkv")),
            Some(Preset::Mkv)
        );
        assert_eq!(variant_of(Path::new("/videos/reel.mp4")), None);
        assert_eq!(variant_of(Path::new("/videos/reel.mkv")), None);
    }

    #[test]
    fn exports_only_convert_to_the_other_container_or_gif() {
        assert!(ensure_convertible(Path::new("/videos/reel.mp4"), Preset::Mkv).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.mp4"), Preset::Mp4).is_err());
        assert!(ensure_convertible(Path::new("/videos/reel.mkv"), Preset::Mp4).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.mkv"), Preset::Mkv).is_err());
        assert!(ensure_convertible(Path::new("/videos/reel.mp4"), Preset::Gif).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.mp4"), Preset::Vertical).is_ok());

        assert!(ensure_convertible(Path::new("/videos/reel.vertical.mp4"), Preset::Mkv).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.vertical.mp4"), Preset::Gif).is_ok());
        assert!(
            ensure_convertible(Path::new("/videos/reel.vertical.mp4"), Preset::Vertical).is_err()
        );
        assert!(
            ensure_convertible(Path::new("/videos/reel.vertical.mp4"), Preset::Square).is_err()
        );
        assert!(ensure_convertible(Path::new("/videos/reel.vertical.mp4"), Preset::Mp4).is_err());
        assert!(ensure_convertible(Path::new("/videos/reel.vertical.mkv"), Preset::Mp4).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.vertical.mkv"), Preset::Mkv).is_err());
        assert!(ensure_convertible(Path::new("/videos/reel.mkv.mp4"), Preset::Mkv).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.mkv.mp4"), Preset::Mp4).is_err());
        assert!(ensure_convertible(Path::new("/videos/reel.gif"), Preset::Mp4).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.gif"), Preset::Mkv).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.gif"), Preset::Gif).is_err());
        assert!(ensure_convertible(Path::new("/videos/reel.web.mp4"), Preset::Mkv).is_ok());
        assert!(ensure_convertible(Path::new("/videos/reel.web.mp4"), Preset::Web).is_err());
    }

    #[test]
    fn a_gif_input_keeps_its_marker_in_derived_outputs() {
        assert_eq!(
            default_output(Path::new("/videos/reel.mp4"), Preset::Gif),
            PathBuf::from("/videos/reel.gif")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.gif"), Preset::Mp4),
            PathBuf::from("/videos/reel.gif.mp4")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.gif"), Preset::Mkv),
            PathBuf::from("/videos/reel.gif.mkv")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.vertical.mp4"), Preset::Gif),
            PathBuf::from("/videos/reel.vertical.gif")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.vertical.mp4"), Preset::Mkv),
            PathBuf::from("/videos/reel.vertical.mkv")
        );
    }

    #[test]
    fn container_outputs_replace_the_container_in_the_name() {
        assert_eq!(
            default_output(Path::new("/videos/reel.mp4"), Preset::Mkv),
            PathBuf::from("/videos/reel.mkv")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.mkv"), Preset::Mp4),
            PathBuf::from("/videos/reel.mp4")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.vertical.mp4"), Preset::Mkv),
            PathBuf::from("/videos/reel.vertical.mkv")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.mp4.mkv"), Preset::Mp4),
            PathBuf::from("/videos/reel.mp4")
        );
        assert_eq!(
            default_output(Path::new("/videos/reel.gif"), Preset::Mp4),
            PathBuf::from("/videos/reel.gif.mp4")
        );
    }

    #[test]
    fn a_container_pair_uses_the_project_sidecar_to_find_the_source() {
        let root = std::env::temp_dir().join(format!(
            "reel-container-pair-{}-{}",
            std::process::id(),
            project::iso8601_now()
        ));
        let _ = fs::remove_dir_all(&root);
        fs::create_dir_all(root.join(".reel")).unwrap();
        let source = root.join("reel.mp4");
        let converted = root.join("reel.mkv");
        fs::write(&source, b"mp4").unwrap();
        fs::write(&converted, b"mkv").unwrap();
        let project = Project {
            take: "../reel.mp4".into(),
            ..Project::default()
        };
        Project::save(&project::project_path(&source), &project).unwrap();

        assert_eq!(variant_of_take(&source), None);
        assert_eq!(variant_of_take(&converted), Some(Preset::Mkv));
        let _ = fs::remove_dir_all(root);
    }
}
