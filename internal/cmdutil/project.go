package cmdutil

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/project"
)

// ErrAborted is returned when user cancels an operation.
var ErrAborted = errors.New("operation aborted by user")

// AnnotationRunsAnywhere marks a command that runs outside a registered
// project. Every other command needs the current directory inside a
// registered project root; the root command enforces this in its
// PersistentPreRunE through RequireProject.
const AnnotationRunsAnywhere = "runsAnywhere"

// MarkRunsAnywhere sets AnnotationRunsAnywhere on each command. The mark
// covers the command's subcommands through RunsAnywhere's ancestor walk.
func MarkRunsAnywhere(cmds ...*cobra.Command) {
	for _, cmd := range cmds {
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{}
		}
		cmd.Annotations[AnnotationRunsAnywhere] = "true"
	}
}

// RunsAnywhere reports whether cmd or one of its ancestors carries
// AnnotationRunsAnywhere. Cobra's own help and completion commands run
// anywhere.
func RunsAnywhere(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		switch c.Name() {
		case "help", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return true
		}
		if _, ok := c.Annotations[AnnotationRunsAnywhere]; ok {
			return true
		}
	}
	return false
}

// RequireProject returns an error when the current directory is not inside
// a registered project root, or when no config file (project or user-level)
// supplies the project's configuration. project.ErrNotInProject and
// config.ErrNoConfigFound become user-facing errors that name the commands
// that correct them; other errors are wrapped.
func RequireProject(registry func() (project.Registry, error), cfgFn func() (config.Config, error)) error {
	if registry == nil {
		return errors.New("project registry not available")
	}
	if cfgFn == nil {
		return errors.New("config not available")
	}
	reg, err := registry()
	if err != nil {
		return fmt.Errorf("loading project registry: %w", err)
	}
	if _, rootErr := reg.CurrentRoot(); rootErr != nil {
		if errors.Is(rootErr, project.ErrNotInProject) {
			return fmt.Errorf(
				"%w: run `clawker init` to create a project here, or `clawker project register` to register this directory",
				rootErr,
			)
		}
		return fmt.Errorf("resolving project root: %w", rootErr)
	}
	cfg, err := cfgFn()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	if fileErr := config.RequireConfigFile(cfg); fileErr != nil {
		return fmt.Errorf("%w: run `clawker init` to create a project config", fileErr)
	}
	return nil
}
