package sqlite

import "pangolin/internal/application"

func (s *Store) ListSkills() ([]application.Skill, error) {
	rows, err := s.db.Query(`SELECT id,name,description,instructions,created FROM skills ORDER BY created ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []application.Skill{}
	for rows.Next() {
		var k application.Skill
		if err := rows.Scan(&k.ID, &k.Name, &k.Description, &k.Instructions, &k.Created); err != nil {
			return nil, err
		}
		result = append(result, k)
	}
	return result, rows.Err()
}

func (s *Store) CreateSkill(k application.Skill) (application.Skill, error) {
	k.Created = nowSeconds()
	_, err := s.db.Exec(`INSERT INTO skills(id,name,description,instructions,created) VALUES(?,?,?,?,?)`, k.ID, k.Name, k.Description, k.Instructions, k.Created)
	return k, err
}

func (s *Store) UpdateSkill(id string, input application.SkillInput) (bool, error) {
	result, err := s.db.Exec(`UPDATE skills SET name=?,description=?,instructions=? WHERE id=?`, input.Name, input.Description, input.Instructions, id)
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}

func (s *Store) DeleteSkill(id string) (bool, error) {
	result, err := s.db.Exec(`DELETE FROM skills WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	n, _ := result.RowsAffected()
	return n > 0, nil
}
