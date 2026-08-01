package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/flow/agent"
	"github.com/cloudwego/eino/flow/agent/multiagent/host"
	"github.com/cloudwego/eino/schema"
)

// 创建多个工具

func newCourseSpecialist() *host.Specialist {
	return &host.Specialist{
		AgentMeta: host.AgentMeta{
			Name:        "course_specialist",
			IntendedUse: "回答课程名称、教师、上课时间和教室相关问题",
		},
		Invokable: func(ctx context.Context, input []*schema.Message, opts ...agent.AgentOption) (output *schema.Message, err error) {
			// 具体逻辑
			fmt.Printf("[课程专家]收到了问题：%s\n", lastMessageContent(input))
			// mock 一个结果返回给大模型
			return &schema.Message{
				Role:    schema.Assistant,
				Content: "课程专家：Eino框架项目实战课程由李老师授课，上课时间为周六 14:00-16:00, 教室为：B站-七米课程",
			}, nil
		},
	}
}

func newLibrarySpecialist() *host.Specialist {
	return &host.Specialist{
		AgentMeta: host.AgentMeta{
			Name:        "library_specialist",
			IntendedUse: "回答图书馆开放时间、闭馆事件及借阅图书规则相关问题",
		},
		Invokable: func(ctx context.Context, input []*schema.Message, opts ...agent.AgentOption) (output *schema.Message, err error) {
			// 具体逻辑
			fmt.Printf("[图书馆专家]收到了问题：%s\n", lastMessageContent(input))
			// mock 一个结果返回给大模型
			return &schema.Message{
				Role:    schema.Assistant,
				Content: "图书馆专家：本图书馆每周六 09:00-18:00 开放，17:30之后停止入馆。",
			}, nil
		},
	}
}

func lastMessageContent(messages []*schema.Message) string {
	if len(messages) == 0 || messages[len(messages)-1] == nil {
		return ""
	}
	return messages[len(messages)-1].Content
}
