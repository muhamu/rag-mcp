package store

import (
	"sync"
	"time"
)

// DocumentStatus represents the pipeline state of a document.
type DocumentStatus string

const (
	StatusPending    DocumentStatus = "pending"
	StatusProcessing DocumentStatus = "processing"
	StatusChunked    DocumentStatus = "chunked"
	StatusComplete   DocumentStatus = "complete"
	StatusError      DocumentStatus = "error"
)

// Document holds extracted document data in memory.
type Document struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	FilePath  string         `json:"file_path"`
	RawText   string         `json:"raw_text"`
	Status    DocumentStatus `json:"status"`
	Error     string         `json:"error,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Metadata holds extracted document metadata.
type Metadata struct {
	DocumentID string `json:"document_id"`
	PageCount  int    `json:"page_count"`
	Title      string `json:"title"`
	Author     string `json:"author"`
	Language   string `json:"language"`
	WordCount  int    `json:"word_count"`
}

// Chunk represents a single text chunk.
type Chunk struct {
	DocumentID string `json:"document_id"`
	Index      int    `json:"index"`
	Content    string `json:"content"`
	TokenCount int    `json:"token_count"`
}

// Store is a thread-safe in-memory document store.
// In production this would persist to a database.
type Store struct {
	mu        sync.RWMutex
	documents map[string]*Document
	metadata  map[string]*Metadata
	chunks    map[string][]*Chunk
}

var Default = &Store{
	documents: make(map[string]*Document),
	metadata:  make(map[string]*Metadata),
	chunks:    make(map[string][]*Chunk),
}

func (s *Store) SaveDocument(doc *Document) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc.UpdatedAt = time.Now()
	s.documents[doc.ID] = doc
}

func (s *Store) GetDocument(id string) (*Document, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.documents[id]
	return doc, ok
}

func (s *Store) UpdateStatus(id string, status DocumentStatus, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if doc, ok := s.documents[id]; ok {
		doc.Status = status
		doc.Error = errMsg
		doc.UpdatedAt = time.Now()
	}
}

func (s *Store) SaveMetadata(meta *Metadata) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metadata[meta.DocumentID] = meta
}

func (s *Store) GetMetadata(documentID string) (*Metadata, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	meta, ok := s.metadata[documentID]
	return meta, ok
}

func (s *Store) SaveChunks(documentID string, chunks []*Chunk) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chunks[documentID] = chunks
}

func (s *Store) GetChunks(documentID string) ([]*Chunk, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	chunks, ok := s.chunks[documentID]
	return chunks, ok
}
