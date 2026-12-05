---
title: "clawker container start"
---

## clawker container start

Start one or more stopped containers

### Synopsis

Starts one or more stopped clawker containers.

When --agent is provided, the container name is resolved as clawker.`<project>`.`<agent>`
if you are within a registered (clawker project init) project directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker container start [OPTIONS] CONTAINER [CONTAINER...] [flags]
```

### Examples

```
  # Start a stopped container by full name
  clawker container start clawker.myapp.dev

  # Start a container using agent name (resolves via project config)
  clawker container start --agent dev

  # Start multiple containers
  clawker container start clawker.myapp.dev clawker.myapp.writer

  # Start and attach your terminal
  clawker container start -ia clawker.myapp.dev
```

### Options

```
      --agent[=true|false]         Use agent name (resolves to clawker.<project>.<agent>)
  -a, --attach[=true|false]        Attach STDOUT/STDERR and forward signals
  -h, --help[=true|false]          help for start
  -i, --interactive[=true|false]   Attach container's STDIN
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker container](clawker_container) - Manage containers
