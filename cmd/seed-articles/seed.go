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
	"strconv"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

//go:embed articles.json
var seedFiles embed.FS

var ErrSeedConflict = errors.New("a sample article conflicts with existing local data")

const seedLockKey = "persefona:seed-articles"

type articleSeed struct {
	ID             string  `json:"id"`
	Slug           string  `json:"slug"`
	Title          string  `json:"title"`
	Perex          string  `json:"perex"`
	PublishedAt    string  `json:"published_at"`
	ReadingMinutes int     `json:"reading_minutes"`
	CoverImageURL  *string `json:"cover_image_url"`
	CoverImageAlt  *string `json:"cover_image_alt"`
	ContentHTML    string  `json:"content_html"`
	UpdatedAt      string  `json:"updated_at"`
}

type seedAuditLogger interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
}

type existingSeedArticle struct {
	id             int
	language       string
	title          string
	perex          string
	contentHTML    string
	readingMinutes int
	publishedAt    sql.NullTime
	updatedAt      time.Time
	coverImageAlt  *string
}

func loadSeedData() ([]articleSeed, error) {
	contents, err := seedFiles.ReadFile("articles.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded article seed: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	var seeds []articleSeed
	if err := decoder.Decode(&seeds); err != nil {
		return nil, fmt.Errorf("decode embedded article seed: %w", err)
	}
	if len(seeds) == 0 {
		return nil, errors.New("embedded article seed is empty")
	}

	ids := make(map[string]struct{}, len(seeds))
	slugs := make(map[string]struct{}, len(seeds))
	for _, seed := range seeds {
		id, err := strconv.Atoi(seed.ID)
		if err != nil || id < 1 {
			return nil, fmt.Errorf("invalid placeholder article id %q", seed.ID)
		}
		if _, exists := ids[seed.ID]; exists {
			return nil, fmt.Errorf("duplicate placeholder article id %q", seed.ID)
		}
		ids[seed.ID] = struct{}{}
		if seed.Slug == "" || seed.Title == "" || seed.PublishedAt == "" || seed.UpdatedAt == "" || seed.ReadingMinutes < 1 {
			return nil, fmt.Errorf("placeholder article %q is missing required data", seed.ID)
		}
		if _, err := time.Parse("2006-01-02", seed.PublishedAt); err != nil {
			return nil, fmt.Errorf("placeholder article %q has an invalid published_at date", seed.ID)
		}
		if _, err := time.Parse("2006-01-02", seed.UpdatedAt); err != nil {
			return nil, fmt.Errorf("placeholder article %q has an invalid updated_at date", seed.ID)
		}
		if _, exists := slugs[seed.Slug]; exists {
			return nil, fmt.Errorf("duplicate placeholder article slug %q", seed.Slug)
		}
		slugs[seed.Slug] = struct{}{}
		if seed.CoverImageURL != nil || seed.CoverImageAlt != nil {
			return nil, fmt.Errorf("placeholder article %q has unsupported cover data", seed.ID)
		}
		if clean, err := richtext.SanitizeArticleHTML(seed.ContentHTML); err != nil || clean != seed.ContentHTML {
			return nil, fmt.Errorf("placeholder article %q contains markup outside the API allowlist", seed.ID)
		}
	}
	return seeds, nil
}

// stagingDrafts are the sample articles for a test deployment: drafts, unlike
// locally, and with the working text marker in the perex.
func stagingDrafts(seeds []articleSeed) []articleSeed {
	drafts := slices.Clone(seeds)
	for i := range drafts {
		drafts[i].PublishedAt = ""
		drafts[i].Perex = translation.WorkingTextMarker + " " + drafts[i].Perex
	}
	return drafts
}

// runSeed is repeatable: identical existing records are left untouched, while
// any conflicting row aborts the entire transaction instead of overwriting it.
func runSeed(ctx context.Context, db *sql.DB, auditSvc seedAuditLogger, seeds []articleSeed) (int, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (int, error) {
		var locked bool
		if err := tx.QueryRowContext(ctx, `SELECT pg_try_advisory_xact_lock(hashtext($1))`, seedLockKey).Scan(&locked); err != nil {
			return 0, fmt.Errorf("acquire article seed lock: %w", err)
		}
		if !locked {
			return 0, errors.New("another article seed command is running")
		}

		inserted := 0
		authorID := 0
		for _, seed := range seeds {
			articleID, err := strconv.Atoi(seed.ID)
			if err != nil || articleID < 1 {
				return 0, fmt.Errorf("invalid article seed id %q", seed.ID)
			}
			updatedAt, err := time.Parse("2006-01-02", seed.UpdatedAt)
			if err != nil {
				return 0, fmt.Errorf("invalid updated_at for seed %q", seed.Slug)
			}
			// A draft has no publication date; its creation date is then the
			// date of the last change.
			var publishedAt sql.NullTime
			createdAt := updatedAt
			if seed.PublishedAt != "" {
				if createdAt, err = time.Parse("2006-01-02", seed.PublishedAt); err != nil {
					return 0, fmt.Errorf("invalid published_at for seed %q", seed.Slug)
				}
				publishedAt = sql.NullTime{Time: createdAt, Valid: true}
			}

			existing, err := findBySeedSlug(ctx, tx, seed.Slug)
			if err == nil {
				if existing.matches(seed, articleID, publishedAt, updatedAt) {
					continue
				}
				return 0, fmt.Errorf("%w: slug %q", ErrSeedConflict, seed.Slug)
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return 0, fmt.Errorf("check seed article %q: %w", seed.Slug, err)
			}

			var idInUse bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM articles WHERE id = $1)`, articleID).Scan(&idInUse); err != nil {
				return 0, fmt.Errorf("check seed article id %d: %w", articleID, err)
			}
			if idInUse {
				return 0, fmt.Errorf("%w: article id %d", ErrSeedConflict, articleID)
			}

			if authorID == 0 {
				if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return 0, errors.New("make seed-articles requires an existing staff account; run make seed-admin first")
					}
					return 0, fmt.Errorf("find article author: %w", err)
				}
			}

			if _, err := tx.ExecContext(ctx, `
				INSERT INTO articles (id, author_id, published_at, created_at, updated_at)
				OVERRIDING SYSTEM VALUE
				VALUES ($1, $2, $3, $4, $4)
			`, articleID, authorID, publishedAt, createdAt); err != nil {
				return 0, fmt.Errorf("insert sample article %q: %w", seed.Slug, err)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO article_translations (
					article_id, language, title, perex, slug, content_html,
					reading_minutes, is_machine_translated, cover_image_alt, created_at, updated_at
				)
				VALUES ($1, 'cs', $2, $3, $4, $5, $6, FALSE, NULL, $7, $8)
			`, articleID, seed.Title, seed.Perex, seed.Slug, seed.ContentHTML, seed.ReadingMinutes, createdAt, updatedAt); err != nil {
				return 0, fmt.Errorf("insert Czech translation for %q: %w", seed.Slug, err)
			}

			id := articleID
			if _, err := auditSvc.LogEvent(ctx, tx, audit.AuditLog{
				ActorType:   domain.ActorTypeSystem,
				SubjectType: audit.SubjectArticle,
				SubjectID:   &id,
				Action:      audit.ArticleCreated,
				Entity:      audit.Article,
				EntityID:    &id,
				Metadata:    audit.Metadata{"source": "development_seed"},
			}); err != nil {
				return 0, fmt.Errorf("audit sample article %q: %w", seed.Slug, err)
			}
			inserted++
		}

		if inserted > 0 {
			var sequenceValue int64
			if err := tx.QueryRowContext(ctx, `
				SELECT setval(pg_get_serial_sequence('articles', 'id'), COALESCE(MAX(id), 1), true)
				FROM articles
			`).Scan(&sequenceValue); err != nil {
				return 0, fmt.Errorf("synchronize article identity sequence: %w", err)
			}
		}
		return inserted, nil
	})
}

func findBySeedSlug(ctx context.Context, tx *sql.Tx, slug string) (existingSeedArticle, error) {
	var existing existingSeedArticle
	err := tx.QueryRowContext(ctx, `
		SELECT a.id, t.language, t.title, t.perex, t.content_html, t.reading_minutes,
		       a.published_at, t.updated_at, t.cover_image_alt
		FROM articles a
		JOIN article_translations t ON t.article_id = a.id
		WHERE t.slug = $1
	`, slug).Scan(
		&existing.id,
		&existing.language,
		&existing.title,
		&existing.perex,
		&existing.contentHTML,
		&existing.readingMinutes,
		&existing.publishedAt,
		&existing.updatedAt,
		&existing.coverImageAlt,
	)
	return existing, err
}

func (a existingSeedArticle) matches(seed articleSeed, id int, publishedAt sql.NullTime, updatedAt time.Time) bool {
	return a.id == id &&
		a.language == "cs" &&
		a.title == seed.Title &&
		a.perex == seed.Perex &&
		a.contentHTML == seed.ContentHTML &&
		a.readingMinutes == seed.ReadingMinutes &&
		a.publishedAt.Valid == publishedAt.Valid && a.publishedAt.Time.Equal(publishedAt.Time) &&
		a.updatedAt.Equal(updatedAt) &&
		a.coverImageAlt == nil
}
