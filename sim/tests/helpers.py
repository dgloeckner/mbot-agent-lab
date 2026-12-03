"""Test helpers: load the bundled robot script in-process with fakes."""

import json
import pathlib
import random
import sys
import time
import types

HERE = pathlib.Path(__file__).resolve().parent
SIM = HERE.parent
ROOT = SIM.parent
EXAMPLES = ROOT / "docs" / "examples" / "protocol"

for p in (str(SIM / "fakes"), str(SIM), str(ROOT / "robot" / "tools")):
    if p not in sys.path:
        sys.path.insert(0, p)

import bundle  # noqa: E402
import simstate  # noqa: E402
from world import World  # noqa: E402


class MemoryClient:
    """In-memory stand-in for the robot's MQTTClient (robot/src/mqtt.py)."""

    instances = []

    def __init__(self, client_id, server, **kw):
        self.client_id = client_id
        self.cb = None
        self.published = []   # (topic, payload str, retain)
        self.incoming = []
        self.will = None
        self.closed = False
        MemoryClient.instances.append(self)

    def set_callback(self, f):
        self.cb = f

    def set_last_will(self, topic, msg, retain=False, qos=0):
        self.will = (topic, msg, retain)

    def connect(self, clean_session=True):
        return 0

    def subscribe(self, topic, qos=0):
        pass

    def publish(self, topic, msg, retain=False, qos=0):
        self.published.append((topic, msg, retain))

    def check_msg(self):
        if self.incoming:
            topic, payload = self.incoming.pop(0)
            self.cb(topic.encode(), payload.encode())

    def ping(self):
        pass

    def disconnect(self):
        self.closed = True

    def deliver(self, topic, obj):
        self.incoming.append((topic, json.dumps(obj)))

    def messages(self, suffix):
        return [json.loads(m) for t, m, _ in self.published if t.endswith("/" + suffix) and m.startswith("{")]


# The bundle's last line: starts the robot (robot/src/main.py). load_robot leaves
# it out; exec it in the returned namespace to start the robot as the firmware does.
ENTRY = "hw_on_start(main)"


def load_robot(world_spec, robot_id="mbot-1", noise=None, clock=time.monotonic):
    """Return the bundle namespace with world, config and MemoryClient installed.

    noise is a random.Random for realistic sensor noise, None for ideal sensors.
    """
    simstate.world = World(world_spec, robot_id, clock=clock, noise=noise)
    cfg = types.ModuleType("config")
    cfg.ROBOT_ID = robot_id
    cfg.WIFI_SSID = cfg.WIFI_PASSWORD = "sim"
    cfg.BROKER_HOST, cfg.BROKER_PORT, cfg.BROKER_TLS, cfg.BROKER_PASSWORD = "x", 1883, False, "pw"
    sys.modules["config"] = cfg

    source = bundle.bundle()
    body, last = source.rstrip().rsplit("\n", 1)
    assert last.strip() == ENTRY, "bundle must end with " + ENTRY
    ns = {"__name__": "robot_under_test"}
    exec(compile(body, "main.py", "exec"), ns)
    ns["MQTTClient"] = MemoryClient
    MemoryClient.instances = []
    return ns


class VirtualClock:
    """Simulated time in seconds: it only moves when someone sleeps on it."""

    def __init__(self):
        self.t = 0.0

    def __call__(self):
        return self.t

    def sleep(self, seconds):
        if seconds > 0:
            self.t += seconds


def example(name):
    return json.loads((EXAMPLES / name).read_text())


class SkillRun:
    """Runs the real robot script against a world and returns command results."""

    def __init__(self, spec, seed=1):
        simstate.call_time = False
        simstate.sleep = time.sleep
        self.ns = load_robot(spec, noise=random.Random(seed) if seed is not None else None)
        self.robot = self.ns["Robot"]()
        self.robot.iterate()
        self.client = MemoryClient.instances[-1]
        self.n = 0

    def hb(self):
        self.client.deliver("lab/mbot-1/hb", {"team": "t1", "owner": "Test", "name": "Scout", "color": "blue", "agent": "acting"})

    def settle(self, n=6):
        """Let the filters catch up, e.g. after moving the robot by hand.

        The robot reads the distance at most every 25 ms (SN_DIST_MS): every
        iteration here brings a new reading.
        """
        for _ in range(n):
            self.robot.iterate()
            time.sleep(0.03)

    def place(self, x, y, heading):
        """Put the robot somewhere else, as a teacher would."""
        world = simstate.world
        world.update()
        world.x, world.y, world.heading = float(x), float(y), float(heading)
        self.settle()

    def run(self, name, args, timeout=25):
        self.n += 1
        cid = "g-%d" % self.n
        self.hb()
        self.client.deliver("lab/mbot-1/cmd", {"id": cid, "name": name, "args": args})
        deadline = time.monotonic() + timeout
        last_hb = time.monotonic()
        while time.monotonic() < deadline:
            self.robot.iterate()
            for r in self.client.messages("result"):
                if r["id"] == cid:
                    return r
            if time.monotonic() - last_hb > 0.5:
                self.hb()
                last_hb = time.monotonic()
            time.sleep(0.01)
        raise AssertionError("%s did not finish within %ss" % (name, timeout))


# What one loop iteration costs besides the vendor calls: the script's own
# Python, MQTT and the display. Not measured on the robot (docs/measurements.md,
# "Stopping before an obstacle"); assumed.
LOOP_OVERHEAD_MS = 10


class TimedRun(SkillRun):
    """SkillRun with the robot's real timing, on a virtual clock.

    Every vendor call costs the time measured on the robot (simstate.CALL_MS),
    so one loop iteration takes as long as there and the sensors are read as
    rarely as there. The world, the robot script and the test share one
    VirtualClock: nothing waits for the wall clock, a run is as fast as the
    CPU allows and repeats exactly for a seed. The loop is paced like
    Robot.run. SkillRun (no call times, wall clock) remains for tests where
    the timing does not matter.
    """

    def __init__(self, spec, seed=1, overhead_ms=LOOP_OVERHEAD_MS):
        self.clock = clock = VirtualClock()
        self.overhead = overhead_ms / 1000.0
        self.ns = ns = load_robot(spec, noise=random.Random(seed) if seed is not None else None, clock=clock)
        simstate.call_time = True
        simstate.sleep = clock.sleep
        ns["ticks_ms"] = lambda: int(clock.t * 1000)
        ns["ticks_diff"] = lambda a, b: a - b
        ns["sleep_ms"] = lambda ms: clock.sleep(ms / 1000.0)
        self.robot = ns["Robot"]()
        self.last_hb = None  # heartbeats begin with the first command
        self.settle(8)  # switched on a moment ago: the filters have their readings
        self.client = MemoryClient.instances[-1]
        self.n = 0

    def hb(self):
        self.last_hb = self.clock.t
        SkillRun.hb(self)

    def iterate(self):
        """One loop iteration and the rest of LOOP_MS, as in Robot.run.

        The server's heartbeat comes twice a second, so the watchdog stays quiet
        however long a test lets the loop run.
        """
        if self.last_hb is not None and self.clock.t - self.last_hb > 0.5:
            self.hb()
        start = self.clock.t
        self.robot.iterate()
        self.clock.sleep(self.overhead)
        self.clock.sleep(self.ns["LOOP_MS"] / 1000.0 - (self.clock.t - start))

    def settle(self, n=6):
        for _ in range(n):
            self.iterate()

    def start(self, name, args):
        """Send a command without waiting for its result; returns the command ID."""
        self.n += 1
        cid = "g-%d" % self.n
        self.hb()
        self.client.deliver("lab/mbot-1/cmd", {"id": cid, "name": name, "args": args})
        return cid

    def result(self, cid, timeout=25, each=None):
        """Run the loop until the command's result arrives; each() runs after every iteration."""
        deadline = self.clock.t + timeout
        while self.clock.t < deadline:
            self.iterate()
            if each:
                each()
            for r in self.client.messages("result"):
                if r["id"] == cid:
                    return r
        raise AssertionError("%s did not finish within %ss" % (cid, timeout))

    def run(self, name, args, timeout=25):
        return self.result(self.start(name, args), timeout)
