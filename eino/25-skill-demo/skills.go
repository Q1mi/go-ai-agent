package main

import (
	"context"
	"embed"
	"fmt"

	"github.com/cloudwego/eino/adk/filesystem"
	"github.com/cloudwego/eino/adk/middlewares/skill"
)

//go:embed skills/*/SKILL.md
var skillFiles embed.FS

// newSkillBackend 把两个 SKILL.md 放入 Eino 文件系统，再使用官方 Backend 解析。
func newSkillBackend(ctx context.Context) (skill.Backend, error) {
	memory := filesystem.NewInMemoryBackend()
	directories, err := skillFiles.ReadDir("skills")
	if err != nil {
		return nil, err
	}
	for _, directory := range directories {
		if !directory.IsDir() {
			continue
		}
		name := directory.Name()
		content, err := skillFiles.ReadFile("skills/" + name + "/SKILL.md")
		if err != nil {
			return nil, err
		}
		if err := memory.Write(ctx, &filesystem.WriteRequest{
			FilePath: "/skills/" + name + "/SKILL.md",
			Content:  string(content),
		}); err != nil {
			return nil, fmt.Errorf("load skill %s: %w", name, err)
		}
	}
	return skill.NewBackendFromFilesystem(ctx, &skill.BackendFromFilesystemConfig{
		Backend: memory,
		BaseDir: "/skills",
	})
}
