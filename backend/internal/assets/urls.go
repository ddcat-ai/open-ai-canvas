package assets

import "strings"

func FileURL(id string) string {
	return "/api/resources/" + id + "/file"
}

func IsFileURL(value string) bool {
	return IDFromFileURL(value) != ""
}

func IDFromFileURL(value string) string {
	const prefix = "/api/resources/"
	value = strings.TrimSpace(value)
	index := strings.Index(value, prefix)
	var remainder string
	if index >= 0 {
		remainder = value[index+len(prefix):]
	} else {
		// 团队 URL 仍以资源 ID 标识，读取时必须另行校验当前空间归属。
		const teamPrefix = "/api/teams/"
		teamIndex := strings.Index(value, teamPrefix)
		if teamIndex < 0 {
			return ""
		}
		teamID, resource, ok := strings.Cut(value[teamIndex+len(teamPrefix):], "/workspace/resources/")
		if !ok || ValidID(teamID) == "" {
			return ""
		}
		remainder = resource
	}
	if remainder == "" {
		return ""
	}
	if end := strings.IndexAny(remainder, "/?#"); end >= 0 {
		remainder = remainder[:end]
	}
	return remainder
}

func ResourceID(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "resource:") {
		return ValidID(strings.TrimPrefix(value, "resource:"))
	}
	return ValidID(IDFromFileURL(value))
}

func ValidID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 80 {
		return ""
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '-' && char != '_' {
			return ""
		}
	}
	return value
}
