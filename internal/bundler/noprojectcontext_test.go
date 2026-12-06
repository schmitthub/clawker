package bundler //nolint:testpackage // shares in-package test helpers (testConfig, newTestProjectGenerator)

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A global image build takes no file from the project directory: copy
// instructions are not rendered or hashed, and the base build context holds
// only the rendered Dockerfile.
func TestNoProjectContext(t *testing.T) {
	const yaml = `
version: "1"
build:
  instructions:
    copy:
      - src: "scripts"
        dest: "/opt/scripts"
`
	newGen := func(script string, global bool) *ProjectGenerator {
		workDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(workDir, "scripts"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(workDir, "scripts", "run.sh"), []byte(script), 0o755))
		gen := newTestProjectGenerator(testConfig(t, yaml), workDir)
		gen.NoProjectContext = global
		return gen
	}

	// Control: a project build renders the copy and its context is the work dir.
	project := newGen("echo a", false)
	projectDF, err := project.GenerateBase()
	require.NoError(t, err)
	require.Contains(t, string(projectDF), "scripts /opt/scripts")
	require.NotEmpty(t, project.GetBuildContext())

	a, b := newGen("echo a", true), newGen("echo b", true)
	df, err := a.GenerateBase()
	require.NoError(t, err)
	assert.NotContains(t, string(df), "/opt/scripts", "copy instruction must not render")
	assert.Empty(t, a.GetBuildContext())
	assert.Contains(t, a.Provenance(),
		"skipped build.instructions.copy (scripts): a global image takes no files from the project directory")

	// Different project directories give the same base hash.
	ha, err := a.BaseContentHash(df, nil)
	require.NoError(t, err)
	hb, err := b.BaseContentHash(df, nil)
	require.NoError(t, err)
	assert.Equal(t, ha, hb)

	// The legacy build context holds only the Dockerfile.
	ctx, err := a.GenerateBaseBuildContext(df)
	require.NoError(t, err)
	var names []string
	tr := tar.NewReader(ctx)
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		require.NoError(t, nextErr)
		names = append(names, hdr.Name)
	}
	assert.Equal(t, []string{BaseDockerfileName}, names)
}
