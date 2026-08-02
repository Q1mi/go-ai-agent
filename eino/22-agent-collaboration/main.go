package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 框架：agent 协作

func main() {
	// 1. 官方推荐的 AgentAsTool
	if err := runAgentAsToolDemo(context.Background()); err != nil {
		log.Fatalf("runDemo failed, err:%v", err)
	}

	// 2. 固定流程 Workflow Agents
	if err := runWorkflowDemo(context.Background()); err != nil {
		log.Fatalf("runDemo failed, err:%v", err)
	}
}

func runAgentAsToolDemo(ctx context.Context) error {
	// 1. 创建 ChatModel
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return err
	}
	// 2. 把另外一个 agent 包装成 tool
	policyTool := adk.NewAgentTool(ctx, newPolicyAgent())

	// 3. 创建 agent
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "after_sales_assistant",
		Description: "调用专家处理售后问题。",
		Instruction: `先调用 policy_expert 查询规则，再根据专家结论回答用户。`,
		Model:       chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig:    compose.ToolsNodeConfig{Tools: []tool.BaseTool{policyTool}},
			EmitInternalEvents: true,
		},
		MaxIterations: 5,
	})
	if err != nil {
		return err
	}

	fmt.Println("\n=== AgentAsTool：父 Agent 动态调用政策专家 ===")
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agent, EnableStreaming: true})
	return consumeEvents(runner.Query(ctx, "订单物流延迟一天，可以退款吗？"))
}

func runWorkflowDemo(ctx context.Context) error {
	// 1. 创建 ChatModel
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return err
	}
	// ParallelAgent：订单与物流 Agent 并行收集事实
	facts, err := adk.NewParallelAgent(ctx, &adk.ParallelAgentConfig{
		Name:      "collect_facts",
		SubAgents: []adk.Agent{newOrderAgent(), newLogisticsAgent()},
	})
	if err != nil {
		return err
	}

	// SequentialAgent：事实收集完成后，由总结 Agent 输出初稿
	summary, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:          "summary_agent",
		Description:   "根据订单和物流事实生成售后摘要初稿。",
		Instruction:   "只汇总前面 Agent 给出的订单和物流事实，输出一段简洁的售后摘要，暂时不要给出处理建议。",
		Model:         chatModel,
		MaxIterations: 2,
	})
	if err != nil {
		return err
	}

	// LoopAgent：质检不通过时修改摘要，通过后由 BreakLoop 提前结束
	revision, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:          "revision_agent",
		Description:   "根据质检意见修改售后摘要。",
		Instruction:   "根据最近的质检意见修改售后摘要，补充处理建议和风险提示，只输出修改后的完整摘要。",
		Model:         chatModel,
		MaxIterations: 2,
	})
	if err != nil {
		return err
	}

	reviewLoop, err := adk.NewLoopAgent(ctx, &adk.LoopAgentConfig{
		Name:          "review_loop",
		SubAgents:     []adk.Agent{newQualityAgent(), revision},
		MaxIterations: 3,
	})
	if err != nil {
		return err
	}

	workflow, err := adk.NewSequentialAgent(ctx, &adk.SequentialAgentConfig{
		Name:      "after_sales_workflow",
		SubAgents: []adk.Agent{facts, summary, reviewLoop},
	})
	if err != nil {
		return err
	}

	fmt.Println("\n=== Workflow Agents：Parallel → Sequential → Loop ===")
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: workflow, EnableStreaming: true})
	return consumeEvents(runner.Query(ctx, "分析订单 lwz-20260728-1001 的物流延期问题。"))
}

func consumeEvents(events *adk.AsyncIterator[*adk.AgentEvent]) error {
	for {
		event, ok := events.Next()
		if !ok {
			return nil
		}
		if event.Err != nil {
			return event.Err
		}
		if err := printEvent(event); err != nil {
			return err
		}
	}
}

func printEvent(event *adk.AgentEvent) error {
	if event.Action != nil && event.Action.BreakLoop != nil {
		fmt.Printf(
			"<%s 结束 Loop> 第 %d 轮质检通过\n",
			event.Action.BreakLoop.From,
			event.Action.BreakLoop.CurrentIterations+1,
		)
	}
	if event.Output == nil || event.Output.MessageOutput == nil {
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
	}
	if message.Role == schema.Assistant && len(message.ToolCalls) == 0 && message.Content != "" {
		fmt.Printf("<%s> %s\n", event.AgentName, message.Content)
	}
	return nil
}
