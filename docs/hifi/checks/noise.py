#!/usr/bin/env python3
"""Independent checks of the radar noise of docs/hifi/sections/noise.md, from recordings.

Record one 6 h run for each seed and ratio (the study used seeds 3 and 7):

    cat > study.yaml <<EOF
    start: 2027-01-04T07:00:00Z
    imagery:
      median_delay: 54m
    EOF
    for x in "3 0" "3 0.1" "3 1" "3 3" "3 10" "7 0" "7 1" "7 10"; do set -- $x
      go run ./cmd/sim hifi -config study.yaml -run runs/noise/s$1-r$2 -seed $1 -duration 6h -speed 0 -noise-ratio $2 -fresh
    done

then, with the bucket on disk as a posix S3 server keeps it:

    pip install numpy pandas pyarrow matplotlib scipy scikit-learn global-land-mask
    python3 docs/hifi/checks/noise.py <bucket>/runs/noise [s3-r0 s3-r10 ...]

Nothing of the simulator is used: the files are read as a tracker reads them
(noisecache.py, which keeps what it read in .cache/), truth/links says what each
is, and everything else is worked out here: my own reading of a profile's length
and shape, my own coastline (the GLOBE 1 km land mask of global-land-mask, not
the simulator's), my own passes and my own classifiers. The table goes to
.cache/noise-results.md and the plots to docs/hifi/plots/noise.
"""
import collections, glob, json, os, re, sys
import numpy as np
import pandas as pd
import pyarrow.parquet as pq
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.colors import LinearSegmentedColormap
from scipy import ndimage

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import noisecache as nc

RUNS = sys.argv[1] if len(sys.argv) > 1 else "/home/user/s3data/viz/runs/noise"
WANT = sys.argv[2:]
OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "plots", "noise")
os.makedirs(OUT, exist_ok=True)
BLUE, ORANGE, AQUA, YELLOW, MAGENTA, GREEN, VIOLET, RED = "#257de0", "#f47230", "#00b894", "#f2a600", "#ee7fac", "#008a17", "#6a4ce2", "#ec4647"
INK, GREY, LIGHT = "#191919", "#666666", "#c8c8c8"
KINDS = ["false_alarm", "sea_spike", "coast_clutter", "land_clutter", "rain_clutter", "wind_turbine", "clutter_discrete"]
KC = dict(zip(KINDS, [BLUE, AQUA, ORANGE, GREEN, VIOLET, YELLOW, MAGENTA]))
KC["target"] = INK
MODES = ["ground", "maritime", "air"]
MC = {"ground": BLUE, "maritime": AQUA, "air": ORANGE}
SEQ = LinearSegmentedColormap.from_list("blue", ["#f3f8fe", "#a9ccf5", "#257de0", "#0c3a75"])
plt.rcParams.update({"figure.dpi": 150, "savefig.dpi": 150, "font.size": 9, "axes.spines.top": False, "axes.spines.right": False,
                     "axes.edgecolor": LIGHT, "axes.labelcolor": GREY, "xtick.color": GREY, "ytick.color": GREY, "text.color": INK,
                     "axes.titlesize": 10, "axes.titlelocation": "left", "axes.grid": True, "grid.color": "#ececec", "grid.linewidth": 0.7,
                     "axes.axisbelow": True, "legend.frameon": False, "lines.linewidth": 1.6})
W, E, S, N = 22, 37, 30, 41
results = []


def note(what, expected, got):
    results.append((what, str(expected), str(got)))
    print(f"{what:70s} expected {str(expected):26s} got {got}", flush=True)


def save(fig, name):
    path = os.path.join(OUT, name + ".png")
    fig.savefig(path, bbox_inches="tight", facecolor="white")
    plt.close(fig)
    if name == "map":  # hundreds of thousands of points: 128 colours keep the file small
        from PIL import Image
        Image.open(path).convert("RGB").quantize(128).save(path, optimize=True)


def pct(x):
    return f"{100 * x:.1f}%"


def toms(s):
    return pd.to_datetime(s, utc=True).dt.tz_localize(None).values.astype("datetime64[ms]").astype(np.int64)


# --- recordings ---------------------------------------------------------------
def scenario(root):
    y = open(root + "/truth/scenario.yaml").read()
    start = re.search(r"^start: (\S+)", y, re.M).group(1)
    dur = re.search(r"^duration: (\S+)", y, re.M).group(1)
    h = float(re.search(r"(\d+)h", dur).group(1)) if "h" in dur else 0
    ratio = re.search(r"^    noise:\n        ratio: (\S+)", y, re.M)
    return toms(pd.Series([start]))[0], h, float(ratio.group(1)) if ratio else 0.0


recs = {}
filenotes = []  # checks of the files themselves, made while reading and shown in part 7
LIMITS = {"ground": (0.8, 45), "maritime": (0.5, 45), "air": (15, 450)}
names = WANT or sorted(os.path.basename(p) for p in glob.glob(RUNS + "/s*-r*") if os.path.exists(p + "/truth/entities.json"))
for name in names:
    root = f"{RUNS}/{name}"
    print("reading", name, flush=True)
    df = pd.read_parquet(nc.build(root, name)).rename(columns={"noise": "noise_db"})  # the stated noise level of the profile
    start, hours, ratio = scenario(root)
    seed = int(re.match(r"s(\d+)-", name).group(1))
    ent = {e["id"]: e for e in json.load(open(root + "/truth/entities.json"))}
    links = json.load(open(os.path.join(nc.CACHE, name + "-links.json")))
    df["t"], df["due"] = toms(df.collected), toms(df.available)
    df["noise"] = df.entities == ""
    # The files themselves: names, folders, fields, duplicates, limits.
    bad_key = (df.key_id != df.id).sum() + (df.key_time != df.available.str.replace("-", "").str.replace(":", "").str[:19]).sum()
    bad_min = (df.key_minute != df.available.str[11:13] + df.available.str[14:16]).sum() + (df.key_day != df.available.str[:10].str.replace("-", "")).sum()
    due = np.array(links.get("missing_available_ms", []))
    early = int(np.sum(due < start + hours * 3600000))
    filenotes.append((f"{name}: names and folders that disagree with id and available; links without a file (of them due in the run); files without links",
                      "0; 0; 0 (0); 0", f"{bad_key}; {bad_min}; {links['links_without_file']} ({early}); {(~df.in_links).sum()}"))
    filenotes.append((f"  {name}: duplicate ids; duplicate content; sets of fields; profile values off the 0.1 dB grid", "0; 0; 1; 0",
                      f"{df.id.duplicated().sum()}; {df.sha.duplicated().sum()}; {df['keys'].nunique()}; {df.off_grid.sum()}"))
    out = []
    for m in MODES:
        x = df[df["mode"] == m]
        lo, hi = LIMITS[m]
        out.append(f"{m} {((x.rate.abs() < lo - 1e-9) | (x.rate.abs() > hi + 1e-9)).sum()}")
        for f in ["freq", "bw", "res", "bin_m", "window", "pol", "pfa", "dwell_s"]:
            if x[f].nunique() > 1:
                out.append(f"{m} {f} takes {x[f].nunique()} values")
    filenotes.append((f"  {name}: |range rate| outside the mode's limits; radar settings that vary within a mode", "0; none", ", ".join(out)))
    inr = (df.t >= start) & (df.t < start + hours * 3600000 - 60000)
    sec = df[inr].groupby(df.t // 1000).size()
    filenotes.append((f"  {name}: files a second (mean, busiest); MB", "", f"{inr.sum() / (hours * 3600):.1f}, {sec.max()}; {df['size'].sum() / 1e6:.0f}"))
    df = df.drop(columns=["keys", "key_minute", "key_day", "key_time", "key_id", "available", "c1", "c2", "c4", "pp0", "pp1", "pp2",
                          "pv0", "pv1", "pv2", "freq", "bw", "res", "window", "pol", "l_collected", "l_available", "in_links", "off_grid"])
    df["lat_s"] = (df.due - df.t) / 1000
    first = df.note.str.split(" ").str[0]
    df["kind"] = np.where(df.noise, first, "target")
    df["sub"] = np.where(df.noise, "", df.note)  # rotating_part and the like, of targets
    df["spot"] = df.note.str.extract(r"spot:(\S+)", expand=False)
    df["cls"] = df.entities.str.split(",").str[0].map(lambda e: ent[e]["class"] if e in ent else "")
    df["ekind"] = df.entities.str.split(",").str[0].map(lambda e: ent[e]["kind"] if e in ent else "")
    df["arate"] = df.rate.abs()
    df["ref_off"] = df.ref_bin - df.nb / 2
    df["hour"] = (df.t - start) // 3600000
    # Files whose collection lies in the run and that had time to arrive.
    df["inrun"] = inr
    for c in ["mode", "sensor", "kind", "sub", "cls", "ekind", "note", "feed"]:
        df[c] = df[c].astype("category")
    recs[name] = dict(df=df, seed=seed, ratio=ratio, start=start, hours=hours, root=root, ent=ent, links=links)
    print(f"  {len(df)} files, ratio setting {ratio}", flush=True)

byname = lambda seed, r: next((k for k, v in recs.items() if v["seed"] == seed and v["ratio"] == r), None)
seeds = sorted({v["seed"] for v in recs.values()})
ratios = sorted({v["ratio"] for v in recs.values()})
big = max(recs, key=lambda k: (recs[k]["seed"] == 3, recs[k]["ratio"]))  # the noisiest of seed 3
print("noisiest recording:", big)


# --- 1. how much noise ----------------------------------------------------------
fig, ax = plt.subplots(1, 4, figsize=(13, 3.4), gridspec_kw={"width_ratios": [1.1, 1, 1, 1]})
for name, R in sorted(recs.items(), key=lambda x: (x[1]["seed"], x[1]["ratio"])):
    d = R["df"][R["df"].inrun]
    r = R["ratio"]
    got = []
    for m in MODES:
        x = d[d["mode"] == m]
        nt, nn = (~x.noise).sum(), x.noise.sum()
        got.append(f"{m} {nn / nt:.3f}")
        if r > 0:
            ax[0].scatter(r, nn / nt, color=MC[m], s=18, marker="o" if R["seed"] == 3 else "s", zorder=3, lw=0)
    note(f"noise files / true files, {name}", r if r else "own only, a few %", ", ".join(got))
    if r > 0:
        for j, m in enumerate(MODES):
            x = d[d["mode"] == m]
            half = (x.t - R["start"]) // 1800000
            g = x.groupby(half).noise.agg(["sum", "size"])
            q = g["sum"] / (g["size"] - g["sum"])
            dev = q / r - 1
            c = SEQ(0.35 + 0.65 * np.log10(r / 0.05) / np.log10(200))
            ax[j + 1].plot((q.index + 0.5) / 2, q / r, color=c, ls="-" if R["seed"] == 3 else "--", label=f"{r:g}, seed {R['seed']}")
            cum = x[x.t < R["start"] + 1800000]
            c30 = cum.noise.sum() / (~cum.noise).sum() / r - 1
            hr = x.groupby(x.hour).noise.agg(["sum", "size"])
            hq = hr["sum"] / (hr["size"] - hr["sum"]) / r - 1
            two = x.groupby(x.hour // 2).noise.agg(["sum", "size"])
            tq = two["sum"] / (two["size"] - two["sum"]) / r - 1
            note(f"  {m}: worst 30 min / 1 h / 2 h window off the setting", "within 5% (30 min); 10% (2 h) at 10",
                 f"{pct(dev.abs().max())} / {pct(hq.abs().max())} / {pct(tq.abs().max())}; first 30 min {pct(c30)}")
ax[0].plot([0.05, 20], [0.05, 20], color=GREY, lw=0.8, ls=":")
ax[0].set(xscale="log", yscale="log", xlabel="ratio set", ylabel="noise files / true files", title="Achieved ratio, whole run")
for m in MODES:
    ax[0].scatter([], [], color=MC[m], s=18, label=m)
ax[0].legend(fontsize=7, loc="upper left")
for j, m in enumerate(MODES):
    ax[j + 1].axhline(1, color=GREY, lw=0.8, ls=":")
    ax[j + 1].set(xlabel="hours since the start", title=f"{m}: per half hour / setting", ylim=(0.5, 1.5))
ax[1].set_ylabel("achieved / set")
ax[3].legend(fontsize=7, title="ratio", title_fontsize=7, loc="lower right", ncol=2)
fig.tight_layout()
save(fig, "ratio")

# What the radar delivers by itself.
for name, R in recs.items():
    if R["ratio"] != 0:
        continue
    d = R["df"][R["df"].inrun]
    c = collections.Counter(d[d.noise].kind.astype(str))
    rot = (d["sub"] == "rotating_part").sum()
    note(f"radar's own noise at ratio 0, {name}: share of all files", "about 1 in 20 (docs)",
         f"{pct(d.noise.mean())}: " + ", ".join(f"{k} {v}" for k, v in c.most_common()) + f"; rotating_part (true) {rot}")
    for m in MODES:
        x = d[d["mode"] == m]
        note(f"  own noise per true file at ratio 0, {m}", "air most", f"{x.noise.sum() / (~x.noise).sum():.4f} ({x.noise.sum()} of {len(x)})")
    other = set(c) - {"false_alarm", "sea_spike"}
    note(f"  kinds at ratio 0 other than false_alarm, sea_spike", "none", ", ".join(sorted(other)) or "none")

# --- 2. true detections do not change ----------------------------------------------
def true_keys(df):
    x = df[~df.noise]
    return pd.Series(x.sha.values, index=pd.MultiIndex.from_arrays([x.t, x.sensor.astype(str), x.dwell, x.entities, x["sub"].astype(str)]))


for s in seeds:
    a = byname(s, 0.0)
    if a is None:
        continue
    ka = true_keys(recs[a]["df"])
    note(f"true files of {a} with the same key twice (collected, sensor, dwell, entities, note)", "0", str(ka.index.duplicated().sum()))
    for r in ratios:
        b = byname(s, r)
        if b is None or b == a:
            continue
        kb = true_keys(recs[b]["df"])
        both = ka.index.intersection(kb.index)
        same = (ka.loc[both].values == kb.loc[both].values).sum() if len(both) else 0
        note(f"true files {a} vs {b}: counts; matched; identical apart from id", "equal; all; all",
             f"{len(ka)} vs {len(kb)}; {len(both)}; {same}")
        # The radar's own noise is drawn again when added noise comes in: not promised to stay.
        oa, ob = recs[a]["df"], recs[b]["df"]
        oa = oa[oa.noise]
        ob = ob[ob.noise & ob.kind.isin(["false_alarm", "sea_spike"])]
        k = lambda x: set(zip(x.dwell, x.kind, x.sha))
        note(f"  own noise of {a} found unchanged in {b}", "not promised", f"{len(k(oa) & k(ob))} of {len(oa)}")

# --- coastline of my own ------------------------------------------------------------
# The sea from the GLOBE 1 km land mask (global-land-mask), which knows nothing of
# the simulator. GLOBE counts lakes, reservoirs and canals as land; the
# simulator's water holds large lakes, so shore clutter there shows up "inland".
from global_land_mask import globe
glat = np.arange(N + 0.5, S - 0.5, -1 / 120)
glon = np.arange(W - 0.5, E + 0.5, 1 / 120)
LON, LAT = np.meshgrid(glon, glat)
LAND = globe.is_land(LAT, LON)
kx, ky = 111.32 * np.cos(np.radians(35.5)) / 120, 111.32 / 120  # km a cell


def cell(lon, lat):
    i = np.clip(np.round((N + 0.5 - np.asarray(lat)) * 120).astype(int), 0, len(glat) - 1)
    j = np.clip(np.round((np.asarray(lon) - W + 0.5) * 120).astype(int), 0, len(glon) - 1)
    return i, j


WET_KM = np.where(~LAND, ndimage.distance_transform_edt(~LAND, sampling=(ky, kx)), -ndimage.distance_transform_edt(LAND, sampling=(ky, kx)))
for R in recs.values():
    i, j = cell(R["df"].lon.values, R["df"].lat.values)
    R["df"]["coast_km"] = WET_KM[i, j]  # km from the sea's coast, positive at sea

# How far the simulator's world agrees with it: ships should be at sea, vehicles on land.
R = recs[big]
st = pd.concat([pq.read_table(f, columns=["object", "type", "lon", "lat", "ve", "vn", "phase"]).to_pandas() for f in sorted(glob.glob(R["root"] + "/truth/states/*.parquet"))])
st = st[(st.lon > W) & (st.lon < E) & (st.lat > S) & (st.lat < N)]
i, j = cell(st.lon.values, st.lat.values)
sc = WET_KM[i, j]
sh, ve = st.type.values == "maritime", st.type.values == "ground"
go = np.hypot(st.ve.values, st.vn.values) > 1
note("my coastline (GLOBE sea): true ship states at sea beyond 1 km, under way / berthed", "nearly all / few (ports are land at 1 km)",
     f"{pct(np.mean(sc[sh & go] > 1))} / {pct(np.mean(sc[sh & ~go] > 1))}; on land beyond 1 km under way {pct(np.mean(sc[sh & go] < -1))}")
note("my coastline: true vehicle states on land beyond 1 km; on water beyond 1 km", "nearly all; none",
     f"{pct(np.mean(sc[ve] < -1))}; {pct(np.mean(sc[ve] > 1))} of {ve.sum()}")

# --- 3. which kinds, where ------------------------------------------------------------
share_rows = []
for name, R in sorted(recs.items(), key=lambda x: (x[1]["seed"], x[1]["ratio"])):
    d = R["df"][R["df"].inrun & R["df"].noise]
    if R["ratio"] < 1:
        continue
    for m in MODES:
        x = d[d["mode"] == m]
        c = x.kind.astype(str).value_counts(normalize=True)
        share_rows.append((name, m, c))
        note(f"shares of kinds, {name}, {m}", "mix by place", ", ".join(f"{k} {100 * v:.1f}" for k, v in c.items()))

fig, ax = plt.subplots(1, 1, figsize=(8, 2.6))
rows = [(n, m, c) for n, m, c in share_rows if n == big]
for i, (n, m, c) in enumerate(rows):
    left = 0
    for k in KINDS:
        v = c.get(k, 0)
        if v > 0:
            ax.barh(i, v * 100, left=left, color=KC[k], height=0.6, edgecolor="white", linewidth=1)
            if v > 0.06:
                ax.text(left + v * 50, i, f"{100 * v:.0f}", ha="center", va="center", fontsize=7, color="white")
            left += v * 100
ax.set_yticks(range(len(rows)), [m for _, m, _ in rows])
ax.invert_yaxis()
ax.set(xlabel="share of noise files, %", title=f"Kinds of noise by mode ({big})", xlim=(0, 100))
ax.grid(False)
for k in KINDS:
    ax.bar(0, 0, color=KC[k], label=k.replace("_", " "))
ax.legend(fontsize=7, ncol=4, loc="upper center", bbox_to_anchor=(0.5, -0.32))
save(fig, "kinds")

# Density against the distance to the coast. Receiver noise falls evenly in the
# beam, so it measures how much each band was looked at; the others over it
# say where they gather.
d = recs[big]["df"]
d = d[d.inrun]
edges = np.array([-60, -20, -10, -5, -2, -1, 0, 1, 2, 5, 10, 20, 60])  # the cells of the mask lie 0.9 km apart
mid = (edges[:-1] + edges[1:]) / 2
cells_km2 = kx * ky
area = np.histogram(WET_KM[(LAT > S) & (LAT < N) & (LON > W) & (LON < E)], edges)[0] * cells_km2
fig, ax = plt.subplots(1, 3, figsize=(12.5, 3.4))
xs = np.arange(len(mid))
labels = [f"{a:g}…{b:g}" for a, b in zip(edges[:-1], edges[1:])]
for m, a in zip(["ground", "maritime"], ax[1:]):
    x = d[d["mode"] == m]
    fa = np.histogram(x[x.kind == "false_alarm"].coast_km, edges)[0].astype(float)
    tg = np.histogram(x[~x.noise].coast_km, edges)[0]
    for k in KINDS[1:]:
        h = np.histogram(x[x.kind == k].coast_km, edges)[0]
        if h.sum() < 50:
            continue
        rel = h / np.maximum(fa, 1) / (h.sum() / fa.sum())
        ok = (fa >= 30) & (h > 0)
        a.plot(xs[ok], rel[ok], color=KC[k], marker="o", ms=4, label=k.replace("_", " "))
    a.axhline(1, color=GREY, lw=0.8, ls=":")
    a.set_yscale("log")
    a.set_xticks(xs, labels, rotation=60, fontsize=7)
    a.set(xlabel="km from the coast (GLOBE), negative on land", title=f"{m}: each kind over receiver noise", ylabel="relative density")
    a.legend(fontsize=7)
for m in ["ground", "maritime"]:
    x = d[d["mode"] == m]
    h = np.histogram(x[x.noise].coast_km, edges)[0] / np.maximum(area, 1) / recs[big]["hours"] * 1000
    ax[0].plot(xs, np.where(h > 0, h, np.nan), color=MC[m], marker="o", ms=4, label=f"{m}, noise")
    t = np.histogram(x[~x.noise].coast_km, edges)[0] / np.maximum(area, 1) / recs[big]["hours"] * 1000
    ax[0].plot(xs, np.where(t > 0, t, np.nan), color=MC[m], marker="o", ms=4, ls=":", label=f"{m}, targets")
ax[0].set_yscale("log")
ax[0].set_xticks(xs, labels, rotation=60, fontsize=7)
ax[0].set(xlabel="km from the coast (GLOBE), negative on land", ylabel="files per 1000 km² per hour", title=f"Files per area ({big})")
ax[0].legend(fontsize=7)
fig.tight_layout()
save(fig, "coast")
for k in ["coast_clutter", "sea_spike", "land_clutter", "rain_clutter", "wind_turbine", "clutter_discrete", "false_alarm"]:
    x = d[d.kind == k].coast_km
    if len(x):
        note(f"where {k} lies: within 1 km of the sea coast / at sea beyond / on land beyond", "by kind",
             f"{pct(np.mean(np.abs(x) <= 1))} / {pct(np.mean(x > 1))} / {pct(np.mean(x < -1))} of {len(x)}")
# Inland clutter of the shore: at large lakes and reservoirs, which GLOBE takes for land.
WATERS = {"Tuz Golu": (33.40, 38.80, 40), "Dead Sea": (35.50, 31.50, 30), "Suez canal and Bitter Lakes": (32.35, 30.40, 45),
          "Seyhan reservoir": (35.30, 37.08, 15), "Beysehir": (31.52, 37.75, 25), "Egirdir": (30.85, 38.05, 25),
          "Acigol and Burdur": (30.05, 37.75, 25), "Iznik, Ulubat, Manyas": (28.70, 40.25, 60)}
y = d[(d.kind == "coast_clutter") & (d.coast_km < -1)]
got = []
for nm, (lo, la, rad) in WATERS.items():
    e, n = (y.lon - lo) * 111.32 * np.cos(np.radians(la)), (y.lat - la) * 111.32
    got.append((nm, int((np.hypot(e, n) < rad).sum())))
inl = sum(v for _, v in got)
note("coast clutter more than 1 km inland of the sea coast: how much lies at large inland waters I name", "all of it, if lakes only",
     f"{len(y)} files, median {-np.median(y.coast_km):.0f} km inland ({(y['mode'] == 'maritime').sum()} of the maritime mode); {inl} ({pct(inl / max(len(y), 1))}) within the named waters: " + ", ".join(f"{a} {b}" for a, b in got))
x = d[~d.noise]
for m in ["ground", "maritime"]:
    y = x[x["mode"] == m].coast_km
    note(f"where targets of the {m} mode lie: within 1 km / at sea / on land", "", f"{pct(np.mean(np.abs(y) <= 1))} / {pct(np.mean(y > 1))} / {pct(np.mean(y < -1))}")

# Sea spikes against grazing angle, over receiver noise of the maritime mode at sea.
fig, ax = plt.subplots(1, 2, figsize=(9.5, 3.3))
ge = np.array([6, 10, 15, 20, 25, 30, 35, 40, 50, 60, 71])
gm = (ge[:-1] + ge[1:]) / 2
for name, R in recs.items():
    if R["ratio"] < 3:
        continue
    x = R["df"][R["df"].inrun & (R["df"]["mode"] == "maritime") & (R["df"].coast_km > 2)]
    fa = np.histogram(x[x.kind == "false_alarm"].grazing, ge)[0]
    sp = np.histogram(x[x.kind == "sea_spike"].grazing, ge)[0]
    rel = sp / np.maximum(fa, 1)
    model = np.clip((30 / np.maximum(gm, 5)) ** 2, 0.25, 3)
    k = np.sum(rel * fa) / np.sum(model * fa)
    ax[0].plot(gm, rel, marker="o", ms=4, color=SEQ(0.5 + 0.05 * R["ratio"]), ls="-" if R["seed"] == 3 else "--", label=f"{name}")
    if name == big:
        ax[0].plot(gm, k * model, color=INK, lw=1, label="docs: (30°/grazing)², 0.25 to 3, scaled")
        cc = np.corrcoef(np.log(rel[fa > 30] + 1e-9), np.log(model[fa > 30]))[0, 1]
        note("sea spikes over receiver noise against grazing, maritime, >2 km out", "falls as (30°/g)², held 0.25 to 3",
             f"ratio from {rel[0]:.2f} at {gm[0]:.0f}° to {rel[-1]:.2f} at {gm[-1]:.0f}°; log correlation with the docs' curve {cc:.2f}")
ax[0].set(yscale="log", xlabel="grazing angle, °", ylabel="sea spikes / receiver noise", title="Sea spikes by grazing angle")
ax[0].legend(fontsize=7)
# Range rate of sea spikes: the crest moves downwind, so its speed along the line of sight
# follows the wind's direction. Without the wind, its spread is what can be looked at.
for name, R in recs.items():
    if name != big:
        continue
    x = R["df"][R["df"].inrun & (R["df"]["mode"] == "maritime")]
    for k in ["sea_spike", "coast_clutter", "rain_clutter", "false_alarm"]:
        y = x[x.kind == k].rate
        ax[1].hist(np.clip(y, -12, 12), bins=np.linspace(-12, 12, 97), histtype="step", density=True, color=KC[k], label=k.replace("_", " "))
    y = x[~x.noise & x.ekind.eq("maritime")].rate
    ax[1].hist(np.clip(y, -12, 12), bins=np.linspace(-12, 12, 97), histtype="step", density=True, color=INK, label="ships and boats")
ax[1].set(xlabel="range rate, m/s (clipped at ±12)", ylabel="share per m/s", title="Range rate in the maritime mode")
ax[1].legend(fontsize=7)
fig.tight_layout()
save(fig, "sea")
note("sea state and wind", "", "not in the files or truth: only grazing angle and range rate can be looked at")

# Map of noise by kind, with the places that stay.
d = recs[big]["df"]
d = d[d.inrun & d.noise]
fig, ax = plt.subplots(2, 4, figsize=(14, 6.2))
rng = np.random.default_rng(0)
for a, k in zip(ax.flat, KINDS + ["spots"]):
    a.contour(LON, LAT, LAND.astype(float), levels=[0.5], colors=[LIGHT], linewidths=0.5)
    if k == "spots":
        s = d[d.spot.notna()].groupby("spot").agg(lon=("lon", "median"), lat=("lat", "median"), n=("id", "size"))
        for lt, c in [("C", ORANGE), ("L", GREEN), ("T", YELLOW)]:
            y = s[s.index.str.startswith(lt)]
            a.scatter(y.lon, y.lat, s=1 + 25 * y.n / s.n.max(), facecolors="none", edgecolors=c, lw=0.4,
                      label={"C": "shore", "L": "land", "T": "turbine"}[lt] + f" ({len(y)})")
        a.legend(fontsize=7, loc="lower left")
        a.set_title(f"places that stay: {len(s)}, looks {s.n.sum()}")
    else:
        y = d[d.kind == k]
        if len(y) > 20000:
            y = y.iloc[rng.choice(len(y), 20000, replace=False)]
        a.scatter(y.lon, y.lat, s=0.6, color=KC[k], lw=0, alpha=0.6)
        a.set_title(f"{k.replace('_', ' ')}: {(d.kind == k).sum()}")
    a.set(xlim=(W, E), ylim=(S, N))
    a.set_aspect(1 / np.cos(np.radians(35.5)))
    a.grid(False)
    a.tick_params(labelsize=7)
fig.suptitle(f"Where noise lies, {big} (up to 20,000 points a kind; grey: GLOBE coastline)", x=0.05, ha="left", fontsize=11)
fig.tight_layout()
save(fig, "map")

# --- 4. places that stay ------------------------------------------------------------------
def local_m(lon, lat, lon0, lat0):
    return (np.asarray(lon) - lon0) * 111320 * np.cos(np.radians(lat0)), (np.asarray(lat) - lat0) * 110574


d = recs[big]["df"]
d = d[d.inrun & d.spot.notna()].sort_values("t")
spots = []
for sid, g in d.groupby("spot"):
    passes = 0
    for sen, h in g.groupby("sensor"):
        passes += 1 + int(np.sum(np.diff(h.t.values) > 15 * 60000))
    e, n = local_m(g.lon.values, g.lat.values, np.median(g.lon.values), np.median(g.lat.values))
    r = np.hypot(e - np.median(e), n - np.median(n))
    spots.append(dict(spot=sid, kind=g.kind.iloc[0], n=len(g), sensors=g.sensor.nunique(), passes=passes,
                      hours=(g.t.max() - g.t.min()) / 3.6e6, r50=np.median(r), r95=np.percentile(r, 95), cross=np.median(g.cross_sigma),
                      kinds=",".join(sorted(g.kind.unique())), modes=",".join(sorted(g["mode"].unique()))))
sp = pd.DataFrame(spots)
for lt, nm in [("C", "shore"), ("L", "land"), ("T", "turbine")]:
    y = sp[sp.spot.str.startswith(lt)]
    if len(y):
        note(f"places that stay, {nm}: places; looks each (median, most); satellites; passes", "repeat over passes",
             f"{len(y)}; {y.n.median():.0f}, {y.n.max()}; {y.sensors.median():.0f} (most {y.sensors.max()}); {y.passes.median():.0f} (most {y.passes.max()})")
        note(f"  {nm}: spread of reported places around the median, median of places", "tens of m + errors",
             f"r50 {y.r50.median():.0f} m, r95 {y.r95.median():.0f} m; median cross-range sigma {y.cross.median():.0f} m")
note("  places seen as more than one kind (e.g. clutter_discrete)", "5% of looks", f"{(sp.kinds.str.contains(',')).mean():.2f} of places")
note("  share of coast and land clutter from places that stay",
     "0.3 (fixed_share)", ", ".join(f"{k} {recs[big]['df'].query('kind == @k').spot.notna().mean():.2f}" for k in ["coast_clutter", "land_clutter", "wind_turbine"]))

# Shape from look to look. Shore and land clutter is faint in each bin (a few dB
# over noise), so the +7 dB length of one look follows the speckle; a length
# from the profile smoothed over 3 m, where it passes noise + 2 dB, follows the
# shape. The chip size, which the simulator picks from the drawn span, too.
def smooth_len(p, noise_db, bin_m):
    s = ndimage.uniform_filter1d(10 ** ((p - noise_db) / 10), max(3, int(round(3 / bin_m))))
    up = np.flatnonzero(s > 10 ** 0.2)
    return (up[-1] - up[0] + 1) * bin_m if len(up) else 0.0


dd = recs[big]["df"]
dd = dd[dd.inrun]
fig, ax = plt.subplots(1, 3, figsize=(12.5, 3.4))
ax[0].hist(sp.n, bins=np.arange(0, sp.n.max() + 2, max(1, sp.n.max() // 40)), color=BLUE, rwidth=0.9)
ax[0].set(xlabel="looks at one place in 6 h", ylabel="places", title=f"Looks per place ({len(sp)} places)")
rows = []
rng = np.random.default_rng(0)
for k, m in [("coast_clutter", "ground"), ("coast_clutter", "maritime"), ("land_clutter", "ground"), ("wind_turbine", "ground")]:
    x = dd[(dd.kind == k) & (dd["mode"] == m)]
    if len(x) < 20:
        continue
    fixed, loose = x[x.spot.notna()], x[x.spot.isna()]
    g = fixed.groupby("spot")
    same_nb = (g.nb.nunique() == 1).mean()
    note(f"{k}, {m}: places whose chip size is the same at every look; sd of chip size within places / of random clutter", "all; 0 / large",
         f"{pct(same_nb)}; {np.sqrt((fixed.nb - g.nb.transform('median')).pow(2).mean()):.1f} / {loose.nb.std():.1f} bins")
    cv = (g.len_m.std() / g.len_m.mean())[g.size() >= 4]
    note(f"  +7 dB length of one look, {k}, {m}: rms within a place / sd of random ones", "small / large",
         f"{np.sqrt((fixed.len_m - g.len_m.transform('median')).pow(2).mean()):.1f} / {loose.len_m.std():.1f} m (CV within a place {cv.median():.2f})")
    busy_k = g.size()
    busy_k = busy_k[busy_k >= 8].index[:80]
    y = fixed[fixed.spot.isin(busy_k)]
    r = loose.iloc[rng.choice(len(loose), min(600, len(loose)), replace=False)] if len(loose) else loose
    P = nc.profiles(big, list(y.id) + list(r.id))
    y = y.assign(sl=[smooth_len(P[i], n, b) for i, n, b in zip(y.id, y.noise_db, y.bin_m)])
    r = r.assign(sl=[smooth_len(P[i], n, b) for i, n, b in zip(r.id, r.noise_db, r.bin_m)])
    if len(y):
        gy = y.groupby("spot").sl
        note(f"  smoothed length (3 m, noise + 2 dB), {k}, {m}: rms within a place / sd of random ones", "small / large",
             f"{np.sqrt((y.sl - gy.transform('median')).pow(2).mean()):.1f} / {r.sl.std() if len(r) else float('nan'):.1f} m "
             f"(CV within a place {(gy.std() / gy.mean()).median():.2f}, {len(busy_k)} places with 8 looks or more)")
    rows.append((k, m, y, r))
k, m, y, r = rows[0]
busy = y.groupby("spot").size().sort_values(ascending=False).head(16).index.tolist()
for i, s_ in enumerate(busy):
    z = y[y.spot == s_]
    ax[1].scatter(np.full(len(z), i) + rng.uniform(-0.2, 0.2, len(z)), z.sl, s=7, color=ORANGE, lw=0)
ax[1].set_xticks(range(len(busy)), busy, rotation=70, fontsize=6)
ax[1].set(ylabel="smoothed length, m", title="Shore places, ground mode: each look", ylim=(0, None))
for (k, m, y, r), c in zip(rows[:3], [ORANGE, AQUA, GREEN]):
    if len(y) and len(r):
        gy = y.groupby("spot").sl
        ax[2].hist(np.clip(y.sl - gy.transform("median"), -100, 100), bins=np.linspace(-100, 100, 81), histtype="step", density=True, color=c,
                   label=f"{k.split('_')[0]}, {m}: within a place")
        ax[2].hist(np.clip(r.sl - r.sl.median(), -100, 100), bins=np.linspace(-100, 100, 41), histtype="step", density=True, color=c, ls=":",
                   label=f"{k.split('_')[0]}, {m}: random clutter")
ax[2].set(xlabel="smoothed length minus median, m", ylabel="share per m", title="Same place, new look; against random clutter")
ax[2].legend(fontsize=6)
fig.tight_layout()
save(fig, "spots")

# --- 5. what the chips look like --------------------------------------------------------------
def gallery(mode, kinds, tclasses, title, xlim, fname, R=recs[big], name=big):
    d = R["df"]
    d = d[d.inrun & (d["mode"] == mode)]
    tg = d[~d.noise & d.cls.isin(tclasses) & (d["sub"] == "")]
    kinds = [k for k in kinds if (d.kind == k).sum() >= 2]
    rng = np.random.default_rng(7)
    picks = []
    for k in kinds:
        x = d[d.kind == k]
        a = x.iloc[rng.choice(len(x), min(2, len(x)), replace=False)]
        mates = []
        for _, r in a.iterrows():
            c = tg.iloc[np.argsort(np.abs(tg.snr.values - r.snr))[:20]]
            mates.append(c.iloc[rng.integers(len(c))])
        picks.append((k, list(a.itertuples()), mates))
    ids = [r.id for _, a, b in picks for r in a] + [r.id for _, a, b in picks for r in b]
    prof = nc.profiles(name, ids)
    fig, ax = plt.subplots(len(picks), 4, figsize=(12, 1.55 * len(picks) + 0.6), sharex=True, sharey=True, squeeze=False)
    for i, (k, a, mates) in enumerate(picks):
        for j, r in enumerate(list(a) + mates):
            r = r if hasattr(r, "id") else r
            p = prof[r.id]
            x = (np.arange(len(p)) - r.ref_bin) * r.bin_m
            t = ax[i, j]
            t.plot(x, p - r.noise_db, color=KC[k] if j < 2 else INK, lw=0.8)
            t.axhline(0, color=GREY, lw=0.6, ls=":")
            t.axvspan(x[0], x[-1], color="#f4f4f4", lw=0, zorder=0)
            lab = k.replace("_", " ") if j < 2 else r.cls.replace("_", " ")
            t.set_title(f"{lab}: SNR {r.snr:.0f}, RCS {r.rcs:.0f}, {len(p)} bins", fontsize=7.5)
    for t in ax[-1]:
        t.set_xlabel("m from ref_bin")
    for t in ax[:, 0]:
        t.set_ylabel("dB over noise")
    ax[0, 0].set_xlim(*xlim)
    ax[0, 0].set_ylim(-12, 45)
    fig.suptitle(title + f" ({name}). Left two: noise, drawn at random. Right two: true targets of the nearest SNR. Light grey: the chip", x=0.03, ha="left", fontsize=10)
    fig.tight_layout()
    save(fig, fname)


gallery("ground", ["false_alarm", "coast_clutter", "land_clutter", "rain_clutter", "wind_turbine", "clutter_discrete"],
        ["car", "pickup", "box_truck", "tractor_trailer", "bus"], "Ground mode", (-60, 60), "gallery_ground")
gallery("maritime", ["false_alarm", "sea_spike", "coast_clutter", "rain_clutter", "clutter_discrete"],
        ["fishing_boat", "fast_boat", "patrol_boat", "ferry", "bulk_carrier", "tanker", "container_ship", "frigate"], "Maritime mode", (-200, 200), "gallery_maritime")
gallery("air", ["false_alarm", "wind_turbine"],
        ["airliner", "widebody", "business_jet", "turboprop", "light_aircraft", "helicopter", "fighter", "transport", "drone", "seaplane"], "Air mode", (-60, 60), "gallery_air")

# --- 6. features and how well they separate -------------------------------------------------------
from sklearn.metrics import roc_auc_score
from sklearn.linear_model import LogisticRegression
from sklearn.preprocessing import StandardScaler
from sklearn.pipeline import make_pipeline
from sklearn.tree import DecisionTreeClassifier, export_text
from sklearn.ensemble import HistGradientBoostingClassifier

PROF = ["len_m", "filled_m", "par_db", "fill3", "ent_norm", "eff_m", "in_std", "peak_db", "mean_db", "edge_db"]
KIN = ["rcs", "snr", "arate"]
FEAT = PROF + KIN
NICE = {"len_m": "length above noise, m", "filled_m": "bins over noise+7 dB, m", "par_db": "peak / mean, dB", "fill3": "share of bins > noise+3 dB",
        "ent_norm": "entropy / log(bins)", "eff_m": "effective width, m", "in_std": "sd within extent, dB", "peak_db": "peak over noise, dB",
        "mean_db": "chip mean over noise, dB", "edge_db": "chip ends over noise, dB", "rcs": "RCS, dBsm", "snr": "SNR, dB", "arate": "|range rate|, m/s"}


def at99(y, p):
    """The lowest score that still keeps 99% of targets: flagged are those at or above it (ties count, as trees have few scores)."""
    from sklearn.metrics import roc_curve
    fpr, tpr, thr = roc_curve(y, p)
    i = np.flatnonzero(fpr <= 0.01)[-1]
    return thr[i], fpr[i]


def auc(y, s):
    a = roc_auc_score(y, s)
    return max(a, 1 - a), ("high" if a >= 0.5 else "low")


train = recs[byname(3, 1.0) or big]["df"]
test_name = byname(7, 1.0) or byname(7, 10.0) or big
test = recs[test_name]["df"]
print("train", byname(3, 1.0) or big, "test", test_name)
train, test = train[train.inrun], test[test.inrun]

for m in MODES:
    d = recs[big]["df"]
    d = d[d.inrun & (d["mode"] == m)]
    kinds = [k for k in KINDS if (d.kind == k).sum() >= 30]
    groups = [("target", d[~d.noise & (d["sub"] == "")])] + [(k, d[d.kind == k]) for k in kinds]
    fig, ax = plt.subplots(2, 7, figsize=(15, 5.2), sharey=True)
    for a, f in zip(ax.flat, FEAT + ["nb"]):
        for i, (k, x) in enumerate(groups):
            v = x[f].values
            q = np.percentile(v, [5, 25, 50, 75, 95])
            a.plot([q[0], q[4]], [i, i], color=KC[k], lw=1)
            a.plot([q[1], q[3]], [i, i], color=KC[k], lw=5, solid_capstyle="butt")
            a.plot(q[2], i, "o", color="white", ms=3, mec=KC[k], mew=1)
        a.set_title(NICE.get(f, "chip length, bins"), fontsize=8)
        if f in ("len_m", "filled_m", "eff_m", "nb", "arate"):
            a.set_xscale("symlog", linthresh=1)
    ax[0, 0].set_yticks(range(len(groups)), [k.replace("_", " ") for k, _ in groups], fontsize=7)
    ax[0, 0].invert_yaxis()
    fig.suptitle(f"Features by kind, {m} mode ({big}): 5, 25, 50, 75 and 95%", x=0.03, ha="left", fontsize=11)
    fig.tight_layout()
    save(fig, f"features_{m}")
    tg = groups[0][1]
    for k, x in groups[1:]:
        y = np.r_[np.zeros(len(tg)), np.ones(len(x))]
        best = sorted(((auc(y, np.r_[tg[f].values, x[f].values]), f) for f in FEAT), reverse=True)
        note(f"single-feature AUC, {k} vs targets, {m} (best three)", "profile separates",
             "; ".join(f"{NICE[f]} {a:.3f} ({h})" for (a, h), f in best[:3]) + f"; n {len(x)} vs {len(tg)}")

# Small classifiers: trained on seed 3, tested on seed 7. Per mode.
HAND = ["len_m", "par_db", "fill3", "ent_norm", "in_std", "rcs", "snr", "arate"]
clf_rows = []
for m in MODES:
    a, b = train[train["mode"] == m], test[test["mode"] == m]
    a, b = a[a["sub"] == ""], b[b["sub"] == ""]
    for label, cols in [("profile only", ["len_m", "par_db", "fill3", "ent_norm", "in_std"]), ("hand 8", HAND)]:
        for mk, model in [("logistic", make_pipeline(StandardScaler(), LogisticRegression(max_iter=2000))),
                          ("tree depth 4", DecisionTreeClassifier(max_depth=4, min_samples_leaf=50, random_state=0))]:
            model.fit(a[cols].values, a.noise.values)
            p = model.predict_proba(b[cols].values)[:, 1]
            yb = b.noise.values
            A = roc_auc_score(yb, p)
            acc = np.mean((p > 0.5) == yb)
            thr99, fp = at99(yb, p)  # keeps 99% of targets
            per = ", ".join(f"{k} {np.mean(p[(b.kind == k).values] >= thr99):.2f}" for k in KINDS if (b.kind == k).sum() >= 20) + f" (targets lost {fp:.3f})"
            bacc = 0.5 * (np.mean(p[yb] > 0.5) + np.mean(p[~yb] <= 0.5))
            clf_rows.append((m, label, mk, A, acc, bacc, per))
            note(f"classifier {mk}, {label}, {m}: AUC; accuracy; balanced acc. (train s3, test {test_name})", "",
                 f"{A:.3f}; {acc:.3f}; {bacc:.3f}; noise dropped keeping 99% of targets: {per}")
    tree = DecisionTreeClassifier(max_depth=3, min_samples_leaf=50, random_state=0).fit(a[HAND].values, a.noise.values)
    print(export_text(tree, feature_names=HAND))

# Fields that the docs call alike: do they tell noise from targets?
ALIKE = ["nb", "ref_off", "ref_frac", "lat_s", "pfa", "dwell_s", "bin_m", "rcs_sigma", "range_sigma", "cross_sigma", "rate_sigma", "cov_tr", "noise_db", "size"]
for R in (train, test):
    R["cov_tr"] = np.sqrt(R.c0 + R.c3 + R.c5)
    R["ref_frac"] = (R.ref_bin * 2) % 2
for m in MODES:
    b = test[(test["mode"] == m) & (test["sub"] == "")]
    y = b.noise.values
    parts = []
    for f in ALIKE + (["alt"] if m == "air" else []):
        v = b[f].values
        if np.all(v == v[0]):
            parts.append(f"{f} constant")
            continue
        a_, h = auc(y, v)
        parts.append(f"{f} {a_:.2f}")
    note(f"single-field AUC of fields called alike, {m} ({test_name})", "about 0.5, or following the profile", "; ".join(parts))
    for f in ["nb", "ref_frac"]:
        vt, vn = b[f][~b.noise], b[f][b.noise]
        top_t, top_n = vt.value_counts(normalize=True).head(3), vn.value_counts(normalize=True).head(3)
        fmt = lambda c: ", ".join(f"{k:g}: {v:.2f}" for k, v in c.items())
        note(f"  commonest {f}, targets | noise, {m}", "alike", f"{fmt(top_t)} | {fmt(top_n)}")
    q = lambda v: "/".join(f"{x:.1f}" for x in np.percentile(v, [5, 50, 95]))
    note(f"  ref_bin - chip middle, bins, 5/50/95%: targets | " + " | ".join(k for k in KINDS if (b.kind == k).sum() >= 30) + f", {m}", "alike (±2 jitter)",
         q(b.ref_off[~b.noise]) + " | " + " | ".join(q(b.ref_off[b.kind == k]) for k in KINDS if (b.kind == k).sum() >= 30))
    for k in KINDS:
        x = b[b.kind.isin(["target", k])]
        if (x.kind == k).sum() >= 30:
            a1, _ = auc(x.noise.values, x.ref_off.values)
            a2, _ = auc(x.noise.values, x.ref_off.abs().values)
            if max(a1, a2) > 0.75:
                note(f"  ref_bin alone tells {k} from targets, {m}", "AUC about 0.5", f"AUC {a1:.2f} signed, {a2:.2f} of |offset|")

# What the fields called alike add to a flexible model of the profile, for each kind.
PROF10 = ["len_m", "par_db", "fill3", "ent_norm", "in_std", "peak_db", "filled_m", "eff_m", "mean_db", "edge_db"]
ladder = [("profile", PROF10), ("+ RCS, SNR, |rate|", PROF10 + KIN), ("+ grazing, range", PROF10 + KIN + ["grazing", "range_m"]),
          ("+ ref_bin", PROF10 + KIN + ["grazing", "range_m", "ref_off"]),
          ("+ sigmas, covariance, noise level", PROF10 + KIN + ["grazing", "range_m", "rcs_sigma", "range_sigma", "cross_sigma", "rate_sigma", "cov_tr", "noise_db"]),
          ("+ all of them, chip length, altitude", PROF10 + KIN + ["grazing", "range_m", "ref_off", "nb", "rcs_sigma", "range_sigma", "cross_sigma", "rate_sigma", "cov_tr", "noise_db", "alt", "lat_s"])]
boost_rows = []
for m in ["ground", "maritime", "air"]:
    for k in KINDS:
        A = train[(train["mode"] == m) & (train["sub"] == "") & train.kind.isin(["target", k])]
        B = test[(test["mode"] == m) & (test["sub"] == "") & test.kind.isin(["target", k])]
        if (B.kind == k).sum() < 50 or (A.kind == k).sum() < 50:
            continue
        A = A.sample(min(len(A), 60000), random_state=0)
        out = []
        for lab, cols in ladder:
            g = HistGradientBoostingClassifier(max_iter=150, random_state=0).fit(A[cols].values, A.noise.values)
            p = g.predict_proba(B[cols].values)[:, 1]
            yb = B.noise.values
            t99, _ = at99(yb, p)
            out.append((lab, roc_auc_score(yb, p), np.mean(p[yb] >= t99)))
        boost_rows.append((m, k, (B.kind == k).sum(), out))
        note(f"boosted trees, {k} vs targets, {m}: AUC / share caught keeping 99% of targets", "fields called alike add nothing",
             "; ".join(f"{lab} {au:.3f}/{rc:.2f}" for lab, au, rc in out))

# --- 7. anything else --------------------------------------------------------------------------------
for w in filenotes:
    note(*w)

d = recs[big]["df"]
d = d[d.inrun]
for k in ["target"] + KINDS:
    x = d[d.kind == k]
    if len(x):
        note(f"{big}, {k}: size mean (95%) bytes; latency median (97.5%) s; chip bins 128 share", "alike",
             f"{x['size'].mean():.0f} ({np.percentile(x['size'], 95):.0f}); {x.lat_s.median():.1f} ({np.percentile(x.lat_s, 97.5):.1f}); {np.mean(x.nb == 128):.2f}")
for k in ["sea_spike", "coast_clutter"]:
    x = d[d.kind == k]
    note(f"{big}, {k}: on land beyond 1 km of my coast", "none", f"{np.sum(x.coast_km < -1)} of {len(x)}")
x = d[d.kind == "land_clutter"]
note(f"{big}, land_clutter: at sea beyond 1 km of my coast", "none", f"{np.sum(x.coast_km > 1)} of {len(x)}")
for m in ["ground", "maritime"]:
    x = d[d["mode"] == m]
    note(f"{big}, {m} mode: wind_turbine / sea_spike / land_clutter present", "as the table of modes says",
         f"{(x.kind == 'wind_turbine').sum()} / {(x.kind == 'sea_spike').sum()} / {(x.kind == 'land_clutter').sum()}")
x = d[d["mode"] == "air"]
note(f"{big}, air mode kinds", "false_alarm, wind_turbine", ", ".join(f"{k} {v}" for k, v in x[x.noise].kind.astype(str).value_counts().items()))
ac = x[~x.noise]
for k in ["false_alarm", "wind_turbine"]:
    y = x[x.kind == k]
    if len(y):
        note(f"{big}, air mode, reported altitude of {k} vs aircraft (5/50/95%)", "alike",
             f"{np.percentile(y.alt, [5, 50, 95]).round(0)} vs {np.percentile(ac.alt, [5, 50, 95]).round(0)} m")
        note(f"  air mode, |range rate| of {k} vs aircraft (5/50/95%)", "",
             f"{np.percentile(y.arate, [5, 50, 95]).round(0)} vs {np.percentile(ac.arate, [5, 50, 95]).round(0)} m/s")

with open(os.path.join(nc.CACHE, "noise-results.md"), "w") as f:
    f.write("| Check | Expected | Got |\n|---|---|---|\n" + "".join(f"| {a.strip()} | {b} | {c} |\n" for a, b, c in results))
print("wrote", os.path.join(nc.CACHE, "noise-results.md"))
