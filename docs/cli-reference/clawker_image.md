---
title: "clawker image"
---

## clawker image

Manage images

### Synopsis

Manage clawker images.

This command provides image management operations similar to Docker's
image management commands.

### Examples

```
  # List clawker images
  clawker image ls

  # Build an image
  clawker image build

  # Remove an image
  clawker image rm clawker-myapp:latest

  # Inspect an image
  clawker image inspect clawker-myapp:latest

  # Remove unused images
  clawker image prune
```

### Subcommands

* [clawker image build](clawker_image_build) - Build the project image
* [clawker image inspect](clawker_image_inspect) - Display detailed information on one or more images
* [clawker image list](clawker_image_list) - List images
* [clawker image prune](clawker_image_prune) - Remove unused images
* [clawker image remove](clawker_image_remove) - Remove one or more images

### Options

```
  -h, --help[=true|false]   help for image
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
