package support

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Now returns the current time used for the year limit of support years.
func (s *Service) Now() time.Time {
	return s.now()
}

// ListPublishedYears returns the public years: published, non-deleted years
// with at least one non-deleted project, newest first.
func (s *Service) ListPublishedYears(ctx context.Context) ([]*SupportYear, error) {
	return s.repo.ListPublishedYears(ctx, s.q)
}

func (s *Service) ListYears(ctx context.Context) ([]*SupportYear, error) {
	return s.repo.ListYears(ctx, s.q)
}

func (s *Service) GetYear(ctx context.Context, id int) (*SupportYear, error) {
	y, err := s.repo.GetYear(ctx, s.q, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSupportYearNotFound
	}
	return y, err
}

// CreateYear stores a draft year without projects and logs
// support_year_created with {year}. in must come from ParseYearRequest with
// create set.
func (s *Service) CreateYear(ctx context.Context, actorID int, in YearInput) (*SupportYear, error) {
	intro := ""
	if in.Intro != nil {
		intro = *in.Intro
	}
	y, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*SupportYear, error) {
		if err := s.requireFreeYear(ctx, tx, *in.Year, 0); err != nil {
			return nil, err
		}
		id, err := s.repo.CreateYear(ctx, tx, *in.Year, intro)
		if err != nil {
			return nil, err
		}
		if err := s.logYear(ctx, tx, actorID, id, audit.SupportYearCreated, audit.Metadata{"year": *in.Year}); err != nil {
			return nil, err
		}
		return s.repo.GetYear(ctx, tx, id)
	})
	return y, mapUniqueConflict(err)
}

// UpdateYear changes the sent fields under a row lock and logs
// support_year_updated with the names of the changed fields; a change of
// nothing logs nothing. The intro of a published year must not contain a
// working text marker.
func (s *Service) UpdateYear(ctx context.Context, actorID, id int, in YearInput) (*SupportYear, error) {
	y, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*SupportYear, error) {
		current, err := s.lockYear(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		year, intro := current.Year, current.Intro
		changed := []string{}
		if in.Year != nil && *in.Year != current.Year {
			if err := s.requireFreeYear(ctx, tx, *in.Year, id); err != nil {
				return nil, err
			}
			year = *in.Year
			changed = append(changed, "year")
		}
		if in.Intro != nil && *in.Intro != current.Intro {
			intro = *in.Intro
			changed = append(changed, "intro")
			if current.PublishedAt != nil {
				l := &errorList{}
				l.checkWorkingText("intro", intro)
				if err := l.err(); err != nil {
					return nil, err
				}
			}
		}
		if len(changed) == 0 {
			return current, nil
		}
		if err := s.repo.UpdateYear(ctx, tx, id, year, intro); err != nil {
			return nil, err
		}
		if err := s.logYear(ctx, tx, actorID, id, audit.SupportYearUpdated, audit.Metadata{"changed_fields": changed}); err != nil {
			return nil, err
		}
		return s.repo.GetYear(ctx, tx, id)
	})
	return y, mapUniqueConflict(err)
}

// SetYearProjects makes ids the projects of the year in this order, under a
// lock of the year and share locks of the projects, and logs
// support_year_projects_changed with {added, removed, reordered, ids}. An
// unchanged list logs nothing. A project with a working text marker cannot be
// added to a published year. ids must come from ParseProjectIDs.
func (s *Service) SetYearProjects(ctx context.Context, actorID, id int, ids []int) (*SupportYear, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*SupportYear, error) {
		current, err := s.lockYear(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		found, err := s.repo.ShareLockProjects(ctx, tx, ids)
		if err != nil {
			return nil, err
		}
		l := &errorList{}
		for i, pid := range ids {
			if !found[pid] {
				l.add(fmt.Sprintf("project_ids[%d]", i), msgProjectNotFound)
			}
		}
		if err := l.err(); err != nil {
			return nil, err
		}

		before := make([]int, 0, len(current.Projects))
		for _, p := range current.Projects {
			before = append(before, p.ID)
		}
		change := diffProjects(before, ids)
		if !change.any() {
			return current, nil
		}
		if err := s.repo.SetYearProjects(ctx, tx, id, ids); err != nil {
			return nil, err
		}
		if err := s.logYear(ctx, tx, actorID, id, audit.SupportYearProjectsChanged, audit.Metadata{
			"added":     change.added,
			"removed":   change.removed,
			"reordered": change.reordered,
			"ids":       ids,
		}); err != nil {
			return nil, err
		}
		if current.PublishedAt != nil {
			if err := s.repo.ShareLockYearTexts(ctx, tx, id); err != nil {
				return nil, err
			}
		}
		next, err := s.repo.GetYear(ctx, tx, id)
		if err != nil || next.PublishedAt == nil {
			return next, err
		}
		for i, p := range next.Projects {
			if slices.Contains(change.added, p.ID) && yearWorkingText(&SupportYear{Projects: []YearProject{p}}) != nil {
				l.add(fmt.Sprintf("project_ids[%d]", i), translation.MsgWorkingText)
			}
		}
		return next, l.err()
	})
}

// PublishYear publishes a draft year that has at least one project and no
// working text marker in any text the website would show with it.
func (s *Service) PublishYear(ctx context.Context, actorID, id int) (*SupportYear, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*SupportYear, error) {
		y, err := s.lockYear(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if y.PublishedAt != nil {
			return nil, ErrAlreadyPublished
		}
		if len(y.Projects) == 0 {
			return nil, fieldError("projects", msgPublishNeedsProject)
		}
		if err := s.repo.ShareLockYearTexts(ctx, tx, id); err != nil {
			return nil, err
		}
		// Read again: a project or funder may have changed before the lock.
		if y, err = s.repo.GetYear(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := yearWorkingText(y); err != nil {
			return nil, err
		}
		if err := s.repo.SetYearPublished(ctx, tx, id, true); err != nil {
			return nil, err
		}
		if err := s.logYear(ctx, tx, actorID, id, audit.SupportYearPublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetYear(ctx, tx, id)
	})
}

// UnpublishYear turns a published year back into a draft.
func (s *Service) UnpublishYear(ctx context.Context, actorID, id int) (*SupportYear, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*SupportYear, error) {
		y, err := s.lockYear(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if y.PublishedAt == nil {
			return nil, ErrNotPublished
		}
		if err := s.repo.SetYearPublished(ctx, tx, id, false); err != nil {
			return nil, err
		}
		if err := s.logYear(ctx, tx, actorID, id, audit.SupportYearUnpublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetYear(ctx, tx, id)
	})
}

// DeleteYear soft-deletes a year; its value becomes free. The projects stay.
func (s *Service) DeleteYear(ctx context.Context, actorID, id int) error {
	return s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		y, err := s.lockYear(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.repo.SoftDeleteYear(ctx, tx, id); err != nil {
			return err
		}
		return s.logYear(ctx, tx, actorID, id, audit.SupportYearDeleted, audit.Metadata{
			"was_published": y.PublishedAt != nil,
		})
	})
}

func (s *Service) lockYear(ctx context.Context, tx *sql.Tx, id int) (*SupportYear, error) {
	y, err := s.repo.LockYear(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSupportYearNotFound
	}
	return y, err
}

func (s *Service) requireFreeYear(ctx context.Context, tx *sql.Tx, year, excludeID int) error {
	taken, err := s.repo.YearTaken(ctx, tx, year, excludeID)
	if err != nil {
		return err
	}
	if taken {
		return fieldError("year", msgYearDuplicate)
	}
	return nil
}

func (s *Service) logYear(ctx context.Context, q database.Querier, actorID, yearID int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectSupportYear,
		SubjectID:   &yearID,
		Action:      action,
		Entity:      audit.SupportYear,
		EntityID:    &yearID,
		Metadata:    metadata,
	})
	return err
}

// projectChange describes a change of the projects of a year.
type projectChange struct {
	added, removed []int
	// reordered reports whether the projects in both lists changed their
	// relative order.
	reordered bool
}

func (c projectChange) any() bool {
	return len(c.added) > 0 || len(c.removed) > 0 || c.reordered
}

func diffProjects(before, after []int) projectChange {
	c := projectChange{added: []int{}, removed: []int{}}
	inBefore := make(map[int]bool, len(before))
	for _, id := range before {
		inBefore[id] = true
	}
	inAfter := make(map[int]bool, len(after))
	for _, id := range after {
		inAfter[id] = true
		if !inBefore[id] {
			c.added = append(c.added, id)
		}
	}
	keptBefore := []int{}
	for _, id := range before {
		if inAfter[id] {
			keptBefore = append(keptBefore, id)
		} else {
			c.removed = append(c.removed, id)
		}
	}
	keptAfter := []int{}
	for _, id := range after {
		if inBefore[id] {
			keptAfter = append(keptAfter, id)
		}
	}
	c.reordered = !slices.Equal(keptBefore, keptAfter)
	return c
}

func equalDates(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func equalInts(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
