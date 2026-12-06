package todo

import (
	"context"
	"errors"
	"os"
	"strings"

	"mystdio-deck/internal/synmensis"
)

type repoStorage struct {
	repo synmensis.RepoStore
	name string
}

func repoTodoPath() (string, error) {
	name := strings.TrimSpace(os.Getenv("FORGEJO_TODO_PATH"))
	if name == "" {
		name = "TODO.md"
	}
	if _, err := synmensis.NormalizePath(name); err != nil || synmensis.IsIndexFile(name) || strings.EqualFold(strings.Split(name, "/")[0], "_system") {
		return "", errors.New("FORGEJO_TODO_PATH must be a relative repository file path outside _system")
	}
	return name, nil
}

func NewRepoService(repo synmensis.RepoStore) *Service {
	name := "TODO.md"
	if repo.Mode() == "forgejo" {
		var err error
		name, err = repoTodoPath()
		if err != nil {
			return &Service{configErr: err}
		}
	}
	return &Service{storage: repoStorage{repo: repo, name: name}}
}

func (s repoStorage) Read(ctx context.Context, ifNoneMatch string) (*Document, error) {
	file, err := s.repo.ReadFile(ctx, s.name, ifNoneMatch)
	if s.repo.Mode() == "local" && errors.Is(err, synmensis.ErrNotFound) {
		file, err = s.repo.WriteFile(ctx, s.name, initialMarkdown, "", "todo(deck): initialize TODO.md")
		if errors.Is(err, synmensis.ErrConflict) {
			file, err = s.repo.ReadFile(ctx, s.name, ifNoneMatch)
		}
	}
	doc := asDocument(file)
	if err == nil {
		doc.Content = NormalizeMarkdown(doc.Content)
	}
	return doc, repoError(err)
}

func (s repoStorage) Write(ctx context.Context, content, expectedSHA, message string) (*Document, error) {
	file, err := s.repo.WriteFile(ctx, s.name, content, expectedSHA, message)
	return asDocument(file), repoError(err)
}

func asDocument(file *synmensis.FileDocument) *Document {
	if file == nil {
		return nil
	}
	return &Document{Path: file.Path, Content: file.Content, SHA: file.SHA, Mode: file.Mode, Repo: file.Repo, Branch: file.Branch, UpdatedAt: file.UpdatedAt}
}

func repoError(err error) error {
	switch {
	case errors.Is(err, synmensis.ErrNotFound):
		return ErrDocumentNotFound
	case errors.Is(err, synmensis.ErrConflict):
		return ErrConflict
	case errors.Is(err, synmensis.ErrNotModified):
		return ErrNotModified
	case errors.Is(err, synmensis.ErrContent):
		return ErrInvalidContent
	case errors.Is(err, synmensis.ErrForbidden), errors.Is(err, synmensis.ErrPath), errors.Is(err, synmensis.ErrInvalid):
		return ErrInvalidOperation
	default:
		return err
	}
}
