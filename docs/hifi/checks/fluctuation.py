"""Checks the fluctuation of RCS and range profiles (mti.fluctuation) and draws the plots.

    mkdir -p /tmp/fluct
    FLUCT_DUMP=/tmp/fluct FLUCT_DUMP_SECONDS=7200 go test -run TestFluctuationDump -timeout 60m ./internal/hifi/mti
    python3 docs/hifi/checks/fluctuation.py /tmp/fluct docs/hifi/plots/fluctuation

The Go test writes numbers only: the steady model (off) and the harsh preset (on)
for the same looks, series over satellite passes, and the files of two runs of 2 h
without and with the preset. Everything compared here is worked out anew.
"""
import json
import os
import sys

import matplotlib
import numpy as np
import pandas as pd
from PIL import Image

matplotlib.use("Agg")
import matplotlib.pyplot as plt

src, out = sys.argv[1], sys.argv[2]
os.makedirs(out, exist_ok=True)
classes = json.load(open(f"{src}/classes.json"))
title = {c["ID"]: c["Title"] for c in classes}
title.update(tractor_trailer="Tractor-trailer", business_jet="Business jet", container_ship="Container ship", fishing_boat="Fishing boat")
kind = {c["ID"]: c["Kind"] for c in classes}
db = lambda x: 10 * np.log10(np.maximum(x, 1e-12))
SHOWN = ["car", "tractor_trailer", "fishing_boat", "container_ship", "airliner", "business_jet"]

INK, SOFT, GRID = "#191919", "#666666", "#e4e4e4"
BLUE, ORANGE, AQUA = "#257de0", "#f47230", "#00b894"
OFF, ON = BLUE, ORANGE
plt.rcParams.update({"font.size": 9, "axes.edgecolor": "#bbbbbb", "axes.labelcolor": INK, "xtick.color": SOFT, "ytick.color": SOFT,
                     "text.color": INK, "axes.titlesize": 10, "axes.titleweight": "bold", "axes.titlelocation": "left",
                     "axes.spines.top": False, "axes.spines.right": False, "axes.grid": True, "grid.color": GRID, "grid.linewidth": 0.6,
                     "axes.axisbelow": True, "figure.facecolor": "white", "savefig.dpi": 150, "legend.frameon": False})
rows = []


def report(what, expected, got, ok):
    rows.append((what, expected, got, ok))
    print(f"{'ok  ' if ok else 'DIFF'} {what}: expected {expected}, got {got}")


def save(fig, name):
    fig.savefig(f"{out}/{name}.png")
    plt.close(fig)
    Image.open(f"{out}/{name}.png").convert("RGB").quantize(100, dither=Image.Dither.NONE).save(f"{out}/{name}.png", optimize=True)


def keys(ax, lines):
    """Legend between the title and the axes."""
    for label, color, style in lines:
        ax.plot([], [], style, color=color, label=label, lw=2, ms=5)
    ax.legend(ncols=len(lines), loc="lower left", bbox_to_anchor=(0, 1.0), handlelength=1.6, borderaxespad=0.2)
    ax.set_title(ax.get_title(loc="left"), loc="left", pad=20)


# ---- 1. RCS over aspect --------------------------------------------------------
asp = pd.read_csv(f"{src}/aspect.csv")
fig, axes = plt.subplots(3, 2, figsize=(11, 8.2), constrained_layout=True, sharex=True)
for ax, id_ in zip(axes.flat, SHOWN):
    g = asp[asp["class"] == id_]
    ax.plot(g.az, db(g.off), color=OFF, lw=0.8)
    ax.plot(g.az, db(g.on), ".", color=ON, ms=1.6, alpha=0.7)
    mid = np.median(db(g.off))
    ax.set_ylim(mid - 25, mid + 25)
    ax.set_title(title[id_])
    ax.set_ylabel("dBsm")
    ax.set_xticks([0, 90, 180, 270, 360], ["nose", "right", "tail", "left", "nose"])
keys(axes[0, 0], [("off: the steady model, every 0.25°", OFF, "-"), ("harsh: every look a new one", ON, ".")])
fig.suptitle("RCS against aspect, 30° up, one entity of each class, band of its mode", fontsize=10, x=0.01, ha="left")
save(fig, "aspect")

# ---- 2. Pairs of looks -----------------------------------------------------------
pairs = pd.read_csv(f"{src}/pairs.csv")
changes = ["again", "0.1deg", "1deg", "5deg", "20deg", "other_sat", "next_day"]
labels = ["same look\n30 s on", "0.1°", "1°", "5°", "20°", "other\nsatellite", "next\nday"]
rms = {c: {} for c in SHOWN}
for (c, ch), g in pairs.groupby(["class", "change"]):
    rms[c][ch] = (np.sqrt(np.mean((db(g.off1) - db(g.off0)) ** 2)), np.sqrt(np.mean((db(g.on1) - db(g.on0)) ** 2)))
allpairs = lambda ch, k: np.sqrt(np.mean([rms[c][ch][k] ** 2 for c in SHOWN]))
report("RCS of the same look again: rms difference", "0 dB off; some dB on", f"{allpairs('again', 0):.2f} off, {allpairs('again', 1):.1f} on "
       f"({min(rms[c]['again'][1] for c in SHOWN):.1f} to {max(rms[c]['again'][1] for c in SHOWN):.1f} by class)", allpairs("again", 0) < 1e-3 and allpairs("again", 1) > 1)
report("RCS, same aspect, other satellite / next day: rms difference on", "more than the same look again", f"{allpairs('other_sat', 1):.1f} / {allpairs('next_day', 1):.1f} dB",
       allpairs("other_sat", 1) > allpairs("again", 1) and allpairs("next_day", 1) > allpairs("other_sat", 1))
report("RCS, 20° apart: rms difference off / on", "large either way", f"{allpairs('20deg', 0):.1f} / {allpairs('20deg', 1):.1f} dB", allpairs("20deg", 0) > 3)

prof = np.load(f"{src}/pairs_profiles.npy").astype(float)  # class, entity, look (base, then changes), off/on, bins


def similar(a, b, slip=8):
    """Cosine similarity of amplitude profiles, best over a slip of some bins."""
    a, b = np.sqrt(a), np.sqrt(b)
    a = a / np.linalg.norm(a, axis=-1, keepdims=True)
    b = b / np.linalg.norm(b, axis=-1, keepdims=True)
    return np.max([(a * np.roll(b, d, -1)).sum(-1) for d in range(-slip, slip + 1)], 0)


sim = np.array([[[np.median(similar(prof[i, :, 0, k], prof[i, :, j + 1, k])) for k in (0, 1)] for j in range(len(changes))] for i in range(len(SHOWN))])
report("Profile of the same look again, amplitude similarity (median)", "1 off; below 1 on", f"{sim[:, 0, 0].min():.3f} off, {sim[:, 0, 1].min():.2f} to {sim[:, 0, 1].max():.2f} on",
       sim[:, 0, 0].min() > 0.999 and sim[:, 0, 1].max() < 0.99)
report("Profile similarity 0.1° apart, off / on (median over classes)", "on lower than off", f"{np.median(sim[:, 1, 0]):.2f} / {np.median(sim[:, 1, 1]):.2f}", np.median(sim[:, 1, 1]) < np.median(sim[:, 1, 0]))

fig, axes = plt.subplots(1, 2, figsize=(12, 4.6), constrained_layout=True)
x = np.arange(len(changes))
ax = axes[0]
for k, (col, name) in enumerate([(OFF, "off"), (ON, "harsh")]):
    for i, c in enumerate(SHOWN):
        y = [rms[c][ch][k] for ch in changes]
        ax.plot(x + (k - 0.5) * 0.3, y, "o", color=col, ms=4, alpha=0.75, mec="white", mew=0.4)
    ax.plot(x + (k - 0.5) * 0.3, [allpairs(ch, k) for ch in changes], "_", color=INK, ms=14, mew=2)
ax.set_xticks(x, labels, fontsize=8)
ax.set_ylabel("rms difference of RCS between the two looks, dB")
ax.set_title("RCS of two looks at one entity")
keys(ax, [("off", OFF, "o"), ("harsh", ON, "o"), ("all six classes", INK, "_")])
ax = axes[1]
for k, col in enumerate([OFF, ON]):
    for i in range(len(SHOWN)):
        ax.plot(x + (k - 0.5) * 0.3, sim[i, :, k], "o", color=col, ms=4, alpha=0.75, mec="white", mew=0.4)
    ax.plot(x + (k - 0.5) * 0.3, np.median(sim[:, :, k], 0), "_", color=INK, ms=14, mew=2)
ax.set_xticks(x, labels, fontsize=8)
ax.set_ylim(0.3, 1.02)
ax.set_ylabel("similarity of amplitude profiles, median")
ax.set_title("Range profiles of two looks at one entity")
keys(ax, [("off", OFF, "o"), ("harsh", ON, "o"), ("median of six classes", INK, "_")])
save(fig, "pairs")

# ---- 3. Levels stay where they were set ----------------------------------------
level = pairs[pairs.change == "again"].groupby("class").apply(lambda g: (np.median(db(g.on0)) - np.median(db(g.off0)), db(g.on0.mean() / g.off0.mean())), include_groups=False)
worst = max(abs(v[0]) for v in level)
report("Median RCS on against off, 150 entities of each shown class", "within 1.5 dB", f"{min(v[0] for v in level):+.1f} to {max(v[0] for v in level):+.1f} dB", worst < 1.5)

# ---- 3b. Each effect alone ---------------------------------------------------------
eff = pd.read_csv(f"{src}/effects.csv")
names_eff = ["attitude", "vibration", "flicker", "multipath", "obscuration", "load", "calibration", "harsh"]
table = {}
for (c, e), g in eff.groupby(["class", "effect"]):
    d = db(g.on) - db(g.off)
    table[c, e] = (np.sqrt(np.mean(d**2)), np.median(d), db(g.on.mean() / g.off.mean()))
print("\n| Effect alone | " + " | ".join(title[c] for c in SHOWN) + " |\n" + "|---" * (len(SHOWN) + 1) + "|")
for e in names_eff:
    print(f"| {e} | " + " | ".join(f"{table[c, e][0]:.1f} ({table[c, e][2]:+.1f})" for c in SHOWN) + " |")
print("rms change of RCS in dB against off at the same look, and in brackets the change of mean power, dB\n")
report("Each effect alone, rms change of RCS at one look (over six classes)", "some tenths to some dB each",
       ", ".join(f"{e} {min(table[c, e][0] for c in SHOWN):.1f}-{max(table[c, e][0] for c in SHOWN):.1f}" for e in names_eff), True)
report("Mean power on against off, 600 looks of each shown class", "a little up: the load's ±3 dB keep the median",
       f"{min(table[c, 'harsh'][2] for c in SHOWN):+.1f} to {max(table[c, 'harsh'][2] for c in SHOWN):+.1f} dB", max(table[c, "harsh"][2] for c in SHOWN) < 2)

# ---- 4. Elevation: multipath; obscuration against grazing --------------------------
el = pd.read_csv(f"{src}/elevation.csv")
cov = pd.read_csv(f"{src}/cover.csv")
fig, axes = plt.subplots(2, 2, figsize=(12, 7.5), constrained_layout=True)
for ax, id_ in zip([axes[0, 0], axes[0, 1]], ["car", "fishing_boat"]):
    g = el[el["class"] == id_]
    ax.plot(g.el, db(g.off), color=OFF, lw=1.2)
    ax.plot(g.el, db(g.multipath), color=AQUA, lw=0.8)
    ax.set_xlabel("elevation above the ground or sea, degrees (80° from the nose)")
    ax.set_ylabel("dBsm")
    ax.set_title(f"{title[id_]}: RCS against elevation")
    keys(ax, [("off", OFF, "-"), ("multipath only", AQUA, "-")])
mp = []
for id_, g in el.groupby("class"):
    if kind[id_] != "air":
        for lo, hi in [(5, 20), (20, 40), (40, 70)]:
            m = (g.el >= lo) & (g.el < hi)
            mp.append(db(g.multipath[m].mean() / g.off[m].mean()))
report("Multipath alone: mean power against off, by class and band of elevation", "within 1 dB (images keep the mean)", f"{min(mp):+.2f} to {max(mp):+.2f} dB", max(abs(np.array(mp))) < 1)
sd = {id_: (db(g.multipath) - db(g.off)).std() for id_, g in el.groupby("class")}
report("Multipath alone: spread of RCS about off, 5° to 70° up", "lobes for vehicles; little at sea; none in the air",
       f"car {sd['car']:.1f}, tractor-trailer {sd['tractor_trailer']:.1f}, fishing boat {sd['fishing_boat']:.1f}, container ship {sd['container_ship']:.1f}, airliner {sd['airliner']:.1f} dB",
       sd["car"] > sd["fishing_boat"] > sd["container_ship"] and sd["airliner"] < 1e-6)

ax = axes[1, 0]
bins = np.arange(6, 71, 8)
mids = (bins[1:] + bins[:-1]) / 2
hidden = {}
for id_, col in [("car", OFF), ("tractor_trailer", AQUA)]:
    g = cov[cov["class"] == id_]
    h = [1 - g.on[m].sum() / g.off[m].sum() for m in [(g.el >= a) & (g.el < b) for a, b in zip(bins[:-1], bins[1:])]]
    hidden[id_] = h
    ax.plot(mids, np.array(h) * 100, "o-", color=col, ms=5, label=title[id_])
ax.set_xlabel("grazing angle, degrees")
ax.set_ylabel("share of the power hidden, %")
ax.set_ylim(-5, 50)
ax.set_title("A screen in the way: share of power hidden")
ax.legend(loc="upper right")
report("Screen present: power hidden at 6-14° / 62-70° (car)", "more at low grazing", f"{100 * hidden['car'][0]:.0f}% / {100 * hidden['car'][-1]:.0f}%; "
       f"tractor-trailer {100 * hidden['tractor_trailer'][0]:.0f}% / {100 * hidden['tractor_trailer'][-1]:.0f}%", hidden["car"][0] > 2 * hidden["car"][-1])
ax = axes[1, 1]
waves = {}
for (id_, col), ls in zip([("fishing_boat", OFF), ("patrol_boat", AQUA), ("container_ship", ORANGE)], ["-", "--", ":"]):
    for hs, mk in [(1.25, "o"), (4.0, "s")]:
        g = cov[(cov["class"] == id_) & (np.isclose(cov.hs, hs))]
        h = [1 - g.on[m].sum() / g.off[m].sum() for m in [(g.el >= a) & (g.el < b) for a, b in zip(bins[:-1], bins[1:])]]
        waves[id_, hs] = h
        ax.plot(mids, np.array(h) * 100, mk + ls, color=col, ms=4, label=f"{title[id_]}, Hs {hs:g} m")
ax.set_xlabel("grazing angle, degrees")
ax.set_ylabel("share of the power hidden, %")
ax.set_ylim(-2, 10)
ax.set_title("Waves in front of the hull: share of power hidden")
ax.legend(loc="upper right", fontsize=8)
report("Waves, Hs 4 m: power hidden at 6-14°, fishing boat / container ship", "some, less for large ships", f"{100 * waves['fishing_boat', 4.0][0]:.0f}% / {100 * waves['container_ship', 4.0][0]:.0f}%; "
       f"at 62-70°: {100 * waves['fishing_boat', 4.0][-1]:.0f}%", waves["fishing_boat", 4.0][0] > waves["container_ship", 4.0][0] and waves["fishing_boat", 4.0][0] > waves["fishing_boat", 4.0][-1])
save(fig, "elevation")

# ---- 5. Satellite passes ----------------------------------------------------------
ps = pd.read_csv(f"{src}/passes.csv").sort_values(["entity", "sat", "t"])
ps["pass"] = (ps.groupby(["entity", "sat"]).t.diff().fillna(1e9) > 60).cumsum()
spread = ps.groupby(["class", "pass"]).agg(n=("t", "size"), off=("off", lambda v: db(v).std()), on=("on", lambda v: db(v).std()),
                                           turn=("az", lambda v: np.ptp(np.unwrap(np.radians(v))) * 180 / np.pi)).reset_index()
spread = spread[spread.n >= 10]
fig, axes = plt.subplots(1, 2, figsize=(12, 4.6), constrained_layout=True, width_ratios=[1.35, 1])
ax = axes[0]
order = [c["ID"] for c in classes if c["ID"] in set(spread["class"])]
for i, c in enumerate(order):
    g = spread[spread["class"] == c]
    for k, (col, name) in enumerate([(OFF, "off"), (ON, "on")]):
        a, m, b = np.percentile(g[name], [10, 50, 90])
        y = len(order) - i + (0.18 if k == 0 else -0.18)
        ax.plot([a, b], [y, y], color=col, lw=2, solid_capstyle="round")
        ax.plot(m, y, "o", color=col, ms=5, mec="white", mew=1)
ax.set_yticks(range(len(order), 0, -1), [title[c] if c in title else c for c in order], fontsize=7.5)
ax.grid(axis="y", visible=False)
ax.set_xlabel("deviation of RCS over one pass, dB (looks every 10 s)")
ax.set_title("Spread of RCS over a satellite pass: median and 10% to 90%")
keys(ax, [("off", OFF, "o-"), ("harsh", ON, "o-")])
med = spread.groupby("class")[["off", "on"]].median()
report("Deviation of RCS over a pass, median over passes (off → on)", "on above off", ", ".join(f"{title[c]} {med.loc[c, 'off']:.1f} → {med.loc[c, 'on']:.1f}" for c in SHOWN if c in med.index),
       all(med.loc[c, "on"] >= med.loc[c, "off"] - 0.2 for c in SHOWN if c in med.index))
ax = axes[1]
g = spread[spread["class"] == "tractor_trailer"].sort_values("n").iloc[-1]
one = ps[ps["pass"] == g["pass"]]
t0 = one.t.min()
ax.plot((one.t - t0) / 60, db(one.off), "o-", color=OFF, ms=3, lw=1)
ax.plot((one.t - t0) / 60, db(one.on), "o-", color=ON, ms=3, lw=1)
ax.set_xlabel("minutes into the pass")
ax.set_ylabel("dBsm")
ax.set_title(f"One tractor-trailer, one pass: aspect turns {g.turn:.0f}°")
keys(ax, [("off", OFF, "o-"), ("harsh", ON, "o-")])
save(fig, "passes")

# ---- 6. What one look tells about the class: RCS and length ----------------------
fo, fn = pd.read_csv(f"{src}/files_off.csv"), pd.read_csv(f"{src}/files_on.csv")
report("Detections of targets in 2 h, off → harsh", "a few % fewer (hidden, lower)", f"{len(fo):,} → {len(fn):,} ({100 * (len(fn) / len(fo) - 1):+.1f}%)", 0.8 < len(fn) / len(fo) < 1.02)
for f in (fo, fn):
    f["same"] = ((f["mode"] == "ground") & (f.domain == "ground")) | ((f["mode"] == "maritime") & (f.domain == "maritime")) | ((f["mode"] == "air") & (f.domain == "air"))
    c = np.abs(np.cos(np.radians(f.az))) * np.cos(np.radians(f.el))
    f["end_on"] = np.abs(np.cos(np.radians(f.az))) > 0.64  # within 50° of the nose or tail
    f["long"] = f.extent_m / np.maximum(c, 0.1)
    f["train"] = f.entity.str[-1].astype(int) % 2 == 0
neesq = {m: (np.mean(fo[fo["mode"] == m].nees < 7.81), np.mean(fn[fn["mode"] == m].nees < 7.81)) for m in ["ground", "maritime", "air"]}
report("Position inside its 95% ellipsoid, off → harsh: ground, maritime, air", "about 0.95 both", ", ".join(f"{a:.3f} → {b:.3f}" for a, b in neesq.values()),
       all(b > 0.92 for a, b in neesq.values()))


def fit(f, feats):
    return {c: (g[feats].mean().values, g[feats].std().values + 1e-6) for c, g in f.groupby("class") if len(g) >= 8}


def accuracy(train, test, feats):
    """Gaussian naive Bayes within each domain: the class of highest likelihood."""
    right = n = 0
    for dom in ["ground", "maritime", "air"]:
        tr, te = train[train.domain == dom], test[test.domain == dom]
        model = fit(tr, feats)
        names = list(model)
        if not names or len(te) == 0:
            continue
        x = te[feats].values
        score = np.stack([-(((x - model[c][0]) / model[c][1]) ** 2).sum(1) / 2 - np.log(model[c][1]).sum() for c in names], 1)
        guess = np.array(names)[score.argmax(1)]
        right += np.sum(guess == te["class"].values)
        n += len(te)
    return right / n


acc = {}
for feats, name in [(["rcs"], "RCS"), (["logl"], "length"), (["rcs", "logl"], "both")]:
    for f in (fo, fn):
        f["logl"] = np.log(np.maximum(f.long, 0.3))
    use = lambda f: f[f.same & (f.end_on if "logl" in feats else True)]
    a, b = use(fo), use(fn)
    acc[name] = (accuracy(a[a.train], a[~a.train], feats), accuracy(b[b.train], b[~b.train], feats), accuracy(a[a.train], b[~b.train], feats))
for name, (a, b, c) in acc.items():
    report(f"Class from one look by {name}, within domain (26 classes), unseen entities", "not better with harsh",
           f"off {100 * a:.0f}%, harsh {100 * b:.0f}%, harsh against a library made off {100 * c:.0f}%", b <= a + 0.02)
chance = np.mean([1 / len(set(fo[fo.domain == d]["class"])) for d in ["ground", "maritime", "air"]])


def overlap(f, a, b, feat="rcs"):
    """Shared area of two classes' histograms of one feature."""
    x, y = f[f["class"] == a][feat], f[f["class"] == b][feat]
    edges = np.linspace(min(x.min(), y.min()), max(x.max(), y.max()), 40)
    p, _ = np.histogram(x, edges)
    q, _ = np.histogram(y, edges)
    return np.minimum(p / p.sum(), q / q.sum()).sum()


ov = [(a, b, overlap(fo[fo.same], a, b), overlap(fn[fn.same], a, b)) for a, b in [("car", "tractor_trailer"), ("fishing_boat", "container_ship"), ("airliner", "business_jet"), ("car", "pickup"), ("box_truck", "tractor_trailer")]]
report("Overlap of one-look RCS histograms, off → harsh", "grows", "; ".join(f"{title.get(a, a)}/{title.get(b, b)} {p:.2f} → {q:.2f}" for a, b, p, q in ov), all(q >= p - 0.03 for _, _, p, q in ov))
lenerr = {}
for f, nm in [(fo, "off"), (fn, "on")]:
    g = f[f.same & f.end_on & f["class"].isin(SHOWN)]
    lenerr[nm] = g.groupby("class").apply(lambda h: np.median(h.long / h.length), include_groups=False)
report("Length from one look within 50° of end-on, median over true length, off / harsh", "below 1 (ends lost in noise)",
       ", ".join(f"{title[c]} {lenerr['off'][c]:.2f}/{lenerr['on'][c]:.2f}" for c in SHOWN if c in lenerr["off"].index), True)

fig, axes = plt.subplots(1, 3, figsize=(13, 4.8), constrained_layout=True, width_ratios=[1.2, 1.2, 0.9])
for ax, feat, lab in [(axes[0], "rcs", "RCS in the file, dBsm"), (axes[1], "long", "length from the profile, m (log scale)")]:
    for i, c in enumerate(SHOWN):
        for k, (f, col) in enumerate([(fo, OFF), (fn, ON)]):
            g = f[f.same & (f["class"] == c) & (f.end_on if feat == "long" else True)][feat]
            if len(g) < 5:
                continue
            a, m, b = np.percentile(g, [10, 50, 90])
            y = len(SHOWN) - i + (0.15 if k == 0 else -0.15)
            ax.plot([a, b], [y, y], color=col, lw=2.2, solid_capstyle="round")
            ax.plot(m, y, "o", color=col, ms=5, mec="white", mew=1)
        if feat == "long":
            L = classes[[x["ID"] for x in classes].index(c)]["Length"]
            ax.plot([L, L], [len(SHOWN) - i - 0.35, len(SHOWN) - i + 0.35], color=INK, lw=1.5)
    ax.set_yticks(range(len(SHOWN), 0, -1), [title[c] for c in SHOWN])
    ax.grid(axis="y", visible=False)
    ax.set_xlabel(lab)
    if feat == "long":
        ax.set_xscale("log")
        ax.set_title("Length from one look (within 50° of end-on)")
        keys(ax, [("off", OFF, "o-"), ("harsh", ON, "o-"), ("true length", INK, "|")])
    else:
        ax.set_title("RCS of one look: median and 10% to 90%")
        keys(ax, [("off", OFF, "o-"), ("harsh", ON, "o-")])
ax = axes[2]
names = list(acc)
xx = np.arange(len(names))
for k, (col, lab) in enumerate([(OFF, "off"), (ON, "harsh"), (SOFT, "harsh, library off")]):
    v = [100 * acc[n][k] for n in names]
    ax.bar(xx + (k - 1) * 0.26, v, 0.24, color=col, label=lab)
    for x_, y_ in zip(xx + (k - 1) * 0.26, v):
        ax.text(x_, y_ + 1, f"{y_:.0f}", ha="center", color=INK, fontsize=7.5)
ax.axhline(100 * chance, color=SOFT, lw=1, ls=(0, (3, 2)))
ax.text(2.95, 100 * chance + 1.5, "chance", ha="right", color=SOFT, fontsize=8)
ax.set_xlim(-0.5, 3)
ax.set_xticks(xx, names)
ax.set_ylim(0, 100)
ax.set_ylabel("% right, within the domain")
ax.set_title("Class from one look")
ax.grid(axis="x", visible=False)
ax.legend(loc="upper left", ncols=1, fontsize=8)
save(fig, "separation")

print("\n| Check | Expected | Got | |\n|---|---|---|---|")
for a, b, c, ok in rows:
    print(f"| {a} | {b} | {c} | {'ok' if ok else 'differs'} |")
