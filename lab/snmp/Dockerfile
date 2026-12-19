# A pretend switch or PDU that answers SNMP. Its device is the one of the unit tests, which the
# compose file passes in beside this folder.
FROM golang:1.26 AS build
WORKDIR /src
COPY --from=agent . internal/snmp/agent
COPY main.go lab/snmp/
RUN go mod init github.com/kanggu12/dcimsum && CGO_ENABLED=0 go build -o /lab-snmp ./lab/snmp

FROM scratch
COPY --from=build /lab-snmp /lab-snmp
ENTRYPOINT ["/lab-snmp"]
HEALTHCHECK --interval=2s --timeout=3s --retries=30 CMD ["/lab-snmp", "check"]
