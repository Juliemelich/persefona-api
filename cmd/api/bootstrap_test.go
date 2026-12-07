package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// dummyPassword is a non-secret test value; every test asserts it is never
// echoed back.
const dummyPassword = "dummy-password-123"

func TestParseBootstrapArgs(t *testing.T) {
	valid := map[string]struct {
		args []string
		want bootstrapOptions
	}{
		"none":         {nil, bootstrapOptions{}},
		"email only":   {[]string{"--email", "a@example.com"}, bootstrapOptions{email: "a@example.com", emailSet: true}},
		"both, equals": {[]string{"--email=a@example.com", "-full-name=Admin Name"}, bootstrapOptions{email: "a@example.com", emailSet: true, fullName: "Admin Name", fullNameSet: true}},
	}
	for name, tc := range valid {
		t.Run(name, func(t *testing.T) {
			got, err := parseBootstrapArgs(tc.args)
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}

	for _, args := range [][]string{
		{"--password", "x"}, {"--password=x"}, {"-p", "x"}, {"positional"},
		{"--email", "a@example.com", "extra"}, {"--email"}, {"-h"},
	} {
		if _, err := parseBootstrapArgs(args); !errors.Is(err, errUsage) {
			t.Errorf("%q: expected usage error, got %v", args, err)
		}
	}
}

func bothFlags() bootstrapOptions {
	return bootstrapOptions{email: " Admin@Example.com ", emailSet: true, fullName: " Admin Name ", fullNameSet: true}
}

func TestNonInteractiveReadsExactlyOnePasswordLine(t *testing.T) {
	for name, input := range map[string]string{
		"newline":    dummyPassword + "\n",
		"crlf":       dummyPassword + "\r\n",
		"no newline": dummyPassword,
	} {
		t.Run(name, func(t *testing.T) {
			var prompts bytes.Buffer
			creds, err := readBootstrapCredentials(bothFlags(), false, strings.NewReader(input), &prompts, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if creds.email != "admin@example.com" || creds.fullName != "Admin Name" || creds.password != dummyPassword {
				t.Fatalf("unexpected credentials for %q", name)
			}
			if prompts.Len() != 0 {
				t.Fatalf("non-interactive mode must not prompt, got %q", prompts.String())
			}
		})
	}
}

func TestNonInteractiveErrors(t *testing.T) {
	cases := map[string]struct {
		opts  bootstrapOptions
		input string
		want  error
	}{
		"missing email":       {bootstrapOptions{fullName: "A", fullNameSet: true}, dummyPassword, errNonInteractiveArgs},
		"missing full name":   {bootstrapOptions{email: "a@example.com", emailSet: true}, dummyPassword, errNonInteractiveArgs},
		"invalid email":       {bootstrapOptions{email: "not-an-email", emailSet: true, fullName: "A", fullNameSet: true}, dummyPassword, errInvalidEmail},
		"blank full name":     {bootstrapOptions{email: "a@example.com", emailSet: true, fullName: "  ", fullNameSet: true}, dummyPassword, errFullNameRequired},
		"empty stdin":         {bothFlags(), "", errNoInput},
		"second line":         {bothFlags(), dummyPassword + "\n" + dummyPassword + "\n", errExtraInput},
		"trailing blank line": {bothFlags(), dummyPassword + "\n\n", errExtraInput},
		"11 bytes":            {bothFlags(), strings.Repeat("x", 11), errPasswordTooShort},
		"73 bytes":            {bothFlags(), strings.Repeat("x", 73), errPasswordTooLong},
		"unbounded line":      {bothFlags(), strings.Repeat("x", maxInputLineBytes+1), errInputTooLong},
		"read error":          {bothFlags(), "", errReadInput},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var in io.Reader = strings.NewReader(tc.input)
			if name == "read error" {
				in = errReader{}
			}
			_, err := readBootstrapCredentials(tc.opts, false, in, io.Discard, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if strings.Contains(err.Error(), "dummy") || strings.Contains(err.Error(), "xxxx") {
				t.Fatalf("error leaked input: %v", err)
			}
		})
	}
}

func TestPasswordLengthBoundaries(t *testing.T) {
	for _, n := range []int{12, 72} {
		pw := strings.Repeat("x", n)
		creds, err := readBootstrapCredentials(bothFlags(), false, strings.NewReader(pw+"\n"), io.Discard, nil)
		if err != nil || creds.password != pw {
			t.Fatalf("%d-byte password: unexpected error %v", n, err)
		}
	}
	// 72 bytes is the bcrypt limit in bytes, not characters.
	for _, n := range []int{11, 12} {
		_, err := readBootstrapCredentials(bothFlags(), false, strings.NewReader(strings.Repeat("é", n)), io.Discard, nil)
		if (n == 11 && !errors.Is(err, errPasswordTooShort)) || (n == 12 && err != nil) {
			t.Fatalf("%d multibyte characters: unexpected error %v", n, err)
		}
	}
	multibyte := strings.Repeat("é", 37) // 74 bytes
	if _, err := readBootstrapCredentials(bothFlags(), false, strings.NewReader(multibyte), io.Discard, nil); !errors.Is(err, errPasswordTooLong) {
		t.Fatalf("expected byte-length limit, got %v", err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("raw read failure") }

// fakeSecrets returns queued answers and records the prompts.
type fakeSecrets struct {
	answers []string
	err     error
	prompts []string
}

func (f *fakeSecrets) read(prompt string) (string, error) {
	f.prompts = append(f.prompts, prompt)
	if f.err != nil {
		return "", f.err
	}
	answer := f.answers[0]
	f.answers = f.answers[1:]
	return answer, nil
}

func TestInteractivePromptsForMissingValuesAndConfirmsPassword(t *testing.T) {
	secrets := &fakeSecrets{answers: []string{dummyPassword, dummyPassword}}
	var prompts bytes.Buffer
	in := strings.NewReader(" Admin@Example.com\nAdmin Name\n")

	creds, err := readBootstrapCredentials(bootstrapOptions{}, true, in, &prompts, secrets.read)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if creds.email != "admin@example.com" || creds.fullName != "Admin Name" || creds.password != dummyPassword {
		t.Fatal("unexpected credentials")
	}
	if prompts.String() != "Email: Full name: " {
		t.Fatalf("unexpected prompts %q", prompts.String())
	}
	if len(secrets.prompts) != 2 {
		t.Fatalf("expected two secret reads, got %v", secrets.prompts)
	}
}

func TestInteractiveUsesFlagsWithoutPrompting(t *testing.T) {
	secrets := &fakeSecrets{answers: []string{dummyPassword, dummyPassword}}
	var prompts bytes.Buffer
	if _, err := readBootstrapCredentials(bothFlags(), true, strings.NewReader(""), &prompts, secrets.read); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prompts.Len() != 0 {
		t.Fatalf("flags must not be prompted for, got %q", prompts.String())
	}
}

func TestInteractiveErrors(t *testing.T) {
	cases := map[string]struct {
		secrets *fakeSecrets
		want    error
		reads   int
	}{
		"mismatch":     {&fakeSecrets{answers: []string{dummyPassword, dummyPassword + "x"}}, errPasswordMismatch, 2},
		"too short":    {&fakeSecrets{answers: []string{"short"}}, errPasswordTooShort, 1},
		"too long":     {&fakeSecrets{answers: []string{strings.Repeat("x", 73)}}, errPasswordTooLong, 1},
		"read failure": {&fakeSecrets{err: errTerminalProbe}, errTerminalProbe, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := readBootstrapCredentials(bothFlags(), true, strings.NewReader(""), io.Discard, tc.secrets.read)
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if len(tc.secrets.prompts) != tc.reads {
				t.Fatalf("expected %d secret reads, got %d", tc.reads, len(tc.secrets.prompts))
			}
			if strings.Contains(err.Error(), "dummy") {
				t.Fatalf("error leaked the password: %v", err)
			}
		})
	}
}

func TestReadBoundedLineDoesNotConsumePastNewline(t *testing.T) {
	in := strings.NewReader("first\nsecond\n")
	if got, err := readBoundedLine(in, 16); err != nil || got != "first" {
		t.Fatalf("got %q, %v", got, err)
	}
	if got, err := readBoundedLine(in, 16); err != nil || got != "second" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestProbeTerminalReportsRedirectedInputAsNotTerminal(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := probeTerminal(int(f.Fd())); !errors.Is(err, errNotTerminal) {
		t.Fatalf("expected errNotTerminal for %s, got %v", os.DevNull, err)
	}
}

func TestProbeTerminalFailsClosedOnInvalidDescriptor(t *testing.T) {
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	fd := int(f.Fd())
	_ = f.Close()
	if _, err := probeTerminal(fd); !errors.Is(err, errTerminalProbe) {
		t.Fatalf("a probe failure must not be treated as redirected input, got %v", err)
	}
}

// runAPIWithStdin is runAPI with stdin redirected from a file and stdout and
// stderr kept apart.
func runAPIWithStdin(t *testing.T, stdin string, env []string, args ...string) (int, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(stdin), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = t.TempDir()
	cmd.Env = append([]string{runMainEnv + "=1"}, env...)
	cmd.Stdin = f
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err = cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, stdout.String(), stderr.String()
	case errors.As(err, &exitErr):
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	default:
		t.Fatalf("run api: %v", err)
		return 0, "", ""
	}
}

func TestBootstrapAdminNonInteractiveNeverEchoesSecrets(t *testing.T) {
	// The DSN has an invalid URL escape, so the driver rejects it while
	// parsing, before any network connection. It must not be echoed.
	env := []string{"DB_CONNECTION_STRING=postgres://dummy-user:dummy-dsn-secret@%zz/db"}
	args := []string{"bootstrap-admin", "--email", "Admin@Example.com", "--full-name", "Admin Name"}

	code, stdout, stderr := runAPIWithStdin(t, dummyPassword+"\n", env, args...)

	if code != 1 || !strings.Contains(stderr, "database connection failed") {
		t.Fatalf("expected a database connection failure, got %d; stderr:\n%s", code, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout must stay empty on failure, got %q", stdout)
	}
	for _, forbidden := range []string{"dummy", "%zz", "$2a$", "invalid configuration"} {
		if strings.Contains(stderr, forbidden) {
			t.Fatalf("stderr leaked %q:\n%s", forbidden, stderr)
		}
	}
}

func TestBootstrapAdminNonInteractiveInputErrorsStopBeforeDatabase(t *testing.T) {
	env := []string{"DB_CONNECTION_STRING=postgres://dummy-user:dummy-dsn-secret@%zz/db"}
	cases := map[string]struct {
		stdin string
		args  []string
		code  int
		want  string
	}{
		"missing full name": {dummyPassword + "\n", []string{"bootstrap-admin", "--email", "a@example.com"}, 2, errNonInteractiveArgs.Error()},
		"empty stdin":       {"", []string{"bootstrap-admin", "--email", "a@example.com", "--full-name", "A"}, 1, errNoInput.Error()},
		"two lines":         {dummyPassword + "\n" + dummyPassword + "\n", []string{"bootstrap-admin", "--email", "a@example.com", "--full-name", "A"}, 1, errExtraInput.Error()},
		"short password":    {"dummy-short\n", []string{"bootstrap-admin", "--email", "a@example.com", "--full-name", "A"}, 1, "at least 12"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := runAPIWithStdin(t, tc.stdin, env, tc.args...)
			if code != tc.code || !strings.Contains(stderr, tc.want) {
				t.Fatalf("expected exit %d with %q, got %d; stderr:\n%s", tc.code, tc.want, code, stderr)
			}
			if stdout != "" || strings.Contains(stderr, "dummy") || strings.Contains(stderr, "database connection") {
				t.Fatalf("input error leaked input or reached the database; stdout %q stderr:\n%s", stdout, stderr)
			}
		})
	}
}
