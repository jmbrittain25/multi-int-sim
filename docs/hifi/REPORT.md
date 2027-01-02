# The high-fidelity simulator: what it is and how far to trust it

2,000 generic entities move over the eastern Mediterranean for three days. Radar
satellites, signals satellites, imaging satellites, an image classifier and the
entities' own reports observe them. Each measurement is one file, written to an S3
prefix at the simulated moment it would arrive. The basic tracker of
[multi-int-tracker](https://github.com/jmbrittain25/multi-int-tracker) reads that prefix and writes one file per track point to
another, and [in-cluster-viz](https://github.com/jmbrittain25/in-cluster-viz) shows both, live or afterwards. When this was
measured, all three were one repository; the simulator still writes the same files.

**In short**

- All five feeds, the tracker and the map work together over a full 72 hour run: 1.56 million measurements and 1.14 million track points files.
- An independent audit compared the files with the hidden truth. It shares no code with
  the simulator. It passed 62 of 63 checks.
- The weakest part of the data is the size of the location ellipses of fast aircraft in the
  signals feed.
- Nothing has been run on a Mac. The feeds were checked against theory, textbooks and their
  own truth, never against real sensor data.

## Run it

```sh
docker compose up -d --build
```

It starts at 60 times real time. To watch it on the map, start it from
[in-cluster-viz](https://github.com/jmbrittain25/in-cluster-viz) instead, where the bar at the top changes the pace or pauses. The first
signals and images come late, because they take minutes to days of simulated time.

| Setting | Meaning |
|---|---|
| `RUN=night` | name, and so folder, of the run |
| `SPEED=300` | simulated seconds per second; 0 is as fast as possible |
| `DURATION=24h` | length; the default is 72 h |
| `SEED=2` | another world; the same seed gives the same files |

To use your own tracker, let it read `runs/<run>/in/` and write `runs/<run>/out/tracks/`.
[FEEDS.md](FEEDS.md) describes the files.

What it needs: about 4 GB of memory in use on Linux, and about 23 GB of disk for a full 72 hour run with tracks. The data
is only 4 GB, but it is 2.7 million small files. `DURATION=24h` takes a third. At 60 times real time a full run takes 72 minutes.

## The feeds

| Feed | One file is | Delay found (median, longest) | Main models |
|---|---|---|---|
| Radar, `mti` | one detection of something that moves, with range rate, RCS and range profile | 3.9 s, 30 s | 32 satellites, link budget, clutter, blind speeds, terrain, rain |
| `signals` | one interception: only heard, with a bearing, or located | 67 min, 10.5 h | 18 kinds of emitters with scan, pulses and use; time and frequency differences |
| `imagery` | one raw optical or SAR image, 16-bit GeoTIFF | 7.9 h, 60 h | tasking, cloud, sun, shadow, layover, speckle |
| `classification` | one object found in an image | minutes after its image | misses, false alarms, class probabilities |
| `self_reports` | one position that the entity sent itself | 8 min, 9 h | AIS, ADS-B, fleet trackers; stations and satellites |

### Where the truth comes from

Vehicles keep to real roads, ships to lanes that avoid land and pass the Suez Canal, and aircraft
use the runways of 26 real airfields. An amphibious vehicle and a seaplane change domain on the way. In
17 million samples one ship stood on land and 77 vehicles on water, nearly all of them on one badly drawn road.
[More](sections/world.md)

![Tracks of the world](plots/world/tracks.png)

### Radar cross section and range profile

Each of 26 classes is a 3D model of 100 to 1,600 scattering centres. RCS, range profile and SAR image all come from
the same coherent sum at the true aspect, so they agree with each other. A separate calculation in Python
gives the same RCS within 0.003 dB. **Levels were calibrated** to published typical values, so
that they match is no proof; the shapes, flashes and lengths follow from the geometry. [More](sections/signature.md)

![RCS against aspect](plots/signature/polar.png)

![Range profiles while turning](plots/signature/waterfalls.png)
Range profile against aspect. Each scatterer draws a sine wave inside the outline of the class.

### Radar detections

94.7% of ground, 96.3% of maritime and 96.3% of air detections lie within their stated 95% ellipsoid (a four hour run). Of 22,243
detections looked at, one was of something standing still; turning antennas and rotors, which radars do see, are left out. [More](sections/mti.md)

Noise and clutter can be added as detections, from 0.1 to 10 files per true detection (`-noise-ratio`), and each look's RCS and
profile can be made to differ as real ones do (`-fluctuation harsh`). Both are off by default. [The noise report](NOISE-REPORT.md)

![Radar errors](plots/mti/errors.png)

### Signals

A third of the files only say that something was heard, a third give a bearing and a third a position. Bearing errors match their stated
size (1.02 times), and 97% of positions on the surface lie within their 95% ellipse. Nothing was heard from an emitter that was off. [More](sections/sigint.md)

![Who is heard](plots/sigint/who_is_heard.png)

### Images

About 230 images in three days of 32 ports, 26 airfields and 26 ground sites. A 304 m container ship
measures 308 m in the pixels, shadows fall where the sun says, and a boat moving at 2.6 m/s appears
100 m beside its place in a SAR image, as theory asks. Towns and open water look artificial. [More](sections/imagery.md)

![A port by camera and by radar](plots/imagery/pair_port.png)

### Self reports and classification

Reports are truthful; what varies is who sends them and when. Merchant ships and airliners nearly always do, military
ones almost never, cars never. The classifier is a statistical model, not a trained network. When it says 80%, it
is right about 80% of the time. [More](sections/reports.md)

![Stated against true probability](plots/reports/8-reliability.png)

### All feeds on the same entity

![Five entities through all feeds](plots/audit/follow.png)
From the third full run. Self reports lie nearest to the truth, then radar, then signals.

## The audit

It ran on three full runs, all with seed 1:

| Run | Passed | What failed |
|---|---|---|
| First | 58 of 63 | IDs and addresses gave the entity away; ships cut short in the ground mode; ellipses of aircraft too small |
| Second, with tracker and map | 60 of 63 | repairing the cut ships had shifted their measured range by up to 100 m; one tanker outside the region was noted as parked in the Atlantic; aircraft as before |
| Third, the delivered code, simulator alone | 62 of 63 | ellipses of aircraft, see the limits |

The tracker and the map ran on the second run. The two later fixes touch about one radar detection in a hundred, so its tracker figures should hold.

[The audit page](sections/audit.md) lists every check with its expected value.

## The tracker and the map

Their reports moved with them: [the basic tracker](https://github.com/jmbrittain25/multi-int-tracker/blob/main/docs/tracker/README.md),
[the fusion](https://github.com/jmbrittain25/multi-int-tracker/blob/main/docs/fusion/REPORT.md) and [the map](https://github.com/jmbrittain25/in-cluster-viz/blob/main/docs/viewer/README.md).

## Checks of the whole

| Check | Result |
|---|---|
| Simulator killed three times in a one hour run and started again | all 14,827 files, truth included, identical to an undisturbed run |
| Tracker killed twice on the files of that run and started again | all 10,548 track files identical |
| Service of the map killed during the final run and started again | it went on where it was, and ended with all 1,558,684 measurements and 1,138,441 track points |
| World of 12 different seeds over 72 h | runs through (before, some seeds crashed) |
| Map service stopped at awkward moments while it takes up a run | each file stored once, none lost (`TestFollowRun`, 5 runs in a row) |
| Memory of all services in the final run | 1.0 GB simulator, 0.5 GB tracker, 0.2 GB map, 1.5 GB ClickHouse, and S3 held to 1 GB: 4.2 GB at most |
| Final run, 72 h as fast as possible on 4 shared cores | 45 minutes with tracker and map, which ended 3 minutes later; 16 minutes for the simulator alone |

## Choices I made that you may want to change

- Radar, satellites and emitters have round, typical values of the kind. None copies a real system.
- Radar sees a moving entity every few minutes, because I assumed 32 radar satellites. Fewer would make tracking much
  harder (`mti` in the settings).
- About half the fishing boats report always or sometimes, and military entities almost never. The shares are judgement.
- More entities move at a time than in life, since parked ones teach a tracker little.
- Truth is saved once a minute.

## Known limits

- No jamming, false self reports, decoys, or false positions, though they are common in this region.
- Vehicles do not queue, overtake or avoid each other. The road map is coarse, so traffic is dense on few roads.
- Ellipses of located fast aircraft are too small: 5% of squared errors are above 13.4 times what is stated,
  where it should be 6.0.
- Range errors of ships repeat from look to look by about 8 m, so averaging does not remove them.
- False alarms can be told apart a little from weak real targets by their range profile.
- Each radar satellite jumps by about 160 m every six hours, when its orbit data are renewed.
- Satellite radars at low angles would see ships 16 to 19 dB brighter by one textbook formula. Another one is met.

## Repeat the checks

Each script in [checks](checks) says at its top how to run it. `docs/hifi/checks/audit.py s3://viz/runs/demo`
audits any run, including yours.
