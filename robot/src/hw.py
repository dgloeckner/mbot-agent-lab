# Hardware abstraction: the ONLY module that touches the vendor modules
# cyberpi, mbot2, mbuild and event. The simulator provides fakes with the same names.
#
# Every vendor call is marked VERIFY until it has been checked against the
# Makeblock documentation and on a real robot (names, units, signs, blocking).

import cyberpi
import mbot2
import mbuild

from compat import ticks_ms, ticks_diff

# The firmware's event system, as in the code mBlock generates for upload mode
# (`@event.start`). VERIFY on the robot; without it the script starts directly.
try:
    import event
except Exception:
    event = None

# Wheel geometry: centimetres per wheel degree. VERIFY/calibrate on the floor.
WHEEL_DIAMETER_CM = 6.5
CM_PER_WHEEL_DEG = 3.14159 * WHEEL_DIAMETER_CM / 360
# Track width: wheel center to wheel center, as in sim/mbot2.json. VERIFY: measure.
# Turns are measured with it: calibrate so that turn(360) ends facing the start.
TRACK_CM = 12.0

# Motor direction: the right motor is mounted mirrored. VERIFY sign.
RIGHT_MOTOR_SIGN = -1

# Pitch direction: hw_tilt reports nose up as positive. Checked on the robot on
# 2026-11-27: the front lifted by 2 cm reads +8 (docs/measurements.md, "Blocked").
PITCH_NOSE_UP_SIGN = 1

# What the motors were last told: left RPM, right RPM, and how often they were
# stopped. sense.py compares it with the power the motors need for it.
hw_cmd = [0, 0, 0]

COLOR_RGB = {
    "red": (255, 0, 0), "green": (0, 255, 0), "blue": (0, 0, 255),
    "yellow": (255, 200, 0), "purple": (160, 0, 255), "cyan": (0, 255, 255),
    "white": (255, 255, 255), "orange": (255, 100, 0), "off": (0, 0, 0),
    "gray": (120, 120, 120),
}


def hw_on_start(fn):
    """Run fn as the firmware's start handler, or right away without the event module.

    The start handler runs once the whole program has loaded, so the top level
    of the script returns to the firmware instead of looping there.
    """
    if event is None:
        fn()
    else:
        event.start(fn)  # VERIFY: same as decorating fn with @event.start


def hw_wifi_connect(ssid, password):
    cyberpi.wifi.connect(ssid, password)  # VERIFY: returns immediately?


def hw_wifi_ok():
    return bool(cyberpi.wifi.is_connect())  # VERIFY


def hw_mac():
    try:
        return cyberpi.get_mac_address()  # VERIFY
    except Exception:
        return "unknown"


def hw_motors(left, right):
    """Run both motors at the given speed (RPM, forward positive). Non-blocking."""
    hw_cmd[0], hw_cmd[1] = left, right
    mbot2.drive_speed(left, RIGHT_MOTOR_SIGN * right)  # VERIFY argument order and sign


def hw_motors_stop():
    hw_cmd[0] = hw_cmd[1] = 0
    hw_cmd[2] += 1
    mbot2.EM_stop("all")  # VERIFY


# The wheel angles as last known: left, right (real readings), when each was
# read, which wheel was read last, and the pair hw_wheels_now returned last.
hw_enc = [0, 0, 0, 0, 0, 0, 0]
HW_ENC_MAX_MS = 150  # a reading older than this is not carried forward: both wheels are read


def hw_wheels_reset():
    mbot2.EM_reset_angle("all")  # VERIFY
    hw_enc[0] = hw_enc[1] = hw_enc[5] = hw_enc[6] = 0
    hw_enc[2] = hw_enc[3] = ticks_ms()


def hw_wheels_deg():
    """Return (left, right) wheel angles in degrees since reset, forward positive.

    Reads both wheels: two calls, about 55 ms together."""
    e = hw_enc
    e[0] = e[5] = mbot2.EM_get_angle("EM1")  # VERIFY port names and which side is EM1
    e[1] = e[6] = RIGHT_MOTOR_SIGN * mbot2.EM_get_angle("EM2")
    e[2] = e[3] = ticks_ms()
    return e[0], e[1]


def hw_wheels_now():
    """(left, right) wheel angles with one vendor call instead of two.

    Reads one wheel, in turns, and carries the other forward from its last
    reading with the speed it is told: the speed control holds a wheel on its
    commanded travel (within 100 ms after a start, docs/measurements.md).
    For the steps of a running motion; what a motion reports at its end is a
    reading of both wheels (hw_wheels_deg). Where the steps are far apart
    (calibrated colors: half a second) the speed changes too much in between,
    and saving 27 ms is not worth it: then both wheels are read.
    """
    e = hw_enc
    now = ticks_ms()
    i = e[4] = 1 - e[4]
    if ticks_diff(now, e[3 - i]) > HW_ENC_MAX_MS:
        return hw_wheels_deg()
    if i:
        e[1] = RIGHT_MOTOR_SIGN * mbot2.EM_get_angle("EM2")
    else:
        e[0] = mbot2.EM_get_angle("EM1")
    e[2 + i] = now
    j = 1 - i
    e[5 + i] = e[i]
    e[5 + j] = e[j] + hw_cmd[j] * 0.006 * ticks_diff(now, e[2 + j])  # 6 degrees per second and RPM
    return e[5], e[6]


def hw_wheels_last():
    """The wheel angles the last call of hw_wheels_deg or hw_wheels_now returned."""
    return hw_enc[5], hw_enc[6]


def hw_power(i):
    """Power of the left (0) or right (1) motor in percent, forward positive: what
    its speed control gives it to hold the speed. One call takes about 32 ms."""
    if i:
        return RIGHT_MOTOR_SIGN * mbot2.EM_get_power("EM2")
    return mbot2.EM_get_power("EM1")


def hw_yaw():
    """Gyro heading in degrees, positive = right (clockwise seen from above).

    Only for the state's yaw field: turns are measured with the wheel encoders,
    which also work on a stand and do not lag.

    The CyberPi counts yaw the other way round: on the robot a right turn by
    90 degrees read -100 (checked 2026-11-23).
    """
    return -cyberpi.get_yaw()


def hw_tilt():
    """(pitch, roll) in degrees; a lifted nose is a positive pitch."""
    return PITCH_NOSE_UP_SIGN * cyberpi.get_pitch(), cyberpi.get_roll()


def hw_distance_cm():
    """Ultrasonic distance in cm; 300 when nothing is in sight, and also when
    something is too near (a wall 5 cm before the sensor read 300, 2026-11-27).
    One call takes about 1 ms."""
    return mbuild.ultrasonic2.get(1)


# Quad RGB sensor: four probes L2, L1, R1, R2 from left to right; L1 and R1 sit
# in the middle. API checked against the vendor docs on 2026-11-22 (probes by
# name or number 4..1, every call takes index=1); VERIFY on the robot.
PROBES = ("L2", "L1", "R1", "R2")


# One call for all three channels of a probe instead of three (110 ms together,
# docs/measurements.md). Makeblock documents quad_rgb_sensor.get_color(ch, index):
# "Returns a hex value ranging from 0x000000 to 0xffffff". VERIFY before setting
# this to True: the call has never run on the robot. robot/tools/measure.py,
# station info, prints its time, what it returns (a string like "0xRRGGBB" or an
# integer; both are handled here) and whether its channels equal
# get_red/get_green/get_blue. Only if they do may it replace them: the color
# references of calibrate_colors are made of these values.
HW_RGB_ONE_CALL = False
hw_rgb_one = [HW_RGB_ONE_CALL]  # off for good once the call fails


def hw_probe_rgb(ch, between=None):
    """(r, g, b) 0..255 of one probe. One channel takes about 37 ms: between()
    runs after the first and the second, so the caller can read something fast
    that must not wait for all three."""
    q = mbuild.quad_rgb_sensor
    if hw_rgb_one[0]:
        try:
            v = q.get_color(ch, 1)
            if isinstance(v, str):
                v = int(v, 16)
            return (v >> 16) & 255, (v >> 8) & 255, v & 255
        except Exception:
            hw_rgb_one[0] = False
    r = q.get_red(ch, 1)
    if between:
        between()
    g = q.get_green(ch, 1)
    if between:
        between()
    return r, g, q.get_blue(ch, 1)


def hw_probe_name(ch):
    """The sensor's built-in color name for one probe ("white", "red", ...)."""
    return mbuild.quad_rgb_sensor.get_color_sta(ch, 1)


def hw_line_offset():
    """Line position under the quad RGB sensor, -100 (far left) .. 100 (far right).

    VERIFY: return range and sign of get_offset_track on the real sensor.
    """
    return mbuild.quad_rgb_sensor.get_offset_track(1)


def hw_battery():
    return cyberpi.get_battery()  # VERIFY: percent


def hw_loudness():
    return cyberpi.get_loudness("maximum")  # VERIFY


def hw_button(name):
    return bool(cyberpi.controller.is_press(name))  # VERIFY: "a", "b"


def hw_leds(color, brightness=100):
    r, g, b = COLOR_RGB.get(color, COLOR_RGB["white"])
    k = brightness / 100
    cyberpi.led.on(int(r * k), int(g * k), int(b * k), "all")  # VERIFY


# Display labels. Seen on the robot (2026-11-27): show_label without an index
# keeps only the last label of a screen on the display. Makeblock documents
# show_label(message, size, x, y) and nothing more; programs written for the
# CyberPi pass a label number as fifth argument (`index=0`, `index=1`, ...) to
# show several texts at once. Not checked on the robot yet (docs/measurements.md,
# "Display labels"): that `index=` is accepted, how many labels there are (no
# screen uses more than 8, indices 0..7), and whether clear() also removes the
# labels above index 0. Until that is known, hw_screen empties the labels the
# screen before used and this one does not.
hw_label_count = 0


def hw_screen(labels):
    """Clear the display and draw labels (text, size 16/24/32, x, y, color)."""
    global hw_label_count
    cyberpi.display.clear()  # VERIFY: removes every label?
    n = len(labels)
    for i in range(max(n, hw_label_count)):
        text, size, x, y, color = labels[i] if i < n else ("", 16, 0, 0, "white")
        cyberpi.display.set_brush(*COLOR_RGB.get(color, COLOR_RGB["white"]))  # VERIFY
        # VERIFY: index = label number, one label per number; x, y = top left in pixels
        cyberpi.display.show_label(text, size, x, y, index=i)
    hw_label_count = n


def hw_play(name):
    cyberpi.audio.play(name)  # VERIFY: must not block


def hw_beep():
    cyberpi.audio.play_tone(880, 0.05)  # VERIFY: blocks for 50 ms
