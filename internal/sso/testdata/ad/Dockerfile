# An Active Directory for the tests (scripts/ssotest.sh): Samba as a domain controller, with the
# domain, two people and two groups made when the image is built. It needs no rights beyond an
# ordinary container's, as it keeps its file attributes in a file of its own.
FROM debian:trixie-slim
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    samba samba-ad-dc samba-ad-provision samba-dsdb-modules samba-vfs-modules winbind && rm -rf /var/lib/apt/lists/* /etc/samba/smb.conf
RUN samba-tool domain provision --realm=AD.EXAMPLE.COM --domain=AD --adminpass='Admin-pw-123' --server-role=dc \
      --dns-backend=NONE --host-name=dc1 --option="posix:eadb=/var/lib/samba/private/eadb.tdb" >/dev/null 2>&1 \
 && samba-tool user create reader 'Reader-pw-123' >/dev/null \
 && samba-tool user create kim 'Kim-pw-12345' --given-name=Kim --surname=Lee >/dev/null \
 && samba-tool user create sam 'Sam-pw-12345' --given-name=Sam --surname=Park >/dev/null \
 && samba-tool group add dcim-ops >/dev/null && samba-tool group add all-ops >/dev/null \
 && samba-tool group addmembers dcim-ops kim >/dev/null && samba-tool group addmembers all-ops dcim-ops >/dev/null
CMD ["samba", "-i", "-M", "single", "--debug-stdout"]
