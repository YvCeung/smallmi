package api

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/YvCeung/smallmi/internal/database"
	"github.com/YvCeung/smallmi/internal/execution"
	"github.com/YvCeung/smallmi/internal/snowflake"
	"gorm.io/gorm"
)

type asset struct {
	ID           string       `json:"id"`
	WorkspaceID  string       `json:"workspaceId"`
	Name         string       `json:"name"`
	Description  string       `json:"description"`
	Content      string       `json:"content,omitempty"`
	Operation    string       `json:"operation,omitempty"`
	Instructions string       `json:"instructions,omitempty"`
	Mode         string       `json:"mode,omitempty"`
	Published    bool         `json:"published"`
	CreatedBy    string       `json:"createdBy"`
	CreatedAt    creationTime `json:"createdAt" gorm:"autoCreateTime:false;default:(-)"`
	UpdatedAt    time.Time    `json:"updatedAt"`
	SkillIDs     []string     `json:"skillIds,omitempty" gorm:"-"`
	ToolIDs      []string     `json:"toolIds,omitempty" gorm:"-"`
}

type assetInput struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Content      string   `json:"content"`
	Operation    string   `json:"operation"`
	Mode         string   `json:"mode"`
	Instructions string   `json:"instructions"`
	SkillIDs     []string `json:"skillIds"`
	ToolIDs      []string `json:"toolIds"`
}

// 表名和关联列仅来自固定的路由定义。
type catalog struct{ kind string }

func (s *server) registerCatalog(route func(string, string, workspaceHandler)) {
	for _, kind := range []string{"agent", "skill", "tool"} {
		c := catalog{kind}
		path := "/api/v1/" + kind + "/"
		route("GET "+path+"list", kind+":read", c.list)
		route("GET "+path+"detail", kind+":read", c.detail)
		route("POST "+path+"create", kind+":create", c.save(false))
		route("POST "+path+"update", kind+":update", c.save(true))
		route("POST "+path+"delete", kind+":delete", c.delete)
	}
	route("GET /api/v1/skill/export", "skill:export", exportSkill)
	route("POST /api/v1/skill/import", "skill:import", catalog{"skill"}.save(false))
	route("POST /api/v1/agent/clone", "agent:clone", cloneAgent)
	route("POST /api/v1/agent/publish", "agent:publish", s.publish)
	route("POST /api/v1/agent/execute", "agent:execute", s.execute)
	route("GET /api/v1/agent/options", "agent:read", s.options)
	route("GET /api/v1/run/list", "run:list", runs)
}

func (c catalog) rows(db *gorm.DB, p principal) *gorm.DB {
	return db.Table(c.kind+"s").Where("workspace_id=?", p.WorkspaceID)
}

func (c catalog) list(db *gorm.DB, r *http.Request) (any, error) {
	rows := []asset{}
	err := c.rows(db, current(r)).Order("updated_at DESC,id").Find(&rows).Error
	return rows, err
}

func (c catalog) get(db *gorm.DB, p principal, id string) (asset, error) {
	var obj asset
	if !snowflake.Valid(id) {
		return obj, invalid
	}
	p.event.TargetID = id
	err := c.rows(db, p).Where("id=?", id).Take(&obj).Error
	if err != nil || c.kind != "agent" {
		return obj, err
	}
	for _, link := range []struct {
		kind string
		ids  *[]string
	}{{"skill", &obj.SkillIDs}, {"tool", &obj.ToolIDs}} {
		err = db.Table("agent_"+link.kind+"s").Where("workspace_id=? AND agent_id=?", p.WorkspaceID, id).Order("position").Pluck(link.kind+"_id", link.ids).Error
		if err != nil {
			return obj, err
		}
	}
	return obj, nil
}

func (c catalog) detail(db *gorm.DB, r *http.Request) (any, error) {
	return c.get(db, current(r), r.URL.Query().Get("id"))
}

func (in *assetInput) validate(kind string) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 64 || utf8.RuneCountInString(in.Description) > 500 {
		return invalid
	}
	if kind != "agent" && (in.Mode != "" || in.Instructions != "" || in.SkillIDs != nil || in.ToolIDs != nil) {
		return invalid
	}
	if kind != "skill" && in.Content != "" || kind != "tool" && in.Operation != "" {
		return invalid
	}
	switch kind {
	case "skill":
		if strings.TrimSpace(in.Content) == "" || len(in.Content) > 8192 || strings.Count(in.Content, "{{input}}") > 1 {
			return failure{400, "Skill 需有内容，最多使用一个 {{input}}"}
		}
	case "tool":
		if !execution.ValidTool(in.Operation) {
			return failure{400, "请选择支持的工具类型"}
		}
	case "agent":
		if in.Mode == "" {
			in.Mode = "local"
		}
		if (in.Mode != "local" && in.Mode != "model") || len(in.Instructions) > 8192 || strings.Count(in.Instructions, "{{input}}") > 1 || len(in.SkillIDs) > 10 || len(in.ToolIDs) > 10 {
			return invalid
		}
	}
	return nil
}

func (c catalog) save(edit bool) workspaceHandler {
	return func(db *gorm.DB, r *http.Request) (any, error) {
		var in assetInput
		if decode(r, &in) != nil || edit != (in.ID != "") {
			return nil, invalid
		}
		return c.write(db, current(r), in)
	}
}

func (c catalog) write(db *gorm.DB, p principal, in assetInput) (asset, error) {
	if err := in.validate(c.kind); err != nil {
		return asset{}, err
	}
	changes := map[string]any{"name": in.Name, "description": in.Description, "updated_at": time.Now()}
	switch c.kind {
	case "skill":
		changes["content"] = in.Content
	case "tool":
		changes["operation"] = in.Operation
	case "agent":
		changes["mode"] = in.Mode
		changes["instructions"] = in.Instructions
		changes["published"] = false
	}
	if in.ID == "" {
		changes["workspace_id"] = p.WorkspaceID
		changes["created_by"] = p.User.ID
		id, err := database.InsertMap(db, c.kind+"s", changes)
		if err != nil {
			return asset{}, err
		}
		in.ID = id
	} else {
		if !snowflake.Valid(in.ID) {
			return asset{}, invalid
		}
		p.event.TargetID = in.ID
		res := c.rows(db, p).Where("id=?", in.ID).Updates(changes)
		if res.Error != nil {
			return asset{}, res.Error
		}
		if res.RowsAffected == 0 {
			return asset{}, missing
		}
		if c.kind != "agent" {
			// 依赖变化后需要重新发布。
			err := db.Table("agents").Where("workspace_id=? AND id IN (?)", p.WorkspaceID, c.links(db, p, in.ID).Select("agent_id")).
				Updates(map[string]any{"published": false, "updated_at": time.Now()}).Error
			if err != nil {
				return asset{}, err
			}
		}
	}
	if c.kind == "agent" {
		if err := bind(db, p, in.ID, "tool", in.ToolIDs); err != nil {
			return asset{}, err
		}
		if err := bind(db, p, in.ID, "skill", in.SkillIDs); err != nil {
			return asset{}, err
		}
	}
	return c.get(db, p, in.ID)
}

func bind(db *gorm.DB, p principal, agentID, kind string, ids []string) error {
	table := "agent_" + kind + "s"
	if err := db.Exec("DELETE FROM "+table+" WHERE workspace_id=? AND agent_id=?", p.WorkspaceID, agentID).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	links := make([]map[string]any, 0, len(ids))
	seen := map[string]bool{}
	for i, id := range ids {
		if !snowflake.Valid(id) || seen[id] {
			return invalid
		}
		seen[id] = true
		links = append(links, map[string]any{"workspace_id": p.WorkspaceID, "agent_id": agentID, kind + "_id": id, "position": i})
	}
	var total int64
	if err := (catalog{kind}).rows(db, p).Where("id IN ?", ids).Count(&total).Error; err != nil {
		return err
	}
	if total != int64(len(ids)) {
		return missing
	}
	return db.Table(table).Create(&links).Error
}

func (c catalog) links(db *gorm.DB, p principal, id string) *gorm.DB {
	return db.Table("agent_"+c.kind+"s").Where("workspace_id=? AND "+c.kind+"_id=?", p.WorkspaceID, id)
}

type target struct {
	ID string `json:"id"`
}

func (c catalog) delete(db *gorm.DB, r *http.Request) (any, error) {
	var in target
	if decode(r, &in) != nil || !snowflake.Valid(in.ID) {
		return nil, invalid
	}
	p := current(r)
	p.event.TargetID = in.ID
	if c.kind != "agent" {
		var count int64
		if err := c.links(db, p, in.ID).Count(&count).Error; err != nil {
			return nil, err
		}
		if count != 0 {
			return nil, failure{409, "请先从 Agent 中解除绑定"}
		}
	}
	res := db.Exec("DELETE FROM "+c.kind+"s WHERE workspace_id=? AND id=?", p.WorkspaceID, in.ID)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, missing
	}
	return nil, nil
}

func exportSkill(db *gorm.DB, r *http.Request) (any, error) {
	row, err := (catalog{"skill"}).get(db, current(r), r.URL.Query().Get("id"))
	return map[string]string{"name": row.Name, "description": row.Description, "content": row.Content}, err
}

func cloneAgent(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c := catalog{"agent"}
	p := current(r)
	row, err := c.get(db, p, in.ID)
	if err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = row.Name + " 副本"
	}
	return c.write(db, p, assetInput{Name: in.Name, Description: row.Description, Mode: row.Mode, Instructions: row.Instructions, SkillIDs: row.SkillIDs, ToolIDs: row.ToolIDs})
}
