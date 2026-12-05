---
title: "clawker wait"
---

## clawker wait

Block until one or more containers stop, then print their exit codes

### Synopsis

Blocks until one or more clawker containers stop, then prints their exit codes.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker wait CONTAINER [CONTAINER...] [flags]
```

### Examples

```
  # Wait for a container using agent name
  clawker container wait --agent dev

  # Wait for a container by full name
  clawker container wait clawker.myapp.dev

  # Wait for multiple containers
  clawker container wait clawker.myapp.dev clawker.myapp.writer
```

### Options

```
      --agent[=true|false]   Use agent name (resolves to clawker.<project>.<agent>)
  -h, --help[=true|false]    help for wait
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
