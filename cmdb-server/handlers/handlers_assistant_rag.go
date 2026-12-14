package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Phase 3：RAG 知识问答
//   - 知识来源：product_docs（Markdown 文档）
//   - 向量化：embedding-server（POST /v1/embeddings，bge-small-zh-v1.5，dim 512）
//   - 存储：assistant_kb_embeddings（chunk_text + embedding JSONB）
//   - 检索：cosine 相似度（Go 端计算）
// ---------------------------------------------------------------------------

// Embedding 为 embedding 服务的连接配置（复用 AIModelConfig 结构）
var Embedding AIModelConfig

const assistantKBTable = "assistant_kb_embeddings"

const kbDDL = `CREATE TABLE IF NOT EXISTS assistant_kb_embeddings (
	id TEXT PRIMARY KEY,
	doc_id TEXT DEFAULT '',
	doc_title TEXT DEFAULT '',
	chunk_text TEXT NOT NULL,
	embedding JSONB NOT NULL,
	created_at TIMESTAMPTZ DEFAULT NOW()
)`

// kbEmbedding 一条知识块
type kbEmbedding struct {
	ID        string    `json:"id"`
	DocID     string    `json:"doc_id"`
	DocTitle  string    `json:"doc_title"`
	ChunkText string    `json:"chunk_text"`
	Vector    []float64 `json:"vector"`
}

// embeddingService 调用 embedding-server 对一批文本编码，返回二维向量
func embeddingService(ctx context.Context, texts []string) ([][]float64, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	baseURL := strings.TrimRight(Embedding.BaseURL, "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:5006/v1"
	}
	payload, _ := json.Marshal(map[string]any{
		"model": Embedding.Model,
		"input": texts,
	})
	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if Embedding.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+Embedding.APIKey)
	}
	hc := &http.Client{Timeout: 60 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embedding call: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("embedding http %d", resp.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	data, _ := raw["data"].([]any)
	out := make([][]float64, 0, len(data))
	for _, it := range data {
		m, _ := it.(map[string]any)
		emb, _ := m["embedding"].([]any)
		var vec []float64
		for _, v := range emb {
			if f, ok := v.(float64); ok {
				vec = append(vec, f)
			}
		}
		// 兜底：若不是 float64 数组则直接落库 JSONB（由 JSONB 数组反序列化出）
		if len(vec) == 0 {
			rawJSON, _ := json.Marshal(emb)
			var f2 []float64
			json.Unmarshal(rawJSON, &f2)
			vec = f2
		}
		out = append(out, vec)
	}
	return out, nil
}

// splitKBDoc 将文档正文切分成带重叠的文本块
func splitKBDoc(text string, size, overlap int) []string {
	if size <= 0 {
		size = 400
	}
	if overlap < 0 {
		overlap = 50
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	runes := []rune(text)
	if len(runes) <= size {
		return []string{text}
	}
	var chunks []string
	step := size - overlap
	for i := 0; i < len(runes); i += step {
		end := i + size
		if end > len(runes) {
			end = len(runes)
		}
		c := strings.TrimSpace(string(runes[i:end]))
		if c != "" {
			chunks = append(chunks, c)
		}
		if end == len(runes) {
			break
		}
	}
	return chunks
}

// indexAssistantKB 重建知识库向量：从 product_docs 读取全部文档并分块嵌入。
// 返回索引的块数。可在启动或知识库变化时调用。
func indexAssistantKB(ctx context.Context) (int, error) {
	if _, err := DB.Exec(kbDDL); err != nil {
		return 0, err
	}
	rows, err := DB.QueryContext(ctx, `SELECT id, title, content FROM product_docs`)
	if err != nil {
		return 0, err
	}
	type doc struct{ id, title, content string }
	var docs []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.title, &d.content); err != nil {
			continue
		}
		docs = append(docs, d)
	}
	rows.Close()

	var chunks []kbEmbedding
	for _, d := range docs {
		for i, c := range splitKBDoc(d.content, 400, 60) {
			chunks = append(chunks, kbEmbedding{
				ID:        d.id + "_" + fmt.Sprint(i),
				DocID:     d.id,
				DocTitle:  d.title,
				ChunkText: c,
			})
		}
	}
	if len(chunks) == 0 {
		return 0, nil
	}

	// 分批编码（每批 32 条）
	const batchSize = 32
	var texts []string
	var startIdx []int
	for i, c := range chunks {
		texts = append(texts, c.ChunkText)
		startIdx = append(startIdx, i)
		if len(texts) == batchSize || i == len(chunks)-1 {
			vecs, err := embeddingService(ctx, texts)
			if err != nil {
				return 0, err
			}
			for j, vec := range vecs {
				chunks[startIdx[j]].Vector = vec
			}
			texts = texts[:0]
			startIdx = startIdx[:0]
		}
	}

	// 重建表
	if _, err := DB.ExecContext(ctx, `TRUNCATE assistant_kb_embeddings`); err != nil {
		return 0, err
	}
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO assistant_kb_embeddings (id, doc_id, doc_title, chunk_text, embedding) VALUES ($1,$2,$3,$4,$5)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	inserted := 0
	for _, c := range chunks {
		if len(c.Vector) == 0 {
			continue
		}
		vecJSON, _ := json.Marshal(c.Vector)
		if _, err := stmt.ExecContext(ctx, c.ID, c.DocID, c.DocTitle, c.ChunkText, string(vecJSON)); err != nil {
			continue
		}
		inserted++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

// ensureKBIndexed 若知识库表为空则触发一次索引（幂等）
func ensureKBIndexed(ctx context.Context) {
	if Embedding.BaseURL == "" {
		return
	}
	var n int
	_ = DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM assistant_kb_embeddings`).Scan(&n)
	if n == 0 {
		if _, err := indexAssistantKB(ctx); err != nil {
			return
		}
	}
}

// cosineSim 计算两个等长向量的余弦相似度
func cosineSim(a, b []float64) float64 {
	var dot, na, nb float64
	for i := 0; i < len(a) && i < len(b); i++ {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// toolSearchDocs 检索与查询最相关的知识块，返回 markdown 文本给 LLM。
func toolSearchDocs(query string, topK int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if topK <= 0 {
		topK = 3
	}
	if topK > 5 {
		topK = 5
	}
	if strings.TrimSpace(query) == "" {
		return "缺少查询内容。"
	}

	// 快速检查知识库是否有数据，无数据直接快速返回，避免无效向量化耗时
	var count int
	_ = DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM assistant_kb_embeddings`).Scan(&count)
	if count == 0 {
		return "知识库中暂未收录相关文档。"
	}

	ensureKBIndexed(ctx)

	qvecs, err := embeddingService(ctx, []string{query})
	if err != nil || len(qvecs) == 0 {
		return "向量化查询失败: " + embedErrStr(err)
	}
	qvec := qvecs[0]

	rows, err := DB.QueryContext(ctx, `SELECT doc_id, doc_title, chunk_text, embedding FROM assistant_kb_embeddings`)
	if err != nil {
		return "知识库检索失败: " + err.Error()
	}
	defer rows.Close()

	type hit struct {
		title string
		text  string
		score float64
	}
	var hits []hit
	for rows.Next() {
		var docid, title, text, embJSON string
		if err := rows.Scan(&docid, &title, &text, &embJSON); err == nil {
			var vec []float64
			json.Unmarshal([]byte(embJSON), &vec)
			if len(vec) == 0 {
				continue
			}
			hits = append(hits, hit{title: title, text: text, score: cosineSim(qvec, vec)})
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	if len(hits) == 0 {
		return "知识库中没有找到相关内容。"
	}
	var sb strings.Builder
	sb.WriteString("根据内部知识库，找到以下相关内容（用于回答用户问题）：\n\n")
	for i, h := range hits {
		sb.WriteString(fmt.Sprintf("[%d] 《%s》\n%s\n\n", i+1, h.title, h.text))
	}
	return sb.String()
}

func embedErrStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// IndexSingleDocVector 对单篇文档进行增量切片、向量化并存入向量库
func IndexSingleDocVector(docID, title, content string) error {
	if DB == nil || strings.TrimSpace(content) == "" {
		return nil
	}
	if _, err := DB.Exec(kbDDL); err != nil {
		return err
	}
	// 先清理该文档历史切片
	_, _ = DB.Exec(`DELETE FROM assistant_kb_embeddings WHERE doc_id=$1`, docID)

	chunks := splitKBDoc(content, 400, 60)
	if len(chunks) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	vecs, err := embeddingService(ctx, chunks)
	if err != nil {
		return err
	}

	for i, c := range chunks {
		if i >= len(vecs) || len(vecs[i]) == 0 {
			continue
		}
		vecJSON, _ := json.Marshal(vecs[i])
		chunkID := fmt.Sprintf("%s_%d", docID, i)
		_, _ = DB.Exec(`INSERT INTO assistant_kb_embeddings (id, doc_id, doc_title, chunk_text, embedding) VALUES ($1,$2,$3,$4,$5)`,
			chunkID, docID, title, c, string(vecJSON))
	}
	return nil
}

// DeleteDocVector 从向量库中删除指定文档的所有切片
func DeleteDocVector(docID string) error {
	if DB == nil || docID == "" {
		return nil
	}
	_, err := DB.Exec(`DELETE FROM assistant_kb_embeddings WHERE doc_id=$1`, docID)
	return err
}
