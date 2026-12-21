# A Slurm cluster in one container: the controller, two compute nodes that are at work, two that are
# in its settings and do not exist, and an SSH server to sign in to, as on the login node of a
# cluster. Accounts: ops / Lab-Slurm-Pass1, which may read and run jobs, and slurm / Lab-Slurm-Pass2,
# the SlurmUser, which may also drain and resume nodes (lab-only, made up).
FROM debian:13-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends slurm-wlm munge openssh-server \
 && rm -rf /var/lib/apt/lists/* \
 && useradd -m -s /bin/bash ops && echo 'ops:Lab-Slurm-Pass1' | chpasswd \
 && mkdir -p /home/slurm && chown slurm /home/slurm && usermod -d /home/slurm -s /bin/bash slurm \
 && echo 'slurm:Lab-Slurm-Pass2' | chpasswd \
 && mkdir -p /run/sshd /run/munge /var/spool/slurmctld /var/spool/slurmd \
 && chown munge /run/munge && chown slurm /var/spool/slurmctld
COPY slurm.conf cgroup.conf /etc/slurm/
COPY start.sh /usr/local/bin/start.sh
EXPOSE 22
CMD ["/usr/local/bin/start.sh"]
# The nodes that work are there once the controller says so.
HEALTHCHECK --interval=2s --timeout=5s --retries=60 \
  CMD scontrol --oneliner show node lab1 | grep -Eq 'State=(IDLE|MIXED|ALLOCATED)'
