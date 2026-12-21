package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/YvCeung/smallmi/internal/database"
	"github.com/YvCeung/smallmi/internal/execution"
	"gorm.io/gorm"
)

func (s *server) options(_ *gorm.DB, r *http.Request) (any, error) {
	m := s.models[current(r).WorkspaceID]
	return map[string]string{"model": m.name}, nil
}

func (s *server) publish(db *gorm.DB, r *http.Request) (any, error) {
	var in target
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p := current(r)
	a, err := (catalog{"agent"}).get(db, p, in.ID)
	if err != nil {
		return nil, err
	}
	if a.Mode == "model" && s.models[p.WorkspaceID].gateway == nil {
		return nil, failure{409, "当前空间未配置模型"}
	}
	if a.Mode == "local" && len(a.SkillIDs)+len(a.ToolIDs) == 0 && strings.TrimSpace(a.Instructions) == "" {
		return nil, failure{400, "请填写模板或绑定资源后发布"}
	}
	return nil, db.Exec("UPDATE agents SET published=true,updated_at=now() WHERE workspace_id=? AND id=?", p.WorkspaceID, a.ID).Error
}

type run struct {
	ID          string       `json:"id"`
	AgentID     string       `json:"agentId"`
	AgentName   string       `json:"agentName"`
	WorkspaceID string       `json:"workspaceId"`
	UserID      string       `json:"userId"`
	Username    string       `json:"username" gorm:"->"`
	Mode        string       `json:"mode"`
	Status      string       `json:"status"`
	Error       string       `json:"error,omitempty"`
	CreatedAt   creationTime `json:"createdAt" gorm:"autoCreateTime:false;default:(-)"`
	FinishedAt  *time.Time   `json:"finishedAt"`
	Output      string       `json:"output,omitempty" gorm:"-"`
}

type pendingRun struct {
	row   run
	plan  execution.Plan
	input string
}

func steps(db *gorm.DB, ws, agent, kind, column string) ([]execution.Step, error) {
	var steps []execution.Step
	err := db.Table("agent_"+kind+"s b").
		Select("b.workspace_id,b.agent_id,r.id,r."+column+" AS value").
		Joins("JOIN "+kind+"s r ON b.workspace_id=r.workspace_id AND r.id=b."+kind+"_id").
		Where("b.workspace_id=? AND b.agent_id=?", ws, agent).Order("b.position").Scan(&steps).Error
	return steps, err
}

func (s *server) execute(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		ID    string `json:"id"`
		Mode  string `json:"mode"`
		Input string `json:"input"`
	}
	if decode(r, &in) != nil || strings.TrimSpace(in.Input) == "" || len(in.Input) > 16384 {
		return nil, invalid
	}
	p := current(r)
	a, err := (catalog{"agent"}).get(db, p, in.ID)
	if err != nil {
		return nil, err
	}
	if !a.Published {
		return nil, failure{409, "请先发布 Agent"}
	}
	// 避免旧页面在执行方式变更后意外发送数据。
	if in.Mode == "" {
		in.Mode = "local"
	}
	if in.Mode != a.Mode {
		return nil, failure{409, "执行方式已变化，请刷新后确认"}
	}
	row := run{AgentID: a.ID, WorkspaceID: p.WorkspaceID, AgentName: a.Name, UserID: p.User.ID, Mode: a.Mode, Status: "running"}
	plan := execution.Plan{Instructions: a.Instructions}
	if a.Mode == "model" {
		gateway := s.models[p.WorkspaceID].gateway
		if gateway == nil {
			return nil, failure{409, "当前空间未配置模型"}
		}
		plan.Model = gateway
	}
	plan.Tools, err = steps(db, p.WorkspaceID, a.ID, "tool", "operation")
	if err != nil {
		return nil, err
	}
	plan.Skills, err = steps(db, p.WorkspaceID, a.ID, "skill", "content")
	if err != nil {
		return nil, err
	}
	if len(plan.Skills) != len(a.SkillIDs) || len(plan.Tools) != len(a.ToolIDs) {
		return nil, missing
	}
	if err := database.InsertRow(db, "agent_runs", &row, &row.ID); err != nil {
		return nil, err
	}
	plan.Identity = execution.Identity{
		WorkspaceID: p.WorkspaceID, AgentID: a.ID, RunID: row.ID, ExpiresAt: time.Now().Add(execution.Lifetime),
	}
	p.event.TargetID = row.ID
	return &pendingRun{row: row, input: in.Input, plan: plan}, nil
}

func (job *pendingRun) finish(ctx context.Context, db *gorm.DB, event auditEvent) (any, error) {
	output, execErr := job.plan.Run(ctx, job.input)
	row := job.row
	now := time.Now()
	row.FinishedAt = &now
	row.Status = "succeeded"
	if execErr != nil {
		row.Status = "failed"
		row.Error = execErr.Error()
	}
	// 客户端断开时也要落库。
	storeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := db.WithContext(storeCtx).Transaction(func(tx *gorm.DB) error {
		update := tx.Table("agent_runs").Where("workspace_id=? AND id=? AND status='running'", row.WorkspaceID, row.ID).
			Updates(map[string]any{"status": row.Status, "error": row.Error, "finished_at": now})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return missing
		}
		return event.save(tx, row.Status)
	})
	if err != nil {
		return nil, err
	}
	row.Output = output
	return row, nil
}

func runs(db *gorm.DB, r *http.Request) (any, error) {
	p := current(r)
	rows := []run{}
	query := db.Table("agent_runs r").Select("r.*,u.username").Joins("JOIN users u ON u.id=r.user_id").Where("r.workspace_id=?", p.WorkspaceID)
	if !p.User.IsPlatformAdmin && !p.Role.Allows("audit:list") {
		query = query.Where("r.user_id=?", p.User.ID)
	}
	err := query.Order("r.created_at DESC,r.id DESC").Limit(200).Scan(&rows).Error
	return rows, err
}
