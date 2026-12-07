package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/MateoV101/shadowsync-server/internal/authz"
	"github.com/MateoV101/shadowsync-server/internal/pathnorm"
)

var (
	ErrNoSuchTeam = errors.New("no such team")
	ErrTeamRole   = errors.New("teams can only grant operator or viewer")
)

var roleRank = map[authz.Role]int{authz.RoleViewer: 1, authz.RoleOperator: 2, authz.RoleLead: 3}

func validRole(r authz.Role) bool { return roleRank[r] > 0 }

func recompute(ctx context.Context, tx *Tx, eng, op string) error {
	type grant struct{ src, role string }
	grants, err := queryAll(ctx, tx, func(rows *sql.Rows) (grant, error) {
		var g grant
		err := rows.Scan(&g.src, &g.role)
		return g, err
	}, `SELECT g.source, g.role FROM member_grants g JOIN operators o ON o.name = g.operator
		WHERE g.eng=? AND g.operator=? AND (g.source = 'direct' OR o.revoked_at IS NULL)`, eng, op)
	if err != nil {
		return err
	}
	best := authz.Role("")
	for _, g := range grants {
		role := authz.Role(g.role)
		if strings.HasPrefix(g.src, "team:") && role == authz.RoleLead {
			role = authz.RoleOperator
		}
		if roleRank[role] > roleRank[best] {
			best = role
		}
	}
	if best == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM members WHERE eng=? AND operator=?`, eng, op)
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO members(eng, operator, role) VALUES(?,?,?)
		ON CONFLICT(eng, operator) DO UPDATE SET role=excluded.role`, eng, op, string(best))
	return err
}

func leadCount(ctx context.Context, tx *Tx, eng string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE eng=? AND role='lead'`, eng).Scan(&n)
	return n, err
}

func (s *Store) grantTx(ctx context.Context, engs func(tx *Tx) ([]string, error), f func(tx *Tx) error) error {
	return s.tx(ctx, func(tx *Tx) error {
		touched, err := engs(tx)
		if err != nil {
			return err
		}
		before := map[string]int{}
		for _, e := range touched {
			if before[e], err = leadCount(ctx, tx, e); err != nil {
				return err
			}
		}
		if err := f(tx); err != nil {
			return err
		}
		for _, e := range touched {
			n, err := leadCount(ctx, tx, e)
			if err != nil {
				return err
			}
			if before[e] > 0 && n == 0 {
				return ErrLastLead
			}
		}
		return nil
	})
}

func one(eng string) func(*Tx) ([]string, error) {
	return func(*Tx) ([]string, error) { return []string{eng}, nil }
}

func (s *Store) SetMember(ctx context.Context, eng, operator string, role authz.Role) error {
	if !validRole(role) {
		return fmt.Errorf("%w: role %q", ErrInvalidRequest, role)
	}
	return s.grantTx(ctx, one(eng), func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return membersFrozen(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO member_grants(eng, operator, source, role) VALUES(?,?,'direct',?)
			ON CONFLICT(eng, operator, source) DO UPDATE SET role=excluded.role`, eng, operator, string(role)); err != nil {
			return err
		}
		return recompute(ctx, tx, eng, operator)
	})
}

func (s *Store) RemoveMember(ctx context.Context, eng, operator string) error {
	return s.grantTx(ctx, one(eng), func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return membersFrozen(err)
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM member_grants WHERE eng=? AND operator=? AND source='direct'`, eng, operator)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotMember
		}
		return recompute(ctx, tx, eng, operator)
	})
}

func validTeam(name string) bool { return pathnorm.ValidOperator(name) }

func (s *Store) CreateTeam(ctx context.Context, name, by string) error {
	if !validTeam(name) {
		return fmt.Errorf("%w: team name %q", ErrInvalidRequest, name)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO teams(name, created_by, created_at) VALUES(?,?,?)`, name, by, s.ts())
	if err != nil && isUnique(err) {
		return ErrExists
	}
	return err
}

func teamExists(ctx context.Context, tx *Tx, team string) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM teams WHERE name=?`, team).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return ErrNoSuchTeam
	}
	return nil
}

func teamEngagements(ctx context.Context, tx *Tx, team string) (map[string]authz.Role, error) {
	rows, err := tx.QueryContext(ctx, `SELECT eng, role FROM engagement_teams WHERE team=?`, team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]authz.Role{}
	for rows.Next() {
		var e, r string
		if err := rows.Scan(&e, &r); err != nil {
			return nil, err
		}
		out[e] = authz.Role(r)
	}
	return out, rows.Err()
}

func teamMembers(ctx context.Context, tx *Tx, team string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT operator FROM team_members WHERE team=? ORDER BY operator`, team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func keys(m map[string]authz.Role) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Store) AddTeamMember(ctx context.Context, team, op string) error {
	var engs map[string]authz.Role
	return s.grantTx(ctx, func(tx *Tx) ([]string, error) {
		if err := teamExists(ctx, tx, team); err != nil {
			return nil, err
		}
		var err error
		engs, err = teamEngagements(ctx, tx, team)
		return keys(engs), err
	}, func(tx *Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO team_members(team, operator) VALUES(?,?) ON CONFLICT DO NOTHING`, team, op); err != nil {
			return err
		}
		for e, r := range engs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO member_grants(eng, operator, source, role) VALUES(?,?,?,?)
				ON CONFLICT(eng, operator, source) DO UPDATE SET role=excluded.role`, e, op, "team:"+team, string(r)); err != nil {
				return err
			}
			if err := recompute(ctx, tx, e, op); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) RemoveTeamMember(ctx context.Context, team, op string) error {
	var engs map[string]authz.Role
	return s.grantTx(ctx, func(tx *Tx) ([]string, error) {
		if err := teamExists(ctx, tx, team); err != nil {
			return nil, err
		}
		var err error
		engs, err = teamEngagements(ctx, tx, team)
		return keys(engs), err
	}, func(tx *Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM team_members WHERE team=? AND operator=?`, team, op)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotMember
		}
		for e := range engs {
			if _, err := tx.ExecContext(ctx, `DELETE FROM member_grants WHERE eng=? AND operator=? AND source=?`, e, op, "team:"+team); err != nil {
				return err
			}
			if err := recompute(ctx, tx, e, op); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) AttachTeam(ctx context.Context, eng, team string, role authz.Role) error {
	if role != authz.RoleOperator && role != authz.RoleViewer {
		return ErrTeamRole
	}
	return s.grantTx(ctx, one(eng), func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return membersFrozen(err)
		}
		if err := teamExists(ctx, tx, team); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO engagement_teams(eng, team, role) VALUES(?,?,?)
			ON CONFLICT(eng, team) DO UPDATE SET role=excluded.role`, eng, team, string(role)); err != nil {
			return err
		}
		ops, err := teamMembers(ctx, tx, team)
		if err != nil {
			return err
		}
		for _, op := range ops {
			if _, err := tx.ExecContext(ctx, `INSERT INTO member_grants(eng, operator, source, role) VALUES(?,?,?,?)
				ON CONFLICT(eng, operator, source) DO UPDATE SET role=excluded.role`, eng, op, "team:"+team, string(role)); err != nil {
				return err
			}
			if err := recompute(ctx, tx, eng, op); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DetachTeam(ctx context.Context, eng, team string) error {
	return s.grantTx(ctx, one(eng), func(tx *Tx) error {
		if err := requireActive(ctx, tx, eng); err != nil {
			return membersFrozen(err)
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM engagement_teams WHERE eng=? AND team=?`, eng, team)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotMember
		}
		ops, err := teamMembers(ctx, tx, team)
		if err != nil {
			return err
		}
		for _, op := range ops {
			if _, err := tx.ExecContext(ctx, `DELETE FROM member_grants WHERE eng=? AND operator=? AND source=?`, eng, op, "team:"+team); err != nil {
				return err
			}
			if err := recompute(ctx, tx, eng, op); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteTeam(ctx context.Context, team string) error {
	var engs map[string]authz.Role
	return s.grantTx(ctx, func(tx *Tx) ([]string, error) {
		if err := teamExists(ctx, tx, team); err != nil {
			return nil, err
		}
		var err error
		engs, err = teamEngagements(ctx, tx, team)
		return keys(engs), err
	}, func(tx *Tx) error {
		ops, err := teamMembers(ctx, tx, team)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM member_grants WHERE source=?`, "team:"+team); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM engagement_teams WHERE team=?`, team); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM team_members WHERE team=?`, team); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM teams WHERE name=?`, team); err != nil {
			return err
		}
		for e := range engs {
			for _, op := range ops {
				if err := recompute(ctx, tx, e, op); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

type TeamInfo struct {
	Name        string                `json:"name"`
	Members     []string              `json:"members"`
	Engagements map[string]authz.Role `json:"engagements"`
}

func (s *Store) ListTeams(ctx context.Context) ([]TeamInfo, error) {
	var out []TeamInfo
	err := s.db.readTx(ctx, func(tx *Tx) error {
		names, err := queryAll(ctx, tx, scanString, `SELECT name FROM teams ORDER BY name`)
		if err != nil {
			return err
		}
		for _, n := range names {
			ms, err := teamMembers(ctx, tx, n)
			if err != nil {
				return err
			}
			es, err := teamEngagements(ctx, tx, n)
			if err != nil {
				return err
			}
			if ms == nil {
				ms = []string{}
			}
			out = append(out, TeamInfo{Name: n, Members: ms, Engagements: es})
		}
		return nil
	})
	if out == nil {
		out = []TeamInfo{}
	}
	return out, err
}

type Grant struct {
	Operator string     `json:"operator"`
	Source   string     `json:"source"`
	Role     authz.Role `json:"role"`
}

func (s *Store) Grants(ctx context.Context, eng string) ([]Grant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT operator, source, role FROM member_grants WHERE eng=? ORDER BY operator, source`, eng)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		var g Grant
		var r string
		if err := rows.Scan(&g.Operator, &g.Source, &r); err != nil {
			return nil, err
		}
		g.Role = authz.Role(r)
		out = append(out, g)
	}
	return out, rows.Err()
}

func recomputeOperator(ctx context.Context, tx *Tx, op string) error {
	engs, err := queryAll(ctx, tx, scanString, `SELECT DISTINCT eng FROM member_grants WHERE operator=?`, op)
	if err != nil {
		return err
	}
	for _, e := range engs {
		if err := recompute(ctx, tx, e, op); err != nil {
			return err
		}
	}
	return nil
}

var ErrMembersFrozen = errors.New("engagement is archived: restore it before changing its members or teams")

func membersFrozen(err error) error {
	if errors.Is(err, ErrFrozen) {
		return ErrMembersFrozen
	}
	return err
}
