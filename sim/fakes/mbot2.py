"""Fake of the Makeblock `mbot2` module. The right motor is mounted mirrored,
like on the real robot, so its speed and angle have the opposite sign.

Reading an encoder or the motor power takes as long as measured on the robot
when simstate.call_time is on; the time of the motor commands is not measured."""

import simstate


def drive_speed(em1, em2):
    simstate.world.set_motors(em1, -em2)


def EM_stop(port="all"):
    simstate.world.set_motors(0, 0)


def EM_reset_angle(port="all"):
    simstate.world.reset_wheels()


def EM_get_angle(port):
    simstate.spend("encoder")
    left, right = simstate.world.wheel_deg()
    return left if port == "EM1" else -right


def EM_get_power(port):
    simstate.spend("power")
    left, right = simstate.world.motor_power()
    return left if port == "EM1" else -right
