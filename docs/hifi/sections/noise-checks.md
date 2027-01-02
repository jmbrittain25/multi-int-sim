# Radar noise: independent checks

Checks of [noise.md](noise.md) from eight recordings of 6 h from 2027-01-04T07:00Z,
seeds 3 (ratios 0, 0.1, 1, 3, 10) and 7 (ratios 0, 1, 10), made with 05287a0.
That is before 2e3020b, which changed the rate controller because the ratio ran
about 5% low; the ratios below are of the old controller. Kinds and chips did
not change after 05287a0.

`docs/hifi/checks/noise.py` says how to repeat them. It reads the files as a
tracker does (`noisecache.py` keeps what it read in `.cache/`), takes only kinds
and entities from `truth/links`, and works out the rest itself: length and shape
of each profile by rules of its own (a bin stands out 7 dB over the stated noise
and within 25 dB of the peak, gaps up to 5 m), passes, the coastline (the GLOBE
1 km land mask of `global-land-mask`, not the simulator's world) and classifiers
trained on seed 3 and tested on seed 7. Weather is in neither files nor truth,
so sea state and wind cannot be checked; the grazing angle can.

| Check | Expected | Got |
|---|---|---|
| Noise per true file over 6 h, ground / maritime / air, ratio 0.1 (seed 3) | 0.1 | 0.093 / 0.093 / 0.107 |
| the same, ratio 1 (seeds 3; 7) | 1 | 0.94 / 0.94 / 1.05; 0.95 / 1.00 / 1.03 |
| the same, ratio 3 (seed 3) | 3 | 2.84 / 2.82 / 3.07 |
| the same, ratio 10 (seeds 3; 7) | 10 | 9.47 / 9.43 / 10.17; 9.40 / 9.88 / 10.11 |
| Worst half hour off the setting, ratio 10, ground / maritime / air (seed 3) | within about 5% | 16% / 15% / 14% |
| Worst 2 h off the setting, ratio 10 (seeds 3; 7) | within 10% | 8 / 9 / 8%; 12 / 3 / 5% |
| Radar's own noise at ratio 0, share of files (seeds 3; 7) | about 1 in 20 | 5.1%; 5.3% |
| its kinds | false_alarm, sea_spike | 5,656 false alarms and 1 sea spike; 5,766 and 19 |
| its rate per true file, ground / maritime / air (seed 3) | most in the air | 0.009 / 0.002 / 0.40 |
| True files at ratio 0 against 0.1, 1, 3, 10 (seed 3): matched by time, sensor, dwell and entity; identical but for `id` | all | 106,386 of 106,386 at each ratio |
| the same, seed 7, ratios 1 and 10 | all | 103,317 of 103,317 |
| Kinds of noise, ratio 10 seed 3, ground | | false alarm 43%, land 31%, coast 17%, rain 6%, discrete 2.5%, turbine 0.7% |
| maritime | | sea spike 47%, false alarm 35%, coast 12%, rain 3%, discrete 3% |
| air | false alarm, turbines | false alarm 99.1%, turbine 0.9% |
| Coast clutter within 1 km of the GLOBE sea coast / at sea beyond / inland beyond | near the coast | 63% / 8% / 29% |
| the inland part | at lakes | median 47 km inland, in clusters at large lakes, reservoirs, the Dead Sea, the Nile delta and the Suez canal (20% within eight lakes I named) |
| Sea spikes at sea beyond 1 km; land clutter on land beyond 1 km | all | 98.0%; 98.5% |
| Density of coast clutter within 1 km of the coast, over receiver noise | high | 15 (ground) and 17 (maritime) times its mean |
| Sea spikes over receiver noise against grazing angle | (30°/g)², 0.25 to 3 | 1.9 at 8° to 0.11 at 66°; log correlation with that curve 0.99 |
| Places that stay (ratio 10 seed 3): shore / land / turbine | | 5,148 / 9,363 / 1,195 places |
| looks each, median (most); satellites; passes | repeat over passes | 5 (76), 5, 5 / 4 (36), 3, 4 / 3 (22), 3, 3 |
| spread of reported places around their median, r50 (r95) | some tens of m plus errors | 82 (228) / 82 (201) / 73 (136) m; cross-range sigma 160 to 200 m |
| share of coast / land clutter from places that stay | 0.3 | 0.30 / 0.25 |
| Chip size the same at every look of a place: shore, land / turbine | all | 100% / 79% |
| Length at a place, rms from look to look against the spread of random clutter: smoothed (3 m, +2 dB), shore ground, shore maritime, land | small against large | 6 vs 25 m, 15 vs 59 m, 10 vs 14 m |
| the same with the +7 dB length of one look | small against large | 23 vs 25 m, 35 vs 37 m, 5 vs 6 m |
| `ref_bin` minus the chip's middle, 5/50/95%, targets vs noise | alike, ±2 jitter | targets −30/−5/+2.5 (ground), −16/−6/+1.5 (maritime); noise centred on 0; sea spikes and turbines always within ±2.5 |
| AUC of `ref_bin` alone: sea spikes, turbines, discrete clutter at sea | about 0.5 | 0.89, 0.87 to 0.89, 0.81 |
| Chip of 128 bins: targets vs noise, maritime / air | alike | 29% vs 92% / 37% vs 100% |
| `ref_bin` on a half bin: targets vs noise | alike | 49% vs 32% (ground, maritime), 50% vs 14% (air) |
| `pfa`, `dwell_s`, bin, frequency, window, polarization | alike | one value a mode for all |
| Latency, median (97.5%) | alike | 3.9 (8.7 to 8.8) s for targets and every kind |
| Reported altitude of air-mode false alarms vs aircraft, 5/50/95% | alike | 974 / 7,899 / 14,733 vs 176 / 5,872 / 11,409 m |
| the same, air-mode turbines | | −327 / 616 / 1,724 m |
| Files: names and folders against `id` and `available`; duplicates; sets of fields; profile off the 0.1 dB grid; range rate outside the mode's limits | 0; 0; 1; 0; 0 | 0; 0; 1; 0; 0 in all eight |
| Links without a file | none due in the run | 20 to 251, all due after the end |
| Files a second at ratio 10, mean (busiest); MB | | 51.7 (186) and 50.8 (309); 1.9 GB each |
| File size, mean: targets; false alarm, sea spike, rain, discrete; coast; land | | 1.7 kB; 1.4 kB; 2.4 kB; 2.1 kB |

### How well noise can be told from targets

ROC AUC of one feature, noise of a kind against targets of its mode (ratio 10,
seed 3; the better direction):

| Kind, mode | Best single features |
|---|---|
| false_alarm, ground | peak/mean 0.989, SNR 0.985, peak over noise 0.983 |
| false_alarm, maritime; air | peak/mean 0.999; 0.996 |
| coast_clutter, ground; maritime | entropy 0.998; peak/mean 0.997 |
| land_clutter, ground | effective width 0.967, \|range rate\| 0.958 |
| rain_clutter, ground; maritime | entropy 0.999; peak/mean 1.000 |
| sea_spike, maritime | bins over +7 dB 0.944, length 0.937 |
| wind_turbine, ground; air | peak over noise 0.800; effective width 0.846 |
| clutter_discrete, ground | \|range rate\| 0.940, share over +3 dB 0.740 |
| clutter_discrete, maritime | length 0.923, RCS 0.922 |

Small classifiers on eight hand features (length, peak/mean, share over +3 dB,
entropy, spread within the extent, RCS, SNR, |range rate|), one per mode, trained
on s3-r1 and tested on s7-r1. "Caught" is the share of each kind flagged at the
score that keeps 99% of targets; a depth-4 tree has few scores, so at that point
it often catches nothing.

| Mode | Logistic: AUC, balanced accuracy | caught, logistic | Tree, depth 4: AUC, balanced accuracy | caught, tree |
|---|---|---|---|---|
| ground | 0.963, 0.933 | false alarm 0.64, coast 0.84, land 0.51, rain 0.86, turbine 0.05, discrete 0.01 | 0.975, 0.951 | coast 0.13, land 0.23, others 0 |
| maritime | 0.958, 0.890 | false alarm 0.64, sea spike 0.23, coast 0.42, rain 0.69, discrete 0.15 | 0.970, 0.930 | false alarm 0.95, coast 0.95, rain 1.00, sea spike 0.01, discrete 0 |
| air | 0.995, 0.979 | false alarm 0.95, turbine 0 | 0.995, 0.984 | false alarm 0.97, turbine 0 |

Boosted trees for each kind against targets (trained on s3-r1, tested on s7-r1),
adding fields step by step. AUC / share caught at 99% of targets kept:

| Kind, mode | Profile alone | + RCS, SNR, \|rate\| | + grazing, range | + `ref_bin` | + everything else |
|---|---|---|---|---|---|
| false_alarm, ground | 0.992 / 0.75 | 0.999 / 0.98 | 0.999 / 0.98 | 0.999 / 0.98 | 1.000 / 1.00 |
| land_clutter, ground | 0.998 / 0.97 | 1.000 / 1.00 | | | |
| coast, rain (both modes); false_alarm, maritime | 1.000 / 1.00 | | | | |
| wind_turbine, ground | 0.966 / 0.52 | 0.980 / 0.69 | 0.979 / 0.71 | 0.984 / 0.95 | 0.999 / 0.98 |
| clutter_discrete, ground | 0.924 / 0.40 | 0.993 / 0.86 | 0.995 / 0.89 | 0.996 / 0.93 | 0.997 / 0.96 |
| sea_spike, maritime | 0.980 / 0.44 | 0.991 / 0.72 | 0.992 / 0.73 | 0.996 / 0.90 | 0.998 / 0.96 |
| clutter_discrete, maritime | 0.969 / 0.46 | 0.982 / 0.64 | 0.984 / 0.66 | 0.989 / 0.73 | 0.991 / 0.79 |
| false_alarm, air | 0.997 / 0.96 | 1.000 / 1.00 | | | |
| wind_turbine, air | 0.969 / 0.67 | 0.973 / 0.94 | 0.971 / 0.85 | 0.992 / 0.98 | 0.995 / 0.95 |

"Everything else" is the sigmas, covariance, noise level, chip length, altitude
and latency.

## What this finds

- **The ratio holds to a few percent over the run, not over half an hour.** The
  controller of 05287a0 estimates a rate from running totals and does not make
  up what it has missed, so the whole run ends 5 to 6% low in the ground mode
  (both seeds) and in the maritime mode of seed 3, and half hours swing by up to
  ±16% in the same way at every ratio. 2e3020b adds a debt term for this; these
  recordings predate it.
- **True detections do not change with the ratio**: every true file at ratio 0
  is in the runs at 0.1, 1, 3 and 10, identical but for its ID, for both seeds.
- **`ref_bin` still gives noise away.** The extent of a target sits on median 5
  to 6 bins before the chip's middle and seldom after it; every kind of noise is
  centred. Sea spikes and turbines are always within ±2.5 bins, so the field
  alone tells them from targets at AUC 0.87 to 0.89, and adding it to the
  profile raises the share of sea spikes caught at 99% of targets from 0.73 to
  0.90 and of ground turbines from 0.71 to 0.95. The ±2 jitter fixed in 7f0cc3f
  is the same for both, but the offset of targets comes from where their
  signature's bright part lies in the array that the chip is centred on.
- **Chip length and half bins follow the content**, as the docs say, but they
  are easy: at sea 92% of noise chips have 128 bins against 29% of targets, in
  the air 100% against 37%.
- **`clutter_discrete` is hard only in the profile.** It keeps the range rate of
  the clutter it replaces, about 1 to 3 m/s in the ground mode, where few
  targets are, so |range rate| alone has AUC 0.94 and profile with RCS, SNR and
  rate catches 86% of it at 99% of targets kept. At sea it stays the hardest
  kind (79% caught with every field).
- **Receiver noise is not hard near threshold**: peak over mean separates it
  at AUC 0.99 or better in every mode.
- **Coast clutter falls at lake shores too.** 29% of it lies more than 1 km
  inland of the sea, median 47 km, in clusters at large lakes and reservoirs
  (Tuz Gölü, Seyhan, Beyşehir, Eğirdir), the Dead Sea, the Nile delta and the
  Suez canal, in both the ground and the maritime mode. The docs' "coast" does
  not say so; whether lake shores should give as much surf as the sea is open.
- **A place keeps its shape**: its chip size is the same at every look, and a
  smoothed length varies by 6 m from look to look at a shore place against 25 m
  among random shore clutter. Shore and land clutter is only a few dB over noise
  in each bin, so a length read with a +7 dB rule from one look follows the
  speckle and varies as much as random clutter does. Turbines vary (79% keep the
  chip size): a flash or a second point is drawn anew.
- **Air-mode noise altitude is uniform to 15 km**, above where most aircraft
  fly (95% below 11.4 km): above 12 km a file is almost always noise. Air-mode
  turbines report heights near the ground (median 616 m) with 47 to 88 m/s.

![](../plots/noise/ratio.png)
Achieved ratio against the setting, and per half hour over the run. The swings are the same at every ratio.

![](../plots/noise/kinds.png)
Kinds of noise in each mode at ratio 10, seed 3.

![](../plots/noise/coast.png)
Files per area, and each kind over receiver noise (which measures how much each band was looked at), against distance to the GLOBE coast.

![](../plots/noise/map.png)
Where each kind lies at ratio 10, seed 3, and the places that stay. Coast clutter also rings lakes inland.

![](../plots/noise/sea.png)
Sea spikes against grazing angle, with the docs' curve; range rates in the maritime mode.

![](../plots/noise/spots.png)
Looks per place that stays, and the smoothed length of each look at the busiest shore places.

![](../plots/noise/gallery_ground.png)
Ground mode: two random chips of each kind and two cars or trucks of the nearest SNR, in dB over the stated noise.

![](../plots/noise/gallery_maritime.png)
Maritime mode: the same against boats and ships.

![](../plots/noise/gallery_air.png)
Air mode: receiver noise and turbines against aircraft.

![](../plots/noise/features_ground.png)
Features by kind, ground mode.

![](../plots/noise/features_maritime.png)
Features by kind, maritime mode.

![](../plots/noise/features_air.png)
Features by kind, air mode.

## Checked again with the final code

After these checks, feb1a19 moved noise nearer in its chip as targets' bright
parts lie, and the controller of 2e3020b was already in. The same script was run
on three new 6 h recordings of 15939f8 (seeds 3 and 7 at ratio 1, seed 3 at 10;
`python3 docs/hifi/checks/noise.py <bucket>/runs/noise-v2 s3-r1-off s7-r1-off s3-r10-off`).

| Check | Before (05287a0) | Final code |
|---|---|---|
| Noise per true file over 6 h, ground / maritime / air, ratio 1 (seed 3; 7) | 0.94 / 0.94 / 1.05; 0.95 / 1.00 / 1.03 | 0.997 / 1.001 / 1.005; 0.995 / 0.993 / 1.001 |
| the same, ratio 10 (seed 3) | 9.47 / 9.43 / 10.17 | 9.986 / 9.991 / 9.984 |
| Worst half hour off the setting, ratio 10 (seed 3) | 16% / 15% / 14% | 5.8% / 7.9% / 9.8% |
| Worst 2 h off the setting, ratio 10 (seed 3) | 8 / 9 / 8% | 1.0 / 0.6 / 1.1% |
| Worst 2 h, ratio 1 (seeds 3; 7) | | 1.4 / 1.2 / 5.7%; 1.7 / 2.3 / 0.4% |
| Worst half hour, ratio 1 (seeds 3; 7) | | 6.2 / 10.7 / 17.3%; 5.4 / 5.9 / 10.0% |
| `ref_bin` minus the chip's middle, 5/50/95%: targets; sea spikes (maritime) | −16/−6/+1.5; always within ±2.5 | −16/−6/+1.5; −18/−6.5/−0.5 |
| the same: targets; turbines (ground) | −30/−5/+2.5; always within ±2.5 | −29.5/−5/+2.5; −15/−5.5/0 |
| AUC of `ref_bin` alone: sea spikes, ground turbines, discrete clutter at sea | 0.89, 0.87 to 0.89, 0.81 | 0.54 to 0.56, 0.51 to 0.53, 0.60 to 0.61 |
| Boosted trees, sea spikes: share caught at 99% of targets kept, without → with `ref_bin` | 0.73 → 0.90 | 0.74 → 0.76 |
| the same, ground turbines | 0.71 → 0.95 | 0.64 → 0.72 |
| the same, discrete clutter at sea | 0.66 → 0.73 | 0.64 → 0.72 |
| Sea spikes, every field | 0.998 / 0.96 | 0.995 / 0.83 |
| Places that stay: shore / land / turbine; share from places | 5,148 / 9,363 / 1,195; 0.30 / 0.25 | 5,185 / 9,415 / 1,194; 0.30 / 0.25 |

So `ref_bin` no longer gives sea spikes and turbines away. It still adds a
little for clutter built like a target at sea, whose bright points lie a bin or
so nearer than a boat's. The ratio holds to 1% over the run, and over any 2 h
to 2.5% on the ground and at sea and 6% in the air. Half
hours still swing, most in the air mode, where a half hour holds only about a
thousand aircraft detections and the noise of each dwell depends on where the
satellite looks. Single features and the small classifiers came out as before,
within 0.01 to 0.02.

![](../plots/noise/final/ratio.png)
The final code: achieved ratio against the setting, and per half hour.

![](../plots/noise/final/gallery_ground.png)
The final code, ground mode: two random chips of each kind and two targets of the nearest SNR.

![](../plots/noise/final/gallery_maritime.png)
The final code, maritime mode.

![](../plots/noise/final/gallery_air.png)
The final code, air mode.
