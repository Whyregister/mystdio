package todo

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"mystdio-deck/internal/synmensis"
)

const afflatusFolder = "afflatus"
const MaxAfflatusBytes = synmensis.MaxContentBytes

type AfflatusService struct {
	dir      string
	repo     synmensis.RepoStore
	setupErr error
}

type AfflatusList struct {
	Items  []string `json:"items"`
	Mode   string   `json:"mode"`
	Repo   string   `json:"repo,omitempty"`
	Branch string   `json:"branch,omitempty"`
}

func NewAfflatusService(dataDir string) *AfflatusService {
	repo, err := synmensis.ConfiguredForgejo()
	if err != nil {
		return &AfflatusService{setupErr: err}
	}
	if repo != nil {
		return NewRepoAfflatusService(repo)
	}
	dir := strings.TrimSpace(os.Getenv("AFFLATUS_DIR"))
	if dir == "" {
		dir = filepath.Join(dataDir, afflatusFolder)
	}
	return &AfflatusService{dir: dir}
}

func NewRepoAfflatusService(repo synmensis.RepoStore) *AfflatusService {
	return &AfflatusService{repo: repo}
}

func (s *AfflatusService) List(ctx context.Context) (AfflatusList, error) {
	list := AfflatusList{Items: []string{}, Mode: "local"}
	if s.setupErr != nil {
		return list, s.setupErr
	}
	if s.repo == nil {
		if err := s.listLocal(ctx, &list.Items); err != nil {
			return list, err
		}
	} else {
		list.Mode = s.repo.Mode()
		list.Repo, list.Branch = s.repo.RepoInfo()
		_, entries, err := s.repo.ListTree(ctx)
		if err != nil {
			return list, repoError(err)
		}
		for _, entry := range entries {
			if !entry.Regular() || !strings.HasPrefix(entry.Path, afflatusFolder+"/") {
				continue
			}
			name := strings.TrimPrefix(entry.Path, afflatusFolder+"/")
			if s.validate(name) == nil {
				list.Items = append(list.Items, name)
			}
		}
	}
	slices.Sort(list.Items)
	return list, nil
}

func (s *AfflatusService) Read(ctx context.Context, name string) (*Document, error) {
	if err := s.validate(name); err != nil {
		return nil, err
	}
	if s.repo == nil {
		return s.readLocal(name)
	}
	doc, err := s.repo.ReadFile(ctx, afflatusFolder+"/"+name, "")
	result := asDocument(doc)
	if result != nil {
		result.Path = name
	}
	return result, repoError(err)
}

func (s *AfflatusService) Write(ctx context.Context, name, content, expectedSHA string) (*Document, error) {
	if err := s.validate(name); err != nil {
		return nil, err
	}
	if len(content) > MaxAfflatusBytes || !utf8.ValidString(content) {
		return nil, ErrInvalidContent
	}
	if s.repo == nil {
		return s.writeLocal(ctx, name, content, expectedSHA)
	}
	message := "note(deck): create " + name
	if expectedSHA != "" {
		current, err := s.Read(ctx, name)
		if err := checkAfflatusRevision(current, err, expectedSHA); err != nil {
			return nil, err
		}
		message = "note(deck): update " + name
	}
	doc, err := s.repo.WriteFile(ctx, afflatusFolder+"/"+name, content, expectedSHA, message)
	result := asDocument(doc)
	if result != nil {
		result.Path = name
	}
	return result, repoError(err)
}

func (s *AfflatusService) Delete(ctx context.Context, name, expectedSHA string) error {
	if err := s.validate(name); err != nil {
		return err
	}
	if expectedSHA == "" {
		return ErrInvalidOperation
	}
	if s.repo == nil {
		return s.deleteLocal(ctx, name, expectedSHA)
	}
	doc, err := s.Read(ctx, name)
	if err := checkAfflatusRevision(doc, err, expectedSHA); err != nil {
		return err
	}
	return repoError(s.repo.DeleteFile(ctx, afflatusFolder+"/"+name, expectedSHA, "note(deck): delete "+name))
}

func checkAfflatusRevision(doc *Document, err error, expectedSHA string) error {
	if err != nil {
		return err
	}
	if doc.SHA != expectedSHA {
		return ErrConflict
	}
	return nil
}

func (s *AfflatusService) validate(name string) error {
	if !fs.ValidPath(name) || !isAfflatusNote(path.Base(name)) {
		return ErrInvalidOperation
	}
	for _, segment := range strings.Split(name, "/") {
		if !validAfflatusSegment(segment) {
			return ErrInvalidOperation
		}
	}
	return s.setupErr
}

func isAfflatusNote(name string) bool {
	return strings.EqualFold(path.Ext(name), ".md") && !synmensis.IsIndexFile(name) && len(name) > 3
}

func validAfflatusSegment(name string) bool {
	_, err := synmensis.NormalizePath(name)
	return err == nil && len(name) <= 255 && !strings.Contains(name, "/")
}
