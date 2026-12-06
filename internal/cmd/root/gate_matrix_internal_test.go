package root

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/project"
)

// gateClasses gives the gate class of each top-level command: true when the
// command needs a registered project. A new top-level command fails
// TestProjectGateMatrix until it has a class here.
func gateClasses() map[string]bool {
	return map[string]bool{
		// Host-state and setup commands.
		"init": false, "project": false, "settings": false, "controlplane": false,
		"firewall": false, "monitor": false, "bundle": false, "alias": false,
		"plugin": false, "auth": false, "licenses": false, "host-proxy": false,
		"bridge": false, "version": false, "help": false, "completion": false,
		// Project commands.
		"container": true, "image": true, "volume": true, "network": true,
		"worktree": true, "harness": true, "prompt": true, "stack": true,
		// Built-in aliases of project commands.
		"attach": true, "create": true, "cp": true, "exec": true, "kill": true,
		"logs": true, "pause": true, "ps": true, "rename": true, "restart": true,
		"rm": true, "run": true, "start": true, "stats": true, "stop": true,
		"top": true, "unpause": true, "wait": true, "build": true, "rmi": true,
	}
}

// newGateRoot makes the root command for the current directory. It loads the
// config the same way the factory does: the registry gives the checkout, and
// a worktree loads the project files of its main root.
func newGateRoot(t *testing.T, seed string) *cobra.Command {
	t.Helper()
	reg, err := project.NewRegistryFromString(seed)
	require.NoError(t, err)
	checkout, err := reg.CurrentRoot()
	if err != nil {
		require.ErrorIs(t, err, project.ErrNotInProject)
	}
	mainRoot, err := project.MainRoot(reg, checkout)
	require.NoError(t, err)
	opt := config.WithProjectRoot(checkout)
	if mainRoot != checkout {
		opt = config.WithWorktreeOf(mainRoot)
	}
	cfg, err := config.NewConfig(opt)
	require.NoError(t, err)

	cmd, err := NewCmdRoot(gateFactory(t, seed, cfg), "", "")
	require.NoError(t, err)
	cmd.InitDefaultHelpCmd()
	cmd.InitDefaultCompletionCmd()
	return cmd
}

// requireGateClasses runs the gate for each top-level command of cmd. A gated
// command passes only when inProject is true; all other commands pass.
func requireGateClasses(t *testing.T, cmd *cobra.Command, inProject bool) {
	t.Helper()
	classes := gateClasses()
	seen := 0
	for _, c := range cmd.Commands() {
		if _, isUserAlias := c.Annotations[AnnotationAliasExpansion]; isUserAlias {
			continue // the expanded command decides
		}
		gated, classified := classes[c.Name()]
		require.True(t, classified, "top-level command %q has no gate class in gateClasses", c.Name())
		seen++

		gateErr := cmd.PersistentPreRunE(c, nil)
		if gated && !inProject {
			require.ErrorIs(t, gateErr, project.ErrNotInProject, "command %q", c.Name())
			continue
		}
		require.NoError(t, gateErr, "command %q", c.Name())
	}
	require.Equal(t, len(classes), seen, "gateClasses names a command that does not exist")
}

// TestProjectGateMatrix runs the gate for each top-level command in each
// position of the current directory: outside all projects, at a project
// root, below it, in a recorded worktree, below a worktree, and at a project
// root that contains the config dir (a project at $HOME).
func TestProjectGateMatrix(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	dir := func(elem ...string) string {
		d := filepath.Join(append([]string{base}, elem...)...)
		require.NoError(t, os.MkdirAll(d, 0o755))
		return d
	}
	root, sub := dir("proj"), dir("proj", "pkg")
	wt, wtSub := dir("wt"), dir("wt", "pkg")
	home, homeConfig := dir("home"), dir("home", ".config", "clawker")
	outside, emptyConfig := dir("out"), dir("config")

	// The project file is at the main root only. The worktree checkout does
	// not have it, as for a project file that is not committed.
	require.NoError(t, os.WriteFile(filepath.Join(root, "."+consts.ProjectConfigFile), []byte("{}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(homeConfig, consts.ProjectConfigFile), []byte("{}\n"), 0o644))

	seed := fmt.Sprintf("projects:\n  - name: demo\n    root: %s\n", root) +
		fmt.Sprintf("    worktrees:\n      feat:\n        path: %s\n", wt) +
		fmt.Sprintf("  - name: home\n    root: %s\n", home)

	for _, tc := range []struct {
		name      string
		cwd       string
		configDir string
		inProject bool
	}{
		{name: "outside all projects", cwd: outside, configDir: emptyConfig, inProject: false},
		{name: "project root", cwd: root, configDir: emptyConfig, inProject: true},
		{name: "below the project root", cwd: sub, configDir: emptyConfig, inProject: true},
		{name: "worktree", cwd: wt, configDir: emptyConfig, inProject: true},
		{name: "below the worktree", cwd: wtSub, configDir: emptyConfig, inProject: true},
		{name: "project root that contains the config dir", cwd: home, configDir: homeConfig, inProject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(consts.EnvConfigDir, tc.configDir)
			t.Chdir(tc.cwd)
			requireGateClasses(t, newGateRoot(t, seed), tc.inProject)
		})
	}
}
