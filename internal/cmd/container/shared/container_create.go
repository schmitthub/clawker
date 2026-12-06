// Package shared provides domain logic and shared options for container commands.
// Container option types live here alongside domain orchestration, avoiding the need
// for a separate opts/ package to break import cycles.
package shared

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/docker/go-connections/nat"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/schmitthub/clawker/internal/auth"
	"github.com/schmitthub/clawker/internal/bundler"
	"github.com/schmitthub/clawker/internal/clawker"
	"github.com/schmitthub/clawker/internal/cmdutil"
	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/docker"
	"github.com/schmitthub/clawker/internal/git"

	"github.com/schmitthub/clawker/internal/hostproxy"
	"github.com/schmitthub/clawker/internal/iostreams"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/project"
	"github.com/schmitthub/clawker/internal/workspace"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	// seccompProfileDefault is the built-in default seccomp profile.
	seccompProfileDefault = "builtin"
	// seccompProfileUnconfined is a special profile name for an "unconfined" seccomp profile.
	seccompProfileUnconfined = "unconfined"
	// noNewPrivilegesOpt is the --security-opt key that sets the kernel
	// no_new_privs flag. Clawker sets it on every container by default.
	noNewPrivilegesOpt = "no-new-privileges"

	// The --attach vocabulary: the three standard streams a container may be
	// attached to. Shared by the flag validator and the attach-mode resolver.
	attachStdinStream  = "stdin"
	attachStdoutStream = "stdout"
	attachStderrStream = "stderr"
)

// deviceCgroupRuleRegexp validates device cgroup rule format: 'type major:minor mode'
var deviceCgroupRuleRegexp = regexp.MustCompile(`^[acb] ([0-9]+|\*):([0-9]+|\*) [rwm]{1,3}$`)

// ContainerCreateOptions holds common options for container run and create commands.
// Commands can embed this struct and add command-specific options.
type ContainerCreateOptions struct {
	// Naming
	Agent string // Agent name for clawker naming (clawker.<project>.<agent>)
	Name  string // Same as agent, for Docker CLI familiarity

	// Container configuration
	Env             []string // Environment variables
	EnvFile         []string // Read env vars from file(s)
	Volumes         []string // Bind mounts
	Publish         *PortOpts
	Workdir         string     // Working directory
	User            string     // User
	Entrypoint      string     // Override entrypoint
	TTY             bool       // Allocate TTY
	Stdin           bool       // Keep STDIN open
	Attach          *ListOpts  // Attach to STDIN, STDOUT, STDERR
	NetMode         NetworkOpt // Network connection (supports advanced syntax)
	Labels          []string   // Additional labels
	LabelsFile      []string   // Read labels from file(s)
	AutoRemove      bool       // Auto-remove on exit
	Domainname      string     // Container NIS domain name
	ContainerIDFile string     // Write container ID to file
	GroupAdd        []string   // Additional groups

	// Resource limits
	Memory            docker.MemBytes           // Memory limit (e.g., "512m", "2g")
	MemorySwap        docker.MemSwapBytes       // Total memory (memory + swap), -1 for unlimited
	MemoryReservation docker.MemBytes           // Memory soft limit
	ShmSize           docker.MemBytes           // Size of /dev/shm
	CPUs              docker.NanoCPUs           // Number of CPUs (e.g., "1.5", "0.5")
	CPUShares         int64                     // CPU shares (relative weight)
	CPUSetCPUs        string                    // CPUs to allow (0-3, 0,1)
	CPUSetMems        string                    // MEMs to allow (0-3, 0,1)
	CPUPeriod         int64                     // CFS period
	CPUQuota          int64                     // CFS quota
	CPURtPeriod       int64                     // Realtime period
	CPURtRuntime      int64                     // Realtime runtime
	BlkioWeight       uint16                    // Block IO weight (10-1000)
	BlkioWeightDevice *docker.WeightDeviceOpt   // Per-device block IO weight
	DeviceReadBps     *docker.ThrottleDeviceOpt // Read rate limit (bytes/sec)
	DeviceWriteBps    *docker.ThrottleDeviceOpt // Write rate limit (bytes/sec)
	DeviceReadIOps    *docker.ThrottleDeviceOpt // Read rate limit (IO/sec)
	DeviceWriteIOps   *docker.ThrottleDeviceOpt // Write rate limit (IO/sec)
	PidsLimit         int64                     // Process limit (-1 unlimited)
	OOMKillDisable    bool                      // Disable OOM Killer
	OOMScoreAdj       int                       // OOM preferences (-1000 to 1000)
	Swappiness        int64                     // Memory swappiness (0-100, -1 for default)
	CPUCount          int64                     // CPU count (Windows only)
	CPUPercent        int64                     // CPU percent (Windows only)
	IOMaxBandwidth    docker.MemBytes           // Max IO bandwidth (Windows only)
	IOMaxIOps         uint64                    // Max IOps (Windows only)

	// Networking
	Hostname     string   // Container hostname
	DNS          []string // Custom DNS servers
	DNSSearch    []string // Custom DNS search domains
	DNSOptions   []string // DNS options
	ExtraHosts   []string // Extra hosts (host:IP mapping)
	Expose       []string // Expose port(s) without publishing
	PublishAll   bool     // Publish all exposed ports
	MacAddress   string   // Container MAC address
	IPv4Address  string   // IPv4 address
	IPv6Address  string   // IPv6 address
	Links        []string // Add link to another container
	Aliases      []string // Network-scoped aliases
	LinkLocalIPs []string // Link-local addresses

	// Storage
	Tmpfs        []string         // Tmpfs mounts (path or path:options)
	ReadOnly     bool             // Mount root filesystem as read-only
	VolumesFrom  []string         // Mount volumes from another container
	VolumeDriver string           // Volume driver
	StorageOpt   []string         // Storage driver options
	Mounts       *docker.MountOpt // Advanced mount specifications

	// Devices
	Devices           *docker.DeviceOpt // Host devices to add
	GPUs              *docker.GpuOpts   // GPU devices
	DeviceCgroupRules []string          // Device cgroup rules

	// Security
	CapAdd          []string // Add Linux capabilities
	CapDrop         []string // Drop Linux capabilities
	Privileged      bool     // Give extended privileges to container
	SecurityOpt     []string // Security options (e.g., seccomp, apparmor, label)
	DisableFirewall bool     // DEPRECATED: no-op, use "clawker firewall bypass" instead

	// Health check
	HealthCmd           string        // Command to run to check health
	HealthInterval      time.Duration // Time between health checks
	HealthTimeout       time.Duration // Maximum time to allow health check to run
	HealthRetries       int           // Consecutive failures needed to report unhealthy
	HealthStartPeriod   time.Duration // Start period for the container to initialize
	HealthStartInterval time.Duration // Check interval during start period
	NoHealthcheck       bool          // Disable any container-specified HEALTHCHECK

	// Process and runtime
	Restart     string // Restart policy (no, always, on-failure[:max-retries], unless-stopped)
	StopSignal  string // Signal to stop the container (e.g., SIGTERM)
	StopTimeout int    // Timeout (in seconds) to stop a container
	Init        bool   // Run init inside the container

	// Namespace/Runtime
	PidMode      string // PID namespace
	IpcMode      string // IPC namespace
	UtsMode      string // UTS namespace
	UsernsMode   string // User namespace
	CgroupnsMode string // Cgroup namespace
	CgroupParent string // Parent cgroup
	Runtime      string // OCI runtime
	Isolation    string // Container isolation

	// Logging
	LogDriver string   // Logging driver
	LogOpts   []string // Log driver options

	// Resource limits (ulimits)
	Ulimits *docker.UlimitOpt // Ulimit options

	// Annotations and kernel parameters
	Annotations *MapOpts // OCI annotations
	Sysctls     *MapOpts // Kernel parameters

	// Workspace configuration
	Mode     string // "bind" or "snapshot" (empty = use config default)
	Worktree string // Git worktree: "" (none), "branch", or "branch:base"

	// Internal (set after parsing positional args)
	Image   string
	Command []string
}

// NewContainerOptions creates a new ContainerCreateOptions with initialized fields.
func NewContainerOptions() *ContainerCreateOptions {
	return &ContainerCreateOptions{
		Publish:           NewPortOpts(),
		Attach:            NewListOpts(validateAttach),
		Swappiness:        -1, // -1 means use system default
		PidsLimit:         consts.DefaultPidsLimit,
		BlkioWeightDevice: docker.NewWeightDeviceOpt(),
		DeviceReadBps:     docker.NewThrottleDeviceOpt(true),
		DeviceWriteBps:    docker.NewThrottleDeviceOpt(true),
		DeviceReadIOps:    docker.NewThrottleDeviceOpt(false),
		DeviceWriteIOps:   docker.NewThrottleDeviceOpt(false),
		Devices:           docker.NewDeviceOpt(),
		GPUs:              docker.NewGpuOpts(),
		Mounts:            docker.NewMountOpt(),
		Ulimits:           docker.NewUlimitOpt(),
		Annotations:       NewMapOpts(nil),
		Sysctls:           NewMapOpts(nil),
	}
}

// AddFlags adds common container flags to the given flag set.
// This is the single point for flag registration shared between run and create commands.
func AddFlags(flags *pflag.FlagSet, opts *ContainerCreateOptions) {
	// Naming flags
	flags.StringVar(&opts.Agent, "agent", "", "Agent name for container (uses clawker.<project>.<agent> naming)")
	flags.StringVar(&opts.Name, "name", "", "Same as --agent; provided for Docker CLI familiarity (mutually exclusive with --agent)")

	// Container configuration flags
	flags.VarP(opts.Attach, "attach", "a", "Attach to STDIN, STDOUT or STDERR")
	flags.StringArrayVarP(&opts.Env, "env", "e", nil, "Set environment variables")
	flags.StringArrayVar(&opts.EnvFile, "env-file", nil, "Read in a file of environment variables")
	flags.StringArrayVarP(&opts.Volumes, "volume", "v", nil, "Bind mount a volume")
	flags.VarP(opts.Publish, "publish", "p", "Publish container port(s) to host")
	flags.StringVar(&opts.Workdir, "workdir", "", "Override container working directory")
	flags.StringVarP(&opts.User, "user", "u", "", "Username or UID")
	flags.StringVar(&opts.Entrypoint, "entrypoint", "", "Overwrite the default ENTRYPOINT")
	flags.BoolVarP(&opts.TTY, "tty", "t", false, "Allocate a pseudo-TTY")
	flags.BoolVarP(&opts.Stdin, "interactive", "i", false, "Keep STDIN open even if not attached")
	flags.Var(&opts.NetMode, "network", "Connect a container to a network")
	flags.Var(&opts.NetMode, "net", "Connect a container to a network")
	_ = flags.MarkHidden("net")
	flags.StringArrayVarP(&opts.Labels, "label", "l", nil, "Set metadata on container")
	flags.StringArrayVar(&opts.LabelsFile, "label-file", nil, "Read in a file of labels")
	flags.BoolVar(&opts.AutoRemove, "rm", false, "Automatically remove container when it exits")
	flags.StringVar(&opts.Domainname, "domainname", "", "Container NIS domain name")
	flags.StringVar(&opts.ContainerIDFile, "cidfile", "", "Write the container ID to the file")
	flags.StringArrayVar(&opts.GroupAdd, "group-add", nil, "Add additional groups to join")
	flags.StringVar(&opts.Mode, "mode", "", "Workspace mode: 'bind' (live sync) or 'snapshot' (isolated copy)")
	flags.StringVar(&opts.Worktree, "worktree", "", "Use git worktree: 'branch' to use/create (checks out a matching remote-tracking branch with upstream when one exists), 'branch:base' to create from base")

	// Resource limit flags
	flags.VarP(&opts.Memory, "memory", "m", "Memory limit (e.g., 512m, 2g)")
	flags.Var(&opts.MemorySwap, "memory-swap", "Total memory (memory + swap), -1 for unlimited swap")
	flags.Var(&opts.MemoryReservation, "memory-reservation", "Memory soft limit")
	flags.Int64Var(&opts.Swappiness, "memory-swappiness", -1, "Tune container memory swappiness (0 to 100)")
	flags.Var(&opts.ShmSize, "shm-size", "Size of /dev/shm")
	flags.Var(&opts.CPUs, "cpus", "Number of CPUs (e.g., 1.5)")
	flags.Int64VarP(&opts.CPUShares, "cpu-shares", "c", 0, "CPU shares (relative weight)")
	flags.StringVar(&opts.CPUSetCPUs, "cpuset-cpus", "", "CPUs in which to allow execution (0-3, 0,1)")
	flags.StringVar(&opts.CPUSetMems, "cpuset-mems", "", "MEMs in which to allow execution (0-3, 0,1)")
	flags.Int64Var(&opts.CPUPeriod, "cpu-period", 0, "Limit CPU CFS (Completely Fair Scheduler) period")
	flags.Int64Var(&opts.CPUQuota, "cpu-quota", 0, "Limit CPU CFS (Completely Fair Scheduler) quota")
	flags.Int64Var(&opts.CPURtPeriod, "cpu-rt-period", 0, "Limit CPU real-time period in microseconds")
	flags.Int64Var(&opts.CPURtRuntime, "cpu-rt-runtime", 0, "Limit CPU real-time runtime in microseconds")
	flags.Uint16Var(&opts.BlkioWeight, "blkio-weight", 0, "Block IO (relative weight), between 10 and 1000, or 0 to disable")
	flags.Var(opts.BlkioWeightDevice, "blkio-weight-device", "Block IO weight (relative device weight)")
	flags.Var(opts.DeviceReadBps, "device-read-bps", "Limit read rate (bytes per second) from a device")
	flags.Var(opts.DeviceWriteBps, "device-write-bps", "Limit write rate (bytes per second) to a device")
	flags.Var(opts.DeviceReadIOps, "device-read-iops", "Limit read rate (IO per second) from a device")
	flags.Var(opts.DeviceWriteIOps, "device-write-iops", "Limit write rate (IO per second) to a device")
	flags.Int64Var(&opts.PidsLimit, "pids-limit", consts.DefaultPidsLimit,
		"Tune container pids limit (set -1 for unlimited)")
	flags.BoolVar(&opts.OOMKillDisable, "oom-kill-disable", false, "Disable OOM Killer")
	flags.IntVar(&opts.OOMScoreAdj, "oom-score-adj", 0, "Tune host's OOM preferences (-1000 to 1000)")
	flags.Var(opts.Ulimits, "ulimit", "Ulimit options")
	flags.Int64Var(&opts.CPUCount, "cpu-count", 0, "CPU count (Windows only)")
	flags.Int64Var(&opts.CPUPercent, "cpu-percent", 0, "CPU percent (Windows only)")
	flags.Var(&opts.IOMaxBandwidth, "io-maxbandwidth", "Maximum IO bandwidth limit for the system drive (Windows only)")
	flags.Uint64Var(&opts.IOMaxIOps, "io-maxiops", 0, "Maximum IOps limit for the system drive (Windows only)")

	// Networking flags
	// Note: NOT using -h shorthand for --hostname as it conflicts with Cobra's --help flag
	flags.StringVar(&opts.Hostname, "hostname", "", "Container hostname")
	flags.StringArrayVar(&opts.DNS, "dns", nil, "Set custom DNS servers")
	flags.StringArrayVar(&opts.DNSSearch, "dns-search", nil, "Set custom DNS search domains")
	flags.StringArrayVar(&opts.DNSOptions, "dns-option", nil, "Set DNS options")
	flags.StringArrayVar(&opts.ExtraHosts, "add-host", nil, "Add custom host-to-IP mapping (host:ip)")
	flags.StringArrayVar(&opts.Expose, "expose", nil, "Expose a port or a range of ports")
	flags.BoolVarP(&opts.PublishAll, "publish-all", "P", false, "Publish all exposed ports to random ports")
	flags.StringVar(&opts.MacAddress, "mac-address", "", "Container MAC address (e.g., 92:d0:c6:0a:29:33)")
	flags.StringVar(&opts.IPv4Address, "ip", "", "IPv4 address (e.g., 172.30.100.104)")
	flags.StringVar(&opts.IPv6Address, "ip6", "", "IPv6 address (e.g., 2001:db8::33)")
	flags.StringArrayVar(&opts.Links, "link", nil, "Add link to another container")
	flags.StringArrayVar(&opts.Aliases, "network-alias", nil, "Add network-scoped alias for the container")
	flags.StringArrayVar(&opts.LinkLocalIPs, "link-local-ip", nil, "Container IPv4/IPv6 link-local addresses")

	// Storage flags
	flags.StringArrayVar(&opts.Tmpfs, "tmpfs", nil, "Mount a tmpfs directory (e.g., /tmp:rw,size=64m)")
	flags.BoolVar(&opts.ReadOnly, "read-only", false, "Mount the container's root filesystem as read only")
	flags.StringArrayVar(&opts.VolumesFrom, "volumes-from", nil, "Mount volumes from the specified container(s)")
	flags.StringVar(&opts.VolumeDriver, "volume-driver", "", "Optional volume driver for the container")
	flags.StringArrayVar(&opts.StorageOpt, "storage-opt", nil, "Storage driver options for the container")
	flags.Var(opts.Mounts, "mount", "Attach a filesystem mount to the container")

	// Device flags
	flags.Var(opts.Devices, "device", "Add a host device to the container")
	flags.Var(opts.GPUs, "gpus", "GPU devices to add to the container ('all' to pass all GPUs)")
	flags.StringArrayVar(&opts.DeviceCgroupRules, "device-cgroup-rule", nil, "Add a rule to the cgroup allowed devices list")

	// Security flags
	flags.StringArrayVar(&opts.CapAdd, "cap-add", nil, "Add Linux capabilities")
	flags.StringArrayVar(&opts.CapDrop, "cap-drop", nil, "Drop Linux capabilities")
	flags.BoolVar(&opts.Privileged, "privileged", false, "Give extended privileges to this container")
	flags.StringArrayVar(&opts.SecurityOpt, "security-opt", nil, "Security options")
	flags.BoolVar(&opts.DisableFirewall, "disable-firewall", false, "")
	_ = flags.MarkDeprecated("disable-firewall", "use 'clawker firewall bypass' instead")

	// Health check flags
	flags.StringVar(&opts.HealthCmd, "health-cmd", "", "Command to run to check health")
	flags.DurationVar(&opts.HealthInterval, "health-interval", 0, "Time between running the check (e.g., 30s, 1m)")
	flags.DurationVar(&opts.HealthTimeout, "health-timeout", 0, "Maximum time to allow one check to run (e.g., 30s)")
	flags.IntVar(&opts.HealthRetries, "health-retries", 0, "Consecutive failures needed to report unhealthy")
	flags.DurationVar(&opts.HealthStartPeriod, "health-start-period", 0, "Start period for the container to initialize (e.g., 5s)")
	flags.DurationVar(&opts.HealthStartInterval, "health-start-interval", 0, "Time between running the check during the start period")
	flags.BoolVar(&opts.NoHealthcheck, "no-healthcheck", false, "Disable any container-specified HEALTHCHECK")

	// Process and runtime flags
	flags.StringVar(&opts.Restart, "restart", "", "Restart policy (no, always, on-failure[:max-retries], unless-stopped)")
	flags.StringVar(&opts.StopSignal, "stop-signal", "", "Signal to stop the container")
	flags.IntVar(&opts.StopTimeout, "stop-timeout", 0, "Timeout (in seconds) to stop a container")
	flags.BoolVar(&opts.Init, "init", false, "Run an init inside the container that forwards signals and reaps processes")

	// Namespace/Runtime flags
	flags.StringVar(&opts.PidMode, "pid", "", "PID namespace to use")
	flags.StringVar(&opts.IpcMode, "ipc", "", "IPC mode to use")
	flags.StringVar(&opts.UtsMode, "uts", "", "UTS namespace to use")
	flags.StringVar(&opts.UsernsMode, "userns", "", "User namespace to use")
	flags.StringVar(&opts.CgroupnsMode, "cgroupns", "", "Cgroup namespace to use (host|private)")
	flags.StringVar(&opts.CgroupParent, "cgroup-parent", "", "Optional parent cgroup for the container")
	flags.StringVar(&opts.Runtime, "runtime", "", "Runtime to use for this container")
	flags.StringVar(&opts.Isolation, "isolation", "", "Container isolation technology")

	// Logging flags
	flags.StringVar(&opts.LogDriver, "log-driver", "", "Logging driver for the container")
	flags.StringArrayVar(&opts.LogOpts, "log-opt", nil, "Log driver options")

	// Annotations and kernel parameters
	flags.Var(opts.Annotations, "annotation", "Add an annotation to the container (passed through to the OCI runtime)")
	flags.Var(opts.Sysctls, "sysctl", "Sysctl options")

	// Hidden aliases for Docker CLI compatibility
	flags.StringArrayVar(&opts.DNSOptions, "dns-opt", nil, "Set DNS options")
	_ = flags.MarkHidden("dns-opt")
	flags.StringArrayVar(&opts.Aliases, "net-alias", nil, "Add network-scoped alias for the container")
	_ = flags.MarkHidden("net-alias")
}

// MarkMutuallyExclusive marks agent and name flags as mutually exclusive on the command.
func MarkMutuallyExclusive(cmd *cobra.Command) {
	cmd.MarkFlagsMutuallyExclusive("agent", "name")
}

// GetAgentName returns the agent name from either --agent or --name flag.
func (opts *ContainerCreateOptions) GetAgentName() string {
	if opts.Agent != "" {
		return opts.Agent
	}
	return opts.Name
}

// BuildConfigs builds Docker container, host, and network configs from the options.
// This consolidates the duplicated buildConfigs logic from run.go and create.go.
// The flags parameter is used to detect whether certain flags were explicitly set
// (e.g., --entrypoint="" to reset entrypoint, --stop-timeout, --init).
// security is the project's `security:` block — the container security posture
// the create path applies alongside the CLI flags.
func (opts *ContainerCreateOptions) BuildConfigs(
	flags *pflag.FlagSet,
	mounts []mount.Mount,
	security config.SecurityConfig,
) (*container.Config, *container.HostConfig, *network.NetworkingConfig, error) {
	attachStdin, attachStdout, attachStderr := opts.attachModes()

	allEnv, envErr := opts.collectEnv()
	if envErr != nil {
		return nil, nil, nil, envErr
	}

	allLabels, labelErr := opts.collectLabels()
	if labelErr != nil {
		return nil, nil, nil, labelErr
	}

	// Container config
	cfg := &container.Config{
		Image:        opts.Image,
		Hostname:     opts.Hostname,
		Domainname:   opts.Domainname,
		Tty:          opts.TTY,
		OpenStdin:    opts.Stdin,
		AttachStdin:  attachStdin,
		AttachStdout: attachStdout,
		AttachStderr: attachStderr,
		Env:          allEnv,
		WorkingDir:   opts.Workdir,
		User:         opts.User,
	}

	if err := opts.applyContainerConfig(cfg, flags, allLabels); err != nil {
		return nil, nil, nil, err
	}

	hostCfg := opts.newHostConfig(mounts)
	if err := opts.applyHostConfig(hostCfg, security); err != nil {
		return nil, nil, nil, err
	}

	// Cross-cutting process options land last: they read fields both configs
	// already carry (OpenStdin/AttachStdin for StdinOnce, --rm for the restart
	// conflict) and write to both.
	if err := opts.applyProcessOptions(cfg, hostCfg, flags); err != nil {
		return nil, nil, nil, err
	}

	epCfg, epErr := parseNetworkOpts(opts)
	if epErr != nil {
		return nil, nil, nil, epErr
	}

	networkCfg := &network.NetworkingConfig{
		EndpointsConfig: epCfg,
	}

	return cfg, hostCfg, networkCfg, nil
}

// newHostConfig seeds the host config with the flag values that need no
// parsing or validation. Everything conditional is layered on by
// applyHostConfig; the fields left unset here keep the daemon's own defaults
// and many are filled in by those helpers, so listing them as zero would be
// both wrong and a standing merge hazard as moby grows the struct.
//
//nolint:exhaustruct // moby HostConfig: unset fields are intentional daemon defaults, and applyHostConfig fills the conditional ones
func (opts *ContainerCreateOptions) newHostConfig(mounts []mount.Mount) *container.HostConfig {
	// On macOS Docker Desktop, socket files don't work correctly with HostConfig.Mounts
	// (the SDK's mount.Mount API). They fail with "/socket_mnt" path errors.
	// However, they work correctly with HostConfig.Binds (the CLI -v syntax).
	// Filter socket mounts to Binds format on macOS.
	filteredMounts, socketBinds := filterSocketMountsForMacOS(mounts)

	return &container.HostConfig{
		AutoRemove:      opts.AutoRemove,
		Mounts:          filteredMounts,
		Binds:           socketBinds,
		DNSSearch:       opts.DNSSearch,
		DNSOptions:      opts.DNSOptions,
		ExtraHosts:      opts.ExtraHosts,
		ContainerIDFile: opts.ContainerIDFile,
		PublishAllPorts: opts.PublishAll,
		VolumeDriver:    opts.VolumeDriver,
		GroupAdd:        opts.GroupAdd,
		Links:           opts.Links,
		OomScoreAdj:     opts.OOMScoreAdj,
	}
}

// attachModes resolves which standard streams the container attaches. An
// explicit --attach list wins outright: it names every stream to attach, so an
// unnamed stream stays detached even when -i asked for stdin.
func (opts *ContainerCreateOptions) attachModes() (bool, bool, bool) {
	if opts.Attach == nil || opts.Attach.Len() == 0 {
		return opts.Stdin, true, true
	}
	var attachStdin, attachStdout, attachStderr bool
	for _, a := range opts.Attach.GetAll() {
		switch a {
		case attachStdinStream:
			attachStdin = true
		case attachStdoutStream:
			attachStdout = true
		case attachStderrStream:
			attachStderr = true
		}
	}
	return attachStdin, attachStdout, attachStderr
}

// collectEnv reads every --env-file and prepends its entries to the CLI -e
// values, so a -e assignment overrides the same key from a file.
func (opts *ContainerCreateOptions) collectEnv() ([]string, error) {
	var envFromFiles []string
	for _, file := range opts.EnvFile {
		fileEnvs, err := readEnvFile(file)
		if err != nil {
			return nil, fmt.Errorf("failed to read env file %q: %w", file, err)
		}
		envFromFiles = append(envFromFiles, fileEnvs...)
	}
	return append(envFromFiles, opts.Env...), nil
}

// collectLabels reads every --label-file and prepends its entries to the CLI -l
// values, so a -l assignment overrides the same key from a file.
func (opts *ContainerCreateOptions) collectLabels() ([]string, error) {
	var labelsFromFiles []string
	for _, file := range opts.LabelsFile {
		fileLabels, err := readLabelFile(file)
		if err != nil {
			return nil, fmt.Errorf("failed to read label file %q: %w", file, err)
		}
		labelsFromFiles = append(labelsFromFiles, fileLabels...)
	}
	return append(labelsFromFiles, opts.Labels...), nil
}

// applyContainerConfig folds the flag-driven container.Config fields that need
// parsing or validation onto an already-constructed config.
func (opts *ContainerCreateOptions) applyContainerConfig(
	cfg *container.Config,
	flags *pflag.FlagSet,
	allLabels []string,
) error {
	if len(opts.Command) > 0 {
		cfg.Cmd = opts.Command
	}

	// Set entrypoint if provided; --entrypoint="" resets entrypoint
	if opts.Entrypoint != "" {
		cfg.Entrypoint = []string{opts.Entrypoint}
	} else if flags != nil && flags.Changed("entrypoint") {
		// --entrypoint="" was explicitly set to reset the entrypoint
		cfg.Entrypoint = []string{""}
	}

	if len(allLabels) > 0 {
		cfg.Labels = parseLabelPairs(allLabels)
	}

	if err := opts.applyExposedPorts(cfg); err != nil {
		return err
	}
	return opts.applyHealthcheck(cfg)
}

// parseLabelPairs splits "key=value" label strings into a map. A bare "key"
// with no separator maps to the empty value, matching docker CLI semantics.
func parseLabelPairs(labels []string) map[string]string {
	parsed := make(map[string]string, len(labels))
	for _, l := range labels {
		key, value, _ := strings.Cut(l, "=")
		parsed[key] = value
	}
	return parsed
}

// applyExposedPorts expands the --expose specs, which may name ranges such as
// "3000-3005/tcp", onto the config's exposed-port set.
func (opts *ContainerCreateOptions) applyExposedPorts(cfg *container.Config) error {
	if len(opts.Expose) == 0 {
		return nil
	}
	if cfg.ExposedPorts == nil {
		cfg.ExposedPorts = make(network.PortSet)
	}
	for _, expose := range opts.Expose {
		pr, err := network.ParsePortRange(expose)
		if err != nil {
			return fmt.Errorf("invalid range format for --expose: %w", err)
		}
		for p := range pr.All() {
			cfg.ExposedPorts[p] = struct{}{}
		}
	}
	return nil
}

// applyHealthcheck resolves the --health-* family into a HealthConfig.
// --no-healthcheck is the disabling form and conflicts with any other setting;
// with neither present the image's own healthcheck is left in force.
func (opts *ContainerCreateOptions) applyHealthcheck(cfg *container.Config) error {
	haveHealthSettings := opts.HealthCmd != "" ||
		opts.HealthInterval != 0 ||
		opts.HealthTimeout != 0 ||
		opts.HealthRetries != 0 ||
		opts.HealthStartPeriod != 0 ||
		opts.HealthStartInterval != 0

	if opts.NoHealthcheck {
		if haveHealthSettings {
			return errors.New("--no-healthcheck conflicts with --health-* options")
		}
		// The "NONE" probe disables the image's healthcheck outright, so every
		// timing field is deliberately left at zero.
		cfg.Healthcheck = &container.HealthConfig{
			Test:          []string{"NONE"},
			Interval:      0,
			Timeout:       0,
			StartPeriod:   0,
			StartInterval: 0,
			Retries:       0,
		}
		return nil
	}
	if !haveHealthSettings {
		return nil
	}
	if opts.HealthCmd == "" {
		return errors.New("--health-cmd is required when using --health-* options")
	}
	if err := opts.validateHealthTimings(); err != nil {
		return err
	}
	cfg.Healthcheck = &container.HealthConfig{
		Test:          []string{"CMD-SHELL", opts.HealthCmd},
		Interval:      opts.HealthInterval,
		Timeout:       opts.HealthTimeout,
		StartPeriod:   opts.HealthStartPeriod,
		StartInterval: opts.HealthStartInterval,
		Retries:       opts.HealthRetries,
	}
	return nil
}

// validateHealthTimings rejects negative --health-* durations and retry counts.
func (opts *ContainerCreateOptions) validateHealthTimings() error {
	if opts.HealthInterval < 0 {
		return errors.New("--health-interval cannot be negative")
	}
	if opts.HealthTimeout < 0 {
		return errors.New("--health-timeout cannot be negative")
	}
	if opts.HealthRetries < 0 {
		return errors.New("--health-retries cannot be negative")
	}
	if opts.HealthStartPeriod < 0 {
		return errors.New("--health-start-period cannot be negative")
	}
	if opts.HealthStartInterval < 0 {
		return errors.New("--health-start-interval cannot be negative")
	}
	return nil
}

// applyHostConfig folds every flag-driven host.Config field onto an
// already-constructed host config, in the order the docker CLI applies them.
func (opts *ContainerCreateOptions) applyHostConfig(
	hostCfg *container.HostConfig,
	security config.SecurityConfig,
) error {
	if err := opts.applySecurityOptions(hostCfg, security); err != nil {
		return err
	}
	if err := opts.applyNamespaceModes(hostCfg); err != nil {
		return err
	}
	if err := opts.applyLogConfig(hostCfg); err != nil {
		return err
	}
	if err := opts.applyDNS(hostCfg); err != nil {
		return err
	}
	opts.applyMemoryLimits(hostCfg)
	opts.applyCPULimits(hostCfg)
	opts.applyBlkioLimits(hostCfg)
	opts.applyWindowsLimits(hostCfg)
	opts.applyHostTunables(hostCfg)
	if err := opts.applyDeviceOptions(hostCfg); err != nil {
		return err
	}
	return opts.applyStorageOptions(hostCfg)
}

// applySecurityOptions resolves the container's security posture. Capabilities
// come from the CLI when given, otherwise from the project's `security:` block —
// the flags win outright rather than merging, so a command line can always
// state the exact capability set.
func (opts *ContainerCreateOptions) applySecurityOptions(
	hostCfg *container.HostConfig,
	security config.SecurityConfig,
) error {
	if len(opts.CapAdd) > 0 {
		hostCfg.CapAdd = opts.CapAdd
	} else if len(security.CapAdd) > 0 {
		hostCfg.CapAdd = security.CapAdd
	}
	if len(opts.CapDrop) > 0 {
		hostCfg.CapDrop = opts.CapDrop
	}
	if opts.Privileged {
		hostCfg.Privileged = true
	}
	securityOpts, err := parseSecurityOpts(opts.SecurityOpt)
	if err != nil {
		return err
	}
	securityOpts, maskedPaths, readonlyPaths := parseSystemPaths(securityOpts)
	// Default no-new-privileges: setuid binaries in the image cannot raise
	// the agent's privileges. A user --security-opt no-new-privileges
	// setting (true or false) replaces the default.
	if !slices.ContainsFunc(securityOpts, func(o string) bool {
		return strings.HasPrefix(o, noNewPrivilegesOpt)
	}) {
		securityOpts = append(slices.Clip(securityOpts), noNewPrivilegesOpt)
	}
	hostCfg.SecurityOpt = securityOpts
	if maskedPaths != nil {
		hostCfg.MaskedPaths = maskedPaths
	}
	if readonlyPaths != nil {
		hostCfg.ReadonlyPaths = readonlyPaths
	}
	return nil
}

// applyNamespaceModes validates and applies the namespace-sharing flags plus
// the cgroup/runtime/isolation knobs that ride alongside them.
func (opts *ContainerCreateOptions) applyNamespaceModes(hostCfg *container.HostConfig) error {
	pidMode := container.PidMode(opts.PidMode)
	if !pidMode.Valid() {
		return errors.New("--pid: invalid PID mode")
	}
	hostCfg.PidMode = pidMode

	if opts.IpcMode != "" {
		hostCfg.IpcMode = container.IpcMode(opts.IpcMode)
	}

	utsMode := container.UTSMode(opts.UtsMode)
	if !utsMode.Valid() {
		return errors.New("--uts: invalid UTS mode")
	}
	hostCfg.UTSMode = utsMode

	usernsMode := container.UsernsMode(opts.UsernsMode)
	if !usernsMode.Valid() {
		return errors.New("--userns: invalid USER mode")
	}
	hostCfg.UsernsMode = usernsMode

	cgroupnsMode := container.CgroupnsMode(opts.CgroupnsMode)
	if !cgroupnsMode.Valid() {
		return errors.New("--cgroupns: invalid CGROUP mode")
	}
	hostCfg.CgroupnsMode = cgroupnsMode

	if opts.CgroupParent != "" {
		hostCfg.CgroupParent = opts.CgroupParent
	}
	if opts.Runtime != "" {
		hostCfg.Runtime = opts.Runtime
	}
	if opts.Isolation != "" {
		hostCfg.Isolation = container.Isolation(opts.Isolation)
	}
	return nil
}

// applyLogConfig wires the --log-driver / --log-opt pair.
func (opts *ContainerCreateOptions) applyLogConfig(hostCfg *container.HostConfig) error {
	if opts.LogDriver == "" {
		return nil
	}
	loggingOptsMap, err := parseLoggingOpts(opts.LogDriver, opts.LogOpts)
	if err != nil {
		return err
	}
	hostCfg.LogConfig = container.LogConfig{
		Type:   opts.LogDriver,
		Config: loggingOptsMap,
	}
	return nil
}

// applyDNS parses the --dns servers from strings into netip addresses.
func (opts *ContainerCreateOptions) applyDNS(hostCfg *container.HostConfig) error {
	if len(opts.DNS) == 0 {
		return nil
	}
	dnsAddrs := make([]netip.Addr, 0, len(opts.DNS))
	for _, dns := range opts.DNS {
		addr, err := netip.ParseAddr(dns)
		if err != nil {
			return fmt.Errorf("invalid DNS server address %q: %w", dns, err)
		}
		dnsAddrs = append(dnsAddrs, addr)
	}
	hostCfg.DNS = dnsAddrs
	return nil
}

// applyMemoryLimits applies the memory-family resource limits. Each field stays
// untouched when its flag is at the "unset" sentinel, so the daemon's own
// default applies instead of an explicit zero.
func (opts *ContainerCreateOptions) applyMemoryLimits(hostCfg *container.HostConfig) {
	if opts.Memory.Value() > 0 {
		hostCfg.Memory = opts.Memory.Value()
	}
	if opts.MemorySwap.Value() != 0 {
		hostCfg.MemorySwap = opts.MemorySwap.Value()
	}
	if opts.MemoryReservation.Value() > 0 {
		hostCfg.MemoryReservation = opts.MemoryReservation.Value()
	}
	if opts.Swappiness != -1 {
		hostCfg.MemorySwappiness = &opts.Swappiness
	}
	if opts.ShmSize.Value() > 0 {
		hostCfg.ShmSize = opts.ShmSize.Value()
	}
	if opts.OOMKillDisable {
		hostCfg.OomKillDisable = &opts.OOMKillDisable
	}
	if opts.PidsLimit != 0 {
		hostCfg.PidsLimit = &opts.PidsLimit
	}
}

// applyCPULimits applies the CPU-family resource limits.
func (opts *ContainerCreateOptions) applyCPULimits(hostCfg *container.HostConfig) {
	if opts.CPUs.Value() > 0 {
		hostCfg.NanoCPUs = opts.CPUs.Value()
	}
	if opts.CPUShares > 0 {
		hostCfg.CPUShares = opts.CPUShares
	}
	if opts.CPUSetCPUs != "" {
		hostCfg.CpusetCpus = opts.CPUSetCPUs
	}
	if opts.CPUSetMems != "" {
		hostCfg.CpusetMems = opts.CPUSetMems
	}
	if opts.CPUPeriod > 0 {
		hostCfg.CPUPeriod = opts.CPUPeriod
	}
	if opts.CPUQuota > 0 {
		hostCfg.CPUQuota = opts.CPUQuota
	}
	if opts.CPURtPeriod > 0 {
		hostCfg.CPURealtimePeriod = opts.CPURtPeriod
	}
	if opts.CPURtRuntime > 0 {
		hostCfg.CPURealtimeRuntime = opts.CPURtRuntime
	}
}

// applyWindowsLimits applies the CPU and IO knobs the daemon only honors on
// Windows. They are accepted everywhere so a compose-style invocation stays
// portable; on Linux the daemon ignores them.
func (opts *ContainerCreateOptions) applyWindowsLimits(hostCfg *container.HostConfig) {
	if opts.CPUCount > 0 {
		hostCfg.CPUCount = opts.CPUCount
	}
	if opts.CPUPercent > 0 {
		hostCfg.CPUPercent = opts.CPUPercent
	}
	if bandwidth := opts.IOMaxBandwidth.Value(); bandwidth > 0 {
		hostCfg.IOMaximumBandwidth = uint64(bandwidth)
	}
	if opts.IOMaxIOps > 0 {
		hostCfg.IOMaximumIOps = opts.IOMaxIOps
	}
}

// applyBlkioLimits applies the block-IO weight and per-device throttles.
func (opts *ContainerCreateOptions) applyBlkioLimits(hostCfg *container.HostConfig) {
	if opts.BlkioWeight > 0 {
		hostCfg.BlkioWeight = opts.BlkioWeight
	}
	if opts.BlkioWeightDevice != nil && opts.BlkioWeightDevice.Len() > 0 {
		hostCfg.BlkioWeightDevice = opts.BlkioWeightDevice.GetAll()
	}
	if opts.DeviceReadBps != nil && opts.DeviceReadBps.Len() > 0 {
		hostCfg.BlkioDeviceReadBps = opts.DeviceReadBps.GetAll()
	}
	if opts.DeviceWriteBps != nil && opts.DeviceWriteBps.Len() > 0 {
		hostCfg.BlkioDeviceWriteBps = opts.DeviceWriteBps.GetAll()
	}
	if opts.DeviceReadIOps != nil && opts.DeviceReadIOps.Len() > 0 {
		hostCfg.BlkioDeviceReadIOps = opts.DeviceReadIOps.GetAll()
	}
	if opts.DeviceWriteIOps != nil && opts.DeviceWriteIOps.Len() > 0 {
		hostCfg.BlkioDeviceWriteIOps = opts.DeviceWriteIOps.GetAll()
	}
}

// applyHostTunables applies the repeatable key/value host knobs that carry no
// parsing or validation of their own.
func (opts *ContainerCreateOptions) applyHostTunables(hostCfg *container.HostConfig) {
	if opts.Ulimits != nil && opts.Ulimits.Len() > 0 {
		hostCfg.Ulimits = opts.Ulimits.GetAll()
	}
	if opts.Annotations != nil && opts.Annotations.Len() > 0 {
		hostCfg.Annotations = opts.Annotations.GetAll()
	}
	if opts.Sysctls != nil && opts.Sysctls.Len() > 0 {
		hostCfg.Sysctls = opts.Sysctls.GetAll()
	}
}

// applyDeviceOptions applies device passthrough, GPU requests, and the raw
// device cgroup rules, which are validated before they reach the daemon.
func (opts *ContainerCreateOptions) applyDeviceOptions(hostCfg *container.HostConfig) error {
	if opts.Devices != nil && opts.Devices.Len() > 0 {
		hostCfg.Devices = opts.Devices.GetAll()
	}
	if opts.GPUs != nil && opts.GPUs.Len() > 0 {
		hostCfg.DeviceRequests = opts.GPUs.GetAll()
	}
	if len(opts.DeviceCgroupRules) == 0 {
		return nil
	}
	for _, rule := range opts.DeviceCgroupRules {
		if err := validateDeviceCgroupRule(rule); err != nil {
			return err
		}
	}
	hostCfg.DeviceCgroupRules = opts.DeviceCgroupRules
	return nil
}

// applyStorageOptions applies the rootfs, volume, and tmpfs surface. User -v
// binds append to whatever filterSocketMountsForMacOS already put in Binds.
func (opts *ContainerCreateOptions) applyStorageOptions(hostCfg *container.HostConfig) error {
	if opts.ReadOnly {
		hostCfg.ReadonlyRootfs = true
	}
	if len(opts.VolumesFrom) > 0 {
		hostCfg.VolumesFrom = opts.VolumesFrom
	}
	if len(opts.StorageOpt) > 0 {
		storageOpts, err := parseStorageOpts(opts.StorageOpt)
		if err != nil {
			return err
		}
		hostCfg.StorageOpt = storageOpts
	}
	if len(opts.Tmpfs) > 0 {
		hostCfg.Tmpfs = parseTmpfsSpecs(opts.Tmpfs)
	}
	// Advanced mounts (--mount flag)
	if opts.Mounts != nil && opts.Mounts.Len() > 0 {
		hostCfg.Mounts = append(hostCfg.Mounts, opts.Mounts.GetAll()...)
	}
	for _, v := range opts.Volumes {
		hostCfg.Binds = append(hostCfg.Binds, resolveVolumePath(v))
	}
	return nil
}

// parseTmpfsSpecs splits "path" or "path:options" tmpfs specs into the map the
// daemon expects; a spec with no options maps to the empty option string.
func parseTmpfsSpecs(specs []string) map[string]string {
	parsed := make(map[string]string, len(specs))
	for _, spec := range specs {
		path, options, _ := strings.Cut(spec, ":")
		parsed[path] = options
	}
	return parsed
}

// applyProcessOptions applies the settings that span both configs: restart
// policy, stop behavior, stdin lifetime, --init, published ports, and the
// network mode.
func (opts *ContainerCreateOptions) applyProcessOptions(
	cfg *container.Config,
	hostCfg *container.HostConfig,
	flags *pflag.FlagSet,
) error {
	if err := opts.applyRestartPolicy(hostCfg); err != nil {
		return err
	}
	opts.applyStopBehavior(cfg, flags)

	// When allocating stdin in attached mode, close stdin at client disconnect
	if cfg.OpenStdin && cfg.AttachStdin {
		cfg.StdinOnce = true
	}

	opts.applyInitFlag(hostCfg, flags)
	opts.applyPublishedPorts(cfg, hostCfg)
	return opts.applyNetworkMode(hostCfg)
}

// applyRestartPolicy parses --restart and rejects the --rm combination, which
// Docker cannot honor: an auto-removed container has nothing left to restart.
func (opts *ContainerCreateOptions) applyRestartPolicy(hostCfg *container.HostConfig) error {
	if opts.Restart == "" {
		return nil
	}
	restartPolicy, err := parseRestartPolicy(opts.Restart)
	if err != nil {
		return err
	}
	hostCfg.RestartPolicy = restartPolicy
	if opts.AutoRemove && opts.Restart != "no" {
		return errors.New("conflicting options: cannot specify both --restart and --rm")
	}
	return nil
}

// applyStopBehavior wires --stop-signal and --stop-timeout. flags.Changed
// distinguishes "--stop-timeout 0" from "not set", which a bare zero cannot.
func (opts *ContainerCreateOptions) applyStopBehavior(cfg *container.Config, flags *pflag.FlagSet) {
	if opts.StopSignal != "" {
		cfg.StopSignal = opts.StopSignal
	}
	if flags != nil && flags.Changed("stop-timeout") {
		cfg.StopTimeout = &opts.StopTimeout
	} else if opts.StopTimeout > 0 {
		cfg.StopTimeout = &opts.StopTimeout
	}
}

// applyInitFlag wires --init. As with --stop-timeout, flags.Changed is what
// distinguishes an explicit --init=false from the flag being absent.
func (opts *ContainerCreateOptions) applyInitFlag(hostCfg *container.HostConfig, flags *pflag.FlagSet) {
	if flags != nil && flags.Changed("init") {
		hostCfg.Init = &opts.Init
	} else if opts.Init {
		hostCfg.Init = &opts.Init
	}
}

// applyPublishedPorts folds the -p mappings into the exposed-port set and the
// host port bindings.
func (opts *ContainerCreateOptions) applyPublishedPorts(cfg *container.Config, hostCfg *container.HostConfig) {
	if opts.Publish == nil || opts.Publish.Len() == 0 {
		return
	}
	if cfg.ExposedPorts == nil {
		cfg.ExposedPorts = opts.Publish.GetExposedPorts()
	} else {
		maps.Copy(cfg.ExposedPorts, opts.Publish.GetExposedPorts())
	}
	hostCfg.PortBindings = opts.Publish.GetPortBindings()
}

// applyNetworkMode sets the host network mode and validates --mac-address. The
// richer per-network endpoint config is built separately by parseNetworkOpts.
func (opts *ContainerCreateOptions) applyNetworkMode(hostCfg *container.HostConfig) error {
	if networkMode := opts.NetMode.NetworkMode(); networkMode != "" {
		hostCfg.NetworkMode = container.NetworkMode(networkMode)
	}
	if opts.MacAddress == "" {
		return nil
	}
	if _, err := net.ParseMAC(strings.TrimSpace(opts.MacAddress)); err != nil {
		return fmt.Errorf("%s is not a valid mac address", opts.MacAddress)
	}
	return nil
}

// ValidateFlags performs cross-field validation on the options.
func (opts *ContainerCreateOptions) ValidateFlags() error {
	// Validate memory-swap requires memory to be set
	// (unless memory-swap is -1 for unlimited)
	if opts.MemorySwap.Value() > 0 && opts.Memory.Value() == 0 {
		return fmt.Errorf("--memory-swap requires --memory to be set")
	}

	// Validate memory-swap >= memory (unless -1 for unlimited)
	if opts.MemorySwap.Value() > 0 && opts.Memory.Value() > 0 {
		if opts.MemorySwap.Value() < opts.Memory.Value() {
			return fmt.Errorf("--memory-swap must be greater than or equal to --memory")
		}
	}

	// Validate swappiness range (0-100 or -1 for system default)
	if opts.Swappiness < -1 || opts.Swappiness > 100 {
		return fmt.Errorf("--memory-swappiness must be between -1 and 100")
	}

	// Validate blkio-weight range (10-1000 or 0 to disable)
	if opts.BlkioWeight != 0 && (opts.BlkioWeight < 10 || opts.BlkioWeight > 1000) {
		return fmt.Errorf("--blkio-weight must be between 10 and 1000, or 0 to disable")
	}

	// Validate OOM score adjustment range
	if opts.OOMScoreAdj < -1000 || opts.OOMScoreAdj > 1000 {
		return fmt.Errorf("--oom-score-adj must be between -1000 and 1000")
	}

	return nil
}

// parseSecurityOpts reads the content of seccomp profile files, handling special
// profile names (builtin, unconfined) and the no-new-privileges option.
func parseSecurityOpts(securityOpts []string) ([]string, error) {
	for key, opt := range securityOpts {
		k, v, ok := strings.Cut(opt, "=")
		if !ok && k != noNewPrivilegesOpt {
			k, v, ok = strings.Cut(opt, ":")
		}
		if (!ok || v == "") && k != noNewPrivilegesOpt {
			return securityOpts, fmt.Errorf("invalid --security-opt: %q", opt)
		}
		if k == "seccomp" {
			switch v {
			case seccompProfileDefault, seccompProfileUnconfined:
				// known special names for built-in profiles, nothing to do.
			default:
				// value may be a filename, in which case we send the profile's
				// content if it's valid JSON.
				f, err := os.ReadFile(v)
				if err != nil {
					return securityOpts, fmt.Errorf("opening seccomp profile (%s) failed: %w", v, err)
				}
				var b bytes.Buffer
				if err := json.Compact(&b, f); err != nil {
					return securityOpts, fmt.Errorf("compacting json for seccomp profile (%s) failed: %w", v, err)
				}
				securityOpts[key] = "seccomp=" + b.String()
			}
		}
	}
	return securityOpts, nil
}

// parseSystemPaths checks if `systempaths=unconfined` security option is set,
// and returns the `MaskedPaths` and `ReadonlyPaths` accordingly. An updated
// list of security options is returned with this option removed, because the
// `unconfined` option is handled client-side, and should not be sent to the daemon.
func parseSystemPaths(securityOpts []string) (filtered, maskedPaths, readonlyPaths []string) {
	filtered = securityOpts[:0]
	for _, opt := range securityOpts {
		if opt == "systempaths=unconfined" {
			maskedPaths = []string{}
			readonlyPaths = []string{}
		} else {
			filtered = append(filtered, opt)
		}
	}
	return filtered, maskedPaths, readonlyPaths
}

// parseLoggingOpts converts logging opts and validates that no opts are provided
// when the driver is "none".
func parseLoggingOpts(loggingDriver string, loggingOpts []string) (map[string]string, error) {
	if loggingDriver == "none" && len(loggingOpts) > 0 {
		return nil, fmt.Errorf("invalid logging opts for driver %s", loggingDriver)
	}
	if len(loggingOpts) == 0 {
		return nil, nil
	}
	loggingOptsMap := make(map[string]string, len(loggingOpts))
	for _, lo := range loggingOpts {
		k, v, _ := strings.Cut(lo, "=")
		loggingOptsMap[k] = v
	}
	return loggingOptsMap, nil
}

// parseStorageOpts parses storage options per container into a map,
// validating that each option contains a '=' separator.
func parseStorageOpts(storageOpts []string) (map[string]string, error) {
	m := make(map[string]string)
	for _, option := range storageOpts {
		k, v, ok := strings.Cut(option, "=")
		if !ok {
			return nil, fmt.Errorf("invalid storage option %q: missing '=' separator", option)
		}
		m[k] = v
	}
	return m, nil
}

// validateDeviceCgroupRule validates a device cgroup rule string format.
// The format must be: 'type major:minor mode'
func validateDeviceCgroupRule(val string) error {
	if deviceCgroupRuleRegexp.MatchString(val) {
		return nil
	}
	return fmt.Errorf("invalid device cgroup format '%s'", val)
}

// resolveVolumePath converts relative paths (starting with ./) in volume specs
// to absolute paths.
func resolveVolumePath(bind string) string {
	if hostPart, targetPath, ok := strings.Cut(bind, ":"); ok {
		if !filepath.IsAbs(hostPart) && strings.HasPrefix(hostPart, ".") {
			if absHostPart, err := filepath.Abs(hostPart); err == nil {
				hostPart = absHostPart
			}
		}
		return hostPart + ":" + targetPath
	}
	return bind
}

// ResolveAgentName returns the agent name, generating one if not provided.
// This is a helper that commands can use for generating random names.
func ResolveAgentName(agent string, generateRandom func() string) string {
	if agent != "" {
		return agent
	}
	if generateRandom != nil {
		return generateRandom()
	}
	return ""
}

// ParseLabelsToMap converts a slice of "key=value" strings to a map.
// This is useful for merging user labels with clawker labels.
func ParseLabelsToMap(labels []string) map[string]string {
	result := make(map[string]string)
	for _, l := range labels {
		parts := strings.SplitN(l, "=", 2)
		if len(parts) == 2 {
			result[parts[0]] = parts[1]
		} else {
			result[parts[0]] = ""
		}
	}
	return result
}

// MergeLabels merges user-provided labels with base labels.
// Base labels take precedence (clawker labels should not be overwritten).
func MergeLabels(baseLabels, userLabels map[string]string) map[string]string {
	result := make(map[string]string)
	// First add user labels
	for k, v := range userLabels {
		result[k] = v
	}
	// Then add base labels (overwrites user labels if conflict)
	for k, v := range baseLabels {
		result[k] = v
	}
	return result
}

// -----------------------------------------------------------------------------
// ListOpts, MapOpts, PortOpts - Custom pflag.Value types for container options
// These are CLI flag types, not API types, so they belong with command options.
// -----------------------------------------------------------------------------

// ListOpts holds a list of values for repeatable string flags (like -e VAR1 -e VAR2).
// Implements pflag.Value interface.
type ListOpts struct {
	values    *[]string
	validator func(string) (string, error)
}

// NewListOpts creates a new ListOpts with optional validator.
// If validator is nil, values are accepted as-is.
func NewListOpts(validator func(string) (string, error)) *ListOpts {
	return &ListOpts{
		values:    new([]string),
		validator: validator,
	}
}

// NewListOptsRef creates a new ListOpts that stores values in the provided slice.
// This is useful when you want to reuse an existing slice.
func NewListOptsRef(values *[]string, validator func(string) (string, error)) *ListOpts {
	return &ListOpts{
		values:    values,
		validator: validator,
	}
}

// String returns a comma-separated string of all values.
func (o *ListOpts) String() string {
	if o.values == nil || len(*o.values) == 0 {
		return ""
	}
	return fmt.Sprintf("%v", *o.values)
}

// Set adds a value to the list after validation.
func (o *ListOpts) Set(value string) error {
	if o.values == nil {
		o.values = new([]string)
	}
	if o.validator != nil {
		validated, err := o.validator(value)
		if err != nil {
			return err
		}
		*o.values = append(*o.values, validated)
	} else {
		*o.values = append(*o.values, value)
	}
	return nil
}

// Type returns the type string for pflag.
func (o *ListOpts) Type() string {
	return "list"
}

// GetAll returns all values in the list.
func (o *ListOpts) GetAll() []string {
	if o.values == nil {
		return nil
	}
	return *o.values
}

// Len returns the number of values in the list.
func (o *ListOpts) Len() int {
	if o.values == nil {
		return 0
	}
	return len(*o.values)
}

// MapOpts holds key=value pairs for flags like --label or --env.
// Implements pflag.Value interface.
type MapOpts struct {
	values    map[string]string
	validator func(key, value string) error
}

// NewMapOpts creates a new MapOpts with optional validator.
func NewMapOpts(validator func(key, value string) error) *MapOpts {
	return &MapOpts{
		values:    make(map[string]string),
		validator: validator,
	}
}

// String returns a string representation of the map.
func (o *MapOpts) String() string {
	if o.values == nil || len(o.values) == 0 {
		return ""
	}
	return fmt.Sprintf("%v", o.values)
}

// Set parses a key=value string and adds it to the map.
func (o *MapOpts) Set(value string) error {
	if o.values == nil {
		o.values = make(map[string]string)
	}

	// Parse key=value or key (empty value)
	var k, v string
	if idx := indexRune(value, '='); idx >= 0 {
		k = value[:idx]
		v = value[idx+1:]
	} else {
		k = value
		v = ""
	}

	if o.validator != nil {
		if err := o.validator(k, v); err != nil {
			return err
		}
	}

	o.values[k] = v
	return nil
}

// Type returns the type string for pflag.
func (o *MapOpts) Type() string {
	return "map"
}

// GetAll returns all key-value pairs as a map.
func (o *MapOpts) GetAll() map[string]string {
	if o.values == nil {
		return nil
	}
	return o.values
}

// Get returns the value for a key.
func (o *MapOpts) Get(key string) (string, bool) {
	if o.values == nil {
		return "", false
	}
	v, ok := o.values[key]
	return v, ok
}

// Len returns the number of key-value pairs.
func (o *MapOpts) Len() int {
	if o.values == nil {
		return 0
	}
	return len(o.values)
}

// indexRune returns the index of the first occurrence of r in s, or -1 if not found.
func indexRune(s string, r rune) int {
	for i, c := range s {
		if c == r {
			return i
		}
	}
	return -1
}

// PortOpts holds port mappings for -p/--publish flags.
// Implements pflag.Value interface.
type PortOpts struct {
	exposedPorts network.PortSet
	portBindings network.PortMap
}

// NewPortOpts creates a new PortOpts.
func NewPortOpts() *PortOpts {
	return &PortOpts{
		exposedPorts: make(network.PortSet),
		portBindings: make(network.PortMap),
	}
}

// String returns a string representation of the port mappings.
func (o *PortOpts) String() string {
	if o.portBindings == nil || len(o.portBindings) == 0 {
		return ""
	}
	return fmt.Sprintf("%v", o.portBindings)
}

// Set parses a port mapping spec (e.g., "8080:80", "127.0.0.1:8080:80/tcp")
// and adds it to the port mappings.
func (o *PortOpts) Set(value string) error {
	if o.exposedPorts == nil {
		o.exposedPorts = make(network.PortSet)
	}
	if o.portBindings == nil {
		o.portBindings = make(network.PortMap)
	}

	portMappings, err := nat.ParsePortSpec(value)
	if err != nil {
		return fmt.Errorf("invalid port mapping %q: %w", value, err)
	}

	for _, pm := range portMappings {
		// Convert nat.Port to network.Port
		// nat.Port is a string like "80/tcp"
		netPort, err := network.ParsePort(string(pm.Port))
		if err != nil {
			return fmt.Errorf("invalid port %q: %w", pm.Port, err)
		}

		o.exposedPorts[netPort] = struct{}{}

		// Convert nat.PortBinding to network.PortBinding
		// HostIP needs to be netip.Addr; HostPort stays as string
		var hostIP netip.Addr
		if pm.Binding.HostIP != "" {
			hostIP, err = netip.ParseAddr(pm.Binding.HostIP)
			if err != nil {
				return fmt.Errorf("invalid host IP %q: %w", pm.Binding.HostIP, err)
			}
		}
		binding := network.PortBinding{
			HostIP:   hostIP,
			HostPort: pm.Binding.HostPort,
		}
		o.portBindings[netPort] = append(o.portBindings[netPort], binding)
	}

	return nil
}

// Type returns the type string for pflag.
func (o *PortOpts) Type() string {
	return "port"
}

// GetExposedPorts returns the exposed ports set for container config.
func (o *PortOpts) GetExposedPorts() network.PortSet {
	if o.exposedPorts == nil {
		return make(network.PortSet)
	}
	return o.exposedPorts
}

// GetPortBindings returns the port bindings for host config.
func (o *PortOpts) GetPortBindings() network.PortMap {
	if o.portBindings == nil {
		return make(network.PortMap)
	}
	return o.portBindings
}

// Len returns the number of port bindings.
func (o *PortOpts) Len() int {
	if o.portBindings == nil {
		return 0
	}
	return len(o.portBindings)
}

// GetAsStrings returns the port mappings as a slice of strings in "hostPort:containerPort" format.
// This is primarily useful for testing and comparison.
func (o *PortOpts) GetAsStrings() []string {
	if o.portBindings == nil || len(o.portBindings) == 0 {
		return nil
	}
	var result []string
	for containerPort, bindings := range o.portBindings {
		for _, binding := range bindings {
			var s string
			if binding.HostIP.IsValid() {
				s = fmt.Sprintf("%s:%s:%d", binding.HostIP, binding.HostPort, containerPort.Num())
			} else if binding.HostPort != "" {
				s = fmt.Sprintf("%s:%d", binding.HostPort, containerPort.Num())
			} else {
				s = fmt.Sprintf("%d", containerPort.Num())
			}
			if containerPort.Proto() != network.TCP {
				s = s + "/" + string(containerPort.Proto())
			}
			result = append(result, s)
		}
	}
	return result
}

// validateAttach validates an attach target (must be stdin, stdout, or stderr).
func validateAttach(val string) (string, error) {
	normalized := strings.ToLower(val)
	switch normalized {
	case attachStdinStream, attachStdoutStream, attachStderrStream:
		return normalized, nil
	default:
		return "", fmt.Errorf("invalid attach target %q: must be stdin, stdout, or stderr", val)
	}
}

// parseRestartPolicy parses a restart policy string into a RestartPolicy.
// Valid formats: "no", "always", "unless-stopped", "on-failure", "on-failure:N"
func parseRestartPolicy(policy string) (container.RestartPolicy, error) {
	if policy == "" {
		return container.RestartPolicy{}, nil
	}

	p := container.RestartPolicy{}
	name, maxRetries, hasColon := strings.Cut(policy, ":")

	if hasColon && name == "" {
		return container.RestartPolicy{}, fmt.Errorf("invalid restart policy format: no policy provided before colon")
	}

	if maxRetries != "" {
		count, err := strconv.Atoi(maxRetries)
		if err != nil {
			return container.RestartPolicy{}, fmt.Errorf("invalid restart policy format: maximum retry count must be an integer")
		}
		p.MaximumRetryCount = count
	}

	p.Name = container.RestartPolicyMode(name)
	return p, nil
}

// readEnvFile reads an environment file and returns lines as KEY=VALUE pairs.
// Lines starting with # are comments. Blank lines are skipped.
func readEnvFile(filename string) ([]string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, scanner.Err()
}

// readLabelFile reads a label file and returns lines as KEY=VALUE pairs.
// Lines starting with # are comments. Blank lines are skipped.
func readLabelFile(filename string) ([]string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return lines, scanner.Err()
}

// filterSocketMountsForMacOS separates socket file bind mounts from regular mounts.
// On macOS with Docker Desktop, socket files don't work correctly with the SDK's
// HostConfig.Mounts API (mount.Mount struct) - they fail with "/socket_mnt" path errors.
// However, they work correctly with HostConfig.Binds (the CLI -v syntax).
//
// This function returns:
// - filteredMounts: mounts that are not socket files (or all mounts on non-macOS)
// - socketBinds: socket file mounts converted to Binds format (source:target)
func filterSocketMountsForMacOS(mounts []mount.Mount) (filteredMounts []mount.Mount, socketBinds []string) {
	// On non-macOS platforms, all mounts work fine via the Mounts API
	if runtime.GOOS != "darwin" {
		return mounts, nil
	}

	for _, m := range mounts {
		// Only bind mounts can be socket files
		if m.Type != mount.TypeBind {
			filteredMounts = append(filteredMounts, m)
			continue
		}

		// Check if the source is a socket file
		fi, err := os.Stat(m.Source)
		if err != nil {
			// Can't stat - keep in Mounts, let Docker handle the error
			filteredMounts = append(filteredMounts, m)
			continue
		}

		if fi.Mode().Type()&os.ModeSocket != 0 {
			// Socket file - convert to Binds format for macOS Docker Desktop compatibility
			bind := m.Source + ":" + m.Target
			if m.ReadOnly {
				bind += ":ro"
			}
			socketBinds = append(socketBinds, bind)
		} else {
			// Regular file/directory - keep in Mounts
			filteredMounts = append(filteredMounts, m)
		}
	}

	return filteredMounts, socketBinds
}

// CreateContainerOptions holds all inputs for CreateContainer.
type CreateContainerOptions struct {
	Client         *docker.Client
	Config         config.Config
	ProjectName    string
	Options        *ContainerCreateOptions
	Flags          *pflag.FlagSet
	Version        string
	ProjectManager func() (project.ProjectManager, error)
	// ProjectRegistry is the shared registry facade (f.ProjectRegistry) used
	// to resolve the registry-backed project root for the workspace mount
	// source and ignore-file loading.
	ProjectRegistry func() (project.Registry, error)
	HostProxy       func() hostproxy.Service
	Log             *logger.Logger
	// IOStreams is required. It is what lets the create path ask the person
	// for authorization when a host step needs elevation (the ID-mapped
	// workspace view on a rootless daemon). A nil value always means a
	// forgotten field, never a headless caller: headless runs carry a
	// non-TTY IOStreams and are filtered by CanPrompt at the point of asking.
	IOStreams   *iostreams.IOStreams
	Is256Color  bool
	IsTrueColor bool

	// harnessBundle is the container's harness identity, resolved once at
	// the top of CreateContainer from the image's harness label (registry
	// default for pre-label images). Internal — populated by
	// CreateContainer, read by the create-path steps so staging, hooks,
	// env, and the container label all agree.
	harnessBundle *bundler.Bundle
}

// CreateContainerResult holds the outputs of CreateContainer.
type CreateContainerResult struct {
	ContainerID      string
	AgentName        string
	ContainerName    string
	WorkDir          string
	HostProxyRunning bool
}

// CreateContainer is the single entry point for container creation, shared by
// run and create commands. It performs workspace setup, config initialization,
// environment resolution, Docker container creation, and post-create injection.
//
// Developer diagnostics go to zerolog. Callers own all terminal output.
// On any failure past the resource-tracking point, each error return reclaims
// the container and volumes created during the attempt; a panic does not.
// ErrUnsupportedDockerHost reports a daemon address the docker-socket feature
// (security.docker_socket) cannot mount into the agent container: a bind
// source is a filesystem path, and only the schemes in
// clawker.MountableHostSchemes carry one.
var ErrUnsupportedDockerHost = errors.New("docker daemon address cannot be bind-mounted into the container")

// validateMountableHost enforces the docker-socket feature's constraint on
// the resolved daemon address, naming the offending address and the fixes.
func validateMountableHost(dockerHost string) error {
	for _, scheme := range clawker.MountableHostSchemes {
		if !strings.HasPrefix(dockerHost, scheme) {
			continue
		}
		if path := strings.TrimPrefix(dockerHost, scheme); !filepath.IsAbs(path) {
			return fmt.Errorf(
				"%w: %q resolves to the non-absolute socket path %q "+
					"(a unix address takes three slashes, e.g. unix:///var/run/docker.sock)",
				ErrUnsupportedDockerHost, dockerHost, path)
		}
		return nil
	}
	if filepath.IsAbs(dockerHost) {
		return fmt.Errorf(
			"%w: %q carries no scheme — write it as unix://%s",
			ErrUnsupportedDockerHost, dockerHost, dockerHost)
	}
	return fmt.Errorf(
		"%w: %q is not a unix:// address; set security.docker_socket: false in clawker.yaml to stop mounting it, "+
			"or point the daemon address ($DOCKER_HOST, the docker.host setting, or the active docker context) "+
			"at a unix socket",
		ErrUnsupportedDockerHost, dockerHost)
}

func CreateContainer(ctx context.Context, opts *CreateContainerOptions) (*CreateContainerResult, error) {
	containerOpts := opts.Options
	log := opts.Log

	// A nil IOStreams is always a wiring mistake, never a headless caller:
	// non-interactive runs carry a non-TTY IOStreams and are filtered by
	// CanPrompt where authorization is actually asked for. Failing loud here
	// keeps a forgotten field from silently turning an answerable prompt
	// into an unexplained permission failure inside the container.
	if opts.IOStreams == nil {
		return nil, errors.New("creating container: no IOStreams provided")
	}

	// Entrypoint gate: the docker-socket feature bind-mounts the daemon
	// socket, which only a unix:// address can back. Checked before any
	// volume or container work so a bad address strands nothing.
	if opts.Config.SecurityConfig().DockerSocket {
		if err := validateMountableHost(opts.Config.DockerHost()); err != nil {
			return nil, err
		}
	}

	agentName := containerOpts.GetAgentName()
	if agentName == "" {
		agentName = docker.GenerateRandomName()
	}
	containerName, err := docker.ContainerName(opts.ProjectName, agentName)
	if err != nil {
		return nil, err
	}

	// Resolve the container's harness identity ONCE, from the image's
	// harness label — staging, hooks, env, egress, and the container label
	// must all agree on it regardless of what the configured default is today.
	harnessName, err := harnessForImage(ctx, opts.Client, opts.Config, opts.Options.Image, opts.Log)
	if err != nil {
		return nil, fmt.Errorf("resolving container harness identity: %w", err)
	}
	opts.harnessBundle, err = bundler.LoadHarness(opts.Config, harnessName)
	if err != nil {
		return nil, fmt.Errorf("loading harness %q: %w", harnessName, err)
	}

	ws, err := prepareWorkspace(ctx, opts, agentName)
	if err != nil {
		return nil, err
	}

	// Track resources created during this attempt so a failure past this point
	// reclaims them atomically (see createScope.reclaim). Only volumes created
	// during this call are tracked — pre-existing volumes (with user session
	// data) are never touched.
	scope := &createScope{client: opts.Client, log: log}
	trackCreatedVolumes(scope, ws.result, opts.ProjectName, agentName, opts.harnessBundle.Name)

	// On any error past this point, reclaim created resources — container first
	// (frees its volumes), then volumes. scope.containerID stays empty until the
	// container is created, so pre-create failures reclaim volumes only. The
	// reclaim is gated on the failed flag, which is set ONLY at the error returns
	// below: a panic unwinding through this function leaves failed false and does
	// NOT reclaim (the resources are left for the caller's reaper).
	failed := false
	defer func() {
		if failed {
			scope.reclaim()
		}
	}()

	// --- Step 2: Initialize config ---
	if err = initConfigVolume(ctx, opts, agentName, ws); err != nil {
		failed = true
		return nil, err
	}

	// --- Step 3: Setup environment + build Docker configs ---
	hostProxyRunning := setupHostProxy(opts.Config.SecurityConfig(), containerOpts, opts.HostProxy, log)

	cfgs, err := buildContainerConfigs(ctx, opts, agentName, ws, hostProxyRunning)
	if err != nil {
		failed = true
		return nil, err
	}

	// --- Step 4: Create the container and install per-agent bootstrap ---
	containerID, err := createAndBootstrapContainer(ctx, opts, agentName, containerName, ws, cfgs, scope)
	if err != nil {
		failed = true
		return nil, err
	}

	return &CreateContainerResult{
		ContainerID:      containerID,
		AgentName:        agentName,
		ContainerName:    containerName,
		WorkDir:          ws.wd,
		HostProxyRunning: hostProxyRunning,
	}, nil
}

// createScope tracks the Docker resources brought into existence during a
// single CreateContainer attempt so they can be reclaimed atomically when the
// attempt fails. reclaim removes the container first — which frees its volumes,
// since the Docker daemon refuses to delete an in-use volume — and only then
// the newly-created volumes. Pre-existing/reused volumes are never tracked, so
// they are never touched. This is the create-time counterpart to CP's resource
// reaper for init-time failures.
type createScope struct {
	client      *docker.Client
	log         *logger.Logger
	containerID string   // empty until the container is created
	volumes     []string // newly-created volumes only
}

// reclaim tears down the tracked resources, best-effort: a failed removal is
// logged and the remaining removals still run. Container before volumes (Docker
// refuses to delete an in-use volume). Uses a background context so a cancelled
// request context does not abort cleanup.
func (s *createScope) reclaim() {
	ctx := context.Background()
	if s.containerID != "" {
		if _, err := s.client.ContainerRemove(ctx, s.containerID, true); err != nil {
			s.log.Warn().Str("containerID", s.containerID).Err(err).
				Msg("failed to clean up container after creation failure")
		}
	}
	for _, vol := range s.volumes {
		if _, err := s.client.VolumeRemove(ctx, vol, true); err != nil {
			s.log.Warn().Str("volume", vol).Err(err).
				Msg("failed to clean up volume after creation failure")
		} else {
			s.log.Debug().Str("volume", vol).Msg("cleaned up volume after creation failure")
		}
	}
}

// resolveWorkDir determines the working directory for the container.
// When --worktree is set, it routes through ProjectManager to ensure the worktree
// is registered in the project registry (not just created at the git level).
// resolveProjectRoot resolves the registry-backed project root for the
// current working directory through the shared registry facade. The benign
// ErrNotInProject degrades to "" (callers fall back to the working
// directory); any other error is a real registry/storage failure — surfacing
// it prevents a corrupt registry from silently changing the container's
// workspace mount source.
func resolveProjectRoot(registry func() (project.Registry, error), log *logger.Logger) (string, error) {
	if registry == nil {
		return "", fmt.Errorf("project registry not available")
	}
	reg, err := registry()
	if err != nil {
		return "", fmt.Errorf("loading project registry: %w", err)
	}
	root, err := reg.CurrentRoot()
	if err != nil {
		if !errors.Is(err, project.ErrNotInProject) {
			return "", fmt.Errorf("resolving project root: %w", err)
		}
		log.Debug().Err(err).Msg("not in a registered project, falling back to working directory")
		return "", nil
	}
	return root, nil
}

// worktreeMainRoot returns the main repository root when checkout (a result
// of resolveProjectRoot) is the directory of a recorded worktree. It returns
// "" for a registered root and for an empty checkout.
func worktreeMainRoot(registry func() (project.Registry, error), checkout string) (string, error) {
	if checkout == "" {
		return "", nil
	}
	reg, err := registry()
	if err != nil {
		return "", fmt.Errorf("loading project registry: %w", err)
	}
	mainRoot, err := project.MainRoot(reg, checkout)
	if err != nil {
		return "", fmt.Errorf("resolving main project root: %w", err)
	}
	if mainRoot == checkout {
		return "", nil
	}
	return mainRoot, nil
}

func resolveWorkDir(ctx context.Context, containerOpts *ContainerCreateOptions, agentName string, projectRoot string, projectManager func() (project.ProjectManager, error), log *logger.Logger) (wd string, projectRootDir string, err error) {
	if containerOpts.Worktree != "" {
		wtSpec, err := cmdutil.ParseWorktreeFlag(containerOpts.Worktree, agentName)
		if err != nil {
			return "", "", fmt.Errorf("invalid --worktree flag: %w", err)
		}

		if projectManager == nil {
			return "", "", fmt.Errorf("cannot use --worktree: project manager not available")
		}
		pm, err := projectManager()
		if err != nil {
			return "", "", fmt.Errorf("cannot use --worktree: %w", err)
		}

		proj, err := pm.CurrentProject(ctx)
		if err != nil {
			return "", "", fmt.Errorf("cannot use --worktree: not in a registered project directory: %w", err)
		}

		// --worktree is a happy-path shortcut: always default track-on-match
		// (no --no-track surface here; use `clawker worktree add` for that).
		wd, err = proj.CreateWorktree(ctx, wtSpec.Branch, wtSpec.Base, false)
		if err != nil {
			if errors.Is(err, git.ErrBranchAlreadyCheckedOut) {
				// Branch is checked out elsewhere (the main repo or another
				// worktree); git forbids a second checkout of one branch.
				return "", "", fmt.Errorf(
					"%w\nswitch the other checkout off the branch (e.g. `git switch <other-branch>` there), "+
						"or pass `--worktree <new-branch>` to let clawker create and own a fresh branch", err)
			}
			if !errors.Is(err, project.ErrWorktreeExists) {
				return "", "", fmt.Errorf("setting up worktree %q for agent %q: %w", wtSpec.Branch, agentName, err)
			}
			// --worktree is idempotent: reuse existing healthy worktree
			state, getErr := proj.GetWorktree(ctx, wtSpec.Branch)
			if getErr != nil {
				return "", "", fmt.Errorf("worktree %q exists but cannot be retrieved: %w", wtSpec.Branch, getErr)
			}
			if state.Status != project.WorktreeHealthy {
				return "", "", fmt.Errorf("worktree %q exists but is %s; run 'clawker worktree prune' to clean up", wtSpec.Branch, state.Status)
			}
			log.Debug().Str("worktree", state.Path).Str("branch", wtSpec.Branch).Str("status", string(state.Status)).Msg("reusing existing worktree")
			wd = state.Path
		} else {
			log.Debug().Str("worktree", wd).Str("branch", wtSpec.Branch).Msg("created new worktree")
		}
		return wd, proj.RepoPath(), nil
	}

	// Non-worktree path: mount source is the registry-resolved project root
	// (already resolved by the caller; "" when not in a registered project),
	// falling back to the working directory.
	wd = projectRoot
	if wd == "" {
		wd, err = os.Getwd()
		if err != nil {
			return "", "", fmt.Errorf("failed to get working directory: %w", err)
		}
	}
	return wd, "", nil
}

// setupHostProxy starts the host proxy if enabled. Non-fatal — failures produce warnings.
func setupHostProxy(
	security config.SecurityConfig,
	containerOpts *ContainerCreateOptions,
	hostProxyFn func() hostproxy.Service,
	log *logger.Logger,
) bool {
	if !security.HostProxyEnabled() {
		log.Debug().Msg("host proxy disabled by config")
		return false
	}

	if hostProxyFn == nil {
		return false
	}

	hp := hostProxyFn()
	if hp == nil {
		return false
	}

	// The agent reaches host actions only through clawkerd's loopback relay;
	// the CP authorizes each one and calls the host proxy.
	envVar := consts.EnvHostProxy + "=" + consts.AgentHostRelayURL
	containerOpts.Env = append(containerOpts.Env, envVar)
	log.Debug().Str("env", envVar).Msg("appended host proxy env var")

	return true
}

// guardWorktreeSnapshot fails fast on the worktree + snapshot combination
// before resolveWorkDir creates a git worktree we'd only reject later.
// workspace.SetupMounts enforces the same invariant as the load-bearing guard;
// this is the fail-fast UX layer.
func guardWorktreeSnapshot(containerOpts *ContainerCreateOptions, defaultMode config.Mode) error {
	if containerOpts.Worktree == "" {
		return nil
	}
	mode, err := workspace.ResolveMode(containerOpts.Mode, defaultMode)
	if err != nil {
		return fmt.Errorf("invalid workspace mode: %w", err)
	}
	if mode == config.ModeSnapshot {
		return workspace.ErrWorktreeSnapshot
	}
	return nil
}

// trackCreatedVolumes registers the volumes newly created by SetupMounts on the
// reclaim scope so a later failure tears them down. Pre-existing volumes (with
// user session data) are never tracked. A name-resolution failure is logged and
// the volume is skipped — cleanup is best-effort and must not abort creation.
func trackCreatedVolumes(
	scope *createScope,
	wsResult *workspace.SetupMountsResult,
	projectName, agentName, harnessName string,
) {
	// track appends a resolved volume name to the reclaim scope; a
	// name-resolution failure is logged and skipped (best-effort cleanup).
	track := func(vn string, vnErr error, volName string) {
		if vnErr != nil {
			scope.log.Error().Err(vnErr).Str("volume", volName).Msg("cannot determine volume name for cleanup tracking")
			return
		}
		scope.volumes = append(scope.volumes, vn)
	}

	for volName, created := range wsResult.ConfigVolumeResult.CreatedByName {
		if !created {
			continue
		}
		vn, vnErr := docker.HarnessVolumeName(projectName, agentName, harnessName, volName)
		track(vn, vnErr, volName)
	}
	if wsResult.ConfigVolumeResult.HistoryCreated {
		vn, vnErr := docker.VolumeName(projectName, agentName, docker.VolumePurposeHistory)
		track(vn, vnErr, docker.VolumePurposeHistory)
	}
	if wsResult.ConfigVolumeResult.ClawkerCreated {
		vn, vnErr := docker.HarnessVolumeName(projectName, agentName, harnessName, docker.VolumePurposeClawker)
		track(vn, vnErr, docker.VolumePurposeClawker)
	}
	if wsResult.WorkspaceVolumeName != "" {
		scope.volumes = append(scope.volumes, wsResult.WorkspaceVolumeName)
	}
}

// agentBootstrapMaterial bundles the create-time inputs needed to mint and
// install per-agent mTLS material + the Hydra assertion. Resolved before
// ContainerCreate so any failure leaves no orphan container + volumes behind.
type agentBootstrapMaterial struct {
	caCertPath  string
	caKeyPath   string
	signingKey  *ecdsa.PrivateKey
	projectSlug auth.ProjectSlug
	agentName   auth.AgentName
}

// loadAgentBootstrapMaterial resolves CA paths, loads the signing key, and
// validates the typed (project, agent) identity. None of these depend on a
// created container, so running them first keeps create-time failures
// orphan-free.
func loadAgentBootstrapMaterial(projectName, agentName string) (agentBootstrapMaterial, error) {
	caCertPath, err := consts.AuthCACertPath()
	if err != nil {
		return agentBootstrapMaterial{}, fmt.Errorf("agent bootstrap: ca cert path: %w", err)
	}
	caKeyPath, err := consts.AuthCAKeyPath()
	if err != nil {
		return agentBootstrapMaterial{}, fmt.Errorf("agent bootstrap: ca key path: %w", err)
	}
	signingKey, err := auth.LoadSigningKey()
	if err != nil {
		return agentBootstrapMaterial{}, fmt.Errorf("agent bootstrap: load signing key: %w", err)
	}
	projectSlug, err := auth.NewProjectSlug(projectName)
	if err != nil {
		return agentBootstrapMaterial{}, fmt.Errorf("agent bootstrap: invalid project: %w", err)
	}
	agentTyped, err := auth.NewAgentName(agentName)
	if err != nil {
		return agentBootstrapMaterial{}, fmt.Errorf("agent bootstrap: invalid agent name: %w", err)
	}
	return agentBootstrapMaterial{
		caCertPath:  caCertPath,
		caKeyPath:   caKeyPath,
		signingKey:  signingKey,
		projectSlug: projectSlug,
		agentName:   agentTyped,
	}, nil
}

// injectPostInitIfConfigured injects the post-init script into the freshly
// created container when one is configured: the shared agent.post_init base
// composed with the selected harness's post_init. Last creation step; on
// failure the caller's deferred reclaim tears down the container and its
// newly-created volumes, so no orphan remains. A blank (empty or
// whitespace-only) composed post_init is equivalent to unset — skip injection
// entirely rather than deliver a no-op wrapper (post_init is create-time
// once; there is no stale content to overwrite).
func injectPostInitIfConfigured(
	ctx context.Context,
	client *docker.Client,
	containerID, harnessName string,
	cfg config.Config,
	log *logger.Logger,
) error {
	script := cfg.PostInitFor(harnessName)
	if script == "" {
		log.Debug().Msg("no post_init script configured; skipping injection")
		return nil
	}
	if err := InjectPostInitScript(ctx, InjectPostInitOpts{
		ContainerID:     containerID,
		Script:          script,
		Shell:           "",
		Cfg:             cfg,
		CopyToContainer: NewCopyToContainerFn(client),
		Log:             log,
	}); err != nil {
		return fmt.Errorf("inject post-init script: %w", err)
	}
	return nil
}

// workspaceSetup bundles the resolved workspace inputs needed downstream of
// SetupMounts: the mounts result, the host working directory, and the resolved
// project root directory.
type workspaceSetup struct {
	result         *workspace.SetupMountsResult
	wd             string
	projectRootDir string
}

// prepareWorkspace resolves the project root, fails fast on the
// worktree + snapshot combination, resolves the host work directory, and sets
// up the workspace mounts (volumes, bind, config volume).
func prepareWorkspace(ctx context.Context, opts *CreateContainerOptions, agentName string) (*workspaceSetup, error) {
	containerOpts := opts.Options
	log := opts.Log

	projectRoot, err := resolveProjectRoot(opts.ProjectRegistry, log)
	if err != nil {
		return nil, err
	}

	if err = guardWorktreeSnapshot(containerOpts, opts.Config.WorkspaceDefaultMode()); err != nil {
		return nil, err
	}

	wd, projectRootDir, err := resolveWorkDir(ctx, containerOpts, agentName, projectRoot, opts.ProjectManager, log)
	if err != nil {
		return nil, err
	}

	// A command in a recorded worktree, without --worktree, uses that
	// worktree as the workspace. It gets the same mounts as a --worktree
	// container: in bind mode the main .git directory is mounted, so Git
	// works. In snapshot mode the worktree is copied without that mount,
	// because a bind of the host repository defeats the snapshot isolation.
	mainRoot, err := worktreeMainRoot(opts.ProjectRegistry, projectRoot)
	if err != nil {
		return nil, err
	}
	if projectRootDir == "" && mainRoot != "" {
		mode, modeErr := workspace.ResolveMode(containerOpts.Mode, opts.Config.WorkspaceDefaultMode())
		if modeErr != nil {
			return nil, fmt.Errorf("invalid workspace mode: %w", modeErr)
		}
		if mode == config.ModeBind {
			projectRootDir = mainRoot
		}
	}

	// The ignore file is at the main project root, also for a worktree; an
	// empty root (no registered project) means no ignore patterns.
	var ignoreFile string
	switch {
	case mainRoot != "":
		ignoreFile = filepath.Join(mainRoot, consts.IgnoreFile)
	case projectRoot != "":
		ignoreFile = filepath.Join(projectRoot, consts.IgnoreFile)
	}

	// The staging manifest drives the config-volume target and host-state
	// binds; the same bundle feeds config-volume init downstream.
	bundle := opts.harnessBundle

	wsResult, err := workspace.SetupMounts(ctx, opts.Client, workspace.SetupMountsConfig{
		ModeOverride:   containerOpts.Mode,
		Cfg:            opts.Config,
		ProjectName:    opts.ProjectName,
		AgentName:      agentName,
		WorkDir:        wd,
		ProjectRootDir: projectRootDir,
		ContainerPath:  wd, // Mount at host absolute path for harness session /resume compatibility
		IgnoreFile:     ignoreFile,
		Harness:        bundle.Manifest.Staging,
		HarnessName:    bundle.Name,
		HarnessVolumes: bundle.Manifest.Volumes,
		HarnessConfig:  opts.Config.HarnessConfigFor(bundle.Name),
		Log:            log,
	})
	if err != nil {
		return nil, fmt.Errorf("setting up workspace mounts: %w", err)
	}

	return &workspaceSetup{result: wsResult, wd: wd, projectRootDir: projectRootDir}, nil
}

// initConfigVolume seeds host harness state into the freshly created
// harness volumes. Pre-existing volumes (user session data) are never
// re-seeded — InitContainerConfig no-ops when nothing is fresh.
func initConfigVolume(ctx context.Context, opts *CreateContainerOptions, agentName string, ws *workspaceSetup) error {
	bundle := opts.harnessBundle
	if err := InitContainerConfig(ctx, InitConfigOpts{
		ProjectName:      opts.ProjectName,
		AgentName:        agentName,
		HarnessName:      bundle.Name,
		ContainerWorkDir: ws.result.ContainerPath,
		Harness:          opts.Config.HarnessConfigFor(bundle.Name),
		Staging:          bundle.Manifest.Staging,
		Volumes:          bundle.Manifest.Volumes,
		FreshVolumes:     ws.result.ConfigVolumeResult.CreatedByName,
		HostProjectRoot:  ws.projectRootDir,
		CopyToVolume:     opts.Client.CopyToVolume,
		Log:              opts.Log,
	}); err != nil {
		return fmt.Errorf("container init: %w", err)
	}
	return nil
}

// harnessForImage derives the container's harness identity from the image's
// harness label — the image IS the built harness, so create composes against
// what the image contains, not whatever build.harness says today (that
// stability is what keeps recreation on the same volume namespace).
//
// Fallback to the configured default happens in exactly two benign cases,
// each logged with its reason: the image carries no harness label (legacy
// image built before harness labels; the base image deliberately carries
// none), or the image is not found / not clawker-managed (whail's
// label-scoped inspect cannot see external images). Any other inspect
// failure surfaces — a daemon error must not silently resolve to a harness
// the image may not contain.
func harnessForImage(
	ctx context.Context,
	client *docker.Client,
	cfg config.Config,
	imageRef string,
	log *logger.Logger,
) (string, error) {
	if log == nil {
		log = logger.Nop()
	}
	reason := "image carries no harness label"
	inspect, err := client.ImageInspect(ctx, imageRef)
	switch {
	case err == nil:
		if inspect.Config != nil {
			if name := inspect.Config.Labels[consts.LabelHarness]; name != "" {
				return name, nil
			}
		}
	case docker.IsNotFound(err):
		reason = "image not found or not clawker-managed"
	default:
		return "", fmt.Errorf("resolving harness identity: inspect image %s: %w", imageRef, err)
	}
	name, resolveErr := bundler.ResolveHarnessName(cfg, "")
	if resolveErr != nil {
		return "", fmt.Errorf(
			"image %s carries no harness label and default resolution failed: %w", imageRef, resolveErr)
	}
	log.Warn().
		Str("image", imageRef).
		Str("harness", name).
		Str("reason", reason).
		Msg("falling back to the configured default harness")
	return name, nil
}

// containerConfigs bundles the three Docker create configs produced by
// buildContainerConfigs.
type containerConfigs struct {
	container *container.Config
	host      *container.HostConfig
	network   *network.NetworkingConfig
	// idmapRoots are the workspace roots whose binds were repointed through
	// ID-mapped views (rootless daemons only; empty otherwise). Stamped as
	// a label so every later start can re-establish the views.
	idmapRoots []string
	// hostProxy and gitHTTPS are the host-action grants, stamped as labels
	// for the CP to authorize the AgentService host actions.
	hostProxy bool
	gitHTTPS  bool
}

// buildContainerConfigs assembles the git-credential mounts and create-time
// env, validates flags, and builds the Docker container/host/networking
// configs (including the DNS and working-directory defaults). It mutates
// opts.Options.Env with the resolved git + runtime env.
func buildContainerConfigs(ctx context.Context, opts *CreateContainerOptions, agentName string, ws *workspaceSetup, hostProxyRunning bool) (*containerConfigs, error) {
	containerOpts := opts.Options
	security := opts.Config.SecurityConfig()
	log := opts.Log

	workspaceMounts := ws.result.Mounts

	gitSetup := workspace.SetupGitCredentials(security.GitCredentials, hostProxyRunning, log)
	workspaceMounts = append(workspaceMounts, gitSetup.Mounts...)
	containerOpts.Env = append(containerOpts.Env, gitSetup.Env...)

	runtimeEnv, envWarnings, err := buildCreateTimeEnv(ctx, opts, containerOpts, agentName, ws.wd, ws.projectRootDir, log)
	if err != nil {
		return nil, err
	}
	containerOpts.Env = append(containerOpts.Env, runtimeEnv...)
	for _, w := range envWarnings {
		log.Warn().Msg(w)
	}

	if err = containerOpts.ValidateFlags(); err != nil {
		return nil, fmt.Errorf("validating container flags: %w", err)
	}

	containerConfig, hostConfig, networkConfig, err := containerOpts.BuildConfigs(
		opts.Flags, workspaceMounts, security)
	if err != nil {
		return nil, fmt.Errorf("invalid configuration: %w", err)
	}

	// Every host bind this container will ever have now exists on hostConfig
	// — the workspace, the harness's, the user's own -v flags — because
	// Docker fixes mounts at create. That makes this the one place that can
	// make them all usable on a rootless daemon.
	idmapRoots, err := ensureIDMappedWorkspace(ctx, opts.Client, hostConfig,
		[]string{ws.wd, ws.projectRootDir}, opts.IOStreams, log)
	if err != nil {
		return nil, err
	}

	// Set Cloudflare malware-blocking DNS as Docker's external forwarders.
	// Docker's internal DNS (127.0.0.11) remains the container's nameserver and
	// handles internal name resolution (container names, host.docker.internal).
	// When the firewall is enabled, eBPF redirects port 53 to CoreDNS and
	// denies every other port on 127.0.0.11;
	// when disabled, 127.0.0.11 forwards to these upstreams.
	if len(hostConfig.DNS) == 0 {
		hostConfig.DNS = []netip.Addr{
			netip.MustParseAddr("1.1.1.2"),
			netip.MustParseAddr("1.0.0.2"),
		}
	}

	// Set container WorkingDir to match the workspace mount target unless
	// the user explicitly provided --workdir.
	if containerConfig.WorkingDir == "" {
		containerConfig.WorkingDir = ws.result.ContainerPath
	}

	return &containerConfigs{
		container:  containerConfig,
		host:       hostConfig,
		network:    networkConfig,
		idmapRoots: idmapRoots,
		hostProxy:  hostProxyRunning,
		gitHTTPS:   security.GitCredentials.GitHTTPSEnabled(hostProxyRunning),
	}, nil
}

// finalizeCreatedContainer performs the post-create steps that depend on the
// container ID: minting + installing the per-agent mTLS material and Hydra
// assertion, then injecting the post-init script. On any failure the caller's
// deferred reclaim tears down the container and its newly-created volumes.
//
// The agentregistry row is NOT written from the host — CP is the sole sqlite
// writer and captures the thumbprint at Register handler entry from the live
// mTLS peer. The container ID is embedded as a URI SAN in the leaf cert so CP
// can read the binding without a CLI-pre-staged row.
func finalizeCreatedContainer(ctx context.Context, opts *CreateContainerOptions, containerID string, material agentBootstrapMaterial) error {
	client := opts.Client
	bootstrapOpts := InstallAgentBootstrapOptions{
		Project:            material.projectSlug,
		Agent:              material.agentName,
		ContainerID:        containerID,
		HydraTokenAudience: hydraTokenAudienceFromPort(opts.Config.ControlPlaneSettings().HydraPublicPort),
		CopyToContainer:    NewCopyToContainerFn(client),
		Logger:             opts.Log,
	}
	if err := InstallAgentBootstrapMaterial(ctx, material.caCertPath, material.caKeyPath, material.signingKey, bootstrapOpts); err != nil {
		return fmt.Errorf("agent bootstrap: %w", err)
	}

	return injectPostInitIfConfigured(
		ctx, client, containerID, opts.harnessBundle.Name, opts.Config, opts.Log)
}

// createAndBootstrapContainer resolves the agent bootstrap material, creates the
// Docker container, registers it on the reclaim scope, and installs the
// post-create bootstrap material + post-init script. Returns the created
// container ID.
//
// Bootstrap material is resolved BEFORE ContainerCreate so any failure there
// (path resolution, key load, user-input validation via NewProjectSlug /
// NewAgentName) leaves no orphan container + volumes behind.
func createAndBootstrapContainer(ctx context.Context, opts *CreateContainerOptions, agentName, containerName string, ws *workspaceSetup, cfgs *containerConfigs, scope *createScope) (string, error) {
	client := opts.Client

	material, err := loadAgentBootstrapMaterial(opts.ProjectName, agentName)
	if err != nil {
		return "", err
	}

	extraLabels := client.ContainerLabels(opts.ProjectName, agentName, opts.Version, opts.Options.Image, ws.wd)

	// Stamp the harness identity onto the container — the runtime join key
	// start-time consumers (pre_run composition, egress refresh) read back
	// instead of re-resolving the configured default.
	extraLabels[consts.LabelHarness] = opts.harnessBundle.Name

	// Stamp the host-action grants. The CP authorizes AgentService host
	// actions from these labels; it cannot read the project config.
	extraLabels[consts.LabelHostProxy] = strconv.FormatBool(cfgs.hostProxy)
	extraLabels[consts.LabelGitHTTPS] = strconv.FormatBool(cfgs.gitHTTPS)

	// Stamp the ID-mapped workspace roots so every start can re-establish
	// the views before Docker resolves the bind sources (they die at
	// reboot). Marshaling []string cannot fail; absent on rootful daemons.
	if len(cfgs.idmapRoots) > 0 {
		rootsJSON, jsonErr := json.Marshal(cfgs.idmapRoots)
		if jsonErr != nil {
			return "", fmt.Errorf("encoding the ID-mapped workspace roots: %w", jsonErr)
		}
		extraLabels[consts.LabelIDMapRoots] = string(rootsJSON)
	}

	resp, err := client.ContainerCreate(ctx, docker.ContainerCreateOptions{
		Config:           cfgs.container,
		HostConfig:       cfgs.host,
		NetworkingConfig: cfgs.network,
		Name:             containerName,
		ExtraLabels:      docker.Labels{extraLabels},
		EnsureNetwork: &docker.EnsureNetworkOptions{
			Name: opts.Config.ClawkerNetwork(),
		},
	})
	if err != nil {
		return "", fmt.Errorf("creating container: %w", err)
	}

	// Container created — register it for reclaim so any failure past this point
	// tears down the container before its volumes.
	scope.containerID = resp.ID

	if err := finalizeCreatedContainer(ctx, opts, resp.ID, material); err != nil {
		return "", err
	}
	return resp.ID, nil
}

// buildCreateTimeEnv constructs container runtime environment variables.
// projectRootDir is the main repo root when the workspace is a git worktree
// (empty otherwise) — the same signal workspace.SetupMounts keys the .git
// mount on. Returns env vars, warnings (e.g. unset from_env vars), and error.
func buildCreateTimeEnv(
	ctx context.Context,
	opts *CreateContainerOptions,
	containerOpts *ContainerCreateOptions,
	agentName, wd, projectRootDir string,
	log *logger.Logger,
) ([]string, []string, error) {
	workspaceMode := containerOpts.Mode
	if workspaceMode == "" {
		workspaceMode = string(opts.Config.WorkspaceDefaultMode())
	}

	agentCfg := opts.Config.AgentConfig()
	harnessName := opts.harnessBundle.Name
	agentEnv, warnings, err := ResolveAgentEnv(
		agentCfg, opts.Config.HarnessConfigFor(harnessName), harnessName, wd, log)
	if err != nil {
		return nil, nil, fmt.Errorf("resolving agent environment: %w", err)
	}

	monitoringActive := opts.Client.IsMonitoringActive(ctx)
	log.Debug().Bool("monitoring_active", monitoringActive).Msg("telemetry state")

	cpSettings := opts.Config.ControlPlaneSettings()
	// Clawkerd agent endpoints — populated UNCONDITIONALLY (NOT gated on
	// firewall). CP, the clawker network, and Hydra are core infrastructure and
	// always run when an agent container is starting; the firewall is one
	// optional CP-hosted feature. See the "CP ≠ firewall" callout in
	// project-root CLAUDE.md.
	envOpts := docker.RuntimeEnvOpts{
		Version:           opts.Version,
		Project:           opts.ProjectName,
		Agent:             agentName,
		WorkspaceMode:     workspaceMode,
		WorkspaceSource:   wd,
		Worktree:          projectRootDir != "",
		Editor:            agentCfg.Editor,
		Visual:            agentCfg.Visual,
		Is256Color:        opts.Is256Color,
		TrueColor:         opts.IsTrueColor,
		AgentEnv:          agentEnv,
		MonitoringActive:  monitoringActive,
		ClawkerdAgentAddr: net.JoinHostPort(consts.ContainerCP, strconv.Itoa(cpSettings.AgentPort)),
		ClawkerdHydraURL: "https://" + net.JoinHostPort(
			consts.ContainerCP, strconv.Itoa(cpSettings.HydraPublicPort),
		),
	}
	applyConditionalRuntimeEnv(opts.Config, cpSettings, &envOpts)

	result, err := docker.RuntimeEnv(envOpts)
	if err != nil {
		return nil, nil, fmt.Errorf("building container runtime env: %w", err)
	}
	return result, warnings, nil
}

// applyConditionalRuntimeEnv folds the runtime-env inputs that only apply when
// the project opts into them: the firewall's readiness URL, git-credential
// forwarding, and build-instruction env. Everything unconditional is set by
// buildCreateTimeEnv itself.
func applyConditionalRuntimeEnv(
	cfg config.Config,
	cpSettings config.ControlPlaneSettings,
	envOpts *docker.RuntimeEnvOpts,
) {
	// Firewall: set the enabled flag (eBPF programs attached post-start via
	// BootstrapServicesPostStart) + the CP /healthz URL the entrypoint polls
	// before running CMD. Both containers share the clawker network, so Docker
	// DNS resolves ContainerCP.
	if cfg.FirewallEnabled() {
		envOpts.FirewallEnabled = true
		envOpts.CPHealthzURL = "http://" + net.JoinHostPort(
			consts.ContainerCP,
			strconv.Itoa(cpSettings.HealthPort),
		) + "/healthz"
	}

	if gitCreds := cfg.SecurityConfig().GitCredentials; gitCreds != nil {
		envOpts.GPGForwardingEnabled = gitCreds.GPGEnabled()
		envOpts.SSHForwardingEnabled = gitCreds.GitSSHEnabled()
	}
	if instructions := cfg.BuildConfig().Instructions; instructions != nil {
		envOpts.InstructionEnv = instructions.Env
	}
}
