package rbac

import "testing"

func TestRoles(t *testing.T) {
	for _, role := range []Role{Owner, Admin, Editor, Member, Viewer, "unknown"} {
		admin := role == Owner || role == Admin
		if role.Allows("member:manage") != admin || role.Allows("workspace:update") != admin ||
			role.Allows("workspace:delete") != (role == Owner) || role.Allows("workspace:transfer") != (role == Owner) ||
			role.Allows("member:list") != (role != "unknown") || role.Allows("unknown") || role.CanManage(Owner) ||
			role.CanManage(Admin) != (role == Owner) || role.CanManage(Member) != admin {
			t.Errorf("unexpected permissions for %s", role)
		}
	}
}
