package orchestration

import "time"

type Workflow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Nodes       string    `json:"nodes"`
	Connections string    `json:"connections"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Execution struct {
	ID            string    `json:"id"`
	WorkflowID    string    `json:"workflow_id"`
	Status        string    `json:"status"`
	NodeStates    string    `json:"node_states"`
	NodeLogs      string    `json:"node_logs"`
	NodeBranches  string    `json:"node_branches"`
	NodeSnapshots string    `json:"node_snapshots"`
	ResumeData    string    `json:"resume_data"`
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	CreatedAt     time.Time `json:"created_at"`
}
