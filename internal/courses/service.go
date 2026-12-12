package courses

import (
	"context"
	"database/sql"
	"errors"
)

// Service serves the public, read-only course catalogue.
type Service struct {
	db   *sql.DB
	repo *Repository
}

func NewService(db *sql.DB) *Service {
	return &Service{db: db, repo: NewRepository(db)}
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
