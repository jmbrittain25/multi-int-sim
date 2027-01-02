"""Reading recordings of radar noise for noise.py: one Parquet of fields and profile features per recording.

Independent of the simulator's code: it reads the JSON files as a tracker would,
joins truth/links, and works out every feature of the range profile by rules of
its own. A million small files take minutes, so what is read is kept under
.cache/ at the top of the repository and reused while the recording is unchanged.
"""
import glob, hashlib, json, os
from concurrent.futures import ThreadPoolExecutor
from multiprocessing import Pool
import numpy as np
import pandas as pd
import pyarrow as pa
import pyarrow.parquet as pq

CACHE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "..", ".cache")
VERSION = 5  # of what is cached; a new one rebuilds

# My own rules for the profile, the same for every file.
ABOVE_DB = 7.0      # a bin "stands out" 7 dB over the stated mean noise (5x; 3 averaged looks pass it at 4e-5)
BELOW_PEAK_DB = 25  # and within 25 dB of the peak, above the Taylor window's side lobes of -35 dB
GAP_M = 5.0         # gaps of up to 5 m (at least 3 bins) still belong to one thing


def features(p_db, noise_db, bin_m):
    """Shape of one profile, by the rules above. p_db: dB per bin."""
    p_db = np.asarray(p_db, float)
    nb = len(p_db)
    lin, n = 10 ** (p_db / 10), 10 ** (noise_db / 10)
    top = int(np.argmax(p_db))
    peak = p_db[top]
    thr = max(noise_db + ABOVE_DB, peak - BELOW_PEAK_DB)
    up = np.flatnonzero(p_db > thr)
    gap = max(3, int(round(GAP_M / bin_m)))
    first = last = top
    if len(up):
        # Grow from the peak across gaps of up to `gap` bins.
        i = np.searchsorted(up, top)
        j = i
        while j + 1 < len(up) and up[j + 1] - up[j] <= gap:
            j += 1
        k = i
        while k - 1 >= 0 and up[k] - up[k - 1] <= gap:
            k -= 1
        first, last = int(min(up[k], top)), int(max(up[j], top))
    ex = np.maximum(lin - n, 0)
    tot = ex.sum()
    if tot > 0:
        q = ex[ex > 0] / tot
        H = float(-(q * np.log(q)).sum())
    else:
        H = 0.0
    seg = p_db[first:last + 1]
    return dict(
        nb=nb, peak_db=peak - noise_db, top=top,
        first=first, last=last, len_m=(last - first + 1) * bin_m,
        span_m=((up[-1] - up[0] + 1) * bin_m) if len(up) else bin_m,
        filled_m=len(up) * bin_m,
        fill3=float(np.mean(p_db > noise_db + 3)),
        fill7=float(np.mean(p_db > noise_db + ABOVE_DB)),
        par_db=float(10 * np.log10(lin.max() / lin.mean())),
        ent=H, ent_norm=H / np.log(nb), eff_m=float(np.exp(H) * bin_m),
        in_std=float(seg.std()) if len(seg) > 1 else 0.0,
        mean_db=float(10 * np.log10(lin.mean()) - noise_db),  # mean power of the chip over the stated noise
        rcs_chip=float(10 * np.log10(max(tot, 1e-12) / 1.857)),  # all excess power of the chip, my own reading of RCS
        edge_db=float(10 * np.log10(np.mean(np.r_[lin[:8], lin[-8:]])) - noise_db),  # the ends of the chip
    )


def _read(path):
    with open(path, "rb") as f:
        return f.read()


def _minute(args):
    folder, links = args
    rows, profs = [], []
    names = sorted(n for n in os.listdir(folder) if n.endswith(".json"))
    # Small files read one at a time wait on the disk; many at once do not.
    with ThreadPoolExecutor(24) as pool:
        raws = list(pool.map(_read, [os.path.join(folder, n) for n in names]))
    for name, raw in zip(names, raws):
        d = json.loads(raw)
        h = d["hrr"]
        pr = h["profile_dbsm"]
        q = d["position"]
        fid = d["id"]
        body = dict(d)
        body.pop("id")
        r = dict(
            id=fid, key_minute=os.path.basename(folder), key_day=os.path.basename(os.path.dirname(folder)),
            key_time=name.split("_", 1)[0], key_id=name.split("_", 1)[1][:-5], size=len(raw),
            sha=hashlib.sha1(json.dumps(body, sort_keys=True).encode()).hexdigest()[:16],
            keys=",".join(sorted(d)) + "|" + ",".join(sorted(h)) + "|" + ",".join(sorted(q)),
            feed=d["feed"], collected=d["collected"], available=d["available"], sensor=d["sensor"], mode=d["mode"],
            dwell=d["dwell"], lon=q["lon"], lat=q["lat"], alt=q["alt"],
            **{f"c{i}": v for i, v in enumerate(q["cov_ecef"])},
            **{f"pp{i}": v for i, v in enumerate(d["platform"]["pos_ecef"])},
            **{f"pv{i}": v for i, v in enumerate(d["platform"]["vel_ecef"])},
            range_m=d["range_m"], range_sigma=d["range_sigma_m"], cross_sigma=d["cross_range_sigma_m"],
            rate=d["range_rate_mps"], rate_sigma=d["range_rate_sigma_mps"], snr=d["snr_db"], rcs=d["rcs_dbsm"],
            rcs_sigma=d["rcs_sigma_db"], grazing=d["grazing_deg"], bearing=d["bearing_to_radar_deg"],
            freq=d["frequency_hz"], pol=d["polarization"], dwell_s=d["dwell_s"], pfa=d["pfa"],
            bw=h["bandwidth_hz"], res=h["resolution_m"], bin_m=h["bin_m"], window=h["window"], ref_bin=h["ref_bin"],
            noise=h["noise_dbsm"], off_grid=int(np.sum(np.abs(np.round(np.asarray(pr) * 10) - np.asarray(pr) * 10) > 1e-3)),
        )
        r.update(features(pr, h["noise_dbsm"], h["bin_m"]))
        rows.append(r)
        profs.append(np.round(np.asarray(pr) * 10).astype(np.int16))
    return rows, profs


def build(root, name=None, procs=4):
    """Read one recording into .cache/<name>.parquet and .cache/<name>-profiles.parquet; return the first."""
    name = name or os.path.basename(root.rstrip("/"))
    os.makedirs(CACHE, exist_ok=True)
    out, outp = os.path.join(CACHE, name + ".parquet"), os.path.join(CACHE, name + "-profiles.parquet")
    stamp = os.path.join(CACHE, name + ".stamp")
    # The recording as it is now: its newest truth file and its files.
    tag = json.dumps([VERSION, sorted(os.path.basename(f) for f in glob.glob(root + "/truth/links/*.parquet")),
                      os.path.getmtime(root + "/truth/scenario.yaml")])
    if os.path.exists(out) and os.path.exists(stamp) and open(stamp).read() == tag:
        return out
    folders = sorted(glob.glob(root + "/in/mti/*/*"))
    schema, writer, parts = None, None, []
    with Pool(procs) as pool:
        for rows, profs in pool.imap(_minute, [(f, None) for f in folders], chunksize=2):
            if not rows:
                continue
            parts.append(pd.DataFrame(rows))
            t = pa.table({"id": [r["id"] for r in rows], "profile": pa.array([p.tolist() for p in profs], pa.list_(pa.int16()))})
            if writer is None:
                writer = pq.ParquetWriter(outp, t.schema, compression="zstd")
            writer.write_table(t)
    if writer:
        writer.close()
    df = pd.concat(parts, ignore_index=True)
    # Truth: which entity, or the kind of noise.
    lk = pd.concat([pq.read_table(f).to_pandas() for f in sorted(glob.glob(root + "/truth/links/*.parquet"))])
    lk = lk[lk.feed == "mti"]
    g = lk.groupby("id")
    tr = pd.DataFrame({"entities": g.entity.apply(lambda s: ",".join(sorted(x for x in s if x))),
                       "note": g.note.first(), "nlinks": g.size(),
                       "l_collected": g.collected.first(), "l_available": g.available.first()})
    df = df.merge(tr, left_on="id", right_index=True, how="left")
    df["in_links"] = df.note.notna()
    df["note"] = df.note.fillna("?")
    df["entities"] = df.entities.fillna("")
    df.to_parquet(out, compression="zstd")
    # Links without files are counted separately.
    missing = sorted(set(tr.index) - set(df.id))
    late = tr.loc[missing, "l_available"].dt.tz_localize(None).values.astype("datetime64[ms]").astype(np.int64) if missing else []
    json.dump({"links_without_file": len(missing), "examples": missing[:20], "link_rows": len(lk),
               "missing_available_ms": [int(x) for x in late]},
              open(os.path.join(CACHE, name + "-links.json"), "w"))
    open(stamp, "w").write(tag)
    return out


def profiles(name, ids):
    """Profiles in dB of the given IDs, as a dict."""
    want = set(ids)
    t = pq.read_table(os.path.join(CACHE, name + "-profiles.parquet"), filters=[("id", "in", list(want))])
    return {i: np.asarray(p, float) / 10 for i, p in zip(t.column("id").to_pylist(), t.column("profile").to_pylist())}
