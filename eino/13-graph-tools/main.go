package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 编排：graph 调用工具

func main() {
	if err := runGraphWithTools(context.Background()); err != nil {
		log.Fatalf("runGraphWithTools failed, err:%v\n", err)
	}
}

func runGraphWithTools(ctx context.Context) error {
	// 1、准备节点
	// chat template
	chatTpl := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是智能客服助手。用户查询订单时必须调用 query_order 工具，并根据工具返回结果回答。"),
		schema.MessagesPlaceholder("history", true),
		schema.UserMessage("{user_query}"),
	)

	// chat model
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}
	// 绑定tool到大模型
	queryOrderTool, err := createQueryOrderTool()
	if err != nil {
		return fmt.Errorf("createQueryOrderTool failed, err:%w", err)
	}
	toolInfo, err := queryOrderTool.Info(ctx)
	if err != nil {
		return fmt.Errorf("queryOrderTool.Info failed, err:%w", err)
	}
	// 告诉大模型有这个工具
	if err := chatModel.BindForcedTools([]*schema.ToolInfo{toolInfo}); err != nil {
		return fmt.Errorf("BindForcedTools failed, err:%w", err)
	}

	// 创建工具执行的节点
	toolNode, err := compose.NewToolNode(ctx, &compose.ToolsNodeConfig{
		Tools: []tool.BaseTool{queryOrderTool},
	})
	if err != nil {
		return fmt.Errorf("NewToolNode failed, err:%w", err)
	}

	// 2、编排节点
	const (
		nodeKeyOfTemplate  = "template"
		nodeKeyOfChatModel = "chat_model"
		nodeKeyOfTools     = "tools"
	)
	// 创建 graph
	graph := compose.NewGraph[map[string]any, []*schema.Message]()
	_ = graph.AddChatTemplateNode(nodeKeyOfTemplate, chatTpl)
	_ = graph.AddChatModelNode(nodeKeyOfChatModel, chatModel)
	_ = graph.AddToolsNode(nodeKeyOfTools, toolNode)

	graph.AddEdge(compose.START, nodeKeyOfTemplate)
	graph.AddEdge(nodeKeyOfTemplate, nodeKeyOfChatModel)
	graph.AddEdge(nodeKeyOfChatModel, nodeKeyOfTools)
	graph.AddEdge(nodeKeyOfTools, compose.END)

	// 3、编译
	runnable, err := graph.Compile(ctx)
	if err != nil {
		return fmt.Errorf("Compile failed, err:%w", err)
	}
	// 4、运行
	output, err := runnable.Invoke(ctx, map[string]any{
		"user_query": "我刚买的东西到哪儿？订单id: lwz-1234567",
	})
	if err != nil {
		return fmt.Errorf("Invoke failed, err:%w", err)
	}
	for _, answer := range output {
		if answer == nil || strings.TrimSpace(answer.Content) == "" {
			return fmt.Errorf("大模型返回空消息")
		}
		fmt.Printf("answer:%#v\n", answer)
	}

	return nil
}
