package store

import "context"

type Project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (s *Store) CreateProject(ctx context.Context, user int64, name string) (Project, error) {
	result, err := s.db.ExecContext(ctx, "INSERT INTO projects(user_id,name) VALUES(?,?)", user, name)
	if isUnique(err) {
		return Project{}, ErrConflict
	}
	if err != nil {
		return Project{}, err
	}
	id, err := result.LastInsertId()
	return Project{ID: id, Name: name}, err
}

func (s *Store) Project(ctx context.Context, user, id int64) (Project, error) {
	var p Project
	err := s.db.QueryRowContext(ctx, "SELECT id,name FROM projects WHERE user_id=? AND id=?", user, id).Scan(&p.ID, &p.Name)
	return p, notFound(err, "project")
}

func (s *Store) Projects(ctx context.Context, user int64) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name FROM projects WHERE user_id=? ORDER BY name", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
