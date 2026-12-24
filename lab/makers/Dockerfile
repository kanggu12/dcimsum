# Pretend PDUs, UPSes, cooling units and room sensors that answer SNMP. They are those of the unit tests, which the
# compose file passes in beside this folder.
FROM golang:1.26 AS build
WORKDIR /src
COPY --from=agent . internal/snmp/agent
COPY main.go lab/makers/
RUN go mod init github.com/kanggu12/dcimsum && CGO_ENABLED=0 go build -o /lab-makers ./lab/makers

FROM scratch
COPY --from=build /lab-makers /lab-makers
ENTRYPOINT ["/lab-makers"]
HEALTHCHECK --interval=2s --timeout=3s --retries=30 CMD ["/lab-makers", "check"]
