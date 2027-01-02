// Command sim makes the world, its hidden truth and the data feeds of its sensors.
//
//	sim scenario   simulate offline and write the recording to S3
//	sim world      simulate live: truth, satellites and measurements to Kafka
//	sim tasker     serve the tasking API
//	sim hifi       the high-fidelity simulation: one file per measurement to S3
//	sim looks      a catalogue of radar signatures by class, for trackers to learn from
//	sim load       send plain measurements at a fixed rate, to test limits
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jmbrittain25/multi-int-sim/internal/hifi/looks"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/mti"
	"github.com/jmbrittain25/multi-int-sim/internal/hifi/run"
	"github.com/jmbrittain25/multi-int-sim/internal/memory"
	"github.com/jmbrittain25/multi-int-sim/internal/objstore"
	"github.com/jmbrittain25/multi-int-sim/internal/sim"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: sim scenario|world|tasker|hifi|looks|load [flags]")
		os.Exit(2)
	}
	memory.Respect()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	config := fs.String("config", os.Getenv("SIM_CONFIG"), "YAML settings; anything missing keeps its default")
	brokers := fs.String("brokers", env("KAFKA_BROKERS", "localhost:19092"), "Kafka brokers, comma separated")
	tasking := fs.String("tasking", env("TASKING_URL", "http://localhost:8090"), "tasking API")
	var err error
	switch cmd {
	case "scenario":
		prefix := fs.String("prefix", "scenarios/demo", "where in the bucket to write")
		duration := fs.Duration("duration", 0, "length of the scenario (default from the settings, 6h)")
		start := fs.String("start", "", "start time, RFC 3339 (default: so that it ends now)")
		fs.Parse(os.Args[2:])
		cfg := load(*config)
		if *duration > 0 {
			cfg.Duration = *duration
		}
		if *start != "" {
			if cfg.Start, err = time.Parse(time.RFC3339, *start); err != nil {
				fail(err)
			}
		}
		var store *objstore.Store
		if store, err = openStore(ctx); err == nil {
			err = sim.Offline(ctx, cfg, store, strings.Trim(*prefix, "/"))
		}
	case "world":
		truth := fs.String("truth-prefix", "", "also record the truth under this S3 prefix")
		fs.Parse(os.Args[2:])
		var store *objstore.Store
		if *truth != "" {
			if store, err = openStore(ctx); err != nil {
				fail(err)
			}
		}
		err = sim.LiveWorld(ctx, load(*config), split(*brokers), *tasking, store, strings.Trim(*truth, "/"))
	case "tasker":
		addr := fs.String("addr", ":8090", "listen address")
		fs.Parse(os.Args[2:])
		err = sim.ServeTasker(ctx, load(*config), *addr)
	case "hifi":
		name := fs.String("run", env("RUN_PREFIX", "runs/demo"), "where in the bucket to write the run")
		duration := fs.Duration("duration", 0, "length in simulated time (default from the settings, 72h)")
		speed := fs.Float64("speed", -1, "simulated seconds per second; 0 is as fast as possible (default from the settings, 60)")
		seed := fs.Uint64("seed", 0, "number that the scenario follows from (default from the settings, 1)")
		fresh := fs.Bool("fresh", false, "remove what the run holds and start it over")
		noise := fs.Float64("noise-ratio", -1, "radar files of noise for each true detection, in each mode, such as 0.1 or 10; 0 keeps only the radar's own (default from the settings, 0)")
		fluct := fs.String("fluctuation", "", "how the radar's RCS and profiles change from look to look: harsh, or off (default from the settings, off)")
		fs.Parse(os.Args[2:])
		var cfg run.Config
		if cfg, err = run.Load(*config); err != nil {
			fail(err)
		}
		if *duration > 0 {
			cfg.Duration = *duration
		}
		if *seed > 0 {
			cfg.Seed = *seed
		}
		if *speed >= 0 {
			cfg.Speed = *speed
		}
		if *noise >= 0 {
			cfg.MTI.Noise.Ratio = *noise
		}
		switch *fluct {
		case "":
		case "off":
			cfg.MTI.Fluctuation = mti.Fluctuation{}
		default:
			if cfg.MTI.Fluctuation, err = mti.FluctuationPreset(*fluct); err != nil {
				fail(err)
			}
		}
		var store *objstore.Store
		if store, err = openStore(ctx); err == nil {
			err = run.Run(ctx, cfg, store, strings.Trim(*name, "/"), *fresh)
		}
	case "looks":
		perPage := fs.Int("looks", 48, "looks for each class, side, elevation and bandwidth")
		seed := fs.Uint64("seed", 7, "number that the looks follow from")
		fs.Parse(os.Args[2:])
		w := bufio.NewWriterSize(os.Stdout, 1<<20)
		if err = looks.Write(ctx, w, *perPage, *seed); err == nil {
			err = w.Flush()
		}
	case "load":
		rate := fs.Int("rate", 100_000, "measurements a second")
		duration := fs.Duration("duration", time.Minute, "how long to send")
		objects := fs.Int("objects", 100_000, "objects the measurements are spread over")
		fs.Parse(os.Args[2:])
		err = sim.LoadTest(ctx, split(*brokers), *rate, *duration, *objects)
	default:
		err = fmt.Errorf("unknown command %q", cmd)
	}
	if err != nil && ctx.Err() == nil {
		fail(err)
	}
}

func openStore(ctx context.Context) (*objstore.Store, error) {
	s, err := objstore.Open(objstore.FromEnv())
	if err != nil {
		return nil, err
	}
	return s, s.EnsureBucket(ctx)
}

func load(path string) sim.Config {
	c, err := sim.Load(path)
	if err != nil {
		fail(err)
	}
	return c
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func split(s string) []string { return strings.Split(s, ",") }

func fail(err error) {
	slog.Error("stopped", "err", err)
	os.Exit(1)
}
