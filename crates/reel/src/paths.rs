use anyhow::{Context, Result};
use std::fs::{self, File, OpenOptions};
use std::io::Write;
use std::os::unix::ffi::OsStrExt;
use std::os::unix::fs::PermissionsExt;
use std::os::unix::io::AsRawFd;
use std::path::{Path, PathBuf};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

pub struct Paths {
    pub runtime: PathBuf,
    pub state: PathBuf,
    pub last: PathBuf,
    pub lock: PathBuf,
    pub log: PathBuf,
    pub pid_file: PathBuf,
    pub socket: PathBuf,
    pub starting: PathBuf,
    pub cancel: PathBuf,
    pub webcam_pid: PathBuf,
    /// PulseAudio module ids of the fallback recorder's temporary null sink, so
    /// `stop` can unload them from a separate process.
    pub pa_modules: PathBuf,
    pub session_telemetry: PathBuf,
    /// The live manual zoom factor, mirrored by the compositor controller so
    /// telemetry can put pointer events in the recorded (zoomed) frame.
    pub zoom_factor: PathBuf,
    /// One small record per save pass. Saves run beside the recording state so
    /// a new take can start while earlier takes are still being written.
    pub saves: PathBuf,
    /// Cached result of the last update check, so restarts inside the hour do
    /// not touch the network.
    pub update: PathBuf,
    pub config_dir: PathBuf,
    pub config: PathBuf,
    pub previews: PathBuf,
    /// Where previews lived before they moved out of the cache directory. Kept
    /// so a take adopted after an upgrade still finds its thumbnail.
    pub legacy_previews: PathBuf,
    /// Durable list of captures that must stay out of history.
    pub pending: PathBuf,
}

impl Paths {
    /// A `Paths` rooted in a temporary directory, for unit tests.
    #[cfg(test)]
    pub fn for_test(root: &Path) -> Paths {
        let root = root.to_path_buf();
        Paths {
            state: root.join("state.json"),
            last: root.join("last.json"),
            lock: root.join("lock"),
            log: root.join("reel.log"),
            pid_file: root.join("reel.pid"),
            socket: root.join("reel.sock"),
            starting: root.join("starting.pid"),
            cancel: root.join("cancel"),
            webcam_pid: root.join("webcam.pid"),
            pa_modules: root.join("pa-modules"),
            session_telemetry: root.join("session.telemetry.jsonl"),
            zoom_factor: root.join("zoom-factor"),
            saves: root.join("saves"),
            update: root.join("update.json"),
            config_dir: root.join("config"),
            config: root.join("config.json"),
            previews: root.join("previews"),
            legacy_previews: root.join("cache-previews"),
            pending: root.join("pending-quarantine.json"),
            runtime: root,
        }
    }

    pub fn discover() -> Paths {
        let home = std::env::var_os("HOME")
            .map(PathBuf::from)
            .unwrap_or_else(|| PathBuf::from("/tmp"));

        let runtime = match std::env::var_os("XDG_RUNTIME_DIR").map(PathBuf::from) {
            Some(dir) if dir.is_dir() => dir.join("reel"),
            _ => {
                let state_home = std::env::var_os("XDG_STATE_HOME")
                    .map(PathBuf::from)
                    .unwrap_or_else(|| home.join(".local/state"));
                state_home.join("omarchy/reel/run")
            }
        };

        // Runtime state can live on a tmpfs that disappears at logout, so the
        // ledger of captures that still need trimming is kept in the durable
        // state directory instead.
        let state_home = std::env::var_os("XDG_STATE_HOME")
            .map(PathBuf::from)
            .unwrap_or_else(|| home.join(".local/state"));
        let state_dir = state_home.join("omarchy/reel");
        let pending = state_dir.join("pending-quarantine.json");

        let config_home = std::env::var_os("XDG_CONFIG_HOME")
            .map(PathBuf::from)
            .unwrap_or_else(|| home.join(".config"));

        let config_dir = config_home.join("omarchy");

        let cache_home = std::env::var_os("XDG_CACHE_HOME")
            .map(PathBuf::from)
            .unwrap_or_else(|| home.join(".cache"));
        // Previews used to live in the cache, where a cache wipe erased the
        // history thumbnails. They now sit beside the user's other Reel data.
        let legacy_previews = cache_home.join("reel/previews");
        let previews = home.join(".reel/previews");

        let paths = Paths {
            state: runtime.join("state.json"),
            last: runtime.join("last.json"),
            lock: runtime.join("lock"),
            log: runtime.join("reel.log"),
            pid_file: runtime.join("recorder.pid"),
            socket: runtime.join("recorder.sock"),
            starting: runtime.join("starting"),
            cancel: runtime.join("cancel"),
            webcam_pid: runtime.join("webcam.pid"),
            pa_modules: runtime.join("pa.modules"),
            session_telemetry: runtime.join("session.telemetry.jsonl"),
            zoom_factor: runtime.join("zoom-factor"),
            saves: runtime.join("saves"),
            update: runtime.join("update.json"),
            config: config_dir.join("reel.json"),
            config_dir,
            previews,
            legacy_previews,
            pending,
            runtime,
        };

        let _ = fs::create_dir_all(&paths.runtime);
        let _ = fs::set_permissions(&paths.runtime, fs::Permissions::from_mode(0o700));
        let _ = fs::create_dir_all(&paths.saves);
        let _ = fs::set_permissions(&paths.saves, fs::Permissions::from_mode(0o700));
        let _ = fs::create_dir_all(&paths.previews);
        if let Some(dir) = paths.previews.parent() {
            let _ = fs::set_permissions(dir, fs::Permissions::from_mode(0o700));
        }
        let _ = fs::set_permissions(&paths.previews, fs::Permissions::from_mode(0o700));
        migrate_legacy_previews(&paths);
        if let Some(dir) = paths.pending.parent() {
            let _ = fs::create_dir_all(dir);
            let _ = fs::set_permissions(dir, fs::Permissions::from_mode(0o700));
        }
        paths
    }

    /// Preview cache for a take, keyed by its full path so equal filenames in
    /// different recording folders cannot overwrite each other.
    pub fn preview_path(&self, file: &Path) -> PathBuf {
        self.previews.join(preview_file_name(file))
    }

    /// The pre-`~/.reel` preview location. Read once to adopt a thumbnail and
    /// cleaned up whenever a take is removed.
    pub fn cache_preview_path(&self, file: &Path) -> PathBuf {
        self.legacy_previews.join(preview_file_name(file))
    }
}

/// The old location, next to the recording. Used to adopt previews made by
/// older Reel versions without leaving them in the recordings folder.
pub fn legacy_preview_path(file: &Path) -> PathBuf {
    PathBuf::from(format!("{}-preview.jpg", file.with_extension("").display()))
}

/// Move previews out of the old cache folder the first time Reel runs after an
/// upgrade. A cache wipe would otherwise erase every history thumbnail.
fn migrate_legacy_previews(paths: &Paths) {
    let Ok(entries) = fs::read_dir(&paths.legacy_previews) else {
        return;
    };
    for entry in entries.flatten() {
        let source = entry.path();
        if !source.is_file() {
            continue;
        }
        let Some(name) = source.file_name() else {
            continue;
        };
        let target = paths.previews.join(name);
        if target.exists() {
            continue;
        }
        if fs::rename(&source, &target).is_err() && fs::copy(&source, &target).is_ok() {
            let _ = fs::remove_file(&source);
        }
    }
    // Leave no empty directory behind; a failed move keeps it for next time.
    let _ = fs::remove_dir(&paths.legacy_previews);
}

/// Raw captures that still contain the countdown are written here first. The
/// name keeps them out of the recent list until the countdown has been trimmed
/// away, so a failed save cannot offer overlay footage as an ordinary take.
pub fn untrimmed_path(file: &Path) -> PathBuf {
    let stem = file
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    let ext = file
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    let parent = file.parent().unwrap_or_else(|| Path::new(""));
    if ext.is_empty() {
        parent.join(format!("{stem}-untrimmed"))
    } else {
        parent.join(format!("{stem}-untrimmed.{ext}"))
    }
}

/// Where the encoder writes before the save pass. The name keeps the raw file
/// out of the recent list and off the ordinary take name, so a take is never
/// visible without its camera (or countdown) pass applied.
pub fn capture_path(file: &Path) -> PathBuf {
    let stem = file
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    let ext = file
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    let parent = file.parent().unwrap_or_else(|| Path::new(""));
    if ext.is_empty() {
        parent.join(format!("{stem}.capture"))
    } else {
        parent.join(format!("{stem}.capture.{ext}"))
    }
}

/// Hidden folder beside a saved take for its project and telemetry sidecars.
/// Kept out of the recordings list and restricted to the owner.
pub fn sidecar_dir(file: &Path) -> PathBuf {
    let parent = file.parent().unwrap_or_else(|| Path::new(""));
    parent.join(".reel")
}

/// Create the hidden sidecar folder and keep it owner-only.
pub fn ensure_sidecar_dir(file: &Path) -> Result<PathBuf> {
    let dir = sidecar_dir(file);
    fs::create_dir_all(&dir).with_context(|| format!("cannot create {}", dir.display()))?;
    let _ = fs::set_permissions(&dir, fs::Permissions::from_mode(0o700));
    Ok(dir)
}

/// `<take-stem>.telemetry.jsonl` in the hidden sidecar folder.
pub fn telemetry_path(file: &Path) -> PathBuf {
    let stem = file
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    sidecar_dir(file).join(format!("{stem}.telemetry.jsonl"))
}

/// Old visible telemetry path, beside the take. Only used for cleanup.
pub fn legacy_telemetry_path(file: &Path) -> PathBuf {
    let stem = file
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    let parent = file.parent().unwrap_or_else(|| Path::new(""));
    parent.join(format!("{stem}.telemetry.jsonl"))
}

/// The normal name a quarantined raw capture would be saved under. Older
/// state files only recorded `file`, so this recovers the final path when the
/// capture was already moved aside.
pub fn trimmed_path(file: &Path) -> PathBuf {
    let stem = file
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    let stem = stem.strip_suffix("-untrimmed").unwrap_or(&stem);
    let ext = file
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    let parent = file.parent().unwrap_or_else(|| Path::new(""));
    if ext.is_empty() {
        parent.join(stem)
    } else {
        parent.join(format!("{stem}.{ext}"))
    }
}

/// A free `-untrimmed` name. If a stale quarantine already owns the first
/// name, number it before the marker so history still skips the file.
pub fn quarantine_path(file: &Path) -> PathBuf {
    let first = untrimmed_path(file);
    if !first.exists() {
        return first;
    }
    let stem = file
        .file_stem()
        .map(|stem| stem.to_string_lossy().to_string())
        .unwrap_or_default();
    let ext = file
        .extension()
        .map(|ext| ext.to_string_lossy().to_string())
        .unwrap_or_default();
    let parent = file.parent().unwrap_or_else(|| Path::new(""));
    let mut suffix = 2;
    loop {
        let name = if ext.is_empty() {
            format!("{stem}-{suffix}-untrimmed")
        } else {
            format!("{stem}-{suffix}-untrimmed.{ext}")
        };
        let candidate = parent.join(name);
        if !candidate.exists() {
            return candidate;
        }
        suffix += 1;
    }
}

/// Move a raw capture out of the ordinary take name before a fallible save
/// pass. Never overwrite another quarantine.
pub fn quarantine_capture(file: &Path) -> std::io::Result<PathBuf> {
    let target = quarantine_path(file);
    std::fs::rename(file, &target)?;
    Ok(target)
}

/// True for a raw capture that never made it through the countdown trim.
pub fn is_untrimmed(file: &Path) -> bool {
    file.file_stem()
        .map(|stem| {
            stem.to_string_lossy()
                .to_ascii_lowercase()
                .ends_with("-untrimmed")
        })
        .unwrap_or(false)
}

/// True for a file that is not a finished take: either a save pass that died
/// before the rename, or an encoder capture waiting for its save pass.
pub fn is_partial(file: &Path) -> bool {
    file.file_name()
        .map(|name| {
            let name = name.to_string_lossy().to_ascii_lowercase();
            name.contains(".part.") || name.contains(".capture.")
        })
        .unwrap_or(false)
}

fn preview_file_name(file: &Path) -> String {
    // History scans absolute paths, while a CLI export can be handed a
    // relative output. Canonicalize so both sides agree on the cache key.
    let path = fs::canonicalize(file).unwrap_or_else(|_| file.to_path_buf());
    let stem = path
        .file_stem()
        .map(|stem| stem.to_string_lossy())
        .unwrap_or_default();
    format!("{stem}-{:016x}-preview.jpg", path_hash(&path))
}

fn path_hash(path: &Path) -> u64 {
    // FNV-1a keeps cache names stable across Rust versions and builds.
    let mut hash = 0xcbf29ce484222325u64;
    for byte in path.as_os_str().as_bytes() {
        hash ^= u64::from(*byte);
        hash = hash.wrapping_mul(0x100000001b3);
    }
    hash
}

pub fn now_secs() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs() as i64)
        .unwrap_or(0)
}

pub fn now_millis() -> u128 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_millis())
        .unwrap_or(0)
}

struct LocalTime {
    year: i32,
    month: u32,
    day: u32,
    hour: u32,
    minute: u32,
    second: u32,
}

fn local_time() -> LocalTime {
    // SAFETY: time/localtime_r write into a valid tm owned by this thread and
    // are passed non-null pointers for their whole call.
    unsafe {
        let now = libc::time(std::ptr::null_mut());
        let mut tm: libc::tm = std::mem::zeroed();
        libc::localtime_r(&now, &mut tm);
        LocalTime {
            year: tm.tm_year + 1900,
            month: (tm.tm_mon + 1) as u32,
            day: tm.tm_mday as u32,
            hour: tm.tm_hour as u32,
            minute: tm.tm_min as u32,
            second: tm.tm_sec as u32,
        }
    }
}

/// `2026-10-20 23:59:59` — the format the existing log uses.
pub fn log_stamp() -> String {
    let t = local_time();
    format!(
        "{:04}-{:02}-{:02} {:02}:{:02}:{:02}",
        t.year, t.month, t.day, t.hour, t.minute, t.second
    )
}

/// `2026-10-20_23-59-59` — used in recording file names.
pub fn file_stamp() -> String {
    let t = local_time();
    format!(
        "{:04}-{:02}-{:02}_{:02}-{:02}-{:02}",
        t.year, t.month, t.day, t.hour, t.minute, t.second
    )
}

pub fn log(paths: &Paths, message: &str) {
    log_to(&paths.log, message);
}

/// Append a line to a log file. Split out for helpers that only carry the path
/// and do not need the rest of the runtime layout.
pub fn log_to(log: &Path, message: &str) {
    let line = format!("[{}] {}\n", log_stamp(), message);
    if let Ok(mut file) = OpenOptions::new().create(true).append(true).open(log) {
        let _ = file.write_all(line.as_bytes());
    }
}

/// Start a new take's log without erasing the previous one. A failed save is
/// often only investigated after the next take has started, and truncating
/// here removed the only evidence. Keep appending until the file is large, then
/// rotate it to `reel.log.1` so the runtime directory stays bounded.
pub fn reset_log(paths: &Paths) {
    const LIMIT: u64 = 4 * 1024 * 1024;
    if fs::metadata(&paths.log)
        .map(|meta| meta.len() > LIMIT)
        .unwrap_or(false)
    {
        let _ = fs::rename(&paths.log, paths.log.with_extension("log.1"));
    }
    // Re-create with append mode: the previous take's finalize child may still
    // hold the old descriptor, and it must keep writing to that log safely.
    let _ = OpenOptions::new()
        .create(true)
        .append(true)
        .open(&paths.log);
}

pub fn write_atomic(path: &Path, body: &str) -> Result<()> {
    let dir = path
        .parent()
        .context("state path has no parent directory")?;
    let tmp = dir.join(format!(".state.{}.{}", std::process::id(), now_secs()));
    {
        let mut file =
            File::create(&tmp).with_context(|| format!("cannot write {}", tmp.display()))?;
        file.write_all(body.as_bytes())?;
        file.write_all(b"\n")?;
        file.sync_all().ok();
    }
    fs::rename(&tmp, path).with_context(|| format!("cannot replace {}", path.display()))?;
    Ok(())
}

/// Background webcam pid, if one is recorded.
pub fn read_pid(path: &Path) -> Option<i32> {
    let raw = fs::read_to_string(path).ok()?;
    raw.trim().parse::<i32>().ok()
}

pub fn write_pid(path: &Path, pid: u32) -> Result<()> {
    write_atomic(path, &pid.to_string())
}

pub fn remove_quiet(path: &Path) {
    let _ = fs::remove_file(path);
}

pub fn kill(pid: i32, sig: i32) -> bool {
    if pid <= 0 {
        return false;
    }
    // SAFETY: kill with a plain pid and signal number has no memory effects.
    unsafe { libc::kill(pid, sig) == 0 }
}

pub fn alive(pid: i32) -> bool {
    if pid <= 0 {
        return false;
    }
    kill(pid, 0)
}

/// Exclusive lock on `$XDG_RUNTIME_DIR/reel/lock`, waiting up to five seconds.
/// Held for the lifetime of the guard.
pub struct Lock {
    _file: File,
}

impl Lock {
    pub fn acquire(paths: &Paths) -> Result<Lock> {
        let file = OpenOptions::new()
            .create(true)
            .truncate(false)
            .read(true)
            .write(true)
            .open(&paths.lock)
            .context("cannot open the Reel lock")?;

        let fd = file.as_raw_fd();
        let deadline = SystemTime::now() + Duration::from_secs(5);
        loop {
            // SAFETY: fd belongs to `file` and lives until the guard is dropped.
            let rc = unsafe { libc::flock(fd, libc::LOCK_EX | libc::LOCK_NB) };
            if rc == 0 {
                return Ok(Lock { _file: file });
            }
            if SystemTime::now() >= deadline {
                anyhow::bail!("Another Reel action is still running.");
            }
            std::thread::sleep(Duration::from_millis(100));
        }
    }
}

impl Drop for Lock {
    fn drop(&mut self) {
        // Closing the descriptor releases the flock.
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn starting_a_take_keeps_the_previous_log() {
        let root = std::env::temp_dir().join(format!(
            "reel-paths-log-{}-{}",
            std::process::id(),
            now_secs()
        ));
        let _ = fs::remove_dir_all(&root);
        fs::create_dir_all(&root).expect("temp root");
        let paths = Paths::for_test(&root);

        log(&paths, "the first take failed");
        reset_log(&paths);
        log(&paths, "the second take started");

        let body = fs::read_to_string(&paths.log).expect("log");
        assert!(body.contains("the first take failed"));
        assert!(body.contains("the second take started"));
        let _ = fs::remove_dir_all(&root);
    }

    #[test]
    fn previews_in_the_old_cache_folder_move_to_the_durable_folder() {
        let root = std::env::temp_dir().join(format!(
            "reel-paths-previews-{}-{}",
            std::process::id(),
            now_secs()
        ));
        let _ = fs::remove_dir_all(&root);
        let paths = Paths::for_test(&root);
        fs::create_dir_all(&paths.previews).unwrap();
        fs::create_dir_all(&paths.legacy_previews).unwrap();
        fs::write(paths.legacy_previews.join("take-preview.jpg"), b"jpg").unwrap();

        migrate_legacy_previews(&paths);

        assert!(paths.previews.join("take-preview.jpg").is_file());
        assert!(!paths.legacy_previews.exists());
        let _ = fs::remove_dir_all(&root);
    }

    #[test]
    fn preview_names_are_stable_and_directory_specific() {
        let one = Path::new("/home/a/Videos/Reel/reel-1.mp4");
        let two = Path::new("/home/b/Videos/Reel/reel-1.mp4");

        assert_eq!(preview_file_name(one), preview_file_name(one));
        assert_ne!(preview_file_name(one), preview_file_name(two));
        assert!(preview_file_name(one).ends_with("-preview.jpg"));
    }

    #[test]
    fn preview_names_follow_the_canonical_file() {
        let root = std::env::temp_dir().join(format!(
            "reel-paths-canonical-{}-{}",
            std::process::id(),
            now_secs()
        ));
        let _ = fs::remove_dir_all(&root);
        let real = root.join("real");
        fs::create_dir_all(&real).unwrap();
        let file = real.join("take.gif");
        fs::write(&file, b"gif").unwrap();
        let link = root.join("link");
        std::os::unix::fs::symlink(&real, &link).unwrap();

        assert_eq!(
            preview_file_name(&file),
            preview_file_name(&link.join("take.gif"))
        );
        let _ = fs::remove_dir_all(&root);
    }

    #[test]
    fn telemetry_names_follow_the_take() {
        let file = Path::new("/home/a/Videos/Reel/reel-1.2.3.mp4");
        assert_eq!(
            telemetry_path(file),
            Path::new("/home/a/Videos/Reel/.reel/reel-1.2.3.telemetry.jsonl")
        );
        assert_eq!(
            legacy_telemetry_path(file),
            Path::new("/home/a/Videos/Reel/reel-1.2.3.telemetry.jsonl")
        );
    }

    #[test]
    fn untrimmed_names_keep_the_folder_and_extension() {
        let file = Path::new("/home/a/Videos/Reel/reel-1.2.3.mp4");

        assert_eq!(
            untrimmed_path(file),
            Path::new("/home/a/Videos/Reel/reel-1.2.3-untrimmed.mp4")
        );
        assert!(is_untrimmed(Path::new(
            "/home/a/Videos/Reel/reel-1.2.3-untrimmed.mp4"
        )));
        assert!(!is_untrimmed(file));
    }

    #[test]
    fn capture_names_stay_out_of_history_and_keep_the_extension() {
        let file = Path::new("/home/a/Videos/Reel/reel-1.2.3.mp4");

        assert_eq!(
            capture_path(file),
            Path::new("/home/a/Videos/Reel/reel-1.2.3.capture.mp4")
        );
        assert!(is_partial(Path::new(
            "/home/a/Videos/Reel/reel-1.2.3.capture.mp4"
        )));
        assert!(!is_partial(file));
    }

    #[test]
    fn trimmed_names_undo_the_quarantine_marker() {
        let raw = Path::new("/home/a/Videos/Reel/reel-1.2.3-untrimmed.mp4");

        assert_eq!(
            trimmed_path(raw),
            Path::new("/home/a/Videos/Reel/reel-1.2.3.mp4")
        );
        assert_eq!(
            trimmed_path(Path::new("/home/a/Videos/Reel/reel-1.2.3.mp4")),
            Path::new("/home/a/Videos/Reel/reel-1.2.3.mp4")
        );
    }

    #[test]
    fn a_stale_quarantine_gets_a_new_numbered_name() {
        let root = std::env::temp_dir().join(format!(
            "reel-paths-{}-{}",
            std::process::id(),
            SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        ));
        fs::create_dir_all(&root).unwrap();
        let file = root.join("reel-1.mp4");
        assert_eq!(quarantine_path(&file), root.join("reel-1-untrimmed.mp4"));
        fs::write(root.join("reel-1-untrimmed.mp4"), b"old").unwrap();
        assert_eq!(quarantine_path(&file), root.join("reel-1-2-untrimmed.mp4"));
        let _ = fs::remove_dir_all(root);
    }
}
