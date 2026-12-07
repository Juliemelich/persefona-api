package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

const (
	// bootstrapMinPasswordLength matches cmd/seed-admin; the maximum is
	// auth.MaxPasswordBytes (the bcrypt limit).
	bootstrapMinPasswordLength = 12
	// maxInputLineBytes bounds every line read from stdin.
	maxInputLineBytes = 1024

	bootstrapUsage     = "usage: bootstrap-admin [--email EMAIL] [--full-name NAME]; the password is read from stdin only"
	bootstrapDBTimeout = 30 * time.Second
)

var bootstrapEmailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

// Every error below is a fixed message, safe to print: none wraps raw input,
// driver errors, SQL or the DSN.
var (
	errUsage              = errors.New(bootstrapUsage)
	errNotTerminal        = errors.New("stdin is not a terminal")
	errTerminalProbe      = errors.New("cannot safely control the terminal; refusing to read a password")
	errNonInteractiveArgs = errors.New("non-interactive input requires both --email and --full-name")
	errInvalidEmail       = errors.New("invalid email address")
	errFullNameRequired   = errors.New("full name is required")
	errNoInput            = errors.New("no input provided on stdin")
	errInputTooLong       = errors.New("input line is too long")
	errReadInput          = errors.New("failed to read stdin")
	errExtraInput         = errors.New("stdin must contain exactly one password line")
	errPasswordTooShort   = fmt.Errorf("password must be at least %d characters", bootstrapMinPasswordLength)
	errPasswordTooLong    = fmt.Errorf("password must not exceed %d bytes", auth.MaxPasswordBytes)
	errPasswordMismatch   = errors.New("passwords do not match")
)

type bootstrapOptions struct {
	email, fullName       string
	emailSet, fullNameSet bool
}

type bootstrapCredentials struct {
	email, fullName, password string
}

// bootstrapAdminCommand creates the first staff account in the database named
// by DB_CONNECTION_STRING. It never loads .env or server configuration, never
// accepts the password as an argument or environment variable, and writes
// only the created account's ID and normalized email to stdout.
func bootstrapAdminCommand(args []string) int {
	logger := slog.Default().With("command", "bootstrap-admin")

	opts, err := parseBootstrapArgs(args)
	if err != nil {
		logger.Error(bootstrapUsage)
		return 2
	}

	dsn := os.Getenv("DB_CONNECTION_STRING")
	if strings.TrimSpace(dsn) == "" {
		logger.Error("DB_CONNECTION_STRING is not set")
		return 1
	}

	fd := int(os.Stdin.Fd())
	saved, err := probeTerminal(fd)
	interactive := err == nil
	if err != nil && !errors.Is(err, errNotTerminal) {
		logger.Error(errTerminalProbe.Error())
		return 1
	}

	var readSecret func(prompt string) (string, error)
	if interactive {
		readSecret = terminalSecretReader(fd, saved, os.Stdin, os.Stderr)
	}
	creds, err := readBootstrapCredentials(opts, interactive, os.Stdin, os.Stderr, readSecret)
	if err != nil {
		logger.Error(err.Error())
		if errors.Is(err, errNonInteractiveArgs) {
			return 2
		}
		return 1
	}

	hash, err := auth.HashPassword(creds.password)
	creds.password = ""
	if err != nil {
		logger.Error("failed to hash password")
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, bootstrapDBTimeout)
	defer cancel()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		logger.Error("database connection failed")
		return 1
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		logger.Error("database connection failed")
		return 1
	}

	created, err := staff.NewService(db).BootstrapInitial(ctx, audit.NewService(db), creds.fullName, creds.email, hash)
	switch {
	case errors.Is(err, staff.ErrInitialAccountExists):
		logger.Error("a staff account already exists; bootstrap-admin only provisions the first account and changed nothing")
		return 1
	case err != nil:
		attrs := []any{}
		var pqErr *pq.Error
		if errors.As(err, &pqErr) {
			attrs = append(attrs, slog.String("sqlstate", string(pqErr.Code)))
		}
		logger.Error("failed to create the staff account; nothing was changed", attrs...)
		return 1
	}

	_, _ = fmt.Fprintf(os.Stdout, "Created initial staff account %d (%s).\n", created.ID, created.Email)
	return 0
}

// parseBootstrapArgs accepts only --email and --full-name. Flag package error
// text is discarded because it would echo the offending argument.
func parseBootstrapArgs(args []string) (bootstrapOptions, error) {
	var opts bootstrapOptions
	fs := flag.NewFlagSet("bootstrap-admin", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Func("email", "staff email", func(v string) error {
		opts.email, opts.emailSet = v, true
		return nil
	})
	fs.Func("full-name", "staff full name", func(v string) error {
		opts.fullName, opts.fullNameSet = v, true
		return nil
	})
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return bootstrapOptions{}, errUsage
	}
	return opts, nil
}

// readBootstrapCredentials prompts on prompts for missing values and reads
// the password twice with readSecret in interactive mode. Non-interactive
// mode requires both flags and reads exactly one password line from in.
func readBootstrapCredentials(opts bootstrapOptions, interactive bool, in io.Reader, prompts io.Writer, readSecret func(string) (string, error)) (bootstrapCredentials, error) {
	if !interactive && (!opts.emailSet || !opts.fullNameSet) {
		return bootstrapCredentials{}, errNonInteractiveArgs
	}

	email, fullName := opts.email, opts.fullName
	var err error
	if !opts.emailSet {
		_, _ = fmt.Fprint(prompts, "Email: ")
		if email, err = readBoundedLine(in, maxInputLineBytes); err != nil {
			return bootstrapCredentials{}, err
		}
	}
	email = staff.NormalizeEmail(email)
	if !bootstrapEmailRegex.MatchString(email) {
		return bootstrapCredentials{}, errInvalidEmail
	}

	if !opts.fullNameSet {
		_, _ = fmt.Fprint(prompts, "Full name: ")
		if fullName, err = readBoundedLine(in, maxInputLineBytes); err != nil {
			return bootstrapCredentials{}, err
		}
	}
	fullName = strings.TrimSpace(fullName)
	if fullName == "" {
		return bootstrapCredentials{}, errFullNameRequired
	}

	var password string
	if interactive {
		if password, err = readSecret("Password: "); err != nil {
			return bootstrapCredentials{}, err
		}
		if err := validateBootstrapPassword(password); err != nil {
			return bootstrapCredentials{}, err
		}
		confirmation, err := readSecret("Confirm password: ")
		if err != nil {
			return bootstrapCredentials{}, err
		}
		if confirmation != password {
			return bootstrapCredentials{}, errPasswordMismatch
		}
	} else {
		if password, err = readBoundedLine(in, maxInputLineBytes); err != nil {
			return bootstrapCredentials{}, err
		}
		if err := requireEOF(in); err != nil {
			return bootstrapCredentials{}, err
		}
		if err := validateBootstrapPassword(password); err != nil {
			return bootstrapCredentials{}, err
		}
	}

	return bootstrapCredentials{email: email, fullName: fullName, password: password}, nil
}

func validateBootstrapPassword(password string) error {
	switch {
	case utf8.RuneCountInString(password) < bootstrapMinPasswordLength:
		return errPasswordTooShort
	case len(password) > auth.MaxPasswordBytes:
		return errPasswordTooLong
	}
	return nil
}

// readBoundedLine reads one line byte by byte, so nothing past the newline
// is consumed, accepting a final line without a newline. Lines longer than
// limit fail without reading further.
func readBoundedLine(in io.Reader, limit int) (string, error) {
	buf := make([]byte, 0, 128)
	defer func() { clear(buf[:cap(buf)]) }()
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				return strings.TrimRight(string(buf), "\r"), nil
			}
			if len(buf) >= limit {
				return "", errInputTooLong
			}
			buf = append(buf, b[0])
			continue
		}
		switch {
		case errors.Is(err, io.EOF) && len(buf) == 0:
			return "", errNoInput
		case errors.Is(err, io.EOF):
			return strings.TrimRight(string(buf), "\r"), nil
		case err != nil:
			return "", errReadInput
		}
	}
}

// requireEOF fails if in has anything left after the password line.
func requireEOF(in io.Reader) error {
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		switch {
		case n > 0:
			return errExtraInput
		case errors.Is(err, io.EOF):
			return nil
		case err != nil:
			return errReadInput
		}
	}
}

// terminalSecretReader reads one line from the terminal with echo disabled.
// The exact saved mode is restored (discarding unread input) after the read,
// on error, and on SIGINT/SIGTERM/SIGHUP before exiting.
func terminalSecretReader(fd int, saved *termios, in io.Reader, prompts io.Writer) func(string) (string, error) {
	return func(label string) (string, error) {
		sigs := make(chan os.Signal, 1)
		signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer signal.Stop(sigs)

		var once sync.Once
		restore := func() {
			once.Do(func() {
				_ = restoreTerminal(fd, saved)
				_, _ = fmt.Fprintln(prompts)
			})
		}

		if err := disableEcho(fd, saved); err != nil {
			restore()
			return "", errTerminalProbe
		}
		defer restore()

		done := make(chan struct{})
		defer close(done)
		go func() {
			select {
			case sig := <-sigs:
				restore()
				code := 130
				if s, ok := sig.(syscall.Signal); ok {
					code = 128 + int(s)
				}
				os.Exit(code)
			case <-done:
			}
		}()

		_, _ = fmt.Fprint(prompts, label)
		return readBoundedLine(in, maxInputLineBytes)
	}
}
