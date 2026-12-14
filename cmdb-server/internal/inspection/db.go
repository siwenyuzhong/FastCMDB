package inspection

import (
	"database/sql"
	"fmt"
)

var db *sql.DB

func Init(database *sql.DB) {
	db = database
}

func CreateTables() error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS inspection_tasks (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			target_type TEXT NOT NULL,
			targets TEXT NOT NULL DEFAULT '[]',
			config TEXT NOT NULL DEFAULT '{}',
			schedule TEXT DEFAULT 'manual',
			status TEXT DEFAULT 'pending',
			created_by TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create inspection_tasks: %w", err)
	}
	db.Exec(`ALTER TABLE inspection_tasks ADD COLUMN IF NOT EXISTS created_by TEXT NOT NULL DEFAULT ''`)

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS inspection_results (
			id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL REFERENCES inspection_tasks(id) ON DELETE CASCADE,
			run_id TEXT NOT NULL DEFAULT '',
			target TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			output TEXT DEFAULT '',
			error_msg TEXT DEFAULT '',
			executed_by TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create inspection_results: %w", err)
	}

	// add columns for older tables that lack them
	db.Exec(`ALTER TABLE inspection_results ADD COLUMN IF NOT EXISTS run_id TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE inspection_results ADD COLUMN IF NOT EXISTS executed_by TEXT NOT NULL DEFAULT ''`)
	db.Exec(`ALTER TABLE inspection_results ADD COLUMN IF NOT EXISTS ai_analysis TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE inspection_results ADD COLUMN IF NOT EXISTS ai_suggestion TEXT DEFAULT ''`)

	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_inspection_results_task_id ON inspection_results(task_id)`)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}
	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_inspection_results_run_id ON inspection_results(run_id)`)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS inspection_templates (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			category TEXT DEFAULT 'custom',
			icon TEXT DEFAULT 'bi bi-file-code',
			checks JSONB DEFAULT '[]',
			created_by TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create inspection_templates: %w", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS inspection_report_templates (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			type TEXT DEFAULT 'html',
			content TEXT DEFAULT '',
			created_by TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create inspection_report_templates: %w", err)
	}

	db.Exec(`ALTER TABLE inspection_tasks ADD COLUMN IF NOT EXISTS report_template_id TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE inspection_tasks ADD COLUMN IF NOT EXISTS notify_channels TEXT DEFAULT '[]'`)
	db.Exec(`ALTER TABLE inspection_tasks ADD COLUMN IF NOT EXISTS enabled BOOLEAN DEFAULT TRUE`)
	db.Exec(`ALTER TABLE inspection_tasks ADD COLUMN IF NOT EXISTS next_run_at TIMESTAMPTZ`)
	db.Exec(`ALTER TABLE inspection_tasks ADD COLUMN IF NOT EXISTS shard_id INTEGER DEFAULT 0`)

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS inspection_periodic_records (
			id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL REFERENCES inspection_tasks(id) ON DELETE CASCADE,
			task_name TEXT NOT NULL DEFAULT '',
			run_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			schedule TEXT NOT NULL DEFAULT '',
			started_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ,
			duration_ms INTEGER DEFAULT 0,
			error_msg TEXT DEFAULT '',
			source_type TEXT DEFAULT 'inspection',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create inspection_periodic_records: %w", err)
	}
	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_periodic_records_task_id ON inspection_periodic_records(task_id)`)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS asserts_find (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			data_source_type TEXT NOT NULL DEFAULT 'api',
			data_source_config TEXT NOT NULL DEFAULT '{}',
			model_config_type TEXT NOT NULL DEFAULT 'json',
			model_config TEXT NOT NULL DEFAULT '{}',
			schedule TEXT DEFAULT '',
			status TEXT DEFAULT 'idle',
			created_by TEXT DEFAULT '',
			created_at TIMESTAMPTZ DEFAULT NOW(),
			updated_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create asserts_find: %w", err)
	}
	db.Exec(`ALTER TABLE asserts_find ADD COLUMN IF NOT EXISTS tags TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE asserts_find ADD COLUMN IF NOT EXISTS enabled BOOLEAN DEFAULT TRUE`)
	db.Exec(`ALTER TABLE asserts_find ADD COLUMN IF NOT EXISTS next_run_at TEXT DEFAULT ''`)
	db.Exec(`ALTER TABLE asserts_find ADD COLUMN IF NOT EXISTS shard_id INTEGER DEFAULT 0`)

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS asset_discovery_records (
			id TEXT PRIMARY KEY,
			asset_find_id TEXT NOT NULL,
			asset_find_name TEXT NOT NULL DEFAULT '',
			run_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			model_config TEXT DEFAULT '',
			script_output TEXT DEFAULT '',
			error_msg TEXT DEFAULT '',
			started_at TIMESTAMPTZ DEFAULT NOW(),
			finished_at TIMESTAMPTZ,
			duration_ms INTEGER DEFAULT 0,
			source_type TEXT DEFAULT 'manual',
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`)
	if err != nil {
		return fmt.Errorf("create asset_discovery_records: %w", err)
	}
	_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_adr_asset_find_id ON asset_discovery_records(asset_find_id)`)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}
	db.Exec(`ALTER TABLE asset_discovery_records ADD COLUMN IF NOT EXISTS steps_result JSONB DEFAULT '[]'`)

	db.Exec(`CREATE INDEX IF NOT EXISTS idx_inspection_tasks_schedule ON inspection_tasks(enabled, schedule) WHERE schedule IS NOT NULL AND schedule != '' AND schedule != 'manual'`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_inspection_tasks_next_run ON inspection_tasks(next_run_at) WHERE enabled = true`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_inspection_tasks_shard ON inspection_tasks(shard_id, enabled, schedule)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_asserts_find_shard ON asserts_find(shard_id, enabled, schedule)`)

	if err := CreateSuitesTable(); err != nil {
		return fmt.Errorf("create inspection_suites: %w", err)
	}

	return nil
}
