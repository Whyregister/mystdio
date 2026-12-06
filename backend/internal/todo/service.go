package todo

import (
	"context"
	"errors"
	"mystdio-deck/internal/synmensis"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxContentBytes = 512 << 10

type Service struct {
	storage   storage
	configErr error
}

func NewService(dataDir string) *Service {
	forgejo, err := synmensis.ConfiguredForgejo()
	if err != nil {
		return &Service{configErr: err}
	}
	if forgejo != nil {
		return NewRepoService(forgejo)
	}
	return &Service{storage: localStorage{path: filepath.Join(dataDir, "todo.md")}}
}

func (s *Service) Get(ctx context.Context, ifNoneMatch string) (*Document, error) {
	if s.configErr != nil {
		return nil, s.configErr
	}
	return s.storage.Read(ctx, ifNoneMatch)
}

func (s *Service) ApplyOps(ctx context.Context, expectedSHA string, ops []Operation) (*Document, error) {
	if err := validateOperations(ops); err != nil {
		return nil, err
	}
	doc, err := s.Get(ctx, "")
	if err != nil {
		return nil, err
	}
	message := commitMessage(ops)
	if expectedSHA != "" && doc.SHA != expectedSHA {
		return s.replay(ctx, ops, message)
	}

	updated, err := applyOperations(doc.Content, ops)
	if err != nil {
		return nil, err
	}
	saved, err := s.storage.Write(ctx, updated, doc.SHA, message)
	if errors.Is(err, ErrConflict) {
		return s.replay(ctx, ops, message)
	}
	return saved, err
}

func (s *Service) replay(ctx context.Context, ops []Operation, message string) (*Document, error) {
	latest, err := s.Get(ctx, "")
	if err != nil {
		return nil, err
	}
	updated, err := applyOperations(latest.Content, ops)
	if err != nil {
		return latest, ErrConflict
	}
	saved, err := s.storage.Write(ctx, updated, latest.SHA, message)
	if errors.Is(err, ErrConflict) {
		return s.conflict(ctx)
	}
	return saved, err
}

func (s *Service) SaveRaw(ctx context.Context, content, expectedSHA, message string) (*Document, error) {
	if len(content) > maxContentBytes || !utf8.ValidString(content) {
		return nil, ErrInvalidContent
	}
	if s.configErr != nil {
		return nil, s.configErr
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "todo(deck): edit TODO.md"
	}
	saved, err := s.storage.Write(ctx, NormalizeMarkdown(content), expectedSHA, message)
	if errors.Is(err, ErrConflict) {
		return s.conflict(ctx)
	}
	return saved, err
}

func (s *Service) conflict(ctx context.Context) (*Document, error) {
	latest, err := s.Get(ctx, "")
	if err != nil {
		return nil, err
	}
	return latest, ErrConflict
}
