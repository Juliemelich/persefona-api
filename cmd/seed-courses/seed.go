// Command seed-courses inserts the six sample courses of the website into
// the local database as drafts, so the website and the admin can be
// developed and tested against the API.
//
// SAMPLE CONTENT, LOCAL ONLY. The course titles, the scope ("Jednodenní · 8
// vyučovacích hodin"), the MPSV accreditation and "Optimálně 15 účastníků"
// are real. The fields of study still wait for the client's confirmation;
// the annotations, programs, "pro koho", "co si odnesete" and the sentence
// about the lecturers were written by the designer and must not reach
// production. Production drafts are entered by hand in the admin.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

//go:embed courses.json
var seedFiles embed.FS

var ErrSeedConflict = errors.New("a sample course conflicts with existing local data")

const seedLockKey = "persefona:seed-courses"

type courseSeed struct {
	Title      string                 `json:"title"`
	Field      string                 `json:"field"`
	Lead       string                 `json:"lead"`
	Hours      string                 `json:"hours"`
	Meta       []string               `json:"meta"`
	DetailLead string                 `json:"detail_lead"`
	ForWhom    []string               `json:"for_whom"`
	Outcome    []string               `json:"outcome"`
	Program    []courses.ProgramBlock `json:"program"`
	Lektor     string                 `json:"lektor"`
}

// slug is the slug the admin would generate for the title of a new course.
func (s courseSeed) slug() string {
	return articles.Slugify(s.Title)
}

type seedAuditLogger interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
}

func loadSeedData() ([]courseSeed, error) {
	contents, err := seedFiles.ReadFile("courses.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded course seed: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	var seeds []courseSeed
	if err := decoder.Decode(&seeds); err != nil {
		return nil, fmt.Errorf("decode embedded course seed: %w", err)
	}
	if len(seeds) == 0 {
		return nil, errors.New("embedded course seed is empty")
	}

	slugs := make(map[string]struct{}, len(seeds))
	for _, seed := range seeds {
		// The seed must be stored exactly as the API would store it and be
		// publishable, so the website can be checked with it.
		if err := courses.CheckSeedContent(seed.input()); err != nil {
			return nil, fmt.Errorf("sample course %q is not valid: %w", seed.Title, err)
		}
		if seed.slug() == "" {
			return nil, fmt.Errorf("sample course %q has no slug characters", seed.Title)
		}
		if _, exists := slugs[seed.slug()]; exists {
			return nil, fmt.Errorf("duplicate sample course slug %q", seed.slug())
		}
		slugs[seed.slug()] = struct{}{}
	}
	return seeds, nil
}

func (s courseSeed) input() courses.Input {
	return courses.Input{
		Field: s.Field, Title: s.Title, Lead: s.Lead, Hours: s.Hours, Meta: s.Meta,
		DetailLead: s.DetailLead, ForWhom: s.ForWhom, Outcome: s.Outcome, Program: s.Program, Lektor: s.Lektor,
	}
}

// stagingDrafts are the sample courses for a test deployment, with the
// working text marker in the lead.
func stagingDrafts(seeds []courseSeed) []courseSeed {
	drafts := slices.Clone(seeds)
	for i := range drafts {
		drafts[i].Lead = translation.WorkingTextMarker + " " + drafts[i].Lead
	}
	return drafts
}

// runSeed is repeatable: an identical existing course is left untouched
// (also when it was published locally), while any other course holding a
// seed slug, including a deleted one, aborts the entire transaction instead
// of being overwritten. New drafts go to the end of the order.
func runSeed(ctx context.Context, db *sql.DB, auditSvc seedAuditLogger, seeds []courseSeed) (int, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (int, error) {
		var locked bool
		if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext($1))`, seedLockKey).Scan(&locked); err != nil {
			return 0, fmt.Errorf("acquire course seed lock: %w", err)
		}
		if !locked {
			return 0, errors.New("another course seed command is running")
		}

		inserted := 0
		authorID := 0
		for _, seed := range seeds {
			slug := seed.slug()
			existing, err := findBySlug(ctx, tx, slug)
			if err == nil {
				if existing.matches(seed) {
					continue
				}
				return 0, fmt.Errorf("%w: slug %q", ErrSeedConflict, slug)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("check sample course %q: %w", slug, err)
			}

			if authorID == 0 {
				if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return 0, errors.New("make seed-courses requires an existing staff account; run make seed-admin first")
					}
					return 0, fmt.Errorf("find course author: %w", err)
				}
			}

			program, err := json.Marshal(seed.Program)
			if err != nil {
				return 0, fmt.Errorf("encode program of %q: %w", slug, err)
			}
			var id int
			if err := tx.QueryRowContext(ctx, `
				INSERT INTO courses (author_id, slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor, position)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12,
					(SELECT COALESCE(MAX(position) + 1, 0) FROM courses WHERE deleted_at IS NULL))
				RETURNING id
			`, authorID, slug, seed.Field, seed.Title, seed.Lead, seed.Hours, pq.StringArray(seed.Meta), seed.DetailLead,
				pq.StringArray(seed.ForWhom), pq.StringArray(seed.Outcome), string(program), seed.Lektor,
			).Scan(&id); err != nil {
				return 0, fmt.Errorf("insert sample course %q: %w", slug, err)
			}

			if _, err := auditSvc.LogEvent(ctx, tx, audit.AuditLog{
				ActorType:   domain.ActorTypeSystem,
				SubjectType: audit.SubjectCourse,
				SubjectID:   &id,
				Action:      audit.CourseCreated,
				Entity:      audit.Course,
				EntityID:    &id,
				Metadata:    audit.Metadata{"source": "development_seed"},
			}); err != nil {
				return 0, fmt.Errorf("audit sample course %q: %w", slug, err)
			}
			inserted++
		}
		return inserted, nil
	})
}

type existingSeedCourse struct {
	deleted                                       bool
	field, title, lead, hours, detailLead, lektor string
	meta, forWhom, outcome                        pq.StringArray
	program                                       []byte
}

// findBySlug looks at every course, including deleted ones, because a
// deleted course keeps its slug reserved.
func findBySlug(ctx context.Context, tx *sql.Tx, slug string) (existingSeedCourse, error) {
	var e existingSeedCourse
	err := tx.QueryRowContext(ctx, `
		SELECT deleted_at IS NOT NULL, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor
		FROM courses WHERE slug = $1
	`, slug).Scan(&e.deleted, &e.field, &e.title, &e.lead, &e.hours, &e.meta, &e.detailLead, &e.forWhom, &e.outcome, &e.program, &e.lektor)
	return e, err
}

func (e existingSeedCourse) matches(seed courseSeed) bool {
	var program []courses.ProgramBlock
	if err := json.Unmarshal(e.program, &program); err != nil {
		return false
	}
	return !e.deleted &&
		e.field == seed.Field && e.title == seed.Title && e.lead == seed.Lead && e.hours == seed.Hours &&
		e.detailLead == seed.DetailLead && e.lektor == seed.Lektor &&
		slices.Equal([]string(e.meta), seed.Meta) && slices.Equal([]string(e.forWhom), seed.ForWhom) &&
		slices.Equal([]string(e.outcome), seed.Outcome) && slices.Equal(program, seed.Program)
}
