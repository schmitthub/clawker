package cmdutil_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/cmdutil"
	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/project"
)

func TestRunsAnywhere(t *testing.T) {
	root := &cobra.Command{Use: "clawker"}
	parent := &cobra.Command{Use: "project"}
	child := &cobra.Command{Use: "register"}
	gated := &cobra.Command{Use: "container"}
	root.AddCommand(parent, gated)
	parent.AddCommand(child)

	require.False(t, cmdutil.RunsAnywhere(child))
	cmdutil.MarkRunsAnywhere(parent)
	require.True(t, cmdutil.RunsAnywhere(child), "mark covers subcommands")
	require.False(t, cmdutil.RunsAnywhere(gated))
	require.True(t, cmdutil.RunsAnywhere(&cobra.Command{Use: "help"}))
	require.True(t, cmdutil.RunsAnywhere(&cobra.Command{Use: cobra.ShellCompRequestCmd}))
}

func TestRequireProject(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	configDir := t.TempDir()
	t.Setenv(consts.EnvConfigDir, configDir)
	cfgFn := func() (config.Config, error) { return config.NewConfig(config.WithProjectRoot(root)) }

	empty, err := project.NewRegistryFromString("")
	require.NoError(t, err)
	err = cmdutil.RequireProject(func() (project.Registry, error) { return empty, nil }, cfgFn)
	require.ErrorIs(t, err, project.ErrNotInProject)

	seeded, err := project.NewRegistryFromString("projects:\n  - name: demo\n    root: " + root + "\n")
	require.NoError(t, err)
	seededFn := func() (project.Registry, error) { return seeded, nil }

	// Registered, but no project file and no user-level file.
	err = cmdutil.RequireProject(seededFn, cfgFn)
	require.ErrorIs(t, err, config.ErrNoConfigFound)
	require.Contains(t, err.Error(), "clawker init")

	require.NoError(t, os.WriteFile(filepath.Join(configDir, consts.ProjectConfigFile), []byte("{}\n"), 0o644))
	require.NoError(t, cmdutil.RequireProject(seededFn, cfgFn))

	boom := errors.New("boom")
	err = cmdutil.RequireProject(func() (project.Registry, error) { return nil, boom }, cfgFn)
	require.ErrorIs(t, err, boom)
	err = cmdutil.RequireProject(seededFn, func() (config.Config, error) { return nil, boom })
	require.ErrorIs(t, err, boom)
	require.Error(t, cmdutil.RequireProject(nil, cfgFn))
	require.Error(t, cmdutil.RequireProject(seededFn, nil))
}
