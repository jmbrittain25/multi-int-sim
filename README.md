# Multi-INT simulator

Makes a world whose truth is known, and the data feeds that sensors would deliver
about it, late and imperfect as they are. Trackers and maps can then be tried, and
judged against the truth.

It is one of three repositories, which meet only in files on S3 and messages on Kafka:

| Repository | Does |
|---|---|
| **multi-int-sim** | the truth and the data feeds |
| [multi-int-tracker](https://github.com/jmbrittain25/multi-int-tracker) | turns the feeds into tracks |
| [in-cluster-viz](https://github.com/jmbrittain25/in-cluster-viz) | shows feeds, tracks and truth on a map, and scores tracks |

To see all three at work, start the map: its README has one command for everything.

## The high-fidelity simulator

2,000 ground, maritime and air entities over the eastern Mediterranean for three days,
seen by radar (with RCS and range profiles), signals satellites, imaging satellites, an
image classifier and their own reports. Each measurement is one file, written to S3 when
it would arrive: seconds to days late.

```sh
docker compose up -d --build            # with an S3 server at localhost:7070
```

or, against any S3 server that the environment names (see `.env.dev`):

```sh
docker compose up -d s3 && . ./.env.dev
go run ./cmd/sim hifi -run runs/demo -duration 6h -speed 0    # as fast as it can
```

| Flag | Compose | Meaning |
|---|---|---|
| `-run runs/night` | `RUN=night` | where in the bucket the run goes |
| `-speed 300` | `SPEED=300` | simulated seconds per second; 0 is as fast as possible |
| `-duration 24h` | `DURATION=24h` | length; the default is 72 h |
| `-seed 2` | `SEED=2` | another world; the same seed gives the same files |
| `-config file.yaml` | | any other setting, such as worse feeds; `truth/scenario.yaml` of a run lists them all |
| `-fresh` | | start a run over |

- [FEEDS.md](docs/hifi/FEEDS.md): the files, for whoever reads them.
- [QUALITY.md](docs/hifi/QUALITY.md): how to make feeds late, lossy, offset or false on purpose.
- [REPORT.md](docs/hifi/REPORT.md): what is modelled, how it was checked, where it is weak.

`truth/` in each run is for scores only. A tracker must not read it.

## The quick simulator

A simpler world with much more data: 10,000 objects worldwide, 200 satellites and about
5,000 plain measurements a second. It feeds Kafka in real time, or writes a recording.

| Command | Does |
|---|---|
| `sim world` | measurements and orbits to Kafka in real time; truth to S3 if `-truth-prefix` says where |
| `sim tasker` | a tasking service: `GET /tasks?updated_since=<RFC 3339>` |
| `sim scenario -duration 6h -prefix scenarios/six-hours` | a recording in S3 as Parquet: measurements, truth, orbits, sensors, tasks |
| `sim load -rate 100000` | plain measurements at a fixed rate, for load tests |

The README of in-cluster-viz describes these messages and files.

## A catalogue for trackers

`sim looks` writes labelled radar looks at each class from every side. Trackers that
compare features learn from it what classes look like; multi-int-tracker does.

## Develop

Go is the only tool needed. The scripts in `docs/hifi/checks` need Python and say how to run them.

```sh
go test ./...
. ./.env.dev && go test ./...   # with S3 at hand, some tests do more
```

**The formats live here.** `internal/feed`, `wire`, `class`, `geo`, `objstore` and `kafka`
say what files and messages look like. The other two repositories hold copies, and their
checks on GitHub compare them with these. After a change here, run `scripts/formats.sh copy`
there. A format that changes on a branch is tried together with branches of the same name.
