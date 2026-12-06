# Container Shared Package

Container flag types, domain orchestration, and container creation -- shared between `run/`, `create/`, `start/`, `exec/`.

## API

### ContainerCreateOptions (`container_create.go`)

`ContainerCreateOptions` -- all container CLI flags. `NewContainerOptions()`, `AddFlags(flags, opts)`, `MarkMutuallyExclusive(cmd)`.

Key functions: `GetAgentName()`, `BuildConfigs(flags, mounts, security)`, `ValidateFlags()`, `ResolveAgentName(agent, generateRandom)`, `ParseLabelsToMap(labels)`, `MergeLabels(base, user)`, `NeedsSocketBridge(security)`.

### CreateContainer (`container_create.go`)

Single entry point for container creation. Developer diagnostics go to zerolog; callers own all terminal output. Signature is `(ctx, *CreateContainerOptions)`, returning a `*CreateContainerResult`. Commands typically run it in a goroutine behind a spinner and collect the outcome on a channel.

```go
result, err := shared.CreateContainer(ctx, &shared.CreateContainerOptions{
    Client:         client,
    Config:         cfg,
    ProjectName:    projectName,
    Options:        containerOpts,
    Flags:          cmd.Flags(),
    Version:        version,
    ProjectManager: opts.ProjectManager,
    HostProxy:      opts.HostProxy,
    Log:            log,
    IOStreams:      ios,
})
```

**Steps** (streamed via events): workspace, config, environment, container (validate+build+create+inject).

**Volume cleanup on failure**: a `createScope` tracks the container ID and newly-created volumes as they're made; a local `failed` flag is set on every post-workspace error path and checked by a deferred closure that calls `scope.reclaim()` (container first, then its volumes). Removes only resources created by this call — pre-existing volumes untouched. A panic unwinding through `CreateContainer` leaves `failed` false and does NOT reclaim.

**`IOStreams` is required** — `CreateContainer` refuses a nil up front. A nil is
always a forgotten field, never a headless caller (headless runs carry a non-TTY
IOStreams, and prompt-suitability is `CanPrompt`'s call at the point of asking),
and it would silently turn an answerable authorization prompt into an
unexplained permission failure inside the container.

### ID-mapped workspace views (`idmap.go`)

A rootless daemon's user namespace maps the invoking user to container root, so
a bind-mounted workspace arrives root-owned inside the container and the
unprivileged clawker user cannot read or write it. Docker exposes no per-mount
ID mapping ([moby#52061](https://github.com/moby/moby/issues/52061) closed
unimplemented), and the kernel reserves idmapped-mount creation for
init-namespace CAP_SYS_ADMIN, so clawker provisions one itself.

`ensureIDMappedWorkspace(ctx, client, hostConfig, roots, ios, log)` runs inside
`buildContainerConfigs`, right after `BuildConfigs` — the one moment when every
host bind the container will ever have exists in one place (workspace, harness,
gitconfig, the user's own `-v` flags), because Docker fixes mounts at create.

Order of decisions, each cheap before the next:

1. Not Linux → no-op. The mount has to be made on the daemon's own kernel.
2. Nothing binds anything under a candidate root (snapshot workspaces, binds
   living elsewhere) → no-op, and the daemon is never even queried.
3. The daemon reports itself rootful (`Info.SecurityOptions` lacks
   `name=rootless`) → no-op. The daemon's own answer is the only trustworthy
   source; the CLI's privileges say nothing about how the daemon runs.
4. The daemon is rootless but remote (its address is not a local unix
   socket) → refused with a clear error: the view would be a mount on the
   CLI's machine, computed from the CLI's subordinate ID tables —
   meaningless to a daemon elsewhere.
5. Otherwise, per root, deepest first: `ensureViewForRoot` brings the view at
   `consts.IDMapSubdir()/<basename>-<hash>` into a **proven** state — mounted
   AND presenting the IDs the current mapping computes (checked by stat). A
   mount that exists but presents the wrong IDs (stale mapping, a prior
   half-failed attach) is re-attached, which the helper does by detaching the
   old view first; the helper likewise detaches its own attach if the
   post-attach proof fails, so a failed run leaves no state. Then every bind
   source at or under that root is repointed into the view.

Roots are `ws.wd` (the workspace — a worktree in `--worktree` mode) and
`ws.projectRootDir` (the main repository, bound for its git directory in
worktree mode). Deepest-first ordering keeps a worktree living inside its own
repository from being swallowed by the repository's view.

The mapping comes from `internal/idmap`: the workspace owner's on-disk IDs, and
the kernel IDs those occupy in the daemon's user namespace per the documented
rootless formula (container id 0 = the daemon user; id n≥1 = subuid base + n−1,
read from `/etc/subuid` + `/etc/subgid`). The container's clawker user carries
the host user's uid, so the owner's IDs are also the container-side IDs.

The view is state, not configuration: it survives daemon restarts and dies at
reboot, so its absence is simply re-provisioned — one sudo prompt per
workspace root (two in worktree mode), the first time after a boot. A
non-interactive run declines with an error naming the remedy (an interactive
run); there is deliberately no command handover — attaching a view takes a
sudo prompt, which a headless run cannot answer.

**Every start re-checks.** Docker re-resolves bind sources at container start,
and the views are gone after a reboot — a start over the bare mount-point
directory would hand the container an empty workspace. So the create path
returns the roots it attached views for, `createAndBootstrapContainer` stamps
them as the `consts.LabelIDMapRoots` label (JSON array), and
`BootstrapServicesPreStart` calls `ensureIDMappedViewsAtStart`, which reads
the label back and runs the same `ensureViewForRoot` proof per root before
Docker starts the container. Containers without the label (rootful daemons,
pre-feature containers) are left entirely alone.

### Agent Bootstrap Delivery (`agent_bootstrap.go`)

Per-agent registration material the CLI hands a managed container at boot.

```go
type AgentBootstrap struct {
    CertPEM, KeyPEM []byte  // mTLS leaf + key, signed by CLI CA
    CACertPEM       []byte  // CP server-trust CA (CLI CA cert)
    Assertion       string  // Hydra client_assertion JWT (single-use)
}

GenerateAgentBootstrap(caCertPath, caKeyPath string, project auth.ProjectSlug, agent auth.AgentName, containerID, hydraTokenURL string, signingKey *ecdsa.PrivateKey) (*AgentBootstrap, error)
WriteAgentBootstrapToContainer(ctx, containerID, copyFn CopyToContainerFn, b *AgentBootstrap) error
InstallAgentBootstrapMaterial(ctx, caCertPath, caKeyPath, signingKey, opts InstallAgentBootstrapOptions) error
```

The assertion's `iat` is minted in the host clock (the source of truth — Docker forces the CP/VM clock to track the host); there is **no** iat correction and **no** CP boot at create time. The container only needs the CP clock converged before it STARTS — the every-start `BootstrapServicesPreStart` CP-ensure (`Manager.Start`, which blocks until the CP clock is in sync) handles that before clawkerd ever exchanges this baked assertion. Creating a container must not spin up CP.

`project` + `agent` (user-typed short identifiers) feed `auth.AgentFullName` to compose the per-agent identity (`clawker.<project>.<agent>`), which rides in a `urn:clawker:agent:<full-name>` URI SAN on the minted cert. The x509 CN is the deterministic `consts.ContainerClawkerd` literal (the binary identity), not a per-agent value.

`WriteAgentBootstrapToContainer` tars four files into `consts.BootstrapDir` (dir 0700, files 0400). Uses container writable layer (not tmpfs -- Docker's CopyToContainer cannot pre-populate tmpfs mounts).

### Container Init (`containerfs.go`)

One-time Claude config initialization for new containers, called by `CreateContainer` when config volume is fresh.

```go
err := shared.InitContainerConfig(ctx, shared.InitConfigOpts{
    ProjectName:      "myapp",
    AgentName:        "dev",
    HarnessName:      bundle.Name,
    ContainerWorkDir: wsResult.ContainerPath,
    Harness:          cfg.HarnessConfigFor(bundle.Name),
    Staging:          bundle.Manifest.Staging,
    Volumes:          bundle.Manifest.Volumes,
    FreshVolumes:     wsResult.ConfigVolumeResult.CreatedByName,
    CopyToVolume:     client.CopyToVolume,
})
```

Onboarding bypass is image-level -- CP's generic seed-apply step places the harness's `.config.json` seed from the image's `~/.clawker/seed/` staging dir on first boot.

### Image Placeholder Resolution (`image.go`)

`ParseImagePlaceholder(image)` splits the `@` / `@:tag` image placeholder (ok=false for literal references). `ResolvePlaceholderImage(ctx, client, cfg, ios, projectName, harnessTag, commandVerb)` resolves the placeholder to a built image reference via `client.ResolveImageWithSource` — an explicit tag must name a known harness; no built image prints next-steps guidance (`clawker build`) and returns `cmdutil.SilentError`.

### Container Start Orchestration (`container_start.go`)

Three-phase orchestration: pre-start bootstrap, Docker start, post-start bootstrap.

**`CommandOpts`** -- DI container with lazy function closures:

| Field | Type | Purpose |
|-------|------|---------|
| `Client` | `func(ctx) (*docker.Client, error)` | Docker client provider |
| `Config` | `func() (config.Config, error)` | Config provider (required) |
| `IOStreams` | `*iostreams.IOStreams` | Terminal reach for mid-boot CP assistance prompts (required) |
| `HostProxy` | `func() hostproxy.Service` | Host proxy provider |
| `ControlPlane` | `func(ctx) (cpmanager.Manager, error)` | CP container lifecycle |
| `AdminClient` | `func(ctx) (adminv1.AdminServiceClient, error)` | CP gRPC client (mTLS + OAuth2) |
| `SocketBridge` | `func() socketbridge.SocketBridgeManager` | Socket bridge provider |
| `Logger` | `func() (*logger.Logger, error)` | Logger provider |
| `AgentName` | `string` | Short agent name (set on new-container starts; empty on restart) |
| `Project` | `string` | Project slug for composite identity |

Nil providers safely skipped (debug logged). Required: `Config`, and `IOStreams` (the struct field, not a provider) — `BootstrapServicesPreStart` refuses a nil IOStreams up front, because a nil is always a wiring bug (headless runs carry a non-TTY IOStreams; prompt-suitability is `CanPrompt`'s call inside `AssistSOS`) and would silently downgrade a control plane SOS to a plain error instead of prompting.

**Functions**:
- `BootstrapServicesPreStart(ctx, container, cmdOpts)` -- firewall rules sync + daemon ensure + health wait (60s) + host proxy + ID-mapped view re-establishment (`ensureIDMappedViewsAtStart` — containers stamped with `consts.LabelIDMapRoots` get their workspace views re-proven before Docker resolves bind sources; see "ID-mapped workspace views") + always-deliver the `agent.pre_run` hook to `~/.clawker/pre-run.sh` (user script when set, no-op when unset; not firewall-gated; copy failure aborts the start). Now requires a working `Client` provider.
- `BootstrapServicesPostStart(ctx, container, cmdOpts)` -- eBPF attachment + socket bridge
- `ContainerStart(ctx, cmdOpts, startOpts) (*mobyClient.ContainerStartResult, error)` -- runs all three phases; errors abort immediately. The docker client is resolved BEFORE pre-start so a failure can reap. Pre-start and Docker-start failures route through `ReapFailedStart`; post-start failures don't (the container is running). The result is the SDK's verbatim; nil means the Docker start call was never reached — the wrapper never fabricates an SDK result value (moby reserves the right to add fields to ContainerStartResult).
- `ReapFailedStart(client, containerID, startErr) error` -- reap-on-failed-start: when a start sequence fails, removes the container ONLY if it is destined for AutoRemove (`--rm`) and inspect proves it not running (nil `State` = unknown → untouched, a force-remove demands proof). Docker honors AutoRemove solely on exit-after-start, so a `--rm` container whose start never succeeded would otherwise squat its name forever in the `created` state, blocking a re-run. Non-AutoRemove and running containers are left untouched. NotFound/not-managed from inspect or remove is benign — the daemon already removed it. Always returns a non-nil error derived from `startErr` (the `ReapedNotice` const carries the user-facing removed-it message); cleanup uses a background context so Ctrl+C cannot abort it. Every start-sequence failure path routes through it; the nuance worth knowing: `run` (both its attach and detach paths), plain `restart`, and `start --attach` call it directly because they bootstrap without going through `ContainerStart` — only `start`'s non-attach path and `restart --signal` do.

### Types

| Type | Purpose |
|------|---------|
| `ContainerCreateOptions` | All container CLI flags |
| `CommandOpts` | DI container with lazy closures + AgentName/Project |
| `CreateContainerOptions` | Inputs: Client, Config, ProjectName, Options, Flags, Version, ProjectManager, ProjectRegistry, HostProxy, Log, IOStreams (**required**), Is256Color, IsTrueColor |
| `CreateContainerResult` | Outputs: ContainerID, AgentName, ContainerName, WorkDir, HostProxyRunning |
| `ListOpts` / `MapOpts` / `PortOpts` / `NetworkOpt` | pflag.Value types for repeatable/map/port/network flags |
| `CopyToVolumeFn` / `CopyToContainerFn` / `CopyFromContainerFn` | Function types for Docker copy operations |
| `InitConfigOpts` | Project/agent/harness names (harness name keys the harness-scoped volume identities), ContainerWorkDir, Harness+Staging+Volumes+FreshVolumes, CopyToVolumeFn, Log |
| `InjectPostInitOpts` | Container ID, Script, Cfg, CopyToContainerFn, Log |
| `InjectHookOpts` | Container ID, Script, Name, Cfg, CopyToContainerFn, Log |
| `AgentBootstrap` | CertPEM, KeyPEM, CACertPEM, Assertion |

### Functions

| Function | Description |
|----------|-------------|
| `NewContainerOptions()` | Create ContainerCreateOptions with initialized pflag.Value fields |
| `AddFlags(flags, opts)` | Register all container flags on a pflag.FlagSet |
| `MarkMutuallyExclusive(cmd)` | Mark `--agent`/`--name` mutually exclusive |
| `CreateContainer(ctx, opts)` | Single entry point -- workspace, config, env, create, inject |
| `NeedsSocketBridge(security)` | Check if GPG/SSH bridge needed from the project's `security:` block |
| `InitContainerConfig(ctx, opts)` | Copy host Claude config to volume |
| `InjectHookScript(ctx, opts)` | Tar a shell-wrapped hook (shebang from `opts.Shell`, default `zsh`) to `~/.clawker/<Name>.sh`; empty `Script` → no-op wrapper (always-deliver overwrites stale content) |
| `InjectPostInitScript(ctx, opts)` | Thin wrapper over `InjectHookScript` pinned to the `post-init` hook; used by the create path |
| `ResolveAgentEnv(agent, harnessCfg, harnessName, projectDir, log) (map[string]string, []string, error)` | Merges `agent.*` then `harnesses.<harnessName>.*` (harness values win on key collision) into one map. Seeds `HostPassthroughEnv()` (`TERM_PROGRAM`, `TERM_PROGRAM_VERSION`) from the host first when set, lowest precedence. Within each scope, precedence is env_file < from_env < env. Returns the merged env plus non-fatal warnings (missing `env_file` var, unset `from_env` var) |
| `GenerateAgentBootstrap(...)` | Mint mTLS cert + JWT assertion for agent |
| `WriteAgentBootstrapToContainer(...)` | Tar bootstrap files into container |
| `InstallAgentBootstrapMaterial(...)` | Create-time install of agent bootstrap material |
| `NewListOpts` / `NewListOptsRef` / `NewMapOpts` / `NewPortOpts` | pflag.Value constructors |
| `NewCopyToContainerFn(client)` | Wraps `docker.Client.CopyToContainer` |

## Security Defaults and Grant Labels (`container_create.go`)

- **no-new-privileges**: the host config adds `no-new-privileges` to `SecurityOpt` by default. Setuid binaries in the image then cannot raise the privileges of the agent. When the user passes `--security-opt no-new-privileges` (true or false), the user value replaces the default.
- **Process limit**: `--pids-limit` defaults to `consts.DefaultPidsLimit` (4096). `-1` sets no limit. `0` leaves `HostConfig.PidsLimit` unset (Docker default).
- **Host-action grant labels**: `createAndBootstrapContainer` stamps `dev.clawker.host_proxy` (`consts.LabelHostProxy`, from `security.enable_host_proxy`) and `dev.clawker.git_https` (`consts.LabelGitHTTPS`, from `security.git_credentials.forward_https`) as bool strings. The CP reads these labels to authorize the AgentService host actions, because the CP cannot read the project config. A config change takes effect at the next create.

## Worktree Resolution (`resolveWorkDir`)

Resolves host path for container workspace mount when `--worktree` is set:

1. `cmdutil.ParseWorktreeFlag(value, agentName)` -> `WorktreeSpec{Branch, Base}`
2. `proj.CreateWorktree(ctx, branch, base, false)` -- on `ErrWorktreeExists`, falls back to `proj.GetWorktree`
3. Only `WorktreeHealthy` accepted; stale -> error suggesting `clawker worktree prune`
4. Returns `(worktreePath, proj.RepoPath(), nil)`

The `--worktree` flag is idempotent (get-or-create), unlike `clawker worktree add` (create-only). It is a limited happy-path shortcut: it always passes `noTrack=false` (default track-on-match — a branch matching a remote-tracking ref is checked out from the remote tip with upstream configured). The `--no-track` opt-out lives only on `clawker worktree add`, not on this shortcut.

A command that starts in a recorded worktree without `--worktree` uses that worktree as the workspace (`resolveProjectRoot` returns the worktree directory). `prepareWorkspace` gets the main root from `worktreeMainRoot` (`project.MainRoot`). It sets `ProjectRootDir` to the main root, so the container is a worktree container as with `--worktree`: the main `.git` is mounted, and `SetupMounts` rejects snapshot mode with `workspace.ErrWorktreeSnapshot`. The ignore file is read from the main root.

## Home Directory Safety (`safety.go`)

`IsOutsideHome(dir string) bool` -- pure function, returns `true` when `dir` is `$HOME` itself or outside `$HOME`. Uses `filepath.EvalSymlinks` + `filepath.Rel`. Returns `false` on resolution error (conservative).

## Dependencies

Imports: `internal/auth`, `internal/bundle`, `internal/bundler`, `internal/clawker`, `internal/cmdutil`, `internal/config`, `internal/consts`, `internal/containerfs`, `internal/dotenv`, `controlplane/manager` (the `Manager` noun) + `internal/cmd/controlplane/shared` (`AssistSOS`), `internal/docker`, `internal/git`, `internal/hostproxy`, `internal/idmap`, `internal/iostreams`, `internal/logger`, `internal/project`, `internal/socketbridge`, `internal/sudo`, `internal/workspace`, `api/admin/v1`. Never `pkg/whail` directly — only `internal/docker` may import it (see code-style rules).

## Testing

- `shared/init_test.go` -- `CreateContainer` with `mocks.FakeClient` + `hostproxytest.MockManager`
- `shared/container_create_test.go` -- Flag parsing, BuildConfigs, ValidateFlags, pflag.Value types
- `shared/container_start_test.go` -- `BootstrapServicesPreStart`/`PostStart` nil-safety, pre-run delivery, `ContainerStart` client validation
- `shared/idmap_internal_test.go` -- `ensureIDMappedWorkspace` gates (rootful untouched, daemon never queried without binds, non-interactive decline, remote-daemon refusal), `ensureIDMappedViewsAtStart` label handling, `workspaceRoots` ordering
- `shared/agent_bootstrap_test.go` -- `GenerateAgentBootstrap`, `WriteAgentBootstrapToContainer` tar shape, `InstallAgentBootstrapMaterial`
- `shared/image_test.go` -- `validatePlaceholderHarness` reserved-tag rejection
- `shared/containerfs_test.go` -- Mock CopyToVolume/CopyToContainer trackers
- `shared/workdir_test.go` -- `resolveWorkDir` worktree idempotent reuse
- `shared/safety_test.go` -- `IsOutsideHome` boundary cases
