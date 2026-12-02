"""stop_on_color "change" and "not_white", with sensor noise on.

"change" ends a motion when two probes see a color none of the four saw at
the start; "not_white" at anything but white, once the probes have left a
color they started on. Several seeds per case: color jitter at an edge or on
a plain floor must neither fake a change nor hide one.
"""

import unittest

from helpers import SkillRun, load_robot

SEEDS = (1, 2, 3)  # every run drives in real time: more seeds cost minutes


def box(w, h):
    return [[0, 0, w, 0], [w, 0, w, h], [w, h, 0, h], [0, h, 0, 0]]


def world(fields, x=40, y=20, lines=None):
    spec = {"walls": box(200, 200), "fields": fields, "start": {"x": x, "y": y, "heading": 0}}
    if lines:
        spec["lines"] = lines
    return spec


RED_START = {"rect": [20, 10, 40, 50], "color": "red"}      # the robot stands in it; ends at y = 60
BLUE_STRIPE = {"rect": [0, 100, 200, 20], "color": "blue"}  # across the way at y = 100..120


class RuleTest(unittest.TestCase):
    """The rule itself, on floor patterns as sense.py hands them to a motion."""

    def hits(self, color, patterns):
        ns = load_robot({"walls": box(100, 100), "start": {"x": 50, "y": 50, "heading": 0}})
        motion = ns["Motion"]()
        motion.stop_color = color
        return [motion.color_hit({"floor": p}) for p in patterns]

    def test_change_needs_two_probes_on_a_color_new_since_the_start(self):
        # On a line: one probe half on the tape edge reads green for a while.
        self.assertEqual(self.hits("change", ["wkkw", "wwgk", "wwgk", "bkkb"]), [False, False, False, True])
        self.assertEqual(self.hits("change", ["rrrr", "rrrw", "wrrw"]), [False, False, True])

    def test_change_ignores_unclear_probes_and_waits_for_a_first_color(self):
        self.assertEqual(self.hits("change", ["rrrr", "r??r", "?w?r"]), [False, False, False])
        self.assertEqual(self.hits("change", ["????", "rrrr", "rrww"]), [False, False, True])

    def test_change_on_an_edge_compares_with_every_probe_of_the_start(self):
        self.assertEqual(self.hits("change", ["rrww", "rwww", "rrrw", "wwww", "rkkw"]), [False, False, False, False, True])

    def test_not_white_and_color_names_need_one_probe_and_leave_the_start_color_first(self):
        self.assertEqual(self.hits("not_white", ["rrrr", "rrww", "wwww", "w?ww", "wwwk"]), [False, False, False, False, True])
        self.assertEqual(self.hits("red", ["rrrr", "wwww", "wwwr"]), [False, False, True])
        self.assertEqual(self.hits("white", ["rrrr", "rrrw"]), [False, True])


class ChangeTest(unittest.TestCase):
    def test_from_a_colored_field_it_stops_where_white_begins(self):
        for seed in SEEDS:
            with self.subTest(seed=seed):
                r = SkillRun(world([RED_START, BLUE_STRIPE]), seed=seed).run(
                    "drive_until", {"max_cm": 150, "stop_on_color": "change"})
                self.assertEqual((r["ok"], r["reason"]), (True, "color"), r)
                self.assertTrue(25 < r["data"]["driven_cm"] < 45, r)
                self.assertIn("w", r["data"]["floor"][-1][1], r)

    def test_from_white_it_stops_at_the_first_stripe(self):
        for seed in SEEDS:
            with self.subTest(seed=seed):
                r = SkillRun(world([BLUE_STRIPE]), seed=seed).run(
                    "drive_until", {"max_cm": 150, "stop_on_color": "change"})
                self.assertEqual((r["ok"], r["reason"]), (True, "color"), r)
                self.assertTrue(65 < r["data"]["driven_cm"] < 85, r)
                self.assertIn("b", r["data"]["floor"][-1][1], r)

    def test_the_same_floor_all_the_way_is_no_change(self):
        for fields in ([], [{"rect": [0, 0, 200, 200], "color": "red"}]):
            for seed in SEEDS:
                with self.subTest(fields=fields, seed=seed):
                    r = SkillRun(world(fields), seed=seed).run(
                        "drive_until", {"max_cm": 90, "stop_on_color": "change"})
                    self.assertEqual((r["ok"], r["reason"]), (True, "max_cm"), r)

    def test_a_start_on_the_edge_between_two_colors_waits_for_a_third(self):
        # Red left of x = 40, white right of it: the probes see both from the
        # start, and the edge runs under the robot all the way to the stripe.
        fields = [{"rect": [0, 0, 40, 200], "color": "red"}, BLUE_STRIPE]
        for seed in SEEDS:
            with self.subTest(seed=seed):
                run = SkillRun(world(fields), seed=seed)
                start = run.robot.s["floor"]
                self.assertTrue("r" in start and "w" in start, start)
                r = run.run("drive_until", {"max_cm": 150, "stop_on_color": "change"})
                self.assertEqual((r["ok"], r["reason"]), (True, "color"), r)
                self.assertTrue(65 < r["data"]["driven_cm"] < 85, r)

    def test_on_a_line_it_stops_at_the_next_color_mark(self):
        spec = world([{"rect": [100, 128, 30, 25], "color": "blue"}], y=22,
                     lines=[{"points": [[40, 25], [40, 90], [70, 130], [110, 140]], "width": 2}])
        r = SkillRun(spec, seed=5).run("follow_line_until", {"max_cm": 250, "stop_on_color": "change", "speed": 40})
        self.assertEqual((r["ok"], r["reason"]), (True, "color"), r)
        self.assertTrue(100 < r["data"]["driven_cm"] < 170, r)

    def test_on_an_arc_it_stops_where_the_start_field_ends(self):
        spec = {"walls": box(300, 300), "fields": [{"rect": [135, 85, 30, 30], "color": "red"}],
                "start": {"x": 150, "y": 100, "heading": 0}}
        r = SkillRun(spec, seed=3).run("drive_arc", {"radius_cm": 40, "deg": 360, "stop_on_color": "change"})
        self.assertEqual((r["ok"], r["reason"]), (True, "color"), r)
        self.assertLess(r["data"]["turned_deg"], 45, r)


class NotWhiteTest(unittest.TestCase):
    def test_from_a_colored_field_it_crosses_white_to_the_next_color(self):
        for seed in SEEDS:
            with self.subTest(seed=seed):
                r = SkillRun(world([RED_START, BLUE_STRIPE]), seed=seed).run(
                    "drive_until", {"max_cm": 150, "stop_on_color": "not_white"})
                self.assertEqual((r["ok"], r["reason"]), (True, "color"), r)
                self.assertTrue(65 < r["data"]["driven_cm"] < 85, r)
                self.assertIn("b", r["data"]["floor"][-1][1], r)

    def test_white_all_the_way_never_stops_it(self):
        for seed in SEEDS:
            with self.subTest(seed=seed):
                r = SkillRun(world([]), seed=seed).run("drive_until", {"max_cm": 90, "stop_on_color": "not_white"})
                self.assertEqual((r["ok"], r["reason"]), (True, "max_cm"), r)

    def test_the_old_name_is_unknown_to_the_robot(self):
        # The server translates "any"; the robot knows one name per meaning.
        r = SkillRun(world([]), seed=1).run("drive_until", {"max_cm": 20, "stop_on_color": "any"})
        self.assertEqual((r["ok"], r["reason"]), (False, "error"), r)


if __name__ == "__main__":
    unittest.main()
