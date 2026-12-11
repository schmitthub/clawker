// Package testenv provides unified, progressively-configured test environments
// for isolated filesystem tests. It creates temp directories for all four XDG
// categories (config, data, state, cache), sets the corresponding CLAWKER_*_DIR
// env vars, and optionally wires up a real config.Config and/or ProjectManager.
//
// Usage:
//
//	// Just isolated dirs (storage tests):
//	env := testenv.New(t)
//	env.Dirs.Data // absolute path
//
//	// With real config (config mutation tests):
//	env := testenv.New(t, testenv.WithConfig())
//	env.Config() // config.Config backed by temp dirs
//
//	// With real project manager (project tests):
//	env := testenv.New(t, testenv.WithProjectManager(nil))
//	env.ProjectManager() // project.ProjectManager
//	env.Config()         // also available — PM implies Config
package testenv

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/project"
)

// IsolatedDirs holds the four XDG-style directory paths created for the test.
type IsolatedDirs struct {
	Base         string // temp root (parent of all dirs)
	Config       string // CLAWKER_CONFIG_DIR
	Data         string // CLAWKER_DATA_DIR
	State        string // CLAWKER_STATE_DIR
	Cache        string // CLAWKER_CACHE_DIR
	DockerConfig string // DOCKER_CONFIG — the docker CLI's own config dir
}

// Env is a unified test environment with isolated directories and optional
// higher-level capabilities (config, project manager).
type Env struct {
	Dirs IsolatedDirs

	config         config.Config
	projectManager project.ProjectManager
}

// Option configures an Env during construction.
type Option func(t *testing.T, e *Env)

// WithConfig creates a real config.Config backed by the isolated directories.
// The config is available via env.Config().
func WithConfig() Option {
	return func(t *testing.T, e *Env) {
		t.Helper()
		if e.config != nil {
			return // already created (e.g. by WithProjectManager)
		}
		// ErrNotInProject is the normal "no registered project" condition and
		// degrades to an empty walk-up anchor; any other error is a real
		// registry/storage failure and must fail the test loudly.
		root, err := e.Registry(t).CurrentRoot()
		if err != nil && !errors.Is(err, project.ErrNotInProject) {
			t.Fatalf("testenv: resolving project root: %v", err)
		}
		mainRoot, err := project.MainRoot(e.Registry(t), root)
		if err != nil {
			t.Fatalf("testenv: resolving main project root: %v", err)
		}
		rootOpt := config.WithProjectRoot(root)
		if mainRoot != root {
			rootOpt = config.WithWorktreeOf(mainRoot)
		}
		cfg, err := config.NewConfig(rootOpt)
		if err != nil {
			t.Fatalf("testenv: creating config: %v", err)
		}
		e.config = cfg
	}
}

// WithProjectManager creates a real project.ProjectManager backed by the
// isolated directories. Implies WithConfig. Pass nil for gitFactory if
// worktree operations are not needed.
func WithProjectManager(gitFactory project.GitManagerFactory) Option {
	return func(t *testing.T, e *Env) {
		t.Helper()
		// Ensure config is created first.
		WithConfig()(t, e)

		mgr, err := project.NewProjectManager(logger.Nop(), gitFactory, e.config.ProjectName(), e.Registry(t))
		if err != nil {
			t.Fatalf("testenv: creating project manager: %v", err)
		}
		e.projectManager = mgr
	}
}

// Registry constructs a fresh project registry facade over the isolated data
// directory (resolved from the CLAWKER_DATA_DIR env var New sets). Fresh per
// call on purpose: the constructor is the load, so tests that seed registry
// YAML must construct the registry afterwards.
//
//nolint:ireturn // returns the project.Registry domain interface by design — its impl stays package-private
func (e *Env) Registry(t *testing.T) project.Registry {
	t.Helper()
	reg, err := project.NewRegistry()
	if err != nil {
		t.Fatalf("testenv: creating project registry: %v", err)
	}
	return reg
}

// New creates an isolated test environment. It:
//  1. Creates temp directories for config, data, state, and cache
//  2. Sets HOME to the temp base and creates ~/.claude/
//  3. Sets CLAWKER_CONFIG_DIR, CLAWKER_DATA_DIR, CLAWKER_STATE_DIR,
//     CLAWKER_CACHE_DIR env vars (restored on test cleanup)
//  4. Applies any options (WithConfig, WithProjectManager)
func New(t *testing.T, opts ...Option) *Env {
	t.Helper()

	// Resolve symlinks on the base temp dir so paths match os.Getwd()
	// after chdir (macOS: /var → /private/var).
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("testenv: resolving temp dir symlinks: %v", err)
	}

	dirs := IsolatedDirs{
		Base:         base,
		Config:       filepath.Join(base, "config"),
		Data:         filepath.Join(base, "data"),
		State:        filepath.Join(base, "state"),
		Cache:        filepath.Join(base, "cache"),
		DockerConfig: filepath.Join(base, "docker"),
	}

	for _, dir := range []string{dirs.Config, dirs.Data, dirs.State, dirs.Cache, dirs.DockerConfig} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("testenv: creating dir %s: %v", dir, err)
		}
	}

	t.Setenv("HOME", base)

	// Create minimal ~/.claude/ so container init can find host config dir.
	if err := os.MkdirAll(filepath.Join(base, consts.ClaudeDir), 0o755); err != nil {
		t.Fatalf("testenv: creating .claude dir: %v", err)
	}

	t.Setenv(consts.EnvConfigDir, dirs.Config)
	t.Setenv(consts.EnvDataDir, dirs.Data)
	t.Setenv(consts.EnvStateDir, dirs.State)
	t.Setenv(consts.EnvCacheDir, dirs.Cache)

	// Docker daemon-address resolution reads all three of these, so a
	// developer's own daemon — a rootless socket, a remote context — would
	// otherwise decide what a test resolves. DockerConfig is pointed at an
	// empty directory rather than cleared: a test that wants a context seeds
	// one there, and every other test sees a host with no docker config.
	t.Setenv(consts.EnvDockerHost, "")
	t.Setenv(consts.EnvDockerContext, "")
	t.Setenv(consts.EnvDockerConfig, dirs.DockerConfig)

	env := &Env{Dirs: dirs}

	for _, opt := range opts {
		opt(t, env)
	}

	return env
}

// ConfigFile identifies a configuration file type and its canonical location.
type ConfigFile int

const (
	// ProjectConfig writes .clawker.yaml to the given directory (dotfile placement).
	ProjectConfig ConfigFile = iota
	// ProjectConfigLocal writes .clawker.local.yaml to the given directory (highest priority).
	ProjectConfigLocal
	// Settings writes settings.yaml to the config directory.
	Settings
	// EgressRules writes egress-rules.yaml to the state directory.
	EgressRules
	// ProjectRegistry writes registry.yaml to the data directory.
	ProjectRegistry
)

// configFileInfo maps a ConfigFile to its filename and directory resolution.
type configFileInfo struct {
	filename func() string                // canonical filename
	dir      func(e *Env) (string, error) // target directory (nil = use caller-provided dir)
	dotfile  bool                         // prepend "." to filename
}

// Every entry states all three attributes: a nil dir means "the caller supplies
// the directory" and dotfile records the leading-dot placement, so the table
// reads as a complete description of each file's canonical location. A dir
// resolved through a consts accessor rather than an Env field is one the
// production store discovers through that same accessor — seeding anywhere else
// writes a file the store under test never reads.
var configFiles = map[ConfigFile]configFileInfo{
	ProjectConfig: {
		filename: func() string { return consts.ProjectConfigFile },
		dir:      nil,
		dotfile:  true,
	},
	ProjectConfigLocal: {
		filename: func() string { return consts.ProjectLocalConfigFile },
		dir:      nil,
		dotfile:  true,
	},
	Settings: {
		filename: func() string { return consts.SettingsFile },
		dir:      func(e *Env) (string, error) { return e.Dirs.Config, nil },
		dotfile:  false,
	},
	EgressRules: {
		filename: func() string { return consts.EgressRulesFile },
		// The rules store discovers this file under the firewall subdir of the
		// data dir (cfg.FirewallDataSubdir()), not the state dir. Resolved
		// through the same accessor, which honors the CLAWKER_DATA_DIR this env
		// sets and creates the subdir.
		dir:     func(_ *Env) (string, error) { return consts.FirewallDataSubdir() },
		dotfile: false,
	},
	ProjectRegistry: {
		filename: func() string { return consts.RegistryFile },
		dir:      func(e *Env) (string, error) { return e.Dirs.Data, nil },
		dotfile:  false,
	},
}

// WriteYAML writes YAML content to the canonical location for the given file type.
//
// For project config files (ProjectConfig, ProjectConfigLocal), dir specifies
// the project directory where the dotfile will be created. For all other file
// types, dir is ignored and the appropriate XDG directory is used.
//
//	env.WriteYAML(t, testenv.ProjectConfig, projectDir, `agent: { claude_code: { config: { strategy: fresh } } }`)
//	env.WriteYAML(t, testenv.Settings, "", `firewall: { enable: false }`)
func (e *Env) WriteYAML(t *testing.T, file ConfigFile, dir string, content string) {
	t.Helper()

	info, ok := configFiles[file]
	if !ok {
		t.Fatalf("testenv: unknown ConfigFile %d", file)
	}

	targetDir := dir
	if info.dir != nil {
		resolved, err := info.dir(e)
		if err != nil {
			t.Fatalf("testenv: resolving target dir for %s: %v", info.filename(), err)
		}
		targetDir = resolved
	}
	if targetDir == "" {
		t.Fatalf("testenv: WriteYAML(%d) requires a dir argument for project config files", file)
	}

	filename := info.filename()
	if info.dotfile {
		filename = "." + filename
	}

	path := filepath.Join(targetDir, filename)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("testenv: creating parent dir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("testenv: writing %s: %v", path, err)
	}
}

// Config returns the config.Config. Panics if WithConfig (or
// WithProjectManager) was not passed to New.
func (e *Env) Config() config.Config {
	if e.config == nil {
		panic("testenv: Config() called but WithConfig() was not applied — pass testenv.WithConfig() to testenv.New()")
	}
	return e.config
}

// ProjectManager returns the project.ProjectManager. Panics if
// WithProjectManager was not passed to New.
func (e *Env) ProjectManager() project.ProjectManager {
	if e.projectManager == nil {
		//nolint:forbidigo // panic-on-unconfigured-access is this test-only package's documented contract (see CLAUDE.md): there is no error to return, only a test-wiring bug to surface immediately
		panic(
			"testenv: ProjectManager() called but WithProjectManager() was not applied — pass testenv.WithProjectManager() to testenv.New()",
		)
	}
	return e.projectManager
}
