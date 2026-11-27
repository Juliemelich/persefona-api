package database

import (
	"database/sql"
	"log/slog"
	"os"

	_ "github.com/lib/pq"
)

// Connect establishes a connection to the database and returns a pointer to the database connection.
func Connect(connectionString string) *sql.DB {
	db, err := sql.Open("postgres", connectionString)
	if err != nil {
		slog.Error("Error opening database", slog.Any("error", err))
		os.Exit(1)
	}

	err = db.Ping()
	if err != nil {
		slog.Error("Error connecting to database", slog.Any("error", err))
		os.Exit(1)
	}

	slog.Info("Database connection established.")

	return db
}
