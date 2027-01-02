package articles

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	maxTitleLength    = 300
	maxPerexLength    = 2000
	maxReadingMinutes = math.MaxInt32

	// maxSlugAttempts bounds how often a write is retried after a concurrent
	// transaction claimed the slug it picked.
	maxSlugAttempts = 5

	pqUniqueViolation  = "23505"
	slugUniqueIndex    = "uq_article_translations_slug"
	editableLanguage   = LanguageCS
	auditFieldLanguage = "language"
)

type AuditService interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
	HasEvent(ctx context.Context, q database.Querier, entity audit.Entity, entityID int, action audit.Action) (bool, error)
}

type Service struct {
	db       *sql.DB
	repo     *Repository
	auditSvc AuditService
	covers   CoverStore
}

func NewService(db *sql.DB, auditSvc AuditService) *Service {
	return &Service{db: db, repo: NewRepository(db), auditSvc: auditSvc}
}

// ListPublished returns the public list: published, non-deleted articles
// with their Czech translation. It never returns a nil slice.
func (s *Service) ListPublished(ctx context.Context, limit, offset int) ([]*Article, error) {
	return s.repo.ListPublished(ctx, s.db, editableLanguage, limit, offset)
}

func (s *Service) GetPublishedBySlug(ctx context.Context, slug string) (*Article, error) {
	a, err := s.repo.GetPublishedBySlug(ctx, s.db, editableLanguage, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArticleNotFound
	}
	return a, err
}

func (s *Service) List(ctx context.Context, f ListFilters) ([]*Article, error) {
	return s.repo.List(ctx, s.db, editableLanguage, f)
}

func (s *Service) GetByID(ctx context.Context, id int) (*Article, error) {
	a, err := s.repo.GetByID(ctx, s.db, editableLanguage, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArticleNotFound
	}
	return a, err
}

// Create stores a new draft with its Czech translation and logs
// article_created in the same transaction.
func (s *Service) Create(ctx context.Context, actorID int, in Input) (*Article, error) {
	t, err := prepareTranslation(in)
	if err != nil {
		return nil, err
	}

	return s.withSlugRetry(ctx, func(ctx context.Context, tx *sql.Tx) (*Article, error) {
		id, err := s.repo.CreateArticle(ctx, tx, actorID)
		if err != nil {
			return nil, err
		}

		t.Slug, err = s.allocateSlug(ctx, tx, t.Title, 0)
		if err != nil {
			return nil, err
		}
		if err := s.repo.CreateTranslation(ctx, tx, id, t); err != nil {
			return nil, err
		}

		if err := s.logEvent(ctx, tx, actorID, id, audit.ArticleCreated, audit.Metadata{
			auditFieldLanguage: string(t.Language),
		}); err != nil {
			return nil, err
		}

		return s.repo.GetByID(ctx, tx, editableLanguage, id)
	})
}

// Update replaces the Czech translation of a draft or published article. The
// slug follows the title only until the article is first published.
func (s *Service) Update(ctx context.Context, actorID, id int, in Input) (*Article, error) {
	next, err := prepareTranslation(in)
	if err != nil {
		return nil, err
	}

	return s.withSlugRetry(ctx, func(ctx context.Context, tx *sql.Tx) (*Article, error) {
		current, err := s.lockArticle(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if current.PublishedAt != nil && current.CoverImageKey != nil && next.CoverImageAlt == nil {
			return nil, &ValidationError{Errors: []domain.ValidationError{{
				Field:   "cover_image_alt",
				Message: "Cover image alt text is required while a published article has a cover image.",
			}}}
		}
		if current.PublishedAt != nil {
			if errs := workingTextErrors(next); len(errs) > 0 {
				return nil, &ValidationError{Errors: errs}
			}
		}

		t := next
		t.ID = current.Translation.ID
		t.Slug = current.Translation.Slug
		if t.Title != current.Translation.Title {
			regenerate, err := s.slugFollowsTitle(ctx, tx, current)
			if err != nil {
				return nil, err
			}
			if regenerate {
				if t.Slug, err = s.allocateSlug(ctx, tx, t.Title, t.ID); err != nil {
					return nil, err
				}
			}
		}

		if err := s.repo.UpdateTranslation(ctx, tx, t); err != nil {
			return nil, err
		}
		if err := s.repo.Touch(ctx, tx, id); err != nil {
			return nil, err
		}

		if err := s.logEvent(ctx, tx, actorID, id, audit.ArticleUpdated, audit.Metadata{
			auditFieldLanguage: string(t.Language),
			"changed_fields":   changedFields(current.Translation, t),
			"slug_changed":     t.Slug != current.Translation.Slug,
		}); err != nil {
			return nil, err
		}

		return s.repo.GetByID(ctx, tx, editableLanguage, id)
	})
}

// Publish validates the required content and sets published_at to now.
func (s *Service) Publish(ctx context.Context, actorID, id int) (*Article, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Article, error) {
		a, err := s.lockArticle(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if a.PublishedAt != nil {
			return nil, ErrAlreadyPublished
		}
		if err := validateForPublish(a); err != nil {
			return nil, err
		}

		if err := s.repo.Publish(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.ArticlePublished, nil); err != nil {
			return nil, err
		}

		return s.repo.GetByID(ctx, tx, editableLanguage, id)
	})
}

// Unpublish turns a published article back into a draft.
func (s *Service) Unpublish(ctx context.Context, actorID, id int) (*Article, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Article, error) {
		a, err := s.lockArticle(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if a.PublishedAt == nil {
			return nil, ErrNotPublished
		}

		if err := s.repo.Unpublish(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.ArticleUnpublished, nil); err != nil {
			return nil, err
		}

		return s.repo.GetByID(ctx, tx, editableLanguage, id)
	})
}

// Delete soft-deletes the article. Its translations keep their slugs, which
// therefore stay reserved.
func (s *Service) Delete(ctx context.Context, actorID, id int) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		a, err := s.lockArticle(ctx, tx, id)
		if err != nil {
			return err
		}

		if err := s.repo.SoftDelete(ctx, tx, id); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.ArticleDeleted, audit.Metadata{
			"was_published": a.PublishedAt != nil,
		})
	})
}

func (s *Service) lockArticle(ctx context.Context, tx *sql.Tx, id int) (*Article, error) {
	a, err := s.repo.GetByIDForUpdate(ctx, tx, editableLanguage, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrArticleNotFound
	}
	return a, err
}

// slugFollowsTitle reports whether the slug may still be regenerated: only
// while the article has never been published. Unpublished articles keep
// their slug; the durable record of a past publication is the
// article_published audit event, written atomically with every publish.
func (s *Service) slugFollowsTitle(ctx context.Context, tx *sql.Tx, a *Article) (bool, error) {
	if a.PublishedAt != nil {
		return false, nil
	}
	published, err := s.auditSvc.HasEvent(ctx, tx, audit.Article, a.ID, audit.ArticlePublished)
	if err != nil {
		return false, err
	}
	return !published, nil
}

// allocateSlug picks the first free slug for title across all translations.
// A concurrent transaction may still claim the same slug before commit; the
// unique index then rejects the write and withSlugRetry starts over.
func (s *Service) allocateSlug(ctx context.Context, tx *sql.Tx, title string, excludeTranslationID int) (string, error) {
	base := baseSlug(title)
	taken, err := s.repo.TakenSlugs(ctx, tx, base, excludeTranslationID)
	if err != nil {
		return "", err
	}
	return nextFreeSlug(base, taken), nil
}

// withSlugRetry runs fn in a transaction, retrying the whole transaction when
// the slug unique index reports a concurrent conflict. A unique violation
// aborts a PostgreSQL transaction, so it cannot be retried in place.
func (s *Service) withSlugRetry(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) (*Article, error)) (*Article, error) {
	for attempt := 1; ; attempt++ {
		a, err := database.InTxResult(ctx, s.db, fn)
		if !isSlugConflict(err) {
			return a, err
		}
		if attempt == maxSlugAttempts {
			slog.With("service", "articles").With("error", err).Error("slug allocation kept conflicting")
			return nil, ErrSlugConflict
		}
	}
}

func isSlugConflict(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation && pqErr.Constraint == slugUniqueIndex
}

func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID, articleID int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectArticle,
		SubjectID:   &articleID,
		Action:      action,
		Entity:      audit.Article,
		EntityID:    &articleID,
		Metadata:    metadata,
	})
	return err
}

// prepareTranslation validates the input, sanitizes the HTML and fills in
// the default reading time when the client omitted it.
func prepareTranslation(in Input) (Translation, error) {
	content, contentErr := richtext.SanitizeArticleHTML(in.ContentHTML)
	t := Translation{
		Language:      editableLanguage,
		Title:         strings.TrimSpace(in.Title),
		Perex:         strings.TrimSpace(in.Perex),
		ContentHTML:   content,
		CoverImageAlt: trimToNil(in.CoverImageAlt),
	}

	errs := []domain.ValidationError{}
	switch {
	case t.Title == "":
		errs = append(errs, domain.ValidationError{Field: "title", Message: "Title is required."})
	case utf8.RuneCountInString(t.Title) > maxTitleLength:
		errs = append(errs, domain.ValidationError{Field: "title", Message: "Title must not exceed 300 characters."})
	}
	if utf8.RuneCountInString(t.Perex) > maxPerexLength {
		errs = append(errs, domain.ValidationError{Field: "perex", Message: "Perex must not exceed 2000 characters."})
	}
	if contentErr != nil {
		errs = append(errs, domain.ValidationError{Field: "content_html", Message: richtext.MsgUnstableHTML})
	}
	if in.ReadingMinutes != nil {
		switch m := *in.ReadingMinutes; {
		case m < 1:
			errs = append(errs, domain.ValidationError{Field: "reading_minutes", Message: "Reading minutes must be greater than 0."})
		case m > maxReadingMinutes:
			errs = append(errs, domain.ValidationError{Field: "reading_minutes", Message: "Reading minutes is too large."})
		default:
			t.ReadingMinutes = m
		}
	} else {
		t.ReadingMinutes = DefaultReadingMinutes(t.ContentHTML)
	}

	if len(errs) > 0 {
		return Translation{}, &ValidationError{Errors: errs}
	}
	return t, nil
}

// validateForPublish checks the Czech translation, the only published
// language. A cover image requires a non-blank alt text; without a cover
// image the alt is optional.
func validateForPublish(a *Article) error {
	t := a.Translation
	errs := []domain.ValidationError{}
	if strings.TrimSpace(t.Title) == "" {
		errs = append(errs, domain.ValidationError{Field: "title", Message: "Title is required for publishing."})
	}
	if strings.TrimSpace(t.Perex) == "" {
		errs = append(errs, domain.ValidationError{Field: "perex", Message: "Perex is required for publishing."})
	}
	if !richtext.HasText(t.ContentHTML) {
		errs = append(errs, domain.ValidationError{Field: "content_html", Message: "Content is required for publishing."})
	}
	if a.CoverImageKey != nil && trimToNil(t.CoverImageAlt) == nil {
		errs = append(errs, domain.ValidationError{Field: "cover_image_alt", Message: "Cover image alt text is required for publishing an article with a cover image."})
	}
	errs = append(errs, workingTextErrors(t)...)
	if len(errs) > 0 {
		return &ValidationError{Errors: errs}
	}
	return nil
}

// workingTextErrors reports the texts that still contain a working text
// marker. It applies when publishing and to every update of a published
// article.
func workingTextErrors(t Translation) []domain.ValidationError {
	alt := ""
	if t.CoverImageAlt != nil {
		alt = *t.CoverImageAlt
	}
	errs := []domain.ValidationError{}
	for _, f := range []struct{ field, text string }{
		{"title", t.Title},
		{"perex", t.Perex},
		{"content_html", richtext.PlainText(t.ContentHTML)},
		{"cover_image_alt", alt},
	} {
		if translation.HasWorkingMarker(f.text) {
			errs = append(errs, domain.ValidationError{Field: f.field, Message: translation.MsgWorkingText})
		}
	}
	return errs
}

// changedFields lists the names (never the values) of edited fields.
func changedFields(before, after Translation) []string {
	fields := []string{}
	if before.Title != after.Title {
		fields = append(fields, "title")
	}
	if before.Perex != after.Perex {
		fields = append(fields, "perex")
	}
	if before.ContentHTML != after.ContentHTML {
		fields = append(fields, "content_html")
	}
	if before.ReadingMinutes != after.ReadingMinutes {
		fields = append(fields, "reading_minutes")
	}
	if !equalOptional(before.CoverImageAlt, after.CoverImageAlt) {
		fields = append(fields, "cover_image_alt")
	}
	return fields
}

// trimToNil trims s and maps a missing or blank value to nil.
func trimToNil(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func equalOptional(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
