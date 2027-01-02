// Command seed-pages inserts the pages the organisation has to write as
// drafts with an outline of headings into the local database, and the working
// text of "Jak poznám násilí", which the organisation has to approve.
//
// WORKING TEXTS, LOCAL ONLY. No legal text is made up: under every heading of
// a document there is only a note that the organisation supplies it. The
// working text marker keeps the API from publishing any of the pages. The
// command refuses any database that is not on this machine, except in a test
// deployment (STAGING=true).
package main

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type seedPage struct {
	// systemSlug is the slug of a system page created by the migration; the
	// seed only fills it while it is empty.
	systemSlug string
	title      string
	headings   []string
	// lead and contentHTML replace the outline when the text is written.
	lead        string
	contentHTML string
}

// recogniseViolenceHTML has one element per line; the API stores it without
// the line breaks, as the admin editor writes it. Its link is absolute, since
// the HTML contract refuses relative ones; the website turns a link to its own
// domain into a relative one.
//
//go:embed recognise-violence.html
var recogniseViolenceHTML string

var seedPages = []seedPage{
	{systemSlug: "zasady-zpracovani-osobnich-udaju", title: "Zásady zpracování osobních údajů", headings: []string{
		"Kdo vaše údaje zpracovává", "Jaké údaje zpracováváme a proč", "Jak dlouho je uchováváme", "Komu je předáváme", "Záznamy o návštěvě webu a chat", "Jaká máte práva",
	}},
	{title: "Podmínky poskytování služeb", headings: []string{
		"Komu služby poskytujeme", "Jak služby probíhají", "Kdy službu nemůžeme poskytnout", "Jak služba končí",
	}},
	{title: "Standardy", headings: []string{
		"Poslání a cíle", "Zásady naší práce", "Ochrana vašich práv", "Jak vedeme dokumentaci",
	}},
	{title: "Smlouva o poskytování služeb", headings: []string{
		"Jak smlouvu uzavíráme", "Na čem se domluvíme", "Jak smlouvu změnit nebo ukončit",
	}},
	{title: "Stížnosti", headings: []string{
		"Kdo a jak může stížnost podat", "Jak stížnost řešíme", "Lhůta", "Na co se můžete spolehnout", "Když s vyřízením nesouhlasíte",
	}},
	{title: "Provozní řád", headings: []string{
		"Kdy máme otevřeno", "Pravidla v poradně", "Bezpečnost",
	}},
	{
		systemSlug:  "jak-poznam-nasili",
		title:       "Jak poznám násilí",
		lead:        translation.WorkingTextMarker + " Násilí nemusí být vidět a často nezačíná fyzicky. Popisujeme tu, jak může vypadat. Nemusíte nic pojmenovávat ani dokazovat. Když v některém popisu poznáte svou situaci nebo situaci někoho blízkého, můžete se ozvat.",
		contentHTML: strings.ReplaceAll(recogniseViolenceHTML, "\n", ""),
	},
}

const (
	leadText = translation.WorkingTextMarker + " Krátké shrnutí stránky dodá organizace."
	bodyText = "<p>" + translation.WorkingTextMarker + " Text dodá organizace.</p>"
)

func (p seedPage) request() domain.PageRequest {
	if p.contentHTML != "" {
		return domain.PageRequest{Title: p.title, Lead: p.lead, ContentHTML: p.contentHTML}
	}
	var content strings.Builder
	for _, heading := range p.headings {
		content.WriteString("<h2>" + heading + "</h2>" + bodyText)
	}
	return domain.PageRequest{Title: p.title, Lead: leadText, ContentHTML: content.String()}
}

type seedAuditLogger interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
}

// runSeed is repeatable: a page whose slug is taken, also by a deleted page,
// is left untouched, and a system page is filled only while it has no text.
func runSeed(ctx context.Context, db *sql.DB, auditSvc seedAuditLogger) (int, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (int, error) {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('persefona:seed-pages'))`); err != nil {
			return 0, fmt.Errorf("acquire seed lock: %w", err)
		}
		var authorID int
		if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("make seed-pages requires an existing staff account; run make seed-admin first")
			}
			return 0, fmt.Errorf("find author: %w", err)
		}

		seeded := 0
		for _, seed := range seedPages {
			in, err := pages.ParsePageRequest(seed.request())
			if err != nil {
				return 0, fmt.Errorf("page %q: %w", seed.title, err)
			}
			id, action, metadata, err := store(ctx, tx, authorID, seed, in)
			if err != nil {
				return 0, fmt.Errorf("page %q: %w", seed.title, err)
			}
			if id == 0 {
				continue
			}
			metadata["source"] = "development_seed"
			if _, err := auditSvc.LogEvent(ctx, tx, audit.AuditLog{
				ActorType:   domain.ActorTypeSystem,
				SubjectType: audit.SubjectPage,
				SubjectID:   &id,
				Action:      action,
				Entity:      audit.Page,
				EntityID:    &id,
				Metadata:    metadata,
			}); err != nil {
				return 0, fmt.Errorf("audit page %q: %w", seed.title, err)
			}
			seeded++
		}
		return seeded, nil
	})
}

// store writes one page and returns the ID 0 when there is nothing to do.
func store(ctx context.Context, tx *sql.Tx, authorID int, seed seedPage, in pages.PageInput) (int, audit.Action, audit.Metadata, error) {
	repo := pages.NewRepository()
	if seed.systemSlug != "" {
		var id int
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM pages
			WHERE slug = $1 AND system_key IS NOT NULL AND lead = '' AND content_html = '' AND published_at IS NULL
			FOR UPDATE
		`, seed.systemSlug).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, audit.Action{}, nil, nil
		}
		if err != nil {
			return 0, audit.Action{}, nil, err
		}
		return id, audit.PageUpdated, audit.Metadata{"changed_fields": []string{"lead", "content_html"}},
			repo.UpdatePage(ctx, tx, id, seed.systemSlug, in)
	}

	slug := articles.Slugify(in.Title)
	var taken bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pages WHERE slug = $1)`, slug).Scan(&taken); err != nil || taken {
		return 0, audit.Action{}, nil, err
	}
	id, err := repo.CreatePage(ctx, tx, authorID, slug, in)
	return id, audit.PageCreated, audit.Metadata{}, err
}
