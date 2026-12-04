#!/usr/bin/env bash
# Sets up the Kleia toolkit on a VM of its own, with or without an NVIDIA
# GPU (ADR 0093): Docker, the NVIDIA driver and Container Toolkit when the
# VM has a GPU, then compose.yaml + compose.vm.yaml (+ compose.gpu.yaml)
# in /opt/kleia-toolkit, served by Caddy over https:// on the domain.
#
# Run as root on Ubuntu 22.04 or 24.04, from a checkout of the repository
# (or from cloud-init, see docs/user/toolkit.md):
#
#   sudo deploy/toolkit/setup.sh --domain toolkit.example.com \
#     --image <the Docker Hub repository of the gateway-image workflow>:latest
#
# Idempotent: run it again (after a git pull) to update the toolkit or to
# change an option; the keys in .env are kept. If the NVIDIA driver needs a
# reboot, the script reboots and finishes by itself.
set -euo pipefail

readonly install_dir="${KLEIA_TOOLKIT_DIR:-/opt/kleia-toolkit}"
readonly env_file="$install_dir/.env"
readonly resume_unit="kleia-toolkit-setup.service"
readonly minimum_driver=550

script_path="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
repository_root="$(cd "$(dirname "$script_path")/../.." && pwd)"
readonly script_path repository_root

export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a

usage() {
	cat <<'EOF'
Usage: setup.sh [options]

  --domain NAME            the toolkit's domain, an A record to this VM
                           (required the first time; KLEIA_TOOLKIT_DOMAIN)
  --image IMAGE            the published gateway image, e.g. <repository>:latest
                           (required the first time; KLEIA_TOOLKIT_GATEWAY_IMAGE)
  --docling-replicas N     docling-serve containers (KLEIA_TOOLKIT_DOCLING_REPLICAS,
                           default 1)
  --transcription-model M  the faster-whisper model (KLEIA_TOOLKIT_TRANSCRIPTION_MODEL)
  --no-gpu                 run on the CPU even if the VM has an NVIDIA GPU
  --no-firewall            leave ufw alone
  -h, --help               this help

Values not given are read from the environment, then from
/opt/kleia-toolkit/.env, so a second run needs no option.
EOF
}

log() { printf '\033[1m==> %s\033[0m\n' "$*"; }
fail() {
	printf 'setup.sh: %s\n' "$*" >&2
	exit 1
}

# env_get KEY: the value of KEY in .env, empty if absent.
env_get() {
	[ -f "$env_file" ] || return 0
	sed -n "s/^$1=//p" "$env_file" | tail -n 1
}

# env_set KEY VALUE: replaces or appends KEY in .env.
env_set() {
	local temporary
	temporary="$(mktemp "$install_dir/.env.XXXXXX")"
	if [ -f "$env_file" ]; then
		grep -v "^$1=" "$env_file" >"$temporary" || true
	fi
	printf '%s=%s\n' "$1" "$2" >>"$temporary"
	chmod 600 "$temporary"
	mv "$temporary" "$env_file"
}

domain="${KLEIA_TOOLKIT_DOMAIN:-}"
image="${KLEIA_TOOLKIT_GATEWAY_IMAGE:-}"
docling_replicas="${KLEIA_TOOLKIT_DOCLING_REPLICAS:-}"
transcription_model="${KLEIA_TOOLKIT_TRANSCRIPTION_MODEL:-}"
use_gpu=auto
use_firewall=true

while [ $# -gt 0 ]; do
	case "$1" in
	--domain) domain="${2:?--domain needs a value}" && shift ;;
	--image) image="${2:?--image needs a value}" && shift ;;
	--docling-replicas) docling_replicas="${2:?--docling-replicas needs a value}" && shift ;;
	--transcription-model) transcription_model="${2:?--transcription-model needs a value}" && shift ;;
	--no-gpu) use_gpu=false ;;
	--no-firewall) use_firewall=false ;;
	-h | --help) usage && exit 0 ;;
	*) usage >&2 && fail "unknown option: $1" ;;
	esac
	shift
done

check_host() {
	[ "$(id -u)" -eq 0 ] || fail "run as root (sudo $0)"
	# shellcheck source=/dev/null
	. /etc/os-release
	[ "${ID:-}" = ubuntu ] || fail "Ubuntu 22.04 or 24.04 only (found ${PRETTY_NAME:-an unknown system})"
	[ -f "$repository_root/compose.yaml" ] && [ -f "$repository_root/compose.vm.yaml" ] ||
		fail "run the script from a checkout of the Kleia repository"
}

resolve_options() {
	mkdir -p "$install_dir"
	domain="${domain:-$(env_get KLEIA_TOOLKIT_DOMAIN)}"
	image="${image:-$(env_get KLEIA_TOOLKIT_GATEWAY_IMAGE)}"
	docling_replicas="${docling_replicas:-$(env_get KLEIA_TOOLKIT_DOCLING_REPLICAS)}"
	docling_replicas="${docling_replicas:-1}"
	transcription_model="${transcription_model:-$(env_get KLEIA_TOOLKIT_TRANSCRIPTION_MODEL)}"
	[ -n "$domain" ] || fail "--domain is required the first time"
	[ -n "$image" ] || fail "--image is required the first time (the gateway image the gateway-image workflow publishes)"
	[[ "$docling_replicas" =~ ^[1-9][0-9]*$ ]] || fail "--docling-replicas must be a positive number"
	# Saved before a possible reboot: the resumed run reads them back.
	env_set KLEIA_TOOLKIT_DOMAIN "$domain"
	env_set KLEIA_TOOLKIT_GATEWAY_IMAGE "$image"
	env_set KLEIA_TOOLKIT_DOCLING_REPLICAS "$docling_replicas"
	if [ -n "$transcription_model" ]; then
		env_set KLEIA_TOOLKIT_TRANSCRIPTION_MODEL "$transcription_model"
	fi
}

install_base_packages() {
	log "Base packages"
	apt-get update -q
	apt-get install -y -q ca-certificates curl gnupg openssl pciutils ufw
}

# An NVIDIA GPU on the PCI bus (vendor 10de), unless --no-gpu.
detect_gpu() {
	[ "$use_gpu" = auto ] || return 0
	if grep -q ' 10de:' <<<"$(lspci -n)"; then
		use_gpu=true
	else
		use_gpu=false
	fi
}

install_docker() {
	if docker compose version >/dev/null 2>&1; then
		log "Docker is already installed"
		return
	fi
	log "Docker Engine and the Compose plugin"
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
	chmod a+r /etc/apt/keyrings/docker.asc
	# shellcheck source=/dev/null
	. /etc/os-release
	printf 'deb [arch=%s signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu %s stable\n' \
		"$(dpkg --print-architecture)" "$VERSION_CODENAME" >/etc/apt/sources.list.d/docker.list
	apt-get update -q
	apt-get install -y -q docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
	systemctl enable --now docker
}

# Reboots, and runs this script again once the VM is back.
reboot_and_resume() {
	local flags=""
	[ "$use_firewall" = false ] && flags="--no-firewall"
	cat >"/etc/systemd/system/$resume_unit" <<EOF
[Unit]
Description=Finish the Kleia toolkit setup after the NVIDIA driver's reboot
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
Environment=KLEIA_TOOLKIT_DIR=$install_dir
ExecStart=$script_path $flags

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
	if [ -f "/etc/systemd/system/$resume_unit" ]; then
		systemctl disable "$resume_unit" >/dev/null 2>&1 || true
		rm -f "/etc/systemd/system/$resume_unit"
		systemctl daemon-reload
	fi
}

install_nvidia() {
	if ! nvidia-smi >/dev/null 2>&1; then
		log "NVIDIA driver"
		apt-get install -y -q ubuntu-drivers-common
		ubuntu-drivers install --gpgpu
		modprobe nvidia 2>/dev/null || true
		nvidia-smi >/dev/null 2>&1 || reboot_and_resume
	fi
	local driver
	driver="$(nvidia-smi --query-gpu=driver_version --format=csv,noheader | head -n 1)"
	[ "${driver%%.*}" -ge "$minimum_driver" ] ||
		fail "NVIDIA driver $driver is older than $minimum_driver (the CUDA images need 12.8): install a newer one, e.g. apt-get install nvidia-driver-570-server"
	log "NVIDIA driver $driver"

	if ! command -v nvidia-ctk >/dev/null 2>&1; then
		log "NVIDIA Container Toolkit"
		curl -fsSL https://nvidia.github.io/libnvidia-container/gpgkey |
			gpg --dearmor --yes -o /usr/share/keyrings/nvidia-container-toolkit-keyring.gpg
		curl -fsSL https://nvidia.github.io/libnvidia-container/stable/deb/nvidia-container-toolkit.list |
			sed 's#deb https://#deb [signed-by=/usr/share/keyrings/nvidia-container-toolkit-keyring.gpg] https://#g' \
				>/etc/apt/sources.list.d/nvidia-container-toolkit.list
		apt-get update -q
		apt-get install -y -q nvidia-container-toolkit
	fi
	nvidia-ctk runtime configure --runtime=docker >/dev/null
	systemctl restart docker
	docker run --rm --gpus all ubuntu:24.04 nvidia-smi -L ||
		fail "Docker does not see the GPU (docker run --rm --gpus all ubuntu nvidia-smi)"
}

install_stack() {
	log "Compose files in $install_dir"
	local file
	for file in compose.yaml compose.vm.yaml compose.gpu.yaml toolkit/fetch-model.sh; do
		install -D -m 0644 "$repository_root/$file" "$install_dir/$file"
	done

	local key
	for key in KLEIA_TOOLKIT_API_KEY KLEIA_TOOLKIT_REDIS_PASSWORD; do
		[ -n "$(env_get "$key")" ] || env_set "$key" "$(openssl rand -hex 32)"
	done
	if [ "$use_gpu" = true ]; then
		env_set COMPOSE_FILE "compose.yaml:compose.vm.yaml:compose.gpu.yaml"
	else
		env_set COMPOSE_FILE "compose.yaml:compose.vm.yaml"
	fi
}

configure_firewall() {
	[ "$use_firewall" = true ] || return 0
	log "Firewall: SSH, HTTP and HTTPS only"
	ufw allow OpenSSH >/dev/null
	ufw allow 80/tcp >/dev/null
	ufw allow 443/tcp >/dev/null
	ufw --force enable >/dev/null
}

start_stack() {
	log "Starting the toolkit (the first start downloads the images and the models)"
	cd "$install_dir"
	docker compose up -d --pull always --remove-orphans
	local attempt
	for attempt in $(seq 1 60); do
		# Any HTTP/2 answer: the gRPC server listens.
		if [ "$(curl -s -o /dev/null -w '%{http_code}' --http2-prior-knowledge http://127.0.0.1:8765/ || true)" != 000 ]; then
			return 0
		fi
		[ "$attempt" -eq 60 ] && fail "the gateway does not answer on 127.0.0.1:8765 (docker compose -f $install_dir/compose.yaml logs gateway)"
		sleep 5
	done
}

main() {
	check_host
	resolve_options
	install_base_packages
	detect_gpu
	install_docker
	if [ "$use_gpu" = true ]; then
		install_nvidia
	fi
	clear_resume
	install_stack
	configure_firewall
	start_stack

	local mode=CPU
	[ "$use_gpu" = true ] && mode=GPU
	cat <<EOF

The Kleia toolkit is up ($mode, $docling_replicas docling replica(s)).
In Kleia, Settings › Kleia toolkit:
  address  https://$domain
  API key  $(env_get KLEIA_TOOLKIT_API_KEY)
Keep the key private; it stays in $env_file.
Logs: cd $install_dir && docker compose logs -f
EOF
}

main
