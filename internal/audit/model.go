// Package audit is the activity log. Every Action, Entity and SubjectType
// constant lives in this file, and each event is written with Service.LogEvent
// in the same transaction as the business change it describes.
package audit

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

var ErrInvalidAuditLog = errors.New("invalid audit log")

// scanEnum copies a text database value into the unexported name of a
// string-backed enum, shared by the Scan implementations below.
func scanEnum(name *string, value any) error {
	if value == nil {
		*name = ""
		return nil
	}
	switch v := value.(type) {
	case string:
		*name = v
	case []byte:
		*name = string(v)
	default:
		return fmt.Errorf("unsupported type for enum: %T", value)
	}
	return nil
}

type Action struct{ name string }

func (a Action) String() string { return a.name }

// Value implements the driver.Valuer interface so the enum can be stored as text.
func (a Action) Value() (driver.Value, error) { return a.name, nil }

// Scan implements the sql.Scanner interface so the enum can be read from text.
func (a *Action) Scan(value any) error { return scanEnum(&a.name, value) }

var (
	ArticleCreated     = Action{"article_created"}
	ArticleUpdated     = Action{"article_updated"}
	ArticlePublished   = Action{"article_published"}
	ArticleUnpublished = Action{"article_unpublished"}
	ArticleDeleted     = Action{"article_deleted"}
	// ArticleCoverUploaded and ArticleCoverRemoved record cover image
	// changes; their metadata never contains storage keys.
	ArticleCoverUploaded = Action{"article_cover_uploaded"}
	ArticleCoverRemoved  = Action{"article_cover_removed"}
	// Course events record staff changes to a course. Their metadata carries
	// only field names and flags, never course text.
	CourseCreated     = Action{"course_created"}
	CourseUpdated     = Action{"course_updated"}
	CoursePublished   = Action{"course_published"}
	CourseUnpublished = Action{"course_unpublished"}
	CourseDeleted     = Action{"course_deleted"}
	// CoursesReordered records one change of the public course order. It has
	// no subject or entity ID; metadata holds the course count and the
	// numeric course IDs in their new order.
	CoursesReordered = Action{"courses_reordered"}
	// About page events record staff changes to the "Kdo jsme" page (subject
	// about_page, subject ID 1). about_page_updated carries only the names of
	// changed fields; the photo events touch the image entity, which has no
	// table and so no entity ID, and carry only flags.
	AboutPageUpdated       = Action{"about_page_updated"}
	AboutPagePhotoUploaded = Action{"about_page_photo_uploaded"}
	AboutPagePhotoRemoved  = Action{"about_page_photo_removed"}
	// Annual report events record staff changes to an annual report
	// (subject and entity annual_report). Metadata carries only the year,
	// names of changed fields, flags and the file size, never file names or
	// storage keys.
	AnnualReportCreated      = Action{"annual_report_created"}
	AnnualReportUpdated      = Action{"annual_report_updated"}
	AnnualReportFileUploaded = Action{"annual_report_file_uploaded"}
	AnnualReportPublished    = Action{"annual_report_published"}
	AnnualReportUnpublished  = Action{"annual_report_unpublished"}
	AnnualReportDeleted      = Action{"annual_report_deleted"}
	// StaffBootstrapped records the system creating the first staff account
	// via `api bootstrap-admin`; it carries only the numeric staff ID.
	StaffBootstrapped = Action{"staff_bootstrapped"}
	// StaffEmailChanged and StaffPasswordChanged record a staff member
	// changing their own profile. They carry only numeric IDs: never the old
	// or new email, a password, hash or token.
	StaffEmailChanged    = Action{"staff_email_changed"}
	StaffPasswordChanged = Action{"staff_password_changed"}
)

type Entity struct{ name string }

func (e Entity) String() string { return e.name }

// Value implements the driver.Valuer interface so the enum can be stored as text.
func (e Entity) Value() (driver.Value, error) { return e.name, nil }

// Scan implements the sql.Scanner interface so the enum can be read from text.
func (e *Entity) Scan(value any) error { return scanEnum(&e.name, value) }

var (
	Staff     = Entity{"staff"}
	Article   = Entity{"article"}
	Course    = Entity{"course"}
	AboutPage = Entity{"about_page"}
	// Image is a stored image of a page. Images have no table of their own,
	// so events on them carry no entity ID.
	Image        = Entity{"image"}
	AnnualReport = Entity{"annual_report"}
)

type SubjectType struct{ name string }

func (s SubjectType) String() string { return s.name }

// Value implements the driver.Valuer interface so the enum can be stored as text.
func (s SubjectType) Value() (driver.Value, error) { return s.name, nil }

// Scan implements the sql.Scanner interface so the enum can be read from text.
func (s *SubjectType) Scan(value any) error { return scanEnum(&s.name, value) }

var (
	SubjectStaff        = SubjectType{"staff"}
	SubjectArticle      = SubjectType{"article"}
	SubjectCourse       = SubjectType{"course"}
	SubjectAboutPage    = SubjectType{"about_page"}
	SubjectAnnualReport = SubjectType{"annual_report"}
)

// Metadata is free-form context attached to an audit event. It must never
// carry secrets; LogEvent implementations run it through SanitizeMetadata.
type Metadata map[string]any

// Value implements the driver.Valuer interface; nil is stored as {} to match
// the NOT NULL DEFAULT '{}' column.
func (m Metadata) Value() (driver.Value, error) {
	if m == nil {
		return json.Marshal(map[string]any{})
	}
	return json.Marshal(m)
}

// Scan implements the sql.Scanner interface for the JSONB metadata column.
func (m *Metadata) Scan(value any) error {
	var b []byte
	switch v := value.(type) {
	case nil:
		*m = Metadata{}
		return nil
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return fmt.Errorf("unsupported type for Metadata: %T", value)
	}
	return json.Unmarshal(b, m)
}

type AuditLog struct {
	ID          int64
	ActorType   domain.ActorType
	ActorID     *int
	SubjectType SubjectType
	SubjectID   *int

	Action   Action
	Entity   Entity
	EntityID *int
	Metadata Metadata

	CreatedAt time.Time
}

// Validate enforces the fields every audit event must set: who acted, the
// subject the event belongs to, what happened and which entity it touched.
func (a *AuditLog) Validate() error {
	switch {
	case a.ActorType.String() == "":
		return fmt.Errorf("%w: actor type is required", ErrInvalidAuditLog)
	case a.ActorType != domain.ActorTypeSystem && a.ActorID == nil:
		return fmt.Errorf("%w: actor ID is required for %s actors", ErrInvalidAuditLog, a.ActorType)
	case a.SubjectType.String() == "":
		return fmt.Errorf("%w: subject type is required", ErrInvalidAuditLog)
	case a.Action.String() == "":
		return fmt.Errorf("%w: action is required", ErrInvalidAuditLog)
	case a.Entity.String() == "":
		return fmt.Errorf("%w: entity is required", ErrInvalidAuditLog)
	}
	return nil
}

// RedactedValue replaces secret-looking metadata values.
const RedactedValue = "[REDACTED]"

var secretKeyFragments = []string{
	"password",
	"secret",
	"token",
	"authorization",
	"cookie",
	"hash",
	"api_key",
	"apikey",
}

func isSecretKey(key string) bool {
	k := strings.ToLower(key)
	for _, fragment := range secretKeyFragments {
		if strings.Contains(k, fragment) {
			return true
		}
	}
	return false
}

// SanitizeMetadata returns a copy of m with values under secret-looking keys
// replaced by RedactedValue, recursing into nested maps.
func SanitizeMetadata(m Metadata) Metadata {
	if m == nil {
		return nil
	}
	return Metadata(sanitizeMap(m))
}

func sanitizeMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if isSecretKey(k) {
			out[k] = RedactedValue
			continue
		}
		switch nested := v.(type) {
		case Metadata:
			out[k] = sanitizeMap(nested)
		case map[string]any:
			out[k] = sanitizeMap(nested)
		default:
			out[k] = v
		}
	}
	return out
}
