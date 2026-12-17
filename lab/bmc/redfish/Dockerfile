# A pretend Redfish BMC: the DMTF Redfish Mockup Server serving one of the DMTF's public mockups
# over HTTPS, with the login check that the mockup server does not have by itself (serve.py).
#
# Build arguments:
#   MOCKUP  the mockup folder to serve, as named in the DMTF's Redfish-Publications repository
#   NAME    the host name, written into the certificate
#
# The certificate is made when the image is built, so each pretend BMC has its own and keeps it
# across restarts of the lab, as a real BMC does. Rebuilding the image makes a new one, as a
# replaced BMC board would.

# The official image of the mockup server, fixed at a release.
FROM dmtf/redfish-mockup-server:1.3.0 AS mockups
# The mockups come from the DMTF's repository fixed at one commit, so that a rebuild serves the
# same data and the tests can expect the same serial numbers.
ARG PUBLICATIONS=fa6d23d9709aef0aba4340ef6136d332a5c9f144
# Only the three mockups the lab serves are kept; the archive has thirty.
RUN mkdir /mockups \
 && curl -fsSL "https://github.com/DMTF/Redfish-Publications/archive/$PUBLICATIONS.tar.gz" \
  | tar -xz -C /mockups --strip-components=2 --wildcards \
      '*/mockups/public-rackmount1/*' \
      '*/mockups/public-liquid-cooled-server/*' \
      '*/mockups/public-catfish/*'

FROM dmtf/redfish-mockup-server:1.3.0
ARG MOCKUP
ARG NAME
COPY --from=mockups /mockups/${MOCKUP} /mockup
# A self-signed certificate, as BMCs ship with; dcimsum trusts it on first use and notices a
# change.
RUN openssl req -x509 -nodes -newkey rsa:2048 -sha256 -days 3650 \
      -subj "/CN=${NAME}" -addext "subjectAltName=DNS:${NAME}" \
      -keyout /etc/bmc-key.pem -out /etc/bmc-cert.pem 2>/dev/null
COPY serve.py /usr/src/app/serve.py
# serve.py starts the mockup server on LAB_PORT (443 when unset, where BMCs serve Redfish).
ENTRYPOINT ["python", "/usr/src/app/serve.py"]
HEALTHCHECK --interval=2s --timeout=3s --retries=30 \
  CMD curl -kfs "https://127.0.0.1:${LAB_PORT:-443}/redfish/v1/" >/dev/null || exit 1
