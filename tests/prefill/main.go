// Command prefill makes a gonn site whose history already holds many
// entries, for the load tests (GONN_LOAD_PREFILL). It is a test tool and
// not part of the gonn binary.
//
//	go run ./tests/prefill -gonn ./gonn -site /var/tmp/history-10m -entries 10000000
//
// The gonn binary given makes the site and its empty stores, so the stores
// are the ones that binary expects, whatever revision it is built from. The
// entries have no body, like those of articles whose buffer has wrapped.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"iter"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	gonn := flag.String("gonn", "", "gonn binary that makes the site")
	site := flag.String("site", "", "site directory to make; it must not exist")
	entries := flag.Int("entries", 10_000_000, "number of history entries")
	window := flag.Duration("window", 90*24*time.Hour, "time over which the arrivals are spread, up to now")
	flag.Parse()
	if *gonn == "" || *site == "" || *entries < 1 || *window <= maxDelay || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(context.Background(), *gonn, *site, *entries, *window); err != nil {
		fmt.Fprintln(os.Stderr, "prefill:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, gonn, site string, entries int, window time.Duration) error {
	gonn, err := filepath.Abs(gonn)
	if err != nil {
		return err
	}
	if site, err = filepath.Abs(site); err != nil {
		return err
	}
	if _, err := os.Lstat(site); err == nil {
		return fmt.Errorf("%s exists already", site)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// The site gets its name once it is complete, so an interrupted run
	// leaves nothing that looks usable.
	partial := site + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return err
	}
	if err := makeSite(ctx, gonn, partial); err != nil {
		return err
	}
	began := time.Now()
	var first, last string
	counted := func(yield func(entry) bool) {
		for e := range history(entries, window, began) {
			if first == "" {
				first = e.messageID
			}
			last = e.messageID
			if !yield(e) {
				return
			}
		}
	}
	if err := fillHistory(ctx, filepath.Join(partial, "storage"), counted); err != nil {
		return err
	}
	if err := os.Rename(partial, site); err != nil {
		return err
	}
	fmt.Printf("filled %s with %d entries in %v\noldest: %s\nnewest: %s\n",
		site, entries, time.Since(began).Round(time.Millisecond), first, last)
	return nil
}

// makeSite runs gonn init, then starts and stops the daemon once, which
// creates the stores. The daemon opens no listeners, so it disturbs no
// other gonn on the machine.
func makeSite(ctx context.Context, gonn, site string) error {
	if output, err := exec.CommandContext(ctx, gonn, "--site", site, "init").CombinedOutput(); err != nil {
		return fmt.Errorf("gonn init: %w\n%s", err, output)
	}
	// The path of the control socket may have only about 104 bytes, so the
	// daemon gets the site through a short link.
	links, err := os.MkdirTemp("/tmp", "gonn-prefill-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(links)
	link := filepath.Join(links, "site")
	if err := os.Symlink(site, link); err != nil {
		return err
	}
	serve := exec.CommandContext(ctx, gonn, "--site", link, "serve")
	serve.Env = append(os.Environ(), "GONN_TRANSIT_ENABLED=false", "GONN_READER_ENABLED=false",
		"GONN_MANAGEMENT_ENABLED=false", "GONN_METRICS_ENABLED=false")
	var log bytes.Buffer
	serve.Stderr = &log
	stdout, err := serve.StdoutPipe()
	if err != nil {
		return err
	}
	if err := serve.Start(); err != nil {
		return err
	}
	line, readErr := bufio.NewReader(stdout).ReadString('\n')
	_ = serve.Process.Signal(syscall.SIGTERM)
	if err := serve.Wait(); err != nil {
		return fmt.Errorf("gonn serve: %w\n%s", err, &log)
	}
	if line != "gonn ready\n" {
		return fmt.Errorf("gonn serve said %q instead of being ready (%v)\n%s", line, readErr, &log)
	}
	return nil
}

// entry is one article that history remembers.
type entry struct {
	messageID       string
	posted, arrived time.Time
}

// maxDelay is the longest an article of history took from its posting to
// its arrival.
const maxDelay = 10 * time.Minute

// history returns n entries in the order of their arrival, which is spread
// evenly over the window before end. Posting dates are whole seconds, as in
// a Date header, and lie inside the window too. The Message-IDs are random,
// and the same in every run.
func history(n int, window time.Duration, end time.Time) iter.Seq[entry] {
	return func(yield func(entry) bool) {
		random := rand.New(rand.NewPCG(1, 1))
		step := float64(window-maxDelay) / float64(n)
		for i := range n {
			arrived := end.Add(-time.Duration(float64(n-1-i) * step))
			delay := time.Duration(random.Int64N(int64(maxDelay - time.Second)))
			e := entry{
				messageID: fmt.Sprintf("<%016x.%08x@news%d.example.net>", random.Uint64(), random.Uint32(), i%97),
				posted:    arrived.Add(-delay).Truncate(time.Second),
				arrived:   arrived,
			}
			if !yield(e) {
				return
			}
		}
	}
}
