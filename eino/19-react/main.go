package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/flow/agent/react"
	"github.com/cloudwego/eino/schema"
)

// eino 框架：flow 之 react

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatalf("run failed, err:%v", err)
	}
}

func run(ctx context.Context) error {
	// ReAct 需要支持 Function Calling 的模型，Agent 会自动把工具定义绑定给模型。
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}
	// 创建工具
	courseTool, err := createCourseTool()
	if err != nil {
		return fmt.Errorf("createCourseTool failed, err:%w", err)
	}

	routeTool, err := createRouteTool()
	if err != nil {
		return fmt.Errorf("createRouteTool failed, err:%w", err)
	}

	// 创建 react agent
	agent, err := react.NewAgent(ctx, &react.AgentConfig{
		ToolCallingModel: chatModel,
		ToolsConfig: compose.ToolsNodeConfig{
			Tools: []tool.BaseTool{
				courseTool,
				routeTool,
			},
		},
		MessageModifier: func(ctx context.Context, input []*schema.Message) []*schema.Message {
			// 每次调用模型时添加message
			messages := make([]*schema.Message, 0, len(input)+1)
			messages = append(messages, schema.SystemMessage(
				"你是一个校园课程助手。课程信息必须调用 query_course 工具查询；生成路线必须调用 query_route 工具。"+
					"当路线终点依赖课程查询的结果时，先查询课程，再使用返回的教室查询路线。只依赖工具结果回答。",
			))
			return append(messages, input...)
		},
		MaxStep: 10,
	})
	if err != nil {
		return fmt.Errorf("newAgent failed, err:%w", err)
	}

	// 运行
	query := "Eino框架项目实战课程什么时候上、教室在哪儿？请告诉我从图书馆到教室怎么走？"

	output, err := agent.Stream(ctx, []*schema.Message{schema.UserMessage(query)})
	if err != nil {
		return fmt.Errorf("stream failed, err:%w", err)
	}

	// 打印结果
	defer output.Close()
	for {
		message, recvErr := output.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			return fmt.Errorf("recv failed, err:%w", err)
		}
		fmt.Print(message.Content)
	}
	fmt.Println()
	return nil
}
