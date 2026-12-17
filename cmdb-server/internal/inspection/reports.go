package inspection

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"cmdb-server/handlers"
)

var reBold = regexp.MustCompile(`\*\*(.+?)\*\*`)

func markdownToHTML(s string) string {
	s = reBold.ReplaceAllString(s, `<strong>$1</strong>`)
	lines := strings.Split(s, "\n")
	var buf []string
	inList := false
	for _, line := range lines {
		reNum := regexp.MustCompile(`^(\d+)\.\s+(.*)`)
		if m := reNum.FindStringSubmatch(line); m != nil {
			if !inList {
				buf = append(buf, "<ol>")
				inList = true
			}
			buf = append(buf, fmt.Sprintf("<li>%s</li>", m[2]))
		} else {
			if inList {
				buf = append(buf, "</ol>")
				inList = false
			}
			buf = append(buf, line)
		}
	}
	if inList {
		buf = append(buf, "</ol>")
	}
	return strings.Join(buf, "\n")
}

// @Summary      获取报告模板列表
// @Description  获取所有检查报告模板
// @Tags         检查报告
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Router       /inspection/report-templates [get]
func listReportTemplates(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(`SELECT id, name, description, type, content, created_by, created_at, updated_at FROM inspection_report_templates ORDER BY created_at DESC`)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	defer rows.Close()

	var items []ReportTemplate
	for rows.Next() {
		var t ReportTemplate
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.Type, &t.Content, &t.CreatedBy, &createdAt, &updatedAt); err != nil {
			jsonError(w, err.Error(), 500)
			return
		}
		t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
		t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
		items = append(items, t)
	}
	if items == nil {
		items = []ReportTemplate{}
	}
	jsonResult(w, map[string]any{"templates": items})
}

// @Summary      创建报告模板
// @Description  创建一条新的检查报告模板
// @Tags         检查报告
// @Accept       json
// @Produce      json
// @Param        body  body  ReportTemplate  true  "报告模板"
// @Success      200  {object}  ReportTemplate
// @Failure      500  {object}  map[string]string
// @Router       /inspection/report-templates [post]
func createReportTemplate(w http.ResponseWriter, r *http.Request) {
	var t ReportTemplate
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if t.Name == "" {
		jsonError(w, "name is required", 400)
		return
	}
	if t.Type == "" {
		t.Type = "html"
	}

	t.ID = uuid.New().String()
	_, err := db.Exec(
		`INSERT INTO inspection_report_templates (id, name, description, type, content, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		t.ID, t.Name, t.Description, t.Type, t.Content, t.CreatedBy,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	t.CreatedAt = nowStr()
	t.UpdatedAt = nowStr()
	jsonResult(w, t)
}

// @Summary      更新报告模板
// @Description  更新一条检查报告模板
// @Tags         检查报告
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "模板ID"
// @Param        body  body  ReportTemplate  true  "报告模板"
// @Success      200  {object}  ReportTemplate
// @Failure      500  {object}  map[string]string
// @Router       /inspection/report-templates/{id} [put]
func updateReportTemplate(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	var t ReportTemplate
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		jsonError(w, "invalid body: "+err.Error(), 400)
		return
	}
	if t.Name == "" {
		jsonError(w, "name is required", 400)
		return
	}

	_, err := db.Exec(
		`UPDATE inspection_report_templates SET name=$1, description=$2, type=$3, content=$4, updated_at=NOW() WHERE id=$5`,
		t.Name, t.Description, t.Type, t.Content, id,
	)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	var createdAt, updatedAt time.Time
	var content string
	err = db.QueryRow(
		`SELECT id, name, description, type, content, created_by, created_at, updated_at FROM inspection_report_templates WHERE id=$1`, id,
	).Scan(&t.ID, &t.Name, &t.Description, &t.Type, &content, &t.CreatedBy, &createdAt, &updatedAt)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	t.Content = content
	t.CreatedAt = createdAt.Format("2006-01-02 15:04:05")
	t.UpdatedAt = updatedAt.Format("2006-01-02 15:04:05")
	jsonResult(w, t)
}

// @Summary      删除报告模板
// @Description  根据模板ID删除检查报告模板
// @Tags         检查报告
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "模板ID"
// @Success      200  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/report-templates/{id} [delete]
func deleteReportTemplate(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	_, err := db.Exec(`DELETE FROM inspection_report_templates WHERE id=$1`, id)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}
	jsonResult(w, map[string]string{"message": "deleted"})
}

// SeedDefaultReportTemplate inserts or updates the default HTML report template.
func SeedDefaultReportTemplate() error {
	defaultContent := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8">
<title>{{ title }}</title>
<!-- 使用系统字体回退，不依赖 Google Fonts 外链，保证无外网环境下报告也能正常渲染 -->
<style>
  :root {
    --bg: #ffffff;
    --bg-subtle: #f8fafc;
    --bg-card: #ffffff;
    --bg-code: #0f172a;
    --border: #e2e8f0;
    --border-hover: #cbd5e1;
    --accent: #0369a1;
    --accent-light: #e0f2fe;
    --accent-warm: #b45309;
    --accent-warm-light: #fef3c7;
    --green: #047857;
    --green-light: #d1fae5;
    --red: #dc2626;
    --red-light: #fee2e2;
    --text-primary: #0f172a;
    --text-secondary: #475569;
    --text-muted: #94a3b8;
    --shadow-sm: 0 1px 3px rgba(15,23,42,0.04), 0 1px 2px rgba(15,23,42,0.03);
    --shadow-md: 0 4px 16px rgba(15,23,42,0.06), 0 1px 3px rgba(15,23,42,0.04);
    --shadow-lg: 0 10px 40px rgba(15,23,42,0.08), 0 2px 6px rgba(15,23,42,0.03);
  }

  * { margin: 0; padding: 0; box-sizing: border-box; }

  body {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    background: var(--bg-subtle);
    color: var(--text-primary);
    min-height: 100vh;
    overflow-x: hidden;
  }

  body::before {
    content: '';
    position: fixed;
    inset: 0;
    background:
      radial-gradient(ellipse 70% 50% at 0% 0%, #0369a106 0%, transparent 60%),
      radial-gradient(ellipse 50% 50% at 100% 100%, #7c3aed04 0%, transparent 50%);
    pointer-events: none;
    z-index: 0;
  }

  .container {
    position: relative;
    z-index: 2;
    max-width: 1120px;
    margin: 0 auto;
    padding: 40px 24px 80px;
  }

  /* ===== TOP BAR ===== */
  .topbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 48px;
    padding-bottom: 24px;
    border-bottom: 1px solid var(--border);
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 12px;
  }

  .brand-icon {
    width: 36px;
    height: 36px;
    border-radius: 10px;
    background: linear-gradient(135deg, #0369a1, #0ea5e9);
    display: flex;
    align-items: center;
    justify-content: center;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 800;
    font-size: 14px;
    color: #fff;
    letter-spacing: -1px;
  }

  .brand-text {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 700;
    font-size: 15px;
    color: var(--text-secondary);
    letter-spacing: 0.05em;
  }

  .topbar-right {
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 12px;
    color: var(--text-muted);
    text-align: right;
    line-height: 1.7;
  }

  .status-live {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--green);
    font-weight: 500;
  }

  .status-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--green);
    box-shadow: 0 0 8px #04785755;
    animation: pulse 2s ease-in-out infinite;
  }

  @keyframes pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.4; }
  }

  /* ===== HERO ===== */
  .hero {
    margin-bottom: 48px;
    opacity: 0;
    animation: fadeUp 0.7s ease forwards;
  }

  .hero-label {
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 11px;
    letter-spacing: 0.2em;
    text-transform: uppercase;
    color: var(--accent);
    margin-bottom: 16px;
  }

  .hero h1 {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-size: 44px;
    font-weight: 800;
    line-height: 1.1;
    letter-spacing: -0.03em;
    color: var(--text-primary);
    margin-bottom: 20px;
  }

  .hero-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 24px;
    margin-top: 8px;
  }

  .hero-meta-item {
    display: flex;
    align-items: center;
    gap: 8px;
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 13px;
    color: var(--text-secondary);
  }

  .hero-meta-item .label {
    color: var(--text-muted);
  }

  .hero-meta-item .value {
    color: var(--text-primary);
    font-weight: 500;
  }

  .dot-sep {
    width: 3px;
    height: 3px;
    border-radius: 50%;
    background: var(--border);
    align-self: center;
  }

  /* ===== KPI STRIP ===== */
  .kpi-strip {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 16px;
    margin-bottom: 48px;
    opacity: 0;
    animation: fadeUp 0.7s ease 0.15s forwards;
  }

  .kpi-card {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 14px;
    padding: 24px;
    position: relative;
    overflow: hidden;
    transition: border-color 0.3s ease, box-shadow 0.3s ease;
    box-shadow: var(--shadow-sm);
  }

  .kpi-card:hover {
    border-color: var(--border-hover);
    box-shadow: var(--shadow-md);
  }

  .kpi-card::before {
    content: '';
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    height: 3px;
  }

  .kpi-card.kpi-green::before { background: var(--green); }
  .kpi-card.kpi-amber::before { background: var(--accent-warm); }
  .kpi-card.kpi-blue::before { background: var(--accent); }
  .kpi-card.kpi-red::before { background: var(--red); }

  .kpi-label {
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 11px;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: var(--text-muted);
    margin-bottom: 10px;
  }

  .kpi-value {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-size: 36px;
    font-weight: 700;
    line-height: 1;
    margin-bottom: 6px;
  }

  .kpi-card.kpi-green .kpi-value { color: var(--green); }
  .kpi-card.kpi-amber .kpi-value { color: var(--accent-warm); }
  .kpi-card.kpi-blue .kpi-value { color: var(--accent); }
  .kpi-card.kpi-red .kpi-value { color: var(--red); }

  .kpi-desc {
    font-size: 12px;
    color: var(--text-muted);
    line-height: 1.5;
  }

  /* ===== SECTIONS ===== */
  .section {
    margin-bottom: 44px;
    opacity: 0;
    animation: fadeUp 0.7s ease 0.3s forwards;
  }

  .section-header {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 20px;
  }

  .section-number {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 800;
    font-size: 12px;
    color: var(--accent);
    width: 28px;
    height: 28px;
    border-radius: 8px;
    background: var(--accent-light);
    display: flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .section-title {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 700;
    font-size: 18px;
    color: var(--text-primary);
    letter-spacing: -0.01em;
  }

  /* ===== INSPECTION ITEMS ===== */
  .insp-grid {
    display: grid;
    gap: 12px;
  }

  .insp-card {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 20px 24px;
    box-shadow: var(--shadow-sm);
    transition: border-color 0.3s ease, box-shadow 0.3s ease;
  }

  .insp-card:hover {
    border-color: var(--border-hover);
    box-shadow: var(--shadow-md);
  }

  .insp-card-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 14px;
  }

  .insp-card-name {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 600;
    font-size: 15px;
    color: var(--text-primary);
  }

  .insp-card-tag {
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 10px;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    padding: 4px 10px;
    border-radius: 6px;
    font-weight: 500;
  }

  .tag-script { background: #ede9fe; color: #7c3aed; }
  .tag-system { background: var(--accent-light); color: var(--accent); }
  .tag-app { background: var(--green-light); color: var(--green); }

  .insp-card-code {
    background: var(--bg-code);
    border-radius: 8px;
    padding: 16px 18px;
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 11.5px;
    line-height: 1.75;
    color: #64748b;
    overflow-x: auto;
    white-space: pre;
    max-height: 180px;
    overflow-y: auto;
    scrollbar-width: thin;
    scrollbar-color: #334155 transparent;
  }

  .insp-card-code::-webkit-scrollbar { width: 5px; height: 5px; }
  .insp-card-code::-webkit-scrollbar-track { background: transparent; }
  .insp-card-code::-webkit-scrollbar-thumb { background: #334155; border-radius: 4px; }

  /* ===== AI FINDINGS ===== */
  .findings-grid {
    display: grid;
    gap: 8px;
  }

  .finding-row {
    display: flex;
    align-items: flex-start;
    gap: 14px;
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 16px 20px;
    box-shadow: var(--shadow-sm);
    transition: border-color 0.3s ease, box-shadow 0.3s ease;
  }

  .finding-row:hover {
    border-color: var(--border-hover);
    box-shadow: var(--shadow-md);
  }

  .finding-severity {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    flex-shrink: 0;
    margin-top: 6px;
  }

  .severity-high {
    background: var(--red);
    box-shadow: 0 0 0 3px var(--red-light);
  }
  .severity-medium {
    background: var(--accent-warm);
    box-shadow: 0 0 0 3px var(--accent-warm-light);
  }
  .severity-ok {
    background: var(--green);
    box-shadow: 0 0 0 3px var(--green-light);
  }

  .finding-body { flex: 1; }

  .finding-title {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 600;
    font-size: 14px;
    color: var(--text-primary);
    margin-bottom: 3px;
  }

  .finding-desc {
    font-size: 12.5px;
    line-height: 1.7;
    color: var(--text-secondary);
  }

  /* ===== AI ANALYSIS RAW ===== */
  .ai-section {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 20px 24px;
    box-shadow: var(--shadow-sm);
  }

  .ai-section h3 {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 600;
    font-size: 15px;
    margin-bottom: 12px;
    color: var(--text-primary);
  }

  .ai-content {
    font-size: 13px;
    line-height: 1.8;
    color: var(--text-secondary);
  }

  .ai-content strong {
    color: var(--text-primary);
    font-weight: 600;
  }

  .ai-content ol,
  .ai-content ul {
    padding-left: 20px;
    margin: 8px 0;
  }

  .ai-content li {
    margin-bottom: 4px;
  }

  /* ===== RECOMMENDATIONS ===== */
  .rec-grid {
    display: grid;
    gap: 12px;
  }

  .rec-card {
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 12px;
    padding: 20px 24px;
    border-left: 3px solid var(--accent);
    box-shadow: var(--shadow-sm);
    transition: border-color 0.3s ease, box-shadow 0.3s ease;
  }

  .rec-card:hover {
    box-shadow: var(--shadow-md);
    border-left-color: var(--accent-warm);
  }

  .rec-card-head {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 10px;
  }

  .rec-card-icon {
    width: 26px;
    height: 26px;
    border-radius: 7px;
    background: var(--accent-light);
    display: flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
  }

  .rec-card-icon svg {
    width: 13px;
    height: 13px;
    stroke: var(--accent);
    fill: none;
    stroke-width: 2.5;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .rec-card-title {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Noto Sans CJK SC', 'Source Han Sans SC', sans-serif;
    font-weight: 600;
    font-size: 14px;
    color: var(--text-primary);
  }

  .rec-card-body {
    font-size: 12.5px;
    line-height: 1.7;
    color: var(--text-secondary);
    margin-bottom: 12px;
  }

  .rec-card-cmd {
    background: var(--bg-code);
    border-radius: 8px;
    padding: 12px 16px;
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 12px;
    color: #38bdf8;
    line-height: 1.7;
    overflow-x: auto;
  }

  .rec-card-cmd code {
    color: #38bdf8;
  }

  /* ===== FOOTER ===== */
  .footer {
    margin-top: 64px;
    padding-top: 24px;
    border-top: 1px solid var(--border);
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 11px;
    color: var(--text-muted);
  }

  .footer-brand {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .footer-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: var(--accent);
    opacity: 0.4;
  }

  /* ===== ANIMATIONS ===== */
  @keyframes fadeUp {
    from { opacity: 0; transform: translateY(24px); }
    to   { opacity: 1; transform: translateY(0); }
  }

  .kpi-card,
  .insp-card,
  .finding-row,
  .rec-card {
    opacity: 0;
    animation: fadeUp 0.5s ease forwards;
  }

  .kpi-card:nth-child(1) { animation-delay: 0.2s; }
  .kpi-card:nth-child(2) { animation-delay: 0.28s; }
  .kpi-card:nth-child(3) { animation-delay: 0.36s; }
  .kpi-card:nth-child(4) { animation-delay: 0.44s; }

  .insp-card:nth-child(1) { animation-delay: 0.35s; }
  .insp-card:nth-child(2) { animation-delay: 0.42s; }
  .insp-card:nth-child(3) { animation-delay: 0.49s; }
  .insp-card:nth-child(4) { animation-delay: 0.56s; }

  .finding-row:nth-child(1) { animation-delay: 0.4s; }
  .finding-row:nth-child(2) { animation-delay: 0.47s; }
  .finding-row:nth-child(3) { animation-delay: 0.54s; }
  .finding-row:nth-child(4) { animation-delay: 0.61s; }
  .finding-row:nth-child(5) { animation-delay: 0.68s; }
  .finding-row:nth-child(6) { animation-delay: 0.75s; }
  .finding-row:nth-child(7) { animation-delay: 0.82s; }
  .finding-row:nth-child(8) { animation-delay: 0.89s; }
  .finding-row:nth-child(9) { animation-delay: 0.96s; }

  .rec-card:nth-child(1) { animation-delay: 0.5s; }
  .rec-card:nth-child(2) { animation-delay: 0.57s; }
  .rec-card:nth-child(3) { animation-delay: 0.64s; }
  .rec-card:nth-child(4) { animation-delay: 0.71s; }
  .rec-card:nth-child(5) { animation-delay: 0.78s; }

  /* ===== RESPONSIVE ===== */
  @media (max-width: 768px) {
    .kpi-strip { grid-template-columns: 1fr 1fr; }
    .hero h1 { font-size: 30px; }
    .hero-meta { gap: 16px; }
    .topbar { flex-direction: column; align-items: flex-start; gap: 12px; }
    .topbar-right { text-align: left; }
    .footer { flex-direction: column; gap: 8px; align-items: flex-start; }
  }

  @media (max-width: 480px) {
    .kpi-strip { grid-template-columns: 1fr; }
    .container { padding: 24px 16px 60px; }
    .hero h1 { font-size: 26px; }
  }
</style>
</head>
<body>

<div class="container">

  <!-- TOP BAR -->
  <div class="topbar">
    <div class="brand">
      <div class="brand-icon">AI</div>
      <div class="brand-text">LINGXI INSPECTION</div>
    </div>
    <div class="topbar-right">
      <div class="status-live"><span class="status-dot"></span> 报告已生成</div>
      <div>{{ generated_at }}</div>
    </div>
  </div>

  <!-- HERO -->
  <div class="hero">
    <div class="hero-label">// inspection report</div>
    <h1>巡检报告 · {{ host_name }}</h1>
    <div class="hero-meta">
      <div class="hero-meta-item">
        <span class="label">任务</span>
        <span class="value">{{ task_name }}</span>
      </div>
      <div class="dot-sep"></div>
      <div class="hero-meta-item">
        <span class="label">主机</span>
        <span class="value">{{ host_name }}</span>
      </div>
      <div class="dot-sep"></div>
      <div class="hero-meta-item">
        <span class="label">执行时间</span>
        <span class="value">{{ check_time }}</span>
      </div>
      <div class="dot-sep"></div>
      <div class="hero-meta-item">
        <span class="label">执行人</span>
        <span class="value">{{ inspector }}</span>
      </div>
      <div class="dot-sep"></div>
      <div class="hero-meta-item">
        <span class="label">状态</span>
        <span class="value" style="color: {{ status_color }};">{{ status_text }}</span>
      </div>
    </div>
  </div>

  <!-- KPI STRIP -->
  {{ kpi_strip }}

  <!-- SECTION: INSPECTION SCRIPTS -->
  <div class="section">
    <div class="section-header">
      <div class="section-number">01</div>
      <div class="section-title">巡检脚本详情</div>
    </div>
    <div class="insp-grid">
      {{ check_items }}
    </div>
  </div>

  <!-- SECTION: AI FINDINGS -->
  <div class="section">
    <div class="section-header">
      <div class="section-number">02</div>
      <div class="section-title">AI 分析结果</div>
    </div>
    <div class="findings-grid">
      {{ findings }}
    </div>
  </div>

  <!-- SECTION: RECOMMENDATIONS -->
  <div class="section">
    <div class="section-header">
      <div class="section-number">03</div>
      <div class="section-title">修复建议</div>
    </div>
    <div class="rec-grid">
      {{ recommendations }}
    </div>
  </div>

  <!-- FOOTER -->
  <div class="footer">
    <div class="footer-brand">
      <div class="footer-dot"></div>
      <span>灵犀 AI 巡检系统自动生成</span>
    </div>
    <div>{{ generated_at }}</div>
  </div>

</div>

</body>
</html>`

	_, err := db.Exec(
		`INSERT INTO inspection_report_templates (id, name, description, type, content, updated_at)
		 VALUES ($1, $2, $3, $4, $5, NOW())
		 ON CONFLICT (id) DO UPDATE SET name=$2, description=$3, type=$4, content=$5, updated_at=NOW()`,
		"default-html", "默认HTML报告", "标准HTML格式，支持自定义样式", "html", defaultContent,
	)
	if err != nil {
		return fmt.Errorf("seed default html template: %w", err)
	}

	customContent := `========================================
  自定义模板 - 内置变量参考
========================================

使用方式：在模板内容中使用 {{ 变量名 }} 即可自动替换为对应值。

---

【基本信息】
{{ title }}        - 报告标题
{{ task_name }}    - 任务名称
{{ host_name }}    - 主机名
{{ host_ip }}      - 主机 IP
{{ target_type }}  - 目标类型
{{ created_by }}   - 创建人
{{ created_at }}   - 创建时间
{{ inspector }}    - 执行人
{{ check_time }}   - 执行时间

【状态与时间】
{{ status }}         - 原始状态
{{ status_text }}    - 状态文本
{{ status_color }}   - 状态颜色
{{ generated_at }}   - 当前时间
{{ date }}           - 当前日期
{{ time }}           - 当前时间
{{ year }}           - 当前年份

【巡检项】
{{ checks }}       - 巡检项 JSON 数组
{{ targets }}      - 目标列表 JSON 数组
{{ check_items }}  - 巡检项 HTML（已渲染的卡片）

【AI 分析】
{{ ai_analysis }}      - AI 分析结果 HTML
{{ findings }}         - AI 发现列表 HTML
{{ recommendations }}  - 修复建议列表 HTML

【指标】
{{ kpi_strip }}    - KPI 指标条 HTML

---

示例：
  {{ title }}
  任务：{{ task_name }}
  主机：{{ host_name }}
  时间：{{ check_time }}
  状态：{{ status_text }}`

	_, err = db.Exec(
		`INSERT INTO inspection_report_templates (id, name, description, type, content, updated_at)
		 VALUES ($1, $2, $3, $4, $5, NOW())
		 ON CONFLICT (id) DO UPDATE SET name=$2, description=$3, type=$4, content=$5, updated_at=NOW()`,
		"default-custom", "默认自定义模板", "列出所有内置变量的使用方式，直接引用{{变量名}}即可", "custom", customContent,
	)
	if err != nil {
		return fmt.Errorf("seed default custom template: %w", err)
	}

	return nil
}

type renderRequest struct {
	TaskID     string `json:"task_id"`
	TemplateID string `json:"template_id"`
	Content    string `json:"content"`
	Type       string `json:"type"`
}

// RenderTaskReport renders an inspection report for the given task using the specified template.
// If content is not empty, it is used as the template instead of loading from DB.
func RenderTaskReport(taskID string, templateID string, content string) (string, error) {
	// load template from DB if template_id is given and no explicit content
	if templateID != "" && content == "" {
		var t ReportTemplate
		err := db.QueryRow(
			`SELECT id, name, description, type, content FROM inspection_report_templates WHERE id=$1`, templateID,
		).Scan(&t.ID, &t.Name, &t.Description, &t.Type, &content)
		if err != nil {
			return "", fmt.Errorf("template not found: %w", err)
		}
	}

	if content == "" {
		return "", fmt.Errorf("no content to render")
	}

	vars := map[string]string{}

	// built-in time vars
	now := time.Now()
	vars["generated_at"] = now.Format("2006-01-02 15:04:05")
	vars["date"] = now.Format("2006-01-02")
	vars["time"] = now.Format("15:04:05")
	vars["year"] = now.Format("2006")

	// load task data if task_id is provided
	if taskID != "" {
		var t InspectionTask
		var createdAt, updatedAt time.Time
		var notifyChannelsStr string
		err := db.QueryRow(
			`SELECT id, name, target_type, targets, config, schedule, status, report_template_id, COALESCE(notify_channels,'[]'), created_by, created_at, updated_at FROM inspection_tasks WHERE id=$1`, taskID,
		).Scan(&t.ID, &t.Name, &t.TargetType, &t.Targets, &t.Config, &t.Schedule, &t.Status, &t.ReportTemplateID, &notifyChannelsStr, &t.CreatedBy, &createdAt, &updatedAt)
		if err != nil {
			return "", fmt.Errorf("task not found: %w", err)
		}

		json.Unmarshal([]byte(notifyChannelsStr), &t.NotifyChannels)
		if t.NotifyChannels == nil {
			t.NotifyChannels = []string{}
		}

		vars["task_name"] = t.Name
		vars["title"] = t.Name
		vars["target_type"] = t.TargetType
		vars["created_by"] = t.CreatedBy
		vars["created_at"] = createdAt.Format("2006-01-02 15:04:05")
		vars["status"] = t.Status

		switch t.Status {
		case "completed", "success":
			vars["status_text"] = "成功"
			vars["status_color"] = "#22c55e"
		case "failed":
			vars["status_text"] = "失败"
			vars["status_color"] = "#ef4444"
		case "running":
			vars["status_text"] = "执行中"
			vars["status_color"] = "#f97316"
		default:
			vars["status_text"] = "待执行"
			vars["status_color"] = "#6b7280"
		}

		// parse targets
		var targets []TargetConfig
		if err := json.Unmarshal([]byte(t.Targets), &targets); err == nil && len(targets) > 0 {
			vars["host_name"] = targets[0].Host
			vars["host_ip"] = targets[0].Host
		}
		targetsJSON, _ := json.Marshal(targets)
		vars["targets"] = string(targetsJSON)

		// parse config for check items
		var checkCount int
		var cfg TaskConfig
		if err := json.Unmarshal([]byte(t.Config), &cfg); err == nil {
			var checkRows []string
			for i, c := range cfg.Checks {
				name := c.Name
				if name == "" {
					name = fmt.Sprintf("巡检项 %d", i+1)
				}
				checkCount++
				// determine tag by command content
				tag := "tag-system"
				tagLabel := "System"
				cmdLower := strings.ToLower(c.Command)
				if strings.Contains(cmdLower, "python") {
					tag = "tag-script"
					tagLabel = "Python"
				} else if strings.Contains(cmdLower, "mysql") || strings.Contains(cmdLower, "redis") || strings.Contains(cmdLower, "web") || strings.Contains(cmdLower, "curl") {
					tag = "tag-app"
					tagLabel = "App"
				}
				checkRows = append(checkRows, fmt.Sprintf(
					`<div class="insp-card"><div class="insp-card-head"><div class="insp-card-name">%s</div><div class="insp-card-tag %s">%s</div></div><div class="insp-card-code">%s</div></div>`,
					html.EscapeString(name), tag, tagLabel, html.EscapeString(c.Command),
				))
			}
			vars["check_items"] = strings.Join(checkRows, "\n")
			checksJSON, _ := json.Marshal(cfg.Checks)
			vars["checks"] = string(checksJSON)
		}

		// load latest run result per target
		var resultPass, resultFail int
		rows, err := db.Query(
			`SELECT DISTINCT ON (target) target, status, output, error_msg, executed_by, ai_analysis, ai_suggestion, created_at FROM inspection_results WHERE task_id=$1 ORDER BY target, created_at DESC`, taskID,
		)
		if err == nil {
			defer rows.Close()
			var analysisParts []string
			var suggestionParts []string
			var findingParts []string
			var firstRunTime time.Time
			for rows.Next() {
				var target, status, output, errorMsg, executedBy, aiAnalysis, aiSuggestion string
				var ca time.Time
				if err := rows.Scan(&target, &status, &output, &errorMsg, &executedBy, &aiAnalysis, &aiSuggestion, &ca); err != nil {
					continue
				}
				output = handlers.RedactPasswordPlaintexts(output)
				errorMsg = handlers.RedactPasswordPlaintexts(errorMsg)
				if status == "success" || status == "completed" {
					resultPass++
				} else {
					resultFail++
				}
				if firstRunTime.IsZero() {
					firstRunTime = ca
					vars["inspector"] = executedBy
					vars["check_time"] = ca.Format("2006-01-02 15:04:05")
				}
				if aiAnalysis != "" {
					analysisParts = append(analysisParts, fmt.Sprintf(
						`<div class="ai-section"><h3>%s</h3><div class="ai-content">%s</div></div>`,
						html.EscapeString(target), markdownToHTML(html.EscapeString(aiAnalysis)),
					))
					// parse individual lines as findings
					reNum := regexp.MustCompile(`^\d+[.、]\s*(?:\*{1,2})?([^*：]+)(?:\*{1,2})?[:：]?\s*(.*)`)
					reDash := regexp.MustCompile(`^[-\*]\s+(?:\*{1,2})?([^*：]+)(?:\*{1,2})?[:：]?\s*(.*)`)
					for _, line := range strings.Split(aiAnalysis, "\n") {
						line = strings.TrimSpace(line)
						if line == "" {
							continue
						}
						var title, desc string
						if m := reNum.FindStringSubmatch(line); m != nil {
							title = m[1]
							desc = m[2]
						} else if m := reDash.FindStringSubmatch(line); m != nil {
							title = m[1]
							desc = m[2]
						} else {
							title = line
							desc = ""
						}
						if desc == "" {
							desc = title
						}
						sev := "severity-medium"
						if strings.Contains(line, "未运行") || strings.Contains(line, "失败") || strings.Contains(line, "告警") || strings.Contains(line, "风险") || strings.Contains(line, "暴力破解") {
							sev = "severity-high"
						} else if strings.Contains(line, "正常") || strings.Contains(line, "无异常") || strings.Contains(line, "OK") {
							sev = "severity-ok"
						}
						findingParts = append(findingParts, fmt.Sprintf(
							`<div class="finding-row"><div class="finding-severity %s"></div><div class="finding-body"><div class="finding-title">%s</div><div class="finding-desc">%s</div></div></div>`,
							sev, html.EscapeString(title), html.EscapeString(desc),
						))
					}
				}
				if aiSuggestion != "" {
					parsedCount := 0
					reTitle := regexp.MustCompile(`^\d+[.、]\s*(?:\*{1,2})?([^*：]+?)(?:\*{1,2})?[:：]?\s*$`)
					reCmd := regexp.MustCompile(`^\s*[-—]\s*命令[:：]\s*` + "`([^`]+)`")
					reDesc := regexp.MustCompile(`^\s*[-—]\s*说明[:：]\s*(.*)`)
					items := strings.Split(aiSuggestion, "\n\n")
					for _, block := range items {
						block = strings.TrimSpace(block)
						if block == "" {
							continue
						}
						lines := strings.Split(block, "\n")
						var rTitle, rCmd, rDesc string
						for _, line := range lines {
							line = strings.TrimSpace(line)
							if line == "" || strings.HasPrefix(line, "```") {
								continue
							}
							if m := reTitle.FindStringSubmatch(line); m != nil && rTitle == "" {
								rTitle = strings.TrimSpace(m[1])
								continue
							}
							if m := reCmd.FindStringSubmatch(line); m != nil && rCmd == "" {
								rCmd = strings.TrimSpace(m[1])
								continue
							}
							if m := reDesc.FindStringSubmatch(line); m != nil && rDesc == "" {
								rDesc = strings.TrimSpace(m[1])
								continue
							}
						}
						if rTitle == "" && rCmd == "" && rDesc == "" {
							continue
						}
						if rTitle == "" {
							rTitle = rDesc
							rDesc = ""
						}
						recHTML := fmt.Sprintf(`<div class="rec-card"><div class="rec-card-head"><div class="rec-card-icon"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor"><path d="M12 9v4m0 4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/></svg></div><div class="rec-card-title">%s</div></div>`, html.EscapeString(rTitle))
						if rDesc != "" {
							recHTML += fmt.Sprintf(`<div class="rec-card-body">%s</div>`, html.EscapeString(rDesc))
						}
						if rCmd != "" {
							recHTML += fmt.Sprintf(`<div class="rec-card-cmd"><code>%s</code></div>`, html.EscapeString(rCmd))
						}
						recHTML += `</div>`
						suggestionParts = append(suggestionParts, recHTML)
						parsedCount++
					}
					if parsedCount == 0 {
						rawHTML := markdownToHTML(html.EscapeString(aiSuggestion))
						recHTML := fmt.Sprintf(`<div class="rec-card"><div class="rec-card-head"><div class="rec-card-icon"><svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor"><path d="M12 9v4m0 4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"/></svg></div><div class="rec-card-title">修复建议</div></div><div class="rec-card-body">%s</div></div>`, rawHTML)
						suggestionParts = append(suggestionParts, recHTML)
					}
				}
			}
			// findings fallback
			if len(findingParts) == 0 {
				findingParts = append(findingParts, fmt.Sprintf(
					`<div class="finding-row"><div class="finding-severity severity-ok"></div><div class="finding-body"><div class="finding-title">巡检完成</div><div class="finding-desc">AI 分析已完成，请查看详细结果。</div></div></div>`,
				))
			}
			vars["findings"] = strings.Join(findingParts, "\n")
			if len(suggestionParts) > 0 {
				vars["recommendations"] = strings.Join(suggestionParts, "\n")
			}
			vars["ai_analysis"] = strings.Join(analysisParts, "\n")
			if vars["ai_analysis"] == "" {
				vars["ai_analysis"] = "<div class=\"ai-content\" style=\"color:#9ca3af;\">暂无 AI 分析结果</div>"
			}
		}

		// kpi strip
		alarmCount := resultFail
		warnCount := 0
		okCount := resultPass
		fixCount := 0
		if alarmCount > 0 {
			fixCount = alarmCount
		}

		var alarmDesc, warnDesc, okDesc, fixDesc string
		alarmColor := "green"
		if alarmCount > 0 {
			alarmDesc = fmt.Sprintf("%d 项异常需要处理", alarmCount)
			alarmColor = "red"
		} else {
			alarmDesc = "无异常"
		}
		if warnCount > 0 {
			warnDesc = fmt.Sprintf("%d 项性能警告", warnCount)
		} else {
			warnDesc = "无性能警告"
		}
		okDesc = fmt.Sprintf("%d 项运行正常", okCount)
		if fixCount > 0 {
			fixDesc = fmt.Sprintf("%d 条修复建议", fixCount)
		} else {
			fixDesc = "无需修复"
		}

		vars["kpi_strip"] = fmt.Sprintf(`<div class="kpi-strip"><div class="kpi-card kpi-%s"><div class="kpi-label">安全告警</div><div class="kpi-value">%d</div><div class="kpi-desc">%s</div></div><div class="kpi-card kpi-amber"><div class="kpi-label">性能警告</div><div class="kpi-value">%d</div><div class="kpi-desc">%s</div></div><div class="kpi-card kpi-green"><div class="kpi-label">正常项</div><div class="kpi-value">%d</div><div class="kpi-desc">%s</div></div><div class="kpi-card kpi-blue"><div class="kpi-label">修复建议</div><div class="kpi-value">%d</div><div class="kpi-desc">%s</div></div></div>`,
			alarmColor, alarmCount, alarmDesc, warnCount, warnDesc, okCount, okDesc, fixCount, fixDesc)
	}

	// fallback defaults for missing vars
	fallbacks := map[string]string{
		"task_name":       "巡检任务",
		"title":           "巡检报告",
		"target_type":     "-",
		"host_name":       "-",
		"host_ip":         "-",
		"created_by":      "-",
		"created_at":      "-",
		"status":          "-",
		"status_text":     "-",
		"status_color":    "#6b7280",
		"check_items":     "<div class=\"insp-card\"><div class=\"insp-card-head\"><div class=\"insp-card-name\">无巡检项</div></div></div>",
		"checks":          "[]",
		"targets":         "[]",
		"inspector":       "-",
		"check_time":      "-",
		"kpi_strip":       "",
		"findings":        "",
		"recommendations": "",
		"ai_analysis":     "<div class=\"ai-content\" style=\"color:#9ca3af;\">暂无 AI 分析结果</div>",
	}
	for k, v := range fallbacks {
		if _, exists := vars[k]; !exists {
			vars[k] = v
		}
	}

	rendered := content

	// final pass: simple string replacement for any remaining {{ var }} patterns
	for k, v := range vars {
		rendered = strings.ReplaceAll(rendered, "{{ "+k+" }}", v)
		rendered = strings.ReplaceAll(rendered, "{{"+k+"}}", v)
	}

	return rendered, nil
}

// @Summary      渲染检查报告
// @Description  根据任务与模板渲染检查报告内容
// @Tags         检查报告
// @Accept       json
// @Produce      json
// @Param        body  body  renderRequest  true  "渲染请求"
// @Success      200  {string}  string
// @Failure      500  {object}  map[string]string
// @Router       /inspection/report-templates/render [post]
func renderReport(w http.ResponseWriter, r *http.Request) {
	var req renderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid body", 400)
		return
	}

	rendered, err := RenderTaskReport(req.TaskID, req.TemplateID, req.Content)
	if err != nil {
		jsonError(w, err.Error(), 500)
		return
	}

	w.Header().Set("Content-Type", "text/html;charset=utf-8")
	w.Write([]byte(rendered))
}
