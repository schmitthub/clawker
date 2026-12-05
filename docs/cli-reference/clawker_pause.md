---
title: "clawker pause"
---

## clawker pause

Pause all processes within one or more containers

### Synopsis

Pauses all processes within one or more clawker containers.

The container is suspended using the cgroups freezer.

When --agent is provided, the container names are resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker pause [OPTIONS] CONTAINER [CONTAINER...] [flags]
```

### Examples

```
  # Pause a container using agent name
  clawker container pause --agent dev

  # Pause a container by full name
  clawker container pause clawker.myapp.dev

  # Pause multiple containers
  clawker container pause clawker.myapp.dev clawker.myapp.writer
```

### Options

```
      --agent[=true|false]   Treat arguments as agent names (resolves to clawker.<project>.<agent>)
  -h, --help[=true|false]    help for pause
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
