# Radar noise: detections of things that are not there

`internal/hifi/mti/noise.go` makes the radar satellites report noise and clutter
as detections, at a rate that is set as a ratio to the true detections. It is
for studies of how early a tracker can throw noise away, and of how features of
the range profile (HRR) and RCS tell noise from targets.

Without settings the radar delivers only its own false alarms, which it has
always made (receiver noise over the threshold, breaking waves from sea state 4
on), about one file in twenty, most of them in the air mode. Two things of
theirs changed with this work, so that noise gives nothing away but its
content: the raised cell of receiver noise lies some bins nearer than the
chip's middle, as the bright part of a target does, instead of exactly in it,
and the radar's own breaking waves have the profile of one (below) and move with
the crests, instead of plain noise. Every true detection is as before.

## Settings

```yaml
mti:
  noise:
    ratio: 3            # files of noise for each true detection, in each mode, over the run
    mix:                # weight of each kind where its conditions are typical
      false_alarm: 1    # receiver noise
      sea_spike: 1      # at sea state 3
      coast_clutter: 0.5 # for a coast that crosses the cell
      land_clutter: 1   # for wind of 5 m/s over flat land
      rain_clutter: 0.5 # for 2 mm/h
      wind_turbine: 0.5 # for fifteen turbines that turn
    lookalike: 0.05     # share of sea, coast and land clutter that is built like a small target
    fixed_share: 0.3    # share of coast and land clutter from places that stay all run
    wind_farms: 0.08    # chance that a cell with land has a wind farm
```

The same is `sim hifi -noise-ratio 3`, or `NOISE=3` for `docker compose`.
The ratio can be anything from 0 to 100; studies use 0.1 to 10. At 10 only one
radar file in eleven is a target.

- **The ratio holds in each mode** (ground, maritime, air). The simulator keeps
  count of true detections and of noise in each mode as the run goes, and draws
  noise for each dwell so that the two stay in the ratio. What the run still
  owes, or has made too much of, is paid back over the next dwells, so the
  ratio holds when traffic grows or falls with the hour. The first minutes
  lean on counts of a run of seed 1. Over 6 h the ratio is within 1% of the
  setting in every mode at ratios 1 and 10; over any 2 h within 2.5% on the
  ground and at sea and 6% in the air. Half hours
  swing more: up to 6% on the ground, 8 to 11% at sea and 10 to 17% in the air,
  where a half hour holds few aircraft.
- **The radar's own false alarms count towards it.** Where they alone are more
  than the ratio asks for (the air mode makes one for every three aircraft), some
  are left out, as a higher threshold would. Only those that pass the test of
  elevation count. At ratio 0.1 the air mode ends some 5 to 10% off, because
  all of it is thinned from its own.
- **The true detections stay the same.** Noise draws from random numbers of its
  own. A seed gives the same true detections, byte for byte apart from the file
  ID, at any ratio (`TestNoiseLeavesTargetsAlone`). IDs come from one counter
  for all, so they tell nothing.
- **Where noise is.** Each dwell gets noise in proportion to weights of its
  cell, so there is more of it where the sea is rough, along coasts, in wind,
  in mountains, in rain and near wind farms:

| Kind | Modes | Weight of a dwell |
|---|---|---|
| `false_alarm` | all | 1 |
| `sea_spike` | maritime | share of sea × ((sea state + 0.5) / 3.5)³ × (30° / grazing)², held to 0.25 to 3 |
| `coast_clutter` | ground, maritime | km of shore in the cell / km across the cell × (1 + sea state) / 4 |
| `land_clutter` | ground | share of land × (0.4 + 0.12 × wind m/s) × (1 + relief / 300 m) |
| `rain_clutter` | ground, maritime | (rain / 2 mm/h)^0.7 |
| `wind_turbine` | ground, air | turbines in the cell / 15, a twentieth when the wind is below 3 m/s |

The sea state of a cell whose middle is on land is read at its nearest sea.

## What each kind looks like

All profiles are made in the same bins, with the same window, noise level,
averaging over three intervals and reading of RCS, length and `ref_bin` as those
of targets. What differs is what lies in the bins.

| Kind | In the profile | Range rate | Strength |
|---|---|---|---|
| `false_alarm` | noise only; the detection cell around the middle holds a little more | anything up to the mode's limit | just over the threshold |
| `sea_spike` | one to three bright points within 4 m, new in each interval | the crest moving downwind at 1.5 + 0.2 wind ± 1 m/s, along the line of sight; the radar's own the same | 0.8 × threshold more, on average |
| `coast_clutter` | at sea coasts and the shores of large lakes: an even plateau 15 to 100 m long (40 to 250 m in the maritime mode), gently wavy, half of them brighter on one side of an edge | 1.5 m/s beyond the least, on average | 1.5 × more |
| `land_clutter` | two to five flat patches of 2 to 12 m within 10 to 60 m | (0.3 + 0.08 wind) m/s beyond the least, never above 2.5 m/s | 0.6 × more |
| `rain_clutter` | the whole chip raised evenly, with a slight slope | wind along the line of sight plus 6 m/s of fall, ±3 m/s | 0.8 × more |
| `wind_turbine` | one point (85%), or a blade that flashes: 10 to 40 m filled at once | up to 45 m/s in the ground mode, 45 to 90 m/s in the air mode | 3 × more; a flash some 15 dB over that |
| `clutter_discrete` | two to five bright points over 3 to 15 m (8 to 40 m at sea) | as the clutter it replaces | as the clutter it replaces |

Where the bright part lies in the chip is drawn as for targets. A target's chip
is centred on all of the entity, and its far parts lie in the shadow of the near
ones or face away, so what stands out lies some bins nearer than the middle: a
median of 5 bins in the ground mode, 6 at sea and 4.5 in the air. Noise moves
nearer by a gamma of shape 2 with those medians, plus a jitter of ±2 bins, so
`ref_bin` tells nothing (only rain, which fills the chip, stays where it is).

Points hold their phase through the dwell, except breaking waves, which
decorrelate within milliseconds and so are drawn anew in each of the three
intervals. Clutter that is spread is drawn anew in each interval too, and is
alike in neighbouring bins as noise is. The strength of the whole is scaled so
that the brightest detection cell holds what passed the threshold.

`clutter_discrete` is the hard case on purpose: 5% (`lookalike`) of the clutter
of sea, coast and land looks like a small boat or vehicle in the profile. The
other kinds are meant to be easy for a person to tell from a target: too short
for their strength, too even, or filling the chip.

## Heights and the test of elevation

Noise passes the same test of elevation as targets: the ground and maritime
modes drop what seems to fly, the air mode what seems to be on the ground and
moves like a vehicle. Noise in the air mode lies at any height up to 15 km
along its line of sight, as noise may lie at any range of the window, so that
its reported altitude spreads as that of aircraft does rather than sitting on
the ground. The radar's own false alarms of the air mode do the same. Aircraft
fly below about 12 km, so a file reported higher is almost always noise; a
real radar's noise is not bounded by where aircraft fly either. Wind turbines in
the air mode report the height of their blades, near the ground, at 45 to 90 m/s,
as real ones do to air surveillance radars.

## What the truth says

A file of noise has no entities in `truth/links`, and its note begins with its
kind. Noise from a place that stays all run adds the place:
`coast_clutter spot:C1234.5`, `land_clutter spot:L1234.5`,
`wind_turbine spot:T1234.12`. The letters are C for shore, L for land and T for
turbines, the number is the cell and the last one the place in it. Each cell has
up to eight such places on its shore and eight on land; `fixed_share` of coast
and land clutter comes from them, every wind turbine does. A place keeps its
shape (length, patches, points) from one look to the next, with new speckle.

Fields that are **alike** for noise and targets, on purpose: chip length rules (128
bins at least, more when what it holds is longer), where the bright part lies in
the chip (`ref_bin`, above), `pfa`, the dwell, sensor and platform, the latency,
the covariance, which follows from the same geometry and strength. Fields that
**differ** because noise differs: the profile, RCS and SNR read from it, the
range rate, where it is, and what follows from how long it is. Short noise gets
the least chip of 128 bins far more often than targets do (92% against 29% at
sea), and a one-bin extent puts `ref_bin` on a whole bin more often; a real chip
would say the same of a short echo. `clutter_discrete` keeps the clutter's slow
range rate (1 to 3 m/s in the ground mode, where few vehicles are), as a fixed
thing that leaks through the filter would.

[noise-checks.md](noise-checks.md) has independent checks of all of this from
eight recordings, with plots, and how well simple classifiers tell each kind
from targets.

## Where the numbers come from

| Kind | What was taken from where |
|---|---|
| Sea spikes | lifetime of seconds but decorrelation within milliseconds, crest speed about 0.8 of the waves', 2 to 3.5 m/s with 1 m/s of spread, some metres in range, mostly at grazing below 25°: Rosenberg 2012 (DSTO-TR-2820); Rosenberg and Bocquet 2015 (DST-Group-TR-3193, K shape 0.6 / 2.6 / 11 at 20 / 30 / 45°); de Wit and Schouten 2008 (TNO, 20 times the exceedances of Gaussian theory) |
| Coast | surf nearly as bright as land and moving at some m/s; training across the edge of land and sea spoils the filter: Haller and Lyzenga 2003; Melvin 2000; Wicks et al. 2006. No published rate: 7 to 14 times the open sea per km² is our choice |
| Land | spectrum of trees in wind, exponential with β = 12 to 4 s/m from light air to gale, so almost nothing beyond 2.5 m/s: Billingsley 2002, ch. 6 |
| Rain | fills the beam; speed is the wind along the line of sight plus 4 to 8 m/s of fall, 2 to 4 m/s of spread: Nathanson; Skolnik |
| Wind turbines | blade tips 60 to 100 m/s, aliased over the whole Doppler band; flashes tens of dBsm at fixed places: Poupart 2003 (QinetiQ); Sandia 2014 (SAND2014-19003) |
| Rates | no ratio of false to true detections is published for any GMTI; specifications quote a false alarm rate of about 0.1 per second (Doerry 2011, SAND2011-1107C). So the ratio is a setting, not a claim |

Features that the literature uses to throw such detections out, and which the
files allow: length in range, peak-to-average, how even the profile is, its
entropy, RCS against the threshold, range rate, and whether a place comes back
(Ousborne et al. 1997, JHU APL; Nguyen et al. 2002, MIT LL Journal 13(2); Shui
et al. 2014). One strong feature the files do not allow: how alike the profiles
of the three intervals are (high for a rigid target, low for spikes, rain and
noise), because a file holds only their average. The real 4607 files may not
hold them either.

## Known limits

- Noise is added, not detected: that it passes the threshold is taken as given
  and its strength drawn. It does not hide targets or raise the threshold
  around them.
- One event gives one detection. A real detector on an even plateau may give
  several next to each other.
- Shapes are drawn from simple rules, not from the physics of clutter at each bin:
  no K-distributed texture of the sea, no Bragg lines.
- No range or Doppler ambiguities, sidelobe detections of strong targets,
  multipath ghosts or jamming.
- Wind farms are invented places, not real ones. A turbine's tower, which
  should lay over into a line of 50 to 150 m, is taken as cancelled by the filter.
- Coast clutter includes the shores of the large lakes, reservoirs and canals
  that the simulator's water holds (about 29% of coast clutter in the checks),
  with the same surf weight as the sea. Lakes have smaller waves, so it is too
  much there.
- A place that stays keeps the same shape in range from every direction it is
  seen from.
- Strong fixed discretes of the land (some 0.4 a km² over 40 dBsm) that leak
  at nearly no speed are only in part in `clutter_discrete` and fixed land spots.
