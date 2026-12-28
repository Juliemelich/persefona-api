package contactspage

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const fieldRequiredMessage = "Field is required."

// errNoText means a translation without any text, which cannot be public:
// staff would see it as published while the website shows nothing of it.
var errNoText = errors.New("translation has no text")

// Translation is the stored page in one language. The office hours are the
// same in every language.
type Translation struct {
	Language       translation.Language
	OfficeNote     string
	DirectionsHTML string
	OutreachHTML   string
	SourceHash     string
	PublishedAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TranslationInput is the whole translation sent by PUT. A missing or null
// field is nil and a field error, so an incomplete body cannot erase texts.
type TranslationInput struct {
	OfficeNote     *string
	DirectionsHTML *string
	OutreachHTML   *string
}

// sourceHash covers the Czech texts to translate, not the office hours.
func sourceHash(p *ContactsPage) string {
	return translation.SourceHash(p.OfficeNote, p.DirectionsHTML, p.OutreachHTML)
}

// localize returns the public page in another language. tr is nil when there
// is no published translation; the page is still available then, because the
// office hours are the same in every language and the note must not be
// missed.
//
// The office note is the only text served in Czech: outdated news about a
// closed office is worse than Czech news, so the translated note is used
// only while the translation is up to date. NoteLanguage says which one it
// is. The other texts stay public when outdated and are left out when not
// translated. A part that is empty in Czech is empty in every language, so
// removing it from the Czech page removes it everywhere at once.
func localize(p *ContactsPage, tr *Translation) *ContactsPage {
	out := *p
	out.DirectionsHTML, out.OutreachHTML = "", ""
	if tr == nil {
		return &out
	}
	if p.DirectionsHTML != "" {
		out.DirectionsHTML = tr.DirectionsHTML
	}
	if p.OutreachHTML != "" {
		out.OutreachHTML = tr.OutreachHTML
	}
	if p.OfficeNote != "" && tr.OfficeNote != "" && !translation.IsOutdated(tr.SourceHash, sourceHash(p)) {
		out.OfficeNote, out.NoteLanguage = tr.OfficeNote, tr.Language
	}
	if tr.UpdatedAt.After(out.UpdatedAt) {
		out.UpdatedAt = tr.UpdatedAt
	}
	return &out
}

// GetPublic returns the page in lang, see localize.
func (s *Service) GetPublic(ctx context.Context, lang translation.Language) (*ContactsPage, error) {
	p, err := s.repo.Get(ctx, s.db)
	if err != nil || lang == translation.Czech {
		return p, err
	}
	tr, err := s.repo.GetTranslation(ctx, s.db, lang)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && tr.PublishedAt == nil) {
		return localize(p, nil), nil
	}
	if err != nil {
		return nil, err
	}
	return localize(p, tr), nil
}

// UpdateTranslation stores the whole translation, creating a draft when
// there is none, and logs translation_updated with the names of the changed
// fields. Saving also confirms that the translation matches the Czech texts
// of this moment; when only that changed, changed_fields is ["source_hash"].
// A published translation must stay publishable. Saving what is already
// stored writes and logs nothing.
func (s *Service) UpdateTranslation(ctx context.Context, actorID int, lang translation.Language, in TranslationInput) (*ContactsPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, page *ContactsPage) error {
		current, err := s.repo.GetTranslation(ctx, tx, lang)
		if errors.Is(err, sql.ErrNoRows) {
			current = &Translation{Language: lang}
		} else if err != nil {
			return err
		}
		next, err := applyTranslation(page, current, in)
		if err != nil {
			return err
		}
		changed := changedTranslationFields(current, next)
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.UpsertTranslation(ctx, tx, next); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, audit.TranslationUpdated, lang, changed)
	})
}

// PublishTranslation makes a translation with at least one text and without
// the working text marker public. An outdated translation may be published;
// staff see its state.
func (s *Service) PublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
	return s.inTranslationTx(ctx, lang, func(ctx context.Context, tx *sql.Tx, tr *Translation) error {
		if tr.PublishedAt != nil {
			return translation.ErrAlreadyPublished
		}
		if err := publishable(tr); err != nil {
			return err
		}
		if err := s.repo.SetTranslationPublished(ctx, tx, lang, true); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, audit.TranslationPublished, lang, nil)
	})
}

// UnpublishTranslation turns a published translation back into a draft.
func (s *Service) UnpublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
	return s.inTranslationTx(ctx, lang, func(ctx context.Context, tx *sql.Tx, tr *Translation) error {
		if tr.PublishedAt == nil {
			return translation.ErrNotPublished
		}
		if err := s.repo.SetTranslationPublished(ctx, tx, lang, false); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, audit.TranslationUnpublished, lang, nil)
	})
}

// DeleteTranslation removes a draft or published translation for good. The
// Czech page is not affected.
func (s *Service) DeleteTranslation(ctx context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
	return s.inTranslationTx(ctx, lang, func(ctx context.Context, tx *sql.Tx, _ *Translation) error {
		if err := s.repo.DeleteTranslation(ctx, tx, lang); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, audit.TranslationDeleted, lang, nil)
	})
}

// inPageTx runs fn in a transaction that holds the lock of the page row,
// which serializes changes of the page and its translations, and returns the
// page for staff as fn left it.
func (s *Service) inPageTx(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx, page *ContactsPage) error) (*ContactsPage, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*ContactsPage, error) {
		page, err := s.repo.GetForUpdate(ctx, tx)
		if err != nil {
			return nil, err
		}
		if err := fn(ctx, tx, page); err != nil {
			return nil, err
		}
		return s.withTranslations(ctx, tx, page)
	})
}

// inTranslationTx is inPageTx for changes of a translation that must exist.
func (s *Service) inTranslationTx(ctx context.Context, lang translation.Language, fn func(ctx context.Context, tx *sql.Tx, tr *Translation) error) (*ContactsPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, _ *ContactsPage) error {
		tr, err := s.repo.GetTranslation(ctx, tx, lang)
		if errors.Is(err, sql.ErrNoRows) {
			return translation.ErrNotFound
		}
		if err != nil {
			return err
		}
		return fn(ctx, tx, tr)
	})
}

// logTranslationEvent writes an event of the page (subject contacts_page,
// ID 1) on its translation entity.
func (s *Service) logTranslationEvent(ctx context.Context, q database.Querier, actorID int, action audit.Action, lang translation.Language, changed []string) error {
	metadata := audit.Metadata{"language": string(lang)}
	if changed != nil {
		metadata["changed_fields"] = changed
	}
	return s.logEvent(ctx, q, actorID, action, audit.Translation, metadata)
}

// applyTranslation validates in against the locked page and returns the
// translation to store, reporting all field errors at once. A draft may be
// incomplete; a published translation must stay publishable.
func applyTranslation(page *ContactsPage, current *Translation, in TranslationInput) (*Translation, error) {
	next := *current
	next.SourceHash = sourceHash(page)
	errs := []domain.ValidationError{}
	add := func(field, message string) {
		errs = append(errs, domain.ValidationError{Field: field, Message: message})
	}

	if in.OfficeNote == nil {
		add("office_note", fieldRequiredMessage)
	} else {
		next.OfficeNote = prepareNote(*in.OfficeNote, add)
	}
	if in.DirectionsHTML == nil {
		add("directions_html", fieldRequiredMessage)
	} else {
		next.DirectionsHTML = prepareHTML("directions_html", *in.DirectionsHTML, add)
	}
	if in.OutreachHTML == nil {
		add("outreach_html", fieldRequiredMessage)
	} else {
		next.OutreachHTML = prepareHTML("outreach_html", *in.OutreachHTML, add)
	}

	if len(errs) > 0 {
		return nil, &ValidationError{Errors: errs}
	}
	if current.PublishedAt != nil {
		if err := publishable(&next); err != nil {
			return nil, err
		}
	}
	return &next, nil
}

// publishable reports why a translation cannot be public: it has no text at
// all, or a field still contains the working text marker. Some texts may be
// missing, the website leaves them out.
func publishable(tr *Translation) error {
	if tr.OfficeNote == "" && tr.DirectionsHTML == "" && tr.OutreachHTML == "" {
		return errNoText
	}
	errs := []domain.ValidationError{}
	check := func(field, text string) {
		if translation.HasWorkingDraftMarker(text) {
			errs = append(errs, domain.ValidationError{Field: field, Message: translation.MsgWorkingText})
		}
	}
	check("office_note", tr.OfficeNote)
	check("directions_html", richtext.PlainText(tr.DirectionsHTML))
	check("outreach_html", richtext.PlainText(tr.OutreachHTML))
	if len(errs) > 0 {
		return &ValidationError{Errors: errs}
	}
	return nil
}

// changedTranslationFields lists the names (never the values) of changed
// fields. source_hash is listed when the Czech original has changed since the
// last save, and always for a new translation.
func changedTranslationFields(before, after *Translation) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("office_note", before.OfficeNote != after.OfficeNote)
	add("directions_html", before.DirectionsHTML != after.DirectionsHTML)
	add("outreach_html", before.OutreachHTML != after.OutreachHTML)
	add("source_hash", before.SourceHash != after.SourceHash)
	return fields
}
