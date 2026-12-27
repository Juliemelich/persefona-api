// Package aboutpage serves the "Kdo jsme" page: one always-public row with
// formatted text, figures and a photo (the single-page pattern of
// m2safe-api's aboutpage). Every change writes its audit event in the same
// transaction.
package aboutpage

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// ID is the primary key of the single about_page row and the audit subject
// and entity ID of the page.
const ID = 1

var ErrStorageUnavailable = errors.New("image storage is unavailable")

// Stat is one item of the about_page.stats JSONB array.
type Stat struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// AboutPage is the stored page. PhotoKey is the internal storage base key
// and is never returned to clients. StatsYear may be set without Stats.
// Translations is filled only for staff.
type AboutPage struct {
	TextHTML  string
	StatsYear *int
	Stats     []Stat
	PhotoKey  *string
	PhotoAlt  string
	CreatedAt time.Time
	UpdatedAt time.Time

	Translations map[translation.Language]*Translation
}

// Patch holds the fields sent in one PATCH. A field missing from the body
// stays unchanged (nil pointer). null clears a value only where the model
// allows it: StatsYearSet with a nil StatsYear clears the year. A null
// text_html, stats or photo_alt is listed in Nulls and is a field error.
type Patch struct {
	TextHTML     *string
	StatsYearSet bool
	StatsYear    *int
	Stats        *[]Stat
	PhotoAlt     *string
	Nulls        []string
}

// ValidationError carries field errors rendered as a 400 validation response.
type ValidationError struct {
	Errors []domain.ValidationError
}

func (e *ValidationError) Error() string {
	fields := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		fields = append(fields, fe.Field)
	}
	return "invalid about page: " + strings.Join(fields, ", ")
}
