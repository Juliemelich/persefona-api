// Command seed-support inserts the sample "Podporují nás" data of the website
// (support years, projects and funders) into the local database as drafts,
// so the website and the admin can be developed against the API.
//
// SAMPLE DATA, LOCAL ONLY. Every text is an obvious placeholder
// ("Ukázkový projekt…", "Ukázkový poskytovatel…") taken from the former
// website sample file; the real projects, funders and logos are entered by
// hand in the admin. The years stay drafts. The command refuses any database
// that is not on this machine, except in a test deployment
// (database.OpenSeedDB).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/support"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const seedLockKey = "persefona:seed-support"

type projectSeed struct {
	Title, Perex     string
	StartsOn, EndsOn string // EndsOn "" means not known
	Funder           string // "" means no funder
}

type yearSeed struct {
	Year     int
	Intro    string
	Projects []projectSeed
}

// seedYears are the sample years of the former website sample file. 2024 is
// deliberately empty: publishing it must be refused.
var seedYears = []yearSeed{
	{
		Year:  2026,
		Intro: "Zástupný úvod k roku 2026. Skutečný text ke každému roku napíše organizace v administraci; tenhle odstavec jen ukazuje, kolik místa má k dispozici.",
		Projects: []projectSeed{
			{"Ukázkový projekt s delším názvem přes dva řádky", "Zástupný popis projektu. Je schválně delší než ostatní, aby šlo posoudit sazbu odstavce přes celou šířku karty a to, jak se chová vedle boxu s logem poskytovatele.", "2026-01-01", "2028-09-30", "Ukázkový poskytovatel A"},
			{"Ukázkový projekt bez známého konce", "Zástupný popis projektu, u kterého zatím není známé datum ukončení.", "2026-03-01", "", "Ukázkový poskytovatel B"},
			{"Ukázkový projekt třetí", "Krátký zástupný popis.", "2026-01-15", "2026-12-31", "Ukázkový poskytovatel C"},
			{"Ukázkový projekt čtvrtý", "Zástupný popis projektu střední délky, aby byla vidět i varianta na dva řádky.", "2026-04-01", "2027-03-31", "Ukázkový poskytovatel bez loga s dlouhým názvem instituce"},
		},
	},
	{
		Year:  2025,
		Intro: "Zástupný úvod k roku 2025.",
		Projects: []projectSeed{
			{"Ukázkový projekt pátý", "Zástupný popis projektu střední délky, aby bylo vidět, jak karta vypadá se dvěma řádky textu.", "2025-01-01", "2025-12-31", "Ukázkový poskytovatel D"},
			{"Ukázkový projekt šestý", "Krátký zástupný popis.", "2025-06-01", "2026-05-31", "Ukázkový poskytovatel E"},
		},
	},
	{
		Year:     2024,
		Intro:    "Zástupný úvod k roku 2024. Tenhle rok je schválně bez projektů, aby šlo ověřit, že prázdný rok nejde publikovat.",
		Projects: []projectSeed{},
	},
}

// stagingDrafts are the sample years for a test deployment, with the working
// text marker in every intro and project description.
func stagingDrafts(years []yearSeed) []yearSeed {
	drafts := slices.Clone(years)
	for i := range drafts {
		drafts[i].Intro = translation.WorkingTextMarker + " " + drafts[i].Intro
		drafts[i].Projects = slices.Clone(drafts[i].Projects)
		for j := range drafts[i].Projects {
			drafts[i].Projects[j].Perex = translation.WorkingTextMarker + " " + drafts[i].Projects[j].Perex
		}
	}
	return drafts
}

type seedAuditLogger interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
}

// runSeed inserts every seed year that does not exist yet, with its projects
// and their funders, in one transaction. A year that exists (real or seeded)
// is skipped with its projects. Funders are reused by name, ignoring case;
// projects are always new. Audit events are written as the system.
func runSeed(ctx context.Context, db *sql.DB, auditSvc seedAuditLogger, years []yearSeed) (int, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (int, error) {
		var locked bool
		if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext($1))`, seedLockKey).Scan(&locked); err != nil {
			return 0, fmt.Errorf("acquire support seed lock: %w", err)
		}
		if !locked {
			return 0, errors.New("another make seed-support is running")
		}
		var authorID int
		if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("make seed-support requires an existing staff account; run make seed-admin first")
			}
			return 0, fmt.Errorf("find author: %w", err)
		}

		s := &seeder{tx: tx, audit: auditSvc, repo: support.NewRepository(), authorID: authorID, funders: map[string]int{}}
		inserted := 0
		for _, y := range years {
			taken, err := s.repo.YearTaken(ctx, tx, y.Year, 0)
			if err != nil {
				return 0, err
			}
			if taken {
				continue
			}
			if err := s.year(ctx, y); err != nil {
				return 0, fmt.Errorf("seed year %d: %w", y.Year, err)
			}
			inserted++
		}
		return inserted, nil
	})
}

type seeder struct {
	tx       *sql.Tx
	audit    seedAuditLogger
	repo     *support.Repository
	authorID int
	funders  map[string]int
}

func (s *seeder) year(ctx context.Context, y yearSeed) error {
	yearID, err := s.repo.CreateYear(ctx, s.tx, y.Year, y.Intro)
	if err != nil {
		return err
	}
	if err := s.log(ctx, audit.SubjectSupportYear, audit.SupportYear, yearID, audit.SupportYearCreated, audit.Metadata{"year": y.Year}); err != nil {
		return err
	}
	ids := make([]int, 0, len(y.Projects))
	for _, p := range y.Projects {
		id, err := s.project(ctx, p)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	if err := s.repo.SetYearProjects(ctx, s.tx, yearID, ids); err != nil {
		return err
	}
	return s.log(ctx, audit.SubjectSupportYear, audit.SupportYear, yearID, audit.SupportYearProjectsChanged, audit.Metadata{
		"added": ids, "removed": []int{}, "reordered": false, "ids": ids,
	})
}

func (s *seeder) project(ctx context.Context, p projectSeed) (int, error) {
	project := &support.Project{Title: p.Title, Perex: p.Perex}
	var err error
	if project.StartsOn, err = time.Parse(time.DateOnly, p.StartsOn); err != nil {
		return 0, err
	}
	if p.EndsOn != "" {
		end, err := time.Parse(time.DateOnly, p.EndsOn)
		if err != nil {
			return 0, err
		}
		project.EndsOn = &end
	}
	if p.Funder != "" {
		id, err := s.funder(ctx, p.Funder)
		if err != nil {
			return 0, err
		}
		project.FunderID = &id
	}
	id, err := s.repo.CreateProject(ctx, s.tx, s.authorID, project)
	if err != nil {
		return 0, err
	}
	return id, s.log(ctx, audit.SubjectProject, audit.Project, id, audit.ProjectCreated, nil)
}

// funder returns the non-deleted funder of name, creating it when missing.
func (s *seeder) funder(ctx context.Context, name string) (int, error) {
	if id, ok := s.funders[name]; ok {
		return id, nil
	}
	var id int
	err := s.tx.QueryRowContext(ctx, `SELECT id FROM funders WHERE lower(name) = lower($1) AND deleted_at IS NULL`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if id, err = s.repo.CreateFunder(ctx, s.tx, name, nil); err != nil {
			return 0, err
		}
		err = s.log(ctx, audit.SubjectFunder, audit.Funder, id, audit.FunderCreated, nil)
	}
	if err != nil {
		return 0, err
	}
	s.funders[name] = id
	return id, nil
}

func (s *seeder) log(ctx context.Context, subject audit.SubjectType, entity audit.Entity, id int, action audit.Action, metadata audit.Metadata) error {
	if metadata == nil {
		metadata = audit.Metadata{}
	}
	metadata["source"] = "development_seed"
	_, err := s.audit.LogEvent(ctx, s.tx, audit.AuditLog{
		ActorType:   domain.ActorTypeSystem,
		SubjectType: subject,
		SubjectID:   &id,
		Action:      action,
		Entity:      entity,
		EntityID:    &id,
		Metadata:    metadata,
	})
	return err
}
