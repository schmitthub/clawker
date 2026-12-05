---
title: "clawker build"
---

## clawker build

Build the project image

### Synopsis

Build the project image from its clawker configuration.

Tags are harness-keyed: -t NAME builds that harness; -t name:NAME
adds an extra ref (tag part must name a known harness). No -t builds the
default harness and adds the :default alias.

A shared base image (clawker-`<project>`:base) holds the harness-agnostic
layers and is built or reused automatically; harness images build FROM it.

```
clawker build [OPTIONS] [flags]
```

### Examples

```
  # Build the default harness image
  clawker build

  # Build a specific harness
  clawker build -t codex

  # Rebuild from scratch
  clawker build --no-cache
```

### Options

```
      --build-arg stringArray   Set build-time variables (format: KEY=VALUE)
  -h, --help[=true|false]       help for build
      --iidfile string          Write the built image's ID/digest to this file (docker buildx --iidfile shape)
      --label stringArray       Set metadata for the image (format: KEY=VALUE)
      --network string          Set the networking mode for the RUN instructions during build
      --no-cache[=true|false]   Do not use cache when building the image
      --progress string         Set type of progress output (auto, plain, tty, none) (default "auto")
      --pull[=true|false]       Always attempt to pull a newer version of the base image
  -q, --quiet[=true|false]      Suppress the build output
  -t, --tag stringArray         Harness to build, or an extra ref whose tag names one (format: HARNESS or name:HARNESS)
      --target string           Set the target build stage to build
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
