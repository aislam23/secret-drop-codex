package main

import (
	"path/filepath"
	"strings"
	"time"
)

type labels struct{ title, body, save, skip, cancel string }

func (r request) inputTimeout() time.Duration {
	if len(r.fields()) > 1 {
		return 4 * time.Minute
	}
	return 50 * time.Second
}

func display(r request) labels {
	var dest []string
	if r.Target != "env" {
		dest = append(dest, "GitHub Actions / github.com/"+r.Repo)
	}
	if r.Target != "github" {
		dest = append(dest, filepath.Join(r.Directory, r.File))
	}
	where := strings.Join(dest, "\n")
	if len(r.fields()) > 1 {
		if r.Language == "en" {
			return labels{"Save credentials", "Save or replace all values here?\n" + where, "Save all", "", "Cancel"}
		}
		return labels{"Сохранение ключей", "Сохранить или заменить все значения здесь?\n" + where, "Сохранить всё", "", "Отмена"}
	}
	if r.Language == "en" {
		return labels{r.Name, "Save or replace the value here?\n" + where, "Save", "Skip", "Cancel"}
	}
	return labels{r.Name, "Сохранить или заменить значение здесь?\n" + where, "Сохранить", "Пропустить", "Отмена"}
}
