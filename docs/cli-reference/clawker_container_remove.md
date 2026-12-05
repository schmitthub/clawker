---
title: "clawker container remove"
---

## clawker container remove

Remove one or more containers

### Synopsis

Removes one or more clawker containers.

By default, only stopped containers can be removed. Use --force to remove
running containers.

When --agent is provided, the container names are resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container remove [OPTIONS] CONTAINER [CONTAINER...] [flags]
```

### Aliases

`remove`, `rm`

### Examples

```
  # Remove a container using agent name
  clawker container remove --agent dev

  # Remove a stopped container by full name
  clawker container remove clawker.myapp.dev

  # Remove multiple containers
  clawker container rm clawker.myapp.dev clawker.myapp.writer

  # Force remove a running container
  clawker container remove --force --agent dev

  # Remove container and its volumes
  clawker container remove --volumes --agent dev
```

### Options

```
      --agent[=true|false]     Treat arguments as agent names (resolves to clawker.<project>.<agent>)
  -f, --force[=true|false]     Force remove running containers
  -h, --help[=true|false]      help for remove
  -v, --volumes[=true|false]   Remove associated volumes
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
