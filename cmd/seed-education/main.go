// Command seed-education fills the draft of the editable parts of
// "Vzdělávání" in the local database with the four items of "Jak kurzy
// probíhají" the website used to carry in its code.
//
// WORKING TEXTS, LOCAL ONLY. The organisation has not confirmed the terms in
// them (question K16). The marker in every item keeps the API from publishing
// the page. The command never inserts a course feedback: quotes are only real
// ones, entered by staff with a consent. It refuses any database that is not
// on this machine, except in a test deployment (STAGING=true).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/educationpage"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

var seedSteps = []educationpage.Step{
	{
		Title: "Přijedeme k vám",
		Text:  translation.WorkingTextMarker + " Kurzy vedeme po celé ČR, obvykle přímo na pracovišti objednavatele. Prostory a techniku zajistíme bez příplatku, pokud u vás nejsou k dispozici.",
	},
	{
		Title: "Vyberete si rozsah",
		Text:  translation.WorkingTextMarker + " Jednodenní, dvoudenní, nebo program sestavený na míru vašemu týmu. Optimálně 15 účastníků. Cenu kurzovného pošleme na dotaz.",
	},
	{
		Title: "Přihlášení a potvrzení",
		Text:  translation.WorkingTextMarker + " Přihlášky přijímáme průběžně. Potvrzení posíláme do týdne od doručení, podrobnosti k místu a času týden před kurzem.",
	},
	{
		Title: "Osvědčení na konci",
		Text:  translation.WorkingTextMarker + " Podmínkou je ukončené středoškolské vzdělání s maturitou, 90% účast a odevzdaný evaluační dotazník. Vydáváme osvědčení o absolvování akreditovaného programu.",
	},
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed-education:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 1 {
		return errors.New("takes no arguments")
	}
	dsn, err := config.LoadDatabaseConnectionString()
	if err != nil {
		return err
	}
	staging, err := config.ParseStaging(os.Getenv)
	if err != nil {
		return err
	}
	db, err := database.OpenSeedDB(dsn, staging, os.LookupEnv)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	seeded, err := runSeed(ctx, db, audit.NewService(db))
	if err != nil {
		return err
	}
	if !seeded {
		fmt.Println("The education page already has content or was edited; no changes made.")
		return nil
	}
	fmt.Printf("Filled the draft of the education page with %d items with the working text marker.\n", len(seedSteps))
	return nil
}

// runSeed is repeatable: it writes only to the row the migration inserted,
// before anybody has changed it.
func runSeed(ctx context.Context, db *sql.DB, auditSvc audit.Logger) (bool, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (bool, error) {
		repo := educationpage.NewRepository()
		page, err := repo.GetForUpdate(ctx, tx)
		if err != nil {
			return false, fmt.Errorf("read the education page (run make migrate first): %w", err)
		}
		if !page.CreatedAt.Equal(page.UpdatedAt) {
			return false, nil
		}
		page.Steps = seedSteps
		if err := repo.UpdateContent(ctx, tx, page); err != nil {
			return false, err
		}
		id := educationpage.ID
		if _, err := auditSvc.LogEvent(ctx, tx, audit.AuditLog{
			ActorType:   domain.ActorTypeSystem,
			SubjectType: audit.SubjectEducationPage,
			SubjectID:   &id,
			Action:      audit.EducationPageUpdated,
			Entity:      audit.EducationPage,
			EntityID:    &id,
			Metadata:    audit.Metadata{"changed_fields": []string{"steps"}, "source": "development_seed"},
		}); err != nil {
			return false, fmt.Errorf("audit: %w", err)
		}
		return true, nil
	})
}
