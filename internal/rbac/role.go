package rbac

type Role string

const (
	Owner  Role = "owner"
	Admin  Role = "admin"
	Editor Role = "editor"
	Member Role = "member"
	Viewer Role = "viewer"
)

func (r Role) Valid() bool {
	switch r {
	case Owner, Admin, Editor, Member, Viewer:
		return true
	}
	return false
}

func (r Role) CanManage(target Role) bool {
	if !target.Valid() || target == Owner {
		return false
	}
	return r == Owner || r == Admin && target != Admin
}

func (r Role) Allows(action string) bool {
	switch action {
	case "workspace:read", "member:list", "agent:read", "tool:read", "skill:read":
		return r.Valid()
	case "agent:execute", "run:list":
		return r.Valid() && r != Viewer
	case "agent:create", "agent:update", "agent:delete", "agent:clone", "agent:publish",
		"skill:create", "skill:update", "skill:delete", "skill:import", "skill:export",
		"tool:create", "tool:update", "tool:delete":
		return r == Owner || r == Admin || r == Editor
	case "workspace:update", "member:manage", "member:invite", "member:update-role", "member:remove", "audit:list":
		return r == Owner || r == Admin
	case "workspace:delete", "workspace:transfer":
		return r == Owner
	default:
		return false
	}
}
