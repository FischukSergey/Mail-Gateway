package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"mail-gateway/internal/app"
	"mail-gateway/internal/config"
	"mail-gateway/internal/domain"
	"mail-gateway/internal/providers/imap"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func run(args []string, stdout, stderr io.Writer, lookup config.LookupEnv) int {
	return runWith(args, stdout, stderr, lookup, func(cfg config.Config) (app.Source, error) {
		return imap.New(cfg), nil
	})
}

func runWith(args []string, stdout, stderr io.Writer, lookup config.LookupEnv, build app.Factory) int {
	fs := flag.NewFlagSet("mail-poc", flag.ContinueOnError)
	fs.SetOutput(stderr)
	mode := fs.String("mode", "", "probe, sample or delta")
	profile := fs.String("profile", "", "yandex or mailru")
	state := fs.String("state", "", "absolute checkpoint path outside the project")
	if err := fs.Parse(args); err != nil {
		writeSafe(stderr, domain.SafeMessage(domain.E(domain.CodeSettings, err)))
		return domain.ExitSettings
	}

	root, err := config.FindProjectRoot(".")
	if err != nil {
		writeSafe(stderr, domain.SafeMessage(err))
		return domain.ExitCode(err)
	}
	cfg, err := config.Load(*mode, *profile, *state, root, lookup)
	if err != nil {
		writeSafe(stderr, domain.SafeMessage(err))
		return domain.ExitCode(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeoutCause(ctx, domain.RunTimeout, domain.E(domain.CodeTimeout, context.DeadlineExceeded))
	defer cancel()

	application := app.New(stdout, stderr, build)
	if err := application.Run(ctx, cfg); err != nil {
		if cause := context.Cause(ctx); cause != nil && (domain.CodeOf(err) == domain.CodeNetwork || domain.CodeOf(err) == domain.CodeCancelled) {
			err = cause
		}
		return domain.ExitCode(err)
	}
	return domain.ExitOK
}

func writeSafe(w io.Writer, msg string) {
	if _, err := fmt.Fprintln(w, msg); err != nil {
		return
	}
}
