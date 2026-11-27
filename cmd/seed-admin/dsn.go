package main

import (
	"database/sql"
	"errors"
	"net/netip"
	"net/url"
	"strings"
	"unicode"
)

// errNonLocalDSN is deliberately generic: it must never echo the DSN, which
// may contain credentials or internal host names.
var errNonLocalDSN = errors.New("DB_CONNECTION_STRING must target the local development database (localhost, 127.0.0.1 or ::1)")

// errNonLocalEnv is deliberately generic: it must never echo PGHOSTADDR or
// PGSERVICE values.
var errNonLocalEnv = errors.New("PGHOSTADDR must be unset or loopback (127.0.0.1 or ::1) and PGSERVICE must be unset")

// openLocalDB refuses non-loopback DSNs and libpq environment overrides
// before connect is ever called. lookupEnv is os.LookupEnv outside tests.
func openLocalDB(dsn string, lookupEnv func(string) (string, bool), connect func(string) *sql.DB) (*sql.DB, error) {
	if err := requireLocalDSN(dsn); err != nil {
		return nil, err
	}
	if err := requireLocalEnv(lookupEnv); err != nil {
		return nil, err
	}
	return connect(dsn), nil
}

// requireLocalEnv guards the lib/pq environment defaults that are applied
// beneath the DSN: PGHOSTADDR supplies the network address whenever the DSN
// omits hostaddr, and PGSERVICE loads host/hostaddr from a service file.
// Every nonempty PGHOSTADDR element must be an IP loopback address; any
// nonempty PGSERVICE is rejected.
func requireLocalEnv(lookupEnv func(string) (string, bool)) error {
	if service, _ := lookupEnv("PGSERVICE"); service != "" {
		return errNonLocalEnv
	}
	hostaddr, _ := lookupEnv("PGHOSTADDR")
	if hostaddr == "" {
		return nil
	}
	for addr := range strings.SplitSeq(hostaddr, ",") {
		// hostaddr must be numeric, so "localhost" is not accepted here.
		if strings.EqualFold(addr, "localhost") || !isLoopbackHost(addr) {
			return errNonLocalEnv
		}
	}
	return nil
}

// requireLocalDSN accepts a lib/pq URL or key=value DSN only when every host
// it names is localhost, 127.0.0.1 or IPv6 loopback. An absent host is
// rejected because the driver would fall back to environment defaults or a
// Unix socket, and "service" is rejected because it resolves hosts from a
// service file.
func requireLocalDSN(dsn string) error {
	params, ok := dsnParams(dsn)
	if !ok {
		return errNonLocalDSN
	}

	if _, hasService := params["service"]; hasService {
		return errNonLocalDSN
	}
	if len(params["host"]) == 0 {
		return errNonLocalDSN
	}
	for _, key := range []string{"host", "hostaddr"} {
		for _, value := range params[key] {
			for host := range strings.SplitSeq(value, ",") {
				if !isLoopbackHost(host) {
					return errNonLocalDSN
				}
			}
		}
	}
	return nil
}

// dsnParams returns every value of every key, so a later duplicate cannot
// silently override an earlier, checked one.
func dsnParams(dsn string) (map[string][]string, bool) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		return urlParams(dsn)
	}
	if strings.Contains(dsn, "://") {
		return nil, false
	}
	return keyValueParams(dsn)
}

func urlParams(dsn string) (map[string][]string, bool) {
	u, err := url.Parse(dsn)
	if err != nil || strings.Contains(u.Host, ",") {
		return nil, false
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, false
	}

	params := map[string][]string{}
	if host := u.Hostname(); host != "" {
		params["host"] = []string{host}
	}
	for key, values := range query {
		params[key] = append(params[key], values...)
	}
	return params, true
}

// keyValueParams parses libpq "key = value" pairs, where values may be
// single-quoted and backslash escapes are honored.
func keyValueParams(dsn string) (map[string][]string, bool) {
	params := map[string][]string{}
	s := []rune(dsn)
	i := 0

	skipSpace := func() {
		for i < len(s) && unicode.IsSpace(s[i]) {
			i++
		}
	}

	for {
		skipSpace()
		if i >= len(s) {
			return params, true
		}

		start := i
		for i < len(s) && s[i] != '=' && !unicode.IsSpace(s[i]) {
			i++
		}
		key := string(s[start:i])
		skipSpace()
		if key == "" || i >= len(s) || s[i] != '=' {
			return nil, false
		}
		i++
		skipSpace()

		var value strings.Builder
		quoted := i < len(s) && s[i] == '\''
		if quoted {
			i++
		}
		for {
			if i >= len(s) {
				if quoted {
					return nil, false
				}
				break
			}
			r := s[i]
			if quoted && r == '\'' {
				i++
				break
			}
			if !quoted && unicode.IsSpace(r) {
				break
			}
			if r == '\\' {
				i++
				if i >= len(s) {
					return nil, false
				}
				r = s[i]
			}
			value.WriteRune(r)
			i++
		}
		params[key] = append(params[key], value.String())
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr == netip.MustParseAddr("127.0.0.1") || addr == netip.IPv6Loopback()
}
