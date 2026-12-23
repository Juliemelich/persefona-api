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
type AboutPage struct {
	TextHTML  string
	StatsYear *int
	Stats     []Stat
	PhotoKey  *string
	PhotoAlt  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Patch holds the fields sent in one PATCH. A nil pointer means "not sent";
// StatsYearSet distinguishes a sent null (clear the year) from an omitted
// stats_year.
type Patch struct {
	TextHTML     *string
	StatsYearSet bool
	StatsYear    *int
	Stats        *[]Stat
	PhotoAlt     *string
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
