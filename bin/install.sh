#!/bin/sh
# Installs Sinai: the program, its own user and its service.
#
#   curl -fsSL https://raw.githubusercontent.com/stanleygomes/sinai/master/bin/install.sh -o install.sh
#   less install.sh        # it asks for root: read it first
#   sudo sh install.sh
#
# From a clone, it installs build/sinai (see: make build). Running it again
# updates the program and keeps the data.
set -eu

repo=stanleygomes/sinai
say() { printf '%s\n' "$*"; }
die() { say "error: $*" >&2; exit 1; }

[ "$(uname -s)" = Linux ] || die "Sinai runs on Linux only"
[ "$(id -u)" = 0 ] || die "run it with sudo: sudo sh $0"
here=$(cd "$(dirname "$0")" && pwd)

if [ -f "$here/files/sinai.service" ]; then
  from=$here/files
  program=$here/../build/sinai
  [ -f "$program" ] || die "build it first, without sudo: make build"
else
  case $(uname -m) in
    x86_64) arch=amd64 ;;
    aarch64) arch=arm64 ;;
    *) die "no build for $(uname -m)" ;;
  esac
  from=$(mktemp -d)
  program=$from/sinai
  # The last final version or, while there is none, the newest one.
  tag=${SINAI_VERSION:-$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest")}
  tag=${tag##*/}
  case $tag in
    v*) ;;
    *) tag=$(curl -fsSL "https://api.github.com/repos/$repo/releases?per_page=1" | sed -n 's/.*"tag_name": *"\(v[^"]*\)".*/\1/p' | head -n 1) ;;
  esac
  case $tag in v[0-9]*) ;; *) die "no version was published yet" ;; esac
  base="https://github.com/$repo/releases/download/$tag"
  file="sinai-linux-$arch.tar.gz"
  say "Downloading Sinai $tag"
  curl -fsSL --proto '=https' -o "$from/$file" "$base/$file"
  curl -fsSL --proto '=https' -o "$from/SHA256SUMS" "$base/SHA256SUMS"
  (cd "$from" && grep " $file\$" SHA256SUMS | sha256sum -c --quiet -) || die "the download does not match its checksum"
  tar -xzf "$from/$file" -C "$from" sinai sinai.service sudoers
fi

if ! getent passwd sinai >/dev/null; then
  say "Creating the user sinai"
  useradd --system --user-group --no-create-home --home-dir /var/lib/sinai --shell /usr/sbin/nologin sinai
fi

# A new file, then a rename: the service may be running the old one.
install -o root -g root -m 0755 "$program" /usr/bin/sinai.new
mv -f /usr/bin/sinai.new /usr/bin/sinai
say "Installed /usr/bin/sinai ($(/usr/bin/sinai version))"

if command -v visudo >/dev/null 2>&1 && [ -d /etc/sudoers.d ]; then
  if visudo -cqf "$from/sudoers" >/dev/null 2>&1; then
    install -o root -g root -m 0440 "$from/sudoers" /etc/sudoers.d/sinai
  else
    say "warning: this sudo does not take the rule that asks for the password every time"
  fi
fi

if [ -d /run/systemd/system ]; then
  install -D -o root -g root -m 0644 "$from/sinai.service" /etc/systemd/system/sinai.service
  systemctl daemon-reload
  systemctl enable --quiet sinai
  systemctl restart sinai
  n=0
  until [ -S /run/sinai/admin.sock ]; do
    n=$((n + 1))
    [ "$n" -lt 50 ] || die "the service did not start: journalctl -u sinai"
    sleep 0.1
  done
  say "The service is running"
else
  say "warning: no systemd here, so run the service yourself, as the user sinai: sinai serve"
fi

who=${SUDO_USER:-}
if [ -n "$who" ]; then
  home=$(getent passwd "$who" | cut -d: -f6)
  if [ -e "$home/.local/bin/sinai" ]; then
    say "warning: $home/.local/bin/sinai is another sinai, and may come first in the PATH"
  fi
  for group in $(id -nG "$who"); do
    case $group in
      docker | lxd | incus-admin | libvirt | disk)
        say "warning: $who is in the group $group, which gives root without a password: an agent can open the vault"
        ;;
    esac
  done
fi
say
say "Next:"
say "  sudo sinai connections add shop --url postgres://reader@localhost/shop --env production"
say "  sudo sinai allow ${who:-USER} shop read"
say "  claude mcp add --scope user sinai -- sinai mcp"
say "  sinai doctor"
