package database

import (
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

var (
	ErrNonLocalDatabase = errors.New("DB_CONNECTION_STRING must target the local development database")
	errNonLocalOverride = errors.New("PostgreSQL environment overrides must target the local development database")
)

// OpenLocalDB validates the lib/pq connection target and its environment
// overrides before opening a connection. lookupEnv is os.LookupEnv in commands
// and an isolated lookup in tests.
func OpenLocalDB(dsn string, lookupEnv func(string) (string, bool)) (*sql.DB, error) {
	return openLocalDB(dsn, lookupEnv, func(connectionString string) (*sql.DB, error) {
		db, err := sql.Open("postgres", connectionString)
		if err != nil {
			return nil, errors.New("could not open local development database")
		}
		if err := db.Ping(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("could not connect to local development database: %w", err)
		}
		return db, nil
	})
}

// OpenSeedDB opens the database for a seed command: the local development one,
// or any database when the seed runs inside a test deployment (STAGING=true).
func OpenSeedDB(dsn string, staging bool, lookupEnv func(string) (string, bool)) (*sql.DB, error) {
	if !staging {
		return OpenLocalDB(dsn, lookupEnv)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, errors.New("could not open the staging database")
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		// The driver error may name the host, so it stays out.
		return nil, errors.New("could not connect to the staging database")
	}
	return db, nil
}

func openLocalDB(dsn string, lookupEnv func(string) (string, bool), connect func(string) (*sql.DB, error)) (*sql.DB, error) {
	if err := requireLocalDatabaseDSN(dsn); err != nil {
		return nil, err
	}
	if err := requireLocalDatabaseEnvironment(lookupEnv); err != nil {
		return nil, err
	}
	return connect(dsn)
}

func requireLocalDatabaseDSN(dsn string) error {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" || strings.Contains(u.Host, ",") {
		return ErrNonLocalDatabase
	}
	if !isLocalDatabaseHost(u.Hostname()) {
		return ErrNonLocalDatabase
	}

	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return ErrNonLocalDatabase
	}
	if _, hasService := query["service"]; hasService {
		return ErrNonLocalDatabase
	}
	for _, key := range []string{"host", "hostaddr"} {
		for _, value := range query[key] {
			for host := range strings.SplitSeq(value, ",") {
				if key == "hostaddr" {
					if !isLocalDatabaseAddress(host) {
						return ErrNonLocalDatabase
					}
				} else if !isLocalDatabaseHost(host) {
					return ErrNonLocalDatabase
				}
			}
		}
	}
	return nil
}

func requireLocalDatabaseEnvironment(lookupEnv func(string) (string, bool)) error {
	if service, _ := lookupEnv("PGSERVICE"); service != "" {
		return errNonLocalOverride
	}
	hostaddr, _ := lookupEnv("PGHOSTADDR")
	if hostaddr == "" {
		return nil
	}
	for addr := range strings.SplitSeq(hostaddr, ",") {
		if !isLocalDatabaseAddress(addr) {
			return errNonLocalOverride
		}
	}
	return nil
}

func isLocalDatabaseHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	return isLocalDatabaseAddress(host)
}

func isLocalDatabaseAddress(host string) bool {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr == netip.MustParseAddr("127.0.0.1") || addr == netip.IPv6Loopback()
}
