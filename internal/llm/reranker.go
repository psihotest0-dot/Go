package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Reranker scores passages against a query with a cross-encoder that Lemonade serves at
// /v1/rerank (plan item P165: bge-reranker-v2-m3-GGUF, loaded and pinned beside the chat model).
// It reads the query and each passage together, where the search only compares their vectors and
// words; measured on 2026-12-19 for the books next to a message (P153) it put a passage that lifts
// the answer next to 27 of 42 labelled messages against 23 by the order of the search.
type Reranker struct {
	url    string
	model  string
	client *http.Client
}

// NewReranker is the client of the reranking model named model on the local model's server
// (LLM_BASE_URL, Lemonade's default when empty).
func NewReranker(baseURL, model string) *Reranker {
	return &Reranker{url: BaseURL(baseURL) + "/rerank", model: model, client: &http.Client{}}
}

// rerankRequest is what the reranker is sent.
type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
}

// rerankResponse is the answer of the reranker: the score of each document by its place in the request.
type rerankResponse struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float64 `json:"relevance_score"`
	} `json:"results"`
}

// maxRerankErrorBody bounds what an error answer of the server puts into the error.
const maxRerankErrorBody = 300

// Rerank gives the score of each document for query, in the order of documents (higher fits
// better; the scale is the model's own, often below zero). Every document must get a score: an
// answer that leaves one out is an error, so the caller never ranks by a missing score. The
// deadline is the caller's context.
func (r *Reranker) Rerank(ctx context.Context, query string, documents []string) ([]float64, error) {
	if len(documents) == 0 {
		return nil, nil
	}
	body, err := json.Marshal(rerankRequest{Model: r.model, Query: query, Documents: documents})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the reranker did not answer: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, maxRerankErrorBody))
		return nil, fmt.Errorf("the reranker answered %d: %s", resp.StatusCode, strings.TrimSpace(string(text)))
	}
	var out rerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("the reranker's answer is not JSON: %w", err)
	}
	scores := make([]float64, len(documents))
	seen := make([]bool, len(documents))
	for _, res := range out.Results {
		if res.Index < 0 || res.Index >= len(documents) || seen[res.Index] {
			return nil, fmt.Errorf("the reranker gave a score for document %d of %d", res.Index, len(documents))
		}
		seen[res.Index] = true
		scores[res.Index] = res.RelevanceScore
	}
	for i, ok := range seen {
		if !ok {
			return nil, fmt.Errorf("the reranker gave no score for document %d of %d", i, len(documents))
		}
	}
	return scores, nil
}
