package main

import (
	"path/filepath"
	"strings"
)

type labels struct{ title, body, save, skip, cancel string }

func display(r request) labels {
	var dest []string
	if r.Target != "env" {
		dest = append(dest, "GitHub Actions / github.com/"+r.Repo)
	}
	if r.Target != "github" {
		dest = append(dest, filepath.Join(r.Directory, r.File))
	}
	if r.Language == "en" {
		return labels{r.Name, "Save or replace the value here?\n" + strings.Join(dest, "\n"), "Save", "Skip", "Cancel"}
	}
	return labels{r.Name, "Сохранить или заменить значение здесь?\n" + strings.Join(dest, "\n"), "Сохранить", "Пропустить", "Отмена"}
}
