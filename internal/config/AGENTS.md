# Config Package

## Related Docs

- `mem:architecture` — package boundaries and config's place in the DAG.
- `mem:design` — config precedence and project resolution rationale.
- `internal/storage/AGENTS.md` — underlying store engine, merge strategy, write model. Its Struct Tag Contract section is the checklist for `schema.go` and `defaults.go` changes; its Store-backed package contract is the construction contract this package follows.
- `internal/storeui/AGENTS.md` — the store-editor checklist for domain adapters under `storeui/`.

## Architecture

Two `storage.Store[T]` instances wrapped by a thin `configImpl`.

- `Store[Project]` — project config (`clawker.yaml`, `clawker.local.yaml`), walk-up + config dir discovery.
- `Store[Settings]` — user settings (`settings.yaml`), config dir only.

Both stores use `storage.WithDefaultsFromStruct[T]()` to generate defaults from `default` struct tags on schema types, guaranteeing critical values (firewall, logging, monitoring) are always present, even with no files on disk.

Both stores also pass `storage.WithHeader(schemaHeader(...))`, so every write stamps a `# yaml-language-server: $schema=` header into `clawker.yaml` / `settings.yaml` for editor validation (the directive line is composed here — storage stamps an opaque header block). The URL is built at load time from `consts.SchemaURL(file, consts.SchemaRef(build.Version, build.Revision))` — the ref is always frozen (a release binary's own version tag, a git-describe base tag, or a commit SHA; never a branch), with the main ref reserved for builds carrying no VCS metadata at all. Derivation lives in config, not the Factory, because `NewConfig` is called directly by every binary (CLI, CP, host proxy, bridge) and all must stamp the same header for the same build. `NewProjectStoreFromPreset` (used by `clawker init`) wires the project URL too, so the very first written file carries the header. The JSON Schemas are generated from the same struct tags by `cmd/gen-docs` (`docs/GenJSONSchema` → `docs/schemas/*.json`).

**Precedence** (highest to lowest): project `clawker.yaml` (walk-up: closest to CWD wins) > user `clawker.yaml` in config dir > defaults YAML string.

**Config floor**: `NewConfig` loads without a file layer, so setup and host-level commands (`init`, `settings`) and daemons keep the defaults-only behavior. `RequireConfigFile(cfg)` is the floor: it returns `ErrNoConfigFound` naming both paths when no project file under the root and no user-level file is loaded. The root command calls it for each command that needs a project. `cfg.Scope()` reports `ScopeProject` when a layer sits under `cfg.ProjectRoot()`, else `ScopeGlobal`. A layer in the config dir is the user-level file and never gives project scope, also when the config dir is below the root (a project at `$HOME`); `internal/docker.ImageProject` uses it.

Config dir resolution: `CLAWKER_CONFIG_DIR` > `$XDG_CONFIG_HOME/clawker` > `$AppData/clawker` (Windows) > `~/.config/clawker`
Data dir: `CLAWKER_DATA_DIR` > `$XDG_DATA_HOME/clawker` > `~/.local/share/clawker`
State dir: `CLAWKER_STATE_DIR` > `$XDG_STATE_HOME/clawker` > `~/.local/state/clawker`

## Boundary

- `config` owns **path resolution primitives** and file-backed config I/O (`ConfigDir()`, `DataDir()`, `StateDir()`).
- `config` does **not** own project CRUD, slug/key resolution, worktree lifecycle, or project-root resolution — those belong in `internal/project`. Project-root resolution lives there as methods on the exported `Registry` facade (`project.Registry.ResolveRoot`/`CurrentRoot`, registry-backed; `config` cannot read the registry schema without depending on the project domain).

## Files

| File | Purpose |
| --- | --- |
| `config.go` | `Config` interface, `configImpl` struct, constructors (`NewConfig`, `NewBlankConfig`, `NewFromString`), store accessors, value accessors. Also `BundleDeclarationsAt(root)` — bundle declarations of ONE project root without a full config load (dual-placement probe of EVERY directory under the root — nested walk-up layers are declaring layers; dot-dirs/symlinks not descended; permission-denied SUBdirs skipped and returned as the second value for the caller to surface, mid-walk-vanished SUBdirs (build churn) skipped silently, unreadable root stays fatal — for the project + local files, bundles-node validation only, deliberately NO migrations and NO writes since it runs against other projects' files): the loader behind the bundle cache's GC roots, which union every REGISTERED project's declared source values |
| `consts.go` | Deprecated Config interface wrappers + config-backed accessors + the unexported `key*` schema key segments (the addressing vocabulary the accessors and migrations share). Only non-deprecated exports: `Mode` type (`ModeBind`/`ModeSnapshot`). String constants and path helpers live in `internal/consts`. |
| `schema.go` | All persisted schema structs + `ParseMode()` + convenience methods; `EgressRule` + egress vocabulary consts |
| `harness_schema.go` | Harness `harness.yaml` manifest shape (`Manifest`, `VolumeSpec`, `VersionSpec`, `Seed`, `Staging`, `CopySpec`, `JSONRewrite`, `MountSpec`, `ManagedPromptSpec`) + closed-vocabulary consts (resolvers, seed-apply tokens, JSON-rewrite kinds, managed-prompt owners `PromptOwnerRoot`/`PromptOwnerUser`). Parsed here; loaded/validated/rendered by `internal/bundler` |
| `stack_schema.go` | Stack `stack.yaml` manifest shape (`StackManifest` — the metadata half; fragments are loaded by `internal/bundler`) |
| `monitoring_schema.go` | Monitoring unit `monitoring.yaml` manifest shape (`MonitoringUnitManifest`, `MonitoringLogLane`, `MonitoringUnitMetrics`, `MetricRename`) + retention vocab (`MonitoringRetentionDefault`/`Custom`). Loaded/validated by `internal/bundler`; consumed by `internal/monitor` generation |
| `path_semantics.go` | Manifest path helpers: `ExpandHostPath` (`~`/`$VAR`/`${VAR:-fallback}` expansion), `NormalizeContainerPath`, `HasGlobMeta` |
| `defaults.go` | Firewall rules (`requiredFirewallDomains`, `requiredFirewallRules`), `DefaultIgnoreFile` |
| `presets.go` | Language preset definitions (`Preset` type, `Presets()` function) for project init |
| `resolve.go` | `ConfigDir()`/`DataDir()`/`StateDir()` package-level delegates to `internal/consts` |
| `port.go` | `Port` type with `UnmarshalYAML` — typed wrapper for settings port fields |
| `egress_port.go` | `ParsePortSpec`, `ValidatePortSpec`, `PortSpan`, `SinglePort` — port range parsing for egress rules |
| `migrations.go` | `ProjectMigrations()`, `SettingsMigrations()` — schema migration functions applied at load time, per file layer. Project chain (in order): legacy run-list → `[]string` conversion; strip of deleted `build.image`/`build.dockerfile`/`build.context`/`agent.claude_code.use_host_auth` keys (one-shot stderr notice naming each key + value + replacement); `agent.claude_code` → `harnesses.claude` rewrite (field-for-field move, or drop with a notice when a `harnesses.claude` entry already out-ranks it; the read shim in `config.go` (`HarnessConfigFor`) stays for unmigrated read-only contexts). Before the move, `filterHarnessBlockForMove` strips everything the strict `harnesses:` front door (`validate.go`) would reject — unknown fields, unknown `config` sub-fields, an out-of-vocabulary `config.strategy` — surfacing each stripped key + value in a notice: moving them raw would durably rewrite the file into a shape `validateProjectNodes` rejects on that same load and every one after. All notices go through `storage.Store.Noticef` + `MigratingLayerPath()`, so each names its owning file and prints only after the rewrite commits (a failed rewrite degrades to in-memory migration with a warning; see `internal/storage/AGENTS.md`). Settings chain: silent removal of legacy monitoring keys (no notice: the keys have no effect); `docker.socket` → `docker.host` rename (a carried leading-`/` PATH is prefixed `unix://` — the new key holds an ADDRESS and the Docker SDK rejects schemeless values; scheme-qualified values carry verbatim; a pre-existing `docker.host` wins the collision and drops `socket` with a warning); silent removal of `host_proxy.manager` and `host_proxy.daemon.port` (the host proxy dials out to the CP and has no listener port) |
| `validate.go` | `validateProjectNodes(*storage.Store[Project]) error` — front-door validation for the `harnesses:`, `build.harnesses:`, and `bundles:` nodes, called by `NewConfig`/`NewFromString`/`NewBlankConfig`/`NewProjectStoreFromPreset`. Walks each discovered layer (never the merged tree, so errors name the actual file) and rejects a bad harness/overlay name or `build.harness` selection value (`internal/consts.ValidateHarnessRef` — bare or qualified, reserved aliases bare-only; `build.harness` must also be a string), a bad stack-name reference (`build.stacks`, overlay `stacks`, via `consts.ValidateComponentRef`), an unknown field under one of these nodes, a `harnesses.<name>.config.strategy` outside the copy/fresh vocabulary, or a malformed `bundles:` source. `ValidateBundleSource` is the typed write-front-door twin for `clawker bundle install`. Settings has no front-door validator. NOT invoked on the `ProjectStore().Set`/`Write` mutation path — a write front-door must call it (or equivalent per-value checks) itself |
| `storeui/project/` | `Overrides`, `LayerTargets`, `Edit` — project store UI helpers |
| `storeui/settings/` | `Overrides`, `LayerTargets`, `Edit` — settings store UI helpers |
| `config_test.go` | Tests: constructors, defaults, validation, typed mutation, persistence, constants, env var overrides |
| `mocks/config_mock.go` | moq-generated `ConfigMock` (do not edit) |
| `mocks/stubs.go` | Test helpers: `NewBlankConfig()`, `NewFromString(projectYAML, settingsYAML)`, `NewIsolatedTestConfig(t)`, `SecurityConfig(mutators...)` |

## Public API

### Constructors & Package Functions

```go
func NewConfig(opts ...NewConfigOption) (Config, error)          // Full production loading (defaults + discovery + merge); loads without a file layer
func RequireConfigFile(cfg Config) error                         // ErrNoConfigFound when no project file and no user-level file is loaded
func UserConfigFile(cfg Config) string                          // Path of the loaded user-level clawker.yaml / clawker.yml, or ""
func WithProjectRoot(root string) NewConfigOption                // Bounds project-config walk-up at root (caller resolves it, e.g. project.Registry.ResolveRoot). Empty root → walk-up disabled (config-dir only; correct for CP/host-proxy/bridge daemons).
func WithWorktreeOf(root string) NewConfigOption                 // cwd is in a worktree of the project at root (root is not an ancestor of cwd). Loads the project files of root itself, no walk-up; files in the worktree checkout are not read. root is also ProjectRoot(). The caller gets root from project.MainRoot.
func NewBlankConfig() (Config, error)                           // Defaults only, no file discovery (test double base)
func NewFromString(projectYAML, settingsYAML string) (Config, error) // Raw YAML, NO defaults (precise test control)
func NewProjectStoreFromPreset(presetYAML string) (*storage.Store[Project], error) // Isolated project store seeded from preset YAML only (storage.NewFromString) — no file discovery, no user-level merging. For project init.
func ProjectConfigExistsIn(dir string) (bool, error)            // Does dir itself hold a project config file? (both filenames, dual placement, migrations wired; no walk-up, no config dir)
func Presets() []Preset                                         // Language preset definitions for project init
func ConfigDir() string                                         // Config directory path
func DataDir() string                                           // XDG data dir (~/.local/share/clawker)
func StateDir() string                                          // XDG state dir (~/.local/state/clawker)
// Deprecated: use consts.SettingsFilePath / consts.UserProjectConfigFilePath.
func SettingsFilePath() (string, error)
func UserProjectConfigFilePath() (string, error)
```

### Config Interface (method groups)

**Value accessors** (the preferred consumer surface). There is **no whole-schema
getter** — `Project() *Project` and `Settings() *Settings` are gone. A consumer
asks for the one value, or the one nested block that genuinely travels together,
that it needs; every accessor is one `storage.Get[V]` on the key it names, with
`ErrKeyNotFound` (unset) folded onto the zero value. Schema defaults reach the
accessors through the store's defaults layer, never through a second
accessor-level default — the one exception is `FirewallEnabled()`, whose domain
default is `true`.

| Project (`clawker.yaml`) | Key | Returns |
| --- | --- | --- |
| `ProjectName()` | `name` | `string` |
| `Aliases()` | `aliases` | `map[string]string` |
| `BuildConfig()` | `build` | `BuildConfig` |
| `AgentConfig()` | `agent` | `AgentConfig` |
| `WorkspaceDefaultMode()` | `workspace.default_mode` | `string` |
| `SecurityConfig()` | `security` | `SecurityConfig` |
| `HarnessConfigFor(name)` | `harnesses.<name>` (→ legacy `agent.claude_code` for the default harness) | `*HarnessConfig` (nil-tolerant) |
| `PostInitFor(name)` / `PreRunFor(name)` | `agent.post_init` + `harnesses.<name>.post_init` (resp. `pre_run`) | `string` |
| `MonitorExtensions()` | `monitor.extensions` | `[]string` |
| `ProjectEgressRules()` | `security.firewall.rules` + `add_domains` | `[]EgressRule` |
| `BundleDeclarations()` | per-layer `bundles` | `[]BundleDeclaration` |
| `ProjectRoot()` | (the walk-up anchor) | `string` |

| Settings (`settings.yaml`) | Key | Returns |
| --- | --- | --- |
| `LoggingConfig()` | `logging` | `LoggingConfig` |
| `MonitoringConfig()` | `monitoring` | `MonitoringConfig` |
| `HostProxyConfig()` | `host_proxy` | `HostProxyConfig` |
| `ControlPlaneSettings()` | `control_plane` | `ControlPlaneSettings` |
| `FirewallEnabled()` | `firewall.enable` (default **true**) | `bool` |
| `DockerHost()` | `docker.host` (`$DOCKER_HOST` wins, then the setting, then the active docker context, then `/var/run/docker.sock`; returned raw, no stripping, no validation) | `string` |

`HarnessConfigFor` addresses the map entry as a **key segment**, so a qualified
harness name (`namespace.bundle.component`) is matched exactly — a dotted key
can no longer be reparsed into nested nodes.

**Store accessors** (the raw-verb escape hatch — mutation lives here):
```go
ProjectStore() *storage.Store[Project]     // Direct access to project config store
SettingsStore() *storage.Store[Settings]   // Direct access to settings store
```

`configImpl` is the one store-backed package that does **not** embed
`*storage.Store[T]`: two schemas means two stores, whose promoted verb sets
would collide. These two accessors are the named escape hatches embedding would
otherwise provide.

`ProjectEgressRules()` returns the project's `security.firewall` contribution as `[]EgressRule`: explicit rules verbatim, then `add_domains` shorthand expansions. It deliberately excludes the harness's required egress floor — that lives in the harness bundle's `harness.yaml` and is composed in by `bundler.EgressRules(cfg, name)`, which is what firewall sync paths call.

**Mutation**: `ProjectStore().Set(key []string, value)` / `SettingsStore().Set(...)` — keys are **segment slices** (`[]string{"agent", "editor"}`), never dotted strings, so a map key containing a dot (an alias named `a.b`, a qualified harness name) is addressed exactly. `Remove(key ...string)` is the one unset verb (`Set(key, nil)` is `ErrNilValue`). Persist with `Write()` (or `WriteFieldTo(path, key...)` for one field to one layer).

**Filename accessors**: `ProjectConfigFileName()` (`"clawker.yaml"`), `SettingsFileName()` (`"settings.yaml"`). The registry filename is `consts.RegistryFile` (`"registry.yaml"`) — there is no Config accessor for it; `internal/project` owns the registry.

**Path resolution**: `ConfigDirEnvVar()`, `StateDirEnvVar()`, `DataDirEnvVar()`, `TestRepoDirEnvVar()` (project-root / ignore-file resolution lives in `internal/project`)

**Subdir helpers** (ensure + return path): `MonitorSubdir()`, `BuildSubdir()`, `LogsSubdir()`, `PidsSubdir()`, `BridgesSubdir()`, `ShareSubdir()`, `FirewallDataSubdir()`, `FirewallCertSubdir()`

**PID/log file helpers**: `BridgePIDFilePath(containerID)`, `HostProxyPIDFilePath()`, `HostProxyLogFilePath()`

**Domain/network**: `Domain()` (the clawker domain), `LabelDomain()` (the label domain), `ClawkerNetwork()` (the clawker network name)

**Label keys**: `LabelPrefix()`, `LabelManaged()`, `LabelProject()`, `LabelAgent()`, `LabelVersion()`, `LabelImage()`, `LabelCreated()`, `LabelWorkdir()`, `LabelPurpose()`, `PurposeAgent()`, `PurposeMonitoring()`, `PurposeFirewall()`, `LabelTestName()`, `LabelTest()`, `LabelE2ETest()`, `ManagedLabelValue()`, `EngineLabelPrefix()`, `EngineManagedLabel()`

**Container constants**: `ContainerUID()` / `ContainerGID()` — deprecated delegates to `consts.ContainerUID()` / `consts.ContainerGID()`. The underlying consts resolve once at package init: on Linux hosts from `os.Getuid()` / `os.Getgid()` (the CLI invoker), falling back to 1001 when the kernel returns 0 (sudo) or -1; on non-Linux hosts (macOS, Windows) the fallback 1001 is taken unconditionally because Docker Desktop's virtiofs / gRPC-FUSE share masks container UID/GID at the boundary and baking the host's numeric IDs would also risk `groupadd --gid` collisions with low base-image GIDs (e.g. macOS staff=20 vs Debian dialout=20). CP-side code must use `consts.HostUID()` / `consts.HostGID()` instead — inside the CP container `os.Getuid()` is the CP image's UID, not the host's. See `internal/consts/controlplane.go`.

### Exported Mode Type (consts.go)

```go
type Mode string
const ModeBind     Mode = "bind"
const ModeSnapshot Mode = "snapshot"
```

`ParseMode(s string) (Mode, error)` lives in `schema.go`. Empty string defaults to `ModeBind`.

### Schema Types (schema.go, harness_schema.go, stack_schema.go)

`Project` and `Settings` implement `storage.Schema` via `Fields() FieldSet`. All exported leaf fields carry `desc`, `label`, and `default` struct tags — the single source of truth for field metadata. Critical fields also carry `required:"true"`. CI enforces non-empty descriptions via `TestProjectFields_AllFieldsHaveDescriptions` and `TestSettingsFields_AllFieldsHaveDescriptions`. When adding a new field, always include `desc`, `label`, and `default` tags (and `required:"true"` if the field must always have a value).

**Top-level**: `Project`, `Settings`, `LoggingConfig`, `OtelConfig`, `MonitoringConfig`, `TelemetryConfig`, `HostProxyConfig`, `HostProxyDaemonConfig`

**Build**: `BuildConfig`, `DockerInstructions`, `CopyInstruction`, `ArgDefinition`, `InjectConfig`, `HarnessBuildOverlay`, `HarnessOverlayInject`

**Harnesses map + build overlay** (project-side, `clawker.yaml`): `Project.Harnesses map[string]HarnessConfig` (`harnesses:`) is the per-harness init-config block, keyed by possibly-qualified harness name (bare or `namespace.bundle.component`); build-time harness resolution goes through `internal/bundle`'s three-tier resolver. `Project.Build.Harness` (`build.harness`) is the default-harness selection key — the harness used when a command selects none (bare `clawker build`, bare `@`); a scalar, so the highest layer that sets it wins wholesale, and an explicit `-t`/`@:<harness>` always beats it (consumed by `bundler.ResolveHarnessName`). The old harness path-registry field (`HarnessConfig.Path`) and its monitoring settings twin are gone — this schema carries init-config only, no path pointers. There is NO project stack path-registry: custom stacks are authored as loose convention dirs (`.clawker/stacks/<name>/`) or installed bundles, resolved by `internal/bundle`. `Project.Build.Harnesses map[string]HarnessBuildOverlay` (`build.harnesses:`) is the per-harness build overlay — the same packages/stacks/inject primitives as the base `BuildConfig` fields, scoped to one harness's image; `HarnessOverlayInject` only exposes `user_commands`/`before_entrypoint` (harness-image inject points), never the base-image ones. Harness/overlay names are validated by `internal/consts.ValidateHarnessRef` and every stack-name reference (`build.stacks`, `build.harnesses.<name>.stacks`) by `ValidateComponentRef` (both accept bare or qualified spellings; reserved image-tag aliases are rejected bare-only), enforced at load by `validate.go`. Monitoring selection lives in the project's `monitor.extensions` (clawker.yaml, override-merge) and seeds via `monitor up`; there is no host-global monitoring-unit registry in settings.

**Harness/stack manifest shapes** (harness_schema.go, stack_schema.go — the persisted `harness.yaml`/`stack.yaml` file shapes, NOT `storage.Schema` implementers): `Manifest` (`version`, `volumes`, `seeds`, `staging`, `egress`, `stacks`) with nested `VolumeSpec`, `VersionSpec`, `Seed`, `Staging`, `CopySpec`, `JSONRewrite`, `MountSpec`; and `StackManifest` (`description` only). Their closed vocabularies are consts alongside them: version resolvers (`ResolverNPM`/`ResolverGitHubRelease`/`ResolverNone`), seed-apply tokens (`SeedApplyCopyIfMissing`/`SeedApplyCopyIfMissingOrEmpty`/`SeedApplyJSONMerge`), and JSON-rewrite kinds (`RewritePrefixSwap`/`RewriteReplaceWithWorkdir`). `config` owns only these shapes + vocab; `internal/bundler` loads, validates, resolves lineage, and renders them. Manifest path helpers (`ExpandHostPath`, `NormalizeContainerPath`, `HasGlobMeta`) live in `path_semantics.go`.

**Agent**: `AgentConfig`, `ClaudeCodeConfig`, `ClaudeCodeConfigOptions`

**Workspace/Security**: `WorkspaceConfig` (`DefaultMode`), `SecurityConfig`, `FirewallConfig`, `GitCredentialsConfig`

**Egress vocabulary constants** (schema.go, next to `EgressRule` — the single home for these tokens): `EgressProtoHTTPS`, `EgressPortHTTPS`, `EgressActionAllow`, `EgressActionDeny`. Used by `ProjectEgressRules()` add_domains expansion and the built-in firewall defaults (`defaults.go`); reference these instead of spelling the literals. The harness egress floor is a `harness.yaml` `egress:` list that decodes directly as `[]EgressRule` (`config.Manifest.Egress`) — no conversion layer — and `bundler.EgressRules` composes it ahead of the project rules.

**Registry**: the registry schema (`ProjectRegistry`, `ProjectEntry`, `WorktreeEntry`) lives in `internal/project` — its sole owner. `config` has no registry surface.

**Errors**: `KeyNotFoundError` (struct with `Key string` field, implements `error`). The project-resolution error (`ErrNotInProject`) lives in `internal/project`.

### Test Helpers (`mocks/stubs.go`)

Import as `configmocks "github.com/schmitthub/clawker/internal/config/mocks"`.

| Helper | Returns | Use case |
| --- | --- | --- |
| `NewBlankConfig()` | `*ConfigMock` | Default test double with defaults; read-only |
| `NewFromString(projectYAML, settingsYAML)` | `*ConfigMock` | Specific YAML values, NO defaults; read-only |
| `NewIsolatedTestConfig(t)` | `Config` | File-backed; supports `ProjectStore().Set(key, value)`, `Write()`, env overrides |
| `SecurityConfig(mutators ...func(*config.SecurityConfig))` | `SecurityConfig` | A `SecurityConfig` **value** for code that takes one directly rather than through a `Config` double. No mutators = the "project declares no `security:` block" baseline; one mutator per field a test actually cares about |

`NewBlankConfig`/`NewFromString` return moq `*ConfigMock` whose every read Func delegates to a seeded in-memory `Config` (built on `config.NewFromString`, the option-free seam: no discovery, no disk). Override any Func field for partial mocking; moq records calls (`mock.BuildConfigCalls()` etc.). The store accessors hand back the seam's real stores, which have **no write path** — `Write()` through them fails by design. For mutation tests use `NewIsolatedTestConfig`, which is file-backed.

## Gotchas

- **No whole-schema read anywhere** — `Read()` is gone from the engine and `Project()`/`Settings()` are gone from the interface. Package-internal code reads with `storage.Get[V](store, key...)`; consumers use the value accessors above.
- **Unknown fields are silently accepted** by `NewFromString`/`NewConfig` — **except** under `harnesses:` and `build.harnesses:` (including its nested `inject:`), where `validate.go`'s front-door check rejects an unknown field as a load error naming the file and key path. This is a deliberate, narrower exception to the general rule below, not a project-wide strict-decode.
- **`NewFromString` has NO defaults** — only caller-provided values. `NewBlankConfig` has defaults. This mirrors storage's `NewFromString` vs `NewStore` distinction.
- **Project vs Settings scope** — Project keys: `build`, `agent`, `workspace`, `security`, `aliases`. Settings keys: `logging`, `monitoring`, `host_proxy`, `firewall`, `control_plane`, `docker`. Project identity (name) is resolved at runtime via `project.ProjectManager.CurrentProject(ctx).Name()`, not stored in config.
- **Aliases are project config** — `Project.Aliases` (union-merged across all layers, ships default `go` and `wt` aliases) is what the CLI registers as commands; walk-up files, the user config-dir `clawker.yaml`, and shipped defaults all apply. Settings has no aliases key.
- **`*bool` pointers in schema** — Nil means "not set" (defaults apply). Non-nil `false` means "explicitly disabled". Callers must handle nil when accessing raw schema fields on a group struct. `FirewallEnabled()` and the nil-tolerant methods on the group structs (`HostProxyEnabled()`, `MountProjectsEnabled()`, `GitSSHEnabled()`, …) handle nil-to-default conversion.
- **Unset vs set-empty** — a bare `key:` is unset (transparent: lower layers and defaults show through, `Get` → `ErrKeyNotFound`, accessor → zero value); an explicit `""`/`[]`/`{}` is set-and-empty and wins the merge. Clearing a field is `Remove`, never `Set(key, "")`.
- **Nil vs zero** — Nil pointers/slices mean "not set" (excluded from storage tree). Non-nil zero values mean "explicitly set to zero" (included). This is a semantic distinction in schema design.
- **No env var overrides** — `CLAWKER_*` env vars affect only directory resolution (`CLAWKER_CONFIG_DIR`, etc.) and the global image name (`CLAWKER_GLOBAL_IMAGE_NAME`, read in `internal/docker`), not config values. The one deliberate exception: `DockerHost()` honors `$DOCKER_HOST` over `docker.host` — that variable is the docker CLI's own contract. It also reads the active docker context below the setting (`internal/docker/context`), which is the only place a stock rootless install records its daemon address. The value is a full address, scheme and all, returned raw — a caller needing a bind-mount source takes the path out of it itself.
- **Registry owned by project** — both the `ProjectRegistry`/`ProjectEntry`/`WorktreeEntry` schema types and the `Store[ProjectRegistry]` live in `internal/project`. `config` has no registry surface.
- **Harness/overlay names fail the whole load, not just the field** — `NewConfig`/`NewFromString`/`NewBlankConfig` all call `validateProjectNodes` after loading the project store; a `harnesses:`/`build.harnesses:` key that fails `internal/consts.ValidateHarnessRef` (not lowercase kebab-case, >32 chars per segment, a bad qualified segment count, or a reserved image-tag alias used bare) returns a hard error from the constructor, not a partial/degraded `Config`.
- **Cross-process safety** — All writes use an atomic temp-file rename. Only the settings store adds the `gofrs/flock` advisory lock (`WithLock`); its `.lock` file stays in the config dir. The project store does not lock: its files live in the user's repository, and a `.lock` file next to them would have to be committed or gitignored. Concurrent writes to one project file are last-writer-wins.
