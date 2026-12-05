---
title: "clawker container inspect"
---

## clawker container inspect

Display detailed information on one or more containers

### Synopsis

Returns low-level information about clawker containers.

By default, outputs JSON. Use --format to extract specific fields.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container inspect [OPTIONS] CONTAINER [CONTAINER...] [flags]
```

### Examples

```
  # Inspect a container using agent name
  clawker container inspect --agent dev

  # Inspect a container by full name
  clawker container inspect clawker.myapp.dev

  # Inspect multiple containers
  clawker container inspect clawker.myapp.dev clawker.myapp.writer

  # Get specific field using Go template
  clawker container inspect --format '{{.State.Status}}' --agent dev

  # Get container IP address
  clawker container inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' --agent dev
```

### Options

```
      --agent[=true|false]   Use agent name (resolves to clawker.<project>.<agent>)
  -f, --format string        Format output using a Go template
  -h, --help[=true|false]    help for inspect
  -s, --size[=true|false]    Display total file sizes
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
