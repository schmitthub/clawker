// Package init provides the project initialization subcommand.
package init

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/schmitthub/clawker/internal/auth"
	"github.com/schmitthub/clawker/internal/bundler"
	"github.com/schmitthub/clawker/internal/cmd/project/shared"
	"github.com/schmitthub/clawker/internal/cmdutil"
	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/project"
	"github.com/schmitthub/clawker/internal/storage"
	"github.com/schmitthub/clawker/internal/storeui"
	"github.com/schmitthub/clawker/internal/tui"
)

const (
	actionSave      = "Save and get started"
	actionCustomize = "Customize this preset"
)

// fieldPathHarness is the dotted config path of the default-harness selection
// key shown in the customize browser.
const fieldPathHarness = "build.harness"

// VCS provider constants.
const (
	vcsGitHub    = "github"
	vcsGitLab    = "gitlab"
	vcsBitbucket = "bitbucket"
)

// VCS protocol constants.
const (
	protoHTTPS = "https"
	protoSSH   = "ssh"
)

// vcsProviderDomains maps VCS provider keys to the HTTPS domains they require.
var vcsProviderDomains = map[string][]string{
	vcsGitHub:    {"github.com", "api.github.com"},
	vcsGitLab:    {"gitlab.com", "registry.gitlab.com"},
	vcsBitbucket: {"bitbucket.org", "api.bitbucket.org"},
}

// vcsSSHHosts maps VCS provider keys to the host that needs a port 22 rule.
var vcsSSHHosts = map[string]string{
	vcsGitHub:    "github.com",
	vcsGitLab:    "gitlab.com",
	vcsBitbucket: "bitbucket.org",
}

// vcsProviders returns the valid --vcs flag values.
func vcsProviders() []string { return []string{vcsGitHub, vcsGitLab, vcsBitbucket} }

// vcsProtocols returns the valid --git-protocol flag values.
func vcsProtocols() []string { return []string{protoHTTPS, protoSSH} }

// vcsSettings holds resolved VCS configuration from wizard or flags.
type vcsSettings struct {
	Provider   string // github, gitlab, bitbucket
	Protocol   string // https, ssh
	ForwardGPG bool
}

// defaultVCSSettings returns the defaults for non-interactive mode.
func defaultVCSSettings() vcsSettings {
	return vcsSettings{Provider: vcsGitHub, Protocol: protoHTTPS, ForwardGPG: true}
}

// The SSH egress rule's fixed port.
const vcsSSHPort = "22"

// Project-config key segments the VCS wiring addresses.
const (
	keySecurity       = "security"
	keyFirewall       = "firewall"
	keyAddDomains     = "add_domains"
	keyRules          = "rules"
	keyGitCredentials = "git_credentials"
	keyForwardGPG     = "forward_gpg"
)

// The VCS-derived store keys, as the segment slices every store verb takes.
func firewallAddDomainsKey() []string { return []string{keySecurity, keyFirewall, keyAddDomains} }
func firewallRulesKey() []string      { return []string{keySecurity, keyFirewall, keyRules} }
func forwardGPGKey() []string         { return []string{keySecurity, keyGitCredentials, keyForwardGPG} }

// applyVCSToProject writes the VCS provider's configuration into the project
// store by key, the canonical Set(key, value) way — never a whole-struct
// read-mutate-write:
//   - merges the provider's domains into security.firewall.add_domains
//   - if SSH: appends a port-22 EgressRule to security.firewall.rules
//   - if GPG disabled: sets security.git_credentials.forward_gpg = false
//
// Each Set marks only its key dirty; the later store.WriteTo persists them.
func applyVCSToProject(store *storage.Store[config.Project], s vcsSettings) error {
	if err := mergeVCSDomains(store, s.Provider); err != nil {
		return err
	}
	if s.Protocol == protoSSH {
		if err := appendVCSSSHRule(store, s.Provider); err != nil {
			return err
		}
	}
	// GPG: disable forwarding when requested (the schema default is true).
	if !s.ForwardGPG {
		if err := store.Set(forwardGPGKey(), false); err != nil {
			return fmt.Errorf("disabling forward_gpg: %w", err)
		}
	}
	return nil
}

// mergeVCSDomains merges the provider's HTTPS domains into the project's
// security.firewall.add_domains, preserving (and deduping against) any the
// preset already declared.
func mergeVCSDomains(store *storage.Store[config.Project], provider string) error {
	// A preset that declares no add_domains leaves the key unset — nothing to
	// merge against, not a failure.
	domains, err := storage.Get[[]string](store, firewallAddDomainsKey()...)
	if err != nil && !errors.Is(err, storage.ErrKeyNotFound) {
		return fmt.Errorf("reading add_domains: %w", err)
	}
	existing := make(map[string]bool, len(domains))
	for _, d := range domains {
		existing[d] = true
	}
	merged := false
	for _, d := range vcsProviderDomains[provider] {
		if !existing[d] {
			domains = append(domains, d)
			merged = true
		}
	}
	if !merged {
		// The preset already declares every domain this provider needs (or
		// the provider contributes none) — nothing to stage. Setting the
		// unchanged value back would be a no-op write at best, and a nil
		// value on an unset key at worst.
		return nil
	}
	if err = store.Set(firewallAddDomainsKey(), domains); err != nil {
		return fmt.Errorf("setting add_domains: %w", err)
	}
	return nil
}

// appendVCSSSHRule appends a port-22 allow rule for the provider's SSH host to
// the project's security.firewall.rules.
func appendVCSSSHRule(store *storage.Store[config.Project], provider string) error {
	// A preset that declares no explicit rules leaves the key unset — this
	// rule is then the first, not a failure.
	rules, err := storage.Get[[]config.EgressRule](store, firewallRulesKey()...)
	if err != nil && !errors.Is(err, storage.ErrKeyNotFound) {
		return fmt.Errorf("reading firewall rules: %w", err)
	}
	rules = append(rules, config.EgressRule{
		Dst:                   vcsSSHHosts[provider],
		Port:                  vcsSSHPort,
		Proto:                 protoSSH,
		Action:                config.EgressActionAllow,
		PathRules:             nil,
		PathDefault:           "",
		InsecureSkipTLSVerify: false,
	})
	if err = store.Set(firewallRulesKey(), rules); err != nil {
		return fmt.Errorf("setting firewall rules: %w", err)
	}
	return nil
}

// IsValidVCSProvider checks if a string is a valid --vcs value.
func IsValidVCSProvider(s string) bool {
	return slices.Contains(vcsProviders(), s)
}

// IsValidGitProtocol checks if a string is a valid --git-protocol value.
func IsValidGitProtocol(s string) bool {
	return slices.Contains(vcsProtocols(), s)
}

// VCSProviderNames returns valid provider names for error messages.
func VCSProviderNames() []string { return vcsProviders() }

// GitProtocolNames returns valid protocol names for error messages.
func GitProtocolNames() []string { return vcsProtocols() }

// ProjectInitOptions contains the options for the project init command.
type ProjectInitOptions struct {
	IOStreams      *iostreams.IOStreams
	TUI            *tui.TUI
	Config         func() (config.Config, error)
	Logger         func() (*logger.Logger, error)
	ProjectManager func() (project.ProjectManager, error)

	Name        string // Positional arg: project name
	Preset      string // --preset flag: select a preset by name
	VCS         string // --vcs flag: github|gitlab|bitbucket
	GitProtocol string // --git-protocol flag: https|ssh
	NoGPG       bool   // --no-gpg flag: disable GPG forwarding
	Force       bool
	Yes         bool // Non-interactive mode
}

// NewCmdProjectInit creates the project init command.
func NewCmdProjectInit(f *cmdutil.Factory, runF func(context.Context, *ProjectInitOptions) error) *cobra.Command {
	opts := &ProjectInitOptions{
		IOStreams:      f.IOStreams,
		TUI:            f.TUI,
		Config:         f.Config,
		Logger:         f.Logger,
		ProjectManager: f.ProjectManager,
	}

	cmd := &cobra.Command{
		Use:   "init [project-name]",
		Short: "Initialize a new project or configuration file",
		Long: `Creates a project configuration file in the current directory.

When run at a project root, performs full project setup: creates config and
.clawkerignore files, and registers the project. When run inside an existing
project subdirectory, creates a layer config file that overrides the root config
for that subdirectory — skipping registration and ignore file creation.

Provides language-based presets for quick setup, plus a "Build from scratch" path
that walks through each config field step by step.

If no project name is provided, you will be prompted to enter one (or accept the
current directory name as the default).

Use --yes/-y to skip all prompts (defaults to Bare preset with GitHub HTTPS).
Combine --yes with --preset, --vcs, --git-protocol, and --no-gpg for full control.`,
		Example: `  # Interactive setup with preset picker and VCS config
  clawker project init

  # Non-interactive with Bare preset defaults
  clawker project init --yes

  # Non-interactive with a specific preset and VCS
  clawker project init --yes --preset Go --vcs github
  clawker project init --yes --preset Python --vcs gitlab --git-protocol ssh

  # Non-interactive with SSH and GPG disabled
  clawker project init --yes --preset Rust --vcs github --git-protocol ssh --no-gpg

  # Overwrite existing configuration
  clawker project init --force`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				opts.Name = args[0]
			}
			if opts.Preset != "" && !opts.Yes {
				return cmdutil.FlagErrorf("--preset requires --yes")
			}
			if (opts.VCS != "" || opts.GitProtocol != "" || opts.NoGPG) && !opts.Yes {
				return cmdutil.FlagErrorf("--vcs, --git-protocol, and --no-gpg require --yes")
			}
			if opts.VCS != "" && !IsValidVCSProvider(opts.VCS) {
				return cmdutil.FlagErrorf(
					"invalid --vcs value %q; valid: %s",
					opts.VCS,
					strings.Join(vcsProviders(), ", "),
				)
			}
			if opts.GitProtocol != "" && !IsValidGitProtocol(opts.GitProtocol) {
				return cmdutil.FlagErrorf(
					"invalid --git-protocol value %q; valid: %s",
					opts.GitProtocol,
					strings.Join(vcsProtocols(), ", "),
				)
			}
			if runF != nil {
				return runF(cmd.Context(), opts)
			}
			return Run(cmd.Context(), opts)
		},
	}

	cmd.Flags().BoolVarP(&opts.Force, "force", "f", false, "Overwrite existing configuration files")
	cmd.Flags().BoolVarP(&opts.Yes, "yes", "y", false, "Non-interactive mode, accept all defaults")
	cmd.Flags().StringVar(&opts.Preset, "preset", "", "Select a language preset (requires --yes)")
	cmd.Flags().StringVar(&opts.VCS, "vcs", "", "VCS provider: github, gitlab, bitbucket (requires --yes)")
	cmd.Flags().StringVar(&opts.GitProtocol, "git-protocol", "", "Git protocol: https, ssh (requires --yes)")
	cmd.Flags().BoolVar(&opts.NoGPG, "no-gpg", false, "Disable GPG agent forwarding (requires --yes)")

	cmd.RegisterFlagCompletionFunc( //nolint:errcheck,gosec // only errors on a programmer mistake (flag must exist); flags are defined above
		"preset",
		func(_ *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return PresetCompletions(), cobra.ShellCompDirectiveNoFileComp
		},
	)
	cmd.RegisterFlagCompletionFunc( //nolint:errcheck,gosec // only errors on a programmer mistake (flag must exist); flags are defined above
		"vcs",
		func(_ *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return VCSCompletions(), cobra.ShellCompDirectiveNoFileComp
		},
	)
	cmd.RegisterFlagCompletionFunc( //nolint:errcheck,gosec // only errors on a programmer mistake (flag must exist); flags are defined above
		"git-protocol",
		func(_ *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return GitProtocolCompletions(), cobra.ShellCompDirectiveNoFileComp
		},
	)

	return cmd
}

// Run executes the project init command logic.
func Run(ctx context.Context, opts *ProjectInitOptions) error {
	// CLI is root of trust for its own crypto. Ensure auth material
	// (auth CA + signing key + server cert + client cert + JWK) exists
	// on disk at project init time — every downstream clawker operation
	// that talks to the CP relies on it. Idempotent.
	if err := auth.EnsureAuthMaterial(); err != nil {
		return fmt.Errorf("ensure auth material: %w", err)
	}

	if opts.Yes || !opts.IOStreams.IsInteractive() {
		return runNonInteractive(ctx, opts)
	}
	return runInteractive(ctx, opts)
}

// PresetCompletions builds cobra.Completion values from config.Presets()
// for shell completion of the --preset flag.
func PresetCompletions() []cobra.Completion {
	presets := config.Presets()
	completions := make([]cobra.Completion, 0, len(presets))
	for _, p := range presets {
		if p.AutoCustomize {
			continue // "Build from scratch" is interactive-only
		}
		completions = append(completions, cobra.CompletionWithDesc(p.Name, p.Description))
	}
	return completions
}

// VCSCompletions returns cobra completions for the --vcs flag.
func VCSCompletions() []cobra.Completion {
	return []cobra.Completion{
		cobra.CompletionWithDesc(vcsGitHub, "GitHub (github.com)"),
		cobra.CompletionWithDesc(vcsGitLab, "GitLab (gitlab.com)"),
		cobra.CompletionWithDesc(vcsBitbucket, "Bitbucket (bitbucket.org)"),
	}
}

// GitProtocolCompletions returns cobra completions for the --git-protocol flag.
func GitProtocolCompletions() []cobra.Completion {
	return []cobra.Completion{
		cobra.CompletionWithDesc(protoHTTPS, "HTTPS credential forwarding"),
		cobra.CompletionWithDesc(protoSSH, "SSH key authentication"),
	}
}

// wizardContext captures external state needed by wizard field definitions.
type wizardContext struct {
	configExists   bool
	force          bool
	inSubdir       bool
	nameDefault    string
	configFileName string
	presets        []config.Preset
}

// overwriteDeclined returns true when the overwrite field was answered "no".
func overwriteDeclined(vals tui.WizardValues) bool {
	return vals["overwrite"] == "no"
}

// initEnv holds the resolved dependencies and derived state shared by both
// the interactive and non-interactive init paths.
type initEnv struct {
	log               *logger.Logger
	cfg               config.Config
	pm                project.ProjectManager
	wd                string
	dirName           string
	configFileName    string
	configExists      bool
	projectName       string // default name (may be overridden by wizard)
	inSubdir          bool   // CWD is inside an existing registered project
	parentProjectName string // name of the parent project (when inSubdir)
}

// resolveInitEnv resolves factory lazy closures, bootstraps settings, and
// computes derived state that both runInteractive and runNonInteractive need.
func resolveInitEnv(ctx context.Context, opts *ProjectInitOptions) (*initEnv, error) {
	log, err := opts.Logger()
	if err != nil {
		return nil, fmt.Errorf("initializing logger: %w", err)
	}

	wd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get working directory: %w", err)
	}

	cfg, err := opts.Config()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}

	pm, err := opts.ProjectManager()
	if err != nil {
		return nil, fmt.Errorf("initializing project manager: %w", err)
	}

	// Ensure settings.yaml exists with schema defaults. The store persists
	// only explicit mutations, so when discovery found no settings file the
	// defaults layer must be marked for write (MarkSeedForWrite) before
	// Write() materializes it. An existing file is left untouched.
	settingsStore := cfg.SettingsStore()
	hasSettingsFile := false
	for _, l := range settingsStore.Layers() {
		if l.Path != "" {
			hasSettingsFile = true
			break
		}
	}
	if !hasSettingsFile {
		settingsStore.MarkSeedForWrite()
		if bsErr := settingsStore.Write(); bsErr != nil {
			log.Warn().Err(bsErr).Msg("settings bootstrap failed")
			fmt.Fprintf(opts.IOStreams.ErrOut, "Warning: could not create settings file: %s\n", bsErr)
		}
	}

	configFileName := "." + cfg.ProjectConfigFileName()
	configExists := shared.HasLocalProjectConfig(cfg, wd)

	absPath, err := filepath.Abs(wd)
	if err != nil {
		return nil, fmt.Errorf("failed to get absolute path: %w", err)
	}
	dirName := filepath.Base(absPath)

	projectName := cmdutil.ProjectSlugify(dirName)
	if opts.Name != "" {
		projectName = cmdutil.ProjectSlugify(opts.Name)
	}

	env := &initEnv{
		log:            log,
		cfg:            cfg,
		pm:             pm,
		wd:             wd,
		dirName:        dirName,
		configFileName: configFileName,
		configExists:   configExists,
		projectName:    projectName,
	}

	// Ask the ProjectManager — the one true oracle of projects — if CWD
	// is inside a registered project. If yes and we're not at the root,
	// this is a subdir init. We do not question its wisdom with path tricks.
	if proj, projErr := pm.CurrentProject(ctx); projErr == nil && proj.RepoPath() != wd {
		// A config file in a worktree is not read: commands in a worktree use
		// the project files of the main root.
		if branch := worktreeBranchOf(proj, wd, log); branch != "" {
			return nil, fmt.Errorf(
				"this directory is in worktree %q of project %q: the project config is at %s; "+
					"run 'clawker project edit' to change it",
				branch, proj.Name(), proj.RepoPath(),
			)
		}
		env.inSubdir = true
		env.parentProjectName = proj.Name()
		log.Debug().Str("parent", proj.Name()).Msg("detected project subdirectory")
	}

	return env, nil
}

// worktreeBranchOf returns the branch of the recorded worktree of proj that
// contains dir, or "" when dir is not in a worktree.
func worktreeBranchOf(proj project.Project, dir string, log *logger.Logger) string {
	record, err := proj.Record()
	if err != nil {
		log.Debug().Err(err).Msg("project record not available for the worktree check")
		return ""
	}
	resolve := func(p string) string {
		if resolved, evalErr := filepath.EvalSymlinks(p); evalErr == nil {
			return resolved
		}
		return filepath.Clean(p)
	}
	dir = resolve(dir)
	for branch, wt := range record.Worktrees {
		if wt.Path == "" {
			continue
		}
		rel, relErr := filepath.Rel(resolve(wt.Path), dir)
		if relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return branch
		}
	}
	return ""
}

// runInteractive runs the preset-based interactive flow.
func runInteractive(ctx context.Context, opts *ProjectInitOptions) error {
	ios := opts.IOStreams
	cs := ios.ColorScheme()

	env, err := resolveInitEnv(ctx, opts)
	if err != nil {
		return err
	}

	if env.inSubdir {
		fmt.Fprintf(ios.Out, "Adding config layer in %s (project: %s)...\n", env.dirName, env.parentProjectName)
	} else {
		fmt.Fprintln(ios.Out, "Setting up clawker project...")
	}
	fmt.Fprintln(ios.Out)

	presets := config.Presets()
	wctx := wizardContext{
		configExists:   env.configExists,
		force:          opts.Force,
		inSubdir:       env.inSubdir,
		nameDefault:    env.projectName,
		configFileName: env.configFileName,
		presets:        presets,
	}
	result, err := opts.TUI.RunWizard(buildInitWizardSteps(wctx))
	if err != nil {
		return fmt.Errorf("wizard failed: %w", err)
	}
	if !result.Submitted {
		fmt.Fprintln(ios.Out, "Setup cancelled.")
		return nil
	}

	// Handle overwrite-declined: register only.
	if overwriteDeclined(result.Values) {
		if _, regErr := env.pm.Register(ctx, env.projectName, env.wd); regErr != nil {
			env.log.Debug().Err(regErr).Msg("failed to register project during init (non-overwrite path)")
			return fmt.Errorf("could not register project: %w", regErr)
		}
		fmt.Fprintf(ios.Out, "%s Registered project '%s'\n", cs.SuccessIcon(), env.projectName)
		return nil
	}

	// Resolve preset, VCS, and branching. Slugify the user-typed name
	// so the wizard accepts forgiving input (spaces, mixed case) and the
	// registered slug stays Docker-safe.
	projectName := cmdutil.ProjectSlugify(result.Values["project_name"])
	if env.inSubdir {
		projectName = env.parentProjectName
	}
	presetName := result.Values["preset"]
	action := result.Values["action"]
	vcs := vcsSettingsFromWizard(result.Values)

	preset, ok := presetByName(presets, presetName)
	if !ok {
		return fmt.Errorf("unknown preset: %s", presetName)
	}

	configPath := filepath.Join(env.wd, env.configFileName)
	customize := preset.AutoCustomize || action == actionCustomize

	return performProjectSetup(ctx, performSetupInput{
		ios:         ios,
		tui:         opts.TUI,
		log:         env.log,
		cfg:         env.cfg,
		pm:          env.pm,
		projectName: projectName,
		preset:      preset,
		vcs:         vcs,
		configPath:  configPath,
		wd:          env.wd,
		force:       opts.Force,
		customize:   customize,
		subdir:      env.inSubdir,
	})
}

// vcsSettingsFromWizard extracts VCS settings from wizard values,
// mapping display labels to internal keys.
func vcsSettingsFromWizard(vals tui.WizardValues) vcsSettings {
	s := defaultVCSSettings()

	switch vals["vcs_provider"] {
	case "GitHub":
		s.Provider = vcsGitHub
	case "GitLab":
		s.Provider = vcsGitLab
	case "Bitbucket":
		s.Provider = vcsBitbucket
	}

	switch vals["git_protocol"] {
	case "HTTPS":
		s.Protocol = protoHTTPS
	case "SSH":
		s.Protocol = protoSSH
	}

	if vals["gpg_forward"] == "no" {
		s.ForwardGPG = false
	}

	return s
}

// runNonInteractive runs the non-interactive (--yes) path with no prompts.
func runNonInteractive(ctx context.Context, opts *ProjectInitOptions) error {
	ios := opts.IOStreams
	cs := ios.ColorScheme()

	env, err := resolveInitEnv(ctx, opts)
	if err != nil {
		return err
	}

	if env.configExists && !opts.Force && !env.inSubdir {
		fmt.Fprintf(ios.ErrOut, "%s %s already exists\n", cs.FailureIcon(), env.configFileName)
		fmt.Fprintln(ios.ErrOut)
		fmt.Fprintln(ios.ErrOut, "Next Steps:")
		fmt.Fprintln(ios.ErrOut, "  - Use --force to overwrite the existing configuration")
		fmt.Fprintln(ios.ErrOut, "  - Or edit your existing project config manually")
		fmt.Fprintln(ios.ErrOut, "  - Or run 'clawker project register' to register the existing project")
		return fmt.Errorf("configuration already exists")
	}

	if env.inSubdir {
		fmt.Fprintf(ios.ErrOut, "Adding config layer in %s (project: %s)...\n", env.dirName, env.parentProjectName)
	} else {
		fmt.Fprintln(ios.ErrOut, "Setting up clawker project...")
	}
	fmt.Fprintln(ios.ErrOut)

	presetName := "Bare"
	if opts.Preset != "" {
		presetName = opts.Preset
	}

	preset, ok := presetByName(config.Presets(), presetName)
	if !ok {
		return fmt.Errorf("unknown preset %q (see --help for available presets)", presetName)
	}

	vcs := defaultVCSSettings()
	if opts.VCS != "" {
		vcs.Provider = opts.VCS
	}
	if opts.GitProtocol != "" {
		vcs.Protocol = opts.GitProtocol
	}
	if opts.NoGPG {
		vcs.ForwardGPG = false
	}

	configPath := filepath.Join(env.wd, env.configFileName)

	return performProjectSetup(ctx, performSetupInput{
		ios:         ios,
		log:         env.log,
		cfg:         env.cfg,
		pm:          env.pm,
		projectName: env.projectName,
		preset:      preset,
		vcs:         vcs,
		configPath:  configPath,
		wd:          env.wd,
		force:       opts.Force,
		subdir:      env.inSubdir,
	})
}

// performSetupInput groups pre-resolved dependencies for performProjectSetup,
// avoiding repeated calls to factory lazy closures.
type performSetupInput struct {
	ios         *iostreams.IOStreams
	tui         *tui.TUI
	log         *logger.Logger
	cfg         config.Config
	pm          project.ProjectManager
	projectName string
	preset      config.Preset
	vcs         vcsSettings
	configPath  string
	wd          string
	force       bool
	customize   bool
	subdir      bool // CWD is a project subdir — skip registration + ignore file
}

// performProjectSetup creates the project config from a preset, optionally runs
// the customize wizard, writes files, and registers the project.
func performProjectSetup(ctx context.Context, in performSetupInput) error {
	cs := in.ios.ColorScheme()

	if !in.subdir && in.projectName == "" {
		return fmt.Errorf("project name is required")
	}

	configFileName := filepath.Base(in.configPath)

	in.log.Debug().
		Str("project", in.projectName).
		Str("preset", in.preset.Name).
		Str("workdir", in.wd).
		Bool("customize", in.customize).
		Bool("force", in.force).
		Bool("subdir", in.subdir).
		Msg("initializing project")

	// Create an isolated store from the preset YAML only — no file discovery,
	// no walk-up, no user-level config merging. The project file should contain
	// exactly the preset values + VCS configuration. User-level and parent
	// configs are layered at runtime via normal config loading, not baked into
	// the project file. Using config.NewConfig here would discover the user's
	// user-level clawker config and merge it into the store, causing:
	//   - Preset build settings to be shadowed (not written)
	//   - User-level firewall domains to bleed into the project file
	//   - VCS rules from the user config to conflict with the selected VCS
	store, err := config.NewProjectStoreFromPreset(in.preset.YAML)
	if err != nil {
		return fmt.Errorf("loading preset %q: %w", in.preset.Name, err)
	}

	// Apply VCS configuration (provider domains, SSH rules, GPG settings) into
	// the store by path — see applyVCSToProject.
	if err = applyVCSToProject(store, in.vcs); err != nil {
		return fmt.Errorf("applying VCS config: %w", err)
	}

	if in.customize {
		// Save destinations: the new project file, plus the user-level
		// targets the discovered config store reports (config-dir
		// clawker.yaml), so cross-project preferences (e.g. build.harness)
		// can be routed there per field. The preset store itself is isolated
		// (no discovery), so the user targets come from in.cfg's store; and
		// per-field saves flush only the edited field
		// (storage.WriteFieldTo), so the preset seed never bleeds into the
		// user file.
		targets := []storeui.LayerTarget{
			{
				Label:       storeui.LabelProject,
				Description: storeui.ShortenHome(in.configPath),
				Path:        in.configPath,
				Filename:    configFileName,
			},
		}
		userTargets, targetsErr := storeui.BuildLayerTargets(in.cfg.ProjectStore())
		if targetsErr != nil {
			return fmt.Errorf("resolving user-level config targets: %w", targetsErr)
		}
		for _, tgt := range userTargets {
			if tgt.Label == storeui.LabelUser {
				targets = append(targets, tgt)
			}
		}
		browser, buildErr := storeui.BuildBrowser(
			store,
			storeui.WithTitle("Customize "+in.preset.Name),
			storeui.WithOnlyPaths(customizeFields()...),
			storeui.WithOverrides(customizeOverrides(in.cfg)),
			storeui.WithLayerTargets(targets),
		)
		if buildErr != nil {
			return fmt.Errorf("building customize browser: %w", buildErr)
		}

		customizeResult, wizErr := in.tui.RunWizard([]tui.WizardStep{
			{
				ID:    "customize",
				Title: "Customize",
				Page: tui.NewBrowserPage(browser,
					tui.WithDoneKey("ctrl+s"),
					tui.WithCancelKey("q"),
				),
				HelpKeys: []string{"↑↓", "navigate", "enter", "edit", "ctrl+s", "save", "q", "quit", "esc", "back"},
			},
		})
		if wizErr != nil {
			return fmt.Errorf("customize wizard: %w", wizErr)
		}
		if !customizeResult.Submitted {
			fmt.Fprintln(in.ios.Out, "Setup cancelled.")
			return nil
		}
	}

	// Persist the store to the project config file. WriteTo routes all
	// dirty paths (preset defaults + any customize edits) to this file.
	if err := store.WriteTo(in.configPath); err != nil {
		return fmt.Errorf("writing %s: %w", configFileName, err)
	}
	in.log.Debug().Str("file", in.configPath).Msg("created configuration file")

	fmt.Fprintln(in.ios.Out)
	fmt.Fprintf(in.ios.Out, "%s Created: %s\n", cs.SuccessIcon(), configFileName)

	if in.subdir {
		// Subdir init: no ignore file, no registration — parent project owns those.
		fmt.Fprintf(in.ios.Out, "%s Preset:  %s\n", cs.InfoIcon(), in.preset.Name)
		fmt.Fprintln(in.ios.Out)
		fmt.Fprintln(in.ios.Out, "This config will layer on top of the project root config.")
		fmt.Fprintf(in.ios.Out, "To customize further, run 'clawker project edit'\n")
		return nil
	}

	// Create .clawkerignore if it doesn't exist (or --force).
	ignoreFileName := in.cfg.ClawkerIgnoreName()
	ignorePath := filepath.Join(in.wd, ignoreFileName)
	ignoreCreated := false
	_, statErr := os.Stat(ignorePath)
	switch {
	case statErr != nil && !os.IsNotExist(statErr):
		return fmt.Errorf("checking %s: %w", ignoreFileName, statErr)
	case os.IsNotExist(statErr) || in.force:
		if err = os.WriteFile( //nolint:gosec // non-secret project ignore file; conventional world-readable perms
			ignorePath,
			[]byte(config.DefaultIgnoreFile),
			0o644,
		); err != nil {
			return fmt.Errorf("failed to write %s: %w", ignoreFileName, err)
		}
		in.log.Debug().Str("file", ignorePath).Msg("created ignore file")
		ignoreCreated = true
	}

	if ignoreCreated {
		fmt.Fprintf(in.ios.Out, "%s Created: %s\n", cs.SuccessIcon(), ignoreFileName)
	} else {
		fmt.Fprintf(in.ios.Out, "%s Exists:  %s\n", cs.InfoIcon(), ignoreFileName)
	}
	fmt.Fprintf(in.ios.Out, "%s Project: %s (preset: %s)\n", cs.InfoIcon(), in.projectName, in.preset.Name)

	if _, err := in.pm.Register(ctx, in.projectName, in.wd); err != nil {
		return fmt.Errorf("could not register project: %w", err)
	}

	fmt.Fprintln(in.ios.Out)
	fmt.Fprintln(in.ios.Out, "Next Steps:")
	fmt.Fprintf(in.ios.Out, "  1. Run 'clawker build' to build your project's container image\n")
	fmt.Fprintf(in.ios.Out, "  2. Run 'clawker run -it --agent <agent-name> @' to start a container\n")
	fmt.Fprintln(in.ios.Out)
	fmt.Fprintf(in.ios.Out, "To customize further, run 'clawker project edit'\n")
	return nil
}

// buildInitWizardSteps returns wizard steps for the setup flow:
// overwrite confirmation, project name, preset picker, and save-or-customize action.
func buildInitWizardSteps(wctx wizardContext) []tui.WizardStep {
	presetOptions := make([]tui.FieldOption, len(wctx.presets))
	for i, p := range wctx.presets {
		presetOptions[i] = tui.FieldOption{
			Label:       p.Name,
			Description: p.Description,
		}
	}

	return []tui.WizardStep{
		{
			ID:    "overwrite",
			Title: "Overwrite",
			Page: tui.NewConfirmPage(
				"overwrite",
				fmt.Sprintf("%s already exists. Overwrite?", wctx.configFileName),
				false,
			),
			HelpKeys: []string{"←→", "toggle", "y/n", "set", "enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(_ tui.WizardValues) bool {
				return wctx.inSubdir || !wctx.configExists || wctx.force
			},
		},
		{
			ID:    "project_name",
			Title: "Project",
			Page: tui.NewTextPage(
				"project_name",
				"Project name",
				tui.WithDefault(wctx.nameDefault),
				tui.WithPlaceholder("my-project"),
				tui.WithRequired(),
			),
			HelpKeys: []string{"enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(vals tui.WizardValues) bool {
				return wctx.inSubdir || overwriteDeclined(vals)
			},
		},
		{
			ID:       "preset",
			Title:    "Template",
			Page:     tui.NewSelectPage("preset", "Choose a starting template", presetOptions, 0),
			HelpKeys: []string{"↑↓", "select", "enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(vals tui.WizardValues) bool {
				return overwriteDeclined(vals)
			},
		},
		{
			ID:    "vcs_provider",
			Title: "VCS",
			Page: tui.NewSelectPage("vcs_provider", "Which VCS provider do you use?", []tui.FieldOption{
				{Label: "GitHub", Description: "github.com"},
				{Label: "GitLab", Description: "gitlab.com"},
				{Label: "Bitbucket", Description: "bitbucket.org"},
			}, 0),
			HelpKeys: []string{"↑↓", "select", "enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(vals tui.WizardValues) bool {
				return overwriteDeclined(vals)
			},
		},
		{
			ID:    "git_protocol",
			Title: "Protocol",
			Page: tui.NewSelectPage("git_protocol", "Which git protocol do you use?", []tui.FieldOption{
				{Label: "HTTPS", Description: "Credential-based authentication"},
				{Label: "SSH", Description: "SSH key authentication"},
			}, 0),
			HelpKeys: []string{"↑↓", "select", "enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(vals tui.WizardValues) bool {
				return overwriteDeclined(vals)
			},
		},
		{
			ID:       "gpg_forward",
			Title:    "GPG",
			Page:     tui.NewConfirmPage("gpg_forward", "Forward GPG agent for commit signing?", true),
			HelpKeys: []string{"←→", "toggle", "y/n", "set", "enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(vals tui.WizardValues) bool {
				return overwriteDeclined(vals)
			},
		},
		{
			ID:    "action",
			Title: "Action",
			Page: tui.NewSelectPage("action", "What would you like to do?", []tui.FieldOption{
				{Label: actionSave, Description: "Write config and start building"},
				{Label: actionCustomize, Description: "Walk through key config fields before saving"},
			}, 0),
			HelpKeys: []string{"↑↓", "select", "enter", "confirm", "esc", "back", "ctrl+c", "quit"},
			SkipIf: func(vals tui.WizardValues) bool {
				if overwriteDeclined(vals) {
					return true
				}
				preset, ok := presetByName(wctx.presets, vals["preset"])
				return ok && preset.AutoCustomize
			},
		},
	}
}

// customizeFields returns the dotted paths shown in the customize browser.
func customizeFields() []string {
	return []string{
		fieldPathHarness,
		"build.packages",
		"build.instructions.root_run",
		"build.instructions.user_run",
		"build.inject.after_from",
		"build.inject.after_packages",
		"agent.post_init",
		"security.firewall.add_domains",
		"workspace.default_mode",
	}
}

// customizeOverrides returns overrides for the customize browser. cfg supplies
// the harness enumeration for the build.harness select.
func customizeOverrides(cfg config.Config) []storeui.Override {
	return []storeui.Override{
		//nolint:exhaustruct // overrides are sparse by design — an unset field means "no override"
		{
			Path:    fieldPathHarness,
			Kind:    storeui.Ptr(storeui.KindSelect),
			Options: bundler.KnownHarnessNames(cfg),
		},
		{
			Path:    "workspace.default_mode",
			Kind:    storeui.Ptr(storeui.KindSelect),
			Options: []string{string(config.ModeBind), string(config.ModeSnapshot)},
		},
	}
}

// presetByName finds a preset by its display name.
func presetByName(presets []config.Preset, name string) (config.Preset, bool) {
	for _, p := range presets {
		if p.Name == name {
			return p, true
		}
	}
	return config.Preset{}, false
}
