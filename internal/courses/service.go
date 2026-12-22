package courses

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

const (
	// maxSlugAttempts bounds how often a write is retried after a concurrent
	// transaction claimed the slug it picked.
	maxSlugAttempts = 5

	pqUniqueViolation = "23505"
	slugUniqueIndex   = "uq_courses_slug"
)

// Service serves the public course catalogue and the staff course
// management. Every mutation writes its audit event in the same transaction.
type Service struct {
	db       *sql.DB
	repo     *Repository
	auditSvc audit.Logger
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{db: db, repo: NewRepository(db), auditSvc: auditSvc}
}

// ListPublished returns published, non-deleted courses ordered by position
// and id. It never returns a nil slice.
func (s *Service) ListPublished(ctx context.Context, limit, offset int) ([]*CourseMinimal, error) {
	return s.repo.ListPublished(ctx, s.db, limit, offset)
}

// GetPublishedBySlug returns ErrCourseNotFound for missing, draft and deleted
// courses alike.
func (s *Service) GetPublishedBySlug(ctx context.Context, slug string) (*Course, error) {
	c, err := s.repo.GetPublishedBySlug(ctx, s.db, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCourseNotFound
	}
	return c, err
}

// List returns non-deleted courses for staff in public order.
func (s *Service) List(ctx context.Context, f ListFilters) ([]*AdminCourse, error) {
	return s.repo.List(ctx, s.db, f)
}

// GetByID returns ErrCourseNotFound for missing and soft-deleted courses.
func (s *Service) GetByID(ctx context.Context, id int) (*AdminCourse, error) {
	c, err := s.repo.GetByID(ctx, s.db, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCourseNotFound
	}
	return c, err
}

// Create stores a new draft at the end of the order and logs course_created
// in the same transaction.
func (s *Service) Create(ctx context.Context, actorID int, in Input) (*AdminCourse, error) {
	c, err := prepareContent(in)
	if err != nil {
		return nil, err
	}

	return s.withSlugRetry(ctx, func(ctx context.Context, tx *sql.Tx) (*AdminCourse, error) {
		slug, err := s.allocateSlug(ctx, tx, c.Title, 0)
		if err != nil {
			return nil, err
		}
		id, err := s.repo.Create(ctx, tx, actorID, slug, c)
		if err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.CourseCreated, nil); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Update replaces the content of a draft or published course under a row
// lock. A published course must keep everything publishing requires. The
// slug follows the title only until the first publication; the position is
// kept.
func (s *Service) Update(ctx context.Context, actorID, id int, in Input) (*AdminCourse, error) {
	c, err := prepareContent(in)
	if err != nil {
		return nil, err
	}

	return s.withSlugRetry(ctx, func(ctx context.Context, tx *sql.Tx) (*AdminCourse, error) {
		current, err := s.lockCourse(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if current.PublishedAt != nil {
			if err := validateForPublish(c.asCourse()); err != nil {
				return nil, err
			}
		}

		slug := current.Slug
		if c.Title != current.Title && current.FirstPublishedAt == nil {
			if slug, err = s.allocateSlug(ctx, tx, c.Title, id); err != nil {
				return nil, err
			}
		}

		if err := s.repo.Update(ctx, tx, id, slug, c); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.CourseUpdated, audit.Metadata{
			"changed_fields": changedFields(current, c),
			"slug_changed":   slug != current.Slug,
		}); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Publish validates the displayed texts of a draft and publishes it now.
func (s *Service) Publish(ctx context.Context, actorID, id int) (*AdminCourse, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AdminCourse, error) {
		c, err := s.lockCourse(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if c.PublishedAt != nil {
			return nil, ErrAlreadyPublished
		}
		if err := validateForPublish(&c.Course); err != nil {
			return nil, err
		}

		if err := s.repo.Publish(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.CoursePublished, audit.Metadata{
			"first_publication": c.FirstPublishedAt == nil,
		}); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Unpublish turns a published course back into a draft. first_published_at
// and the slug are kept.
func (s *Service) Unpublish(ctx context.Context, actorID, id int) (*AdminCourse, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AdminCourse, error) {
		c, err := s.lockCourse(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if c.PublishedAt == nil {
			return nil, ErrNotPublished
		}

		if err := s.repo.Unpublish(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.CourseUnpublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Delete soft-deletes a draft or published course. Its slug stays reserved.
func (s *Service) Delete(ctx context.Context, actorID, id int) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		c, err := s.lockCourse(ctx, tx, id)
		if err != nil {
			return err
		}

		if err := s.repo.SoftDelete(ctx, tx, id); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.CourseDeleted, audit.Metadata{
			"was_published": c.PublishedAt != nil,
		})
	})
}

// Reorder sets the public order to rawIDs, which must list every non-deleted
// course exactly once. A malformed list or an ID of a course that never
// existed is a validation error on ids; a list that is well formed but misses
// a course or names a deleted one is ErrOrderChanged. One courses_reordered
// event is logged in the same transaction. It returns the non-deleted
// courses in the new order.
func (s *Service) Reorder(ctx context.Context, actorID int, rawIDs []string) ([]*AdminCourse, error) {
	ids, err := parseOrder(rawIDs)
	if err != nil {
		return nil, err
	}

	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) ([]*AdminCourse, error) {
		state, err := s.repo.LockOrder(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		changed := len(ids) != len(state.current)
		for _, id := range ids {
			if _, ok := state.current[id]; ok {
				continue
			}
			if _, ok := state.deleted[id]; !ok {
				return nil, &ValidationError{Errors: []domain.ValidationError{{Field: "ids", Message: orderMessage}}}
			}
			changed = true
		}
		if changed {
			return nil, ErrOrderChanged
		}

		if err := s.repo.SetOrder(ctx, tx, ids); err != nil {
			return nil, err
		}
		if _, err := s.auditSvc.LogEvent(ctx, tx, audit.AuditLog{
			ActorType:   domain.ActorTypeStaff,
			ActorID:     &actorID,
			SubjectType: audit.SubjectCourse,
			Action:      audit.CoursesReordered,
			Entity:      audit.Course,
			Metadata:    audit.Metadata{"count": len(ids), "ids": ids},
		}); err != nil {
			return nil, err
		}
		return s.repo.List(ctx, tx, ListFilters{Limit: len(ids)})
	})
}

func (s *Service) lockCourse(ctx context.Context, tx *sql.Tx, id int) (*AdminCourse, error) {
	c, err := s.repo.GetByIDForUpdate(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCourseNotFound
	}
	return c, err
}

// allocateSlug picks the first free slug for title among all courses,
// including soft-deleted ones. A concurrent transaction may still claim the
// same slug before commit; uq_courses_slug then rejects the write and
// withSlugRetry starts over.
func (s *Service) allocateSlug(ctx context.Context, tx *sql.Tx, title string, excludeID int) (string, error) {
	base := baseSlug(title)
	taken, err := s.repo.TakenSlugs(ctx, tx, base, excludeID)
	if err != nil {
		return "", err
	}
	return nextFreeSlug(base, taken), nil
}

// withSlugRetry runs fn in a transaction, retrying the whole transaction
// only when uq_courses_slug reports a concurrent conflict. A unique
// violation aborts a PostgreSQL transaction, so it cannot be retried in
// place.
func (s *Service) withSlugRetry(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) (*AdminCourse, error)) (*AdminCourse, error) {
	for attempt := 1; ; attempt++ {
		c, err := database.InTxResult(ctx, s.db, fn)
		if !isSlugConflict(err) {
			return c, err
		}
		if attempt == maxSlugAttempts {
			slog.With("service", "courses").With("error", err).Error("slug allocation kept conflicting")
			return nil, ErrSlugConflict
		}
	}
}

func isSlugConflict(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation && pqErr.Constraint == slugUniqueIndex
}

func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID, courseID int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectCourse,
		SubjectID:   &courseID,
		Action:      action,
		Entity:      audit.Course,
		EntityID:    &courseID,
		Metadata:    metadata,
	})
	return err
}
