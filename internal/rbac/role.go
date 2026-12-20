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
	case "workspace:read", "member:list":
		return r.Valid()
	case "workspace:update", "member:manage":
		return r == Owner || r == Admin
	case "workspace:delete", "workspace:transfer":
		return r == Owner
	default:
		return false
	}
}
