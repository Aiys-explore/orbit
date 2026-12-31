package server

import "strings"

// Only open a globally unique title. A project helps locate a collapsed group,
// but cannot disambiguate the final heading of two identically named chats.
type miniJumpTarget struct {
	Title, Directory, Project string
}

func miniTarget(id string) miniJumpTarget {
	rows, err := sqliteRows(minimaxStateDBPath(),
		"SELECT s.session_id, s.title, s.workspace_dir, p.display_name, s.archived, s.visibility, s.session_kind FROM local_runtime_sessions s LEFT JOIN local_runtime_projects p ON p.project_id=s.project_id", 7)
	if err != nil {
		// Older clients expose titles only. Do not infer a project or search.
		return miniJumpTarget{Title: uniqueMiniTitle(id, minimaxSessionTitles())}
	}
	var target miniJumpTarget
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row[0]] = strings.TrimSpace(row[1])
		if row[0] == id && row[4] == "0" && row[5] == "visible" && row[6] == "conversation" {
			target = miniJumpTarget{names[id], strings.TrimSpace(row[2]), strings.TrimSpace(row[3])}
		}
	}
	if uniqueMiniTitle(id, names) == "" {
		return miniJumpTarget{}
	}
	return target
}
