package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 框架：adk 速览

func main() {
	if err := runADKDemo(context.Background()); err != nil {
		log.Fatalf("runADKDemo failed, err:%v", err)
	}

}

func runADKDemo(ctx context.Context) error {
	// 1. 创建 chatModel
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		log.Fatal(err)
	}
	// 2. 创建 chatModelAgent
	tools, err := newDemoTools()
	if err != nil {
		return err
	}
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "order_assistant",
		Description: "查询订单和物流信息",
		Instruction: `你是一个订单查询助手，订单和物流信息必须通过工具获取；工具查询不到时需要如实说明。`,
		Model:       chatModel,
		ToolsConfig: adk.ToolsConfig{ // 注册工具
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: tools,
			},
		},
		// Handlers: []adk.TypedChatModelAgentMiddleware{},  // 注册中间件
		MaxIterations: 5, // loop 最大循环次数
	})
	if err != nil {
		return err
	}
	// 3. 获取 Runner
	runner := adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           agent,
		EnableStreaming: true,
	})
	// 4. 调用agent，接收消息
	events := runner.Query(ctx, "查询订单 lwz-20260728-1001 的状态和物流进度")
	// events := runner.Run(ctx, []*schema.Message{})
	for {
		event, ok := events.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			return event.Err
		}
		// 打印信息
		printEvent(event)
	}
	return nil
}

func printEvent(event *adk.AgentEvent) error {
	if event == nil || event.Output == nil || event.Output.MessageOutput == nil {
		return nil
	}
	message, err := event.Output.MessageOutput.GetMessage()
	if err != nil {
		return err
	}
	if message == nil {
		return nil
	}
	// 根据 message role
	switch message.Role {
	case schema.Assistant:
		// 1. 大模型让调用工具
		for _, call := range message.ToolCalls {
			fmt.Printf("<模型调用工具>: %s %s\n", call.Function.Name, call.Function.Arguments)
		}
		// 2. 大模型返回最终结果
		if len(message.ToolCalls) == 0 && message.Content != "" {
			fmt.Printf("<模型返回最终结果>: %s\n", message.Content)
		}
	case schema.Tool:
		fmt.Printf("<工具调用结果>: %s\n", message.Content)
	}
	return nil
}
