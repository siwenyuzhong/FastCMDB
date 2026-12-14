package cmdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"cmdb-server/internal/openai"

	"github.com/google/uuid"
)

// DB is the shared *sql.DB used by the migrated handlers. It is set via Init
// during cmdb-server startup (mirrors handlers.DB).
var DB *sql.DB

// Init sets the database handle used by this package. It should be called once
// during startup together with the main application DB initialization.
func Init(database *sql.DB) {
	DB = database
}

// GetHostCredentials resolves host credentials from the hosts table.
// It returns a map compatible with the former CMDB HTTP /api/hosts/{id}/credentials
// response shape: ip_address, port, username, password, private_key, key_passphrase.
func GetHostCredentials(hostID string) (map[string]interface{}, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	var ip string
	var port int
	var username string
	var password string
	var privateKey sql.NullString
	var keyPassphrase sql.NullString
	err := DB.QueryRow(`SELECT ip_address, COALESCE(port,22), username, COALESCE(password,''),
		private_key, key_passphrase FROM hosts WHERE id=$1`, hostID).
		Scan(&ip, &port, &username, &password, &privateKey, &keyPassphrase)
	if err != nil {
		return nil, err
	}
	out := map[string]interface{}{
		"ip_address": ip,
		"port":       float64(port),
		"username":   username,
		"password":   password,
	}
	if privateKey.Valid {
		out["private_key"] = privateKey.String
	} else {
		out["private_key"] = ""
	}
	if keyPassphrase.Valid {
		out["key_passphrase"] = keyPassphrase.String
	} else {
		out["key_passphrase"] = ""
	}
	return out, nil
}

// GetScript returns a script row as a map.
func GetScript(id string) (map[string]interface{}, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	var scriptID, name, scriptType, content, desc string
	err := DB.QueryRow(`SELECT id, COALESCE(name,''), COALESCE(type,''), COALESCE(content,''),
		COALESCE(description,'') FROM scripts WHERE id=$1`, id).
		Scan(&scriptID, &name, &scriptType, &content, &desc)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"id": scriptID, "name": name, "type": scriptType,
		"content": content, "description": desc,
	}, nil
}

// TokenFrom is retained for compatibility with the former HTTP client interface.
// Since the migrated handlers run in-process, it always returns an empty token.
func TokenFrom(_ context.Context) string {
	return ""
}

// SetDefaultToken is retained for compatibility. Token-based auth is no longer
// needed because the migrated handlers access the shared DB directly.
func SetDefaultToken(_ string) {}

// FindHostIDByIP resolves a host_id from the hosts table by exact IP match.
func FindHostIDByIP(ip string) (string, error) {
	if DB == nil {
		return "", fmt.Errorf("db not initialized")
	}
	var id string
	err := DB.QueryRow(`SELECT id FROM hosts WHERE ip_address=$1`, ip).Scan(&id)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", err
	}
	return id, nil
}

// GetConversationMessages returns the message history for a chat conversation.
func GetConversationMessages(conversationID string) ([]openai.ChatMessage, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	rows, err := DB.Query(`SELECT role, content FROM chat_messages WHERE conversation_id=$1 ORDER BY created_at ASC`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var msgs []openai.ChatMessage
	for rows.Next() {
		var role, content string
		if err := rows.Scan(&role, &content); err != nil {
			continue
		}
		msgs = append(msgs, openai.ChatMessage{Role: role, Content: content})
	}
	return msgs, nil
}

// SaveConversationMessage appends a message to a chat conversation.
func SaveConversationMessage(conversationID, role, content string) error {
	if DB == nil {
		return fmt.Errorf("db not initialized")
	}
	id := uuid.New().String()
	_, err := DB.Exec(`INSERT INTO chat_messages (id, conversation_id, role, content, created_at)
		VALUES ($1,$2,$3,$4,NOW())`, id, conversationID, role, content)
	return err
}

// GetSessionMessages returns the message history for a chat session.
func GetSessionMessages(sessionID string) ([]openai.ChatMessage, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	rows, err := DB.Query(`SELECT role, content FROM chat_session_messages WHERE session_id=$1 ORDER BY created_at ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var msgs []openai.ChatMessage
	for rows.Next() {
		var role, content string
		if err := rows.Scan(&role, &content); err != nil {
			continue
		}
		msgs = append(msgs, openai.ChatMessage{Role: role, Content: content})
	}
	return msgs, nil
}

// GetCommandBlacklist reads the configured command blacklist from the config table.
func GetCommandBlacklist(token string) ([]string, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	var value string
	err := DB.QueryRow(`SELECT value FROM config WHERE key='COMMAND_BLACKLIST'`).Scan(&value)
	if err != nil {
		if err == sql.ErrNoRows {
			return []string{}, nil
		}
		return nil, err
	}
	var blacklist []string
	if err := json.Unmarshal([]byte(value), &blacklist); err != nil {
		return []string{}, nil
	}
	return blacklist, nil
}

// GetInspectTask returns an inspect task row.
func GetInspectTask(taskID string) (map[string]interface{}, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	rows, err := DB.Query(`SELECT id, COALESCE(user_id,''), COALESCE(host_id,''),
		COALESCE(host_name,''), COALESCE(host_ip,''), COALESCE(status,''),
		COALESCE(error,'') FROM inspect_tasks WHERE id=$1`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var task map[string]interface{}
	if rows.Next() {
		var id, userID, hostID, hostName, hostIP, status, e string
		rows.Scan(&id, &userID, &hostID, &hostName, &hostIP, &status, &e)
		task = map[string]interface{}{
			"id": id, "user_id": userID, "host_id": hostID,
			"host_name": hostName, "host_ip": hostIP, "status": status, "error": e,
		}
	}
	if task == nil {
		return nil, sql.ErrNoRows
	}
	return task, nil
}

func queryMapSlice(query string, args ...interface{}) ([]map[string]interface{}, error) {
	if DB == nil {
		return nil, fmt.Errorf("db not initialized")
	}
	rows, err := DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []map[string]interface{}
	for rows.Next() {
		values := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		row := map[string]interface{}{}
		for i, col := range cols {
			switch v := values[i].(type) {
			case nil:
				row[col] = ""
			case []byte:
				row[col] = string(v)
			case time.Time:
				row[col] = v.Format(time.RFC3339)
			default:
				row[col] = v
			}
		}
		out = append(out, row)
	}
	return out, nil
}
