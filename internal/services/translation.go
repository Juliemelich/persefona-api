package services

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// SourceHash covers the Czech texts to translate. The tags are sorted, so
// changing their order does not make a translation outdated; the group and
// the position are not translated at all.
func SourceHash(c Content) string {
	tags := slices.Sorted(slices.Values(c.Tags))
	return translation.SourceHash(append([]string{c.Title, c.Eyebrow, c.Description, c.DetailHTML}, tags...)...)
}

// ListPublic returns the published services of both groups in lang. Czech is
// never served in place of a translation: a service without a published one
// is left out.
func (s *Service) ListPublic(ctx context.Context, lang translation.Language) ([]*HelpService, error) {
	list, err := s.repo.ListPublished(ctx, s.db)
	if err != nil || lang == translation.Czech {
		return list, err
	}
	if err := s.repo.LoadTranslations(ctx, s.db, list); err != nil {
		return nil, err
	}
	out := []*HelpService{}
	for _, service := range list {
		if tr := service.Translations[lang]; tr != nil && tr.PublishedAt != nil {
			out = append(out, localize(service, tr))
		}
	}
	return out, nil
}

// localize returns the service with the texts of tr. An optional part that is
// empty in Czech is empty in every language, so removing it from the Czech
// service removes it everywhere at once. An outdated translation stays.
func localize(service *HelpService, tr *Translation) *HelpService {
	out := *service
	out.Content = tr.Content
	if service.Eyebrow == "" {
		out.Eyebrow = ""
	}
	if len(service.Tags) == 0 {
		out.Tags = []string{}
	}
	if service.DetailHTML == "" {
		out.DetailHTML = ""
	}
	return &out
}

// UpdateTranslation stores the whole translation, creating a draft when there
// is none. Saving also confirms that the translation matches the Czech texts
// of this moment; when only that changed, changed_fields is ["source_hash"].
// A published translation must stay publishable. Saving what is already
// stored writes and logs nothing.
func (s *Service) UpdateTranslation(ctx context.Context, actorID, id int, lang translation.Language, in TranslationInput) (*HelpService, error) {
	content, err := in.content()
	if err != nil {
		return nil, err
	}
	return s.inServiceTx(ctx, id, func(ctx context.Context, tx *sql.Tx, service *HelpService) error {
		current, err := s.repo.GetTranslation(ctx, tx, id, lang)
		if errors.Is(err, sql.ErrNoRows) {
			current = &Translation{Language: lang}
		} else if err != nil {
			return err
		}
		if current.PublishedAt != nil {
			if err := publishable(content, translation.HasWorkingDraftMarker); err != nil {
				return err
			}
		}
		next := &Translation{Language: lang, Content: content, SourceHash: SourceHash(service.Content)}
		changed := changedFields(current.Content, next.Content)
		if current.SourceHash != next.SourceHash {
			changed = append(changed, "source_hash")
		}
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.UpsertTranslation(ctx, tx, id, next); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, id, audit.TranslationUpdated, lang, changed)
	})
}

// PublishTranslation makes a complete translation without the working text
// marker public. The website shows it only while the Czech service is
// published too.
func (s *Service) PublishTranslation(ctx context.Context, actorID, id int, lang translation.Language) (*HelpService, error) {
	return s.inTranslationTx(ctx, id, lang, func(ctx context.Context, tx *sql.Tx, tr *Translation) error {
		if tr.PublishedAt != nil {
			return translation.ErrAlreadyPublished
		}
		if err := publishable(tr.Content, translation.HasWorkingDraftMarker); err != nil {
			return err
		}
		if err := s.repo.SetTranslationPublished(ctx, tx, id, lang, true); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, id, audit.TranslationPublished, lang, nil)
	})
}

// UnpublishTranslation turns a published translation back into a draft.
func (s *Service) UnpublishTranslation(ctx context.Context, actorID, id int, lang translation.Language) (*HelpService, error) {
	return s.inTranslationTx(ctx, id, lang, func(ctx context.Context, tx *sql.Tx, tr *Translation) error {
		if tr.PublishedAt == nil {
			return translation.ErrNotPublished
		}
		if err := s.repo.SetTranslationPublished(ctx, tx, id, lang, false); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, id, audit.TranslationUnpublished, lang, nil)
	})
}

// DeleteTranslation removes a draft or published translation for good. The
// Czech service is not affected.
func (s *Service) DeleteTranslation(ctx context.Context, actorID, id int, lang translation.Language) (*HelpService, error) {
	return s.inTranslationTx(ctx, id, lang, func(ctx context.Context, tx *sql.Tx, _ *Translation) error {
		if err := s.repo.DeleteTranslation(ctx, tx, id, lang); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, id, audit.TranslationDeleted, lang, nil)
	})
}

// inTranslationTx is inServiceTx for changes of a translation that must
// exist.
func (s *Service) inTranslationTx(ctx context.Context, id int, lang translation.Language, fn func(ctx context.Context, tx *sql.Tx, tr *Translation) error) (*HelpService, error) {
	return s.inServiceTx(ctx, id, func(ctx context.Context, tx *sql.Tx, _ *HelpService) error {
		tr, err := s.repo.GetTranslation(ctx, tx, id, lang)
		if errors.Is(err, sql.ErrNoRows) {
			return translation.ErrNotFound
		}
		if err != nil {
			return err
		}
		return fn(ctx, tx, tr)
	})
}

func (s *Service) logTranslationEvent(ctx context.Context, tx *sql.Tx, actorID, id int, action audit.Action, lang translation.Language, changed []string) error {
	metadata := audit.Metadata{"language": string(lang)}
	if changed != nil {
		metadata["changed_fields"] = changed
	}
	return s.logEvent(ctx, tx, actorID, id, action, audit.Translation, metadata)
}

// content validates the texts, reporting missing fields and invalid values at
// once.
func (in TranslationInput) content() (Content, error) {
	var errs fieldErrors
	text := func(field string, value *string) string {
		if value == nil {
			errs.add(field, fieldRequiredMessage)
			return ""
		}
		return *value
	}
	c := Content{
		Title:       text("title", in.Title),
		Eyebrow:     text("eyebrow", in.Eyebrow),
		Description: text("description", in.Description),
		DetailHTML:  text("detail_html", in.DetailHTML),
	}
	if in.Tags == nil {
		errs.add("tags", fieldRequiredMessage)
	} else {
		c.Tags = *in.Tags
	}
	out := prepareContent(c, &errs)
	return out, errs.err()
}
