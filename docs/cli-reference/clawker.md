---
title: "clawker"
---

## clawker

Run coding agents in secure Docker containers with clawker

### Synopsis

Clawker wraps coding agent harnesses (Claude Code and others) in safe, reproducible, monitored, isolated Docker containers.

Quick start:
  clawker init           # Initialize project in current directory
  clawker build          # Build the container image
  clawker run            # Start the agent in a container
  clawker stop           # Stop the container

Workspace modes:
  --mode=bind          Live sync with host (default)
  --mode=snapshot      Isolated copy in Docker volume

### Subcommands

* [clawker alias](clawker_alias) - Manage command aliases
* [clawker attach](clawker_attach) - Attach local standard input, output, and error streams to a running container
* [clawker auth](clawker_auth) - Manage control plane authentication material
* [clawker build](clawker_build) - Build the project image
* [clawker bundle](clawker_bundle) - Manage distributed bundles of harnesses, stacks, and monitoring extensions
* [clawker container](clawker_container) - Manage containers
* [clawker controlplane](clawker_controlplane) - Break-glass control plane lifecycle
* [clawker cp](clawker_cp) - Copy files/folders between a container and the local filesystem
* [clawker create](clawker_create) - Create a new container
* [clawker exec](clawker_exec) - Execute a command in a running container
* [clawker firewall](clawker_firewall) - Manage the egress firewall
* [clawker harness](clawker_harness) - Inspect resolvable harnesses
* [clawker image](clawker_image) - Manage images
* [clawker init](clawker_init) - Initialize a new clawker project (alias for 'project init')
* [clawker kill](clawker_kill) - Kill one or more running containers
* [clawker licenses](clawker_licenses) - View third-party license information
* [clawker logs](clawker_logs) - Fetch the logs of a container
* [clawker monitor](clawker_monitor) - Manage local observability stack
* [clawker network](clawker_network) - Manage networks
* [clawker pause](clawker_pause) - Pause all processes within one or more containers
* [clawker plugin](clawker_plugin) - Manage the clawker agent skills plugin
* [clawker project](clawker_project) - Manage clawker projects
* [clawker prompt](clawker_prompt) - Access clawker's managed agent briefing
* [clawker ps](clawker_ps) - List containers
* [clawker rename](clawker_rename) - Rename a container
* [clawker restart](clawker_restart) - Restart one or more containers
* [clawker rm](clawker_rm) - Remove one or more containers
* [clawker rmi](clawker_rmi) - Remove one or more images
* [clawker run](clawker_run) - Create and run a new container
* [clawker settings](clawker_settings) - Manage clawker user settings
* [clawker stack](clawker_stack) - Inspect resolvable stacks
* [clawker start](clawker_start) - Start one or more stopped containers
* [clawker stats](clawker_stats) - Display a live stream of container resource usage statistics
* [clawker stop](clawker_stop) - Stop one or more running containers
* [clawker top](clawker_top) - Display the running processes of a container
* [clawker unpause](clawker_unpause) - Unpause all processes within one or more containers
* [clawker volume](clawker_volume) - Manage volumes
* [clawker wait](clawker_wait) - Block until one or more containers stop, then print their exit codes
* [clawker worktree](clawker_worktree) - Manage git worktrees for isolated branch development

### Options

```
  -D, --debug[=true|false]   Enable debug logging
  -h, --help[=true|false]    help for clawker
```

