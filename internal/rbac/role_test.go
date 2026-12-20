package rbac

import "testing"

func TestRoles(t *testing.T) {
	for _, role := range []Role{Owner, Admin, Editor, Member, Viewer, "unknown"} {
		admin := role == Owner || role == Admin
		write := admin || role == Editor
		for _, op := range []string{"agent:create", "agent:publish", "agent:delete", "skill:import", "skill:export", "tool:update"} {
			if role.Allows(op) != write {
				t.Errorf("%s: %s", role, op)
			}
		}
		if role.Allows("agent:execute") != (write || role == Member) || role.Allows("audit:list") != admin || role.Allows("skill:read") != role.Valid() {
			t.Errorf("resource permissions: %s", role)
		}
		if role.Allows("member:manage") != admin || role.Allows("workspace:update") != admin ||
			role.Allows("workspace:delete") != (role == Owner) || role.Allows("workspace:transfer") != (role == Owner) ||
			role.Allows("member:list") != (role != "unknown") || role.Allows("unknown") || role.CanManage(Owner) ||
			role.CanManage(Admin) != (role == Owner) || role.CanManage(Member) != admin {
			t.Errorf("unexpected permissions for %s", role)
		}
	}
}
