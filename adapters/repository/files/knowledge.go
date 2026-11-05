package files

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
	"supportai/internal/model"
)

func (s *Store) loadKnowledge(source fs.FS) error {
	err := fs.WalkDir(source, "knowledge", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("knowledge symlinks are not supported")
		}
		if entry.IsDir() || path.Ext(name) != ".md" {
			return nil
		}
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		if len(b) > 64<<10 {
			return fmt.Errorf("knowledge file too large")
		}
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		title := strings.TrimSpace(strings.TrimPrefix(lines[0], "# "))
		summary := ""
		for _, line := range lines[1:] {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				summary = line
				break
			}
		}
		id := strings.TrimPrefix(name, "knowledge/")
		topic := path.Dir(id)
		if topic == "." {
			topic = ""
		}
		s.documents[id] = model.Document{ID: id, Topic: topic, Title: title, Summary: summary, Content: string(b)}
		return nil
	})
	if err != nil {
		return fmt.Errorf("load knowledge: %w", err)
	}
	if len(s.documents) == 0 {
		return fmt.Errorf("knowledge catalog is empty")
	}
	return nil
}
