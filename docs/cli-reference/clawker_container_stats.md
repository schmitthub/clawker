---
title: "clawker container stats"
---

## clawker container stats

Display a live stream of container resource usage statistics

### Synopsis

Display a live stream of container resource usage statistics.

When no containers are specified, shows stats for all running clawker containers.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container stats [OPTIONS] [CONTAINER...] [flags]
```

### Examples

```
  # Show live stats for all running containers
  clawker container stats

  # Show stats using agent name
  clawker container stats --agent dev

  # Show stats for specific containers
  clawker container stats clawker.myapp.dev clawker.myapp.writer

  # Show stats once (no streaming)
  clawker container stats --no-stream

  # Show stats once for a specific container
  clawker container stats --no-stream --agent dev
```

### Options

```
      --agent[=true|false]       Treat arguments as agent name (resolves to clawker.<project>.<agent>)
  -h, --help[=true|false]        help for stats
      --no-stream[=true|false]   Disable streaming stats and only pull the first result
      --no-trunc[=true|false]    Do not truncate output
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
