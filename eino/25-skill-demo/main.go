package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/skill"
	"github.com/cloudwego/eino/schema"
)

// eino 框架 adk 之 skill 示例

func main() {
	if err := runDemo(context.Background()); err != nil {
		log.Fatalf("runDemo failed, err:%v", err)
	}
}

func runDemo(ctx context.Context) error {
	// 1. 创建 ChatModel
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return err
	}

	// 2. Discovery：Backend 只向模型展示 Skill 的 name 和 description
	backend, err := newSkillBackend(ctx)
	if err != nil {
		return err
	}
	frontMatters, err := backend.List(ctx)
	if err != nil {
		return err
	}
	for _, frontMatter := range frontMatters {
		fmt.Printf("<发现 Skill> %s：%s\n", frontMatter.Name, frontMatter.Description)
	}

	// 3. Activation：Skill Middleware 为 Agent 注入 load_skill 工具
	toolName := "load_skill"
	skillMiddleware, err := skill.NewMiddleware(ctx, &skill.Config{
		Backend:       backend,
		SkillToolName: &toolName,
	})
	if err != nil {
		return err
	}

	// 4. Execution：模型加载匹配的 SKILL.md，再按照其中的步骤回答
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:          "skill_assistant",
		Description:   "按需加载运维 Skill 并回答问题。",
		Instruction:   `先判断任务是否匹配可用 Skill；匹配时先调用 load_skill，再严格按照加载的流程回答。`,
		Model:         chatModel,
		MaxIterations: 5,
		Handlers: []adk.ChatModelAgentMiddleware{
			skillMiddleware,
		},
	})
	if err != nil {
		return err
	}

	// 5. 运行并观察 Skill 的发现、激活和执行
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: true})
	events := runner.Query(ctx, "支付服务错误率升到 18%，请按生产事故流程给出处置建议。")
	for {
		event, ok := events.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			return event.Err
		}
		if err := printEvent(event); err != nil {
			return err
		}
	}
	return nil
}

func printEvent(event *adk.AgentEvent) error {
	if event.Output == nil || event.Output.MessageOutput == nil {
		return nil
	}
	message, err := event.Output.MessageOutput.GetMessage()
	if err != nil || message == nil {
		return err
	}
	for _, call := range message.ToolCalls {
		fmt.Printf("<模型激活 Skill> %s %s\n", call.Function.Name, call.Function.Arguments)
	}
	if message.Role == schema.Tool {
		fmt.Println("<Skill 内容已加载到对话上下文>")
	}
	if message.Role == schema.Assistant && len(message.ToolCalls) == 0 && message.Content != "" {
		fmt.Printf("<助手> %s\n", message.Content)
	}
	return nil
}
