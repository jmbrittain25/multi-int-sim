# Radar fluctuation: looks that do not repeat

Without this block the signature model is a function of aspect alone: the same
entity at the same aspect gives the same RCS and the same range profile, from any
satellite, on any day. Real echoes are not so kind. The block adds what makes
them change from look to look, so that trackers and classifiers can be tried
against RCS that is as unreliable as it is in the field.

It is off by default. Off, the files are the same, byte for byte, as without
it, for the same seed, with and without the noise of [noise.md](noise.md)
(`TestFluctuationOffIsAsBefore`). On, its draws come from a random stream of
its own (`mti fluctuation`) and from hashes of the dwell and the entity, never
from the radar's own stream. The same seed and settings give the same files.

```yaml
mti:
  fluctuation:
    preset: harsh          # all of the settings below; give any of them to change it
```

or `sim hifi -fluctuation harsh`, or `FLUCTUATION=harsh` with `docker compose`.
With the preset given, any setting written as well replaces the preset's:

```yaml
mti:
  fluctuation:
    preset: harsh
    calibration_db: 0      # all of harsh but the gain error of each satellite
    multipath: {enabled: false}      # and without the bounces
    attitude_deg: {air: 1}           # and aircraft turning more
```

Inside a block only the keys given change; the rest keep the preset's values.
Unknown settings are errors. The code is in
`internal/hifi/mti/fluctuation.go` and `internal/hifi/signature/vary.go`.

## What it does

Each look at an entity gets a variation of its model. The variation is a
function of the dwell and the entity, so the RCS that decides whether it is
detected and the profile and RCS written in its file come from the same draws.

- **Attitude.** The whole body turns a little about each of its axes, new in each
  look: a car rocking on its springs, a helmsman's yaw, turbulence. The line of
  sight and the surface below turn with it in body axes. Ships keep the roll and
  pitch that the world gives them as well.
- **Vibration.** Each scattering centre moves along the line of sight by its
  own small amount: engines, panels, wheels, the hull girder, masts, rigging,
  aerials. That is a phase of 4π/λ times the displacement.
- **Flicker.** Each centre's strength changes by a lognormal factor with its mean
  power kept: mirrors, whips, doors, lashings and the small parts that a rigid
  model holds still.
- **Multipath.** For everything that is not in the air, each part gets images in
  the ground or sea below: once by the surface on the way out or back (at the
  delay of the part's height), and by the surface both ways (twice that). The
  field of one bounce is the Fresnel reflection of dry ground (ε = 5-0.2j) or
  sea water (53-38j) for the polarisation, times Ament's loss for roughness,
  exp(-g²/2) with g = 4π·h·sinψ/λ. The rest of the power scatters diffusely, a
  complex Gaussian of rms `diffuse`·|Γ|·√(1-ρ²), new in each look. The single
  bounce is a bistatic echo; its coherent part is taken as the monostatic echo
  along the bisector at f·cos ψ (Kell 1965). Plates and dihedrals get no images
  (the dihedrals are already the bounce of a wall off the ground); corners get
  only the double bounce. The images are scaled so that the mean power of a look
  stays that of the class, because the levels were calibrated on real targets,
  which stand on the ground too. What multipath does, then, is move power
  between elevations and into extra bins beyond the far end of the profile.
- **Obscuration.** On the ground, with a chance in each look, a screen stands
  between the entity and the radar: a wall, hedge, berm, parked car or the
  corner of a building. What lies below the line from its top to the radar is
  hidden, with a soft edge one Fresnel zone wide, √(λ·gap). A screen of the same
  height hides much more at low grazing than at high. At sea, each low part of a
  ship sees a wave crest of its own between it and the radar.
- **Load.** Each entity changes every so often, at times of its own: loaded or
  empty, covers on or off, cranes and booms moved. Its whole power changes by a
  lognormal factor, and a share of its parts goes or doubles. It stays so until
  the next change.
- **Calibration.** Each satellite reads all RCS with a constant gain error of
  its own. It is in the RCS, the profile and the stated noise of the files, and
  in the stated RCS sigma, but not in the detection decision, as it is an error
  of reading, not of the echo. The radar's gain error of each dwell (0.7 dB) is
  there with or without the block.

## Settings and the harsh preset

| Setting | harsh | Why this value |
|---|---|---|
| `attitude_deg` | ground 1, maritime 1, air 0.5 | Cars roll 3 to 7° for each g sideways (Gillespie 1992): 0.1 to 0.3 g of ordinary driving and bumps give about 1°. A ship's heading wanders about 1° under a helmsman or autopilot. Light turbulence moves aircraft by tenths of a degree. |
| `vibration_mm` | ground 1, maritime 2, air 0.5 | rms phase 0.41, 0.82 and 0.21 rad at 9.8 GHz. Engines and panels of vehicles move by tenths of a mm to a mm (micro-Doppler measurements, Chen 2011). Masts, rigging, aerials and hull flexing of ships move by mm to cm. Skins of aircraft move less. These are round numbers at the rough end. |
| `flicker_db` | 3 | Complex targets change by several dB for turns of a fraction of a degree (Nathanson 1999; Skolnik 2001, fluctuating targets); 3 dB on each part is a round harsh value, not a measurement. |
| `multipath.enabled` | true | |
| `multipath.road_roughness_m` | 0.003 | Asphalt is smooth at X band, a few mm rms (Ulaby, Moore and Fung 1982): most of the bounce is coherent. |
| `multipath.off_road_roughness_m` | 0.03 | Fields, tracks and gravel are cm rough: the coherent bounce is mostly lost above 10° or so. Used for the world's `off_road` and `ramp` phases. |
| `multipath.diffuse` | 0.2 | Diffuse reflection of rough surfaces is 0.35 to 0.4 at low grazing (Barton 2005; Beckmann and Spizzichino 1963) and less at the angles of a satellite. The sea's roughness is a quarter of the significant height of its waves at the ship, a tenth of that in harbour and half at anchor. |
| `obscuration.chance` | 0.3 | A guess for roads in towns, suburbs and farmland: a third of looks with something standing within some metres. No source. |
| `obscuration.height_m` | 1.5 | Mean of an exponential: cars, hedges, fences and walls of 1 to 2 m, now and then a building. |
| `obscuration.distance_m` | 5 | Mean gap beyond the entity's near end, exponential: kerb-side walls and the next car in a queue. |
| `obscuration.width_m` | 6 | Mean width across the line of sight, exponential, placed anywhere across the entity. |
| `obscuration.loss_db` | 15 | Two way. Foliage takes about 1 dB a metre one way at X band (Weissberger 1982; ITU-R P.833); a car or a wall takes much more. |
| `obscuration.waves` | 1 | Scales the crests. Crest heights are Rayleigh with rms a quarter of the significant height (Longuet-Higgins 1952), at any distance up to half a wavelength, 39 times the height for a fully developed sea (Pierson and Moskowitz 1964). A crest passes a tenth of the field one way. 0 turns waves off. |
| `load.every` | 12h | A truck or ship loads about once a day or two. |
| `load.level_db` | 3 | rms of the change of the whole, dB, median kept. An empty flatbed against a loaded one, a deck with and without containers. Harsh for aircraft, which hardly change. |
| `load.share` | 0.25 | Share of parts that go or double with each loading. |
| `calibration_db` | 1.5 | Spaceborne radars are calibrated to 0.3 to 1 dB absolute (TerraSAR-X: better than 0.6 dB, Schwerdt et al. 2010). 1.5 dB is a new or poorly calibrated constellation. |

## Checks

From `TestFluctuationDump` with seed 1 (`FLUCT_DUMP=dir go test -run
TestFluctuationDump -timeout 60m ./internal/hifi/mti`) and `python3
docs/hifi/checks/fluctuation.py dir docs/hifi/plots/fluctuation`. Classes: car, tractor-trailer, fishing boat,
container ship, airliner, business jet, each in the band of its mode, 150
entities of each for the pairs, 600 looks for each effect alone, and two hours
of the whole radar for the files.

| Check | Expected | Got | |
|---|---|---|---|
| RCS of the same look again, rms difference | 0 dB off; some dB on | 0.00 off, 2.5 on (1.2 to 3.0 by class) | ok |
| RCS, same aspect, other satellite / next day, on | more than the same look again | 3.6 / 5.0 dB (off: 0 and 0) | ok |
| RCS, 20° apart, off / on | large either way | 5.1 / 5.1 dB | ok |
| Profile of the same look again, amplitude similarity (median) | 1 off; below 1 on | 1.000 off, 0.78 to 0.90 on | ok |
| Profile similarity 0.1° apart, off / on | on lower | 0.93 / 0.85 | ok |
| Median RCS on against off | within 1.5 dB | -0.7 to +0.7 dB | ok |
| Mean power on against off | a little up: the load keeps the median | +0.0 to +1.4 dB | ok |
| Multipath alone: mean power against off, by class and elevation | within 1 dB | -0.20 to +0.72 dB | ok |
| Multipath alone: spread of RCS about off, 5° to 70° up | lobes for vehicles; little at sea; none in the air | car 1.5, tractor-trailer 1.0, fishing boat 0.3, container ship 0.1, airliner 0.0 dB | ok |
| Screen present: power hidden at 6-14° / 62-70° | more at low grazing | car 37% / 1%, tractor-trailer 19% / -3% | ok |
| Waves of Hs 4 m: power hidden at 6-14° | some, less for large ships | fishing boat 2%, container ship 1%; 1% at 62-70° | ok |
| Deviation of RCS over a pass (median, off → on) | on above off | car 3.2 → 4.2, tractor-trailer 3.4 → 3.5, fishing boat 3.6 → 3.7, container ship 1.9 → 1.8, airliner 3.1 → 3.0, business jet 3.0 → 3.3 | ok |
| Detections of targets in 2 h, off → harsh | a few % fewer | 34,854 → 33,434 (-4.1%) | ok |
| Position inside its 95% ellipsoid, ground, maritime, air | about 0.95 both | 0.948 → 0.947, 0.946 → 0.945, 0.959 → 0.968 | ok |
| Class from one look by RCS, within domain, unseen entities | not better with harsh | off 31%, harsh 23%, harsh against a library made off 22% | ok |
| Class from one look by length | not better with harsh | off 44%, harsh 44%, against a library made off 45% | ok |
| Class from one look by both | not better with harsh | off 48%, harsh 44%, against a library made off 38% | ok |
| Overlap of one-look RCS histograms, off → harsh | grows | car/tractor-trailer 0.31 → 0.42, airliner/business jet 0.14 → 0.31, car/pickup 0.70 → 0.82, box truck/tractor-trailer 0.56 → 0.67 | ok |
| Length from one look within 50° of end-on, over true length, off / harsh | below 1 either way | car 0.48/0.51, tractor-trailer 0.71/0.67, fishing boat 0.62/0.65, container ship 0.96/0.95, airliner 0.84/0.83, business jet 0.65/0.65 | ok |

The classifier of the last rows is a Gaussian naive Bayes on RCS in dB and the
log of the length (the profile's extent over the cosine of the aspect, looks
within 50° of end-on), trained on the files of half of the entities of the
two-hour run and tried on the other half, within each domain, in the mode of
the domain. It is there to show the direction, not as a classifier to use.

Each effect alone, rms change of RCS in dB against off at the same look, and in
brackets the change of mean power in dB (600 looks between 15° and 60° up):

| Effect alone | Car | Tractor-trailer | Fishing boat | Container ship | Airliner | Business jet |
|---|---|---|---|---|---|---|
| attitude | 2.4 (-0.2) | 1.9 (-0.6) | 2.4 (+0.1) | 1.1 (+0.0) | 1.6 (+0.0) | 1.9 (-1.0) |
| vibration | 1.0 (+0.0) | 0.6 (-0.3) | 1.6 (+0.0) | 0.6 (-0.0) | 0.3 (-0.0) | 0.3 (+0.1) |
| flicker | 1.3 (-0.0) | 1.1 (+0.4) | 1.5 (-0.1) | 0.4 (+0.0) | 0.9 (+0.9) | 1.0 (+0.5) |
| multipath | 0.9 (+0.0) | 0.7 (-0.0) | 0.6 (+0.0) | 0.1 (+0.0) | 0.0 | 0.0 |
| obscuration | 1.3 (-0.1) | 0.4 (-0.1) | 0.3 (-0.0) | 0.0 (-0.0) | 0.0 | 0.0 |
| load | 3.2 (+0.9) | 3.3 (+0.1) | 3.4 (+0.7) | 3.0 (+1.4) | 3.2 (+0.7) | 3.2 (+0.4) |
| calibration | 1.7 (+0.0) | 1.7 (+0.2) | 1.7 (-0.2) | 1.7 (+0.0) | 1.7 (-0.1) | 1.7 (-0.1) |
| harsh | 4.8 (+1.1) | 4.5 (+1.3) | 4.7 (+0.7) | 3.7 (+1.4) | 4.2 (+0.0) | 4.2 (+0.9) |

The RCS of the file is the mean over the whole band, which smooths the fine
lobes of one frequency: that is why a turn of 1° changes it by about 2 dB and not
by the full speckle of 5.6 dB. Load is the largest single effect, and the only
one that is the same from one look to the next; all the others are new in each look.

![](../plots/fluctuation/aspect.png)
RCS against aspect at 30° up. The line is the steady model; each dot is one look
with harsh, at its own moment, so it carries that entity's load of the moment
(the tractor-trailer here is some dB below its steady level for most of the
circle). Flashes stay where they are; what lies between them scatters by some dB.

![](../plots/fluctuation/pairs.png)
Two looks at one entity. Off, the same aspect gives the same RCS and profile
from another satellite and on another day; with harsh, the same look differs by
2.5 dB and the profile's similarity drops to about 0.85, as off between looks
1° to 5° apart.

![](../plots/fluctuation/elevation.png)
Top: multipath alone against elevation, 80° from the nose. The images move the
lobes of the car by some dB and hardly touch the boat, whose rough sea keeps
little of the coherent bounce. Bottom: power hidden when a screen stands in the
way, and by waves; both hide more at low grazing, waves very little at the
angles of a satellite.

![](../plots/fluctuation/passes.png)
Left: spread of RCS over a pass of a satellite, looks every 10 s, all classes.
Aspect changes much more over a pass than the block adds, so the spread grows by
up to 1 dB for small vehicles and hardly for ships and aircraft. Right: one pass
of a tractor-trailer: the same flashes, lower between them (its load of the
moment), and no two neighbouring looks alike.

![](../plots/fluctuation/separation.png)
Left and middle: RCS and length from single looks in the files of two hours.
Right: class from one look, within the domain. RCS alone drops from 31% to 23%
right, with about 9% by chance; length, which comes from the profile's extent, hardly
changes.

## Cost

With harsh, `Measure` (RCS and profile of one look, 150 MHz) takes 26-34 µs for
a car (8-14 µs off), 20-32 µs for an airliner (15-24), 94-98 µs for a frigate
(43-50), 120-142 µs for a tanker (79-91) and 176-189 µs for a container ship
(116-119), on a busy shared machine: 1.3 to 2.5 times as long. One simulated second of the whole radar with all files takes 2.8-3.0 ms
against 2.0-2.25 ms off, about 40% more (`BenchmarkStepFiles`).

## Known limits

- The RCS is the mean over the band, so multipath shows more in the profile (extra
  bins beyond the far end, the images) than in RCS. At one frequency the lobes
  would be deeper.
- The bistatic bounce uses Kell's equivalence, which is good for small bistatic
  angles; at steep grazing (the angle is twice the grazing angle) it is rough.
  The diffuse image is placed at the delay of the specular one.
- `diffuse` is one value at all grazing angles; the literature gives it for low
  grazing. The dihedrals of the signature model keep their 2 mm road and are not
  weakened off the road.
- One screen in a look at most, and no roofs, trees or bridges overhead. Whether
  there is one is drawn anew in each look, not kept for a place.
- Waves hide very little at the grazing angles of the satellites. Young, steep
  seas, spray and green water on deck are not modelled.
- Load changes are times, not the stops in the world: a truck may change load
  while driving. Ships do not change draught; no new scatterers are added, parts
  only go or double. Aircraft change as much as trucks, which is too much.
- Attitude and vibration are new in each look: there is no correlation from one
  look to the next of the same pass, and no micro-Doppler within the dwell.
- The load's level keeps the median in dB, so mean power is up to 1.4 dB higher.
- SAR images, helicopter hubs and turning radar antennas are as without the
  block; noise files of [noise.md](noise.md) do not change.
- Calibration is not in the decision whether a target is detected. The radar's
  gain error of each dwell moves the RCS of the file but not its stated noise, as
  before; only calibration moves both.
- Nothing in `truth/` says what the block did to a look.
- Values with no source (the chance, size and gap of screens, the flicker, the
  share of parts that a load changes) are guesses at the rough end, meant to be
  harsh, not typical.

## Sources

- Ament, W. S. (1953). Toward a theory of reflection by a rough surface. *Proc. IRE* 41(1).
- Barton, D. K. (2005). *Radar System Analysis and Modeling*. Artech House.
- Beckmann, P., Spizzichino, A. (1963). *The Scattering of Electromagnetic Waves from Rough Surfaces*. Pergamon.
- Chen, V. C. (2011). *The Micro-Doppler Effect in Radar*. Artech House.
- Gillespie, T. D. (1992). *Fundamentals of Vehicle Dynamics*. SAE.
- ITU-R P.833. Attenuation in vegetation.
- Kell, R. E. (1965). On the derivation of bistatic RCS from monostatic measurements. *Proc. IEEE* 53(8).
- Knott, E. F., Shaeffer, J. F., Tuley, M. T. (2004). *Radar Cross Section*, 2nd ed. SciTech.
- Longuet-Higgins, M. S. (1952). On the statistical distribution of the heights of sea waves. *J. Marine Research* 11.
- Nathanson, F. E. (1999). *Radar Design Principles*, 2nd ed. SciTech.
- Pierson, W. J., Moskowitz, L. (1964). A proposed spectral form for fully developed wind seas. *J. Geophys. Res.* 69(24).
- Schwerdt, M. et al. (2010). Final TerraSAR-X calibration results based on novel efficient methods. *IEEE Trans. Geosci. Remote Sens.* 48(2).
- Skolnik, M. I. (2001). *Introduction to Radar Systems*, 3rd ed. McGraw-Hill.
- Ulaby, F. T., Moore, R. K., Fung, A. K. (1982). *Microwave Remote Sensing*, vol. II. Addison-Wesley.
- Weissberger, M. A. (1982). An initial critical summary of models for predicting the attenuation of radio waves by trees. ECAC-TR-81-101.
