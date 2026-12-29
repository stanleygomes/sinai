# A small machine with systemd and sudo, where Sinai is installed for real.
FROM ubuntu:26.04
RUN apt-get update && apt-get install -y --no-install-recommends systemd sudo sudo-rs sqlite3 python3 util-linux openssh-server openssh-client
RUN useradd -m -s /bin/bash agente && useradd -m -s /bin/bash outro \
 && useradd -m -s /bin/bash dono && echo dono:dono | chpasswd && usermod -aG sudo dono
# Only the cgroup of this container becomes writable: no --privileged.
CMD ["/bin/sh", "-c", "mount -o remount,rw /sys/fs/cgroup && exec /lib/systemd/systemd"]
