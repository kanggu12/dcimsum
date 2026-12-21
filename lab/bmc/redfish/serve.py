"""Run the DMTF Redfish Mockup Server with the login rules of a real BMC.

The mockup server answers every request without asking who calls, and lets anyone change its
data. A BMC does neither: it refuses requests that carry no session token or password, and it has
only a few session slots. This wrapper adds that much, so that the tests can see a wrong password
refused and can see that every session dcimsum opened was closed again. It refuses every change,
but for a BMC with LAB_ORDERS set: that one has a machine, in memory only, that can be turned on,
off and around.

Settings come from the environment:
  LAB_USER, LAB_PASSWORD  the one account (lab-only, made up)
  LAB_PORT                the HTTPS port, 443 when unset
  LAB_MAX_SESSIONS        session slots, 4 when unset (real BMCs have 4 to 16)
  LAB_ORDERS              take orders for the machine and the BMC when set
  LAB_SERIAL              the machine's serial number, the mockup's when unset
  LAB_LEAKS               the id of a chassis that has two leak detectors, both dry
"""

import base64
import datetime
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


class Machine:
    """What a BMC that takes orders changes: the power, the boot override, the light, itself."""

    # Seconds until an order shows, as on a machine whose operating system has something to
    # close. A real one takes minutes; the tests need not.
    SHUTDOWN, RESTART = 3, 2
    # A BMC that restarts still answers for a moment, and then does not.
    LEAVES, AWAY = 1, 6

    def __init__(self):
        self.power, self.next, self.at = "On", None, 0
        self.last_reset = "2026-01-05T09:00:00+00:00"
        self.boot = {"BootSourceOverrideTarget": "None", "BootSourceOverrideEnabled": "Disabled"}
        self.led = "Off"
        self.gone_from = self.gone_until = 0

    def settle(self):
        """Lets what was ordered happen once its time has come."""
        if self.next and time.monotonic() >= self.at:
            # Every start uses up a boot override that is for once.
            if self.next == "On" and self.boot["BootSourceOverrideEnabled"] == "Once":
                self.boot = {"BootSourceOverrideTarget": "None", "BootSourceOverrideEnabled": "Disabled"}
            if self.next == "On":
                self.last_reset = datetime.datetime.now(datetime.timezone.utc).isoformat()
            self.power, self.next = self.next, None

    def then(self, power, seconds):
        self.next, self.at = power, time.monotonic() + seconds

    def reset(self, kind):
        """Does a ComputerSystem.Reset; False when it cannot in the state the machine is in."""
        self.settle()
        on = self.power == "On"
        if kind in ("On", "ForceOn"):
            if on:
                return False
            self.then("On", 1)
        elif not on:
            return False
        elif kind == "ForceOff":
            self.then("Off", 0)
        elif kind == "GracefulShutdown":
            self.then("Off", self.SHUTDOWN)
        elif kind in ("GracefulRestart", "ForceRestart"):
            self.then("On", self.RESTART)
        else:
            return False
        return True

    def away(self):
        """Whether the BMC is restarting and answers nobody."""
        return self.gone_from <= time.monotonic() < self.gone_until


machine = Machine() if os.environ.get("LAB_ORDERS") else None

# The chassis that has leak detectors, for a BMC with LAB_LEAKS set to its id: a moisture sensor
# under it and a float switch on its coolant reservoir, both dry. They are those of the DMTF's
# public-cooling-unit mockup (fixed at the commit of the Dockerfile), moved onto this chassis.
LEAKS = os.environ.get("LAB_LEAKS", "")


def leak_documents(chassis):
    """The detectors' documents, by the end of the file path the mockup server looks them up at."""
    base = "/redfish/v1/Chassis/" + chassis + "/LeakDetectors"

    def detector(ident, kind, name, label, reference, reaction):
        return {
            "@odata.id": base + "/" + ident,
            "@odata.type": "#LeakDetector.v1_6_1.LeakDetector",
            "CriticalReactionType": reaction,
            "DetectorState": "OK",
            "Id": ident,
            "LeakDetectorType": kind,
            "Location": {"PartLocation": {"Reference": reference, "ServiceLabel": label}},
            "Name": name,
            "PhysicalContext": "Chassis",
            "ReactionDelaySeconds": 15 if kind == "Moisture" else 0,
            "Status": {"Health": "OK", "State": "Enabled"},
            "WarningReactionType": "None",
        }

    return {
        "/Chassis/" + chassis + "/LeakDetectors/index.json": {
            "@odata.id": base,
            "@odata.type": "#LeakDetectorCollection.LeakDetectorCollection",
            "Members": [{"@odata.id": base + "/Moisture"}, {"@odata.id": base + "/Overflow"}],
            "Members@odata.count": 2,
            "Name": "Leak Detector Collection",
        },
        "/Chassis/" + chassis + "/LeakDetectors/Moisture/index.json": detector(
            "Moisture", "Moisture", "Moisture Leak Detector", "Chassis Moisture Detector", "Bottom", "ForceOff"
        ),
        "/Chassis/" + chassis + "/LeakDetectors/Overflow/index.json": detector(
            "Overflow", "FloatSwitch", "Fluid Level Overflow", "Reservoir Overflow Switch", "Top", "None"
        ),
    }


leaks = leak_documents(LEAKS) if LEAKS else {}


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

    def get_cached_link(self, path):
        # The leak detectors of a BMC that has them, laid over the mockup where the server looks
        # documents up, so that a request with $expand finds them as well as one without.
        if leaks:
            at = "/" + "/".join(p for p in path.split("/") if p)
            for end, doc in leaks.items():
                if at.endswith(end):
                    return True, json.loads(json.dumps(doc))
            if at.endswith("/Chassis/" + LEAKS + "/index.json"):
                found, doc = super().get_cached_link(path)
                if found:
                    doc = dict(doc, LeakDetectors={"@odata.id": "/redfish/v1/Chassis/" + LEAKS + "/LeakDetectors"})
                return found, doc
        return super().get_cached_link(path)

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

    def handle_one_request(self):
        # A BMC that is restarting hangs up on whoever calls.
        if machine and machine.away():
            self.close_connection = True
            return
        super().handle_one_request()

    def order(self, path, body):
        """Carries out an action or a change on a BMC that takes orders."""
        try:
            body = json.loads(body or b"{}")
        except ValueError:
            return self.send_error_body(400, "MalformedJSON", "The request body was not JSON.")
        if path.endswith("/Actions/ComputerSystem.Reset"):
            if not machine.reset(body.get("ResetType")):
                return self.send_error_body(409, "ResourceInStandby", "The machine is not in a state for this.")
        elif path.endswith("/Actions/Manager.Reset"):
            now = time.monotonic()
            machine.gone_from, machine.gone_until = now + machine.LEAVES, now + machine.LEAVES + machine.AWAY
            # Its sessions do not outlive it.
            sessions.clear()
        elif self.command == "PATCH" and path.rsplit("/", 1)[0] == "/redfish/v1/Systems":
            machine.boot.update(body.get("Boot", {}))
            if machine.boot["BootSourceOverrideEnabled"] == "Disabled":
                machine.boot["BootSourceOverrideTarget"] = "None"
            machine.led = body.get("IndicatorLED", machine.led)
        else:
            return self.send_error_body(405, "OperationNotAllowed", "This lab BMC does not take this.")
        self.send_response(204)
        self.end_headers()

    def system(self):
        """The machine's document, as the mockup has it but for what can change."""
        _, doc = self.get_cached_link(self.construct_path(self.path, "index.json"))
        machine.settle()
        doc = dict(doc, PowerState=machine.power, LastResetTime=machine.last_reset, IndicatorLED=machine.led)
        doc["Boot"] = dict(doc["Boot"], **machine.boot)
        doc["SerialNumber"] = os.environ.get("LAB_SERIAL") or doc["SerialNumber"]
        # What the machine can do, whatever the mockup says.
        reset = dict(doc["Actions"]["#ComputerSystem.Reset"])
        reset["ResetType@Redfish.AllowableValues"] = ["On", "ForceOff", "GracefulShutdown", "GracefulRestart", "ForceRestart"]
        doc["Actions"] = {"#ComputerSystem.Reset": reset}
        return self.send_json(200, doc)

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
        if machine and path.rsplit("/", 1)[0] == "/redfish/v1/Systems":
            return self.system()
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
            if machine:
                return self.order(path, body)
            # Actions (reset, clear log) and new members are writes; this BMC refuses them all.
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
        # Read before anything is answered, as the next request on the connection follows it.
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if not self.signed_in():
            return self.refuse()
        if machine:
            return self.order(clean(self.path), body)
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
