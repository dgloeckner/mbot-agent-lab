# Reflexes run on the robot, independent of the server: the model needs seconds
# per decision, a wall needs milliseconds.

from hw import hw_cmd, CM_PER_WHEEL_DEG
from skills import SK_RUNON_S

RF_STOP_CM = 8          # a forward motion stops so that it comes to stand no nearer than this
RF_WATCHDOG_MS = 3000   # no heartbeat for this long stops the motors
# 8 cm rather than 6: a wall met at a slant answers from the edge of the sound
# cone, nearer to the robot's front corner than the reading says; the simulator
# keeps the body off walls down to 30 degrees (sim/tests/test_safety.py).
# The sensor looks forward only: backing up is blind, and walls grazed at a
# flatter angle stay unseen.

# What the sensor does not see (too low, too near, behind, beside) the robot only
# feels: the motors need more power than their speed asks for, or it climbs with
# its nose up while driving forward. Both end the motion with "blocked".

# Distances, tilt, nose and motor power come filtered from sense.py (median,
# hysteresis, minimum durations), so a single ghost echo, a bump or the first
# moment of speeding up does not trigger a reflex.

# A driving robot is nearer than the filtered distance says, and it does not
# stand the moment it is told to: the filter is behind by its lag, which
# sense.py measures from the real time between distance readings
# (s["distance_lag"], ms), and the wheels run on for SK_RUNON_S. Both times the
# speed is the way the robot still makes. The stop for an obstacle and the stop
# of drive_until at stop_below_cm count it in, so the robot comes to stand at
# the distance asked for instead of that much behind it.


def reach_cm(rpm, s):
    """The way a robot at this wheel speed makes until it stands, if stopped on what s shows."""
    return rpm * 6 * CM_PER_WHEEL_DEG * (s["distance_lag"] / 1000 + SK_RUNON_S)


def near_reason(skill, s, rpm=None):
    """Why a forward skill has to stop for what is ahead, or None.

    "wall": nearer than the skill's stop_below (drive_until); "obstacle":
    nearer than RF_STOP_CM. Counts with the speed the motors were last told,
    or with rpm.
    """
    if not skill.forward:
        return None
    if rpm is None:
        rpm = max(hw_cmd[0] + hw_cmd[1], 0) / 2
    d = s["distance_cm"] - reach_cm(rpm, s)
    below = getattr(skill, "stop_below", None)
    if below is not None and d < below:
        return "wall"
    if d < RF_STOP_CM:
        return "obstacle"
    return None


def start_refused(skill, s):
    """Is the obstacle ahead too near to start this forward skill at its speed?

    Not when the wall drive_until asks for is already there: that motion
    starts and ends at once with "wall".
    """
    return near_reason(skill, s, getattr(skill, "speed", 40)) == "obstacle"


def reflex_abort_reason(skill, s):
    """Return a reason to abort the running motion skill, or None."""
    if skill is None:
        return None
    if s["tilted"]:
        return "tilted"
    if near_reason(skill, s) == "obstacle":
        return "obstacle"
    if s["held"] or skill.forward and s["nose_up"]:
        return "blocked"
    return None


def blocked_by(s):
    """What told the robot it is blocked, for the result."""
    return "motor_power" if s["held"] else "nose_up"
