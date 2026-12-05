#!/usr/bin/env bash
# Sets up the Kleia toolkit on a VM of its own, with or without an NVIDIA
# GPU (ADR 0093, 0094): Docker, the NVIDIA driver and Container Toolkit
# when the VM uses its GPU, then compose.yaml + compose.vm.yaml
# (+ compose.gpu.yaml, + compose.vector.yaml) in /opt/kleia-toolkit,
# served by Caddy over https:// on the domain. Behind a NAT that maps other
# public ports to 80 and 443, Caddy gets its certificate through the DNS
# provider's API instead (compose.dns.yaml, ADR 0095).
#
# Run as root on Ubuntu 22.04 or 24.04, from a checkout of the repository:
#
#   sudo deploy/toolkit/setup.sh
#
# Every setting comes from its option, else the environment, else
# /opt/kleia-toolkit/.env, else a question (in a terminal) or its default;
# the value kept is saved into .env, so the next run asks nothing.
#
# Idempotent: a run with the same settings changes nothing (no container
# recreated or restarted, no file rewritten, Docker and ufw untouched),
# whenever it runs, even after an interrupted run. A changed setting
# changes only what it governs. --update pulls newer images. If the NVIDIA
# driver needs a reboot, the script reboots and finishes by itself.
set -euo pipefail

readonly install_dir="${KLEIA_TOOLKIT_DIR:-/opt/kleia-toolkit}"
readonly env_file="$install_dir/.env"
readonly lock_file="/run/lock/kleia-toolkit-setup.lock"
readonly resume_unit="kleia-toolkit-setup.service"
readonly minimum_driver=550
readonly default_image="easycraft/kleia-gateway:latest"
readonly default_transcription_model="deepdml/faster-whisper-large-v3-turbo-ct2"
# Where the script checks that the gateway answers (a test may point it
# elsewhere when the script runs in a container).
readonly health_url="${KLEIA_TOOLKIT_HEALTH_URL:-http://127.0.0.1:8765/}"
# Where the script reaches Caddy to check the domain's certificate, by the
# domain's name (the same: a test may point it elsewhere).
readonly caddy_address="${KLEIA_TOOLKIT_CADDY_ADDRESS:-127.0.0.1:443}"
# How long the first certificate may take (Let's Encrypt answers in a few
# seconds; a failed challenge in about 30).
readonly certificate_timeout=180
# Through DNS, Caddy waits for the TXT record to propagate first.
readonly dns_certificate_timeout=420
# How long every upstream may take to answer /health once the stack is up
# (docling and speaches load their models at start).
readonly upstreams_timeout=300

# The Caddy module of the DNS providers whose module is not
# github.com/caddy-dns/<provider>, or is pinned here (ADR 0095). Any other
# provider takes github.com/caddy-dns/<provider> at its latest version,
# unless --dns-module names one.
declare -A dns_modules=(
	[cloudflare]="github.com/caddy-dns/cloudflare@v0.2.4"
	[hostinger]="github.com/sbrunk/caddy-dns-hostinger@v0.1.3"
)

script_path="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
repository_root="$(cd "$(dirname "$script_path")/../.." && pwd)"
readonly script_path repository_root

export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a

usage() {
	cat <<'EOF'
Usage: setup.sh [options]

Each setting not given is read from the environment, then from
/opt/kleia-toolkit/.env; failing that the script asks for it (in a
terminal) or takes its default. The value kept is saved into .env.

  --domain NAME             the toolkit's domain, an A record to this VM
                            (KLEIA_TOOLKIT_DOMAIN, required)
  --public-port N           the public port Kleia connects to, when the cloud
                            maps another port than 443 to the VM's 443
                            (KLEIA_TOOLKIT_PUBLIC_PORT, default 443); other
                            than 443, a DNS provider is required
  --dns-provider NAME       get the certificate through this DNS provider's
                            API (DNS-01), not over ports 80 and 443: e.g.
                            hostinger, cloudflare, or any caddy-dns module
                            that takes a single API token
                            (KLEIA_TOOLKIT_DNS_PROVIDER, default none)
  --dns-token TOKEN         the DNS provider's API token, with the right to
                            edit the domain's zone (KLEIA_TOOLKIT_DNS_TOKEN)
  --dns-module MODULE       the provider's Caddy module, path@version
                            (KLEIA_TOOLKIT_DNS_MODULE, default: pinned for
                            hostinger and cloudflare, else
                            github.com/caddy-dns/NAME)
  --image IMAGE             the gateway image (KLEIA_TOOLKIT_GATEWAY_IMAGE,
                            default easycraft/kleia-gateway:latest)
  --docling-replicas N      docling-serve containers (KLEIA_TOOLKIT_DOCLING_REPLICAS,
                            default 1)
  --transcription-model M   the faster-whisper model (KLEIA_TOOLKIT_TRANSCRIPTION_MODEL)
  --mtu N|auto              the containers' network MTU (KLEIA_TOOLKIT_MTU,
                            default auto: detected on every run, at most 1500)
  --gpu | --no-gpu          use the NVIDIA GPU or not (KLEIA_TOOLKIT_GPU=on|off,
                            default on when the VM has one)
  --firewall | --no-firewall
                            let the script manage ufw or not
                            (KLEIA_TOOLKIT_FIREWALL=on|off, default on)
  --logs TYPE               forward the logs with Vector: none, http, loki or
                            datadog (KLEIA_TOOLKIT_LOGS, default none)
  --logs-url URL            http and loki: the endpoint (KLEIA_TOOLKIT_LOGS_URL)
  --logs-user USER          loki: the basic-auth user (KLEIA_TOOLKIT_LOGS_USER)
  --logs-token TOKEN        http: bearer token; loki: password; datadog: API key
                            (KLEIA_TOOLKIT_LOGS_TOKEN)
  --logs-site SITE          datadog: the site (KLEIA_TOOLKIT_LOGS_SITE,
                            default datadoghq.com)
  --update                  pull newer images (the gateway's :latest included),
                            and rebuild Caddy with its DNS module
  --non-interactive         never ask: defaults, or fail on a required setting
  -h, --help                this help
EOF
}

log() { printf '\033[1m==> %s\033[0m\n' "$*"; }
fail() {
	printf 'setup.sh: %s\n' "$*" >&2
	exit 1
}

# --- Files written only when their content changes --------------------------

pending_temporary=""
trap 'rm -f "$pending_temporary"' EXIT

# write_if_changed DESTINATION MODE: writes stdin to DESTINATION, atomically,
# only if it differs.
write_if_changed() {
	local destination=$1 mode=$2
	mkdir -p "$(dirname "$destination")"
	pending_temporary="$(mktemp "$destination.XXXXXX")"
	cat >"$pending_temporary"
	chmod "$mode" "$pending_temporary"
	if cmp -s "$pending_temporary" "$destination"; then
		rm -f "$pending_temporary"
	else
		mv "$pending_temporary" "$destination"
	fi
	pending_temporary=""
}

# install_if_changed SOURCE DESTINATION MODE
install_if_changed() {
	write_if_changed "$2" "$3" <"$1"
}

# --- .env --------------------------------------------------------------------

# env_get KEY: the value of KEY in .env, empty if absent.
env_get() {
	[ -f "$env_file" ] || return 0
	sed -n "s/^$1=//p" "$env_file" | tail -n 1
}

# env_set KEY VALUE: KEY's line in .env, in place; no write if it holds VALUE.
env_set() {
	local key=$1 value=$2
	[[ "$value" != *$'\n'* ]] || fail "$key cannot hold a newline"
	{
		if [ -f "$env_file" ]; then
			KEY="$key" LINE="$key=$value" awk '
				index($0, ENVIRON["KEY"] "=") == 1 { if (!done) print ENVIRON["LINE"]; done = 1; next }
				{ print }
				END { if (!done) print ENVIRON["LINE"] }' "$env_file"
		else
			printf '%s=%s\n' "$key" "$value"
		fi
	} | write_if_changed "$env_file" 600
}

env_unset() {
	[ -f "$env_file" ] || return 0
	{ grep -v "^$1=" "$env_file" || true; } | write_if_changed "$env_file" 600
}

# --- Settings: option, environment, .env, question or default ----------------

declare -A options=()
declare -A settings=()
update=false
non_interactive=false

# defined_value KEY: prints KEY's value from the options, the environment or
# .env, and fails if none defines it (an empty value is defined).
defined_value() {
	local key=$1
	if [ -n "${options[$key]+set}" ]; then
		printf '%s' "${options[$key]}"
	elif [ -n "${!key+set}" ]; then
		printf '%s' "${!key}"
	elif [ -f "$env_file" ] && grep -q "^$key=" "$env_file"; then
		env_get "$key"
	else
		return 1
	fi
}

interactive() { [ "$non_interactive" = false ] && [ -t 0 ]; }

# ask KEY QUESTION DEFAULT [MODE [PATTERN]]: settles KEY and saves it.
# MODE: plain, required, secret or secret-required. PATTERN: an extended
# regular expression the value must match.
ask() {
	local key=$1 question=$2 default=$3 mode=${4:-plain} pattern=${5:-}
	local value
	if value="$(defined_value "$key")"; then
		:
	elif interactive; then
		while :; do
			if [[ "$mode" == secret* ]]; then
				read -rsp "$question${default:+ [$default]}: " value
				printf '\n' >&2
			else
				read -rp "$question${default:+ [$default]}: " value
			fi
			value="${value:-$default}"
			if [ -z "$value" ] && [[ "$mode" == *required ]]; then
				printf 'A value is required.\n' >&2
			elif [ -n "$pattern" ] && [ -n "$value" ] && ! [[ "$value" =~ $pattern ]]; then
				printf 'Not a valid value.\n' >&2
			else
				break
			fi
		done
	else
		value="$default"
	fi
	if [ -z "$value" ] && [[ "$mode" == *required ]]; then
		fail "$key is required: pass its option, export it, or run in a terminal to be asked"
	fi
	if [ -n "$pattern" ] && [ -n "$value" ] && ! [[ "$value" =~ $pattern ]]; then
		fail "$key: invalid value '$value'"
	fi
	settings[$key]=$value
	env_set "$key" "$value"
}

# yes_no QUESTION DEFAULT(on|off): asks, and succeeds on yes.
yes_no() {
	local question=$1 default=$2 answer hint="[y/N]"
	[ "$default" = on ] && hint="[Y/n]"
	while :; do
		read -rp "$question $hint " answer
		case "${answer:-$default}" in
		y | Y | yes | on) return 0 ;;
		n | N | no | off) return 1 ;;
		esac
	done
}

# ask_switch KEY QUESTION DEFAULT(on|off) [--no-question]: an on|off setting.
ask_switch() {
	local key=$1 question=$2 default=$3 value
	if value="$(defined_value "$key")"; then
		:
	elif interactive && [ "${4:-}" != --no-question ]; then
		if yes_no "$question" "$default"; then value=on; else value=off; fi
	else
		value=$default
	fi
	[[ "$value" =~ ^(on|off)$ ]] || fail "$key must be on or off (got '$value')"
	settings[$key]=$value
	env_set "$key" "$value"
}

nvidia_present() { grep -qs '^0x10de$' /sys/bus/pci/devices/*/vendor; }

# --- Network MTU --------------------------------------------------------------

# A container network above the path's MTU loses its full-size packets
# silently (an overlay such as Calico's IPIP, a tunnel, a cloud's VXLAN):
# small requests pass, large downloads hang.
readonly mtu_probe_target=1.1.1.1

# mtu_fits SIZE: an unfragmented SIZE-byte IP packet reaches the probe
# target and back (one reply out of two is enough).
mtu_fits() {
	ping -c 2 -i 0.2 -W 2 -M "do" -s "$(($1 - 28))" "$mtu_probe_target" >/dev/null 2>&1
}

# probe_path_mtu UPPER: the largest MTU from 1280 to UPPER that gets
# through, by halving; nothing when ICMP does not come back at all.
probe_path_mtu() {
	local upper=$1 low=1280 high middle
	command -v ping >/dev/null 2>&1 || return 0
	mtu_fits "$low" || return 0
	if mtu_fits "$upper"; then
		printf '%s' "$upper"
		return 0
	fi
	high=$upper
	while [ $((high - low)) -gt 1 ]; do
		middle=$(((low + high) / 2))
		if mtu_fits "$middle"; then low=$middle; else high=$middle; fi
	done
	printf '%s' "$low"
}

# detect_mtu: prints "MTU HOW", MTU being the smallest of the interface
# that reaches the internet, the path measured from it, and 1500 (beyond
# the VM, the internet is 1500 at best).
detect_mtu() {
	local device interface_mtu path_mtu
	device="$(ip -4 route get "$mtu_probe_target" 2>/dev/null | sed -n 's/.* dev \([^ ]*\).*/\1/p' | head -n 1 || true)"
	interface_mtu="$(cat "/sys/class/net/${device:-none}/mtu" 2>/dev/null || true)"
	if ! [[ "$interface_mtu" =~ ^[0-9]+$ ]]; then
		printf '1500 no IPv4 route to the internet, Docker'"'"'s default'
		return 0
	fi
	local value=$interface_mtu
	[ "$value" -le 1500 ] || value=1500
	path_mtu="$(probe_path_mtu "$value")"
	[ -z "$path_mtu" ] || [ "$path_mtu" -ge "$value" ] || value=$path_mtu
	printf '%s %s %s, path %s' "$value" "$device" "$interface_mtu" "${path_mtu:-not measured (no ICMP)}"
}

# The containers' network MTU. KLEIA_TOOLKIT_MTU is the choice, saved like
# any setting: auto (the default) detects it on every run, a number forces
# it. KLEIA_TOOLKIT_NETWORK_MTU, in .env, is the value the network gets
# (compose.vm.yaml). Never asked.
resolve_mtu() {
	local choice value how
	choice="$(defined_value KLEIA_TOOLKIT_MTU)" || choice=auto
	if [ "$choice" = auto ]; then
		read -r value how <<<"$(detect_mtu)"
		log "Network MTU $value ($how)"
	else
		[[ "$choice" =~ ^[0-9]+$ ]] && [ "$choice" -ge 1280 ] && [ "$choice" -le 9000 ] ||
			fail "KLEIA_TOOLKIT_MTU must be auto or a number from 1280 to 9000 (got '$choice')"
		value=$choice
	fi
	settings[KLEIA_TOOLKIT_MTU]=$choice
	settings[KLEIA_TOOLKIT_NETWORK_MTU]=$value
	env_set KLEIA_TOOLKIT_MTU "$choice"
	env_set KLEIA_TOOLKIT_NETWORK_MTU "$value"
}

# The log destination (ADR 0094). Undecided without a terminal, nothing is
# saved: the next run in a terminal offers it.
configure_logs() {
	local choice
	if choice="$(defined_value KLEIA_TOOLKIT_LOGS)"; then
		:
	elif interactive; then
		choice=none
		if yes_no "Forward the toolkit's logs elsewhere with Vector?" off; then
			local answer
			while :; do
				read -rp "Destination: 1) HTTP  2) Grafana Loki  3) Datadog [1]: " answer
				case "${answer:-1}" in
				1 | http) choice=http && break ;;
				2 | loki) choice=loki && break ;;
				3 | datadog) choice=datadog && break ;;
				esac
			done
		fi
	else
		settings[KLEIA_TOOLKIT_LOGS]=none
		return 0
	fi
	[[ "$choice" =~ ^(none|http|loki|datadog)$ ]] || fail "KLEIA_TOOLKIT_LOGS must be none, http, loki or datadog (got '$choice')"
	settings[KLEIA_TOOLKIT_LOGS]=$choice
	# Another destination: the saved fields of the former one do not carry
	# over (a Loki password is no Datadog key).
	if [ "$choice" != "$(env_get KLEIA_TOOLKIT_LOGS)" ]; then
		local field
		for field in URL USER TOKEN SITE; do
			env_unset "KLEIA_TOOLKIT_LOGS_$field"
		done
	fi
	env_set KLEIA_TOOLKIT_LOGS "$choice"
	case "$choice" in
	http)
		ask KLEIA_TOOLKIT_LOGS_URL "HTTP endpoint the logs are POSTed to (https://…)" "" required '^https?://'
		ask KLEIA_TOOLKIT_LOGS_TOKEN "Bearer token (empty: none)" "" secret
		;;
	loki)
		ask KLEIA_TOOLKIT_LOGS_URL "Loki URL (e.g. https://logs-prod-012.grafana.net)" "" required '^https?://'
		ask KLEIA_TOOLKIT_LOGS_USER "Loki user (Grafana Cloud: the numeric user ID; empty: no auth)" ""
		ask KLEIA_TOOLKIT_LOGS_TOKEN "Loki password or token (empty: none)" "" secret
		;;
	datadog)
		ask KLEIA_TOOLKIT_LOGS_TOKEN "Datadog API key" "" secret-required
		ask KLEIA_TOOLKIT_LOGS_SITE "Datadog site" datadoghq.com
		;;
	esac
}

# How Caddy gets the certificate (ADR 0095): over ports 80 and 443 with no
# DNS provider, else through the provider's API. Asked only when the public
# port is not 443, where ports 80 and 443 cannot reach the VM.
resolve_dns() {
	local port=${settings[KLEIA_TOOLKIT_PUBLIC_PORT]} provider
	[ "$port" -le 65535 ] || fail "KLEIA_TOOLKIT_PUBLIC_PORT must be a port, 1 to 65535 (got '$port')"
	if [ "$port" != 443 ]; then
		ask KLEIA_TOOLKIT_DNS_PROVIDER "DNS provider of the domain (Let's Encrypt cannot reach this VM on port 443: Caddy proves the domain through the provider's API; e.g. hostinger, cloudflare)" "" required '^[a-z0-9_]+$'
	else
		provider="$(defined_value KLEIA_TOOLKIT_DNS_PROVIDER)" || provider=""
		[ -z "$provider" ] || [[ "$provider" =~ ^[a-z0-9_]+$ ]] ||
			fail "KLEIA_TOOLKIT_DNS_PROVIDER: invalid value '$provider'"
		settings[KLEIA_TOOLKIT_DNS_PROVIDER]=$provider
		env_set KLEIA_TOOLKIT_DNS_PROVIDER "$provider"
	fi
	provider=${settings[KLEIA_TOOLKIT_DNS_PROVIDER]}
	# Another provider: the former one's module and token do not carry over.
	if [ "$provider" != "$(env_get KLEIA_TOOLKIT_DNS_SAVED_PROVIDER)" ]; then
		env_unset KLEIA_TOOLKIT_DNS_MODULE
		env_unset KLEIA_TOOLKIT_DNS_TOKEN
	fi
	if [ -z "$provider" ]; then
		env_unset KLEIA_TOOLKIT_DNS_SAVED_PROVIDER
		return 0
	fi
	env_set KLEIA_TOOLKIT_DNS_SAVED_PROVIDER "$provider"
	local module
	module="$(defined_value KLEIA_TOOLKIT_DNS_MODULE)" || module=${dns_modules[$provider]:-github.com/caddy-dns/$provider}
	[[ "$module" =~ ^[A-Za-z0-9._~/-]+(@[A-Za-z0-9._+-]+)?$ ]] || fail "KLEIA_TOOLKIT_DNS_MODULE: invalid value '$module'"
	settings[KLEIA_TOOLKIT_DNS_MODULE]=$module
	env_set KLEIA_TOOLKIT_DNS_MODULE "$module"
	ask KLEIA_TOOLKIT_DNS_TOKEN "$provider API token (allowed to edit the domain's DNS zone)" "" secret-required
}

certificate_method() {
	if [ -n "${settings[KLEIA_TOOLKIT_DNS_PROVIDER]}" ]; then
		printf "Let's Encrypt, DNS-01 through %s (%s)" "${settings[KLEIA_TOOLKIT_DNS_PROVIDER]}" "${settings[KLEIA_TOOLKIT_DNS_MODULE]}"
	else
		printf "Let's Encrypt, over ports 80 and 443"
	fi
}

# The address Kleia connects to.
public_address() {
	local port=${settings[KLEIA_TOOLKIT_PUBLIC_PORT]}
	printf 'https://%s%s' "${settings[KLEIA_TOOLKIT_DOMAIN]}" "$([ "$port" = 443 ] || printf ':%s' "$port")"
}

# Each question is explained in docs/user/toolkit.md (On a VM of your own)
# and its French translation: update them with the questions.
resolve_settings() {
	mkdir -p "$install_dir"
	ask KLEIA_TOOLKIT_DOMAIN "Toolkit domain (an A record to this VM)" "" required '^[A-Za-z0-9.-]+$'
	ask KLEIA_TOOLKIT_PUBLIC_PORT "Public port Kleia connects to (443, unless the cloud maps another public port to the VM's 443)" 443 required '^[1-9][0-9]{0,4}$'
	resolve_dns
	ask KLEIA_TOOLKIT_GATEWAY_IMAGE "Gateway image" "$default_image" required
	ask KLEIA_TOOLKIT_DOCLING_REPLICAS "Docling replicas (each one converts a document at a time)" 1 required '^[1-9][0-9]*$'
	ask KLEIA_TOOLKIT_TRANSCRIPTION_MODEL "Transcription model" "$default_transcription_model" required
	if nvidia_present; then
		ask_switch KLEIA_TOOLKIT_GPU "Use the NVIDIA GPU?" on
	else
		# No GPU to ask about: off unless set (install_nvidia then says
		# there is none).
		ask_switch KLEIA_TOOLKIT_GPU "" off --no-question
	fi
	ask_switch KLEIA_TOOLKIT_FIREWALL "Let the script manage the firewall (ufw: SSH, 80 and 443 open)?" on
	resolve_mtu
	configure_logs

	cat <<EOF

Settings (saved in $env_file):
  domain              ${settings[KLEIA_TOOLKIT_DOMAIN]}
  public port         ${settings[KLEIA_TOOLKIT_PUBLIC_PORT]}
  certificate         $(certificate_method)
  gateway image       ${settings[KLEIA_TOOLKIT_GATEWAY_IMAGE]}
  docling replicas    ${settings[KLEIA_TOOLKIT_DOCLING_REPLICAS]}
  transcription model ${settings[KLEIA_TOOLKIT_TRANSCRIPTION_MODEL]}
  GPU                 ${settings[KLEIA_TOOLKIT_GPU]}
  firewall (ufw)      ${settings[KLEIA_TOOLKIT_FIREWALL]}
  network MTU         ${settings[KLEIA_TOOLKIT_NETWORK_MTU]} (${settings[KLEIA_TOOLKIT_MTU]})
  logs                ${settings[KLEIA_TOOLKIT_LOGS]}

EOF
}

# --- Host --------------------------------------------------------------------

check_host() {
	[ "$(id -u)" -eq 0 ] || fail "run as root (sudo $0)"
	# shellcheck source=/dev/null
	. /etc/os-release
	[ "${ID:-}" = ubuntu ] || fail "Ubuntu 22.04 or 24.04 only (found ${PRETTY_NAME:-an unknown system})"
	[ -f "$repository_root/compose.yaml" ] && [ -f "$repository_root/compose.vm.yaml" ] ||
		fail "run the script from a checkout of the Kleia repository"
}

# One run at a time: a second one (another shell, or the unit that resumes
# after the driver's reboot) stops here.
take_lock() {
	mkdir -p "$(dirname "$lock_file")"
	exec 9>"$lock_file"
	flock -n 9 || fail "another setup.sh is running (lock $lock_file)"
}

# install_missing_packages PACKAGE…: installs only those absent, never
# upgrading one already there.
install_missing_packages() {
	local missing=() package
	for package in "$@"; do
		dpkg -s "$package" >/dev/null 2>&1 || missing+=("$package")
	done
	[ ${#missing[@]} -gt 0 ] || return 0
	log "Packages: ${missing[*]}"
	apt-get update -q
	apt-get install -y -q "${missing[@]}"
}

install_docker() {
	if docker compose version >/dev/null 2>&1; then
		return 0
	fi
	log "Docker Engine and the Compose plugin"
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL https://download.docker.com/linux/ubuntu/gpg | write_if_changed /etc/apt/keyrings/docker.asc 644
	# shellcheck source=/dev/null
	. /etc/os-release
	printf 'deb [arch=%s signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu %s stable\n' \
		"$(dpkg --print-architecture)" "$VERSION_CODENAME" | write_if_changed /etc/apt/sources.list.d/docker.list 644
	apt-get update -q
	apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
	systemctl enable --now docker
}

# Reboots, and runs this script again once the VM is back: every setting is
# in .env by now, so the resumed run asks nothing.
reboot_and_resume() {
	write_if_changed "/etc/systemd/system/$resume_unit" 644 <<EOF
[Unit]
Description=Finish the Kleia toolkit setup after the NVIDIA driver's reboot
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=oneshot
Environment=KLEIA_TOOLKIT_DIR=$install_dir
ExecStart=$script_path --non-interactive

[Install]
WantedBy=multi-user.target
EOF
	systemctl daemon-reload
	systemctl enable "$resume_unit"
	log "Rebooting to load the NVIDIA driver; the setup resumes by itself (journalctl -u $resume_unit)"
	systemctl reboot
	exit 0
}

clear_resume() {
	[ -f "/etc/systemd/system/$resume_unit" ] || return 0
	systemctl disable "$resume_unit" >/dev/null 2>&1 || true
	rm -f "/etc/systemd/system/$resume_unit"
	systemctl daemon-reload
}

install_nvidia() {
	nvidia_present || fail "KLEIA_TOOLKIT_GPU is on but this VM has no NVIDIA GPU (--no-gpu)"
	if ! nvidia-smi >/dev/null 2>&1; then
		log "NVIDIA driver"
		install_missing_packages ubuntu-drivers-common
		ubuntu-drivers install --gpgpu
		modprobe nvidia 2>/dev/null || true
		nvidia-smi >/dev/null 2>&1 || reboot_and_resume
	fi
	local driver
	driver="$(nvidia-smi --query-gpu=driver_version --format=csv,noheader | head -n 1)"
	[ "${driver%%.*}" -ge "$minimum_driver" ] ||
		fail "NVIDIA driver $driver is older than $minimum_driver (the CUDA images need 12.8): install a newer one, e.g. apt-get install nvidia-driver-570-server"

	if ! command -v nvidia-ctk >/dev/null 2>&1; then
		log "NVIDIA Container Toolkit"
		curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey | gpg --dearmor |
			write_if_changed /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg 644
		curl -fsSL https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list |
			sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' |
			write_if_changed /etc/apt/sources.list.d/nvidia-container-toolkit.list 644
		apt-get update -q
		apt-get install -y -q nvidia-container-toolkit
	fi
	# Docker restarts (and every container with it) only if its
	# configuration changed.
	local before
	before="$(cat /etc/docker/daemon.json 2>/dev/null || true)"
	nvidia-ctk runtime configure --runtime=docker >/dev/null 2>&1 ||
		fail "nvidia-ctk runtime configure --runtime=docker failed"
	if [ "$before" != "$(cat /etc/docker/daemon.json 2>/dev/null || true)" ]; then
		log "Docker: NVIDIA runtime configured, restarting Docker"
		systemctl restart docker
	fi
	docker run --rm --gpus all ubuntu:24.04 nvidia-smi -L >/dev/null ||
		fail "Docker does not see the GPU (docker run --rm --gpus all ubuntu nvidia-smi)"
}

# --- The stack ---------------------------------------------------------------

# yaml_string VALUE: VALUE as a double-quoted YAML string.
yaml_string() {
	local value=${1//\\/\\\\}
	printf '"%s"' "${value//\"/\\\"}"
}

# The sink of the log destination, its values written in (Vector no longer
# reads environment variables in its files): the file is root's only.
render_sink() {
	local url token user site
	url="$(yaml_string "${settings[KLEIA_TOOLKIT_LOGS_URL]:-}")"
	token="$(yaml_string "${settings[KLEIA_TOOLKIT_LOGS_TOKEN]:-}")"
	user="$(yaml_string "${settings[KLEIA_TOOLKIT_LOGS_USER]:-}")"
	site="$(yaml_string "${settings[KLEIA_TOOLKIT_LOGS_SITE]:-}")"
	case "${settings[KLEIA_TOOLKIT_LOGS]}" in
	http)
		cat <<EOF
sinks:
  forward:
    type: http
    inputs: [kleia]
    uri: $url
    method: post
    encoding:
      codec: json
    framing:
      method: newline_delimited
EOF
		if [ -n "${settings[KLEIA_TOOLKIT_LOGS_TOKEN]}" ]; then
			cat <<EOF
    auth:
      strategy: bearer
      token: $token
EOF
		fi
		;;
	loki)
		cat <<EOF
sinks:
  forward:
    type: loki
    inputs: [kleia]
    endpoint: $url
    encoding:
      codec: json
    labels:
      service: "{{ service }}"
      host: "{{ host }}"
EOF
		if [ -n "${settings[KLEIA_TOOLKIT_LOGS_USER]}" ]; then
			cat <<EOF
    auth:
      strategy: basic
      user: $user
      password: $token
EOF
		fi
		;;
	datadog)
		cat <<EOF
sinks:
  forward:
    type: datadog_logs
    inputs: [kleia]
    default_api_key: $token
    site: $site
EOF
		;;
	esac
}

install_stack() {
	local file
	for file in compose.yaml compose.vm.yaml compose.gpu.yaml compose.vector.yaml compose.dns.yaml toolkit/fetch-model.sh; do
		install_if_changed "$repository_root/$file" "$install_dir/$file" 644
	done

	# The Caddyfile is a config inlined in compose.vm.yaml, and compose
	# recreates Caddy for a changed service, never for a changed config
	# content: the digest of the file and of the domain is in Caddy's
	# environment, so a new Caddyfile recreates it, and only then.
	env_set KLEIA_TOOLKIT_CADDYFILE_REVISION "$({ cat "$install_dir/compose.vm.yaml" && printf '%s' "${settings[KLEIA_TOOLKIT_DOMAIN]}"; } | sha256sum | cut -c1-16)"

	local key
	for key in KLEIA_TOOLKIT_API_KEY KLEIA_TOOLKIT_REDIS_PASSWORD; do
		[ -n "$(env_get "$key")" ] || env_set "$key" "$(openssl rand -hex 32)"
	done

	local compose_files="compose.yaml:compose.vm.yaml"
	[ "${settings[KLEIA_TOOLKIT_GPU]}" = on ] && compose_files="$compose_files:compose.gpu.yaml"
	if [ "${settings[KLEIA_TOOLKIT_LOGS]}" != none ]; then
		compose_files="$compose_files:compose.vector.yaml"
		# The compose project: compose.yaml's name, unless overridden.
		local project="${COMPOSE_PROJECT_NAME:-kleia-toolkit}"
		sed -e "s/@PROJECT@/$project/g" -e "s/@DOMAIN@/${settings[KLEIA_TOOLKIT_DOMAIN]}/g" \
			"$repository_root/deploy/toolkit/vector/source.yaml" |
			write_if_changed "$install_dir/vector/source.yaml" 600
		render_sink | write_if_changed "$install_dir/vector/sink.yaml" 600
		chmod 700 "$install_dir/vector"
		# Vector reads its files at start: their digest is in its
		# environment, so a changed file recreates it, and only then.
		env_set KLEIA_TOOLKIT_LOGS_REVISION "$(cat "$install_dir"/vector/*.yaml | sha256sum | cut -c1-16)"
	else
		rm -rf "$install_dir/vector"
		env_unset KLEIA_TOOLKIT_LOGS_REVISION
	fi
	local provider=${settings[KLEIA_TOOLKIT_DNS_PROVIDER]}
	if [ -n "$provider" ]; then
		compose_files="$compose_files:compose.dns.yaml"
		install_if_changed "$repository_root/deploy/toolkit/caddy/Dockerfile" "$install_dir/caddy/Dockerfile" 644
		# The image's tag: a changed module or Dockerfile builds a new one,
		# and only then.
		env_set KLEIA_TOOLKIT_CADDY_REVISION "$({ cat "$install_dir/caddy/Dockerfile" && printf '%s' "${settings[KLEIA_TOOLKIT_DNS_MODULE]}"; } | sha256sum | cut -c1-16)"
	else
		rm -rf "$install_dir/caddy"
		env_unset KLEIA_TOOLKIT_CADDY_REVISION
	fi
	# Before the tls block (compose.dns.yaml), a global acme_dns option.
	env_unset KLEIA_TOOLKIT_CADDY_ACME_DNS
	env_set COMPOSE_FILE "$compose_files"
}

configure_firewall() {
	[ "${settings[KLEIA_TOOLKIT_FIREWALL]}" = on ] || return 0
	install_missing_packages ufw
	# sshd's own ports (it may not listen on 22): enabling ufw without them
	# would cut the session. ufw skips a rule it already has.
	local ssh_ports port
	ssh_ports="$(sshd -T 2>/dev/null | awk '$1 == "port" { print $2 }' || true)"
	for port in ${ssh_ports:-22}; do
		ufw allow "$port/tcp" >/dev/null
	done
	ufw allow 80/tcp >/dev/null
	ufw allow 443/tcp >/dev/null
	if ! grep -q '^Status: active' <<<"$(ufw status)"; then
		log "Firewall (ufw): SSH, 80 and 443 open"
		ufw --force enable >/dev/null
	fi
}

# Docker never changes a network's MTU in place, and compose, left to it,
# recreates the network under running containers, which then lose their
# names in its DNS. A network with another MTU, or none set (created
# before the option), is removed here with the whole stack (docker compose
# down keeps the volumes, the models with them). Running containers are
# stopped only on a yes in a terminal.
recreate_network_if_mtu_changed() {
	local network="${COMPOSE_PROJECT_NAME:-kleia-toolkit}_default" current wanted=${settings[KLEIA_TOOLKIT_NETWORK_MTU]}
	current="$(docker network inspect -f '{{index .Options "com.docker.network.driver.mtu"}}' "$network" 2>/dev/null)" || return 0
	[ "$current" != "$wanted" ] || return 0
	local running shown=${current:-unset}
	running="$(cd "$install_dir" && docker compose ps -q --status running)"
	if [ -n "$running" ]; then
		local refused="the containers' network MTU is $shown, not $wanted, and the toolkit is running: nothing changed. Run the script again in a terminal and accept the restart"
		[ -z "$current" ] || refused="$refused, or pass --mtu $current to keep the current network"
		interactive || fail "$refused"
		yes_no "The containers' network MTU changes from $shown to $wanted: stop and restart the toolkit now?" off ||
			fail "$refused"
	fi
	log "Network MTU $shown -> $wanted: recreating the stack's network (volumes kept)"
	(cd "$install_dir" && docker compose down)
}

# docker compose recreates only the services whose configuration changed;
# the one-shot model downloads run again and find their model in place.
start_stack() {
	local pull=missing
	[ "$update" = true ] && pull=always
	recreate_network_if_mtu_changed
	if [ "$update" = true ] && [ -n "${settings[KLEIA_TOOLKIT_DNS_PROVIDER]}" ]; then
		# Built on the VM, so never pulled: --update rebuilds it on the
		# newest image of its Caddy version.
		log "Rebuilding Caddy with ${settings[KLEIA_TOOLKIT_DNS_MODULE]}"
		(cd "$install_dir" && docker compose build --pull caddy)
	fi
	log "Starting the toolkit (images pulled: $pull; the first start downloads the images and the models;" \
		"follow it: cd $install_dir && docker compose logs -f embedding-model light-model-file speaches)"
	(cd "$install_dir" && docker compose up -d --pull "$pull" --remove-orphans)
	local attempt
	for attempt in $(seq 1 60); do
		# Any HTTP/2 answer: the gRPC server listens.
		if [ "$(curl -s -o /dev/null -w '%{http_code}' --http2-prior-knowledge "$health_url" || true)" != 000 ]; then
			return 0
		fi
		[ "$attempt" -lt 60 ] || fail "the gateway does not answer on $health_url (cd $install_dir && docker compose logs gateway)"
		sleep 5
	done
}

# certificate_valid: Caddy presents, for the domain, a certificate the
# system trusts (Let's Encrypt's staging certificates, Caddy's fallback
# after a failure, are not).
certificate_valid() {
	local domain=${settings[KLEIA_TOOLKIT_DOMAIN]}
	[ "$(curl -s -o /dev/null -m 10 -w '%{http_code}' --http2 \
		--connect-to "$domain:443:$caddy_address" "https://$domain/" || true)" != 000 ]
}

# check_health: the toolkit's /health through Caddy, by the domain's name,
# as Kleia reaches it (ADR 0097): Caddy's routing, the gateway and every
# upstream at once. 200 is up; 503 (an upstream still loading its model)
# and 502 (the gateway restarting) are waited for; any other answer is
# not the gateway's route, so Caddy runs a stale Caddyfile.
check_health() {
	local domain=${settings[KLEIA_TOOLKIT_DOMAIN]} deadline=$((SECONDS + upstreams_timeout)) answer code body
	log "Checking $(public_address)/health"
	while :; do
		answer="$(curl -s -m 10 -w '\n%{http_code}' --connect-to "$domain:443:$caddy_address" "https://$domain/health" || true)"
		code="${answer##*$'\n'}"
		body="${answer%$'\n'*}"
		case "$code" in
		200)
			printf '%s\n' "$body"
			return 0
			;;
		000 | 502 | 503) ;;
		*)
			fail "$(public_address)/health answers $code, not the gateway's health route: Caddy may run a stale Caddyfile (cd $install_dir && docker compose up -d --force-recreate caddy)"
			;;
		esac
		if [ "$SECONDS" -ge "$deadline" ]; then
			cat >&2 <<EOF

The toolkit runs, but not every service behind it answers after
$((upstreams_timeout / 60)) minutes:
  /health says  ${body:-nothing (HTTP $code)}
Look at the one marked down: cd $install_dir && docker compose logs <name>
Run this script again to check.
EOF
			exit 1
		fi
		sleep 5
	done
}

# last_certificate_error [SINCE]: the detail of Caddy's last failure to get
# the domain's certificate (since SINCE, an RFC 3339 time, if given).
last_certificate_error() {
	(cd "$install_dir" && docker compose logs --no-log-prefix ${1:+--since "$1"} caddy 2>/dev/null) |
		grep -F '"could not get certificate from issuer"' | grep -F "\"${settings[KLEIA_TOOLKIT_DOMAIN]}\"" |
		tail -n 1 | sed -n 's/.*"error":"\(.*\)".*/\1/p' || true
}

# The toolkit is up only once https:// answers on the domain: Caddy gets
# its certificate from Let's Encrypt, which reaches this VM on the
# domain's ports 80 and 443. Without them, the gateway runs but Kleia
# cannot connect, and Caddy only says so in its logs.
check_certificate() {
	local domain=${settings[KLEIA_TOOLKIT_DOMAIN]} since=$1 deadline error
	local provider=${settings[KLEIA_TOOLKIT_DNS_PROVIDER]} timeout=$certificate_timeout
	[ -z "$provider" ] || timeout=$dns_certificate_timeout
	deadline=$((SECONDS + timeout))
	log "Waiting for the certificate of $domain ($(certificate_method))"
	until certificate_valid; do
		error="$(last_certificate_error "$since")"
		if [ -n "$error" ] || [ "$SECONDS" -ge "$deadline" ]; then
			[ -n "$error" ] || error="$(last_certificate_error)"
			local resolved
			resolved="$(getent ahostsv4 "$domain" 2>/dev/null | awk '{ print $1; exit }' || true)"
			local advice
			if [ -n "$provider" ]; then
				advice="Caddy writes a TXT record _acme-challenge.$domain through $provider's API.
Check the API token (allowed to edit the zone of $domain) and that
$provider holds that zone (its NS records)."
			else
				advice="Let's Encrypt must reach this VM on $domain, ports 80 and 443 themselves.
Check that the A record points to the VM's public address, and that the
cloud forwards ports 80 and 443 to the VM: its firewall or security group,
or, behind NAT, a mapping of public ports 80 and 443. If the cloud maps
other public ports, pass --public-port and --dns-provider."
			fi
			cat >&2 <<EOF

The toolkit runs, but $(public_address) does not answer: Caddy has no
certificate for $domain.
  Caddy says  ${error:-nothing yet (cd $install_dir && docker compose logs caddy)}
  $domain resolves to ${resolved:-nothing}
$advice
Caddy tries again by itself; run this script again to check.
EOF
			exit 1
		fi
		sleep 5
	done
}

main() {
	check_host
	take_lock
	resolve_settings
	install_missing_packages ca-certificates curl gnupg openssl
	install_docker
	if [ "${settings[KLEIA_TOOLKIT_GPU]}" = on ]; then
		install_nvidia
	fi
	clear_resume
	install_stack
	configure_firewall
	local started
	started="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
	start_stack
	check_certificate "$started"
	check_health

	local logs="Logs stay on this VM (docker compose logs)."
	[ "${settings[KLEIA_TOOLKIT_LOGS]}" = none ] || logs="Logs forwarded to ${settings[KLEIA_TOOLKIT_LOGS]} by Vector."
	cat <<EOF

The Kleia toolkit is up (GPU ${settings[KLEIA_TOOLKIT_GPU]}, ${settings[KLEIA_TOOLKIT_DOCLING_REPLICAS]} docling replica(s)).
$logs
Run docker compose from $install_dir (ps, logs, restart): the stack and its
.env live there, not in the repository's checkout.
In Kleia, Settings › Kleia toolkit:
  address  $(public_address)
  API key  $(env_get KLEIA_TOOLKIT_API_KEY)
Keep the key private; it stays in $env_file.
EOF
}

while [ $# -gt 0 ]; do
	case "$1" in
	--domain) options[KLEIA_TOOLKIT_DOMAIN]="${2:?--domain needs a value}" && shift ;;
	--public-port) options[KLEIA_TOOLKIT_PUBLIC_PORT]="${2:?--public-port needs a value}" && shift ;;
	--dns-provider) options[KLEIA_TOOLKIT_DNS_PROVIDER]="${2?--dns-provider needs a value}" && shift ;;
	--dns-token) options[KLEIA_TOOLKIT_DNS_TOKEN]="${2:?--dns-token needs a value}" && shift ;;
	--dns-module) options[KLEIA_TOOLKIT_DNS_MODULE]="${2:?--dns-module needs a value}" && shift ;;
	--image) options[KLEIA_TOOLKIT_GATEWAY_IMAGE]="${2:?--image needs a value}" && shift ;;
	--docling-replicas) options[KLEIA_TOOLKIT_DOCLING_REPLICAS]="${2:?--docling-replicas needs a value}" && shift ;;
	--transcription-model) options[KLEIA_TOOLKIT_TRANSCRIPTION_MODEL]="${2:?--transcription-model needs a value}" && shift ;;
	--mtu) options[KLEIA_TOOLKIT_MTU]="${2:?--mtu needs a value}" && shift ;;
	--gpu) options[KLEIA_TOOLKIT_GPU]=on ;;
	--no-gpu) options[KLEIA_TOOLKIT_GPU]=off ;;
	--firewall) options[KLEIA_TOOLKIT_FIREWALL]=on ;;
	--no-firewall) options[KLEIA_TOOLKIT_FIREWALL]=off ;;
	--logs) options[KLEIA_TOOLKIT_LOGS]="${2:?--logs needs a value}" && shift ;;
	--logs-url) options[KLEIA_TOOLKIT_LOGS_URL]="${2:?--logs-url needs a value}" && shift ;;
	--logs-user) options[KLEIA_TOOLKIT_LOGS_USER]="${2?--logs-user needs a value}" && shift ;;
	--logs-token) options[KLEIA_TOOLKIT_LOGS_TOKEN]="${2?--logs-token needs a value}" && shift ;;
	--logs-site) options[KLEIA_TOOLKIT_LOGS_SITE]="${2:?--logs-site needs a value}" && shift ;;
	--update) update=true ;;
	--non-interactive) non_interactive=true ;;
	-h | --help) usage && exit 0 ;;
	*) usage >&2 && fail "unknown option: $1" ;;
	esac
	shift
done

main
