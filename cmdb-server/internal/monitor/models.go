package monitor

type MonitorItem struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	TargetHost     string   `json:"target_host"`
	TargetPort     int      `json:"target_port"`
	CheckInterval  int      `json:"check_interval"`
	Enabled        bool     `json:"enabled"`
	NotifyChannels []string `json:"notify_channels"`
	AlertMessage   string   `json:"alert_message"`
	RepeatNotify   bool     `json:"repeat_notify"`
	CreatedBy      string   `json:"created_by"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

type AlertEvent struct {
	ID              string `json:"id"`
	MonitorItemID   string `json:"monitor_item_id"`
	ItemName        string `json:"item_name"`
	TargetHost      string `json:"target_host"`
	TargetPort      int    `json:"target_port"`
	AlertType       string `json:"alert_type"`
	Message         string `json:"message"`
	Status          string `json:"status"`
	NotifiedChannels string `json:"notified_channels"`
	CreatedAt       string `json:"created_at"`
	ResolvedAt      string `json:"resolved_at"`
}

type NotificationConfig struct {
	ID         string      `json:"id"`
	ConfigType string      `json:"config_type"`
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	Config     interface{} `json:"config"`
}
