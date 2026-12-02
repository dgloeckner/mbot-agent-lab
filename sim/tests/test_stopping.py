"""Forward motions stop before an obstacle, with the timing of the real robot.

On the robot a vendor call takes time (docs/measurements.md): a loop iteration
during a drive costs far more than the 25 ms it aims for, with calibrated
colors several times as much, and the ultrasonic sensor is blind to what is
too near: such a wall reads 300, like free space. TimedRun charges those times
on a virtual clock. With one distance reading per iteration the median never
dropped before the readings turned to 300, and the robot drove into the wall.
"""

import random
import unittest

from helpers import SkillRun, TimedRun, load_robot, simstate
import world as simworld

WALL_Y = 300


def box(w, h):
    return [[0, 0, w, 0], [w, 0, w, h], [w, h, 0, h], [0, h, 0, 0]]


def gap():
    """True distance from the ultrasonic sensor to the wall ahead (heading 0)."""
    w = simstate.world
    w.update()
    return WALL_Y - w.y - simworld.SENSOR_FRONT_CM


def calibrate(run):
    """References as calibrate_colors finds them: each surface under this robot's color cast."""
    w = simstate.world
    one = [[int(min(255, c * t)) for c, t in zip(simworld.SURFACE_RGB[name], w.tint)]
           for name in ("white", "black", "red", "yellow", "green", "blue")]
    run.robot.sense.set_refs({p: one for p in simworld.PROBES})
    run.settle(4)


def approach(speed, calibrated, seed, args, start_gap=70, blind_cm=None):
    spec = {"walls": box(200, WALL_Y), "start": {"x": 100, "y": WALL_Y - simworld.SENSOR_FRONT_CM - start_gap, "heading": 0}}
    run = TimedRun(spec, seed=seed)
    if blind_cm:
        simstate.world.blind_cm = blind_cm
    if calibrated:
        calibrate(run)
    simstate.world.bumped = False
    return run, run.run("drive_until", dict(args, max_cm=200, speed=speed))


CASES = [(speed, calibrated, seed) for speed in (40, 80) for calibrated in (False, True) for seed in (1, 2, 3)]


class StopBeforeWallTest(unittest.TestCase):
    def test_stop_below_cm_stops_with_a_gap(self):
        for speed, calibrated, seed in CASES:
            with self.subTest(speed=speed, calibrated=calibrated, seed=seed):
                run, res = approach(speed, calibrated, seed, {"stop_below_cm": 10, "stop_on_color": "not_white"})
                self.assertEqual((res["ok"], res["reason"]), (True, "wall"), res)
                self.assertFalse(simstate.world.bumped, res)
                # At rest about where it was asked to stop, clear of the blind zone.
                self.assertGreater(gap(), 6.5, res)
                self.assertLess(gap(), 15, res)
                self.assertAlmostEqual(res["data"]["distance_cm"], gap(), delta=2, msg=res)

    def test_reflex_alone_stops_with_a_gap(self):
        for speed, calibrated, seed in CASES:
            with self.subTest(speed=speed, calibrated=calibrated, seed=seed):
                run, res = approach(speed, calibrated, seed, {})
                self.assertEqual((res["ok"], res["reason"]), (False, "obstacle"), res)
                self.assertFalse(simstate.world.bumped, res)
                self.assertGreater(gap(), 5, res)
                self.assertLess(gap(), 13, res)
                self.assertAlmostEqual(res["data"]["distance_cm"], gap(), delta=2, msg=res)

    def test_a_larger_blind_zone_than_assumed(self):
        # Where the blind zone begins is not measured (between 5 and 20 cm). If
        # it reaches beyond the stop distance, the readings turn to 300 while
        # the last ones before were near: that is "too near", not "free".
        for speed, calibrated, seed in CASES:
            with self.subTest(speed=speed, calibrated=calibrated, seed=seed):
                run, res = approach(speed, calibrated, seed, {}, blind_cm=14)
                self.assertEqual((res["ok"], res["reason"]), (False, "obstacle"), res)
                self.assertFalse(simstate.world.bumped, res)
                self.assertLess(res["data"]["distance_cm"], 20, res)

    def test_slow_loop_iterations(self):
        # The time of an iteration besides the vendor calls (MQTT, display, the
        # script itself) is not measured: the stop must not depend on it.
        for overhead in (0, 40):
            for speed in (40, 80):
                with self.subTest(overhead=overhead, speed=speed):
                    spec = {"walls": box(200, WALL_Y), "start": {"x": 100, "y": WALL_Y - 77, "heading": 0}}
                    run = TimedRun(spec, seed=5, overhead_ms=overhead)
                    simstate.world.bumped = False
                    res = run.run("drive_until", {"max_cm": 200, "stop_below_cm": 10, "speed": speed})
                    self.assertEqual(res["reason"], "wall", res)
                    self.assertFalse(simstate.world.bumped, res)
                    self.assertGreater(gap(), 6.5, res)


class BlindZoneTest(unittest.TestCase):
    def drive_into_blind_zone(self, seed):
        """Something is put 11 cm before the driving robot; its sensor is blind below 8 cm.

        The robot stops for it and comes to rest inside the blind zone, where
        every reading is 300.
        """
        spec = {"walls": box(200, 400), "start": {"x": 100, "y": 50, "heading": 0}}
        run = TimedRun(spec, seed=seed)
        w = simstate.world
        w.blind_cm = 8
        w.bumped = False

        def put_down():
            if w.y > 100 and len(w.walls) == 4:
                y = w.y + simworld.SENSOR_FRONT_CM + 11
                w.walls.append((60, y, 140, y))

        res = run.result(run.start("drive", {"cm": 200, "speed": 40}), each=put_down)
        w.update()
        self.wall_gap = w.walls[4][1] - w.y - simworld.SENSOR_FRONT_CM
        return run, res

    def test_robot_in_the_blind_zone_does_not_see_free_space(self):
        for seed in (1, 2, 3):
            with self.subTest(seed=seed):
                run, res = self.drive_into_blind_zone(seed)
                w = simstate.world
                self.assertEqual((res["ok"], res["reason"]), (False, "obstacle"), res)
                self.assertFalse(w.bumped, res)
                self.assertLess(self.wall_gap, 8, "the test wants the robot inside the blind zone")
                self.assertEqual(w.echo_cm() if not w.rng else 300, 300)
                self.assertLess(res["data"]["distance_cm"], 20, res)
                run.settle(40)
                self.assertLess(run.client.messages("state")[-1]["distance_cm"], 20)
                events = [e["kind"] for e in run.client.messages("event")]
                self.assertNotIn("obstacle_clear", events)
                # It does not drive on into the wall ...
                again = run.run("drive", {"cm": 20})
                self.assertEqual((again["ok"], again["reason"]), (False, "obstacle"), again)
                self.assertFalse(w.bumped)
                # ... and believes the sensor again once it has backed out.
                self.assertEqual(run.run("drive", {"cm": -15})["reason"], "done")
                run.settle(10)
                state = run.client.messages("state")[-1]
                self.assertAlmostEqual(state["distance_cm"], self.wall_gap + 15, delta=3)

    def test_filter_reads_too_near_only_after_driving_forward(self):
        ns = load_robot({"walls": box(100, 100), "start": {"x": 50, "y": 50, "heading": 0}})
        t = [0]
        ns["ticks_ms"] = lambda: t[0]

        def feed(sense, readings):
            out = []
            for r in readings:
                t[0] += 40
                out.append(sense.distance(r))
            return out

        near = [14, 13, 12, 11, 10, 9, 8]
        # Driving forward: near, then nothing in sight. The wall did not go away.
        sense = ns["Sense"]()
        ns["hw_motors"](40, 40)
        self.assertEqual(feed(sense, near + [300] * 8)[-5:], [0] * 5)
        # A single ghost echo before free space is not a wall that came too near.
        sense = ns["Sense"]()
        self.assertTrue(all(v == 300 for v in feed(sense, [300] * 7 + [6, 300, 300, 5, 300, 300, 300])))
        # Seeing something again ends it, and so does turning away or backing up.
        sense = ns["Sense"]()
        self.assertEqual(feed(sense, near + [300] * 5 + [9] * 4)[-1], 9)
        for left, right in ((30, -30), (-40, -40)):
            sense = ns["Sense"]()
            ns["hw_motors"](40, 40)
            self.assertEqual(feed(sense, near + [300] * 5)[-1], 0)
            ns["hw_motors"](left, right)
            self.assertEqual(feed(sense, [300])[-1], 300)
        # Standing or turning: what was near and is gone was taken away or left the cone.
        for left, right in ((0, 0), (30, -30)):
            sense = ns["Sense"]()
            ns["hw_motors_stop"]()
            t[0] += 5000
            ns["hw_motors"](left, right)
            self.assertEqual(feed(sense, near + [300] * 8)[-1], 300)
        ns["hw_motors_stop"]()


class OpenSpaceTest(unittest.TestCase):
    def test_ghost_echoes_do_not_stop_a_drive(self):
        # More distance readings must not weaken the median: in open space a
        # ghost echo (3 to 15 cm) or a dropout never ends a drive.
        for seed in range(1, 9):
            for calibrated in (False, True):
                with self.subTest(seed=seed, calibrated=calibrated):
                    spec = {"walls": box(400, 400), "start": {"x": 200, "y": 40, "heading": 0}}
                    run = TimedRun(spec, seed=seed)
                    if calibrated:
                        calibrate(run)
                    res = run.run("drive_until", {"max_cm": 150, "stop_below_cm": 10, "speed": 60})
                    self.assertEqual(res["reason"], "max_cm", res)

    def test_timing_is_charged(self):
        # A drive with the built-in color names: an iteration takes the encoders
        # (55 ms) and one motor power reading (32 ms) at least.
        spec = {"walls": box(400, 400), "start": {"x": 200, "y": 40, "heading": 0}}
        run = TimedRun(spec, seed=None)
        cid = run.start("drive", {"cm": 100})
        run.iterate()
        t0 = run.clock.t
        for _ in range(10):
            run.iterate()
        self.assertGreater((run.clock.t - t0) / 10, 0.087)
        run.result(cid)

    def test_untimed_runs_stay_fast(self):
        run = SkillRun({"walls": box(100, 100), "start": {"x": 50, "y": 50, "heading": 0}}, seed=None)
        self.assertFalse(simstate.call_time)
        run.settle(1)


if __name__ == "__main__":
    unittest.main()
