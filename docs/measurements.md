# Measurements on the robot

Values the code needs but no documentation gives. Each section says how to measure, what the
result decides, and has a table to fill in. Until a value is filled in, the code uses a start value
marked VERIFY.

## Measurement script

`robot/tools/measure.py` takes most of the measurements below in one go. Upload it alone instead
of `main.py` (upload mode, or `cd server && go run ./cmd/robotupload ../robot/tools/measure.py`),
then follow the display. Three seconds after the start the robot wiggles 2 cm forward and back,
twice (`M wiggle ...`: do the wheels turn at all?). Then every station waits for button A (B skips
it), waits two seconds and measures; a line `M health ...` after each station says whether the
mBot2 shield still answers. Results are lines starting with `M ` on the serial log; keep the whole
log. Afterwards upload the normal bundle again.

Without anyone at the robot: list the stations in `STATIONS` and `AUTO` at the top of the script
(a station in `AUTO` starts three seconds after its prompt, without a button), and let the
uploader read the console: `robotupload --monitor 100s measure.py` prints the robot's lines for
that long after the upload. mBlock must not hold the serial port.

The shield's battery must be charged and its power switch on. On USB power alone the CyberPi
runs and `get_battery` still reads 50, but motors, encoders, ultrasonic and the quad RGB sensor
read 0 and the wheels stand.

The robot drives in `wheels`, `near`, `loop`, `slow`, `drive`, `dist`, `turn`, `block`, `power`
and `ram`, with no obstacle reflex.

| Station | What to do | What it tells |
| --- | --- | --- |
| `info` | nothing; the robot stands still | time per vendor call and per loop iteration's sensor reads; free memory; every method of the quad RGB sensor; `get_color` (one call for the three channels of a probe): time, return value, and whether it equals the three calls: `HW_RGB_ONE_CALL` |
| `rest` | robot stands on the floor | pitch level and noise, yaw drift, ultrasonic and loudness at rest |
| `nose` | lift the front 2 cm, then the left side | `PITCH_NOSE_UP_SIGN`; pitch per cm of lift |
| `sonic` | open space; wall at 20 cm and 5 cm before the sensor; wall at 50 cm turned 30° away; the low obstacle touching | what open space reads (`SN_DIST_BLIND`), accuracy, dropouts, whether the low obstacle is invisible |
| `wheels` | 10 cm free | whether the wheels turn at all; if not, the driving stations are skipped (shield without power: everything behind it reads 0) |
| `near` | sensor 25 cm before a wall, facing it | creeps to 3 cm: what the ultrasonic sensor reads at every centimetre (where its blind zone begins: `SN_NEAR_CM`, `RF_STOP_CM`, the simulator's `ultrasonic_blind_cm`) and how often its value changes (`SN_DIST_MS`) |
| `loop` | 50 cm free, twice | the vendor calls of one loop iteration during a drive, with the built-in color names and with RGB: time per iteration, time between two distance readings |
| `slow` | 15 cm free | whether the wheels turn at 2, 3, 5 and 8 RPM: `SK_MIN_SPEED` |
| `drive` | 60 cm free | speeding up and run-on at 20, 40 and 80 RPM forwards, backwards and on the spot: `SK_RUNON_S`, the simulator's `motor_lag_s`; pitch while driving free: `SN_NOSE_ON_DEG`, `SN_NOSE_MS` |
| `dist` | mark the wheel position, 1.2 m free, measure the cm driven | `CM_PER_WHEEL_DEG` (wheel diameter); how straight it drives |
| `turn` | mark where the nose points, note the error after a full turn right and left | `TRACK_CM`; encoder turn against the gyro |
| `block` | put the robot 5 cm before an obstacle, up to nine runs (40, 80, 20 RPM in turn) | wheel speed and pitch while it pushes from a standing start |
| `power` | 50 cm free behind, 20 cm to each side | motor power in free driving at 10 to 100 RPM, forwards, backwards, on the spot and in arcs: `SN_PWR_BASE`, `SN_PWR_PER_RPM`, `SN_PWR_OVER`; time per power reading |
| `ram` | facing a wall or obstacle the ultrasonic sensor sees, up to 1.5 m away | closes in to 30 cm by itself, drives into it at each speed in `RAM_SPEEDS`, pushes for 2 s and backs off: wheel speed, pitch, motor power and acceleration over time (`M ramtrace`): `SN_PWR_OVER`, `SN_HELD_MS`, `SN_NOSE_ON_DEG` |
| `floor` | sensor over white, black, each tape color, then the line under the left edge, the right edge and the middle | RGB per probe and color (field handoff G0), sign and range of `get_offset_track` |
| `sound` | quiet; three claps; motors running with the wheels in the air | `EV_CLAP_LEVEL`, `EV_CLAP_JUMP`, the hush while the motors run |

With a ruler, not with the script (`sim/mbot2.json`, `docs/field.md` "Roboter, zu messen"): sensor
bar to wheel axle, L2 to R2, L1 to R1, ultrasonic sensor to wheel axle, wheel diameter, track
width, and the widest point of the body.

### Results of the run of 2026-11-27

One robot (firmware 44.01.011), shield battery at 90 to 100 %, smooth floor. `floor`, `sound` and
the quarter turns of `turn` have not run. Nothing was measured with a ruler, so the geometry
constants (`CM_PER_WHEEL_DEG`, `TRACK_CM`) stay as they are.

| What | Measured |
| --- | --- |
| Time per call: both wheel encoders | 55 ms |
| Time per call: RGB of one probe (3 calls) | 110 ms |
| Time per call: `get_battery` | 33 ms |
| Time per call: `EM_get_power`, one motor | 32 ms |
| Time per call: `EM_get_speed`, one motor | 25 ms |
| Time per call: `get_color_sta` 2.0, ultrasonic 1.1, `get_offset_track` 1.1, yaw, pitch or roll 0.25, button 0.2, loudness 0.16 | ms |
| Sensor reads of one loop iteration, built-in color names | about 45 ms, 33 of it the battery |
| Sensor reads of one loop iteration, calibrated RGB | about 475 ms |
| Pitch and roll at rest | whole degrees, no flicker |
| Ultrasonic at rest | standard deviation 0.18 cm, no dropouts; open space reads 188 to 300 |
| Ultrasonic, wall 5 cm before the sensor | 300: too near reads as free |
| Ultrasonic, wall at 50 cm turned 30° away | 38.5 |
| Slowest speed at which the wheels turn | 2 RPM, starting after about 300 ms |
| Commanded wheel travel reached after a start | within 100 ms at 20, 40 and 80 RPM |
| Run-on after a stop | about 5° of wheel at 40 RPM, 20° at 80 RPM (`SK_RUNON_S` 0.02 to 0.04 s); standstill after about 100 ms |
| 1440° of wheel straight ahead | 1437° and 1439°; the gyro turned 8° on the way |
| Full turn right by the encoders (359.4°) | gyro 363° |
| Full turn left by the encoders (359.4°) | gyro 372° |
| Free memory at the start of the measuring script | 1 270 896 bytes |

An upload only restarts the interpreter ("fast reboot"): modules in `sys.modules` and threads of
the script that ran before survive.

## Memory: how big may the robot script get?

The bundle test (`sim/tests/test_world_and_bundle.py`) caps `robot/dist/main.py` at a byte
budget. The first budget, 40000 bytes, was a guess. Two limits are real:

- **Compiling:** mBlock uploads the source and the CyberPi compiles it at start. A script that is
  too big fails with `MemoryError` before the robot connects.
- **Running:** the compiled code stays in RAM. What is left (`mem_free`) must hold MQTT buffers,
  JSON messages, sensor snapshots and the floor trace, and the heap fragments over time.

### Steps

1. **Room without our script.** Upload `robot/tools/hwcheck.py` alone (upload mode, Python). The
   first lines show `mem_free, mem_alloc`, `largest block` and `flash statvfs /`;
   `micropython.mem_info()` goes to the serial log only.
2. **Room with our script.** Build and upload the normal bundle:

   ```bash
   npx nx run robot:bundle --config=robot/config.py
   ```

   After connecting, the robot reports `mem_free` in `hello`. The control room shows it as the
   tooltip of the robot chip ("Skript 0.1.0, freier Speicher … KB"); the server log has it in the
   line `robot hello`.
3. **Growth.** Build bundles with extra code that is never called and upload each in turn:

   ```bash
   npx nx run robot:bundle --config=robot/config.py --pad=20000
   ```

   Go on with 40000, then halve the step towards the failing size. **Careful:** a bundle that is
   too big (120 KB did) makes the CyberPi hang at start, and mBlock can then no longer upload
   (see "Recovery" below). Do not go beyond the limit found below. For every size note the bundle size the bundler prints
   and `mem_free` from the control room. The padding never runs: a padded robot drives normally.
4. **Under load.** With the normal bundle, let an agent drive for a few minutes (line following,
   several tools), then restart only the connection (Wi-Fi off and on, or restart the server):
   the new `hello` shows `mem_free` after a longer run. Lower than in step 2 means memory leaks or
   fragments.

### Results

| Measurement | Value | Date |
| --- | --- | --- |
| MicroPython version (`python`) | 1.11.0, Makeblock build 44.01.008 of 2022-09-21 | 2026-11-23 |
| `mem_free` / `mem_alloc` without script | 1 287 824 / 249 008 B (heap 1.5 MB, so PSRAM) | 2026-11-23 |
| `largest block` without script | 1 229 824 B | 2026-11-23 |
| Flash free (`statvfs`) | 514 of 762 blocks of 4 KB: 2.1 of 3.1 MB | 2026-11-23 |
| `mem_free` with bundle, pad 0 (bundle bytes) | about 1215 KB (control room, rounded), bundle 40 134 B: the script takes about 43 KB of heap | 2026-11-23 |
| `mem_free` with pad 40000 (bundle bytes) | about 1166 KB, bundle 80 282 B (3483 lines): starts and connects, about 1.2 B of heap per source byte. The first try showed no connection for 30 s; the cause is unknown, the second try connected | 2026-11-23 |
| Largest bundle that still starts (bytes) | 80 282 B (pad 40000) | 2026-11-23 |
| Smallest bundle that fails, and the error | 120 182 B (pad 80000): uploads, then the CyberPi hangs at start without any output, and mBlock connects but can no longer upload | 2026-11-23 |
| `mem_free` after a few minutes of driving | | |

Notes on the hwcheck run of 2026-11-23:

- `micropython.mem_info()` ran after the `largest block` probe and still counted its 1.2 MB block
  (the GC is conservative and found a stale pointer), so its "used" and "free" are not the room
  without script. hwcheck now prints it before the probe.
- `mem_info` also showed `stack: 2400 out of 6144`: the program's main thread has 6 KB of stack.
  That is why the quad RGB calls fail with "maximum recursion depth exceeded" ten frames down and
  why the robot runs in its own thread with 32 KB (`robot/src/main.py`). The thread stack is not
  part of the heap above.

### Start: entry or size?

The 120 KB bundle that hung was started by a top level that never returned (`main()` called
directly, then an endless sleep loop). Other uploaders report that top-level loops can hang the
CyberPi at boot and block later uploads. The script now starts through the firmware's start event
(`hw_on_start`, see `docs/architecture.md`). This measurement tells whether the hang came from
the entry or from the size. Until it is filled in, the budget stays at 60 000 bytes.

1. **New entry, normal bundle.** Build and upload the normal bundle. The robot connects (robot
   chip in the control room).
2. **Upload over the running script.** With the robot connected, upload the same bundle again.
   mBlock uploads, the robot connects again, and the server log shows one robot, not two fighting
   over the client ID.
3. **Power cycle.** Switch off and on: the robot starts and connects without mBlock.
4. **Size.** Upload bundles padded to about 80, 100 and 120 KB, in this order:

   ```bash
   npx nx run robot:bundle --config=robot/config.py --pad=40000
   ```

   ```bash
   npx nx run robot:bundle --config=robot/config.py --pad=60000
   ```

   ```bash
   npx nx run robot:bundle --config=robot/config.py --pad=80000
   ```

   For each: note the bundle size the bundler prints, whether the CyberPi starts and connects,
   and whether mBlock can then still upload (upload the next bundle, or the normal one after the
   last). Stop at the first size that hangs and follow "Recovery" below.

| Bundle (pad, bytes) | Starts and connects | mBlock uploads afterwards | Date |
| --- | --- | --- | --- |
| Normal, pad 0 | | | |
| Normal again over the running script | | | |
| Normal after power cycle | | | |
| pad 40000 | | | |
| pad 60000 | | | |
| pad 80000 | | | |

If 120 KB starts and mBlock can upload afterwards, the hang came from the entry and the budget can
be raised as in "What follows". If it still hangs, the limit is the size and the budget stays.

### Recovery after a bundle that is too big

1. Switch off, wait 2 to 3 minutes after switching on again, then upload the normal bundle.
2. In mBlock switch from upload mode to live mode and back, then upload.
3. Last resort: update the CyberPi firmware in mBlock. It removes `main.py`, but the firmware
   version changes: run `robot/tools/hwcheck.py` again and compare.

### What follows

- RAM per source byte: (`mem_free` at pad 0 − `mem_free` at pad 20000) / 20000.
- New budget: the largest bundle that starts, minus a safety margin, and no bigger than what still
  leaves enough `mem_free` for running. Start values for both until we know better: 20 % of the
  largest bundle and 30 KB free heap.
- The new budget goes into `test_bundle_size_budget` with a note on the measurement date.

### Decision (2026-11-23)

RAM is not the limit: 80 KB of source leave about 1166 KB free. The limit is the size the CyberPi
still starts, somewhere between 80 and 120 KB. The budget is 60 000 bytes: 25 % below the largest
bundle known to start, and about 20 KB more than the bundle had then (40 134 B).

## Blocked: motor power and a lifted nose

A motion that is held up by something the ultrasonic sensor does not see ends with `blocked`
(`docs/protocol.md`, "Rules"). The thresholds behind it come from one robot, measured on
2026-11-27 with `measure.py` (stations `nose`, `slow`, `drive`, `block`, `power`, `ram`): 9 runs
against a wall from 5 cm, 5 against a wall with a run-up of 30 cm, 4 against a light, low obstacle
that the robot pushed.

### What a held robot shows

- **The wheels never stand.** In all 18 runs the speed control kept both wheels at the commanded
  speed, at 10, 20, 40 and 80 RPM: they slip on the floor or push the obstacle. The encoders
  cannot tell a held robot from a free one, and `driven_cm` counts the slipping.
- **The motors need more power.** `mbot2.EM_get_power` reads what the speed control gives a motor,
  in percent. Free driving needs 3.2 + 0.41 × RPM; against a wall it is at least 6 more, from the
  moment of contact (tables below).
- **The nose lifts only when the robot climbs.** That happened at the wall at 80 RPM, at 40 RPM
  with a run-up, and once on the low obstacle. Pushing leaves the pitch flat.
- **A light obstacle that gives way is not a held robot.** Pushing it at 40 RPM cost 2 percent
  more; nothing reports that, and nothing should.

Motor power in free driving, mean of the steady part (left / right motor):

| Commanded | Formula | Forwards | Backwards |
| --- | --- | --- | --- |
| 10 RPM | 7.3 | 6.9 / 7.8 | 6.5 / 7.9 |
| 20 RPM | 11.4 | 11.1 / 12.4 | 10.4 / 12.1 |
| 40 RPM | 19.6 | 19.5 / 20.5 | 18.8 / 21.2 |
| 60 RPM | 27.8 | 27.9 / 28.3 | 26.7 / 29.9 |
| 80 RPM | 36.0 | 35.9 / 36.5 | 34.6 / 38.2 |
| 100 RPM | 44.2 | 44.2 / 44.7 | 42.6 / 46.5 |

Turning on the spot at 20 and 40 RPM and arcs (40/20, 8/2 RPM) fit the same formula per wheel.
Single readings in steady free driving lie within 1 of the mean; the largest reading above the
formula was 4.4 (one motor, turning at 40 RPM), the largest mean of both motors 3.0. In the first
200 ms after a start a motor needs up to 11 more.

Motor power and pitch while held (pitch against the level at rest):

| Run | Motor power, left / right | Above the formula, mean of both | Pitch |
| --- | --- | --- | --- |
| Wall, 10 RPM | 14 to 17 / 15 to 22 | 6 to 11 | flat |
| Wall, 20 RPM | 20 to 22 / 23 to 27 | 9 to 13 | flat |
| Wall, 40 RPM, run-up | 31 to 35 / 30 to 41 | 11 to 17 | flat for 0.9 s, then 21 to 31° and it stays up |
| Wall, 40 RPM, from 5 cm | not recorded | | 0 to −3°, never climbs |
| Wall, 80 RPM, run-up | 43 to 52 | 7 to 16 | 27° within 150 ms |
| Wall, 80 RPM, from 5 cm | not recorded | | 24 to 37° after about 1.5 s |
| Low obstacle pushed, 20 RPM | 19 to 24 (left only) | 8 to 12 | flat |
| Low obstacle pushed, 40 RPM | 21 to 23 (left only) | 2 | flat |
| Low obstacle climbed, 40 RPM | 27 to 32 (left only) | 8 to 12 | 28 to 34° and it stays up |

Pitch in free driving: +4° when starting at 40 RPM and +9° at 80 RPM, for less than 200 ms; −19°
when braking from 80 RPM; +14° when braking from 80 RPM backwards (the nose check runs in
forward motions only). Lifting the front by 2 cm reads +8°.

### Constants

| Constant (`sense.py`) | Value | Why |
| --- | --- | --- |
| `SN_PWR_BASE`, `SN_PWR_PER_RPM` | 3.2, 0.41 | free driving, table above |
| `SN_PWR_OVER`, `SN_PWR_OVER_PART` | 4, 0.1 | held when the mean of both motors exceeds the formula by 4 plus a tenth of it: 4.7 at 10 RPM (held: 6 or more, free: 3 or less), 6 at 40 RPM (held: 11 or more), 8.4 at 100 RPM. The share leaves room for a battery that needs more power for the same speed |
| `SN_HELD_MS` | 400 ms | twice as long as the extra power of speeding up lasts |
| `SN_PWR_LAG_MS` | 200 ms | not measured. A motor is judged against the highest speed it was told in the last 200 to 400 ms: slowing down from 80 RPM the command falls by up to 270 RPM per second, and wheels that follow it about 0.1 s late (the run-on, `SK_RUNON_S`) are then about a third faster than told. The simulator assumes that a motor gives what its wheel speed needs; judged against the command of the moment, such a drive would look held for 0.36 to 0.39 s of the 0.4 s |
| `SN_NOSE_ON_DEG`, `SN_NOSE_OFF_DEG` | 8°, 4° | a climbing robot reaches 21° and more; free forward driving stays below 8° except for the first 200 ms at 80 RPM |
| `SN_NOSE_MS` | 300 ms | longer than that start lasts |
| `SN_LEVEL_SMOOTH` | 32 readings | not measured; the level at rest did not move |
| `PITCH_NOSE_UP_SIGN` (`hw.py`) | 1 | front lifted 2 cm reads +8° |

A power reading takes 32 ms, so the robot reads one motor every 120 ms (`SN_PWR_MS`), in turns,
and only while the motors run: about the pace of the loop these values were measured with, one
reading per iteration of 130 ms. Since the iteration became shorter, the pace is set by the
clock; whether the thresholds hold with it is step 7 of "Stopping before an obstacle".

### Still to measure

1. **Other robots.** The `power` station on at least two more: does 3.2 + 0.41 × RPM hold within 3?
   The simulator assumes motors within 10 %.
2. **A low battery.** The same station with the shield battery nearly empty: how much more power
   does the same speed need? `SN_PWR_OVER_PART` assumes at most about 15 %.
3. **The field's surface.** Free power and the power at a wall on the field itself: tape and foil
   may roll and slip differently from the floor measured here.
4. **Backwards into a wall** and a **wall met at a slant**, where one wheel carries most of the
   load. The check judges the mean of both motors; backwards is assumed to be like forwards.
5. **False alarms.** A full lap of the field with drives, turns, arcs, scans and line following
   with the real robot script: no result and no `skill_aborted` event with `blocked`.
6. **Slowing down.** Motor power over time while a drive at 80 RPM slows down to 8 RPM before its
   target (`M ramtrace`-like trace of command, wheel speed and power): does the power follow the
   wheel speed, as the simulator assumes, or fall with the command? `SN_PWR_LAG_MS` covers the
   first case; in the second it only delays the check by up to 0.4 s after a command fell.

## Stopping before an obstacle

A forward motion stops for what the ultrasonic sensor sees ahead (`docs/protocol.md`, "Rules":
"Distance readings", "Obstacles", "Too near"). How well that works depends on times and distances
that are only partly measured. **The rules were developed in the simulator and have not run on
the real robot.** The simulator charges the measured time per vendor call and has a blind zone
(`docs/development.md`, "Simulator"); `sim/tests/test_stopping.py` drives the robot script
against a wall with them.

### What is measured, and what follows from it

Vendor calls of one loop iteration during a drive, from the times of the run of 2026-11-27. "Was"
is the loop that read everything in every iteration:

| Part of the iteration | Was | Built-in color names | Calibrated colors (RGB) |
| --- | --- | --- | --- |
| Pitch, roll, yaw, line offset, buttons, loudness | 2 ms | 2 ms | 2 ms |
| Floor: four probes | 8 ms | 8 ms | 440 ms |
| Battery | 33 ms | none while a motor runs | none while a motor runs |
| Motor power, one motor | 32 ms | 32 ms every 120 ms: 15 ms | 32 ms |
| Wheel encoders (the skill's step) | 55 ms | one wheel: 27 ms | both: 55 ms |
| Sum | about 130 ms | about 55 ms | about 530 ms |
| MQTT, display, the script's own Python | not measured | not measured | not measured |

At 40 RPM the robot makes 13.6 cm/s, at 80 RPM 27.2 cm/s: 0.7 or 1.5 cm per iteration with the
color names, 7 or 14 cm with RGB. One distance reading per iteration is too rare for a median
over 7 readings, so the distance is read between the slow calls and the stop is checked after
every reading.

In the simulator with these call times (and 10 ms per iteration for what is not measured), turns
of 45 to 180 degrees land within 2 degrees and drives within 1 cm with the color names; with
everything read in every iteration (133 ms there) it was 6 degrees and 1.3 cm. With RGB turns
are off by up to 9 degrees and drives by up to 7 cm (11 and 8 before): half a second per step
is too long.

### Constants and what they rest on

| Constant | Value | Rests on | Station |
| --- | --- | --- | --- |
| `SN_DIST_MS` (`sense.py`) | 25 ms | assumed: the sensor has a new value at least every 25 ms. If it measures more rarely, one ghost echo fills two places of the median and the measured lag is too short | `near` |
| `SN_DIST_WINDOW` | 7 readings | four ghost echoes needed to fool the median; unchanged | |
| `SN_DIST_LAG_MS`, `SN_DIST_LAG_MAX` | 200, 600 ms | the lag assumed while the filter has fewer than five readings, and the most it may measure | `loop` |
| `SN_NEAR_CM`, `SN_NEAR_N`, `SN_NEAR_MS` | 30 cm, 4 readings, 1 s | the "too near" rule: a wall at 5 cm reads 300, one at 20 cm reads right; where between the two the blind zone begins is not measured | `near` |
| `RF_STOP_CM` (`reflexes.py`) | 8 cm | must lie outside the blind zone, or every stop for an obstacle rests on the "too near" rule | `near` |
| `SK_RUNON_S` (`skills.py`) | 0.1 s | the run-on counted into the stop. Measured: 0.02 to 0.04 s; the constant is the simulator's `motor_lag_s`. Too large means stopping a little early | `drive` |
| `SN_BATTERY_MS` | 60 s, never while a motor runs | the battery changes over minutes; only the display, `state` and `battery_low` use it | |
| `SN_PWR_MS` | 120 ms | one motor's power per 120 ms, in turns: about the pace of the loop the thresholds of "Blocked" were measured with (one reading per iteration of 130 ms). `SN_HELD_MS` (400 ms) must stay above twice this | `block`, `ram` |
| `HW_ENC_MAX_MS` (`hw.py`) | 150 ms | a wheel reading older than this is not carried forward with the commanded speed; rests on "commanded wheel travel reached within 100 ms after a start" and on the simulator's turns and drives | `drive`, step 6 |
| `HW_RGB_ONE_CALL` (`hw.py`) | off | `get_color` has never run on the robot | `info` |
| `ultrasonic_blind_cm`, `ultrasonic_period_s` (`sim/mbot2.json`) | 6 cm, 30 ms | assumed, simulator only | `near` |
| `CALL_MS` (`sim/fakes/simstate.py`), `LOOP_OVERHEAD_MS` (`sim/tests/helpers.py`) | table above; 10 ms | measured per call; the overhead per iteration is assumed. The motor commands (`drive_speed`, `EM_stop`) cost nothing there because they are not measured | `info`, `loop` |

### Steps

1. **`info`** (robot stands still, the sensor over one surface). New lines:
   `M dir quad_rgb_sensor …` (every method the firmware has), `M get_color raw=… type=…`,
   `M time get_color ms=…`, twelve lines `M get_color <probe> raw=… rgb=… three_calls=… max_diff=…
   noise_diff=…` and `M get_color worst_diff=… noise_diff=…`; `M time drive_speed`, `M time em_stop`
   and `M time power_one_motor`.
2. **`near`**: put the robot with its sensor 25 cm before a wall, facing it. It reads the sensor
   300 times back to back, then creeps to 3 cm at 5 RPM and backs off. `M near still: …` and
   `M near drove …` say how often the value changed per second; `M near wall_cm=…` has the
   readings per centimetre. Measure the real distance from the sensor to the wall when it stops:
   the wheels may slip.
3. **`loop`**: 50 cm free ahead, twice. It drives 34 cm at 40 RPM while making the vendor calls of
   one loop iteration in the robot script's order, once with the color names and once with RGB:
   `M loop names iteration_ms …`, `M loop names distance_gap_ms …`, and the same with `rgb`.
4. **The robot script itself.** Re-flash it (`npx nx run robot:upload --config=robot/config.py`),
   put the robot 1 m before a wall and call `drive_until(max_cm: 200, stop_below_cm: 10)` by hand
   from the team page, three times each at speed 20, 40 and 80; then the same without
   `stop_below_cm`, and both again after `calibrate_colors`. Note the reason, `distance_cm` from
   the result and the distance from the sensor to the wall with a ruler. In the simulator the
   robot stands 10 to 12 cm before the wall with `stop_below_cm: 10` (reason `wall`; 9 to 15 cm in
   single runs) and 8 to 10 cm without (reason `obstacle`; 6 to 13 cm), at every speed, and
   `distance_cm` is within 3 cm of the ruler.
5. **A wall met at a slant** (45° and 30°), without `stop_below_cm`, at speed 40 and 80: the front
   corner must stay off the wall.
6. **Turns and drives** (one wheel is read per step, the other carried forward): `turn(90)` four
   times must face the start again as well as before, and `drive(cm: 50)` at speed 40 and 80
   must land within a centimetre of what `driven_cm` says, measured with a ruler.
7. **Blocked** (the motor power is now read every 120 ms, whatever the loop does): let the robot
   drive against a wall the sensor does not see (a low obstacle) at 20, 40 and 80 RPM and
   backwards into a wall: `blocked` within about a second each time; and a lap with drives,
   turns, arcs and line following without a single `blocked`. If either fails, repeat the
   stations `block`, `power` and `ram` and check `SN_PWR_OVER`, `SN_PWR_OVER_PART` and
   `SN_HELD_MS` against them.

### Results

| Measurement | Value | Date |
| --- | --- | --- |
| `dir(mbuild.quad_rgb_sensor)` | | |
| `get_color("L1", 1)`: raw value and type (a string like `"0xRRGGBB"` or an integer) | | |
| Time per call: `get_color`, next to 110 ms for the three calls | | |
| `get_color` against `get_red`/`get_green`/`get_blue` right after it: `worst_diff`, `noise_diff` | | |
| Time per call: `drive_speed`, `EM_stop` | | |
| `near`: value changes per second, robot still / creeping | | |
| `near`: nearest `wall_cm` that still reads right; what it reads below | | |
| `near`: real distance at the end (asked: 3 cm) | | |
| `loop names`: iteration ms, distance gap ms (median, max) | | |
| `loop rgb`: iteration ms, distance gap ms (median, max) | | |
| `drive_until` with `stop_below_cm: 10` at 20 / 40 / 80: reason, `distance_cm`, ruler | | |
| The same without `stop_below_cm` | | |
| Both with calibrated colors | | |
| Slanted wall, 45° and 30°, at 40 and 80: touched? | | |
| Four times `turn(90)`: error at the end; `drive(cm: 50)` at 40 and 80: ruler against `driven_cm` | | |
| `blocked` at a low obstacle at 20 / 40 / 80 RPM and backwards: seconds until the result | | |
| A lap without obstacles: any `blocked`? | | |

### What follows

- **`get_color`:** if `worst_diff` is no larger than `noise_diff` and the call is clearly faster
  than 110 ms, set `HW_RGB_ONE_CALL = True` in `robot/src/hw.py` (both return types are handled,
  and a call that fails falls back to the three calls) and the measured time as
  `CALL_MS["get_color"]`. If the values differ, the color references of `calibrate_colors` would
  not fit readings taken the other way: leave it off.
- **Value changes per second** clearly below 40 while creeping: the sensor measures more rarely
  than the script reads. Set `SN_DIST_MS` to the sensor's period (1000 / changes per second) and
  `ultrasonic_period_s` to the same, and run `sim/tests/test_stopping.py`.
- **Blind zone:** set `ultrasonic_blind_cm` to the edge found. If it is above 8 cm, raise
  `RF_STOP_CM` above it and the smallest `stop_below_cm` the tools accept with it.
- **`loop`:** put the times into `CALL_MS` if they differ from the single calls. Gaps between
  distance readings far above 60 ms mean another call is slow that the script does not read around.
- **The robot stands clearly nearer or farther than asked** in step 4, the same way at every
  speed: `RF_STOP_CM`; growing with speed: `SK_RUNON_S` (farther: lower it towards the measured
  0.03 s) or a delay nobody measured yet (nearer).

### Open points

- **The floor at the robot's real timing.** The floor pattern is read once per loop iteration and
  counts after three equal readings. With about 65 ms per iteration the robot moves 0.9 cm per
  reading at 40 RPM, so a stripe of 1.9 cm does not give three equal readings: in the simulator
  with the call times on, a drive across the line field reports every stripe at 10 and 20 RPM,
  some at 30 RPM and none at 40 RPM, the default speed; with calibrated colors (about half a
  second per iteration) none at any of these speeds. `stop_on_color` rests on the same pattern.
  Not changed here.
- **Stop conditions counted in loop iterations** (`SK_CONFIRM`, `SK_CLEAR_CONFIRM`,
  `SK_LOST_CONFIRM` in `skills.py`) last two to three times as long on the robot as in a 40 Hz
  loop: `turn_until_clear` turns about 20 degrees further than there.
- **Calibrated colors: one probe per iteration** instead of all four would shorten the iteration
  from about 530 to about 200 ms. Not done: it changes what a floor pattern is (four letters read
  at four different times), and the floor needs more than that (point above). The distance does
  not wait for it: it is read between the three calls of every probe, so the gaps between
  distance readings are no longer than with the color names.
- **The motor power read** (32 ms) and the encoder read (27 ms for one wheel, inside the skill's
  step) are the longest stretches without a distance reading with the color names. The distance
  is never read inside a skill's step: a motion that the guard ends in the middle of its own
  step would go on and command the motors.
- **MQTT, display and the script's own Python** per iteration are not measured. The stop does not
  depend on them (`test_slow_loop_iterations`), the floor does.
- **A robot put down inside the blind zone** reads 300 and drives until the motors feel the wall
  (`blocked`). Nothing the ultrasonic sensor reports can tell that case from free space.

## Display labels

A screen of the robot script is a list of labels (`robot/src/ui.py`), drawn by `hw_screen` in
`robot/src/hw.py` with one `cyberpi.display.show_label` call per label. Makeblock's Python API
page documents `show_label(message, size, x, y)` and `display.clear()` ("Clears CyberPi's
screen") and nothing about several labels. Seen on the robot on 2026-11-27: with these four
arguments only the last label of a screen stays visible. Programs written by others for the
CyberPi pass a label number as fifth argument (`index=0`, `index=1`, ...; also positional) to
show several texts at once, and `hw_screen` does the same. None of the following is documented,
so the code assumes it until it is measured:

- `show_label` accepts `index=`, and labels with different numbers are visible together.
- There are at least 8 labels (numbers 0 to 7). The largest screen, the agent's `text_anzeigen`, has
  8: two in the status bar and six lines of text. `sim/tests/test_display.py` fails if a screen
  needs more.
- `clear()` may or may not remove labels with a number above 0. `hw_screen` does not rely on it:
  it draws an empty text into every label the screen before used and the new one does not.

### Steps

1. Upload `robot/tools/hwcheck.py` alone (see [`development.md`](development.md), "Real robots").
   After the turns it shows three screens for 10 s each; the comment above `display_check` says
   what to look for on each.
2. Upload the normal bundle, assign the robot to a team and let the agent call `text_anzeigen` with a
   text of several lines, for example "Schoen, dass du da bist! Team Gallier gruesst dich :)".
   The status bar and all four lines must be visible. Then call `text_anzeigen` with a short text:
   nothing of the long one may be left.

### Results

| Measurement | Value | Date |
| --- | --- | --- |
| hwcheck screen 1: all five rows visible at once, or `HW ERR display labels` | | |
| hwcheck screen 2: only "Zeile A" and "Zeile B", or which rows of screen 1 are left | | |
| hwcheck screen 3: which of L0 to L11 are visible | | |
| Robot script: status bar and every line of a long `show_text` visible | | |
| Robot script: short `show_text` after a long one leaves nothing behind | | |

### What follows

- `HW ERR display labels: TypeError`: the firmware does not take `index=`. Try the positional
  form (`show_label(text, size, x, y, i)`) in `hwcheck.py` and `hw_screen`.
- Fewer than L0 to L7 visible on screen 3: the screens in `ui.py` must get by with that many
  labels (fewer lines for `show_text`, or the status bar as one label); set `LABELS` in
  `sim/fakes/cyberpi.py` to the number found, and the test names the screens that are too big.
- Screen 2 shows only its two rows: `clear()` removes every label, and `hw_screen` can stop
  emptying unused labels (`hw_label_count`). Rows of screen 1 left over: keep it.
- Then replace the `VERIFY` notes at `hw_screen` and the assumptions in `sim/fakes/cyberpi.py`
  with what was measured.
