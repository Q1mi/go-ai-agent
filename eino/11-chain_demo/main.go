package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 编排：chain 示例

func main() {
	runChain(context.Background())
}

func runChain(ctx context.Context) {

	// 准备各个组件节点
	// 1. chatModel
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		log.Fatalf("create chatModel failed, err:%v", err)
	}
	// 2. chatTemplate
	template := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是一名 AI 编程课程讲师，回答要准确、简洁，适合初学者。"),
		schema.UserMessage("请围绕“{topic}”为{audience}写一段课程导语。要求：{requirements}"),
	)
	// 3. lambda 节点，格式化大模型的输出
	fmtModelOutput := func(_ context.Context, message *schema.Message) (string, error) {
		if message == nil || strings.TrimSpace(message.Content) == "" {
			return "", fmt.Errorf("模型返回了空消息")
		}
		return strings.TrimSpace(message.Content), nil
	}
	formatNode := compose.InvokableLambda(fmtModelOutput)
	// 创建 chain
	// 指定，最开始的输入类型和最终的输出类型
	chain := compose.NewChain[map[string]any, string]()
	// 把各节点链接起来
	chain.
		AppendChatTemplate(template).
		AppendChatModel(chatModel).
		AppendLambda(formatNode)
	// 编译
	runnable, err := chain.Compile(ctx)
	if err != nil {
		log.Fatalf("chain compile failed, err:%v", err)
	}
	// 运行
	input := map[string]any{
		"topic":        "Eino框架开发大模型应用",
		"audience":     "具备Go语言基础的开发者",
		"requirements": "100字以内，说明组件化和编排的价值",
	}
	result, err := runnable.Invoke(ctx, input)
	if err != nil {
		log.Fatalf("chain run failed, err:%v", err)
	}
	fmt.Printf("回答：\n%s\n", result)
}
