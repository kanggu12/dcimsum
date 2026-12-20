# A pretend IPMI BMC: OpenIPMI's simulator, ipmi_sim, answering IPMI 2.0 (RMCP+) on UDP 623 with
# the sensors, FRU data and event log of lab.emu.

# The FRU data is binary with checksums; a short script writes it.
FROM python:3.13-slim AS fru
COPY fru.py /fru.py
RUN python /fru.py /fru.bin

FROM debian:12-slim
# openipmi has ipmi_sim and sdrcomp; iproute2 lets lan-control read the container's address;
# socat joins the serial port to a terminal.
RUN apt-get update \
 && apt-get install -y --no-install-recommends openipmi iproute2 socat \
 && rm -rf /var/lib/apt/lists/*
COPY lan.conf lab.emu lab.sdrs lab.sel chassis-control lan-control serial start.sh /etc/ipmi-lab/
COPY --from=fru /fru.bin /etc/ipmi-lab/fru.bin
# The SDRs are compiled once here; start.sh puts them where ipmi_sim reads them. -8 writes the
# names as plain 8-bit ASCII, as real BMCs do; without it sdrcomp packs short names into 6-bit
# characters with a length byte that disagrees with them.
RUN sdrcomp -8 -o /etc/ipmi-lab/sdr.20.main /etc/ipmi-lab/lab.sdrs
ENTRYPOINT ["/etc/ipmi-lab/start.sh"]
# rmcp_ping prints the address when an RMCP presence pong comes back, and nothing otherwise.
HEALTHCHECK --interval=2s --timeout=3s --retries=30 \
  CMD rmcp_ping -t 1 127.0.0.1 | grep -q IPMI
