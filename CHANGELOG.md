# Changelog

All notable, user-facing changes to clawker are documented here. This is the
**curated** changelog — it intentionally covers only the handful of releases
that change the user surface, not every tech-debt or dependency bump. The
exhaustive per-commit list lives in each GitHub release's "Commits" section.

The format follows Keep a Changelog, and clawker adheres to Semantic Versioning.

A release spans many merged PRs and may mix change kinds — Added, Fixed,
Changed, Removed. Each release section lists those subsections directly.

## [2026.12.1] - 2026-12-12

> **Action required:** most commands now need a registered project. If you ran clawker in a directory that is not a project, run `clawker project register` there once.

- **Added:** Clawker runs in a repository that has no clawker files. A user-level `clawker.yaml` in your config directory is enough: run `clawker project register` in the directory, and that file is the whole configuration for the project.
  - These projects share one set of images, `clawker:<tag>`, instead of one set for each project.
  - A shared image takes nothing from the project directory. Harnesses and stacks under `.clawker/` are not used, and `build.instructions.copy` entries are skipped with a notice.
  - Set `CLAWKER_GLOBAL_IMAGE_NAME` to give the shared images a different name. This keeps two clawker environments apart on one Docker daemon.
- **Added:** Commands work from inside a worktree that clawker made (`clawker worktree add` or `--worktree`). The worktree is part of its project: commands use the project name and the `clawker.yaml` of the main repository root, also when that file is not committed. `clawker run` uses the worktree as the workspace and mounts the main `.git`, as `--worktree` does.
- **Changed:** Commands that work with containers, images, volumes, networks, worktrees, harnesses and stacks need a registered project. Outside one they stop with an error that names `clawker init` and `clawker project register`. These commands still run anywhere: `init`, `project`, `settings`, `controlplane`, `firewall`, `monitor`, `bundle`, `alias`, `plugin`, `auth`, `licenses`, `host-proxy`, `bridge`, `version`.
- **Changed:** Snapshot mode from inside a clawker worktree is rejected, as it is with `--worktree`: Git did not work in the snapshot copy. `clawker init` inside a clawker worktree is rejected: the project config belongs at the main repository root.
- **Changed:** New worktree directories get mode `0750` (was `0755`).
- **Fixed:** `clawker worktree prune` also removes the Git metadata of a worktree whose directory is gone. Before, Git continued to report the branch as checked out, and `clawker worktree add` for that branch failed until you ran `git worktree prune`. A worktree that is locked, or that was moved with `git worktree move`, keeps its metadata.
- **Fixed:** A failed `clawker worktree add` leaves no empty directory.

## [2026.11.1] - 2026-11-05

- **Mythos hardened.** This release was assessed under Anthropic's Cyber Verification Program by Claude Mythos, running inside a clawker agent container with full source access and operator-approved live probes against egress, the host, sibling containers, the control plane, clawkerd and the telemetry relay. Every probe held and no path out of the sandbox was found. The method, every probe and its raw result are published at [docs.clawker.dev/mythos-assessment](https://docs.clawker.dev/mythos-assessment). The assessment covers one host and one run; it is evidence, not a guarantee.
- **Security:** Hardening from the Mythos engagement, an adversarial attempt to escape clawker's default sandbox from inside an agent container. Clawker now closes each path the engagement found:
  - DNS cannot bypass the firewall. Docker's embedded resolver also listened on a random port inside the container and forwarded queries to public resolvers, which skipped the firewall's DNS and gave a DNS exfiltration channel. The firewall now denies that resolver on every port; all DNS goes through the firewall's DNS server.
  - Docker internal names do not resolve by default. The firewall's DNS server forwarded every name under `docker.internal` to Docker's resolver, which sends names it does not know to the host's resolvers: a second DNS exfiltration channel. Now only a rule for `host.docker.internal` opens that exact name, and no name below it. On Linux Docker Engine, where Docker's resolver does not know `host.docker.internal`, the name now resolves to the Docker host gateway.
  - ICMP cannot carry data out. Unprivileged ping sockets could send echo requests with any payload to public addresses. The firewall now denies ICMP sockets when they are created.
  - Agents cannot reach each other or the control plane's internal ports. The firewall allows only the egress proxy, DNS, and the two control-plane ports agents need.
  - Agents join only the clawker network, not Docker's default bridge.
  - The firewall stays closed when the control plane stops. `clawker controlplane down` and some upgrade restarts used to remove enforcement from running agents; those agents now have no egress until the control plane is back.
  - Host actions (open a browser, git HTTPS credentials, OAuth callbacks) go through the control plane. Agents no longer connect to the host proxy, and the host proxy opens no port for them: it connects out to the control plane with its own identity and receives only the requests the control plane allows. This also makes host actions work with rootless Docker on Linux. The control plane checks the calling container and its project's `security.enable_host_proxy` and `security.git_credentials.forward_https` settings, and a container can read only the OAuth callbacks it registered.
  - An OAuth callback listener opens only for a login URL that passes the firewall and redirects to `localhost` or `127.0.0.1` on port 1024 or higher. It lasts at most 5 minutes and closes after the first callback, so an agent cannot hold host ports or capture other applications' traffic.
  - Agent telemetry cannot be forged. Agents send telemetry to a relay in the container, which forwards it to the control plane over the container's mTLS identity. The control plane replaces any `project`, `agent`, `container_id`, or `clawker.*` attributes the agent set with the verified values.
  - The monitoring stack runs on its own network, publishes only on host loopback, and cannot be reached or resolved from agent containers.
  - Agent containers run with `no-new-privileges`, so setuid binaries cannot raise privileges. `--security-opt no-new-privileges=false` turns it off for one container.
  - `sudo` is no longer installed in agent images. Projects that need it can add it through `build.packages`.
  - `/run/clawker` is owned by root. The root helper that places forwarded GPG and SSH agent sockets in the agent's home refuses symlinks, hard-link swaps, and foreign-owned or group- or world-writable directories.
  - The host proxy starts its daemon only from the running clawker executable. It no longer reads `CLAWKER_EXECUTABLE`, which let any process that set the variable choose the binary clawker starts.
  - Only TCP and UDP sockets can be created in an agent container. SCTP and UDP-Lite sockets took a kernel path the firewall's connect and send hooks never see; they, MPTCP and SOCK_SEQPACKET are now denied at creation together with raw and ICMP sockets.
  - Root is inside the firewall. Processes running as uid 0 in an agent container were exempt from every firewall program; they are now enforced like every other user.
  - Git credential `store` and `erase` requests from a container no longer reach the host credential store: a `401` inside the container cannot erase your host token.
  - Agent containers get a default process limit of 4096 (`--pids-limit`; `-1` lifts it), so a fork bomb inside the container cannot stop the host or the Docker VM.
  - Documented: the egress rule store is global to the host, not per project, and `clawker rm` keeps the agent's config, lifecycle and history volumes unless `--volumes` is passed.
- **Fixed:** The host proxy reconnects after a control plane restart. Its cached token was rejected until it expired an hour later, so host actions were unavailable for that hour.
- **Fixed:** A CLI command that runs while another process starts the control plane now waits for it instead of failing with "control plane is starting up". `clawker controlplane status` does not wait; it reports that the control plane is still starting.
- **Fixed:** About one install in 128 produced a public key that the control plane's token service rejected, and the control plane then exited at boot and restarted in a loop. The key file is written correctly now, and an existing bad one is repaired on the next CLI run. The file is also replaced atomically, so a control plane reading it never sees a partial file.
- **Fixed:** On a rootful Linux Docker Engine the control plane and firewall created certificate directories owned by root in your data directory, which you could not delete. They are now owned by you.
- **Fixed:** The monitoring collector listens on fixed ports inside its container, and `monitoring.otel_grpc_port` and `monitoring.otel_collector_port` only set the host-published ports. Before, a host port equal to an internal one made two collector listeners collide. The dropped `monitoring.otel_agent_ingest_port` key is removed from `settings.yaml` automatically.
- **Fixed:** The Homebrew cask no longer triggers a deprecation warning on every `brew` command.
- **Changed:** The host proxy has no port setting. `host_proxy.manager.port` and `host_proxy.daemon.port` are removed from `settings.yaml` automatically.
- **Changed:** `OTEL_EXPORTER_OTLP_ENDPOINT` inside agent containers is `http://127.0.0.1:4318` (the in-container relay). `monitoring.otel_infra_port` is removed.
- **Changed:** Run `clawker host-proxy stop` once to stop the old host proxy; the next agent start runs the new one. Run `clawker build`, then recreate your agent containers: containers created before this release cannot use host actions or the telemetry relay. Run `clawker monitor down` and `clawker monitor up` to move the monitoring stack. The control plane and firewall update on their next start.

## [2026.10.3] - 2026-10-24

- **Fixed:** Worktrees are now created correctly in repositories that set `remote.pushDefault`. Before, `clawker run --worktree` and `clawker worktree add` failed with "reference name escapes the reference storage".

## [2026.10.2] - 2026-10-24

- **Fixed:** Project config files are no longer locked on write, so no `.lock` files are created in your repository.

## [2026.10.1] - 2026-10-23

- **Security:** Hardening for the October 2026 eMudhra intermediate CA compromise. Eight eMudhra intermediates and their Sectigo cross-signs had recoverable private keys, and every root program withdrew the roots that issued them. Clawker now rejects certificate chains through those intermediates at every layer it controls:
  - The firewall validates upstream server certificates against the current Mozilla root store, written by the control plane and updated with clawker's dependencies, instead of the proxy image's trust store. The Envoy image still trusted the withdrawn roots; verified live against the disclosure site's test hosts.
  - The CoreDNS image is rebuilt whenever a release changes it, so existing installations receive the patched DNS image instead of the one cached at first install.
  - Every managed image moves to a patched release: Envoy 1.40.1, Alpine 3.21 and Debian 12 bases with the withdrawn roots removed, Ubuntu 24.04, distroless static, OpenTelemetry Collector 0.163.2, Prometheus 3.15.1, OpenSearch and OpenSearch Dashboards 3.9.0, curl 8.23.0.
  - Clawker and its embedded binaries build with Go 1.27.3, which drops the withdrawn roots from Go's fallback root bundle. Go module dependencies updated.
  - Agent images pick up patched runtimes on rebuild: Node 22.23.4 and 24.22.1 (NSS 3.131.1 root store) and uv 0.13.5, which rejects chains through the compromised intermediates.
  - Run `clawker build` to rebuild agent images. The control plane and firewall update on their next start.

## [2026.9.4] - 2026-09-23

- **Added:** `clawker licenses` shows the license texts of third-party dependencies included in the binary.

## [2026.9.3] - 2026-09-23

- **Changed:** Clawker is licensed under the MIT License again, replacing AGPL-3.0-or-later. Earlier AGPL releases are also available under the MIT License.

## [2026.9.2] - 2026-09-07

- **Fixed:** Firewall certificate mounts on Linux hosts.

## [2026.9.1] - 2026-09-07

- **Fixed:** Certificate errors when accessing nested subdomains allowed by wildcard firewall rules.
- **Fixed:** Intermittent 503 errors when switching between subdomains allowed by wildcard firewall rules.
- **Fixed:** Git dubious ownership issues inside of containers.

## [2026.8.5] - 2026-08-17

- **Added:** Shell tab-completion suggests registered project names — when completing `clawker project info` and `clawker project remove` arguments and the `--project` flag value on `clawker ps`.
- **Added:** Clawker forwards `TERM_PROGRAM` and `TERM_PROGRAM_VERSION` from the host into the container automatically when the host terminal sets them. The harness now sees the real terminal emulator, so it detects the emulator's input and rendering features (key handling, hyperlinks, images) correctly instead of falling back to generic behavior. You no longer need to list these vars in `agent.from_env`.

## [2026.8.3] - 2026-08-07

- **Added:** Clawker runs on rootless Docker (Linux). A stock rootless install works without configuration — the full feature set is available, including the egress firewall and bind-mounted workspaces. Two steps ask for `sudo` once per boot: a BPF filesystem delegation for the firewall, and an ID-mapped workspace view so bind mounts reach the container user with correct ownership. See [Rootless Docker](https://docs.clawker.dev/container-internals#rootless-docker).
- **Added:** Docker daemon host discovery. Clawker resolves the daemon address the way the `docker` CLI does: `DOCKER_HOST` > the `docker.host` setting > the active docker CLI context > the conventional default. Container create no longer fails on hosts whose daemon serves a non-default socket path. The `docker.socket` settings key is now `docker.host`; stored values migrate automatically.
- **Added:** Credential-forwarding prechecks. Before a container starts, clawker checks each enabled git-credential lane (GPG, SSH agent, git credential helper, `.gitconfig`) against the host and prints one warning per lane the host cannot serve — no more silent forwarding failures.

## [2026.8.2] - 2026-08-03

- **Removed:** The base image does not include git-delta. This dependency is not necessary. Git shows diffs with its standard output.

## [2026.8.1] - 2026-08-02

- **Added:** `clawker prompt print` writes the managed agent briefing to stdout. Use it when your agent reads its context from a mounted directory, where the build cannot bake the file. This is a low-level command for harness developers.

## [2026.7.4] - 2026-07-26

- **Added:** Reset firewall rules to your project config with `clawker firewall prune` — removes every egress rule, then re-syncs the harness floor and project rules; `--all` removes everything without re-syncing, `--yes` skips the confirmation prompt. A failed prune restores the previous rules, so the store is never left partially reset.
- **Fixed:** `insecure_skip_tls_verify` on a firewall rule now survives live rule syncs (`firewall add`/`refresh`/`prune` and container start) — previously the flag was silently dropped at the control-plane boundary, so affected destinations failed TLS verification against the pinned CA instead of honoring the opt-out.
- **Added:** Shell tab-completion suggests existing worktree branch names — when completing `clawker worktree remove` arguments and the `--worktree` flag value on `run`/`container create`.

## [2026.7.3] - 2026-07-19

### Fixed

- `.clawkerignore` patterns now follow real `.gitignore` matching semantics. Anchored patterns (`/build/`) mask only the workspace-root directory — previously they matched nothing — and unanchored patterns (`build/`) match at any depth, exactly like git. A malformed glob no longer aborts container start; like git, it just doesn't match.
- In bind mode, a directory ignored via a `**/`-prefixed pattern (e.g. `**/node_modules/`) now gets its tmpfs overlay even when it doesn't exist on the host yet — previously a `node_modules` created inside the container (e.g. by `npm install`) wrote straight through the bind mount onto the host until the container was recreated.
- Socket bridge daemons now share a single size-capped log (`socketbridge.log`, one rotated backup) instead of leaving a new `bridge-<id>.log` behind for every container run, and every line — including the in-container socket server's output — is tagged with its container ID. Leftover `bridge-<id>.log` files from earlier releases are harmless and can be deleted from clawker's logs directory — `$CLAWKER_STATE_DIR/logs` if you set that override, otherwise `$XDG_STATE_HOME/clawker/logs`, which defaults to `~/.local/state/clawker/logs`.

### Added

- `.clawkerignore` supports negation patterns (`!pattern`) to re-include an earlier match. As in `.gitignore`, a path under an ignored directory cannot be re-included.

## [2026.7.2] - 2026-07-17

### **⚠ BREAKING — container user renamed**

> **Action required:** the unprivileged container user is now `clawker` (home `/home/clawker`) instead of `claude`. Images, containers, and volumes from earlier releases reference the old user and home path, so they must be recreated: remove existing agent containers (`clawker container remove`) and their volumes (`clawker volume remove` or `clawker volume prune`), then `clawker build` and start fresh agents. Harness logins and config stored in old volumes don't carry over — authenticate again in the new container.

- **Changed:** The unprivileged container user is now `clawker` instead of `claude` — the same identity across every harness, matching the multi-harness model. Existing containers and volumes must be recreated (see the alert above).
- **Changed:** `clawker skill` is now `clawker plugin`. Every `clawker skill` invocation keeps working as an alias.
- **Added:** The clawker-support plugin supports the claude, codex, opencode, and pi harnesses and lives at `schmitthub/clawker-plugin`. Install it with `clawker plugin install --harness <name>`.

## [2026.7.1] - 2026-07-17

### **⚠ MAJOR UPDATE — BREAKING CHANGES — multi-harness support, bundles**

> **Action required:** images from earlier releases will not work. Custom base images are gone — every image now builds from clawker's pinned Debian base, customized by **stacks**: composable toolchain layers that install a language runtime and its tooling into the image. If you used `build.image` or `build.dockerfile`, recreate what your image provided by listing stacks under `build.stacks` in `clawker.yaml` (`go`, `node`, `python`, `rust`, `java`, `ruby`, `cpp`, and `dotnet` ship built in — `clawker stack list` shows everything available, including bundled ones), adding apt packages under `build.packages`, and expressing any remaining setup as `build.instructions`. Then run `clawker build` in every project. Stock configs just rebuild.
>
> I have not had time to properly vet this release's code, stability, or security. It's a major change to how clawker builds and runs agents, but I rushed it out the door to capitalize on temporary Fable access. I've decided to release it now, but expect rough edges — it may well have a lot of bugs. Please [report issues](https://github.com/schmitthub/clawker/issues) so I'm aware of them; I'll be diligent about quick patch releases over the near future to iron out the kinks. If something breaks your workflow, you can always roll back to the last release: `curl -fsSL https://raw.githubusercontent.com/schmitthub/clawker/main/scripts/install.sh | CLAWKER_VERSION=v0.12.11 bash`. The heart of it is an extensibility system for your own container dev stacks, monitoring dashboards, and most importantly harnesses, all distributable as bundles you can install from a git repository or a local directory. Out of the box you get the original Claude Code experience plus an embedded Codex PoC.
>
> See https://github.com/schmitthub/clawker-bundle-example for ongoing experimental harnesses, stacks, and monitoring extensions (including pi and opencode); they'll fold into the shipped built-ins as they mature.

- **Added:** Multi-harness support — clawker runs Claude Code, OpenAI Codex, or any harness you supply. Projects build one shared base image with per-harness variants: pick the harness at build time with `clawker build -t <harness>` and at run time with the `@:<harness>` selector, or set a project default in `build.harness`. The default is `claude` — the original experience, unchanged. `codex` ships as a PoC; supply your own via the harness directory or an installed bundle. Try `codex` out today with `clawker build -t codex && clawker codex dev`
- **Added:** Extensible components — stacks, harnesses, and monitoring extensions are the three component types behind the new build/run model, and all of them are user-suppliable: author your own or install them from bundles. Stacks are composable toolchain layers for the image (`go`, `node`, `python`, `rust`, `java`, `ruby`, `cpp`, and `dotnet` ship built in). Monitoring extensions package dashboards, index templates, and ingest pipelines for the observability stack; `clawker monitor up` seeds the ones a project selects under `monitor.extensions` (defaults to the built-in `claude-code` extension; set an explicit empty list, `extensions: []`, to opt out). Inventory each type with `clawker stack list`, `clawker harness list`, and `clawker monitor extensions`.
- **Added:** Bundles — install stacks, harnesses, and monitoring extensions distributed as a git repository or a local directory. Declare sources under a `bundles:` key in `clawker.yaml` and manage them with `clawker bundle install | list | prune | remove | update | validate`. Bundled components are addressed by their qualified `namespace.bundle.component` name. Bundles are validated on install and with `bundle validate` — both run every component through the same checks the consuming commands apply, so a broken bundle fails at publish or fetch time instead of at build time. **Use caution with third-party bundles:** their components directly shape image builds and agent runtime behavior. Only install bundles from sources you trust, review what they contain (validation checks structure, not intent), stay diligent on updates, and consider forking a third-party bundle repo so you control exactly what you've reviewed.
- **Added:** Per-harness aliases `clawker claude <agent>` and `clawker codex <agent>` — each selects its harness and skips its permission prompts (`--dangerously-skip-permissions` for Claude Code, `--yolo` for Codex).
- **Changed:** The `go` and `wt` aliases no longer run Claude Code specifically — they launch your **default harness** and no longer pass `--dangerously-skip-permissions` (a Claude Code-only flag that would break other harnesses). For the previous experience, run `clawker claude <agent>` instead, or append your harness's flag: `clawker go dev --dangerously-skip-permissions`.
- **Changed:** Host credentials are no longer copied into containers (the `agent.claude_code.use_host_auth` key is gone). Authenticate once inside the container — browser OAuth flows are proxied to your host browser — and the login persists in the harness config volume.
- **Removed:** `build.image`, `build.dockerfile`, and `build.context` — custom base images and user-supplied Dockerfiles are no longer supported; every image builds from clawker's pinned Debian base. Customize with `build.stacks`, `build.packages`, `build.instructions`, and `build.inject`. Existing keys are removed automatically with a notice on first load.

## [0.12.11] - 2026-07-02

- **Added:** YAML schema definitions for `clawker.yaml` files and `settings.yaml` files, for IDEs that support JSON Schema validation.  
- **Added:** Comment preservation to yaml backed configuration.  

## [0.12.10] - 2026-06-29

- **Added:** `nvm` to base Dockerfile template

## [0.12.9] - 2026-06-23

- **Added:** Egress path rule RE2 regex support. Add `~` at the beginning of a `path` rule to match it as a full-string regex instead of a prefix — anchor exactly and use alternation.
  - ex: Add two paths sharing a common segment, optional trailing slash: `~/repos/(clawker|anthropic)/?`
  - ex: Add the exact path without trailing slash: `~/schmitthub/clawker$`

## [0.12.8] - 2026-06-20

- **Fixed:** TypeScript preset's `pre_run` script now tolerates `npm install` failures instead of exiting the container, which could happen on transient registry errors or if the project hasn't set up its dependencies yet.

## [0.12.7] - 2026-06-19

### **⚠ ACTION REQUIRED — rebuild all agent container images**

> Run `clawker build` in every project after updating. Containers built before 
> this release run an outdated internal runtime and will be stopped automatically; 
> they will not work until rebuilt.

- **Fixed:** agent boot freezing on init/boot command failures (e.g. `post_init`,
  `pre_run`). clawkerd now prints the failure to stdout and exits, and the control
  plane reaps the failed container if it doesn't shut down gracefully.

## [0.12.6] - 2026-06-18

- **Fixed:** CLI OTEL logger no longer blocks command exit for up to 5 seconds when monitoring is down. 

## [0.12.5] - 2026-06-17

- **Fixed:** Agent prompt causing agents to forgo setting up branch upstream tracking

## [0.12.4] - 2026-06-17

- **Added:** Release notes notifications.

## [0.12.3] - 2026-06-15

### Fixed

- **Snapshot workspaces now include git history.** Ephemeral snapshot
  workspaces copy the project's `.git` directory, so `git log`, `git diff`, and
  branch operations work inside the container. Creating a snapshot workspace on
  top of a git worktree is now rejected up front with a clear error instead of
  producing a broken checkout.

## [0.12.0] - 2026-06-11

### Added

- **Command aliases, with `clawker go` and `clawker wt` built in.** clawker now
  ships shortcut commands you can use right away: `clawker go <agent>` launches a
  throwaway interactive agent against the current project, and
  `clawker wt <agent> <branch>` does the same inside a git worktree for that
  branch. Manage aliases with the new `clawker alias` command (`list`, `set`,
  `delete`, `export`), and define your own subcommand shortcuts under `aliases:`
  in `clawker.yaml` — with positional `$1..$N` argument substitution — invoked
  like any built-in command.

## [0.11.0] - 2026-06-10

### Fixed

- **Worktree containers protect the host repository.** When the workspace is a
  git worktree, the main repository's `.git/hooks` and `.git/config` are mounted
  read-only so container-side writes cannot execute code on the host. Go builds
  inside worktree containers no longer fail on VCS stamping, and starting a
  second container against an already-checked-out branch is refused instead of
  corrupting the worktree.
- **Worktrees track their upstream branch.** `clawker worktree add` now pulls
  remote-tracking branches with their upstream set, so `git pull`/`git push`
  work without manual `--set-upstream`.

## [0.10.3] - 2026-06-09

### Fixed

- **Expired-but-refreshable host login is forwarded.** Claude Code credentials
  copied from the host are injected even when the host access token has expired,
  as long as it is still refreshable — the container refreshes on first use
  instead of forcing a fresh `/login`.

## [0.10.0] - 2026-06-06

### Added

- **`clawker firewall refresh`.** Live-apply egress edits made to
  `clawker.yaml` (`security.firewall.add_domains` and `security.firewall.rules`)
  into the running firewall without restarting any container. Add/update only —
  removing a rule still uses `clawker firewall remove`.
- **Every-start container hook (`pre_run`).** The `agent.pre_run` script runs on
  every container start (not just the first), complementing the once-only
  `post_init` hook.

## [0.9.0] - 2026-05-18

### Changed

- **Monitoring stack moved to OpenSearch + Prometheus.** The bundled
  observability stack now uses OpenSearch (logs) and Prometheus (metrics) in
  place of the previous Loki/Jaeger/Grafana stack, with a preconfigured
  OpenSearch Dashboards setup applied by `clawker monitor up`.

## [0.8.0] - 2026-05-12

### Removed

- **Looping ("ralph") mode has been retired.** The agent loop subsystem is gone;
  drive iteration through your own workflow or Claude Code directly. A
  managed-settings `PATH` regression introduced alongside it is also fixed.

## [0.7.0] - 2026-04-03

### Added

- **`clawker skill` commands.** Manage Claude Code plugin skills directly from
  clawker — list, add, and remove skills for the agent's Claude Code
  installation.

## [0.6.0] - 2026-03-26

### Changed

- **Preset-based guided `init`.** `clawker init` was rewritten as a guided,
  preset-based setup flow, making first-run project configuration substantially
  faster and less error-prone.

## [0.5.0] - 2026-03-20

### Added

- **Global egress firewall stack.** A shared Envoy + custom CoreDNS + eBPF
  egress-enforcement stack governs outbound traffic from every agent container,
  with per-project allow rules declared in `clawker.yaml` under
  `security.firewall`.

## [0.3.0] - 2026-02-24

### Added

- **Host-path workspace mounts.** Run an agent against a live bind mount of the
  host project directory, so changes made in the container are immediately
  visible on the host (the alternative to ephemeral snapshot workspaces).

## [0.1.0] - 2026-02-11

### Added

- **Git worktree support.** Run an agent in an isolated git worktree keyed to a
  branch, including slashed branch names, via `clawker worktree add` and
  `clawker run --worktree`.
- **Git credential forwarding.** SSH agent, GPG agent, and HTTPS git
  credentials are forwarded from the host through a socket bridge, so commits
  sign and private repositories clone inside the container.
