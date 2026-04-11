package chunker

import (
	"strings"
	"unicode"
)

// Chunk represents a single text segment.
type Chunk struct {
	Index      int    `json:"index"`
	Content    string `json:"content"`
	TokenCount int    `json:"token_count"`
}

// Options configures the sliding-window chunker.
type Options struct {
	// ChunkSize is the target number of tokens per chunk (default 512).
	ChunkSize int
	// Overlap is the number of tokens shared between consecutive chunks (default 64).
	Overlap int
}

func defaultOptions() Options {
	return Options{ChunkSize: 512, Overlap: 64}
}

// SplitIntoChunks divides text into overlapping chunks using a sliding window.
// Token count is approximated as the number of whitespace-separated words
// (quick & dependency-free). Replace with a real tokeniser for production.
func SplitIntoChunks(text string, opts *Options) []Chunk {
	if opts == nil {
		o := defaultOptions()
		opts = &o
	}
	if opts.ChunkSize <= 0 {
		opts.ChunkSize = 512
	}
	if opts.Overlap < 0 || opts.Overlap >= opts.ChunkSize {
		opts.Overlap = 64
	}

	words := tokenize(text)
	if len(words) == 0 {
		return nil
	}

	var chunks []Chunk
	step := opts.ChunkSize - opts.Overlap
	if step <= 0 {
		step = 1
	}

	for start := 0; start < len(words); start += step {
		end := start + opts.ChunkSize
		if end > len(words) {
			end = len(words)
		}

		content := strings.Join(words[start:end], " ")
		chunks = append(chunks, Chunk{
			Index:      len(chunks),
			Content:    content,
			TokenCount: end - start,
		})

		if end == len(words) {
			break
		}
	}

	return chunks
}

// tokenize splits text into words, normalising whitespace.
func tokenize(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r)
	})
}

// EstimateTokens gives a rough token count using the word approximation.
func EstimateTokens(text string) int {
	return len(tokenize(text))
}
