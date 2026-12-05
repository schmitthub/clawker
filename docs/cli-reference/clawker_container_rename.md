---
title: "clawker container rename"
---

## clawker container rename

Rename a container

### Synopsis

Renames a clawker container.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory, and only NEW_NAME is required.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container rename CONTAINER NEW_NAME [flags]
```

### Examples

```
  # Rename a container using agent name
  clawker container rename --agent dev clawker.myapp.newname

  # Rename a container by full name
  clawker container rename clawker.myapp.dev clawker.myapp.newname
```

### Options

```
      --agent[=true|false]   Treat first argument as agent name (resolves to clawker.<project>.<agent>)
  -h, --help[=true|false]    help for rename
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
