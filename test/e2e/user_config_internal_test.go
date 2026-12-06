package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/docker"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/project"
	"github.com/schmitthub/clawker/test/e2e/harness"
)

// TestUserLevelConfig_E2E covers a project directory without its own config:
// commands refuse to run until the directory is registered, registration
// needs the user-level clawker.yaml, and the build produces the shared
// global image instead of a per-project one.
func TestUserLevelConfig_E2E(t *testing.T) {
	opts := new(harness.FactoryOptions)
	opts.Config = config.NewConfig
	opts.Client = docker.NewClient
	opts.ProjectManager = project.NewProjectManager
	h := new(harness.Harness)
	h.T = t
	h.Opts = opts
	h.NewIsolatedFS(nil)

	// Not registered: the project gate refuses the command.
	res := h.Run("container", "list")
	require.Error(t, res.Err, "container list must fail outside a registered project")
	require.Contains(t, res.Stderr, "clawker project register")

	// No project file and no user-level file: registration refuses.
	res = h.Run("project", "register", "--yes")
	require.Error(t, res.Err, "register must fail without any config file")

	userPath, err := consts.UserProjectConfigFilePath()
	require.NoError(t, err)
	// The user-level file names a copy source. The project directory holds
	// that file and a loose harness: a global image must take neither.
	userYAML := "build:\n  instructions:\n    copy:\n      - src: project-file.txt\n        dest: /tmp/project-file.txt\n"
	require.NoError(t, os.WriteFile(userPath, []byte(userYAML), 0o644))
	require.NoError(t, os.WriteFile("project-file.txt", []byte("x\n"), 0o644))
	looseHarness := filepath.Join(consts.DotClawkerDir, "harnesses", "projonly")
	require.NoError(t, os.MkdirAll(looseHarness, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(looseHarness, "harness.yaml"), []byte("{}\n"), 0o644))

	res = h.Run("project", "register", "--yes")
	require.NoError(t, res.Err, "register failed\nstdout: %s\nstderr: %s", res.Stdout, res.Stderr)
	require.Contains(t, res.Stderr, userPath, "register names the user-level config it applies")

	res = h.Run("build", "--progress=none")
	require.NoError(t, res.Err, "build failed\nstdout: %s\nstderr: %s", res.Stdout, res.Stderr)
	require.Contains(t, res.Stderr, "skipped build.instructions.copy (project-file.txt)",
		"a global image build must not copy from the project directory")

	// The project loose harness is not visible to a global-scope project.
	loose := h.Run("build", "-t", "projonly", "--progress=none")
	require.Error(t, loose.Err, "a project loose harness must not resolve in global scope")
	require.Contains(t, loose.Err.Error()+loose.Stderr, "does not name a known harness")

	ctx := context.Background()
	cfg, err := config.NewConfig()
	require.NoError(t, err)
	dc, err := docker.NewClient(ctx, cfg, logger.Nop())
	require.NoError(t, err)
	t.Cleanup(func() {
		if closeErr := dc.Close(); closeErr != nil {
			t.Logf("closing docker client: %v", closeErr)
		}
	})

	_, err = dc.ImageInspect(ctx, docker.BaseImageTag(""))
	require.NoError(t, err, "global base image must exist")

	// The harness client labels each image it builds with the test name, so
	// the label proves this build made the global tag (an image left by
	// another build does not carry it). The base image is content-addressed
	// and can be reused, so only its presence is checked.
	inspect, err := dc.ImageInspect(ctx, docker.DefaultAliasImageTag(""))
	require.NoError(t, err, "global :default image must exist")
	require.NotNil(t, inspect.Config)
	require.Equal(t, t.Name(), inspect.Config.Labels[consts.LabelTestName],
		"this build must own the global :default tag")

	// The lookup behind `@` finds the image that the build made.
	resolved, err := dc.ResolveImageWithSource(ctx, "", "")
	require.NoError(t, err)
	require.NotNil(t, resolved, "the global image must resolve after the build")
	require.Equal(t, docker.DefaultAliasImageTag(""), resolved.Reference)

	// No image of this test carries a per-project tag.
	listOpts := new(client.ImageListOptions)
	listOpts.Filters = make(client.Filters).Add("label", consts.LabelTestName+"="+t.Name())
	list, err := dc.ImageList(ctx, *listOpts)
	require.NoError(t, err)
	require.NotEmpty(t, list.Items)
	for _, img := range list.Items {
		for _, tag := range img.RepoTags {
			require.True(t, strings.HasPrefix(tag, os.Getenv(consts.EnvGlobalImageName)+":"),
				"global-scope project built a per-project image tag %s", tag)
		}
	}
}
