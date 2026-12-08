package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
)

// A save job needs a moment to publish its pid after it is spawned. During that
// window a job with no pid is alive, not dead.
const (
	saveStartupGraceSecs = 20
	maxJobBytes          = 64 * 1024
)

// Job is one detached save or export job the panel watches.
type Job struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind,omitempty"`
	Preset    string         `json:"preset,omitempty"`
	File      string         `json:"file,omitempty"`
	Output    string         `json:"output,omitempty"`
	TrimStart float64        `json:"trimStart,omitempty"`
	StartedAt int64          `json:"startedAt"`
	CreatedAt int64          `json:"createdAt"`
	PID       int            `json:"pid"`
	Extra     map[string]any `json:"-"`
}

// IsExport reports a derived clip rather than a take save.
func (j Job) IsExport() bool { return j.Kind == "export" }

// MarshalJSON merges a job's unknown fields back in.
func (j Job) MarshalJSON() ([]byte, error) {
	type plain Job
	return platform.MarshalExtra(plain(j), j.Extra)
}

// UnmarshalJSON keeps fields this build does not know about.
func (j *Job) UnmarshalJSON(data []byte) error {
	type plain Job
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*j = Job(decoded)
	j.Extra = platform.UnknownFields(data, Job{})
	return nil
}

// CreateSave records a save job and returns its id.
func CreateSave(paths platform.Paths, file, output string, trimStart float64, startedAt int64) (string, error) {
	return createJob(paths, Job{
		File:      file,
		Output:    output,
		TrimStart: trimStart,
		StartedAt: startedAt,
		CreatedAt: platform.NowSecs(),
	})
}

// CreateReplay records a replay save job shaped like a take save. The clip is
// already encoded; the save pass only publishes it and builds the preview.
func CreateReplay(paths platform.Paths, file, output string, startedAt int64) (string, error) {
	return createJob(paths, Job{
		Kind:      "replay",
		File:      file,
		Output:    output,
		StartedAt: startedAt,
		CreatedAt: platform.NowSecs(),
	})
}

// CreateExport records an export job shaped like a save job.
func CreateExport(paths platform.Paths, source, output, preset string, startedAt int64) (string, error) {
	return createJob(paths, Job{
		Kind:      "export",
		Preset:    preset,
		File:      source,
		Output:    output,
		StartedAt: startedAt,
		CreatedAt: platform.NowSecs(),
	})
}

func createJob(paths platform.Paths, job Job) (string, error) {
	if err := os.MkdirAll(paths.Saves, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(paths.Saves, 0o700)
	job.ID = uniqueJobID(paths)
	body, err := json.Marshal(job)
	if err != nil {
		return "", err
	}
	if err := platform.WriteAtomic(JobPath(paths, job.ID), string(body)); err != nil {
		return "", err
	}
	return job.ID, nil
}

func uniqueJobID(paths platform.Paths) string {
	stamp := strconv.FormatUint(platform.NowMillis(), 10)
	pid := strconv.Itoa(os.Getpid())
	for suffix := 0; ; suffix++ {
		id := stamp + "-" + pid
		if suffix > 0 {
			id += "-" + strconv.Itoa(suffix)
		}
		if _, err := os.Stat(JobPath(paths, id)); os.IsNotExist(err) {
			return id
		}
	}
}

func JobPath(paths platform.Paths, id string) string {
	return filepath.Join(paths.Saves, id+".json")
}

// JobTelemetryPath is one save job's telemetry snapshot.
func JobTelemetryPath(paths platform.Paths, id string) string {
	return filepath.Join(paths.Saves, id+".telemetry.jsonl")
}

// SnapshotTelemetry copies the live telemetry file into the job.
func SnapshotTelemetry(paths platform.Paths, id string) (string, bool) {
	if !platform.IsRegularFile(paths.SessionTelemetry) {
		return "", false
	}
	target := JobTelemetryPath(paths, id)
	if err := platform.CopyFile(paths.SessionTelemetry, target); err != nil {
		platform.Log(paths, "save job "+id+": cannot snapshot telemetry at "+target+": "+err.Error())
		return "", false
	}
	_ = os.Chmod(target, 0o600)
	return target, true
}

func SetJobPID(paths platform.Paths, id string, pid int) {
	updateJob(paths, id, func(job *Job) { job.PID = pid })
}

// UpdateJobPaths keeps the job pointing at the file the save pass really owns
// after a late quarantine rename.
func UpdateJobPaths(paths platform.Paths, id, file, output string) {
	updateJob(paths, id, func(job *Job) {
		job.File = file
		job.Output = output
	})
}

func updateJob(paths platform.Paths, id string, change func(*Job)) {
	path := JobPath(paths, id)
	job, ok := readJob(path)
	if !ok {
		return
	}
	change(&job)
	if body, err := json.Marshal(job); err == nil {
		_ = platform.WriteAtomic(path, string(body))
	}
}

func RemoveJob(paths platform.Paths, id string) {
	platform.RemoveQuiet(JobPath(paths, id))
	platform.RemoveQuiet(JobTelemetryPath(paths, id))
}

// ListJobs is every live save, oldest first.
func ListJobs(paths platform.Paths) []Job {
	entries, err := os.ReadDir(paths.Saves)
	if err != nil {
		return nil
	}
	jobs := make([]Job, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if job, ok := readJob(filepath.Join(paths.Saves, entry.Name())); ok {
			jobs = append(jobs, job)
		}
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].StartedAt != jobs[j].StartedAt {
			return jobs[i].StartedAt < jobs[j].StartedAt
		}
		return jobs[i].CreatedAt < jobs[j].CreatedAt
	})
	return jobs
}

func CountJobs(paths platform.Paths) int {
	return len(ListJobs(paths))
}

// ReconcileJobs drops jobs whose process died. The take's raw file is left in
// place.
func ReconcileJobs(paths platform.Paths) {
	entries, err := os.ReadDir(paths.Saves)
	if err != nil {
		return
	}
	now := platform.NowSecs()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(paths.Saves, entry.Name())
		id := strings.TrimSuffix(entry.Name(), ".json")
		job, ok := readJob(path)
		if !ok {
			RemoveJob(paths, id)
			continue
		}
		if job.PID > 0 && platform.Alive(job.PID) {
			continue
		}
		created := job.CreatedAt
		if created == 0 {
			created = now
		}
		if job.PID <= 0 && now-created < saveStartupGraceSecs {
			continue
		}

		if job.IsExport() {
			// An export is a derived clip, not a take. Its disappearance is
			// worth a log line but never a recording error.
			platform.Log(paths, "export job "+id+": stopped before the clip was published ("+job.File+")")
			RemoveJob(paths, id)
			continue
		}
		platform.Log(paths, "save job "+id+": stopped before the take was published ("+job.File+")")
		RemoveJob(paths, id)

		// Do not touch a recording that is live now. When the engine is idle,
		// surface the loss once; the raw capture is still on disk.
		if state.LoadStateOrIdle(paths).Status != state.StatusIdle || CountJobs(paths) != 0 {
			continue
		}
		message := "The save pass stopped before the take was published."
		if job.File != "" {
			message = "The save pass stopped. Untrimmed footage is still at " + job.File + "."
		}
		_ = state.SaveState(paths, state.IdleState().WithError(message))
	}
}

func readJob(path string) (Job, bool) {
	text, ok := platform.ReadBounded(path, maxJobBytes)
	if !ok {
		return Job{}, false
	}
	var job Job
	if err := json.Unmarshal(text, &job); err != nil {
		return Job{}, false
	}
	return job, true
}
