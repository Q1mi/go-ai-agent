package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/flow/agent/multiagent/host"
	"github.com/cloudwego/eino/schema"
)

// eino 框架 flow 之 host-multi-agent

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatalf("run failed, err:%v", err)
	}
}

func run(ctx context.Context) error {
	// Host 模型需要 Function Calling 能力，因为每个 Specialist 会注册成一个可选工具。
	hostModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}

	multiAgent, err := host.NewMultiAgent(ctx, &host.MultiAgentConfig{
		Name: "query_service",
		Host: host.Host{
			ToolCallingModel: hostModel,
			SystemPrompt: "你是校园服务台 Host, 只负责把问题移交给合适的专家，禁止自行回答" +
				"课程、上课时间、教师和教室相关问题调用 course_specialist; 图书馆开放相关问题调用 library_specialist；" +
				"一个问题包含多个领域时，同时调用所有匹配的专家。调用专家时不要输出额外的文字。",
		},
		Specialists: []*host.Specialist{
			newCourseSpecialist(),
			newLibrarySpecialist(),
		},
	})
	if err != nil {
		return fmt.Errorf("newMultiAgent failed, err:%w", err)
	}

	// 调用
	query := "请同时告诉我 Eino 框架实战课的上课老师，以及图书馆的闭馆时间。"

	answer, err := multiAgent.Generate(
		ctx,
		[]*schema.Message{schema.UserMessage(query)},
		host.WithAgentCallbacks(handoffLogger{}),
	)
	if err != nil {
		return fmt.Errorf("Generate failed, err:%w", err)
	}
	fmt.Printf("最终回答：%s\n", answer.Content)
	return nil
}

type handoffLogger struct{}

func (handoffLogger) OnHandOff(ctx context.Context, info *host.HandOffInfo) context.Context {
	fmt.Printf("[handoff] 转交给 %s ,参数：%s\n", info.ToAgentName, info.Argument)
	return ctx
}
