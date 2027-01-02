// Command seed-services inserts the six services the website used to carry in
// its code as drafts into the local database, with a working translation to
// English.
//
// WORKING TEXTS, LOCAL ONLY. The organisation has not approved any of them.
// The markers in the descriptions keep the API from publishing them, and no
// details are made up. The command refuses any database that is not on this
// machine, except in a test deployment (STAGING=true).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/services"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type seedService struct {
	group services.Group
	cs    services.Content
	en    services.Content
}

// The accreditation label the website had at legal advice is left out on
// purpose: nobody has confirmed it.
var seedServices = []seedService{
	{
		group: services.GroupViolence,
		cs: services.Content{
			Title:       "Sociální poradenství",
			Eyebrow:     "Začíná se tady",
			Description: translation.WorkingTextMarker + " Projdeme spolu, co se děje, a pojmenujeme možnosti — bydlení, peníze, děti, bezpečnostní plán. Pomůžeme se žádostmi i jednáním s úřady a doprovodíme vás tam, kam sami jít nechcete.",
			Tags:        []string{"osobně i telefonem", "anonymně", "bez čekacích listin"},
		},
		en: services.Content{
			Title:       "Social counselling",
			Eyebrow:     "This is where it starts",
			Description: translation.WorkingDraftMarker + " Together we go through what is happening and name the options: housing, money, children, a safety plan. We help with applications and with dealing with the authorities, and we go with you where you do not want to go alone.",
			Tags:        []string{"in person or by phone", "anonymous", "no waiting lists"},
		},
	},
	{
		group: services.GroupViolence,
		cs: services.Content{
			Title:       "Právní poradenství",
			Description: translation.WorkingTextMarker + " Srozumitelně a bez tlaku: rozvod, výživné, péče o děti, majetek, vykázání násilné osoby nebo trestní oznámení. Vysvětlíme, jaká práva v řízení máte, pomůžeme sepsat návrhy a připravíme vás na to, co se u soudu bude dít.",
			Tags:        []string{"právní informace", "příprava k soudu", "doprovod"},
		},
		en: services.Content{
			Title:       "Legal advice",
			Description: translation.WorkingDraftMarker + " Clearly and without pressure: divorce, maintenance, arrangements for the children, property, an order that removes the violent person from the home (vykázání) or a report to the police. We explain your rights in the proceedings, help you draft submissions and prepare you for what will happen in court.",
			Tags:        []string{"legal information", "preparing for court", "going with you"},
		},
	},
	{
		group: services.GroupViolence,
		cs: services.Content{
			Title:       "Psychologické poradenství",
			Eyebrow:     "I pro blízké",
			Description: translation.WorkingTextMarker + " Prostor mluvit o strachu, studu a vině, které k násilí patří a nejsou vaše. Pracujeme s dopady na psychiku i s tím, jak znovu věřit vlastnímu úsudku.",
			Tags:        []string{"jednotlivé konzultace", "rodina a blízcí"},
		},
		en: services.Content{
			Title:       "Psychological counselling",
			Eyebrow:     "Also for those close to you",
			Description: translation.WorkingDraftMarker + " A space to talk about the fear, shame and guilt that come with violence and are not yours. We work with the effects on your mental health and with how to trust your own judgement again.",
			Tags:        []string{"individual sessions", "family and friends"},
		},
	},
	{
		group: services.GroupViolence,
		cs: services.Content{
			Title:       "Terapeutické služby",
			Eyebrow:     "Dlouhodobě",
			Description: translation.WorkingTextMarker + " Když chcete jít do hloubky — zpracovat trauma, přerušit opakující se vzorce ve vztazích, vrátit se k sobě. Navazují na poradenství, ale mohou být i samostatné.",
			Tags:        []string{"opakovaná setkání", "práce s traumatem", "od 16 let"},
		},
		en: services.Content{
			Title:       "Therapy",
			Eyebrow:     "Longer term",
			Description: translation.WorkingDraftMarker + " When you want to go deeper: to work through trauma, break repeating patterns in relationships, come back to yourself. Therapy follows on from counselling, but it can also stand alone.",
			Tags:        []string{"repeated sessions", "working with trauma", "from the age of 16"},
		},
	},
	{
		group: services.GroupAnger,
		cs: services.Content{
			Title:       "Individuální terapeutický program",
			Description: translation.WorkingTextMarker + " Setkání jeden na jednoho s terapeutem. Hledáme, v jakých situacích vztek přichází, co mu předchází a co dělat jinak — konkrétně, ne obecně.",
			Tags:        []string{"vlastní tempo", "plná diskrétnost"},
		},
		en: services.Content{
			Title:       "Individual therapy programme",
			Description: translation.WorkingDraftMarker + " One-to-one sessions with a therapist. We look for the situations in which anger comes, what comes before it and what to do differently, in specific terms rather than in general.",
			Tags:        []string{"at your own pace", "in confidence"},
		},
	},
	{
		group: services.GroupAnger,
		cs: services.Content{
			Title:       "Skupinový terapeutický program",
			Description: translation.WorkingTextMarker + " Uzavřená skupina lidí, kteří řeší totéž. Zjištění, že v tom nejste sami, bývá silnější než rada odborníka — a zpětná vazba od ostatních dojde hlouběji.",
			Tags:        []string{"pravidelná setkání", "dva terapeuti"},
		},
		en: services.Content{
			Title:       "Group therapy programme",
			Description: translation.WorkingDraftMarker + " A closed group of people dealing with the same thing. Finding out that you are not alone in it is often stronger than advice from a professional, and feedback from the others goes deeper.",
			Tags:        []string{"regular sessions", "two therapists"},
		},
	},
}

type seedAuditLogger interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
}

// runSeed is repeatable: a service whose title its group already has, also a
// deleted one, is left untouched together with its translation.
func runSeed(ctx context.Context, db *sql.DB, auditSvc seedAuditLogger) (int, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (int, error) {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('persefona:seed-services'))`); err != nil {
			return 0, fmt.Errorf("acquire seed lock: %w", err)
		}
		var authorID int
		if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("make seed-services requires an existing staff account; run make seed-admin first")
			}
			return 0, fmt.Errorf("find author: %w", err)
		}

		seeded := 0
		for _, seed := range seedServices {
			created, err := store(ctx, tx, auditSvc, authorID, seed)
			if err != nil {
				return 0, fmt.Errorf("service %q: %w", seed.cs.Title, err)
			}
			if created {
				seeded++
			}
		}
		return seeded, nil
	})
}

// store writes one service with its translation and both audit events, or
// nothing when the title is already there.
func store(ctx context.Context, tx *sql.Tx, auditSvc seedAuditLogger, authorID int, seed seedService) (bool, error) {
	in, err := services.PrepareInput(services.Input{Group: seed.group, Content: seed.cs})
	if err != nil {
		return false, err
	}
	en, err := services.PrepareTranslation(seed.en)
	if err != nil {
		return false, err
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM services WHERE group_key = $1 AND lower(title) = lower($2))
	`, in.Group, in.Title).Scan(&exists); err != nil || exists {
		return false, err
	}

	repo := services.NewRepository()
	id, err := repo.Create(ctx, tx, authorID, in)
	if err != nil {
		return false, err
	}
	if err := repo.UpsertTranslation(ctx, tx, id, &services.Translation{
		Language: translation.English, Content: en, SourceHash: services.SourceHash(in.Content),
	}); err != nil {
		return false, err
	}
	for _, event := range []audit.AuditLog{
		{Action: audit.ServiceCreated, Entity: audit.HelpService, EntityID: &id, Metadata: audit.Metadata{"group": string(in.Group)}},
		{Action: audit.TranslationUpdated, Entity: audit.Translation, Metadata: audit.Metadata{"language": string(translation.English)}},
	} {
		event.ActorType = domain.ActorTypeSystem
		event.SubjectType = audit.SubjectService
		event.SubjectID = &id
		event.Metadata["source"] = "development_seed"
		if _, err := auditSvc.LogEvent(ctx, tx, event); err != nil {
			return false, fmt.Errorf("audit: %w", err)
		}
	}
	return true, nil
}
