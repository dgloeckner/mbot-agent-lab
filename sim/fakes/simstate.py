"""Shared state between the fake vendor modules and the simulator process."""

import time

world = None          # sim.world.World, set by robot_proc before the robot script runs
display = []          # texts of the labels on the display
screen = []           # the labels: (text, size, x, y, rgb)
leds = (0, 0, 0)      # last LED color
led_trail = []        # LED colors since the trace last looked (capped)
sounds = []           # names / tones played
buttons = {"a": False, "b": False}
loudness = 0
battery = 100

# Time per vendor call in ms, measured on the robot on 2026-11-27
# (docs/measurements.md, "Results of the run of 2026-11-27"). A call that is not
# listed has not been measured and costs nothing here: motor commands, display,
# LEDs and sound. "get_color" is the one call for all three channels of a probe;
# its time is not measured, one bus round trip like a single channel is assumed.
CALL_MS = {
    "ultrasonic": 1.1,
    "rgb_channel": 110 / 3.0,   # get_red, get_green or get_blue: 110 ms for the three
    "get_color": 110 / 3.0,     # assumed
    "color_sta": 2.0,
    "offset_track": 1.1,
    "encoder": 55 / 2.0,        # EM_get_angle of one wheel: 55 ms for both
    "power": 32.0,
    "battery": 33.0,
    "gyro": 0.25,               # yaw, pitch or roll
    "button": 0.2,
    "loudness": 0.16,
}

# The simulator runs in real time: the world integrates the motion over the
# wall clock, and the robot script's ticks_ms is the wall clock too. So a vendor
# call takes time by making the calling thread wait. Off by default: the fakes
# then answer at once, and the robot's loop runs at the 40 Hz it aims for.
# With `sleep` replaced by a virtual clock's (sim/tests/helpers.py, TimedRun)
# the same costs advance that clock instead.
call_time = False
sleep = time.sleep


def spend(call):
    """Charge the measured time of one vendor call to the robot."""
    if call_time:
        sleep(CALL_MS[call] / 1000.0)
