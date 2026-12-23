package rag

import (
	"math"
)

// CosineSimilarity computes the cosine similarity between two vectors.
// Returns 0.0 if either vector has zero norm (zero division guard).
// Handles mismatched lengths by computing up to min(len(a), len(b)).
func CosineSimilarity(a, b []float32) float32 {
	if len(a) == 0 || len(b) == 0 {
		return 0.0
	}

	// Use minimum length to handle mismatched dimensions gracefully
	minLen := len(a)
	if len(b) < minLen {
		minLen = len(b)
	}

	var dotProduct, normA, normB float32

	for i := 0; i < minLen; i++ {
		dotProduct += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}

	// Zero division guard
	if normA == 0 || normB == 0 {
		return 0.0
	}

	return dotProduct / (float32(math.Sqrt(float64(normA))) * float32(math.Sqrt(float64(normB))))
}

// normalizeVector performs L2 normalization on a vector.
// Returns a new normalized vector; does not modify the input.
func normalizeVector(v []float32) []float32 {
	if len(v) == 0 {
		return []float32{}
	}

	var norm float32
	for _, val := range v {
		norm += val * val
	}

	if norm == 0 {
		// Return a copy of the input to avoid modifying original
		result := make([]float32, len(v))
		copy(result, v)
		return result
	}

	norm = float32(math.Sqrt(float64(norm)))
	result := make([]float32, len(v))
	for i, val := range v {
		result[i] = val / norm
	}

	return result
}
