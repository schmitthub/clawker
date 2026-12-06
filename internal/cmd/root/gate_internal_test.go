package root

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/cmdutil"
	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/project"
)

func gateFactory(t *testing.T, seed string, cfg config.Config) *cmdutil.Factory {
	t.Helper()
	tio, _, _, errOut := iostreams.Test()
	t.Cleanup(func() {
		if errOut.Len() > 0 {
			t.Logf("stderr: %s", errOut.String())
		}
	})
	reg, err := project.NewRegistryFromString(seed)
	require.NoError(t, err)
	f := new(cmdutil.Factory)
	f.IOStreams = tio
	f.Logger = func() (*logger.Logger, error) { return logger.Nop(), nil }
	f.ProjectRegistry = func() (project.Registry, error) { return reg, nil }
	f.Config = func() (config.Config, error) { return cfg, nil }
	return f
}

func TestProjectGate(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	configDir := t.TempDir()
	t.Setenv(consts.EnvConfigDir, configDir)
	registered := fmt.Sprintf("projects:\n  - name: demo\n    root: %s\n", root)

	// No config file anywhere: the gate refuses project commands, and setup
	// commands still run so the user can create a file.
	bare, err := config.NewConfig(config.WithProjectRoot(root))
	require.NoError(t, err)
	for _, tc := range []struct {
		args    []string
		wantErr bool
	}{
		{args: []string{"container", "list"}, wantErr: true},
		{args: []string{"init"}, wantErr: false},
		{args: []string{"settings", "get"}, wantErr: false},
	} {
		cmd, cmdErr := NewCmdRoot(gateFactory(t, registered, bare), "", "")
		require.NoError(t, cmdErr)
		target, _, findErr := cmd.Find(tc.args)
		require.NoError(t, findErr)
		gateErr := cmd.PersistentPreRunE(target, nil)
		if tc.wantErr {
			require.ErrorIs(t, gateErr, config.ErrNoConfigFound, "%v", tc.args)
			continue
		}
		require.NoError(t, gateErr, "%v", tc.args)
	}

	require.NoError(t, os.WriteFile(filepath.Join(configDir, consts.ProjectConfigFile), []byte("{}\n"), 0o644))
	cfg, err := config.NewConfig(config.WithProjectRoot(root))
	require.NoError(t, err)

	tests := []struct {
		name    string
		seed    string
		args    []string
		wantErr bool
	}{
		{name: "container outside project", seed: "", args: []string{"container", "list"}, wantErr: true},
		{name: "builtin alias outside project", seed: "", args: []string{"ps"}, wantErr: true},
		{name: "build outside project", seed: "", args: []string{"build"}, wantErr: true},
		{name: "version outside project", seed: "", args: []string{"version"}, wantErr: false},
		{name: "init outside project", seed: "", args: []string{"init"}, wantErr: false},
		{name: "project register outside project", seed: "", args: []string{"project", "register"}, wantErr: false},
		{name: "settings outside project", seed: "", args: []string{"settings", "get"}, wantErr: false},
		{name: "host proxy outside project", seed: "", args: []string{"host-proxy", "status"}, wantErr: false},
		{name: "bridge outside project", seed: "", args: []string{"bridge", "serve"}, wantErr: false},
		{name: "help outside project", seed: "", args: []string{"help"}, wantErr: false},
		{name: "completion script outside project", seed: "", args: []string{"completion", "bash"}, wantErr: false},
		{
			name:    "container inside project",
			seed:    registered,
			args:    []string{"container", "list"},
			wantErr: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd, cmdErr := NewCmdRoot(gateFactory(t, tc.seed, cfg), "", "")
			require.NoError(t, cmdErr)
			cmd.InitDefaultHelpCmd()
			cmd.InitDefaultCompletionCmd()
			target, _, findErr := cmd.Find(tc.args)
			require.NoError(t, findErr)

			gateErr := cmd.PersistentPreRunE(target, nil)
			if tc.wantErr {
				require.ErrorIs(t, gateErr, project.ErrNotInProject)
				require.Contains(t, gateErr.Error(), "clawker project register")
				return
			}
			require.NoError(t, gateErr)
		})
	}
}

// A command in a worktree that clawker made passes the gate: the worktree is
// part of its registered project.
func TestProjectGate_Worktree(t *testing.T) {
	root := t.TempDir()
	wt := t.TempDir()
	t.Chdir(wt)
	configDir := t.TempDir()
	t.Setenv(consts.EnvConfigDir, configDir)
	// The project file is at the main root only: it is not committed, so the
	// worktree checkout does not have it. There is no user-level file.
	require.NoError(t, os.WriteFile(filepath.Join(root, "."+consts.ProjectConfigFile), []byte("{}\n"), 0o644))

	seed := fmt.Sprintf(
		"projects:\n  - name: demo\n    root: %s\n    worktrees:\n      feat:\n        path: %s\n",
		root, wt,
	)
	reg, err := project.NewRegistryFromString(seed)
	require.NoError(t, err)
	checkout, err := reg.CurrentRoot()
	require.NoError(t, err)
	mainRoot, err := project.MainRoot(reg, checkout)
	require.NoError(t, err)
	require.Equal(t, root, mainRoot)
	cfg, err := config.NewConfig(config.WithWorktreeOf(mainRoot))
	require.NoError(t, err)

	cmd, err := NewCmdRoot(gateFactory(t, seed, cfg), "", "")
	require.NoError(t, err)
	target, _, err := cmd.Find([]string{"container", "list"})
	require.NoError(t, err)
	require.NoError(t, cmd.PersistentPreRunE(target, nil))
}

func TestUserAliasRunsAnywhere(t *testing.T) {
	cmd := newUserAliasCmd("lg", "logs $1")
	require.True(t, cmdutil.RunsAnywhere(cmd))
}
