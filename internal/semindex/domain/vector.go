package domain

import (
	"encoding/binary"
	"math"
	"sort"
)

// DefaultRRFK is the standard Reciprocal Rank Fusion smoothing constant (DD-040, REQ-IDX-003).
const DefaultRRFK = 60.0

// Normalize returns a unit-length copy of v. If v has zero norm, a zero copy is returned.
func Normalize(v []float32) []float32 {
	out := make([]float32, len(v))
	if len(v) == 0 {
		return out
	}
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm == 0 || math.IsNaN(norm) || math.IsInf(norm, 0) {
		return out
	}
	inv := float32(1.0 / norm)
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

// EncodeVector serializes a float32 slice as little-endian bytes for SQLite BLOB storage.
func EncodeVector(v []float32) []byte {
	if len(v) == 0 {
		return nil
	}
	buf := make([]byte, len(v)*4)
	for i, x := range v {
		binary.LittleEndian.PutUint32(buf[i*4:(i+1)*4], math.Float32bits(x))
	}
	return buf
}

// DecodeVector deserializes a little-endian float32 BLOB back into a slice.
func DecodeVector(b []byte) []float32 {
	if len(b) == 0 || len(b)%4 != 0 {
		return nil
	}
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))
	}
	return out
}

// Cosine computes the dot product of two unit-normalized vectors (cosine similarity).
// Returns 0 if dimensions mismatch or either vector is empty.
func Cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
	}
	if math.IsNaN(dot) || math.IsInf(dot, 0) {
		return 0
	}
	return dot
}

// RankedID pairs a chunk row ID with its fused relevance score.
type RankedID struct {
	ID    int64
	Score float64
}

// FuseRRF combines ordered lexical and vector chunk ID rankings via Reciprocal Rank Fusion
// (`1 / (k + rank)`), breaking ties deterministically by ascending ID.
func FuseRRF(lexicalIDs, vectorIDs []int64, k float64) []RankedID {
	if k <= 0 {
		k = DefaultRRFK
	}
	scores := make(map[int64]float64, len(lexicalIDs)+len(vectorIDs))
	for rank, id := range lexicalIDs {
		scores[id] += 1.0 / (k + float64(rank+1))
	}
	for rank, id := range vectorIDs {
		scores[id] += 1.0 / (k + float64(rank+1))
	}
	out := make([]RankedID, 0, len(scores))
	for id, sc := range scores {
		out = append(out, RankedID{ID: id, Score: sc})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].ID < out[j].ID
		}
		return out[i].Score > out[j].Score
	})
	return out
}
