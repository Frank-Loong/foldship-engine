// Foldship publishes Notion pages as files for a site generator, or to Ghost or WordPress.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // Windows and small containers have no timezones.

	"github.com/Frank-Loong/foldship-engine/internal/config"
	"github.com/Frank-Loong/foldship-engine/internal/notion"
	"github.com/Frank-Loong/foldship-engine/internal/output"
	"github.com/Frank-Loong/foldship-engine/internal/sync"
)

// version is set by the release build.
var version = ""

const usage = `Foldship publishes Notion pages as files for a site generator, or to Ghost or WordPress.

Usage:
  foldship init [hugo|astro|vitepress|ghost|wordpress]   write a configuration to start with
  foldship sync [flags]                                  bring the site up to date
  foldship version                                       print the version

Flags of sync:
  --config file    the configuration (default foldship.toml)
  --full           write every page again, not only those that have changed
  --dry-run        only tell what would change
  --watch 10m      go on, and sync again after this time

The key of the Notion integration is read from NOTION_TOKEN.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Getenv); err != nil {
		if !errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "foldship:", err)
		}
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context, arguments []string, out io.Writer, env func(string) string) error {
	command := ""
	if len(arguments) > 0 {
		command, arguments = arguments[0], arguments[1:]
	}
	switch command {
	case "init":
		return initialize(arguments, out)
	case "sync":
		return synchronize(ctx, arguments, out, env)
	case "version", "--version":
		_, err := fmt.Fprintln(out, "foldship", currentVersion())
		return err
	case "", "help", "-h", "--help":
		_, err := fmt.Fprint(out, usage)
		return err
	}
	return fmt.Errorf("unknown command %q; see: foldship help", command)
}

func currentVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(unknown)"
}

func synchronize(ctx context.Context, arguments []string, out io.Writer, env func(string) string) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.Usage = func() { _, _ = fmt.Fprint(out, usage) }
	file := flags.String("config", "foldship.toml", "")
	full := flags.Bool("full", false, "")
	dryRun := flags.Bool("dry-run", false, "")
	watch := flags.Duration("watch", 0, "")
	if err := flags.Parse(arguments); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("sync does not expect %q", flags.Arg(0))
	}
	if *watch != 0 && *watch < time.Minute {
		return fmt.Errorf("--watch needs at least a minute")
	}
	c, err := config.Load(*file)
	if err != nil {
		return err
	}
	key := strings.TrimSpace(env("NOTION_TOKEN"))
	if key == "" {
		return fmt.Errorf("the environment variable NOTION_TOKEN is not set: create an integration at https://www.notion.so/profile/integrations and copy its key")
	}
	target, err := output.New(c, env)
	if err != nil {
		return err
	}
	for {
		client := notion.New(key)
		if base := env("FOLDSHIP_NOTION_API_BASE"); base != "" { // For tests.
			client.Base, client.Rate = base, 1000
		}
		report, err := sync.New(c, client, target, out, sync.Options{Full: *full, DryRun: *dryRun}).Run(ctx)
		if err == nil {
			err = summarize(out, report, *dryRun)
		}
		if *watch == 0 || ctx.Err() != nil {
			return err
		}
		if err != nil {
			_, _ = fmt.Fprintln(out, "foldship:", err)
		}
		*full = false
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*watch):
		}
	}
}

func summarize(out io.Writer, report sync.Report, isDryRun bool) error {
	verb := "written"
	if isDryRun {
		verb = "to write"
	}
	_, _ = fmt.Fprintf(out, "%d pages: %d %s, %d removed, %d failed (%.1f s, %d requests to Notion)\n", report.Pages, report.Written, verb, report.Removed, len(report.Failed), report.Duration.Seconds(), report.Requests)
	if len(report.Failed) > 0 {
		return fmt.Errorf("%d pages could not be synced; they stay as they were", len(report.Failed))
	}
	return nil
}

func initialize(arguments []string, out io.Writer) error {
	kind := "hugo"
	if len(arguments) > 0 {
		kind = arguments[0]
	} else {
		// Files that only one of the generators has.
		for _, guess := range [][2]string{{"hugo.*", "hugo"}, {"astro.config.*", "astro"}, {".vitepress", "vitepress"}} {
			if found, _ := filepath.Glob(guess[0]); len(found) > 0 {
				kind = guess[1]
			}
		}
	}
	text, err := config.Template(kind)
	if err != nil {
		return err
	}
	file, err := os.OpenFile("foldship.toml", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("foldship.toml exists already")
	}
	if err != nil {
		return err
	}
	if _, err = file.WriteString(text); errors.Join(err, file.Close()) != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "foldship.toml is ready for %s. Enter your database there, set NOTION_TOKEN, and run: foldship sync\n", kind)
	return err
}
