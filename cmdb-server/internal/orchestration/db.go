package orchestration

import (
	"database/sql"
	"fmt"

	"github.com/google/uuid"
)

var DB *sql.DB

func newID() string {
	return uuid.New().String()
}

func Init(database *sql.DB) {
	DB = database
}

func CreateTables() error {
	_, err := DB.Exec(`
		CREATE TABLE IF NOT EXISTS tool_orchestration_workflows (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			nodes TEXT DEFAULT '[]',
			connections TEXT DEFAULT '[]',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create tool_orchestration_workflows: %w", err)
	}

	_, err = DB.Exec(`
		CREATE TABLE IF NOT EXISTS tool_orchestration_executions (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL REFERENCES tool_orchestration_workflows(id) ON DELETE CASCADE,
			status TEXT DEFAULT 'pending',
			node_states TEXT DEFAULT '{}',
			node_logs TEXT DEFAULT '{}',
			node_branches TEXT DEFAULT '{}',
			node_snapshots TEXT DEFAULT '{}',
			started_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create tool_orchestration_executions: %w", err)
	}

	_, err = DB.Exec(`CREATE INDEX IF NOT EXISTS idx_orch_exec_workflow ON tool_orchestration_executions(workflow_id)`)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}

	// Migrations: add columns if not present
	DB.Exec(`ALTER TABLE tool_orchestration_executions ADD COLUMN IF NOT EXISTS node_branches TEXT DEFAULT '{}'`)
	DB.Exec(`ALTER TABLE tool_orchestration_executions ADD COLUMN IF NOT EXISTS node_snapshots TEXT DEFAULT '{}'`)
	DB.Exec(`ALTER TABLE tool_orchestration_executions ADD COLUMN IF NOT EXISTS resume_data TEXT DEFAULT ''`)

	DB.Exec(`ALTER TABLE tool_orchestration_workflows ADD COLUMN IF NOT EXISTS created_by TEXT DEFAULT ''`)

	return nil
}

func ListWorkflows() ([]Workflow, error) {
	rows, err := DB.Query(`SELECT id, name, description, nodes, connections, COALESCE(created_by,''), created_at, updated_at FROM tool_orchestration_workflows ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wfs []Workflow
	for rows.Next() {
		var w Workflow
		if err := rows.Scan(&w.ID, &w.Name, &w.Description, &w.Nodes, &w.Connections, &w.CreatedBy, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, err
		}
		wfs = append(wfs, w)
	}
	if wfs == nil {
		wfs = []Workflow{}
	}
	return wfs, nil
}

func GetWorkflow(id string) (*Workflow, error) {
	var w Workflow
	err := DB.QueryRow(`SELECT id, name, description, nodes, connections, COALESCE(created_by,''), created_at, updated_at FROM tool_orchestration_workflows WHERE id=$1`, id).
		Scan(&w.ID, &w.Name, &w.Description, &w.Nodes, &w.Connections, &w.CreatedBy, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func CreateWorkflow(name, description, nodes, connections, createdBy string) (*Workflow, error) {
	id := newID()
	_, err := DB.Exec(`INSERT INTO tool_orchestration_workflows (id, name, description, nodes, connections, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
		id, name, description, nodes, connections, createdBy)
	if err != nil {
		return nil, err
	}
	return GetWorkflow(id)
}

func UpdateWorkflow(id, name, description, nodes, connections string) (*Workflow, error) {
	_, err := DB.Exec(`UPDATE tool_orchestration_workflows SET name=$1, description=$2, nodes=$3, connections=$4, updated_at=NOW() WHERE id=$5`,
		name, description, nodes, connections, id)
	if err != nil {
		return nil, err
	}
	return GetWorkflow(id)
}

func DeleteWorkflow(id string) error {
	_, err := DB.Exec(`DELETE FROM tool_orchestration_workflows WHERE id=$1`, id)
	return err
}

func ListExecutions(workflowID string) ([]Execution, error) {
	rows, err := DB.Query(`SELECT id, workflow_id, status, node_states, node_logs, node_branches, node_snapshots, COALESCE(resume_data,''), started_at, finished_at, created_at FROM tool_orchestration_executions WHERE workflow_id=$1 ORDER BY created_at DESC`, workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var execs []Execution
	for rows.Next() {
		var e Execution
		if err := rows.Scan(&e.ID, &e.WorkflowID, &e.Status, &e.NodeStates, &e.NodeLogs, &e.NodeBranches, &e.NodeSnapshots, &e.ResumeData, &e.StartedAt, &e.FinishedAt, &e.CreatedAt); err != nil {
			return nil, err
		}
		execs = append(execs, e)
	}
	if execs == nil {
		execs = []Execution{}
	}
	return execs, nil
}

func GetExecution(id string) (*Execution, error) {
	var e Execution
	err := DB.QueryRow(`SELECT id, workflow_id, status, node_states, node_logs, node_branches, node_snapshots, COALESCE(resume_data,''), started_at, finished_at, created_at FROM tool_orchestration_executions WHERE id=$1`, id).
		Scan(&e.ID, &e.WorkflowID, &e.Status, &e.NodeStates, &e.NodeLogs, &e.NodeBranches, &e.NodeSnapshots, &e.ResumeData, &e.StartedAt, &e.FinishedAt, &e.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func CreateExecution(workflowID, status, nodeStates, nodeLogs, nodeBranches, nodeSnapshots string) (*Execution, error) {
	id := newID()
	_, err := DB.Exec(`INSERT INTO tool_orchestration_executions (id, workflow_id, status, node_states, node_logs, node_branches, node_snapshots) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		id, workflowID, status, nodeStates, nodeLogs, nodeBranches, nodeSnapshots)
	if err != nil {
		return nil, err
	}
	return GetExecution(id)
}

func UpdateExecutionResumeData(id, resumeData string) error {
	_, err := DB.Exec(`UPDATE tool_orchestration_executions SET resume_data=$1 WHERE id=$2`, resumeData, id)
	return err
}

func UpdateExecutionStatus(id, status, nodeStates, nodeLogs, nodeBranches, nodeSnapshots string) error {
	if status == "running" || status == "pending" {
		_, err := DB.Exec(`UPDATE tool_orchestration_executions SET status=$1, node_states=$2, node_logs=$3, node_branches=$4, node_snapshots=$5, finished_at=NULL WHERE id=$6`,
			status, nodeStates, nodeLogs, nodeBranches, nodeSnapshots, id)
		return err
	}
	_, err := DB.Exec(`UPDATE tool_orchestration_executions SET status=$1, node_states=$2, node_logs=$3, node_branches=$4, node_snapshots=$5, finished_at=NOW() WHERE id=$6`,
		status, nodeStates, nodeLogs, nodeBranches, nodeSnapshots, id)
	return err
}
