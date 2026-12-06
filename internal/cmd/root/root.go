package root

import (
	"slices"

	"github.com/spf13/cobra"

	aliascmd "github.com/schmitthub/clawker/internal/cmd/alias"
	authcmd "github.com/schmitthub/clawker/internal/cmd/auth"
	bridgecmd "github.com/schmitthub/clawker/internal/cmd/bridge"
	bundlecmd "github.com/schmitthub/clawker/internal/cmd/bundle"
	"github.com/schmitthub/clawker/internal/cmd/container"
	controlplanecmd "github.com/schmitthub/clawker/internal/cmd/controlplane"
	firewallcmd "github.com/schmitthub/clawker/internal/cmd/firewall"
	harnesscmd "github.com/schmitthub/clawker/internal/cmd/harness"
	hostproxycmd "github.com/schmitthub/clawker/internal/cmd/hostproxy"
	"github.com/schmitthub/clawker/internal/cmd/image"
	initcmd "github.com/schmitthub/clawker/internal/cmd/init"
	licensescmd "github.com/schmitthub/clawker/internal/cmd/licenses"
	"github.com/schmitthub/clawker/internal/cmd/monitor"
	"github.com/schmitthub/clawker/internal/cmd/network"
	"github.com/schmitthub/clawker/internal/cmd/plugin"
	"github.com/schmitthub/clawker/internal/cmd/project"
	promptcmd "github.com/schmitthub/clawker/internal/cmd/prompt"
	"github.com/schmitthub/clawker/internal/cmd/settings"
	stackcmd "github.com/schmitthub/clawker/internal/cmd/stack"
	versioncmd "github.com/schmitthub/clawker/internal/cmd/version"
	"github.com/schmitthub/clawker/internal/cmd/volume"
	"github.com/schmitthub/clawker/internal/cmd/worktree"
	"github.com/schmitthub/clawker/internal/cmdutil"
)

// NewCmdRoot creates the root command for the clawker CLI.
func NewCmdRoot(f *cmdutil.Factory, version, buildDate string) (*cobra.Command, error) {
	var debug bool

	cmd := &cobra.Command{
		Use:   "clawker",
		Short: "Run coding agents in secure Docker containers with clawker",
		Long: `Clawker wraps coding agent harnesses (Claude Code and others) in safe, reproducible, monitored, isolated Docker containers.

Quick start:
  clawker init           # Initialize project in current directory
  clawker build          # Build the container image
  clawker run            # Start the agent in a container
  clawker stop           # Stop the container

Workspace modes:
  --mode=bind          Live sync with host (default)
  --mode=snapshot      Isolated copy in Docker volume`,
		SilenceUsage: true,
		Annotations: map[string]string{
			"versionInfo": versioncmd.Format(version, buildDate),
		},
		// Every command runs inside a registered project that has a config
		// file (its own or the user-level one) unless it, or an ancestor,
		// carries cmdutil.AnnotationRunsAnywhere (see markRunsAnywhere below).
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if cmdutil.RunsAnywhere(cmd) {
				return nil
			}
			return cmdutil.RequireProject(f.ProjectRegistry, f.Config)
		},
		Version: f.Version,
	}

	// Global flags
	cmd.PersistentFlags().BoolVarP(&debug, "debug", "D", false, "Enable debug logging")

	// Silence Cobra's default error and usage output — we handle this in Main. It's obnoxious
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true

	// Register built-in top-level aliases (shortcuts to subcommands)
	registerBuiltinAliases(cmd, f)

	// Add non-alias top-level commands
	cmd.AddCommand(initcmd.NewCmdInit(f, nil))
	cmd.AddCommand(project.NewCmdProject(f))
	cmd.AddCommand(settings.NewCmdSettings(f))
	cmd.AddCommand(plugin.NewCmdPlugin(f))
	cmd.AddCommand(monitor.NewCmdMonitor(f))

	// Add management commands
	cmd.AddCommand(aliascmd.NewCmdAlias(f, func(name string) bool { return builtinCommandExists(cmd, name) }))
	cmd.AddCommand(authcmd.NewCmdAuth(f))
	cmd.AddCommand(bundlecmd.NewCmdBundle(f))
	cmd.AddCommand(harnesscmd.NewCmdHarness(f))
	cmd.AddCommand(promptcmd.NewCmdPrompt(f))
	cmd.AddCommand(stackcmd.NewCmdStack(f))
	cmd.AddCommand(container.NewCmdContainer(f))
	cmd.AddCommand(controlplanecmd.NewCmdControlPlane(f))
	cmd.AddCommand(firewallcmd.NewCmdFirewall(f))
	cmd.AddCommand(image.NewCmdImage(f))
	cmd.AddCommand(volume.NewCmdVolume(f))
	cmd.AddCommand(network.NewCmdNetwork(f))
	cmd.AddCommand(worktree.NewCmdWorktree(f))
	cmd.AddCommand(licensescmd.NewCmdLicenses(f))

	// Add hidden internal commands
	cmd.AddCommand(hostproxycmd.NewCmdHostProxy())
	cmd.AddCommand(bridgecmd.NewCmdBridge())

	// Add version subcommand
	cmd.AddCommand(versioncmd.NewCmdVersion(f, version, buildDate))

	// Register user-configured aliases last — existing commands win collisions
	registerUserAliases(cmd, f)

	markRunsAnywhere(cmd)

	return cmd, nil
}

// markRunsAnywhere marks the top-level commands that work on host state or
// create a project registration, so they run outside a registered project.
// Every other command needs a registered project.
func markRunsAnywhere(root *cobra.Command) {
	runsAnywhere := []string{
		"init", "project", "settings", "controlplane", "firewall", "monitor",
		"bundle", "alias", "plugin", "auth", "licenses", "host-proxy", "bridge",
		"version",
	}
	for _, c := range root.Commands() {
		if slices.Contains(runsAnywhere, c.Name()) {
			cmdutil.MarkRunsAnywhere(c)
		}
	}
}
