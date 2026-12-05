package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// The network helpers that give a bubblewrap sandbox the network, by
// preference. Each gives the sandbox's own network namespace a user-mode
// network stack: the program reaches the internet, never the host's
// loopback (its local daemons) nor its abstract unix sockets.
const (
	Pasta       = "pasta"
	Slirp4netns = "slirp4netns"
)

// shellPath runs the network script: POSIX's, never looked up in PATH.
const shellPath = "/bin/sh"

// upstreamResolvers is systemd-resolved's list of the real DNS servers: its
// stub (127.0.0.53, what /etc/resolv.conf usually names) is on the host's
// loopback, out of the sandbox's reach.
const upstreamResolvers = "/run/systemd/resolve/resolv.conf"

// networkScript starts bubblewrap, which keeps its network namespace
// unshared, connects the helper to that namespace, then lets the program
// start. Arguments: the helper's name and path, bubblewrap's path, then
// bubblewrap's arguments. bubblewrap writes its child's pid on --info-fd
// and waits on --block-fd before running the program; pasta returns once
// the namespace is configured and quits when it is gone; slirp4netns
// writes on --ready-fd and is stopped when the sandbox ends. Nothing of the
// call is ever part of the script's text. Exit 125: the network could not
// be given.
const networkScript = `helper=$1 helper_path=$2 bubblewrap=$3
shift 3
control=$(mktemp -d /tmp/kleia-network.XXXXXX) || exit 125
trap 'rm -rf "$control"' EXIT
mkfifo "$control/info" "$control/block" "$control/ready" || exit 125
exec 9<&0
"$bubblewrap" --info-fd 3 --block-fd 4 "$@" 3>"$control/info" 4<"$control/block" 0<&9 9<&- &
sandbox=$!
exec 9<&- 3<"$control/info" 4>"$control/block"
fail() { kill "$sandbox" ${network:+"$network"} 2>/dev/null; exit 125; }
pid=
while IFS= read -r line <&3; do
	case $line in *child-pid*) pid=$(printf '%s' "$line" | tr -cd 0-9); break ;; esac
done
exec 3<&-
[ -n "$pid" ] || fail
case $helper in
pasta)
	"$helper_path" --config-net --quiet -t none -u none -T none -U none --no-map-gw "$pid" </dev/null >/dev/null 2>&1 || fail ;;
*)
	"$helper_path" --configure --mtu=65520 --disable-host-loopback --ready-fd=5 "$pid" tap0 5>"$control/ready" </dev/null >/dev/null 2>&1 &
	network=$!
	[ "$(head -c 1 "$control/ready")" = 1 ] || fail ;;
esac
printf go >&4
exec 4>&-
wait "$sandbox"
status=$?
[ -z "${network:-}" ] || kill "$network" 2>/dev/null
exit "$status"
`

// linux runs the program under bubblewrap.
type linux struct{ locator ports.BinaryLocator }

func (linux *linux) Name() string { return Bubblewrap }

func (linux *linux) Available() bool {
	_, err := linux.locator.Locate("bwrap")
	return err == nil
}

func (linux *linux) Wrap(request ports.ProcessRequest, policy ports.SandboxPolicy) (ports.ProcessRequest, error) {
	bubblewrap, err := linux.locator.Locate("bwrap")
	if err != nil {
		return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w: %w", ports.ErrSandboxUnavailable, err)
	}
	arguments := append(BwrapArgs(policy, request.Dir), append([]string{"--", request.Path}, request.Args...)...)
	wrapped := request
	if !policy.Network {
		wrapped.Path, wrapped.Args = bubblewrap, arguments
		return wrapped, nil
	}
	for _, helper := range []string{Pasta, Slirp4netns} {
		if path, err := linux.locator.Locate(helper); err == nil {
			wrapped.Path = shellPath
			wrapped.Args = append([]string{"-c", networkScript, "kleia-sandbox", helper, path, bubblewrap}, arguments...)
			return wrapped, nil
		}
	}
	return ports.ProcessRequest{}, fmt.Errorf("sandbox: %w", ports.ErrSandboxNoNetwork)
}

// BwrapArgs are bubblewrap's options for a policy. Every namespace is
// unshared, the network's included: with the network on, a helper connects
// that namespace (Wrap). The order matters: a later mount covers an
// earlier one, so the empty file systems come first, then the writable
// folders, then the persistence paths read only over them, then the
// protected zones and the credential stores hidden over everything.
//
// bubblewrap mounts, it matches no pattern: a persistence path that does
// not exist yet can be created, and GitPattern is not enforced.
func BwrapArgs(policy ports.SandboxPolicy, directory string) []string {
	arguments := []string{
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--unshare-all", "--die-with-parent", "--new-session",
		"--tmpfs", "/tmp",
		// The daemons' sockets: Docker's, the session bus, the keyring's.
		"--tmpfs", "/run",
	}
	if info, err := os.Lstat("/var/run"); err == nil && info.IsDir() {
		arguments = append(arguments, "--tmpfs", "/var/run") // a symlink to /run is covered already
	}
	if runtimeDirectory := os.Getenv("XDG_RUNTIME_DIR"); runtimeDirectory != "" && !strings.HasPrefix(runtimeDirectory, "/run/") {
		arguments = append(arguments, "--tmpfs", runtimeDirectory)
	}
	if policy.Network {
		arguments = append(arguments, resolverArgs()...)
	}
	if policy.Temp != "" {
		arguments = append(arguments, "--bind", policy.Temp, policy.Temp)
	}
	for _, writable := range policy.Writable {
		arguments = append(arguments, "--bind", writable, writable)
	}
	home := homeOf(policy)
	for _, persistent := range underHome(home, PersistencePaths) {
		if _, err := os.Lstat(persistent); err == nil {
			arguments = append(arguments, "--ro-bind-try", persistent, persistent)
		}
	}
	for _, hidden := range append(append([]string{}, policy.Hidden...), underHome(home, CredentialPaths)...) {
		info, err := os.Stat(hidden)
		switch {
		case err != nil:
		case info.IsDir():
			arguments = append(arguments, "--tmpfs", hidden)
		default:
			arguments = append(arguments, "--ro-bind", "/dev/null", hidden)
		}
	}
	if directory != "" {
		arguments = append(arguments, "--chdir", directory)
	}
	return arguments
}

// resolverArgs give the resolver's configuration back, read only: it often
// lives under /run, which is emptied. systemd-resolved's stub is on the
// host's loopback: the sandbox gets the upstream servers instead.
func resolverArgs() []string {
	configuration := "/etc/resolv.conf"
	if resolved, err := filepath.EvalSymlinks(configuration); err == nil {
		configuration = resolved
	}
	source := configuration
	if _, err := os.Stat(upstreamResolvers); err == nil {
		source = upstreamResolvers
	}
	if source == "/etc/resolv.conf" {
		return nil // on the read-only root already
	}
	return []string{"--ro-bind-try", source, configuration}
}
