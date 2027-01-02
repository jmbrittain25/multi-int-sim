# Making the feeds worse, on purpose

A run can be told to deliver worse feeds than the sensors would, and to have
some entities lie about themselves, to find out what trackers and consistency
checks withstand. Settings go in the file given with `-config`. Left out, they
change nothing: the run is the same files as without them. The same seed and
settings give the same files.

```yaml
quality:
  self_reports:            # one block for each feed: mti, signals, imagery, classification, self_reports
    drop: 0.1              # share of files that never arrive
    delay_factor: 3        # each file takes three times as long as usual,
    delay_add: 2m          # plus two minutes,
    delay_jitter: 30s      # plus up to 30 s, different for each file
    outages:
      - {from: 2h, to: 3h} # nothing measured between these times of the run arrives
  mti:
    error_m: 200           # further error on every place, one sigma on each axis, not owned up to
    sigma_factor: 0.5      # the stated uncertainty halved
    sensor_offset_m: 100   # each sensor has a constant error of its own
  signals:
    offset_m: [900, -600]  # constant error east and north
  classification:
    overconfidence: 3      # stated probabilities sharpened (1 is as honest as the classifier)
    wrong: 0.15            # share of answers replaced by a confident wrong one
lies:
  false_position: 0.05     # shares of those that report themselves
  copied_id: 0.02
  id_change: 0.05
  false_type: 0.05
  offset_km: [5, 40]       # how far off a false place is, at least and at most
  from: 1h                 # nobody lies before this time of the run
```

`off: true` drops a whole feed. `overconfidence` and `wrong` apply to the
classifier and the signals feed, which are the two that say what kind of thing
something is. `sigma_factor` applies to stated covariances; the signals
feed's search region and bearing lines are moved by offsets but not resized.
Imagery's outages and losses take the classifications of those images too.

## The four lies

Entities that report themselves at all can be chosen. Each lie begins at a
moment of its own, in the quarter of the run after `lies.from`, and lasts to the
end. One entity can tell several at once.

| Lie | What it does |
|---|---|
| `false_position` | reports a place 5 to 40 km (`offset_km`) from where it is, in a direction that stays on water for ships and on land for vehicles |
| `copied_id` | sends the address, name and call sign of another that reports steadily, so that two are heard with one address |
| `id_change` | takes a new address and name, of the same country block |
| `false_type` | states another kind, and half of them dimensions to go with it |

## What the truth says

`truth/` gets two more files, which only scores may read:

- `lies.json`: each lie, with the entity, its own and its sent address, from when, the entity
  it copies, the type it states and how far off it reports (`feed.Lie` in `internal/feed/quality.go`).
- `offsets.json`: the constant error that each sensor got (`feed.SensorOffset`).

`truth/links` rows of files that tell a lie have a `lie:<kind>` note.

## A radar that looks often

The radar satellites come back to a place only every few minutes. To study what
a shorter (or longer) revisit does to tracking, the constellation can be
replaced by one notional radar that looks at every cell of the region once every
`every`:

```yaml
mti:
  persistent:
    every: 5s          # how often each cell is looked at
    altitude_km: 1000  # where the radar is, as far as measuring goes
    grazing_deg: 35
    circle: 30m        # once round each cell; negative keeps it south
  region: [[33, 34.5], [34, 34.5], [34, 35.2], [33, 35.2]]   # keep it small: every cell is looked at
```

Its errors, detection probability and blind speeds are computed as for the
satellites, but no sensor can do this over a large area. Set `truth_every` to a
few seconds when the looks are seconds apart. `self_reports`, `signals` and the
imagery are as usual.

## Noise in the radar feed

The radar can be made to report noise and clutter as detections, as a ratio
to its true detections, from 0.1 to 10 and beyond:

```yaml
mti:
  noise:
    ratio: 3   # files of noise for each true detection, in each mode
```

or `sim hifi -noise-ratio 3`. The kinds, where they come from, what their range
profiles look like and how the truth names them are in
[sections/noise.md](sections/noise.md). The true detections of a seed do not
change with the ratio. Independent checks from eight recordings, and how well
simple classifiers tell each kind from targets, are in
[sections/noise-checks.md](sections/noise-checks.md); the summary with plots is
[NOISE-REPORT.md](NOISE-REPORT.md).


## Echoes that do not repeat

Left as it is, the radar gives the same RCS and range profile whenever it sees
an entity at the same aspect, from any satellite and on any day. The
fluctuation block makes each look differ as real ones do: small turns of the
body, vibration, flickering parts, bounces off the ground or sea, walls and
waves in the way, loads that come and go, and a gain error for each satellite.

```yaml
mti:
  fluctuation:
    preset: harsh            # all of the below; any setting given replaces the preset's
    attitude_deg: {ground: 1, maritime: 1, air: 0.5}
    vibration_mm: {ground: 1, maritime: 2, air: 0.5}
    flicker_db: 3
    multipath: {enabled: true, road_roughness_m: 0.003, off_road_roughness_m: 0.03, diffuse: 0.2}
    obscuration: {chance: 0.3, height_m: 1.5, distance_m: 5, width_m: 6, loss_db: 15, waves: 1}
    load: {every: 12h, level_db: 3, share: 0.25}
    calibration_db: 1.5
```

or `sim hifi -fluctuation harsh`, or `FLUCTUATION=harsh` with `docker compose`.
Off, the files are the same as without it. With harsh the same look differs by
about 2.5 dB of RCS, another satellite at the same aspect by 3.6 dB, the next
day by 5 dB; about 4% fewer targets are detected. What each effect does, why
these values and the checks are in [sections/fluctuation.md](sections/fluctuation.md).
