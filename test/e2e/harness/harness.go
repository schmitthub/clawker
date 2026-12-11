package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cpmanager "github.com/schmitthub/clawker/controlplane/manager"
	"github.com/schmitthub/clawker/internal/cmd/root"
	"github.com/schmitthub/clawker/internal/cmdutil"
	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/docker"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/testenv"
)

// EnsureNoControlPlane stops and removes any pre-existing CP container so the
// test's own bring-up creates a CP whose certs chain to THIS test env's
// freshly minted CLI CA (cpmanager.EnsureRunning seeds via
// auth.EnsureAuthMaterial before create). Reusing a foreign CP passes the
// mTLS-less healthz reuse probe but fails every admin RPC — its certs chain
// to another environment's CA. Call it after NewIsolatedFS, before the first
// command that bootstraps the CP. Best-effort: failures are logged, never
// fatal.
func EnsureNoControlPlane(t *testing.T, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cfg, err := config.NewConfig()
	if err != nil {
		t.Logf("harness: cp pre-clean: config: %v (skipping)", err)
		return
	}
	dc, err := docker.NewClient(ctx, cfg, logger.Nop())
	if err != nil {
		t.Logf("harness: cp pre-clean: docker client: %v (skipping)", err)
		return
	}
	defer func() { _ = dc.Close() }()
	if stopErr := cpmanager.Stop(ctx, dc); stopErr != nil {
		t.Logf("harness: cp pre-clean: cpmanager.Stop: %v (ignoring)", stopErr)
	}
}

// CleanupReport captures what infrastructure was running when cleanup ran.
// Tests can inspect this to fail if expected services were never started.
type CleanupReport struct {
	FirewallContainers int // count of purpose=firewall containers found
	CPContainers       int // count of purpose=controlplane containers found
	AgentContainers    int // count of test-labeled containers found
}

// Harness provides an isolated filesystem environment for integration tests.
// Each Run() creates a fresh Factory from Opts — mirroring a real CLI process.
type Harness struct {
	T    *testing.T
	Opts *FactoryOptions

	// Cleanup stores the cleanup report after the test environment is torn down.
	// Firewall tests can check this to fail if the stack was never running.
	Cleanup *CleanupReport
}

// docker ps arguments for requireNoLiveAgents.
const (
	liveAgentFilter = "label=" + consts.LabelPurpose + "=" + consts.PurposeAgent
	liveAgentFormat = `{{.Names}}` + "\t" + `{{.Label "` + consts.LabelTestName + `"}}`
)

// requireNoLiveAgents fails the test when a running agent container without
// the test label exists. The test's control plane shares the host's pinned
// BPF maps, so its cleanup `firewall down` would flush the live agents'
// container_map rows and open their egress until the host CP re-enrolls them.
func requireNoLiveAgents(t *testing.T) {
	t.Helper()
	out, err := exec.CommandContext(context.Background(), "docker", "ps",
		"--filter", liveAgentFilter, "--format", liveAgentFormat).Output()
	if err != nil {
		t.Fatalf("harness: list running agents: %v", err)
	}
	var live []string
	for line := range strings.Lines(strings.TrimSpace(string(out))) {
		name, testName, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if name != "" && testName == "" {
			live = append(live, name)
		}
	}
	if len(live) > 0 {
		t.Fatalf("harness: live agents %v: e2e shares the host's BPF pins and "+
			"its cleanup opens live agents; stop them first", live)
	}
}

// New builds a Harness whose FactoryOptions start at the zero baseline —
// every dependency mocked, no real CP or admin client. Each mutator opts
// one dependency into its real production wiring. Cleanup is populated by
// the harness at teardown.
func New(t *testing.T, mutators ...func(*FactoryOptions)) *Harness {
	t.Helper()
	opts := &FactoryOptions{
		Config:              nil,
		Client:              nil,
		ProjectManager:      nil,
		GitManager:          nil,
		HostProxy:           nil,
		SocketBridge:        nil,
		UseRealAdminClient:  false,
		UseRealControlPlane: false,
	}
	for _, mutate := range mutators {
		mutate(opts)
	}
	return &Harness{T: t, Opts: opts, Cleanup: nil}
}

// RunResult holds the outcome of a CLI command execution.
type RunResult struct {
	ExitCode int
	Err      error
	Stdout   string
	Stderr   string
	Factory  *cmdutil.Factory
}

// SetupResult holds the resolved paths from NewIsolatedFS.
type SetupResult struct {
	*testenv.Env
	ProjectDir string
}

// FSOptions allows overriding the project directory name.
type FSOptions struct {
	ProjectDir string // subdirectory name under base (default: "testproject")
}

// NewIsolatedFS creates an isolated test environment.
func (h *Harness) NewIsolatedFS(opts *FSOptions) *SetupResult {
	h.T.Helper()
	// Guard here, not in New: tests that build a Harness literal still come
	// through here before any env change or cleanup registration.
	requireNoLiveAgents(h.T)

	if opts == nil {
		opts = &FSOptions{}
	}
	if opts.ProjectDir == "" {
		opts.ProjectDir = "testproject"
	}

	// Read before testenv re-points HOME at the temp base.
	realHome, err := os.UserHomeDir()
	if err != nil {
		h.T.Fatalf("harness: resolving home dir: %v", err)
	}

	env := testenv.New(h.T)

	// Global images go under a test name, so a build in a test does not
	// replace the clawker:<tag> images of the host.
	h.T.Setenv(consts.EnvGlobalImageName, consts.NamePrefix+"-e2e")

	// testenv points DOCKER_CONFIG at an empty directory, so the docker CLI
	// does not find the plugins under the user's ~/.docker. Docker Desktop
	// installs `docker compose` only there. Link the plugin directory into
	// the isolated config so the monitor verbs keep compose. Contexts and
	// credentials stay isolated.
	plugins := filepath.Join(realHome, ".docker", "cli-plugins")
	_, statErr := os.Stat(plugins)
	switch {
	case statErr == nil:
		if linkErr := os.Symlink(plugins, filepath.Join(env.Dirs.DockerConfig, "cli-plugins")); linkErr != nil {
			h.T.Fatalf("harness: linking docker cli plugins: %v", linkErr)
		}
	case !os.IsNotExist(statErr):
		h.T.Fatalf("harness: checking docker cli plugins %s: %v", plugins, statErr)
	}

	projectDir := filepath.Join(env.Dirs.Base, opts.ProjectDir)
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		h.T.Fatalf("harness: creating project dir %s: %v", projectDir, err)
	}

	prevDir, err := os.Getwd()
	if err != nil {
		h.T.Fatalf("harness: getting cwd: %v", err)
	}
	if err := os.Chdir(projectDir); err != nil {
		h.T.Fatalf("harness: chdir to project dir: %v", err)
	}
	h.T.Cleanup(func() {
		_ = os.Chdir(prevDir)
	})

	// Dump log file on test failure (registered before Docker cleanup so it runs after).
	logDir := filepath.Join(env.Dirs.State, "logs")
	h.T.Cleanup(func() {
		if !h.T.Failed() {
			return
		}
		// consts.CPBootLogFile is intentionally absent: nothing writes it
		// yet (host-side manager logs land in the CLI log) — dumping it
		// would always ENOENT-skip and imply coverage that isn't there.
		for _, name := range []string{logger.DefaultLogFileName, consts.HostProxyLogFile, consts.ControlPlaneLogFile} {
			data, err := os.ReadFile(filepath.Join(logDir, name))
			if err != nil {
				continue
			}
			h.T.Logf("=== %s ===\n%s", name, string(data))
		}
	})

	// Single cleanup: daemons, firewall infra, then test-labeled resources.
	h.T.Cleanup(func() {
		cleanupTestEnvironment(h.T, h)
	})

	return &SetupResult{
		Env:        env,
		ProjectDir: projectDir,
	}
}

// Chdir changes the working directory and registers a cleanup to restore it.
func (r *SetupResult) Chdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("harness: chdir to %s: %v", dir, err)
	}
	t.Cleanup(func() { _ = os.Chdir(r.ProjectDir) })
}

// cleanupTestEnvironment is the single cleanup entrypoint for all e2e tests.
// Order: snapshot what's running → stop daemons → remove firewall infra → remove test-labeled resources.
// The snapshot is stored on h.Cleanup so tests can inspect it post-cleanup.
func cleanupTestEnvironment(t *testing.T, h *Harness) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	report := &CleanupReport{}

	// Snapshot infrastructure state BEFORE tearing anything down.
	firewallLabel := fmt.Sprintf("%s=%s", consts.LabelPurpose, consts.PurposeFirewall)
	cpLabel := fmt.Sprintf("%s=%s", consts.LabelPurpose, consts.PurposeControlPlane)
	testLabel := fmt.Sprintf("%s=%s", consts.LabelTestName, t.Name())

	if ids, err := dockerListByLabel(ctx, "container", firewallLabel); err == nil {
		report.FirewallContainers = len(ids)
	}
	if ids, err := dockerListByLabel(ctx, "container", cpLabel); err == nil {
		report.CPContainers = len(ids)
	}
	if ids, err := dockerListByLabel(ctx, "container", testLabel); err == nil {
		report.AgentContainers = len(ids)
	}
	h.Cleanup = report

	// 1. Stop daemons (via CLI so they use the test's isolated env vars).
	h.Run("firewall", "down")
	h.Run("host-proxy", "stop")

	// 2. Remove shared firewall infrastructure containers (not test-labeled).
	if ids, err := dockerListByLabel(ctx, "container", firewallLabel); err != nil {
		t.Logf("cleanup: docker ps firewall label=%s: %v (firewall containers may leak)", firewallLabel, err)
	} else if len(ids) > 0 {
		//nolint:gosec // label is derived from config accessors, not user input
		args := append([]string{"rm", "-f"}, ids...)
		if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
			t.Logf("cleanup: docker rm firewall: %s (%v)", strings.TrimSpace(string(out)), err)
		}
	}

	// 3. Remove control plane container if left running (not test-labeled).
	if ids, err := dockerListByLabel(ctx, "container", cpLabel); err != nil {
		t.Logf("cleanup: docker ps control plane label=%s: %v (control plane containers may leak)", cpLabel, err)
	} else if len(ids) > 0 {
		//nolint:gosec // label is derived from config accessors, not user input
		args := append([]string{"rm", "-f"}, ids...)
		if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
			t.Logf("cleanup: docker rm control plane: %s (%v)", strings.TrimSpace(string(out)), err)
		}
	}

	// 4. Remove test-labeled containers, volumes, networks.
	label := testLabel

	if ids, err := dockerListByLabel(ctx, "container", label); err != nil {
		t.Logf("cleanup: docker ps label=%s: %v (containers may leak)", label, err)
	} else if len(ids) > 0 {
		//nolint:gosec // label is derived from t.Name(), not user input
		args := append([]string{"rm", "-f"}, ids...)
		if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
			t.Logf("cleanup: docker rm: %s (%v)", strings.TrimSpace(string(out)), err)
		}
	}

	if ids, err := dockerListByLabel(ctx, "volume", label); err != nil {
		t.Logf("cleanup: docker volume ls label=%s: %v (volumes may leak)", label, err)
	} else if len(ids) > 0 {
		//nolint:gosec // label is derived from t.Name(), not user input
		args := append([]string{"volume", "rm", "-f"}, ids...)
		if out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
			t.Logf("cleanup: docker volume rm: %s (%v)", strings.TrimSpace(string(out)), err)
		}
	}

	if ids, err := dockerListByLabel(ctx, "network", label); err != nil {
		t.Logf("cleanup: docker network ls label=%s: %v (networks may leak)", label, err)
	} else if len(ids) > 0 {
		for _, id := range ids {
			//nolint:gosec // id comes from docker ls output
			if out, err := exec.CommandContext(ctx, "docker", "network", "rm", id).CombinedOutput(); err != nil {
				t.Logf("cleanup: docker network rm %s: %s (%v)", id, strings.TrimSpace(string(out)), err)
			}
		}
	}

	// 5. Remove test-labeled images (built through the harness client, which
	// stamps LabelConfig.Default onto images too). Last: image removal fails
	// while a container still references the image.
	if ids, err := dockerListByLabel(ctx, "image", label); err != nil {
		t.Logf("cleanup: docker images label=%s: %v (images may leak)", label, err)
	} else if len(ids) > 0 {
		args := append([]string{"rmi", "-f"}, ids...)
		out, rmiErr := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if rmiErr != nil {
			t.Logf("cleanup: docker rmi: %s (%v)", strings.TrimSpace(string(out)), rmiErr)
		}
	}
}

// dockerListByLabel returns IDs of Docker resources matching a label filter.
// Returns an error when `docker` fails to execute so callers can surface the
// underlying reason (daemon down, permission denied) instead of silently
// assuming "nothing to clean", which would leak resources into the next test.
func dockerListByLabel(ctx context.Context, resourceType, label string) ([]string, error) {
	var cmd *exec.Cmd
	switch resourceType {
	case "container":
		cmd = exec.CommandContext(ctx, "docker", "ps", "-aq", "--filter", "label="+label)
	case "volume":
		cmd = exec.CommandContext(ctx, "docker", "volume", "ls", "-q", "--filter", "label="+label)
	case "network":
		cmd = exec.CommandContext(ctx, "docker", "network", "ls", "-q", "--filter", "label="+label)
	case "image":
		//nolint:gosec // label is derived from t.Name(), not user input
		cmd = exec.CommandContext(ctx, "docker", "images", "-q", "--filter", "label="+label)
	default:
		return nil, fmt.Errorf("dockerListByLabel: unsupported resource type %q", resourceType)
	}

	out, err := cmd.Output()
	if err != nil {
		// Include stderr from docker on ExitError so the failure mode is
		// visible in test logs (e.g. "Cannot connect to the Docker daemon").
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			return nil, fmt.Errorf("docker %s: %w: %s", resourceType, err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("docker %s: %w", resourceType, err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var ids []string
	seen := map[string]bool{} // docker images -q repeats an ID per tag
	for _, line := range lines {
		if id := strings.TrimSpace(line); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// RequireServicesWereRunning fails the test if the cleanup report shows
// that the specified services were not running. Callers specify which
// services they expect — tests using fakes don't call this at all.
//
// Valid service names: "firewall", "controlplane".
func (h *Harness) RequireServicesWereRunning(t *testing.T, services ...string) {
	t.Helper()
	if h.Cleanup == nil {
		t.Fatal("RequireServicesWereRunning called but cleanup has not run yet")
	}
	for _, svc := range services {
		switch svc {
		case "firewall":
			if h.Cleanup.FirewallContainers == 0 {
				t.Fatal(
					"firewall stack was not running during this test (no firewall containers found at cleanup) — test results are invalid",
				)
			}
		case "controlplane":
			if h.Cleanup.CPContainers == 0 {
				t.Fatal(
					"control plane was not running during this test (no CP container found at cleanup) — test results are invalid",
				)
			}
		default:
			t.Fatalf("RequireServicesWereRunning: unknown service %q", svc)
		}
	}
}

// Run creates a fresh Factory and executes a CLI command through the full
// root.NewCmdRoot Cobra pipeline — each call is a fresh process.
func (h *Harness) Run(args ...string) *RunResult {
	h.T.Helper()

	f, _, out, errOut := NewFactory(h.T, h.Opts)

	rootCmd, err := root.NewCmdRoot(f, "test", "test")
	if err != nil {
		return &RunResult{ExitCode: 1, Err: err, Stderr: err.Error()}
	}

	rootCmd.SilenceErrors = true
	rootCmd.SetArgs(args)

	cmd, err := rootCmd.ExecuteC()

	exitCode := 0
	if err != nil {
		if errors.Is(err, cmdutil.SilentError) {
			// Already displayed
		} else {
			cs := f.IOStreams.ColorScheme()
			fmt.Fprintf(f.IOStreams.ErrOut, "%s %s\n", cs.FailureIcon(), err)
			if cmd != nil {
				var flagErr *cmdutil.FlagError
				if errors.As(err, &flagErr) {
					fmt.Fprintln(f.IOStreams.ErrOut, cmd.UsageString())
				}
			}
		}

		var exitErr *cmdutil.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.Code
		} else {
			exitCode = 1
		}
	}

	return &RunResult{
		ExitCode: exitCode,
		Err:      err,
		Stdout:   out.String(),
		Stderr:   errOut.String(),
		Factory:  f,
	}
}

// RunInContainer runs a command inside a fresh container and returns the result.
// The container starts, runs the command, and is automatically removed.
func (h *Harness) RunInContainer(agent string, cmd ...string) *RunResult {
	h.T.Helper()
	args := []string{"container", "run", "--rm", "--agent", agent, "@"}
	args = append(args, cmd...)
	return h.Run(args...)
}

// ExecInContainer runs a command inside an existing container as the
// unprivileged container user (consts.ContainerUser).
func (h *Harness) ExecInContainer(agent string, cmd ...string) *RunResult {
	h.T.Helper()
	base := []string{"container", "exec", "--user", consts.ContainerUser, "--agent", agent}
	args := make([]string, 0, len(base)+len(cmd))
	args = append(args, base...)
	args = append(args, cmd...)
	return h.Run(args...)
}

// ExecInContainerAsRoot runs a command inside an existing container as root.
func (h *Harness) ExecInContainerAsRoot(agent string, cmd ...string) *RunResult {
	h.T.Helper()
	args := []string{"container", "exec", "--agent", agent}
	args = append(args, cmd...)
	return h.Run(args...)
}
