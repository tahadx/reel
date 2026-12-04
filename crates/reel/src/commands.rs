use crate::config;
use crate::export;
use crate::paths::{self, Paths};
use crate::project;
use crate::state;
use crate::util;
use crate::webcam;
use anyhow::{Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::json;
use serde_json::Value;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, UNIX_EPOCH};

const PLUGIN_ID: &str = "io.github.tahadx.reel";

/// The largest recent list the panel can request. The service asks for 20; the
/// cap keeps a bad `--limit` from producing an unbounded JSON document for the
/// shell process.
pub const MAX_RECENT_TAKES: usize = 100;

/// How long a checked result is trusted. The shell asks once an hour; a restart
/// inside that window reads the cache instead of fetching again.
const UPDATE_CHECK_TTL: i64 = 3600;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
struct UpdateReport {
    current: String,
    latest: String,
    available: bool,
    behind: u64,
    checked_at: i64,
    error: String,
}

fn installed_plugin_dir() -> PathBuf {
    let home = std::env::var_os("HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("."));
    let config_home = std::env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| home.join(".config"));
    config_home.join("omarchy/plugins").join(PLUGIN_ID)
}

fn update_cache_is_fresh(report: &UpdateReport, current: &str, now: i64) -> bool {
    report.current == current && now.saturating_sub(report.checked_at) < UPDATE_CHECK_TTL
}

fn read_update_cache(paths: &Paths) -> Option<UpdateReport> {
    let text = fs::read_to_string(&paths.update).ok()?;
    serde_json::from_str(&text).ok()
}

/// Git's remote-helper form (`https::https://…`, `ext::…`) passes the inner
/// address to a helper. The background check does not need that form, and
/// parsing the inner URL differently from git is how credentials slip through;
/// treat every helper-prefixed URL as unsafe.
fn helper_transport(url: &str) -> bool {
    let Some((prefix, _)) = url.split_once("::") else {
        return false;
    };
    !prefix.contains("://") && !prefix.contains('/') && !prefix.contains('@')
}

/// Credentials embedded in a remote URL are passed to `git-remote-https` in
/// its argv, where another local account can read them from the process list.
/// The background check refuses such a remote; secrets belong in a credential
/// helper. `git remote get-url` applies `url.*.insteadOf` rewrites, so this sees
/// the URL git would actually use.
fn credential_bearing_url(url: &str) -> bool {
    let url = url.trim();
    if helper_transport(url) {
        return true;
    }
    let Some((scheme, rest)) = url.split_once("://") else {
        // `git@host:path` is an SSH user name, not a secret.
        return false;
    };
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    let userinfo = authority.rsplit_once('@').map(|(user, _)| user);
    let scheme = scheme.to_ascii_lowercase();
    if matches!(scheme.as_str(), "http" | "https") {
        // A token can be the user name even without a colon.
        if userinfo.is_some_and(|user| !user.is_empty()) {
            return true;
        }
        // Query strings often carry access tokens; never hand one to git.
        if rest.contains('?') || rest.contains('#') {
            return true;
        }
    }
    // A password in an `ssh://` URL is exposed the same way.
    if userinfo.is_some_and(|user| user.contains(':')) {
        return true;
    }
    false
}

/// The effective fetch URLs after git's `insteadOf` rewrites. `None` means the
/// URL could not be inspected, which is treated as unsafe for a background
/// network operation.
fn fetch_urls(dir: &Path, timeout: Duration) -> Option<Vec<String>> {
    let dir_text = dir.display().to_string();
    let out = util::run_stdout_within(
        "git",
        &["-C", &dir_text, "remote", "get-url", "--all", "origin"],
        timeout,
    )?;
    let urls: Vec<String> = out
        .lines()
        .map(str::trim)
        .filter(|line| !line.is_empty())
        .map(str::to_string)
        .collect();
    (!urls.is_empty()).then_some(urls)
}

/// The short commit a revision points at. `HEAD` is the installed (or
/// development) checkout; `FETCH_HEAD` is the remote revision just fetched.
fn short_rev(dir: &Path, rev: &str) -> String {
    let dir_text = dir.display().to_string();
    util::run_stdout_within(
        "git",
        &["-C", &dir_text, "rev-parse", "--short", rev],
        Duration::from_secs(10),
    )
    .map(|out| out.trim().to_string())
    .unwrap_or_default()
}

/// The checked-out branch, or `HEAD` when the checkout is detached.
fn current_branch(dir: &Path) -> String {
    let dir_text = dir.display().to_string();
    util::run_stdout_within(
        "git",
        &["-C", &dir_text, "rev-parse", "--abbrev-ref", "HEAD"],
        Duration::from_secs(10),
    )
    .map(|out| out.trim().to_string())
    .unwrap_or_default()
}

/// Whether anything in the checkout differs from HEAD, including untracked
/// files. A switch stashes exactly this set before it moves the branch.
fn checkout_is_dirty(dir: &Path) -> bool {
    let dir_text = dir.display().to_string();
    util::run_stdout_within(
        "git",
        &["-C", &dir_text, "status", "--porcelain"],
        Duration::from_secs(10),
    )
    .map(|out| !out.trim().is_empty())
    .unwrap_or(true)
}

/// Commits that exist only in this checkout, not in origin/main. They are saved
/// on a backup branch before a local main is reset.
fn commits_ahead_of_origin_main(dir: &Path) -> u64 {
    let dir_text = dir.display().to_string();
    util::run_stdout_within(
        "git",
        &["-C", &dir_text, "rev-list", "--count", "origin/main..HEAD"],
        Duration::from_secs(10),
    )
    .and_then(|out| out.trim().parse::<u64>().ok())
    .unwrap_or(0)
}

/// Ask before rewriting the installed checkout. A non-interactive caller must
/// pass `--yes`; guessing would discard work.
fn confirm_switch(prompt: &str) -> Result<bool> {
    use std::io::{self, IsTerminal, Write};
    if !io::stdin().is_terminal() {
        anyhow::bail!(
            "Refusing to switch the plugin checkout without --yes when stdin is not a terminal."
        );
    }
    print!("{prompt} [y/N] ");
    io::stdout()
        .flush()
        .context("could not write the confirmation prompt")?;
    let mut answer = String::new();
    io::stdin()
        .read_line(&mut answer)
        .context("could not read the confirmation")?;
    Ok(matches!(answer.trim(), "y" | "Y" | "yes" | "Yes" | "YES"))
}

/// Move the installed plugin checkout to a local `main` that tracks
/// `origin/main`. Uncommitted changes are stashed, and commits that are not on
/// origin/main are kept on a backup branch when the current branch itself would
/// otherwise lose them.
fn switch_checkout_to_main(dir: &Path, branch: &str, origin_main: &str) -> Result<()> {
    let dir_text = dir.display().to_string();
    let head = short_rev(dir, "HEAD");
    if checkout_is_dirty(dir) {
        let label = format!("reel swap-main: {branch} at {head}");
        let status = Command::new("git")
            .args([
                "-C",
                &dir_text,
                "stash",
                "push",
                "--include-untracked",
                "-m",
                &label,
            ])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status()
            .context("could not save the local plugin changes in a git stash")?;
        if !status.success() {
            anyhow::bail!("could not save the local plugin changes in a git stash");
        }
        println!("  local changes saved in a git stash.");
    }

    if commits_ahead_of_origin_main(dir) > 0 && (branch == "main" || branch == "HEAD") {
        let backup = format!("reel-backup-{}", paths::now_millis());
        let status = Command::new("git")
            .args(["-C", &dir_text, "branch", &backup, "HEAD"])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status()
            .context("could not save the current commits as a backup branch")?;
        if !status.success() {
            anyhow::bail!("could not save the current commits as {backup}");
        }
        println!("  previous commits saved as branch {backup}.");
    }

    let status = Command::new("git")
        .args([
            "-C",
            &dir_text,
            "checkout",
            "-f",
            "-B",
            "main",
            "origin/main",
        ])
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .context("could not switch the plugin checkout to main")?;
    if !status.success() {
        anyhow::bail!("could not switch the plugin checkout to main");
    }
    let status = Command::new("git")
        .args([
            "-C",
            &dir_text,
            "branch",
            "--set-upstream-to=origin/main",
            "main",
        ])
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .context("could not make main track origin/main")?;
    if !status.success() {
        anyhow::bail!("could not make main track origin/main");
    }
    println!("  now on main at {origin_main}.");
    Ok(())
}

/// Fetch the remote revision and compare it with the checkout. The comparison
/// is the one `omarchy plugin update` uses: how many commits HEAD is behind the
/// fetched remote head. Failures become a report, not an error, so a background
/// check never interrupts the panel or the log.
fn fetch_update_report(dir: &Path, checked_at: i64) -> UpdateReport {
    let mut report = UpdateReport {
        current: short_rev(dir, "HEAD"),
        latest: String::new(),
        available: false,
        behind: 0,
        checked_at,
        error: String::new(),
    };

    if !dir.is_dir() {
        report.error = "Reel is not installed as an Omarchy plugin.".into();
        return report;
    }
    if !dir.join(".git").exists() {
        report.error = "This install is not a git checkout.".into();
        return report;
    }

    let Some(urls) = fetch_urls(dir, Duration::from_secs(10)) else {
        report.error = "The update check could not read this install's remote URL.".into();
        return report;
    };
    if urls.iter().any(|url| credential_bearing_url(url)) {
        report.error = "The update check is paused because this install's remote URL carries credentials. Move them to a git credential helper and remove them from the URL.".into();
        return report;
    }

    let dir_text = dir.display().to_string();
    let fetched = util::run_stdout_within_env(
        "git",
        &["-C", &dir_text, "fetch", "--quiet", "origin", "HEAD"],
        &[
            ("GIT_TERMINAL_PROMPT", "0"),
            ("GIT_SSH_COMMAND", "ssh -oBatchMode=yes"),
        ],
        Duration::from_secs(20),
    );
    if fetched.is_none() {
        report.error = "The remote could not be reached.".into();
        return report;
    }

    let behind = util::run_stdout_within(
        "git",
        &["-C", &dir_text, "rev-list", "--count", "HEAD..FETCH_HEAD"],
        Duration::from_secs(10),
    )
    .and_then(|out| out.trim().parse::<u64>().ok());
    let Some(behind) = behind else {
        report.error = "The remote revision could not be read.".into();
        return report;
    };

    report.behind = behind;
    report.available = behind > 0;
    if report.available {
        report.latest = short_rev(dir, "FETCH_HEAD");
    }
    report
}

/// Check whether newer commits are available. The hourly service call uses the
/// cached result inside the hour; `force` (the panel's manual check) always
/// contacts the remote. Prints JSON for the panel or one line for a terminal.
pub fn check_update(paths: &Paths, force: bool, as_json: bool) -> Result<()> {
    let now = paths::now_secs();
    let dir = installed_plugin_dir();
    let current = short_rev(&dir, "HEAD");
    let cached = read_update_cache(paths);
    let fresh = if force {
        None
    } else {
        cached.filter(|report| update_cache_is_fresh(report, &current, now))
    };

    let report = match fresh {
        Some(report) => report,
        None => {
            let report = fetch_update_report(&dir, now);
            if let Ok(body) = serde_json::to_string(&report) {
                let _ = paths::write_atomic(&paths.update, &body);
            }
            report
        }
    };

    if as_json {
        println!("{}", serde_json::to_string(&report)?);
        return Ok(());
    }

    if !report.error.is_empty() {
        println!("Could not check for updates: {}", report.error);
    } else if report.available {
        println!(
            "{} new commit{} available. Run `reel update`.",
            report.behind,
            if report.behind == 1 { "" } else { "s" }
        );
    } else {
        println!("Reel is up to date.");
    }
    Ok(())
}

/// Update the installed Omarchy plugin from its git origin, then run the
/// installer from the updated checkout. There are no release assets to
/// download: `omarchy plugin update` fetches the repository's latest commit.
/// The installer is matched to the engine it just fetched, and it restarts the
/// shell so the new QML is loaded. The installed plugin must be a git checkout,
/// like any Omarchy plugin; a copied development tree is refused by Omarchy's
/// updater instead of being updated behind its back.
pub fn update(paths: &Paths, binds: bool) -> Result<()> {
    state::reconcile(paths);
    match state::status(paths).as_str() {
        "idle" => {}
        "finalizing" => {
            anyhow::bail!("Reel is still finishing the last take. Try again in a moment.")
        }
        _ => anyhow::bail!("Stop the current take before updating Reel."),
    }
    if crate::saves::count(paths) > 0 {
        anyhow::bail!("Reel is still saving takes. Try again when they land.");
    }

    let plugin_dir = installed_plugin_dir();
    if !plugin_dir.is_dir() {
        anyhow::bail!(
            "Reel is not installed as an Omarchy plugin at {}",
            plugin_dir.display()
        );
    }
    if !util::have("omarchy") {
        anyhow::bail!("The omarchy command is not on PATH.");
    }

    println!("== Reel: update ==");
    println!("  updating {PLUGIN_ID}");
    let status = Command::new("omarchy")
        .args(["plugin", "update", PLUGIN_ID, "--yes"])
        .status()
        .context("could not run omarchy plugin update")?;
    if !status.success() {
        anyhow::bail!("omarchy plugin update failed for {PLUGIN_ID}");
    }

    let installer = plugin_dir.join("install.sh");
    if !installer.is_file() {
        anyhow::bail!(
            "the updated plugin has no installer at {}",
            installer.display()
        );
    }
    let mut command = Command::new("bash");
    command.arg(&installer);
    // Without --binds, leave the installer interactive. It only asks when the
    // shortcut block is missing; an existing block is left alone.
    if binds {
        command.arg("--yes");
    }
    let status = command
        .status()
        .context("could not run the updated Reel installer")?;
    if !status.success() {
        anyhow::bail!("the updated Reel installer failed");
    }
    // The cached check described the pre-update HEAD. Drop it so the next panel
    // look confirms the new commit without waiting for the hour.
    paths::remove_quiet(&paths.update);
    println!("Reel updated.");
    Ok(())
}

/// Switch a development install from a local branch to `main` tracking
/// `origin/main`, then reinstall it. This is the recovery path for a checkout
/// left on a development branch: Omarchy's updater only works on a clean git
/// checkout, so the branch has to be put back on the mainstream first.
pub fn swap_main(paths: &Paths, yes: bool, binds: bool) -> Result<()> {
    state::reconcile(paths);
    match state::status(paths).as_str() {
        "idle" => {}
        "finalizing" => {
            anyhow::bail!("Reel is still finishing the last take. Try again in a moment.")
        }
        _ => anyhow::bail!("Stop the current take before switching Reel to main."),
    }
    if crate::saves::count(paths) > 0 {
        anyhow::bail!("Reel is still saving takes. Try again when they land.");
    }

    let plugin_dir = installed_plugin_dir();
    if !plugin_dir.is_dir() {
        anyhow::bail!(
            "Reel is not installed as an Omarchy plugin at {}",
            plugin_dir.display()
        );
    }
    if !plugin_dir.join(".git").exists() {
        anyhow::bail!(
            "This install is not a git checkout. Reinstall Reel with `omarchy plugin add https://github.com/tahadx/reel.git --enable`."
        );
    }
    if !util::have("omarchy") {
        anyhow::bail!("The omarchy command is not on PATH.");
    }

    let dir_text = plugin_dir.display().to_string();
    let Some(urls) = fetch_urls(&plugin_dir, Duration::from_secs(10)) else {
        anyhow::bail!("The plugin checkout's remote URL could not be read.");
    };
    if urls.iter().any(|url| credential_bearing_url(url)) {
        anyhow::bail!(
            "The plugin checkout's remote URL carries credentials. Move them to a git credential helper and remove them from the URL."
        );
    }

    let fetched = util::run_stdout_within_env(
        "git",
        &["-C", &dir_text, "fetch", "--quiet", "origin", "main"],
        &[
            ("GIT_TERMINAL_PROMPT", "0"),
            ("GIT_SSH_COMMAND", "ssh -oBatchMode=yes"),
        ],
        Duration::from_secs(30),
    );
    if fetched.is_none() {
        anyhow::bail!("The plugin checkout's origin/main could not be fetched.");
    }
    let origin_main = short_rev(&plugin_dir, "origin/main");
    if origin_main.is_empty() {
        anyhow::bail!("The plugin checkout has no origin/main branch.");
    }

    let branch = current_branch(&plugin_dir);
    if branch.is_empty() {
        anyhow::bail!("The plugin checkout's current branch could not be read.");
    }
    let head = short_rev(&plugin_dir, "HEAD");
    if branch == "main" && !checkout_is_dirty(&plugin_dir) && head == origin_main {
        // Keep the upstream honest even when the checkout is already current.
        let _ = Command::new("git")
            .args([
                "-C",
                &dir_text,
                "branch",
                "--set-upstream-to=origin/main",
                "main",
            ])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status();
        println!("Reel is already on main at {origin_main}.");
        return Ok(());
    }

    if !yes {
        let prompt = format!(
            "Switch the installed Reel checkout from {branch} to origin/main ({origin_main})? Local changes will be saved in a git stash, and local main commits in a backup branch."
        );
        if !confirm_switch(&prompt)? {
            anyhow::bail!("Cancelled; the plugin checkout was not changed.");
        }
    }

    println!("== Reel: switch to main ==");
    switch_checkout_to_main(&plugin_dir, &branch, &origin_main)?;
    update(paths, binds)
}

pub fn status(paths: &Paths, as_json: bool) -> Result<()> {
    if as_json {
        println!("{}", serde_json::to_string(&state::status_json(paths))?);
        return Ok(());
    }

    state::reconcile(paths);
    let status = state::status(paths);
    match status.as_str() {
        "recording" => println!("Recording {}", util::format_duration(state::elapsed(paths))),
        "paused" => println!("Paused {}", util::format_duration(state::elapsed(paths))),
        "finalizing" => println!("Saving"),
        "starting" => println!("Starting"),
        _ if crate::saves::count(paths) > 0 => println!("Saving"),
        _ => println!("Idle"),
    }
    Ok(())
}

struct Take {
    path: PathBuf,
    preview: String,
    duration: f64,
    size: u64,
    mtime: i64,
    /// The preset this file was exported with, when it is an export variant.
    variant: String,
    /// Preset keys whose default output already exists beside this file.
    exports: Vec<String>,
}

/// Move a preview from an older location into the durable preview folder so
/// the take keeps its thumbnail after an upgrade. On failure the old path is
/// returned, which still lets the panel show the image.
fn adopt_preview(legacy: &Path, cached: &Path) -> Option<PathBuf> {
    if !legacy.is_file() {
        return None;
    }
    if fs::rename(legacy, cached).is_ok() {
        return Some(cached.to_path_buf());
    }
    if fs::copy(legacy, cached).is_ok() {
        paths::remove_quiet(legacy);
        return Some(cached.to_path_buf());
    }
    Some(legacy.to_path_buf())
}

/// The cached preview for a take, adopting a preview written next to the
/// recording or left in the old cache folder by an older Reel version.
fn take_preview(paths: &Paths, file: &Path) -> Option<PathBuf> {
    let cached = paths.preview_path(file);
    if cached.is_file() {
        return Some(cached);
    }

    if let Some(adopted) = adopt_preview(&paths.cache_preview_path(file), &cached) {
        return Some(adopted);
    }
    adopt_preview(&paths::legacy_preview_path(file), &cached)
}

/// The takes and GIF exports in the recordings folder, newest first.
fn recent_takes(paths: &Paths, limit: usize) -> Vec<Take> {
    let dir = config::output_dir(paths);
    let Ok(entries) = fs::read_dir(&dir) else {
        return Vec::new();
    };

    // A capture whose quarantine was denied keeps its ordinary name, so the
    // name alone cannot rule it out. The durable ledger is the other half.
    let withheld = crate::quarantine::blocked(paths);

    let mut files: Vec<(i64, PathBuf)> = entries
        .flatten()
        .filter_map(|entry| {
            let path = entry.path();
            if !path.is_file() {
                return None;
            }
            let ext = path.extension()?.to_string_lossy().to_ascii_lowercase();
            if ext != "mp4" && ext != "mkv" && ext != "gif" {
                return None;
            }
            // Raw captures that still carry the countdown never belong in
            // history. They stay on disk under a `-untrimmed` name and the
            // failure notice points at them. Half-written save passes are
            // skipped for the same reason.
            if paths::is_untrimmed(&path) || paths::is_partial(&path) {
                return None;
            }
            if withheld.contains(&crate::quarantine::key(&path)) {
                return None;
            }
            let modified = entry
                .metadata()
                .ok()
                .and_then(|meta| meta.modified().ok())
                .and_then(|time| time.duration_since(UNIX_EPOCH).ok())
                .map(|duration| duration.as_secs() as i64)
                .unwrap_or(0);
            Some((modified, path))
        })
        .collect();

    files.sort_by_key(|file| std::cmp::Reverse(file.0));
    files.truncate(limit);

    files
        .into_iter()
        .map(|(mtime, path)| {
            let preview = take_preview(paths, &path)
                .map(|path| path.display().to_string())
                .unwrap_or_default();
            let size = fs::metadata(&path).map(|meta| meta.len()).unwrap_or(0);
            let variant = export::variant_of_take(&path)
                .map(|preset| preset.key().to_string())
                .unwrap_or_default();
            let exports = export::Preset::ALL
                .into_iter()
                .filter(|preset| {
                    export::default_output(&path, *preset).is_file()
                        || (preset.is_container()
                            && export::legacy_container_output(&path, *preset).is_file())
                })
                .map(|preset| preset.key().to_string())
                .collect();
            Take {
                duration: util::duration_of(&path),
                preview,
                size,
                mtime,
                path,
                variant,
                exports,
            }
        })
        .collect()
}

/// Fill in thumbnails that were lost before previews moved out of the cache.
/// Runs from the panel when history opens, so the repair is asynchronous and
/// never delays a row from appearing.
pub fn thumbnails(paths: &Paths, limit: usize) -> Result<()> {
    let takes = recent_takes(paths, limit);
    let mut made = 0;
    for take in takes {
        if !take.preview.is_empty() {
            continue;
        }
        let preview = paths.preview_path(&take.path);
        let seek = 0.2_f64.min((take.duration / 2.0).max(0.0));
        if crate::finalize::make_preview(&take.path, &preview, seek) {
            made += 1;
        }
    }
    if made > 0 {
        paths::log(paths, &format!("thumbnails: generated {made}"));
    }
    if made == 0 {
        println!("No missing previews.");
    } else {
        println!("Generated {made} preview(s).");
    }
    Ok(())
}

pub fn recent(paths: &Paths, as_json: bool, limit: usize) -> Result<()> {
    let takes = recent_takes(paths, limit.min(MAX_RECENT_TAKES));
    if as_json {
        let recordings: Vec<_> = takes
            .iter()
            .map(|take| {
                json!({
                    "path": take.path.display().to_string(),
                    "preview": take.preview,
                    "duration": take.duration,
                    "size": take.size,
                    "mtime": take.mtime,
                    "variant": take.variant,
                    "exports": take.exports,
                })
            })
            .collect();
        println!(
            "{}",
            serde_json::to_string(&json!({ "recordings": recordings }))?
        );
    } else if takes.is_empty() {
        println!("No recordings yet.");
    } else {
        for take in &takes {
            println!("{}\t{}", take.path.display(), take.duration);
        }
    }
    Ok(())
}

pub fn audio_devices(as_json: bool) -> Result<()> {
    let devices = crate::recorder::list_audio_devices();
    if as_json {
        println!("{}", serde_json::to_string(&json!({ "devices": devices }))?);
    } else if devices.is_empty() {
        println!("No audio devices found.");
    } else {
        for device in devices {
            println!("{}\t{}\t{}", device.kind, device.id, device.label);
        }
    }
    Ok(())
}

pub fn trash(paths: &Paths, file: PathBuf) -> Result<()> {
    let dir = config::output_dir(paths);
    let real_dir = fs::canonicalize(&dir).unwrap_or(dir.clone());

    // A take can be removed from the panel after its file was already deleted
    // elsewhere. In that case the preview is the only artifact left, so accept
    // a missing file as long as the folder that should hold it is inside the
    // recordings folder. The cached preview itself lives in Reel's own folder,
    // so an arbitrary path can never reach a user file through it.
    let missing = file.symlink_metadata().is_err();
    let file_inside = fs::canonicalize(&file).is_ok_and(|real| real.starts_with(&real_dir));
    let parent_inside = file.file_name().is_some()
        && file
            .parent()
            .and_then(|parent| fs::canonicalize(parent).ok())
            .is_some_and(|parent| parent.starts_with(&real_dir));
    if missing && !parent_inside {
        anyhow::bail!("Refusing to delete a file outside the recordings folder.");
    }
    if !missing && !file_inside {
        anyhow::bail!("Refusing to delete a file outside the recordings folder.");
    }
    if !missing && !file.is_file() {
        anyhow::bail!("Usage: reel trash <recording>");
    }

    let preview = paths.preview_path(&file);
    let cache_preview = paths.cache_preview_path(&file);
    let legacy_preview = paths::legacy_preview_path(&file);

    if missing {
        paths::remove_quiet(&preview);
        paths::remove_quiet(&cache_preview);
        paths::remove_quiet(&legacy_preview);
        return Ok(());
    }

    let trashed = util::have("gio")
        && Command::new("gio")
            .arg("trash")
            .arg("--")
            .arg(&file)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status()
            .map(|status| status.success())
            .unwrap_or(false);
    if !trashed {
        fs::remove_file(&file).with_context(|| format!("cannot remove {}", file.display()))?;
    }
    paths::remove_quiet(&preview);
    paths::remove_quiet(&cache_preview);
    paths::remove_quiet(&legacy_preview);
    Ok(())
}

/// The name a rename should publish, keeping the recording extension. The
/// panel pre-fills the stem, but accepting the extension again is harmless.
fn rename_destination(file: &Path, raw: &str) -> Result<PathBuf> {
    let name = raw.trim();
    if name.is_empty() || name == "." || name == ".." {
        anyhow::bail!("Enter a name for the take.");
    }
    if name
        .chars()
        .any(|ch| ch.is_control() || ch == '/' || ch == '\\')
    {
        anyhow::bail!("A take name cannot contain slashes or control characters.");
    }
    if name.len() > 200 {
        anyhow::bail!("That take name is too long.");
    }

    let ext = file
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    let suffix = if ext.is_empty() {
        String::new()
    } else {
        format!(".{ext}")
    };
    let mut stem = name;
    if !suffix.is_empty() {
        let cut = name.len().saturating_sub(suffix.len());
        if name.get(..cut).is_some() && name[cut..].eq_ignore_ascii_case(&suffix) {
            stem = name.get(..cut).unwrap_or(name);
        }
    }
    if stem.is_empty() || stem.starts_with('.') {
        anyhow::bail!("Enter a different take name.");
    }
    let lower = stem.to_ascii_lowercase();
    if lower.ends_with("-untrimmed") || lower.contains(".capture") || lower.contains(".part.") {
        anyhow::bail!("That take name is reserved by Reel.");
    }

    Ok(if ext.is_empty() {
        file.with_file_name(stem)
    } else {
        file.with_file_name(format!("{stem}.{ext}"))
    })
}

/// Move one sidecar, replacing a stale file at the destination. Returns false
/// when there is nothing to move or both rename and copy failed.
fn move_quiet(from: &Path, to: &Path) -> bool {
    if from == to || !from.is_file() {
        return false;
    }
    if let Some(dir) = to.parent() {
        let _ = fs::create_dir_all(dir);
    }
    if to.exists() {
        paths::remove_quiet(to);
    }
    if fs::rename(from, to).is_ok() {
        return true;
    }
    if fs::copy(from, to).is_ok() {
        paths::remove_quiet(from);
        return true;
    }
    false
}

/// Move whichever preview location an older build left for this take into the
/// new key, so the renamed take keeps its thumbnail without a re-render.
fn move_preview(paths: &Paths, old: &Path, new: &Path) {
    let target = paths.preview_path(new);
    let sources = [
        paths.preview_path(old),
        paths.cache_preview_path(old),
        paths::legacy_preview_path(old),
    ];
    let mut moved = false;
    for source in sources {
        if source == target || !source.is_file() {
            continue;
        }
        if !moved {
            moved = move_quiet(&source, &target);
        } else {
            paths::remove_quiet(&source);
        }
    }
}

/// Keep a renamed take's sidecars attached to it. This is best effort: the
/// recording itself has already moved, and a sidecar failure must not make the
/// rename look failed.
fn rename_sidecars(paths: &Paths, old: &Path, new: &Path) {
    move_preview(paths, old, new);
    move_quiet(&paths::telemetry_path(old), &paths::telemetry_path(new));
    move_quiet(
        &paths::legacy_telemetry_path(old),
        &paths::legacy_telemetry_path(new),
    );

    let old_project = project::project_path(old);
    let new_project = project::project_path(new);
    if old_project.is_file() {
        match project::Project::load(&old_project) {
            Ok(mut project) => {
                project.take = project::relative_take(new);
                project.telemetry = paths::telemetry_path(new)
                    .file_name()
                    .map(|name| name.to_string_lossy().to_string())
                    .unwrap_or_default();
                if project::Project::save(&new_project, &project).is_ok() {
                    paths::remove_quiet(&old_project);
                } else {
                    move_quiet(&old_project, &new_project);
                }
            }
            Err(_) => {
                move_quiet(&old_project, &new_project);
            }
        }
    }
    move_quiet(
        &project::legacy_project_path(old),
        &project::legacy_project_path(new),
    );

    move_quiet(
        &old.with_extension("zoom.json"),
        &new.with_extension("zoom.json"),
    );
    move_quiet(&project::rendered_path(old), &project::rendered_path(new));

    let ext = new
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    if !ext.is_empty() {
        let old_stem = old.with_extension("").display().to_string();
        let new_stem = new.with_extension("").display().to_string();
        move_quiet(
            Path::new(&format!("{old_stem}-processed.{ext}")),
            Path::new(&format!("{new_stem}-processed.{ext}")),
        );
    }
}

/// Point the last-take record at the new name so the hero and the saved
/// notification do not keep naming a file that no longer exists.
fn update_last_after_rename(paths: &Paths, old: &Path, new: &Path) {
    let old_path = old.display().to_string();
    let new_path = new.display().to_string();
    let old_previews = [
        paths.preview_path(old).display().to_string(),
        paths.cache_preview_path(old).display().to_string(),
        paths::legacy_preview_path(old).display().to_string(),
    ];
    let new_preview = paths.preview_path(new).display().to_string();

    let Some(mut last) = fs::read_to_string(&paths.last)
        .ok()
        .and_then(|text| serde_json::from_str::<Value>(&text).ok())
        .filter(Value::is_object)
    else {
        return;
    };

    let mut changed = false;
    if last.get("path").and_then(Value::as_str) == Some(old_path.as_str()) {
        last["path"] = json!(new_path);
        changed = true;
    }
    if let Some(preview) = last.get("preview").and_then(Value::as_str) {
        if old_previews
            .iter()
            .any(|old_preview| preview == *old_preview)
        {
            last["preview"] = json!(new_preview);
            changed = true;
        }
    }
    if !changed {
        return;
    }
    if let Ok(body) = serde_json::to_string(&last) {
        let _ = paths::write_atomic(&paths.last, &body);
    }
    if let Some(mut state) = state::read(paths) {
        let state_is_this_take = state
            .get("last")
            .and_then(|last| last.get("path"))
            .and_then(Value::as_str)
            == Some(old_path.as_str());
        if state_is_this_take {
            state["last"] = last;
            let _ = state::write(paths, &state);
        }
    }
}

/// Rename a finished take and keep its preview, telemetry, project, zoom, and
/// rendered artifacts under the new name.
pub fn rename(paths: &Paths, file: PathBuf, name: String) -> Result<()> {
    if !file.is_file() {
        anyhow::bail!("Usage: reel rename <recording> <name>");
    }
    let dir = config::output_dir(paths);
    let real_dir = fs::canonicalize(&dir).unwrap_or(dir);
    let real_file =
        fs::canonicalize(&file).with_context(|| format!("cannot rename {}", file.display()))?;
    if !real_file.starts_with(&real_dir) {
        anyhow::bail!("Refusing to rename a file outside the recordings folder.");
    }
    let ext = file
        .extension()
        .map(|ext| ext.to_string_lossy().to_ascii_lowercase())
        .unwrap_or_default();
    if ext != "mp4" && ext != "mkv" {
        anyhow::bail!("Only finished takes can be renamed.");
    }
    if paths::is_untrimmed(&file) || paths::is_partial(&file) {
        anyhow::bail!("That take is still being saved.");
    }

    let file_text = file.display().to_string();
    let active = state::read(paths)
        .map(|state| {
            ["file", "output"]
                .iter()
                .any(|key| state::field_str(&state, key).as_deref() == Some(file_text.as_str()))
        })
        .unwrap_or(false);
    if active {
        anyhow::bail!("Stop the current take before renaming it.");
    }

    let target = rename_destination(&file, &name)?;
    if target == file {
        return Ok(());
    }
    if target.exists() {
        anyhow::bail!(
            "A take named {} already exists.",
            target
                .file_name()
                .map(|name| name.to_string_lossy().to_string())
                .unwrap_or_default()
        );
    }

    fs::rename(&file, &target)
        .with_context(|| format!("cannot rename {} to {}", file.display(), target.display()))?;
    rename_sidecars(paths, &file, &target);
    update_last_after_rename(paths, &file, &target);
    paths::log(
        paths,
        &format!("rename: {} -> {}", file.display(), target.display()),
    );
    Ok(())
}

/// A still of the focused monitor. The take itself is framed later in the
/// picker, so this is only a rough look at the screen before recording.
pub fn preview(paths: &Paths, as_json: bool, note_only: bool) -> Result<()> {
    let name = crate::target::focused_monitor()
        .ok_or_else(|| anyhow::anyhow!("Reel could not read the monitor layout from Hyprland."))?;
    let target = format!("monitor:{name}");
    let (x, y, width, height) = crate::target::geometry(&target)
        .ok_or_else(|| anyhow::anyhow!("Reel could not read the target geometry."))?;
    if width <= 0 || height <= 0 {
        anyhow::bail!("The next-take preview has no area to capture.");
    }
    let note = "Pick a window, area, or monitor at record time";

    if note_only {
        if as_json {
            println!(
                "{}",
                serde_json::to_string(&json!({
                    "path": "",
                    "target": target,
                    "width": width,
                    "height": height,
                    "note": note,
                }))?
            );
        } else {
            println!("{note}");
        }
        return Ok(());
    }

    if !util::have("grim") {
        anyhow::bail!("grim is missing, so Reel cannot draw the next-take preview.");
    }

    let millis = paths::now_millis();
    let destination = paths.runtime.join(format!("next-preview-{millis}.jpg"));
    if let Ok(entries) = fs::read_dir(&paths.runtime) {
        for entry in entries.flatten() {
            let name = entry.file_name().to_string_lossy().to_string();
            if name.starts_with("next-preview-")
                && name.ends_with(".jpg")
                && entry.path() != destination
            {
                let _ = fs::remove_file(entry.path());
            }
        }
    }

    let scale = if width > 720 {
        720.0 / width as f64
    } else {
        1.0
    };
    let region = format!("{x},{y} {width}x{height}");
    let captured = Command::new("grim")
        .arg("-g")
        .arg(&region)
        .arg("-s")
        .arg(format!("{scale:.4}"))
        .arg("-t")
        .arg("jpeg")
        .arg("-q")
        .arg("85")
        .arg(&destination)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .map(|status| status.success())
        .unwrap_or(false);
    if !captured || !destination.is_file() {
        anyhow::bail!("The next-take preview could not be captured.");
    }

    if as_json {
        println!(
            "{}",
            serde_json::to_string(&json!({
                "path": destination.display().to_string(),
                "target": target,
                "width": width,
                "height": height,
                "note": note,
            }))?
        );
    } else {
        println!("{}", destination.display());
    }
    Ok(())
}

pub fn webcams(as_json: bool) -> Result<()> {
    let found = webcam::devices();
    if as_json {
        let cameras: Vec<_> = found
            .iter()
            .map(|camera| json!({ "id": camera.id, "path": camera.path, "label": camera.label }))
            .collect();
        println!("{}", serde_json::to_string(&json!({ "cameras": cameras }))?);
    } else if found.is_empty() {
        println!("No cameras found.");
    } else {
        for camera in &found {
            println!("{}\t{}", camera.id, camera.label);
        }
    }
    Ok(())
}

pub fn output(paths: &Paths) {
    println!("{}", config::output_dir(paths).display());
}

pub fn doctor(paths: &Paths) {
    println!("reel state: {}", paths.state.display());
    println!("reel output: {}", config::output_dir(paths).display());
    for tool in [
        "gpu-screen-recorder",
        "wf-recorder",
        "ffmpeg",
        "ffprobe",
        "hyprctl",
        "mpv",
        "slurp",
        "grim",
        "hyprpicker",
        "jq",
        "v4l2-ctl",
        "omarchy-capture-region",
        "omarchy-osd",
        "omarchy-notification-send",
    ] {
        if util::have(tool) {
            println!("  ok      {tool}");
        } else {
            println!("  missing {tool}");
        }
    }
    match (util::have("gpu-screen-recorder"), util::have("wf-recorder")) {
        (true, true) => println!("  capture gpu-screen-recorder (wf-recorder CPU fallback ready)"),
        (true, false) => println!("  capture gpu-screen-recorder only"),
        (false, true) => {
            println!("  capture wf-recorder CPU fallback (gpu-screen-recorder is missing)")
        }
        (false, false) => {
            println!("  capture unavailable (install gpu-screen-recorder or wf-recorder)")
        }
    }
    if util::have("gpu-screen-recorder") {
        if let Some(version) = util::run_stdout("gpu-screen-recorder", &["--version"]) {
            if let Some(first) = version.lines().next() {
                println!("  version {first}");
            }
        }
        if let Some(monitors) = util::run_stdout("gpu-screen-recorder", &["--list-monitors"]) {
            for line in monitors.lines().filter(|line| !line.trim().is_empty()) {
                println!("  monitor {line}");
            }
        }
        if let Some(audio) = util::run_stdout("gpu-screen-recorder", &["--list-audio-devices"]) {
            for line in audio
                .lines()
                .filter(|line| line.starts_with("default_"))
                .take(4)
            {
                println!("  audio   {line}");
            }
        }
    }
}

pub fn is_manual_zoom_active(paths: &Paths) -> bool {
    state::reconcile(paths);
    let Some(st) = state::read(paths) else {
        return false;
    };
    is_manual_zoom_active_in_state(&st)
}

pub fn is_manual_zoom_active_in_state(st: &serde_json::Value) -> bool {
    let status = state::field_str(st, "status").unwrap_or_default();
    if status != "recording" {
        return false;
    }
    if let Some(settings) = st.get("settings") {
        if let Some(mz) = settings.get("manualZoom") {
            if let Some(b) = mz.as_bool() {
                return b;
            }
            if let Some(s) = mz.as_str() {
                return s == "on" || s == "true" || s == "1";
            }
        }
    }
    false
}

/// The zoom depth resolved for the active take. The state carries the value the
/// take started with; the config is a fallback for a missing state file.
fn configured_zoom_max(paths: &Paths) -> f64 {
    let from_state = state::read(paths)
        .and_then(|st| st.get("settings").and_then(|s| s.get("zoomMax")).cloned())
        .and_then(|value| config::zoom_max_value(Some(&value)));
    let from_config = config::zoom_max_value(config::load(paths).get("zoomMax"));
    from_state.or(from_config).unwrap_or(2.0)
}

/// Whether the live camera follows the pointer during this take. Only monitor
/// captures do; a window or area keeps the camera detached so the pointer is
/// not pulled out of a small frame.
fn follow_pointer(paths: &Paths) -> bool {
    state::read(paths)
        .and_then(|st| state::field_str(&st, "targetKind"))
        .as_deref()
        == Some("monitor")
}

/// Whether a monitor take uses the stable detached push camera instead of the
/// default pointer-following camera.
fn push_camera(paths: &Paths) -> bool {
    follow_pointer(paths) && !config::zoom_follows_pointer(config::load(paths).get("zoomFollow"))
}

/// One step up, capped at the configured depth. A zoom that is already above a
/// lowered cap is left where it is: this only limits increases.
fn zoom_in_target(current: f64, step: f64, cap: f64) -> f64 {
    let cap = cap.clamp(1.1, 4.0);
    if current >= cap {
        return current;
    }
    (current + step).min(cap)
}

pub fn zoom_in(paths: &Paths, step: f64) -> Result<()> {
    if !is_manual_zoom_active(paths) {
        return Ok(());
    }
    let current = crate::zoom::compositor_zoom();
    let step = if step > 0.01 { step } else { 0.25 };
    let target = zoom_in_target(current, step, configured_zoom_max(paths));
    // During the take the compositor controller owns the motion. Adding to its
    // target lets repeated presses or notches accumulate smoothly instead of
    // each one restarting from the half-applied factor.
    if crate::zoom::step_compositor_zoom(paths, step) {
        println!("Reel zoom: {:.2}x", target);
        return Ok(());
    }
    let new_z = crate::zoom::animate_compositor_zoom(
        paths,
        target,
        step <= 0.16,
        follow_pointer(paths),
        push_camera(paths),
    );
    println!("Reel zoom: {:.2}x", new_z);
    Ok(())
}

pub fn zoom_out(paths: &Paths, step: f64) -> Result<()> {
    if !is_manual_zoom_active(paths) {
        return Ok(());
    }
    let current = crate::zoom::compositor_zoom();
    let step = if step > 0.01 { step } else { 0.25 };
    let target = (current - step).max(1.0);
    if crate::zoom::step_compositor_zoom(paths, -step) {
        println!("Reel zoom: {:.2}x", target);
        return Ok(());
    }
    let new_z = crate::zoom::animate_compositor_zoom(
        paths,
        target,
        step <= 0.16,
        follow_pointer(paths),
        push_camera(paths),
    );
    println!("Reel zoom: {:.2}x", new_z);
    Ok(())
}

pub fn zoom_reset(paths: &Paths) -> Result<()> {
    if !is_manual_zoom_active(paths) {
        return Ok(());
    }
    crate::zoom::reset_compositor_zoom(paths);
    println!("Reel zoom: 1.00x");
    Ok(())
}

/// The target of a toggle. An explicit factor wins; without one, "zoom in"
/// means the configured depth rather than a hard-coded 2x.
fn zoom_toggle_target(current: f64, factor: f64, cap: f64) -> f64 {
    let factor = if factor > 1.05 { factor } else { cap };
    if current > 1.05 {
        1.0
    } else {
        factor.clamp(1.1, 4.0)
    }
}

pub fn zoom_toggle(paths: &Paths, factor: f64) -> Result<()> {
    if !is_manual_zoom_active(paths) {
        return Ok(());
    }
    let current = crate::zoom::compositor_zoom();
    let target = zoom_toggle_target(current, factor, configured_zoom_max(paths));
    let factor = (factor > 1.05).then_some(factor);
    if crate::zoom::toggle_compositor_zoom(paths, factor) {
        println!("Reel zoom: {:.2}x", target);
        return Ok(());
    }
    let new_z = crate::zoom::animate_compositor_zoom(
        paths,
        target,
        false,
        follow_pointer(paths),
        push_camera(paths),
    );
    println!("Reel zoom: {:.2}x", new_z);
    Ok(())
}

pub fn zoom_status(_paths: &Paths, as_json: bool) -> Result<()> {
    let current = crate::zoom::compositor_zoom();
    if as_json {
        println!(
            "{}",
            serde_json::json!({ "zoom": current, "active": current > 1.01 })
        );
    } else {
        println!("Reel zoom: {:.2}x", current);
    }
    Ok(())
}

fn pan_delta(direction: &str, distance: f64) -> Option<(f64, f64)> {
    match direction {
        "left" => Some((-distance, 0.0)),
        "right" => Some((distance, 0.0)),
        "up" => Some((0.0, -distance)),
        "down" => Some((0.0, distance)),
        _ => None,
    }
}

/// The recorded target, so a pan cannot walk the view past the capture.
fn pan_bounds(paths: &Paths) -> Option<(f64, f64, f64, f64)> {
    let state = state::read(paths)?;
    let target = state::field_str(&state, "target")?;
    let (x, y, width, height) = crate::target::geometry(&target)?;
    Some((x as f64, y as f64, width as f64, height as f64))
}

/// Pan the zoomed view by one step, or keep panning until the key is released
/// when `hold` is set. The zoom factor is never touched.
pub fn zoom_pan(
    paths: &Paths,
    direction: &str,
    step: f64,
    fast: bool,
    hold: bool,
    stop: bool,
) -> Result<()> {
    let stop_marker = paths.runtime.join("zoom-pan.stop");
    let holder = paths.runtime.join("zoom-pan.pid");

    if stop {
        let _ = paths::write_atomic(&stop_marker, "");
        if let Some(pid) = paths::read_pid(&holder) {
            let deadline = std::time::Instant::now() + Duration::from_millis(400);
            while std::time::Instant::now() < deadline && paths::alive(pid) {
                std::thread::sleep(Duration::from_millis(10));
            }
        }
        paths::remove_quiet(&stop_marker);
        paths::remove_quiet(&holder);
        return Ok(());
    }

    if !is_manual_zoom_active(paths) {
        return Ok(());
    }
    // A window or area capture keeps the camera detached, so moving the pointer
    // would move the cursor without panning the view. Panning is monitor-only.
    if !follow_pointer(paths) {
        return Ok(());
    }
    // The stable push camera has no attached pan. The arrow keys work in the
    // default follow camera, where moving the pointer pans the view.
    if !config::zoom_follows_pointer(config::load(paths).get("zoomFollow")) {
        return Ok(());
    }
    let zoom = crate::zoom::compositor_zoom();
    if zoom <= 1.01 {
        return Ok(());
    }
    // The rigid camera moves the crop with the pointer, so a pan step needs no
    // gain: the point under the pointer stays centred instead of drifting into
    // the edge of the frame as it would with the loose camera.
    let configured = config::cfg(paths, "panStep", "60")
        .trim()
        .parse::<f64>()
        .unwrap_or(60.0);
    let base = if step > 1.0 { step } else { configured };
    let distance = if fast { base * 3.0 } else { base };
    let Some((dx, dy)) = pan_delta(direction, distance) else {
        anyhow::bail!("zoom-pan expects left, right, up, or down.");
    };
    let bounds = pan_bounds(paths);

    if !hold {
        if crate::zoom::pan_view(dx, dy, bounds) {
            println!("Reel zoom: pan {direction}");
        }
        return Ok(());
    }

    // Hold: one process pans at ~30 Hz until the key comes up. A tap still
    // gets a full step because the first move happens immediately.
    let _ = paths::write_pid(&holder, std::process::id());
    paths::remove_quiet(&stop_marker);
    let (hold_x, hold_y) = pan_delta(direction, (distance / 3.0).max(6.0)).unwrap_or((dx, dy));
    let mut first = true;
    let mut ticks: u32 = 0;
    loop {
        if stop_marker.exists() || state::status(paths) != "recording" {
            break;
        }
        // A reset to 1x during the hold leaves nothing to pan. Probe a few
        // times a second rather than spawning hyprctl on every 33 ms tick.
        if ticks.is_multiple_of(10) && crate::zoom::compositor_zoom() <= 1.01 {
            break;
        }
        ticks = ticks.wrapping_add(1);
        let (step_x, step_y) = if first { (dx, dy) } else { (hold_x, hold_y) };
        if !crate::zoom::pan_view(step_x, step_y, bounds) {
            break;
        }
        first = false;
        std::thread::sleep(Duration::from_millis(33));
    }
    paths::remove_quiet(&holder);
    paths::remove_quiet(&stop_marker);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn test_paths(root: &Path) -> Paths {
        let paths = Paths::for_test(root);
        fs::create_dir_all(&paths.config_dir).unwrap();
        paths
    }

    fn temp_root(label: &str) -> PathBuf {
        std::env::temp_dir().join(format!(
            "reel-{label}-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ))
    }

    #[test]
    fn recent_limit_is_bounded() {
        assert_eq!(20usize.min(MAX_RECENT_TAKES), 20);
        assert_eq!(1_000_000usize.min(MAX_RECENT_TAKES), MAX_RECENT_TAKES);
    }

    #[test]
    fn credential_urls_are_refused() {
        assert!(!credential_bearing_url(
            "https://github.com/tahadx/reel.git"
        ));
        assert!(!credential_bearing_url("git@github.com:tahadx/reel.git"));
        assert!(!credential_bearing_url(
            "ssh://git@github.com/tahadx/reel.git"
        ));
        assert!(credential_bearing_url(
            "https://token@github.com/tahadx/reel.git"
        ));
        assert!(credential_bearing_url(
            "https://user:secret@github.com/tahadx/reel.git"
        ));
        assert!(credential_bearing_url(
            "https://github.com/tahadx/reel.git?access_token=abc"
        ));
        assert!(credential_bearing_url(
            "ssh://user:secret@example.com/reel.git"
        ));
        assert!(credential_bearing_url(
            "https::https://token@github.com/tahadx/reel.git"
        ));
        assert!(credential_bearing_url(
            "https::https://github.com/tahadx/reel.git?access_token=abc"
        ));
        assert!(!credential_bearing_url("https://[::1]/reel.git"));
    }

    fn update_report(current: &str, latest: &str, checked_at: i64) -> UpdateReport {
        UpdateReport {
            current: current.into(),
            latest: latest.into(),
            available: true,
            behind: 2,
            checked_at,
            error: String::new(),
        }
    }

    #[test]
    fn an_update_cache_only_lasts_an_hour_for_the_same_commit() {
        let report = update_report("abc1234", "def5678", 1000);
        assert!(update_cache_is_fresh(&report, "abc1234", 1000 + 3599));
        assert!(!update_cache_is_fresh(&report, "abc1234", 1000 + 3600));
        // A new HEAD means the cached answer describes the old checkout.
        assert!(!update_cache_is_fresh(&report, "fedcba9", 1000 + 10));
    }

    #[test]
    fn update_reports_round_trip_through_the_cache_format() {
        let report = update_report("abc1234", "def5678", 1000);
        let body = serde_json::to_string(&report).unwrap();
        assert!(body.contains("\"checkedAt\":1000"), "{body}");
        assert!(body.contains("\"behind\":2"), "{body}");
        let parsed: UpdateReport = serde_json::from_str(&body).unwrap();
        assert_eq!(parsed, report);
    }

    fn git_in(dir: &Path, args: &[&str]) -> String {
        let output = Command::new("git")
            .arg("-C")
            .arg(dir)
            .args(args)
            .env("GIT_CONFIG_GLOBAL", "/dev/null")
            .env("GIT_CONFIG_SYSTEM", "/dev/null")
            .env("GIT_TERMINAL_PROMPT", "0")
            .output()
            .expect("git should run");
        assert!(
            output.status.success(),
            "git {args:?} failed: {}",
            String::from_utf8_lossy(&output.stderr)
        );
        String::from_utf8_lossy(&output.stdout).trim().to_string()
    }

    #[test]
    fn switching_to_main_stashes_local_work_and_tracks_the_remote() {
        let root = temp_root("swap-main");
        let remote = root.join("remote.git");
        fs::create_dir_all(&remote).unwrap();
        git_in(&remote, &["init", "--bare", "--initial-branch=main"]);

        let work = root.join("work");
        git_in(
            &root,
            &["clone", remote.to_str().unwrap(), work.to_str().unwrap()],
        );
        git_in(&work, &["config", "user.name", "Reel Test"]);
        git_in(&work, &["config", "user.email", "reel@example.invalid"]);
        git_in(&work, &["config", "commit.gpgsign", "false"]);
        fs::write(work.join("Panel.qml"), "Item {}\n").unwrap();
        git_in(&work, &["add", "Panel.qml"]);
        git_in(&work, &["commit", "-m", "main"]);
        git_in(&work, &["push", "origin", "HEAD:main"]);
        git_in(&remote, &["symbolic-ref", "HEAD", "refs/heads/main"]);

        let installed = root.join("installed");
        git_in(
            &root,
            &[
                "clone",
                remote.to_str().unwrap(),
                installed.to_str().unwrap(),
            ],
        );
        git_in(&installed, &["config", "user.name", "Reel Test"]);
        git_in(
            &installed,
            &["config", "user.email", "reel@example.invalid"],
        );
        git_in(&installed, &["config", "commit.gpgsign", "false"]);
        git_in(&installed, &["checkout", "-b", "local-work"]);
        fs::write(installed.join("Panel.qml"), "Item { width: 1 }\n").unwrap();
        git_in(&installed, &["add", "Panel.qml"]);
        git_in(&installed, &["commit", "-m", "local"]);
        fs::write(installed.join("Panel.qml"), "Item { width: 2 }\n").unwrap();
        git_in(&installed, &["fetch", "--quiet", "origin", "main"]);
        let origin_main = git_in(&installed, &["rev-parse", "--short", "origin/main"]);

        switch_checkout_to_main(&installed, "local-work", &origin_main).unwrap();

        assert_eq!(
            git_in(&installed, &["rev-parse", "--abbrev-ref", "HEAD"]),
            "main"
        );
        assert_eq!(
            git_in(&installed, &["rev-parse", "--short", "HEAD"]),
            origin_main
        );
        assert_eq!(git_in(&installed, &["status", "--porcelain"]), "");
        assert!(git_in(&installed, &["stash", "list"]).contains("reel swap-main"));
        assert_eq!(
            git_in(&installed, &["rev-parse", "--abbrev-ref", "local-work"]),
            "local-work"
        );
        assert_eq!(
            git_in(&installed, &["rev-parse", "--abbrev-ref", "@{upstream}"]),
            "origin/main"
        );
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn untrimmed_footage_stays_out_of_recent_takes() {
        let root = temp_root("recent");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        fs::write(
            &paths.config,
            format!("{{\"outputDir\":\"{}\"}}", videos.display()),
        )
        .unwrap();
        fs::write(videos.join("reel-1.mp4"), b"take").unwrap();
        fs::write(videos.join("reel-2-untrimmed.mp4"), b"raw").unwrap();
        fs::write(videos.join("reel-3.part.4242.mp4"), b"part").unwrap();
        fs::write(videos.join("reel-4.capture.99.mp4"), b"capture").unwrap();

        let takes = recent_takes(&paths, 10);
        assert_eq!(takes.len(), 1);
        assert!(takes[0].path.ends_with("reel-1.mp4"));
        assert!(!paths::is_partial(Path::new("reel-1.mp4")));
        assert!(paths::is_partial(Path::new("reel-1.part.42.mp4")));
        assert!(paths::is_partial(Path::new("reel-1.capture.mp4")));
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn gif_exports_are_recent_takes() {
        let root = temp_root("recent-gif");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);
        fs::write(videos.join("reel-1.gif"), b"gif").unwrap();
        fs::write(videos.join("notes.txt"), b"not a take").unwrap();

        let takes = recent_takes(&paths, 10);
        assert_eq!(takes.len(), 1);
        assert!(takes[0].path.ends_with("reel-1.gif"));
        assert_eq!(takes[0].variant, "gif");
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn recent_takes_report_variants_and_existing_exports() {
        let root = temp_root("recent-variants");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);
        fs::write(videos.join("reel-1.mp4"), b"take").unwrap();
        fs::write(videos.join("reel-1.vertical.mp4"), b"vertical").unwrap();
        fs::write(videos.join("reel-1.gif"), b"gif").unwrap();

        let takes = recent_takes(&paths, 10);
        let source = takes
            .iter()
            .find(|take| take.path.ends_with("reel-1.mp4"))
            .unwrap();
        assert_eq!(source.variant, "");
        assert!(source.exports.contains(&"vertical".to_string()));
        assert!(source.exports.contains(&"gif".to_string()));
        assert!(!source.exports.contains(&"square".to_string()));

        let vertical = takes
            .iter()
            .find(|take| take.path.ends_with("reel-1.vertical.mp4"))
            .unwrap();
        assert_eq!(vertical.variant, "vertical");
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn recent_takes_report_container_exports() {
        let root = temp_root("recent-containers");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);
        fs::write(videos.join("reel-1.mp4"), b"take").unwrap();
        fs::write(videos.join("reel-1.mp4.mkv"), b"mkv").unwrap();
        fs::write(videos.join("reel-2.mkv"), b"take").unwrap();
        fs::write(videos.join("reel-2.mkv.mp4"), b"mp4").unwrap();

        let takes = recent_takes(&paths, 10);
        let mp4_source = takes
            .iter()
            .find(|take| take.path.ends_with("reel-1.mp4"))
            .unwrap();
        assert_eq!(mp4_source.variant, "");
        assert!(mp4_source.exports.contains(&"mkv".to_string()));
        let mkv_export = takes
            .iter()
            .find(|take| take.path.ends_with("reel-1.mp4.mkv"))
            .unwrap();
        assert_eq!(mkv_export.variant, "mkv");

        let mkv_source = takes
            .iter()
            .find(|take| take.path.ends_with("reel-2.mkv"))
            .unwrap();
        assert_eq!(mkv_source.variant, "");
        assert!(mkv_source.exports.contains(&"mp4".to_string()));
        let mp4_export = takes
            .iter()
            .find(|take| take.path.ends_with("reel-2.mkv.mp4"))
            .unwrap();
        assert_eq!(mp4_export.variant, "mp4");
        let _ = fs::remove_dir_all(root);
    }

    fn history_config(paths: &Paths, videos: &Path) {
        fs::write(
            &paths.config,
            format!("{{\"outputDir\":\"{}\"}}", videos.display()),
        )
        .unwrap();
    }

    #[test]
    fn removing_a_take_that_is_already_gone_removes_its_previews() {
        let root = temp_root("trash-missing");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);

        let file = videos.join("reel-1.mp4");
        let cached = paths.preview_path(&file);
        let old_cache = paths.cache_preview_path(&file);
        let legacy = paths::legacy_preview_path(&file);
        fs::create_dir_all(&paths.previews).unwrap();
        fs::create_dir_all(&paths.legacy_previews).unwrap();
        fs::write(&cached, b"new").unwrap();
        fs::write(&old_cache, b"old cache").unwrap();
        fs::write(&legacy, b"old folder").unwrap();

        trash(&paths, file).expect("a missing take is still removable");

        assert!(!cached.exists());
        assert!(!old_cache.exists());
        assert!(!legacy.exists());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn trashing_a_missing_path_outside_recordings_is_refused() {
        let root = temp_root("trash-outside");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        fs::create_dir_all(root.join("elsewhere")).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);

        let outside = root.join("elsewhere/missing.mp4");
        let legacy = paths::legacy_preview_path(&outside);
        fs::write(&legacy, b"keep").unwrap();

        assert!(trash(&paths, outside).is_err());
        assert!(legacy.exists());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn a_preview_left_in_the_old_cache_is_adopted() {
        let root = temp_root("preview-adopt");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        let file = videos.join("reel-1.mp4");
        let cached = paths.preview_path(&file);
        let old_cache = paths.cache_preview_path(&file);
        fs::create_dir_all(&paths.previews).unwrap();
        fs::create_dir_all(old_cache.parent().unwrap()).unwrap();
        fs::write(&old_cache, b"jpg").unwrap();

        assert_eq!(take_preview(&paths, &file), Some(cached.clone()));
        assert!(cached.is_file());
        assert!(!old_cache.exists());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn renaming_moves_the_take_preview_and_sidecars() {
        let root = temp_root("rename");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);

        let old = videos.join("reel-1.mp4");
        fs::write(&old, b"take").unwrap();
        fs::create_dir_all(&paths.previews).unwrap();
        let old_preview = paths.preview_path(&old);
        fs::write(&old_preview, b"jpg").unwrap();
        fs::write(old.with_extension("zoom.json"), b"{}").unwrap();
        fs::write(videos.join("reel-1-processed.mp4"), b"processed").unwrap();
        fs::create_dir_all(paths::sidecar_dir(&old)).unwrap();
        fs::write(paths::telemetry_path(&old), b"{}\n").unwrap();
        let project = project::Project::for_take(&old, 1920, 1080, 60.0, 2.0);
        project::Project::save(&project::project_path(&old), &project).unwrap();
        fs::write(
            &paths.last,
            serde_json::to_string(&json!({
                "path": old.display().to_string(),
                "preview": old_preview.display().to_string(),
            }))
            .unwrap(),
        )
        .unwrap();

        rename(&paths, old.clone(), "demo-take".into()).expect("rename succeeds");

        let new = videos.join("demo-take.mp4");
        assert!(new.is_file());
        assert!(!old.exists());
        assert!(paths.preview_path(&new).is_file());
        assert!(!old_preview.exists());
        assert!(paths::telemetry_path(&new).is_file());
        assert!(!paths::telemetry_path(&old).exists());
        assert!(new.with_extension("zoom.json").is_file());
        assert!(videos.join("demo-take-processed.mp4").is_file());
        let moved = project::Project::load(&project::project_path(&new)).unwrap();
        assert_eq!(moved.take, "../demo-take.mp4");
        assert_eq!(moved.telemetry, "demo-take.telemetry.jsonl");
        assert!(!project::project_path(&old).exists());
        let last: Value = serde_json::from_str(&fs::read_to_string(&paths.last).unwrap()).unwrap();
        assert_eq!(last["path"], json!(new.display().to_string()));
        assert_eq!(
            last["preview"],
            json!(paths.preview_path(&new).display().to_string())
        );
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn rename_keeps_the_extension_and_rejects_unsafe_names() {
        let file = Path::new("/videos/reel-1.mp4");
        assert_eq!(
            rename_destination(file, "demo").unwrap(),
            Path::new("/videos/demo.mp4")
        );
        assert_eq!(
            rename_destination(file, "demo.mp4").unwrap(),
            Path::new("/videos/demo.mp4")
        );
        assert_eq!(
            rename_destination(file, "demo.MP4").unwrap(),
            Path::new("/videos/demo.mp4")
        );
        for name in [
            "",
            "../x",
            ".hidden",
            "x-untrimmed",
            "x.capture",
            "x.part.2",
        ] {
            assert!(rename_destination(file, name).is_err(), "{name}");
        }
    }

    #[test]
    fn rename_refuses_an_existing_take() {
        let root = temp_root("rename-collision");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);
        let old = videos.join("reel-1.mp4");
        fs::write(&old, b"take").unwrap();
        fs::write(videos.join("taken.mp4"), b"other").unwrap();

        assert!(rename(&paths, old.clone(), "taken".into()).is_err());
        assert!(old.is_file());
        assert_eq!(fs::read(videos.join("taken.mp4")).unwrap(), b"other");
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn rename_refuses_a_file_outside_recordings() {
        let root = temp_root("rename-outside");
        let videos = root.join("Videos");
        let elsewhere = root.join("elsewhere");
        fs::create_dir_all(&videos).unwrap();
        fs::create_dir_all(&elsewhere).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);
        let outside = elsewhere.join("reel-1.mp4");
        fs::write(&outside, b"take").unwrap();

        assert!(rename(&paths, outside.clone(), "demo".into()).is_err());
        assert!(outside.is_file());
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn thumbnails_leave_existing_previews_untouched() {
        let root = temp_root("thumbnails");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        history_config(&paths, &videos);
        let file = videos.join("reel-1.mp4");
        fs::write(&file, b"not a real take").unwrap();
        fs::create_dir_all(&paths.previews).unwrap();
        let preview = paths.preview_path(&file);
        fs::write(&preview, b"jpg").unwrap();

        thumbnails(&paths, 5).unwrap();

        assert_eq!(fs::read(&preview).unwrap(), b"jpg");
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn a_withheld_capture_is_not_a_recent_take() {
        let root = temp_root("withheld");
        let videos = root.join("Videos");
        fs::create_dir_all(&videos).unwrap();
        let paths = test_paths(&root);
        fs::write(
            &paths.config,
            format!("{{\"outputDir\":\"{}\"}}", videos.display()),
        )
        .unwrap();
        // A capture whose rename was denied keeps its ordinary name.
        let file = videos.join("reel-9.mp4");
        fs::write(&file, b"raw").unwrap();

        crate::quarantine::record(&paths, &file, "countdown");
        assert!(recent_takes(&paths, 10).is_empty());

        crate::quarantine::clear(&paths, &file);
        assert_eq!(recent_takes(&paths, 10).len(), 1);
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn zoom_in_stops_at_the_configured_depth() {
        assert_eq!(zoom_in_target(1.0, 0.25, 3.0), 1.25);
        assert_eq!(zoom_in_target(2.75, 0.25, 3.0), 3.0);
        assert_eq!(zoom_in_target(3.0, 0.25, 3.0), 3.0);
    }

    #[test]
    fn a_lowered_cap_does_not_force_a_decrease() {
        // An existing zoom above a newly lowered cap stays put; only increases
        // are capped.
        assert_eq!(zoom_in_target(3.5, 0.25, 2.0), 3.5);
        assert_eq!(zoom_in_target(1.9, 0.25, 2.0), 2.0);
    }

    #[test]
    fn zoom_toggle_uses_the_configured_depth() {
        assert_eq!(zoom_toggle_target(1.0, 0.0, 3.0), 3.0);
        assert_eq!(zoom_toggle_target(1.0, 0.0, 1.5), 1.5);
        // Already zoomed: toggle goes back to full frame.
        assert_eq!(zoom_toggle_target(2.2, 0.0, 3.0), 1.0);
        // An explicit factor still wins.
        assert_eq!(zoom_toggle_target(1.0, 1.8, 3.0), 1.8);
    }

    #[test]
    fn pan_directions_map_to_steps() {
        assert_eq!(pan_delta("left", 60.0), Some((-60.0, 0.0)));
        assert_eq!(pan_delta("right", 60.0), Some((60.0, 0.0)));
        assert_eq!(pan_delta("up", 60.0), Some((0.0, -60.0)));
        assert_eq!(pan_delta("down", 60.0), Some((0.0, 60.0)));
        assert_eq!(pan_delta("sideways", 60.0), None);
    }

    #[test]
    fn manual_zoom_active_only_when_recording() {
        // Idle state -> inactive
        let idle_state = serde_json::json!({
            "status": "idle",
            "settings": { "manualZoom": true }
        });
        assert!(!is_manual_zoom_active_in_state(&idle_state));

        // Paused state -> inactive (zoom resets on pause)
        let paused_state = serde_json::json!({
            "status": "paused",
            "settings": { "manualZoom": true }
        });
        assert!(!is_manual_zoom_active_in_state(&paused_state));

        // Recording with manualZoom = false -> inactive
        let rec_off_state = serde_json::json!({
            "status": "recording",
            "settings": { "manualZoom": false }
        });
        assert!(!is_manual_zoom_active_in_state(&rec_off_state));

        // Recording with manualZoom = true -> active
        let rec_on_state = serde_json::json!({
            "status": "recording",
            "settings": { "manualZoom": true }
        });
        assert!(is_manual_zoom_active_in_state(&rec_on_state));

        // Recording with manualZoom = "on" -> active
        let rec_str_state = serde_json::json!({
            "status": "recording",
            "settings": { "manualZoom": "on" }
        });
        assert!(is_manual_zoom_active_in_state(&rec_str_state));
    }
}
