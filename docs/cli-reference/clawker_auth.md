---
title: "clawker auth"
---

## clawker auth

Manage control plane authentication material

### Synopsis

Manage the CLI's authentication material used to communicate with the
clawker control plane. The CLI is the root of trust — it generates the CA
certificates, signing keys, and server TLS certificates the control plane uses.

### Subcommands

* [clawker auth rotate](clawker_auth_rotate) - Rotate control plane auth material

### Options

```
  -h, --help[=true|false]   help for auth
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
