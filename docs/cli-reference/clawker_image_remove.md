---
title: "clawker image remove"
---

## clawker image remove

Remove one or more images

### Synopsis

Removes one or more clawker-managed images.

Only removes images that were created by clawker. Use --force to
remove images even if they have stopped containers using them.

Note: Only clawker-managed images can be removed with this command.

```
clawker image remove IMAGE [IMAGE...] [flags]
```

### Aliases

`remove`, `rm`, `rmi`

### Examples

```
  # Remove an image by name
  clawker image remove clawker-myapp:latest

  # Remove an image by ID (from 'clawker image list')
  clawker image remove fd166b867fe9

  # Remove multiple images
  clawker image rm clawker-myapp:latest clawker-backend:latest

  # Force remove an image (even if containers reference it)
  clawker image remove --force clawker-myapp:latest

  # Remove an image without pruning parent images
  clawker image rm --no-prune clawker-myapp:latest
```

### Options

```
  -f, --force[=true|false]      Force removal of the image
  -h, --help[=true|false]       help for remove
      --no-prune[=true|false]   Do not delete untagged parents
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker image](clawker_image) - Manage images
