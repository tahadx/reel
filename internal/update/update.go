package update

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tahadx/reel/internal/history"
	"github.com/tahadx/reel/internal/platform"
	"github.com/tahadx/reel/internal/state"
	"github.com/tahadx/reel/internal/status"
)

// Service owns plugin updates for one runtime layout.
type Service struct {
	paths  platform.Paths
	status *status.Service
}

func New(paths platform.Paths, statusSvc *status.Service) *Service {
	return &Service{paths: paths, status: statusSvc}
}

// pluginID is Reel's Omarchy plugin id.
const pluginID = "io.github.tahadx.reel"

// updateCheckTTL is how long a checked result is trusted. The shell asks once
// an hour; a restart inside that window reads the cache instead of fetching.
const updateCheckTTL int64 = 3600

// updateReport is the cache file and `update --check --json` shape.
type updateReport struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Behind    uint64 `json:"behind"`
	CheckedAt int64  `json:"checkedAt"`
	Error     string `json:"error"`
}

// installedPluginDir is where Omarchy installs the plugin checkout.
func installedPluginDir() string {
	home := os.Getenv("HOME")
	if home == "" {
		home = "."
	}
	configHome := os.Getenv("XDG_CONFIG_HOME")
	if configHome == "" {
		configHome = filepath.Join(home, ".config")
	}
	return filepath.Join(configHome, "omarchy", "plugins", pluginID)
}

func updateCacheIsFresh(report updateReport, current string, now int64) bool {
	if report.Current != current {
		return false
	}
	elapsed := now - report.CheckedAt
	if elapsed < 0 {
		elapsed = 0
	}
	return elapsed < updateCheckTTL
}

func readUpdateCache(paths platform.Paths) (updateReport, bool) {
	text, err := os.ReadFile(paths.Update)
	if err != nil {
		return updateReport{}, false
	}
	var report updateReport
	if err := json.Unmarshal(text, &report); err != nil {
		return updateReport{}, false
	}
	return report, true
}

// helperTransport reports git's remote-helper form (`https::https://…`,
// `ext::…`). The background check does not need that form, and parsing the
// inner URL differently from git is how credentials slip through.
func helperTransport(url string) bool {
	prefix, _, found := strings.Cut(url, "::")
	if !found {
		return false
	}
	return !strings.Contains(prefix, "://") &&
		!strings.Contains(prefix, "/") &&
		!strings.Contains(prefix, "@")
}

// credentialBearingURL reports a remote that hands credentials to git through
// argv. `git remote get-url` applies url.*.insteadOf rewrites, so this sees the
// URL git would actually use.
func credentialBearingURL(url string) bool {
	url = strings.TrimSpace(url)
	if helperTransport(url) {
		return true
	}
	scheme, rest, found := strings.Cut(url, "://")
	if !found {
		// `git@host:path` is an SSH user name, not a secret.
		return false
	}
	authority := rest
	if index := strings.IndexAny(rest, "/?#"); index >= 0 {
		authority = rest[:index]
	}
	userinfo := ""
	hasUserinfo := false
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		userinfo = authority[:at]
		hasUserinfo = true
	}
	scheme = strings.ToLower(scheme)
	if scheme == "http" || scheme == "https" {
		// A token can be the user name even without a colon.
		if hasUserinfo && userinfo != "" {
			return true
		}
		// Query strings often carry access tokens; never hand one to git.
		if strings.ContainsAny(rest, "?#") {
			return true
		}
	}
	// A password in an `ssh://` URL is exposed the same way.
	return hasUserinfo && strings.Contains(userinfo, ":")
}

// fetchURLs is the effective fetch URLs after git's insteadOf rewrites.
func fetchURLs(ctx context.Context, dir string, timeout time.Duration) ([]string, bool) {
	out, err := platform.RunStdoutWithinContext(ctx, timeout, "git", "-C", dir, "remote", "get-url", "--all", "origin")
	if err != nil {
		return nil, false
	}
	urls := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			urls = append(urls, line)
		}
	}
	if len(urls) == 0 {
		return nil, false
	}
	return urls, true
}

// shortRev is the short commit a revision points at.
func shortRev(dir, rev string) string {
	out, err := platform.RunStdoutWithin(10*time.Second, "git", "-C", dir, "rev-parse", "--short", rev)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// currentBranch is the checked-out branch, or HEAD when detached.
func currentBranch(dir string) string {
	out, err := platform.RunStdoutWithin(10*time.Second, "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// checkoutIsDirty reports anything in the checkout that differs from HEAD,
// including untracked files.
func checkoutIsDirty(dir string) bool {
	out, err := platform.RunStdoutWithin(10*time.Second, "git", "-C", dir, "status", "--porcelain")
	if err != nil {
		return true
	}
	return strings.TrimSpace(out) != ""
}

// commitsAheadOfOriginMain counts commits that exist only in this checkout.
func commitsAheadOfOriginMain(dir string) uint64 {
	out, err := platform.RunStdoutWithin(10*time.Second, "git", "-C", dir, "rev-list", "--count", "origin/main..HEAD")
	if err != nil {
		return 0
	}
	count, err := strconv.ParseUint(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0
	}
	return count
}

// confirmSwitch asks before rewriting the installed checkout. A
// non-interactive caller must pass --yes; guessing would discard work.
func confirmSwitch(prompt string) (bool, error) {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false, errors.New(
			"Refusing to switch the plugin checkout without --yes when stdin is not a terminal.",
		)
	}
	fmt.Fprint(os.Stderr, prompt+" [y/N] ")
	answer, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && answer == "" {
		return false, errors.New("could not read the confirmation")
	}
	answer = strings.TrimSpace(answer)
	if answer == "y" || answer == "Y" || answer == "yes" || answer == "Yes" || answer == "YES" {
		return true, nil
	}
	return false, nil
}

// gitQuiet runs a git command whose output is not shown.
func gitQuiet(ctx context.Context, dir string, args ...string) bool {
	all := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", all...)
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run() == nil
}

// switchCheckoutToMain moves the installed plugin checkout to a local main that
// tracks origin/main. Uncommitted changes are stashed, and commits that are not
// on origin/main are kept on a backup branch when the current branch itself
// would otherwise lose them.
func switchCheckoutToMain(ctx context.Context, dir, branch, originMain string) ([]string, error) {
	lines := make([]string, 0)
	head := shortRev(dir, "HEAD")
	if checkoutIsDirty(dir) {
		label := fmt.Sprintf("reel swap-main: %s at %s", branch, head)
		if !gitQuiet(ctx, dir, "stash", "push", "--include-untracked", "-m", label) {
			return lines, errors.New("could not save the local plugin changes in a git stash")
		}
		lines = append(lines, "  local changes saved in a git stash.")
	}

	if commitsAheadOfOriginMain(dir) > 0 && (branch == "main" || branch == "HEAD") {
		backup := "reel-backup-" + strconv.FormatUint(platform.NowMillis(), 10)
		if !gitQuiet(ctx, dir, "branch", backup, "HEAD") {
			return lines, fmt.Errorf("could not save the current commits as %s", backup)
		}
		lines = append(lines, "  previous commits saved as branch "+backup+".")
	}

	if !gitQuiet(ctx, dir, "checkout", "-f", "-B", "main", "origin/main") {
		return lines, errors.New("could not switch the plugin checkout to main")
	}
	lines = append(lines, "  now on main at "+originMain+".")
	if !gitQuiet(ctx, dir, "branch", "--set-upstream-to=origin/main", "main") {
		return lines, errors.New("could not make main track origin/main")
	}
	return lines, nil
}

// fetchUpdateReport fetches the remote revision and compares it with the
// checkout. Failures become a report, not an error, so a background check never
// interrupts the panel or the log.
func fetchUpdateReport(ctx context.Context, dir string, checkedAt int64) updateReport {
	report := updateReport{Current: shortRev(dir, "HEAD"), CheckedAt: checkedAt}

	if !platform.DirExists(dir) {
		report.Error = "Reel is not installed as an Omarchy plugin."
		return report
	}
	if !platform.PathExists(filepath.Join(dir, ".git")) {
		report.Error = "This install is not a git checkout."
		return report
	}

	urls, ok := fetchURLs(ctx, dir, 10*time.Second)
	if !ok {
		report.Error = "The update check could not read this install's remote URL."
		return report
	}
	for _, url := range urls {
		if credentialBearingURL(url) {
			report.Error = "The update check is paused because this install's remote URL carries credentials. Move them to a git credential helper and remove them from the URL."
			return report
		}
	}

	_, fetchErr := platform.RunStdoutWithinEnvContext(ctx,
		[]string{"GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -oBatchMode=yes"},
		20*time.Second,
		"git", "-C", dir, "fetch", "--quiet", "origin", "HEAD",
	)
	if fetchErr != nil {
		report.Error = "The remote could not be reached."
		return report
	}

	behindText, err := platform.RunStdoutWithinContext(ctx, 10*time.Second, "git", "-C", dir, "rev-list", "--count", "HEAD..FETCH_HEAD")
	if err != nil {
		report.Error = "The remote revision could not be read."
		return report
	}
	behind, err := strconv.ParseUint(strings.TrimSpace(behindText), 10, 64)
	if err != nil {
		report.Error = "The remote revision could not be read."
		return report
	}

	report.Behind = behind
	report.Available = behind > 0
	if report.Available {
		report.Latest = shortRev(dir, "FETCH_HEAD")
	}
	return report
}

// runStreaming runs a user-facing tool with the terminal attached, so an
// installer can prompt and its progress is visible while it runs.
func runStreaming(ctx context.Context, program string, args ...string) (bool, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return false, err
		}
		return false, nil
	}
	return true, nil
}

// Update either reports whether newer commits are waiting or updates the
// installed plugin and reruns its installer.
func (s *Service) Update(ctx context.Context, binds, check, asJSON, force bool) (platform.Result, error) {
	var result platform.Result
	var err error
	if check {
		result, err = s.checkUpdate(ctx, force, asJSON)
	} else {
		result, err = s.updatePlugin(ctx, binds)
	}
	if err != nil && ctx.Err() != nil {
		return platform.Result{}, ctx.Err()
	}
	return result, err
}

// checkUpdate checks whether newer commits are available. The hourly service
// call uses the cached result inside the hour; force always contacts the
// remote.
func (s *Service) checkUpdate(ctx context.Context, force, asJSON bool) (platform.Result, error) {
	now := platform.NowSecs()
	dir := installedPluginDir()
	current := shortRev(dir, "HEAD")
	cached, cachedOK := readUpdateCache(s.paths)
	report := updateReport{}
	fresh := false
	if !force && cachedOK && updateCacheIsFresh(cached, current, now) {
		report = cached
		fresh = true
	}
	if !fresh {
		report = fetchUpdateReport(ctx, dir, now)
		if body, err := json.Marshal(report); err == nil {
			_ = platform.WriteAtomic(s.paths.Update, string(body))
		}
	}

	if asJSON {
		return platform.Result{JSON: report}, nil
	}
	if report.Error != "" {
		return platform.Result{Text: "Could not check for updates: " + report.Error}, nil
	}
	if report.Available {
		plural := "s"
		if report.Behind == 1 {
			plural = ""
		}
		return platform.Result{Text: fmt.Sprintf(
			"%d new commit%s available. Run `reel update`.", report.Behind, plural,
		)}, nil
	}
	return platform.Result{Text: "Reel is up to date."}, nil
}

// updatePlugin updates the installed Omarchy plugin from its git origin, then
// runs the installer from the updated checkout.
func (s *Service) updatePlugin(ctx context.Context, binds bool) (platform.Result, error) {
	s.status.Reconcile()
	current := state.LoadStateOrIdle(s.paths).Status
	if current == state.StatusFinalizing {
		return platform.Result{}, errors.New("Reel is still finishing the last take. Try again in a moment.")
	}
	if current != state.StatusIdle {
		return platform.Result{}, errors.New("Stop the current take before updating Reel.")
	}
	if history.CountJobs(s.paths) > 0 {
		return platform.Result{}, errors.New("Reel is still saving takes. Try again when they land.")
	}

	pluginDir := installedPluginDir()
	if !platform.DirExists(pluginDir) {
		return platform.Result{}, fmt.Errorf("Reel is not installed as an Omarchy plugin at %s", pluginDir)
	}
	if !platform.ToolAvailable("omarchy") {
		return platform.Result{}, errors.New("The omarchy command is not on PATH.")
	}

	fmt.Fprintln(os.Stderr, "== Reel: update ==")
	fmt.Fprintln(os.Stderr, "  updating "+pluginID)
	ok, err := runStreaming(ctx, "omarchy", "plugin", "update", pluginID, "--yes")
	if err != nil {
		return platform.Result{}, errors.New("could not run omarchy plugin update")
	}
	if !ok {
		return platform.Result{}, fmt.Errorf("omarchy plugin update failed for %s", pluginID)
	}

	installer := filepath.Join(pluginDir, "install.sh")
	if !platform.IsRegularFile(installer) {
		return platform.Result{}, fmt.Errorf("the updated plugin has no installer at %s", installer)
	}
	installArgs := []string{installer}
	// Without --binds, leave the installer interactive. It only asks when the
	// shortcut block is missing; an existing block is left alone.
	if binds {
		installArgs = append(installArgs, "--yes")
	}
	ok, err = runStreaming(ctx, "bash", installArgs...)
	if err != nil {
		return platform.Result{}, errors.New("could not run the updated Reel installer")
	}
	if !ok {
		return platform.Result{}, errors.New("the updated Reel installer failed")
	}

	// The cached check described the pre-update HEAD. Drop it so the next panel
	// look confirms the new commit without waiting for the hour.
	platform.RemoveQuiet(s.paths.Update)
	fmt.Fprintln(os.Stderr, "Reel updated.")
	return platform.Result{}, nil
}

// SwapMain switches a development install from a local branch to main tracking
// origin/main, then reinstall it.
func (s *Service) SwapMain(ctx context.Context, yes, binds bool) (platform.Result, error) {
	s.status.Reconcile()
	current := state.LoadStateOrIdle(s.paths).Status
	if current == state.StatusFinalizing {
		return platform.Result{}, errors.New("Reel is still finishing the last take. Try again in a moment.")
	}
	if current != state.StatusIdle {
		return platform.Result{}, errors.New("Stop the current take before switching Reel to main.")
	}
	if history.CountJobs(s.paths) > 0 {
		return platform.Result{}, errors.New("Reel is still saving takes. Try again when they land.")
	}

	pluginDir := installedPluginDir()
	if !platform.DirExists(pluginDir) {
		return platform.Result{}, fmt.Errorf("Reel is not installed as an Omarchy plugin at %s", pluginDir)
	}
	if !platform.PathExists(filepath.Join(pluginDir, ".git")) {
		return platform.Result{}, errors.New(
			"This install is not a git checkout. Reinstall Reel with `omarchy plugin add https://github.com/tahadx/reel.git --enable`.",
		)
	}
	if !platform.ToolAvailable("omarchy") {
		return platform.Result{}, errors.New("The omarchy command is not on PATH.")
	}

	urls, ok := fetchURLs(ctx, pluginDir, 10*time.Second)
	if !ok {
		return platform.Result{}, errors.New("The plugin checkout's remote URL could not be read.")
	}
	for _, url := range urls {
		if credentialBearingURL(url) {
			return platform.Result{}, errors.New(
				"The plugin checkout's remote URL carries credentials. Move them to a git credential helper and remove them from the URL.",
			)
		}
	}

	_, fetchErr := platform.RunStdoutWithinEnvContext(ctx,
		[]string{"GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -oBatchMode=yes"},
		30*time.Second,
		"git", "-C", pluginDir, "fetch", "--quiet", "origin", "main",
	)
	if fetchErr != nil {
		return platform.Result{}, errors.New("The plugin checkout's origin/main could not be fetched.")
	}
	originMain := shortRev(pluginDir, "origin/main")
	if originMain == "" {
		return platform.Result{}, errors.New("The plugin checkout has no origin/main branch.")
	}

	branch := currentBranch(pluginDir)
	if branch == "" {
		return platform.Result{}, errors.New("The plugin checkout's current branch could not be read.")
	}
	head := shortRev(pluginDir, "HEAD")
	if branch == "main" && !checkoutIsDirty(pluginDir) && head == originMain {
		// Keep the upstream honest even when the checkout is already current.
		_ = gitQuiet(ctx, pluginDir, "branch", "--set-upstream-to=origin/main", "main")
		return platform.Result{Text: "Reel is already on main at " + originMain + "."}, nil
	}

	if !yes {
		prompt := fmt.Sprintf(
			"Switch the installed Reel checkout from %s to origin/main (%s)? Local changes will be saved in a git stash, and local main commits in a backup branch.",
			branch, originMain,
		)
		confirmed, err := confirmSwitch(prompt)
		if err != nil {
			return platform.Result{}, err
		}
		if !confirmed {
			return platform.Result{}, errors.New("Cancelled; the plugin checkout was not changed.")
		}
	}

	fmt.Fprintln(os.Stderr, "== Reel: switch to main ==")
	switched, err := switchCheckoutToMain(ctx, pluginDir, branch, originMain)
	if err != nil {
		return platform.Result{}, err
	}
	for _, line := range switched {
		fmt.Fprintln(os.Stderr, line)
	}
	_, err = s.updatePlugin(ctx, binds)
	return platform.Result{}, err
}
