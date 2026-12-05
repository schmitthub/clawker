---
title: "clawker container top"
---

## clawker container top

Display the running processes of a container

### Synopsis

Display the running processes of a clawker container.

Additional arguments are passed directly to ps as options.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container name can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container top CONTAINER [ps OPTIONS] [flags]
```

### Examples

```
  # Show processes using agent name
  clawker container top --agent dev

  # Show processes by full container name
  clawker container top clawker.myapp.dev

  # Show processes with custom ps options
  clawker container top --agent dev aux

  # Show all processes with extended info
  clawker container top --agent dev -ef
```

### Options

```
      --agent[=true|false]   Treat first argument as agent name (resolves to clawker.<project>.<agent>)
  -h, --help[=true|false]    help for top
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
