# Radar noise and harsher RCS: report of 2027-01-02

Justin asked for three things in the night of 1 to 2 January 2027, for the HRR
feature studies:

1. Radar detections that are only noise, with HRR chips that do not look like
   ships or vehicles: shorter, or much more even, easy for a person to tell.
2. A rate set from 10% of true detections up to ten times them (one true
   detection in eleven files), with more noise near coasts and in rough seas.
3. RCS that changes with aspect more harshly and realistically, as a control
   for the feature studies.

All three are in the simulator, off by default, on branch
`claude/project-thread-me60q9` of multi-int-sim (on top of PR 3).

**In short**

- `sim hifi -noise-ratio X` (or `mti.noise.ratio` in the YAML, `NOISE=X` with
  compose) makes X files of noise for each true detection, in each radar mode.
  Over 6 h the ratio came out at 0.099 to 0.100 at a setting of 0.1, 0.993 to
  1.005 at 1 (two seeds) and 9.98 to 9.99 at 10, in every mode.
- Noise comes in seven kinds: receiver noise, breaking-wave sea spikes, coast
  clutter, land clutter, rain, wind turbines, and a 5% share of clutter built
  like a small target. Each dwell gets more where the sea is rough, along
  coasts, in wind, in mountains, in rain and near wind farms. A third of coast
  and land clutter, and all turbines, come from fixed places that come back
  look after look.
- The true detections are the same, byte for byte apart from the file ID, at
  every ratio. An independent check matched all 106,386 true files of seed 3
  and 103,317 of seed 7.
- Receiver noise, coast clutter, land clutter and rain are easy: the chip alone
  tells them from targets at AUC 0.99 to 1.00. Sea spikes, turbines and the
  target-like share are hard on the chip alone, as a real radar's are, and give
  themselves away by range rate, RCS and SNR.
- `sim hifi -fluctuation harsh` makes each look differ as real ones do. The
  same look again now differs by 2.5 dB rms (0 before), another satellite by
  3.6 dB, the next day by 5.0 dB. Telling the class from one look by RCS falls
  from 31% to 23%; by length it stays at 44%.
- The independent check found one real give-away: where the chip's bright part
  sat. Noise was centred in the chip, targets sit some bins nearer. That is
  fixed and checked again (below).

## How to use it

```sh
sim hifi -noise-ratio 3                      # three files of noise per true detection
sim hifi -noise-ratio 10 -fluctuation harsh  # the hardest case
NOISE=1 FLUCTUATION=harsh docker compose up  # with compose
```

The truth names each file of noise: it has no entities in `truth/links`, and
its note begins with its kind (`sea_spike`, `coast_clutter spot:C1234.5`, ...).
The settings, the weights of each kind and the sources are in
[sections/noise.md](sections/noise.md); the fluctuation block is in
[sections/fluctuation.md](sections/fluctuation.md).

## What it was before

The radar already made some noise of its own, without a setting: receiver noise
over the threshold (about 5% of files, almost all in the air mode, one for every
three aircraft), breaking waves from sea state 4 on (1 to 19 in a 6 h run) and
rotating parts of targets. All of them had a chip of plain noise. These still
happen and count towards the ratio; where they alone are more than the ratio
asks for, some are left out, as a higher threshold would. They now have the
chips of their kind too.

## What the noise looks like

Two random chips of each kind (left) next to two true targets of the nearest
SNR (right), in dB over the stated noise level, from a run of the final code at
ratio 10:

![](plots/noise/final/gallery_ground.png)

![](plots/noise/final/gallery_maritime.png)

![](plots/noise/final/gallery_air.png)

| Kind | Where | Chip |
|---|---|---|
| receiver noise | all modes | noise only, one detection cell a little higher |
| sea spike | rough sea, low grazing | one to three points within 4 m, new in each of the three intervals |
| coast clutter | shores | an even plateau of 15 to 100 m (40 to 250 m at sea) |
| land clutter | land in wind, mountains | two to five flat patches within 10 to 60 m |
| rain | rain | the whole chip raised |
| wind turbine | wind farms | one point, or a flash that fills 10 to 40 m |
| clutter like a target | 5% of sea, coast and land clutter | two to five bright points over 3 to 15 m (8 to 40 m at sea) |

The galleries show the one thing to keep in mind about "easy for a person":
faint targets look like noise too. A fishing boat at SNR 19 dB is a few bins
some dB over the floor, as a sea spike is.

## Checks

An agent that shares no code with the simulator read eight 6 h recordings as
a tracker would, took only kinds and entities from the truth, and worked out the
rest itself (its own length rules, its own GLOBE coastline, its own passes and
classifiers trained on seed 3 and tested on seed 7). The full table is in
[sections/noise-checks.md](sections/noise-checks.md). The recordings it used
were made before the last two fixes, so its ratios are of the older controller.

![](plots/noise/ratio.png)

![](plots/noise/coast.png)

![](plots/noise/map.png)

![](plots/noise/spots.png)

What held: true detections unchanged at every ratio; sea spikes at sea (98%),
land clutter on land (98.5%); coast clutter 15 to 17 times denser within 1 km
of the coast; sea spikes against grazing angle on the documented curve (log
correlation 0.99); fixed places come back 3 to 5 times each over several
satellites and passes, with the same chip size every time; latency, `pfa`,
dwell and radar settings the same for noise and targets; no anomalies in names,
folders, duplicates, fields or limits.

### How well noise can be told from targets

Boosted trees for each kind against targets, adding fields step by step. AUC,
then the share of the kind caught when 99% of targets are kept:

| Kind, mode | Chip alone | + RCS, SNR, range rate | + everything |
|---|---|---|---|
| coast, rain (both modes); receiver noise at sea | 1.000 / 1.00 | | |
| land clutter, ground | 0.998 / 0.97 | 1.000 / 1.00 | |
| receiver noise, ground | 0.992 / 0.75 | 0.999 / 0.98 | 1.000 / 1.00 |
| receiver noise, air | 0.997 / 0.96 | 1.000 / 1.00 | |
| wind turbine, ground | 0.966 / 0.52 | 0.980 / 0.69 | 0.999 / 0.98 |
| clutter like a target, ground | 0.924 / 0.40 | 0.993 / 0.86 | 0.997 / 0.96 |
| sea spike | 0.980 / 0.44 | 0.991 / 0.72 | 0.998 / 0.96 |
| clutter like a target, at sea | 0.969 / 0.46 | 0.982 / 0.64 | 0.991 / 0.79 |

"Everything" included `ref_bin`, which should have added nothing and did: that
is the give-away fixed below.

### What the checks found, and what was done

| Found | Done |
|---|---|
| Where the bright part sits in the chip (`ref_bin`) gave noise away: targets' sit a median of 5 to 6 bins nearer than the chip's middle, because the chip is centred on all of the entity and its far parts are shadowed. Noise sat in the middle. Alone it told sea spikes and turbines from targets at AUC 0.87 to 0.89. | Fixed: noise moves nearer in its chip by a spread fitted to targets of each mode. See the re-check below. |
| The ratio ran 5 to 6% low over 6 h in the ground and maritime modes, and half hours swung by up to 16%. | Fixed: the controller pays back what it owes. Over 6 h it is within 1% at ratios 1 and 10, over any 2 h within 2.5% on the ground and at sea and 6% in the air. Half hours still swing by 6 to 17%. |
| 29% of coast clutter lies at the shores of large lakes, reservoirs, the Dead Sea and the Suez canal. | Documented. The simulator's water includes them; they get as much surf as the sea, which is too much. |
| Target-like clutter keeps the slow range rate of clutter (1 to 3 m/s in the ground mode). | Kept and documented: a fixed thing that leaks through the filter is slow. |
| Air-mode noise reports heights up to 15 km, above where aircraft fly. | Kept and documented: a real radar's noise is not bounded by traffic. |
| The radar's own sea spikes moved with a random rate. | Fixed: they move with the crests as the added ones do. |
| Short noise gets the least chip of 128 bins far more often than targets (92% against 29% at sea). | Kept: chip size follows length, as it would in real data. |

### Re-check after the fix

The same script on three new 6 h recordings of the final code (seeds 3 and 7
at ratio 1, seed 3 at 10):

| Check | Before | Final code |
|---|---|---|
| Noise per true file, ground / maritime / air, ratio 1, seed 3 | 0.94 / 0.94 / 1.05 | 0.997 / 1.001 / 1.005 |
| the same, ratio 10, seed 3 | 9.47 / 9.43 / 10.17 | 9.986 / 9.991 / 9.984 |
| AUC of `ref_bin` alone: sea spikes; ground turbines; target-like clutter at sea | 0.89; 0.87 to 0.89; 0.81 | 0.54 to 0.56; 0.51 to 0.53; 0.60 to 0.61 |
| Sea spikes caught at 99% of targets kept, without → with `ref_bin` | 0.73 → 0.90 | 0.74 → 0.76 |
| Ground turbines, the same | 0.71 → 0.95 | 0.64 → 0.72 |

Everything else came out as before, within 0.01 to 0.02. `ref_bin` still
adds a little for the target-like clutter at sea, whose bright points lie a bin
or so nearer than a boat's.

![](plots/noise/final/ratio.png)

## The RCS control

The fluctuation block adds small turns of the body, vibration, flickering parts,
bounces off ground or sea, walls and waves in the way, loads that come and go,
and a gain error for each satellite. `harsh` turns all of them on at values from
the literature or, where none exists, round values at the rough end.

![](plots/fluctuation/pairs.png)

![](plots/fluctuation/separation.png)

| Measure | Off | Harsh |
|---|---|---|
| RCS of the same look again, rms difference | 0 dB | 2.5 dB (1.2 to 3.0 by class) |
| Same aspect from another satellite / the next day | 0 / 0 dB | 3.6 / 5.0 dB |
| Profile similarity of the same look again | 1.00 | 0.78 to 0.90 |
| Median RCS, harsh against off | | within 0.7 dB |
| Detections of targets in 2 h | 34,854 | 33,434 (4.1% fewer) |
| Positions inside their 95% ellipsoid | 0.95 | 0.95 |
| Class from one look: by RCS / by length / by both | 31% / 44% / 48% | 23% / 44% / 44% |

So with harsh fluctuation RCS from one look is worth much less, and length from
the chip holds up. A simulated second costs about 40% more with it on.

## Recordings

Made in this workspace with a local S3 server, 6 h from 2027-01-04T07:00Z with
the robustness study's settings (`start`, imagery `median_delay: 54m`):

- `runs/noise/s3-r{0,0.1,1,3,10}`, `runs/noise/s7-r{0,1,10}`: made with the
  noise model before the last two fixes; the independent checks used these.
- `runs/noise-v2/s3-r0.1-off`, `s3-r1-off`, `s7-r1-off`, `s3-r10-off`: the final code (15939f8).

A 6 h run takes 2.5 minutes at ratio 0 and 13 at ratio 10, and about 2 GB at
ratio 1 and 9 GB at 10. The two HRR feature threads recorded their own runs of
seeds 3 and 7 at 0.1 to 10 from the same branch. To make one:

```sh
go run ./cmd/sim hifi -config study.yaml -run runs/noise/s3-r1 -seed 3 -duration 6h -speed 0 -noise-ratio 1 -fresh
```

## Choices made for you to confirm

- **Noise chips follow the same length rules as targets** (128 bins at least,
  more when what they hold is longer), rather than being smaller arrays. A
  smaller array would be a give-away no real radar makes.
- **5% of clutter is built like a small target**, the hard case. More would
  make the study harder; real rates are not published.
- **30% of coast and land clutter comes from fixed places**, and wind farms
  stand in 8% of cells with land. Both are guesses.
- **Coast clutter is 7 to 14 times the open sea per km².** No published rate.
- **The ratio is per mode.** At 10, each of ground, maritime and air gets ten
  files of noise per true detection.
- **Some differences are kept because a real radar has them.** Target-like
  clutter moves slowly, as fixed things that leak through the filter do.
  Air-mode noise reports heights up to 15 km, above where aircraft fly. Short
  noise gets the smallest chip far more often than targets. Each of these is a
  real feature, so a classifier may learn it.

## Limits

- Noise is added, not detected: it does not hide targets or raise the
  threshold around them. One event gives one detection.
- Shapes follow simple rules, not the physics of each bin: no K-distributed sea
  texture, no Bragg lines, no ambiguities, sidelobes, ghosts or jamming.
- The files hold only the average of the three intervals of a dwell. How alike
  the three are is one of the strongest features in the literature, and the
  files cannot show it. Real 4607 files may not either.
- Lake shores get the surf of the sea. Wind farms are invented places.
- Fluctuation values without a source are round guesses (obscuration chance,
  loads), and each look's fluctuation is drawn anew, with no correlation from
  one look to the next.
- Nothing was checked against real radar data.
