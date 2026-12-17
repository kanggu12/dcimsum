"""Run the DMTF Redfish Mockup Server with the login rules of a real BMC.

The mockup server answers every request without asking who calls, and lets anyone change its
data. A BMC does neither: it refuses requests that carry no session token or password, it has
only a few session slots, and dcimsum only ever reads from it. This wrapper adds that much, so
that the tests can see a wrong password refused, can see that every session dcimsum opened was
closed again, and would see a write fail.

Settings come from the environment:
  LAB_USER, LAB_PASSWORD  the one account (lab-only, made up)
  LAB_PORT                the HTTPS port, 443 when unset
  LAB_MAX_SESSIONS        session slots, 4 when unset (real BMCs have 4 to 16)
"""

import base64
import hmac
import json
import os
import secrets
import sys
import time

# The mockup server's own module, from the official image.
sys.path.insert(0, "/usr/src/app")
import redfishMockupServer as rms  # noqa: E402

USER = os.environ["LAB_USER"]
PASSWORD = os.environ["LAB_PASSWORD"]
MAX_SESSIONS = int(os.environ.get("LAB_MAX_SESSIONS", "4"))
# Idle sessions expire after 30 minutes, as on many BMCs; a client that forgets to log out fills
# the slots until then.
SESSION_IDLE_SECONDS = 30 * 60

SESSIONS = "/redfish/v1/SessionService/Sessions"
# The Redfish specification lets these be read without signing in; clients find the service
# through them.
OPEN_PATHS = {"/redfish", "/redfish/v1", "/redfish/v1/odata", "/redfish/v1/$metadata"}

# Session id -> [token, last use]. The server handles one request at a time, so no lock.
sessions = {}


def clean(path):
    """The path without query and trailing slash, as the server compares paths."""
    return path.split("?", 1)[0].split("#", 1)[0].rstrip("/") or "/"


def expire():
    """Drops sessions that have been idle too long."""
    now = time.monotonic()
    for sid in [s for s, (_, used) in sessions.items() if now - used > SESSION_IDLE_SECONDS]:
        del sessions[sid]


class Handler(rms.RfMockupServer):
    """The mockup server's handler with a login check in front of it."""

    def send_json(self, code, body, headers=()):
        data = json.dumps(body, indent=4).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("OData-Version", "4.0")
        self.send_header("Content-Length", str(len(data)))
        for k, v in headers:
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(data)

    def send_error_body(self, code, message_id, message):
        # The error body of the Redfish specification, with a Base registry message id.
        self.send_json(
            code,
            {
                "error": {
                    "code": "Base.1.8." + message_id,
                    "message": message,
                    "@Message.ExtendedInfo": [{"MessageId": "Base.1.8." + message_id, "Message": message}],
                }
            },
        )

    def signed_in(self):
        """Tells whether the request carries a live session token or the right password."""
        expire()
        token = self.headers.get("X-Auth-Token")
        if token:
            for sid, entry in sessions.items():
                if hmac.compare_digest(token, entry[0]):
                    entry[1] = time.monotonic()
                    return True
            return False
        auth = self.headers.get("Authorization", "")
        if auth.startswith("Basic "):
            try:
                user, _, password = base64.b64decode(auth[6:]).decode().partition(":")
            except ValueError:
                return False
            return hmac.compare_digest(user, USER) and hmac.compare_digest(password, PASSWORD)
        return False

    def refuse(self):
        self.send_error_body(401, "NoValidSession", "There is no valid session established with the implementation.")

    def session_resource(self, sid):
        return {
            "@odata.id": SESSIONS + "/" + sid,
            "@odata.type": "#Session.v1_7_0.Session",
            "Id": sid,
            "Name": "User Session",
            "UserName": USER,
        }

    def do_GET(self):
        path = clean(self.path)
        if path in OPEN_PATHS:
            return super().do_GET()
        if not self.signed_in():
            return self.refuse()
        # The session collection is this wrapper's, not the mockup's static one, so that it lists
        # the sessions that are really open.
        if path == SESSIONS:
            return self.send_json(
                200,
                {
                    "@odata.id": SESSIONS,
                    "@odata.type": "#SessionCollection.SessionCollection",
                    "Name": "Session Collection",
                    "Members": [{"@odata.id": SESSIONS + "/" + sid} for sid in sessions],
                    "Members@odata.count": len(sessions),
                },
            )
        if path.startswith(SESSIONS + "/"):
            sid = path[len(SESSIONS) + 1 :]
            if sid in sessions:
                return self.send_json(200, self.session_resource(sid))
            return self.send_error_body(404, "ResourceNotFound", "The requested resource was not found.")
        return super().do_GET()

    def do_HEAD(self):
        if clean(self.path) not in OPEN_PATHS and not self.signed_in():
            self.send_response(401)
            self.end_headers()
            return
        return super().do_HEAD()

    def do_POST(self):
        path = clean(self.path)
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length) if length else b""
        if path != SESSIONS:
            if not self.signed_in():
                return self.refuse()
            # Actions (reset, clear log) and new members are writes; the lab refuses them all.
            return self.send_error_body(405, "OperationNotAllowed", "This lab BMC is read-only.")
        try:
            login = json.loads(body or b"{}")
        except ValueError:
            return self.send_error_body(400, "MalformedJSON", "The request body was not JSON.")
        user = str(login.get("UserName", ""))
        password = str(login.get("Password", ""))
        if not (hmac.compare_digest(user, USER) and hmac.compare_digest(password, PASSWORD)):
            return self.send_error_body(401, "ResourceAtUriUnauthorized", "The user name or password is not right.")
        expire()
        if len(sessions) >= MAX_SESSIONS:
            # What BMCs answer when every slot is taken.
            return self.send_error_body(503, "SessionLimitExceeded", "The session establishment failed due to the number of simultaneous sessions exceeding the limit of the implementation.")
        sid = secrets.token_hex(8)
        sessions[sid] = [secrets.token_hex(16), time.monotonic()]
        return self.send_json(
            201,
            self.session_resource(sid),
            headers=[("Location", SESSIONS + "/" + sid), ("X-Auth-Token", sessions[sid][0])],
        )

    def do_DELETE(self):
        if not self.signed_in():
            return self.refuse()
        path = clean(self.path)
        if path.startswith(SESSIONS + "/"):
            sid = path[len(SESSIONS) + 1 :]
            if sid in sessions:
                del sessions[sid]
                self.send_response(204)
                self.end_headers()
                return
            return self.send_error_body(404, "ResourceNotFound", "The requested resource was not found.")
        return self.send_error_body(405, "OperationNotAllowed", "This lab BMC is read-only.")

    def do_PATCH(self):
        if not self.signed_in():
            return self.refuse()
        return self.send_error_body(405, "OperationNotAllowed", "This lab BMC is read-only.")

    def do_PUT(self):
        self.do_PATCH()


if __name__ == "__main__":
    # The mockup server builds its HTTP server from this module-level name.
    rms.RfMockupServer = Handler
    sys.argv = [
        "redfishMockupServer.py",
        "-H", "0.0.0.0",
        "-p", os.environ.get("LAB_PORT", "443"),
        # The DMTF mockups are in the short form (no redfish/v1 folders).
        "-S", "-D", "/mockup",
        "-s", "--cert", "/etc/bmc-cert.pem", "--key", "/etc/bmc-key.pem",
    ]
    rms.main()
