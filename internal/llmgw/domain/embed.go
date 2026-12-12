package domain

// EmbedRequest asks an EmbeddingProvider to vectorize one or more redacted texts (DD-040, REQ-IDX-002).
type EmbedRequest struct {
	Model  string
	Inputs []string
}

// EmbedResponse returns unit-length or raw float32 vectors in exact correspondence with Inputs.
type EmbedResponse struct {
	Model       string
	Provider    string
	Vectors     [][]float32
	InputTokens int64
}
