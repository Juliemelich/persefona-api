package support

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func (s *Service) ListProjects(ctx context.Context) ([]*Project, error) {
	return s.repo.ListProjects(ctx, s.q)
}

func (s *Service) GetProject(ctx context.Context, id int) (*Project, error) {
	p, err := s.repo.GetProject(ctx, s.q, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectNotFound
	}
	return p, err
}

// CreateProject stores a project and logs project_created. in must come
// from ParseProjectRequest with create set.
func (s *Service) CreateProject(ctx context.Context, actorID int, in ProjectInput) (*Project, error) {
	p := &Project{Title: *in.Title, Perex: *in.Perex, StartsOn: *in.StartsOn, EndsOn: in.EndsOn, FunderID: in.FunderID}
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Project, error) {
		if err := s.requireFunder(ctx, tx, p.FunderID); err != nil {
			return nil, err
		}
		id, err := s.repo.CreateProject(ctx, tx, actorID, p)
		if err != nil {
			return nil, err
		}
		if err := s.logProject(ctx, tx, actorID, id, audit.ProjectCreated, nil); err != nil {
			return nil, err
		}
		return s.repo.GetProject(ctx, tx, id)
	})
}

// UpdateProject changes the sent fields under a row lock and logs
// project_updated with the names of the changed fields; a change of nothing
// logs nothing. The period is checked against the stored dates. A project of a
// published year must not contain a working text marker, nor get a funder
// with one.
func (s *Service) UpdateProject(ctx context.Context, actorID, id int, in ProjectInput) (*Project, error) {
	return inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Project, error) {
		current, err := s.lockProject(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		next := *current
		changed := []string{}
		if in.Title != nil && *in.Title != current.Title {
			next.Title = *in.Title
			changed = append(changed, "title")
		}
		if in.Perex != nil && *in.Perex != current.Perex {
			next.Perex = *in.Perex
			changed = append(changed, "perex")
		}
		if in.StartsOn != nil && !in.StartsOn.Equal(current.StartsOn) {
			next.StartsOn = *in.StartsOn
			changed = append(changed, "starts_on")
		}
		if in.EndsOnSet && !equalDates(in.EndsOn, current.EndsOn) {
			next.EndsOn = in.EndsOn
			changed = append(changed, "ends_on")
		}
		if in.FunderIDSet && !equalInts(in.FunderID, current.FunderID) {
			next.FunderID = in.FunderID
			changed = append(changed, "funder_id")
		}
		if next.EndsOn != nil && next.EndsOn.Before(next.StartsOn) {
			return nil, fieldError("ends_on", msgPeriod)
		}
		if len(changed) == 0 {
			return current, nil
		}
		if in.FunderIDSet {
			if err := s.requireFunder(ctx, tx, next.FunderID); err != nil {
				return nil, err
			}
		}
		if err := s.checkPublicProject(ctx, tx, &next); err != nil {
			return nil, err
		}
		if err := s.repo.UpdateProject(ctx, tx, &next); err != nil {
			return nil, err
		}
		if err := s.logProject(ctx, tx, actorID, id, audit.ProjectUpdated, audit.Metadata{"changed_fields": changed}); err != nil {
			return nil, err
		}
		return s.repo.GetProject(ctx, tx, id)
	})
}

// checkPublicProject refuses a working text marker in a project that is on
// the website.
func (s *Service) checkPublicProject(ctx context.Context, tx *sql.Tx, p *Project) error {
	public, err := s.repo.ProjectIsPublic(ctx, tx, p.ID)
	if err != nil || !public {
		return err
	}
	l := &errorList{}
	l.checkWorkingText("title", p.Title)
	l.checkWorkingText("perex", p.Perex)
	if p.FunderID != nil {
		f, err := s.repo.GetFunder(ctx, tx, *p.FunderID)
		if err != nil {
			return err
		}
		if translation.HasWorkingMarker(f.Name) || translation.HasWorkingMarker(deref(f.LogoAlt)) {
			l.add("funder_id", translation.MsgWorkingText)
		}
	}
	return l.err()
}

// DeleteProject soft-deletes a project and, in the same transaction, removes
// it from every support year; project_deleted carries the years it was
// removed from.
func (s *Service) DeleteProject(ctx context.Context, actorID, id int) error {
	return s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.lockProject(ctx, tx, id); err != nil {
			return err
		}
		years, err := s.repo.RemoveProjectFromYears(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.repo.SoftDeleteProject(ctx, tx, id); err != nil {
			return err
		}
		return s.logProject(ctx, tx, actorID, id, audit.ProjectDeleted, audit.Metadata{"removed_from_years": years})
	})
}

func (s *Service) lockProject(ctx context.Context, tx *sql.Tx, id int) (*Project, error) {
	p, err := s.repo.LockProject(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProjectNotFound
	}
	return p, err
}

// requireFunder checks that a set funder exists and is not deleted, and
// keeps it from being deleted until the transaction ends.
func (s *Service) requireFunder(ctx context.Context, tx *sql.Tx, funderID *int) error {
	if funderID == nil {
		return nil
	}
	ok, err := s.repo.ShareLockFunder(ctx, tx, *funderID)
	if err != nil {
		return err
	}
	if !ok {
		return fieldError("funder_id", msgFunderNotFound)
	}
	return nil
}

func (s *Service) logProject(ctx context.Context, q database.Querier, actorID, projectID int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectProject,
		SubjectID:   &projectID,
		Action:      action,
		Entity:      audit.Project,
		EntityID:    &projectID,
		Metadata:    metadata,
	})
	return err
}
