---
title: "clawker container logs"
---

## clawker container logs

Fetch the logs of a container

### Synopsis

Fetches the logs of a clawker container.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container name can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container logs [CONTAINER] [flags]
```

### Examples

```
  # Show logs using agent name
  clawker container logs --agent dev

  # Show logs by full container name
  clawker container logs clawker.myapp.dev

  # Follow log output (like tail -f)
  clawker container logs --follow --agent dev

  # Show last 50 lines
  clawker container logs --tail 50 --agent dev

  # Show logs since a timestamp
  clawker container logs --since 2024-01-01T00:00:00Z --agent dev

  # Show logs with timestamps
  clawker container logs --timestamps --agent dev
```

### Options

```
      --agent[=true|false]        Treat argument as agent name (resolves to clawker.<project>.<agent>)
      --details[=true|false]      Show extra details provided to logs
  -f, --follow[=true|false]       Follow log output
  -h, --help[=true|false]         help for logs
      --since string              Show logs since timestamp (e.g., 2024-01-01T00:00:00Z) or relative (e.g., 42m)
      --tail string               Number of lines to show from the end (default: all) (default "all")
  -t, --timestamps[=true|false]   Show timestamps
      --until string              Show logs before timestamp (e.g., 2024-01-01T00:00:00Z) or relative (e.g., 42m)
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
