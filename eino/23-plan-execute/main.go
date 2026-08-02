package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/planexecute"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 框架 adk 之 plan-execute agent

/*
Plan-Execute：适合“计划必须清晰可见”的任务
Plan-Execute 内部通常由三个角色组成：
Planner：根据目标生成结构化计划。
Executor：执行当前第一个未完成步骤。
Replanner：检查结果，更新计划或者结束任务。
它适合：
每一步都需要记录和审计。
后续步骤依赖前一步结果。
执行过程中经常需要修订计划。
调研、数据分析、运维流程、复杂业务办理。
需要向用户展示“准备做什么、已经做了什么”。
*/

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

	// 2. 准备 Executor 可以调用的工具
	tools, err := newDemoTools()
	if err != nil {
		return err
	}

	// 3. 分别创建 Planner、Executor 和 Replanner
	planner, err := planexecute.NewPlanner(ctx, &planexecute.PlannerConfig{
		ToolCallingChatModel: chatModel,
	})
	if err != nil {
		return err
	}
	executor, err := planexecute.NewExecutor(ctx, &planexecute.ExecutorConfig{
		Model: chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{Tools: tools},
		},
		MaxIterations: 4,
	})
	if err != nil {
		return err
	}
	replanner, err := planexecute.NewReplanner(ctx, &planexecute.ReplannerConfig{
		ChatModel: chatModel,
	})
	if err != nil {
		return err
	}

	// 4. 组合成“计划 → 执行 → 重规划”Agent
	agent, err := planexecute.New(ctx, &planexecute.Config{
		Planner:       planner,
		Executor:      executor,
		Replanner:     replanner,
		MaxIterations: 6,
	})
	if err != nil {
		return err
	}

	// 5. 运行任务，观察计划如何根据天气结果动态调整
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: true})
	question := "为 3 人规划 2026-08-08 北京半日团建，预算 600 元。先查询天气；天气不适合户外时必须改为室内活动；最后给出包含费用和理由的方案。"
	events := runner.Query(ctx, question)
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
	if event == nil || event.Output == nil || event.Output.MessageOutput == nil {
		return nil
	}
	message, err := event.Output.MessageOutput.GetMessage()
	if err != nil || message == nil {
		return err
	}

	for _, call := range message.ToolCalls {
		fmt.Printf("<%s 调用工具> %s %s\n", event.AgentName, call.Function.Name, call.Function.Arguments)
	}
	if message.Role == schema.Tool {
		fmt.Printf("<工具返回> %s\n", message.Content)
		return nil
	}

	content := strings.TrimSpace(message.Content)
	if message.Role != schema.Assistant || content == "" {
		return nil
	}
	switch event.AgentName {
	case "planner":
		fmt.Printf("<Planner 初始计划> %s\n", content)
	case "executor":
		fmt.Printf("<Executor 步骤结果> %s\n", content)
	case "replanner":
		fmt.Printf("<Replanner 决策> %s\n", content)
	default:
		fmt.Printf("<%s> %s\n", event.AgentName, content)
	}
	return nil
}
