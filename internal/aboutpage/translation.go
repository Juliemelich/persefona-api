package aboutpage

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	fieldRequiredMessage      = "Field is required."
	unknownSourceLabelMessage = "Unknown figure label."
)

// StatLabel is one item of the about_page_translations.stats_labels JSONB
// array: the translation of the figure with the Czech label SourceLabel.
type StatLabel struct {
	SourceLabel string `json:"source_label"`
	Label       string `json:"label"`
}

// Translation is the stored page in one language. StatsLabels holds only
// translated figures, ordered by SourceLabel, so reordering the Czech
// figures changes nothing here.
type Translation struct {
	Language    translation.Language
	TextHTML    string
	StatsLabels []StatLabel
	PhotoAlt    string
	SourceHash  string
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TranslationInput is the whole translation sent by PUT. A missing or null
// field is nil and a field error, so an incomplete body cannot erase texts.
type TranslationInput struct {
	TextHTML    *string
	StatsLabels *[]StatLabel
	PhotoAlt    *string
}

// sourceHash covers the Czech texts to translate: the text, the labels
// regardless of their order and the alt text. The figures, their year and
// the photo itself are the same in every language.
func sourceHash(p *AboutPage) string {
	labels := make([]string, 0, len(p.Stats))
	for _, s := range p.Stats {
		labels = append(labels, s.Label)
	}
	slices.Sort(labels)
	return translation.SourceHash(append([]string{p.TextHTML, p.PhotoAlt}, labels...)...)
}

// localize returns the public page in the language of tr. Figures without a
// translated label are left out, and so is the photo without a translated
// alt text: Czech text never appears in their place.
func localize(p *AboutPage, tr *Translation) *AboutPage {
	out := *p
	out.TextHTML = tr.TextHTML
	out.PhotoAlt = tr.PhotoAlt
	if tr.PhotoAlt == "" {
		out.PhotoKey = nil
	}
	out.Stats = []Stat{}
	for _, s := range p.Stats {
		i := slices.IndexFunc(tr.StatsLabels, func(l StatLabel) bool { return sameText(l.SourceLabel, s.Label) })
		if i < 0 {
			continue
		}
		value := s.Value
		if tr.Language == translation.English {
			value = translation.EnglishFigure(value)
		}
		out.Stats = append(out.Stats, Stat{Value: value, Label: tr.StatsLabels[i].Label})
	}
	if tr.UpdatedAt.After(out.UpdatedAt) {
		out.UpdatedAt = tr.UpdatedAt
	}
	return &out
}

// GetPublic returns the page in lang. A missing or unpublished translation
// is translation.ErrNotAvailable, never the Czech page.
func (s *Service) GetPublic(ctx context.Context, lang translation.Language) (*AboutPage, error) {
	p, err := s.repo.Get(ctx, s.db)
	if err != nil || lang == translation.Czech {
		return p, err
	}
	tr, err := s.repo.GetTranslation(ctx, s.db, lang)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && tr.PublishedAt == nil) {
		return nil, translation.ErrNotAvailable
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
func (s *Service) UpdateTranslation(ctx context.Context, actorID int, lang translation.Language, in TranslationInput) (*AboutPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, page *AboutPage) error {
		current, err := s.repo.GetTranslation(ctx, tx, lang)
		if errors.Is(err, sql.ErrNoRows) {
			current = &Translation{Language: lang, StatsLabels: []StatLabel{}}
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

// PublishTranslation makes a complete translation without the working text
// marker public. An outdated translation may be published; staff see its
// state.
func (s *Service) PublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
	return s.inTranslationTx(ctx, lang, func(ctx context.Context, tx *sql.Tx, tr *Translation) error {
		if tr.PublishedAt != nil {
			return translation.ErrAlreadyPublished
		}
		if errs := publishErrors(tr.TextHTML, tr.StatsLabels, tr.PhotoAlt); len(errs) > 0 {
			return &ValidationError{Errors: errs}
		}
		if err := s.repo.SetTranslationPublished(ctx, tx, lang, true); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, audit.TranslationPublished, lang, nil)
	})
}

// UnpublishTranslation turns a published translation back into a draft.
func (s *Service) UnpublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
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
func (s *Service) DeleteTranslation(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error) {
	return s.inTranslationTx(ctx, lang, func(ctx context.Context, tx *sql.Tx, _ *Translation) error {
		if err := s.repo.DeleteTranslation(ctx, tx, lang); err != nil {
			return err
		}
		return s.logTranslationEvent(ctx, tx, actorID, audit.TranslationDeleted, lang, nil)
	})
}

// clearTranslatedAlts empties the alt text of every translation after a new
// photo was stored: it described the previous one. Each cleared translation
// is logged as translation_updated.
func (s *Service) clearTranslatedAlts(ctx context.Context, tx *sql.Tx, actorID int) error {
	langs, err := s.repo.ClearTranslatedAlts(ctx, tx)
	if err != nil {
		return err
	}
	for _, lang := range langs {
		if err := s.logTranslationEvent(ctx, tx, actorID, audit.TranslationUpdated, lang, []string{"photo_alt"}); err != nil {
			return err
		}
	}
	return nil
}

// inPageTx runs fn in a transaction that holds the lock of the page row,
// which serializes changes of the page, its photo and its translations, and
// returns the page for staff as fn left it.
func (s *Service) inPageTx(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx, page *AboutPage) error) (*AboutPage, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AboutPage, error) {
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
func (s *Service) inTranslationTx(ctx context.Context, lang translation.Language, fn func(ctx context.Context, tx *sql.Tx, tr *Translation) error) (*AboutPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, _ *AboutPage) error {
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

// logTranslationEvent writes an event of the page (subject about_page, ID 1)
// on its translation entity.
func (s *Service) logTranslationEvent(ctx context.Context, q database.Querier, actorID int, action audit.Action, lang translation.Language, changed []string) error {
	metadata := audit.Metadata{"language": string(lang)}
	if changed != nil {
		metadata["changed_fields"] = changed
	}
	return s.logEvent(ctx, q, actorID, action, audit.Translation, metadata)
}

// applyTranslation validates in against the locked page and returns the
// translation to store, reporting all field errors at once. A draft may be
// incomplete; a published translation must pass publishErrors too.
func applyTranslation(page *AboutPage, current *Translation, in TranslationInput) (*Translation, error) {
	next := *current
	next.SourceHash = sourceHash(page)
	errs := []domain.ValidationError{}
	add := func(field, message string) {
		errs = append(errs, domain.ValidationError{Field: field, Message: message})
	}

	if in.TextHTML == nil {
		add("text_html", fieldRequiredMessage)
	} else {
		text, err := richtext.SanitizeAboutHTML(strings.TrimSpace(*in.TextHTML))
		if err != nil {
			add("text_html", richtext.MsgUnstableHTML)
		}
		next.TextHTML = text
		if !richtext.HasText(next.TextHTML) {
			// An empty editor sends "<p></p>".
			next.TextHTML = ""
		}
		if message := textLengthError(next.TextHTML); message != "" {
			add("text_html", message)
		}
	}

	var labels []StatLabel
	if in.StatsLabels == nil {
		add("stats_labels", fieldRequiredMessage)
	} else {
		labels = prepareStatLabels(page.Stats, *in.StatsLabels, add)
	}

	if in.PhotoAlt == nil {
		add("photo_alt", fieldRequiredMessage)
	} else {
		next.PhotoAlt = strings.TrimSpace(*in.PhotoAlt)
		if utf8.RuneCountInString(next.PhotoAlt) > maxPhotoAltLength {
			add("photo_alt", fmt.Sprintf("Must not exceed %d characters.", maxPhotoAltLength))
		}
	}

	// Checked before blank labels are dropped, so the indexes in the errors
	// are those of the request.
	if len(errs) == 0 && current.PublishedAt != nil {
		errs = publishErrors(next.TextHTML, labels, next.PhotoAlt)
	}
	if len(errs) > 0 {
		return nil, &ValidationError{Errors: errs}
	}

	next.StatsLabels = slices.DeleteFunc(labels, func(l StatLabel) bool { return l.Label == "" })
	slices.SortFunc(next.StatsLabels, func(a, b StatLabel) int { return cmp.Compare(a.SourceLabel, b.SourceLabel) })
	return &next, nil
}

// prepareStatLabels trims and checks the labels. Each must belong to a
// current figure and is stored under the exact Czech label; a blank one
// means the figure is not translated.
func prepareStatLabels(stats []Stat, in []StatLabel, add func(field, message string)) []StatLabel {
	if len(in) > maxStats {
		add("stats_labels", fmt.Sprintf("Must not contain more than %d items.", maxStats))
		return nil
	}
	out := make([]StatLabel, 0, len(in))
	for i, item := range in {
		prefix := fmt.Sprintf("stats_labels[%d]", i)
		source := strings.TrimSpace(item.SourceLabel)
		label := strings.TrimSpace(item.Label)

		figure := slices.IndexFunc(stats, func(s Stat) bool { return sameText(s.Label, source) })
		if figure < 0 {
			add(prefix+".source_label", unknownSourceLabelMessage)
		} else {
			source = stats[figure].Label
			if slices.ContainsFunc(out, func(l StatLabel) bool { return l.SourceLabel == source }) {
				add(prefix+".source_label", duplicateItemMessage)
			}
		}

		switch {
		case label == "":
		case utf8.RuneCountInString(label) > maxStatLabelLength:
			add(prefix+".label", fmt.Sprintf("Must not exceed %d characters.", maxStatLabelLength))
		case slices.ContainsFunc(out, func(l StatLabel) bool { return sameText(l.Label, label) }):
			// The website keys the figures by label.
			add(prefix+".label", duplicateItemMessage)
		}
		out = append(out, StatLabel{SourceLabel: source, Label: label})
	}
	return out
}

// publishErrors reports why a translation cannot be public: it has no text,
// or a field still contains the working text marker. Missing figures and alt
// text do not block it, the website leaves them out.
func publishErrors(textHTML string, labels []StatLabel, photoAlt string) []domain.ValidationError {
	errs := []domain.ValidationError{}
	check := func(field, text string) {
		if translation.HasWorkingDraftMarker(text) {
			errs = append(errs, domain.ValidationError{Field: field, Message: translation.MsgWorkingText})
		}
	}
	if !richtext.HasText(textHTML) {
		errs = append(errs, domain.ValidationError{Field: "text_html", Message: textRequiredMessage})
	}
	check("text_html", richtext.PlainText(textHTML))
	for i, l := range labels {
		check(fmt.Sprintf("stats_labels[%d].label", i), l.Label)
	}
	check("photo_alt", photoAlt)
	return errs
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
	add("text_html", before.TextHTML != after.TextHTML)
	add("stats_labels", !slices.Equal(before.StatsLabels, after.StatsLabels))
	add("photo_alt", before.PhotoAlt != after.PhotoAlt)
	add("source_hash", before.SourceHash != after.SourceHash)
	return fields
}
