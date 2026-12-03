"""The loop with the robot's real call times: what an iteration costs, what is
read how often, and that turns and drives still land on target.

On the robot the slow vendor calls set the pace (docs/measurements.md): battery
33 ms, motor power 32 ms per motor, wheel encoders 27 ms per wheel, RGB 110 ms
per probe. The loop reads the battery only while the robot stands, one motor's
power every SN_PWR_MS and one wheel per step, carrying the other wheel forward
with the speed it is told. TimedRun charges the call times on a virtual clock.
"""

import math
import unittest

from helpers import SkillRun, TimedRun, simstate  # sets up the import path to the fakes
from test_stopping import calibrate

import cyberpi  # noqa: E402
import mbot2  # noqa: E402

OPEN = {"walls": [[-200, -200, 200, -200], [200, -200, 200, 200], [200, 200, -200, 200], [-200, 200, -200, -200]],
        "start": {"x": 0, "y": 0, "heading": 0}}
# Tolerances as in test_turn_precision.py, which runs the ideal 40 Hz loop.
TURN_TOLERANCE_DEG = 3
DRIVE_TOLERANCE_CM = 1


class Count:
    """Counts the calls of a fake vendor function while it is in place."""

    def __init__(self, module, name):
        self.module, self.name, self.orig = module, name, getattr(module, name)
        self.calls = []

    def __enter__(self):
        setattr(self.module, self.name, lambda *a: self.calls.append(a) or self.orig(*a))
        return self.calls

    def __exit__(self, *exc):
        setattr(self.module, self.name, self.orig)


def drive_iterations(run, n=30):
    """Mean time of a loop iteration during a long drive, in ms."""
    cid = run.start("drive", {"cm": 150, "speed": 40})
    run.iterate()
    t0 = run.clock.t
    for _ in range(n):
        run.iterate()
    ms = (run.clock.t - t0) / n * 1000
    run.run("stop", {})
    return ms


class IterationTest(unittest.TestCase):
    def setUp(self):
        self.run_ = TimedRun(dict(OPEN, start={"x": -150, "y": -150, "heading": 0}), seed=None)

    def test_iteration_during_a_drive(self):
        # One wheel (27.5 ms), a motor's power every 120 ms (32 ms), the fast calls
        # and the 10 ms the test charges for everything not measured.
        ms = drive_iterations(self.run_)
        self.assertGreater(ms, 50)
        self.assertLess(ms, 75, "was about 130 ms with battery, power and both wheels in every iteration")

    def test_iteration_with_calibrated_colors(self):
        # RGB of four probes costs 440 ms; nothing here makes that shorter.
        calibrate(self.run_)
        self.assertGreater(drive_iterations(self.run_, 8), 440)

    def test_battery_is_not_read_while_a_motor_runs(self):
        run = self.run_
        with Count(cyberpi, "get_battery") as calls:
            run.run("drive", {"cm": 100})
            run.run("turn", {"deg": 180})
            self.assertEqual(calls, [])
            t0 = run.clock.t
            while run.clock.t - t0 < 150:
                run.iterate()
            self.assertIn(len(calls), (2, 3), "standing: about once a minute")
        simstate.battery = 12
        t0 = run.clock.t
        while run.clock.t - t0 < 70:
            run.iterate()
        self.assertEqual(run.client.messages("state")[-1]["battery"], 12)
        self.assertIn("battery_low", [e["kind"] for e in run.client.messages("event")])

    def test_motor_power_is_read_every_while(self):
        run = self.run_
        with Count(mbot2, "EM_get_power") as calls:
            cid = run.start("drive", {"cm": 150, "speed": 40})
            run.iterate()
            del calls[:]
            t0 = run.clock.t
            while run.clock.t - t0 < 2.4:
                run.iterate()
            run.run("stop", {})
        gap = run.ns["SN_PWR_MS"] / 1000.0
        self.assertLessEqual(len(calls), 2.4 / gap + 1)
        self.assertGreaterEqual(len(calls), 2.4 / (gap + 0.075), "at least once per SN_PWR_MS and iteration")
        ports = [c[0] for c in calls[:20]]
        self.assertEqual(ports[:4], [ports[0], ports[1]] * 2, "both motors, in turns")
        self.assertNotEqual(ports[0], ports[1])

    def test_a_step_reads_one_wheel(self):
        run = self.run_
        with Count(mbot2, "EM_get_angle") as calls:
            cid = run.start("drive", {"cm": 150, "speed": 40})
            run.iterate()
            run.iterate()
            del calls[:]
            for _ in range(10):
                run.iterate()
            self.assertEqual([c[0] for c in calls], ["EM1", "EM2"] * 5 if calls[0][0] == "EM1" else ["EM2", "EM1"] * 5)
            run.run("stop", {})


class PrecisionTest(unittest.TestCase):
    """One wheel per step, the other carried forward: turns and drives land where they did
    with both wheels read, and the result is a reading of both."""

    def test_turns_and_drives_land_on_target(self):
        for seed in (1, 2, 3):
            run = TimedRun(OPEN, seed=seed)
            w = simstate.world
            for deg in (90, 180, -90, -180, 45):
                with self.subTest(seed=seed, deg=deg):
                    w.update()
                    before = w.heading
                    res = run.run("turn", {"deg": deg})
                    w.update()
                    err = (w.heading - before - deg + 180) % 360 - 180
                    self.assertLess(abs(err), TURN_TOLERANCE_DEG, res)
                    self.assertLess(abs(res["data"]["turned_deg"] - (deg + err)), 1.5, res)
            for cm, speed in ((20, 40), (30, 80), (-15, 40), (50, 60)):
                with self.subTest(seed=seed, cm=cm, speed=speed):
                    w.update()
                    x, y = w.x, w.y
                    res = run.run("drive", {"cm": cm, "speed": speed})
                    w.update()
                    actual = math.hypot(w.x - x, w.y - y)
                    self.assertLess(abs(actual - abs(cm)), DRIVE_TOLERANCE_CM, res)
                    self.assertLess(abs(res["data"]["driven_cm"] - actual), 0.3, res)

    def test_arc_and_scan(self):
        run = TimedRun(OPEN, seed=4)
        w = simstate.world
        res = run.run("drive_arc", {"radius_cm": 30, "deg": 90})
        w.update()
        self.assertEqual(res["reason"], "done", res)
        self.assertLess(abs(w.heading - 90), 4, res)
        self.assertAlmostEqual(res["data"]["driven_cm"], math.pi * 30 / 2, delta=2.5)
        before = w.heading
        res = run.run("scan", {"from_deg": -60, "to_deg": 60, "face": "start"})
        w.update()
        self.assertEqual(res["reason"], "done", res)
        self.assertLess(abs((w.heading - before + 180) % 360 - 180), TURN_TOLERANCE_DEG, res)

    def test_far_apart_steps_read_both_wheels(self):
        # With calibrated colors a step comes every half second: too long to carry a wheel forward.
        run = TimedRun(OPEN, seed=None)
        calibrate(run)
        with Count(mbot2, "EM_get_angle") as calls:
            cid = run.start("drive", {"cm": 150, "speed": 40})
            for _ in range(3):
                run.iterate()
            del calls[:]
            for _ in range(4):
                run.iterate()
            self.assertEqual([c[0] for c in calls], ["EM1", "EM2"] * 4)
            run.run("stop", {})


class UntimedTest(unittest.TestCase):
    def test_untimed_runs_charge_nothing(self):
        run = SkillRun({"walls": OPEN["walls"], "start": {"x": 0, "y": 0, "heading": 0}}, seed=None)
        self.assertFalse(simstate.call_time)
        run.settle(1)


if __name__ == "__main__":
    unittest.main()
