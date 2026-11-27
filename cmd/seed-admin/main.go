// Command seed-admin interactively provisions the initial staff account.
// The password is read from the terminal with echo disabled and is never
// accepted as an argument, printed or logged. It refuses to run once any
// staff account exists.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

const minPasswordLength = 12

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

type createFunc func(ctx context.Context, fullName, email, passwordHash string) (*staff.Staff, error)

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "seed-admin takes no arguments; it prompts for all values.")
		os.Exit(2)
	}

	dsn, err := config.LoadDatabaseConnectionString()
	if err != nil {
		slog.Error("invalid configuration", slog.Any("error", err))
		os.Exit(1)
	}

	db, err := openLocalDB(dsn, os.LookupEnv, database.Connect)
	if err != nil {
		slog.Error("refusing to connect", slog.Any("error", err))
		os.Exit(1)
	}
	defer db.Close()

	in := bufio.NewReader(os.Stdin)
	staffSvc := staff.NewService(db)

	if err := run(context.Background(), in, os.Stdout, terminalSecretReader(in), staffSvc.CreateInitial); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, in *bufio.Reader, out io.Writer, readSecret func(prompt string) (string, error), create createFunc) error {
	email, err := prompt(in, out, "Email: ")
	if err != nil {
		return err
	}
	email = staff.NormalizeEmail(email)
	if !emailRegex.MatchString(email) {
		return errors.New("invalid email address")
	}

	fullName, err := prompt(in, out, "Full name: ")
	if err != nil {
		return err
	}
	fullName = strings.TrimSpace(fullName)
	if fullName == "" {
		return errors.New("full name is required")
	}

	password, err := readSecret("Password: ")
	if err != nil {
		return err
	}
	if len(password) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	if len(password) > auth.MaxPasswordBytes {
		return fmt.Errorf("password must not exceed %d bytes", auth.MaxPasswordBytes)
	}

	confirmation, err := readSecret("Confirm password: ")
	if err != nil {
		return err
	}
	if confirmation != password {
		return errors.New("passwords do not match")
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	s, err := create(ctx, fullName, email, hash)
	if err != nil {
		if errors.Is(err, staff.ErrInitialAccountExists) {
			return fmt.Errorf("%w; seed-admin only provisions the first account", err)
		}
		return fmt.Errorf("create staff account: %w", err)
	}

	_, _ = fmt.Fprintf(out, "Created staff account %d (%s).\n", s.ID, s.Email)
	return nil
}

func prompt(in *bufio.Reader, out io.Writer, label string) (string, error) {
	_, _ = fmt.Fprint(out, label)
	return readLine(in)
}

// readLine reads one line, accepting a final line without a trailing newline.
func readLine(in *bufio.Reader) (string, error) {
	line, err := in.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", fmt.Errorf("read input: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// terminalSecretReader disables terminal echo (via stty, avoiding an extra
// dependency) while reading a secret. When stdin is not a terminal it reads
// the line as-is, which allows piping from a password manager.
func terminalSecretReader(in *bufio.Reader) func(string) (string, error) {
	return func(label string) (string, error) {
		_, _ = fmt.Fprint(os.Stderr, label)

		if isTerminal(os.Stdin) {
			if err := stty("-echo"); err != nil {
				return "", fmt.Errorf("disable terminal echo: %w", err)
			}
			defer func() {
				_ = stty("echo")
				_, _ = fmt.Fprintln(os.Stderr)
			}()
		}

		return readLine(in)
	}
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func stty(arg string) error {
	cmd := exec.Command("stty", arg)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
