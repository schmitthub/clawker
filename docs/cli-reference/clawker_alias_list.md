---
title: "clawker alias list"
---

## clawker alias list

List configured command aliases

### Synopsis

```
clawker alias list [flags]
```

### Aliases

`list`, `ls`

### Examples

```
  # List aliases
  clawker alias list

  # Output as JSON
  clawker alias list --json
```

### Options

```
      --format string        Output format: "json", "table", or a Go template
  -h, --help[=true|false]    help for list
      --json[=true|false]    Output as JSON (shorthand for --format json)
  -q, --quiet[=true|false]   Only display alias names
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker alias](clawker_alias) - Manage command aliases
