package support

import (
	"context"
	"database/sql"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct{}

func NewRepository() *Repository {
	return &Repository{}
}

// ---------------------------------------------------------------- funders

const selectFunder = `
	SELECT f.id, f.name, f.logo_key, f.logo_alt,
		(SELECT count(*) FROM projects p WHERE p.funder_id = f.id AND p.deleted_at IS NULL),
		f.created_at, f.updated_at
	FROM funders f
`

// ListFunders returns every non-deleted funder by name.
func (r *Repository) ListFunders(ctx context.Context, q database.Querier) ([]*Funder, error) {
	rows, err := q.QueryContext(ctx, selectFunder+`WHERE f.deleted_at IS NULL ORDER BY lower(f.name), f.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Funder{}
	for rows.Next() {
		f, err := scanFunder(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// GetFunder returns sql.ErrNoRows for missing and soft-deleted funders.
func (r *Repository) GetFunder(ctx context.Context, q database.Querier, id int) (*Funder, error) {
	return scanFunder(q.QueryRowContext(ctx, selectFunder+`WHERE f.id = $1 AND f.deleted_at IS NULL`, id))
}

// LockFunder locks the non-deleted funder row until the transaction ends.
func (r *Repository) LockFunder(ctx context.Context, tx *sql.Tx, id int) (*Funder, error) {
	return scanFunder(tx.QueryRowContext(ctx, selectFunder+`WHERE f.id = $1 AND f.deleted_at IS NULL FOR UPDATE OF f`, id))
}

// ShareLockFunder reports whether a non-deleted funder exists and keeps it
// from being deleted until the transaction ends.
func (r *Repository) ShareLockFunder(ctx context.Context, tx *sql.Tx, id int) (bool, error) {
	var found int
	err := tx.QueryRowContext(ctx, `SELECT id FROM funders WHERE id = $1 AND deleted_at IS NULL FOR SHARE`, id).Scan(&found)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// CountFunderProjects counts the non-deleted projects of a funder. Run it
// after LockFunder: as a separate statement it sees projects committed while
// the lock was awaited.
func (r *Repository) CountFunderProjects(ctx context.Context, q database.Querier, id int) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE funder_id = $1 AND deleted_at IS NULL`, id).Scan(&n)
	return n, err
}

// FunderNameTaken reports whether a non-deleted funder other than excludeID
// has name, ignoring case. uq_funders_name still guards concurrent writes.
func (r *Repository) FunderNameTaken(ctx context.Context, q database.Querier, name string, excludeID int) (bool, error) {
	var taken bool
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM funders WHERE lower(name) = lower($1) AND id <> $2 AND deleted_at IS NULL)
	`, name, excludeID).Scan(&taken)
	return taken, err
}

func (r *Repository) CreateFunder(ctx context.Context, q database.Querier, name string, logoAlt *string) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `INSERT INTO funders (name, logo_alt) VALUES ($1, $2) RETURNING id`, name, logoAlt).Scan(&id)
	return id, err
}

func (r *Repository) UpdateFunder(ctx context.Context, q database.Querier, id int, name string, logoAlt *string) error {
	res, err := q.ExecContext(ctx, `UPDATE funders SET name = $2, logo_alt = $3, updated_at = NOW() WHERE id = $1`, id, name, logoAlt)
	return requireOneRow(res, err)
}

// SetFunderLogo points the funder at a stored logo, or at none with nil.
func (r *Repository) SetFunderLogo(ctx context.Context, q database.Querier, id int, key *string) error {
	res, err := q.ExecContext(ctx, `UPDATE funders SET logo_key = $2, updated_at = NOW() WHERE id = $1`, id, key)
	return requireOneRow(res, err)
}

func (r *Repository) SoftDeleteFunder(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE funders SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

func scanFunder(row scanner) (*Funder, error) {
	f := &Funder{}
	var key, alt sql.NullString
	if err := row.Scan(&f.ID, &f.Name, &key, &alt, &f.ProjectCount, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	f.LogoKey = nullString(key)
	f.LogoAlt = nullString(alt)
	return f, nil
}

// ---------------------------------------------------------------- projects

// selectProject reads a project with its funder name and its non-deleted
// years, ascending. A soft-deleted funder has no non-deleted projects, so
// the join needs no filter.
const selectProject = `
	SELECT p.id, p.author_id, p.funder_id, f.name, p.title, p.perex, p.starts_on, p.ends_on,
		COALESCE((
			SELECT array_agg(y.year ORDER BY y.year)
			FROM support_year_projects syp JOIN support_years y ON y.id = syp.support_year_id
			WHERE syp.project_id = p.id AND y.deleted_at IS NULL
		), '{}'),
		p.created_at, p.updated_at
	FROM projects p LEFT JOIN funders f ON f.id = p.funder_id
`

// ListProjects returns every non-deleted project, newest start first.
func (r *Repository) ListProjects(ctx context.Context, q database.Querier) ([]*Project, error) {
	rows, err := q.QueryContext(ctx, selectProject+`WHERE p.deleted_at IS NULL ORDER BY p.starts_on DESC, p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}

// GetProject returns sql.ErrNoRows for missing and soft-deleted projects.
func (r *Repository) GetProject(ctx context.Context, q database.Querier, id int) (*Project, error) {
	return scanProject(q.QueryRowContext(ctx, selectProject+`WHERE p.id = $1 AND p.deleted_at IS NULL`, id))
}

// LockProject locks the non-deleted project row until the transaction ends.
func (r *Repository) LockProject(ctx context.Context, tx *sql.Tx, id int) (*Project, error) {
	return scanProject(tx.QueryRowContext(ctx, selectProject+`WHERE p.id = $1 AND p.deleted_at IS NULL FOR UPDATE OF p`, id))
}

func (r *Repository) CreateProject(ctx context.Context, q database.Querier, authorID int, p *Project) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `
		INSERT INTO projects (author_id, funder_id, title, perex, starts_on, ends_on)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id
	`, authorID, p.FunderID, p.Title, p.Perex, p.StartsOn, p.EndsOn).Scan(&id)
	return id, err
}

func (r *Repository) UpdateProject(ctx context.Context, q database.Querier, p *Project) error {
	res, err := q.ExecContext(ctx, `
		UPDATE projects
		SET funder_id = $2, title = $3, perex = $4, starts_on = $5, ends_on = $6, updated_at = NOW()
		WHERE id = $1
	`, p.ID, p.FunderID, p.Title, p.Perex, p.StartsOn, p.EndsOn)
	return requireOneRow(res, err)
}

// RemoveProjectFromYears deletes every assignment of the project and returns
// the non-deleted years it was removed from, ascending. The positions left
// behind in those years keep their order; gaps are allowed.
func (r *Repository) RemoveProjectFromYears(ctx context.Context, q database.Querier, projectID int) ([]int, error) {
	rows, err := q.QueryContext(ctx, `
		WITH removed AS (
			DELETE FROM support_year_projects WHERE project_id = $1 RETURNING support_year_id
		)
		SELECT y.year FROM removed JOIN support_years y ON y.id = removed.support_year_id
		WHERE y.deleted_at IS NULL ORDER BY y.year
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	years := []int{}
	for rows.Next() {
		var y int
		if err := rows.Scan(&y); err != nil {
			return nil, err
		}
		years = append(years, y)
	}
	return years, rows.Err()
}

func (r *Repository) SoftDeleteProject(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE projects SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// ShareLockProjects returns which of ids are non-deleted projects and keeps
// them from being deleted until the transaction ends.
func (r *Repository) ShareLockProjects(ctx context.Context, tx *sql.Tx, ids []int) (map[int]bool, error) {
	found := make(map[int]bool, len(ids))
	if len(ids) == 0 {
		return found, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM projects WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY id FOR SHARE
	`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		found[id] = true
	}
	return found, rows.Err()
}

// ShareLockYearTexts keeps the projects of a year and their funders from being
// changed until the transaction ends, so what publishing checks is what gets
// public.
func (r *Repository) ShareLockYearTexts(ctx context.Context, tx *sql.Tx, yearID int) error {
	if _, err := tx.ExecContext(ctx, `
		SELECT id FROM projects
		WHERE id IN (SELECT project_id FROM support_year_projects WHERE support_year_id = $1)
		ORDER BY id FOR SHARE
	`, yearID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		SELECT id FROM funders
		WHERE id IN (
			SELECT p.funder_id FROM projects p
			JOIN support_year_projects syp ON syp.project_id = p.id
			WHERE syp.support_year_id = $1
		)
		ORDER BY id FOR SHARE
	`, yearID)
	return err
}

// ProjectIsPublic reports whether a published support year lists the project.
func (r *Repository) ProjectIsPublic(ctx context.Context, q database.Querier, id int) (bool, error) {
	var public bool
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM support_year_projects syp
			JOIN support_years y ON y.id = syp.support_year_id
			WHERE syp.project_id = $1 AND y.deleted_at IS NULL AND y.published_at IS NOT NULL
		)
	`, id).Scan(&public)
	return public, err
}

// FunderIsPublic reports whether a published support year lists a project of
// the funder.
func (r *Repository) FunderIsPublic(ctx context.Context, q database.Querier, id int) (bool, error) {
	var public bool
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM projects p
			JOIN support_year_projects syp ON syp.project_id = p.id
			JOIN support_years y ON y.id = syp.support_year_id
			WHERE p.funder_id = $1 AND p.deleted_at IS NULL AND y.deleted_at IS NULL AND y.published_at IS NOT NULL
		)
	`, id).Scan(&public)
	return public, err
}

func scanProject(row scanner) (*Project, error) {
	p := &Project{}
	var funderID sql.NullInt64
	var funderName sql.NullString
	var endsOn sql.NullTime
	var years pq.Int64Array
	if err := row.Scan(&p.ID, &p.AuthorID, &funderID, &funderName, &p.Title, &p.Perex, &p.StartsOn, &endsOn,
		&years, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if funderID.Valid {
		id := int(funderID.Int64)
		p.FunderID = &id
	}
	p.FunderName = nullString(funderName)
	if endsOn.Valid {
		p.EndsOn = &endsOn.Time
	}
	p.Years = make([]int, 0, len(years))
	for _, y := range years {
		p.Years = append(p.Years, int(y))
	}
	return p, nil
}

// ---------------------------------------------------------------- years

const selectYear = `
	SELECT id, year, intro, published_at, created_at, updated_at FROM support_years
`

// ListYears returns every non-deleted year, newest first, with projects.
func (r *Repository) ListYears(ctx context.Context, q database.Querier) ([]*SupportYear, error) {
	return r.listYears(ctx, q, selectYear+`WHERE deleted_at IS NULL ORDER BY year DESC`)
}

// ListPublishedYears returns published, non-deleted years that have at least
// one non-deleted project, newest first, with projects.
func (r *Repository) ListPublishedYears(ctx context.Context, q database.Querier) ([]*SupportYear, error) {
	years, err := r.listYears(ctx, q, selectYear+`WHERE deleted_at IS NULL AND published_at IS NOT NULL ORDER BY year DESC`)
	if err != nil {
		return nil, err
	}
	out := make([]*SupportYear, 0, len(years))
	for _, y := range years {
		if len(y.Projects) > 0 {
			out = append(out, y)
		}
	}
	return out, nil
}

func (r *Repository) listYears(ctx context.Context, q database.Querier, query string) ([]*SupportYear, error) {
	// The years are read completely before their projects: a transaction
	// cannot run a second query while rows are open.
	list, err := scanYears(ctx, q, query)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*SupportYear, len(list))
	ids := make([]int, 0, len(list))
	for _, y := range list {
		byID[y.ID] = y
		ids = append(ids, y.ID)
	}
	if err := r.loadYearProjects(ctx, q, ids, byID); err != nil {
		return nil, err
	}
	return list, nil
}

func scanYears(ctx context.Context, q database.Querier, query string) ([]*SupportYear, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []*SupportYear{}
	for rows.Next() {
		y, err := scanYear(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, y)
	}
	return list, rows.Err()
}

// GetYear returns sql.ErrNoRows for missing and soft-deleted years.
func (r *Repository) GetYear(ctx context.Context, q database.Querier, id int) (*SupportYear, error) {
	y, err := scanYear(q.QueryRowContext(ctx, selectYear+`WHERE id = $1 AND deleted_at IS NULL`, id))
	if err != nil {
		return nil, err
	}
	return y, r.loadYearProjects(ctx, q, []int{id}, map[int]*SupportYear{id: y})
}

// LockYear locks the non-deleted year row until the transaction ends and
// returns it with its projects.
func (r *Repository) LockYear(ctx context.Context, tx *sql.Tx, id int) (*SupportYear, error) {
	y, err := scanYear(tx.QueryRowContext(ctx, selectYear+`WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id))
	if err != nil {
		return nil, err
	}
	return y, r.loadYearProjects(ctx, tx, []int{id}, map[int]*SupportYear{id: y})
}

// loadYearProjects fills Projects of the years in byID with their
// non-deleted projects in order. Every year gets a non-nil slice.
func (r *Repository) loadYearProjects(ctx context.Context, q database.Querier, ids []int, byID map[int]*SupportYear) error {
	for _, y := range byID {
		y.Projects = []YearProject{}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.QueryContext(ctx, `
		SELECT syp.support_year_id, p.id, p.title, p.perex, p.starts_on, p.ends_on, f.name, f.logo_key, f.logo_alt
		FROM support_year_projects syp
		JOIN projects p ON p.id = syp.project_id AND p.deleted_at IS NULL
		LEFT JOIN funders f ON f.id = p.funder_id AND f.deleted_at IS NULL
		WHERE syp.support_year_id = ANY($1)
		ORDER BY syp.support_year_id, syp.position, p.id
	`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var yearID int
		var p YearProject
		var endsOn sql.NullTime
		var name, key, alt sql.NullString
		if err := rows.Scan(&yearID, &p.ID, &p.Title, &p.Perex, &p.StartsOn, &endsOn, &name, &key, &alt); err != nil {
			return err
		}
		if endsOn.Valid {
			p.EndsOn = &endsOn.Time
		}
		p.FunderName = nullString(name)
		p.FunderLogoKey = nullString(key)
		p.FunderLogoAlt = nullString(alt)
		byID[yearID].Projects = append(byID[yearID].Projects, p)
	}
	return rows.Err()
}

// YearTaken reports whether a non-deleted year other than excludeID has the
// year. uq_support_years_year still guards concurrent writes.
func (r *Repository) YearTaken(ctx context.Context, q database.Querier, year, excludeID int) (bool, error) {
	var taken bool
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM support_years WHERE year = $1 AND id <> $2 AND deleted_at IS NULL)
	`, year, excludeID).Scan(&taken)
	return taken, err
}

func (r *Repository) CreateYear(ctx context.Context, q database.Querier, year int, intro string) (int, error) {
	var id int
	err := q.QueryRowContext(ctx, `INSERT INTO support_years (year, intro) VALUES ($1, $2) RETURNING id`, year, intro).Scan(&id)
	return id, err
}

func (r *Repository) UpdateYear(ctx context.Context, q database.Querier, id, year int, intro string) error {
	res, err := q.ExecContext(ctx, `UPDATE support_years SET year = $2, intro = $3, updated_at = NOW() WHERE id = $1`, id, year, intro)
	return requireOneRow(res, err)
}

func (r *Repository) SetYearPublished(ctx context.Context, q database.Querier, id int, published bool) error {
	res, err := q.ExecContext(ctx, `
		UPDATE support_years SET published_at = CASE WHEN $2::boolean THEN NOW() END, updated_at = NOW() WHERE id = $1
	`, id, published)
	return requireOneRow(res, err)
}

func (r *Repository) SoftDeleteYear(ctx context.Context, q database.Querier, id int) error {
	res, err := q.ExecContext(ctx, `UPDATE support_years SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return requireOneRow(res, err)
}

// SetYearProjects makes ids the projects of the year in this order: other
// assignments are deleted, the listed ones get position = index. The unique
// position per year is checked at commit, so positions can be swapped.
func (r *Repository) SetYearProjects(ctx context.Context, q database.Querier, yearID int, ids []int) error {
	if _, err := q.ExecContext(ctx, `
		DELETE FROM support_year_projects WHERE support_year_id = $1 AND NOT (project_id = ANY($2))
	`, yearID, pq.Array(ids)); err != nil {
		return err
	}
	if len(ids) > 0 {
		if _, err := q.ExecContext(ctx, `
			INSERT INTO support_year_projects (support_year_id, project_id, position)
			SELECT $1, ids.id, ids.ord - 1 FROM unnest($2::int[]) WITH ORDINALITY AS ids (id, ord)
			ON CONFLICT (support_year_id, project_id) DO UPDATE SET position = EXCLUDED.position
		`, yearID, pq.Array(ids)); err != nil {
			return err
		}
	}
	res, err := q.ExecContext(ctx, `UPDATE support_years SET updated_at = NOW() WHERE id = $1`, yearID)
	return requireOneRow(res, err)
}

func scanYear(row scanner) (*SupportYear, error) {
	y := &SupportYear{}
	if err := row.Scan(&y.ID, &y.Year, &y.Intro, &y.PublishedAt, &y.CreatedAt, &y.UpdatedAt); err != nil {
		return nil, err
	}
	return y, nil
}

// ---------------------------------------------------------------- helpers

type scanner interface {
	Scan(dest ...any) error
}

func nullString(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// requireOneRow maps an UPDATE that matched no row to sql.ErrNoRows.
func requireOneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return sql.ErrNoRows
	}
	return nil
}
