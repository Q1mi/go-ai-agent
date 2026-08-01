package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	callbackhelper "github.com/cloudwego/eino/utils/callbacks"
)

// eino 框架 Call Option

/*
- CallOption 是 Runnable 调用阶段传入的请求级配置。
- Component Config 负责实例默认值，CallOption 可以在当前请求中覆盖相关运行参数。
- `compose.WithChatModelOption` 为 ChatModel 包装组件 Option。
- 未指定节点时，Option 分发给全部同类型节点。
- `DesignateNode` 把 Option 限定到指定顶层节点。
- `DesignateNodeWithPath` 支持嵌套 Graph 的节点路径。
- Callback、最大运行步数和 Checkpoint ID 也属于运行时 Option 能力。
*/

const (
	prepareInputNode  = "prepare_input"
	draftPromptNode   = "draft_prompt"
	draftModelNode    = "draft_model"
	preparePolishNode = "prepare_polish"
	polishPromptNode  = "polish_prompt"
	polishModelNode   = "polish_model"
)

type LessonRequest struct {
	Topic    string
	Audience string
}

func main() {
	if err := runCallOptionExample(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func runCallOptionExample(ctx context.Context) error {
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}
	graph := compose.NewGraph[LessonRequest, *schema.Message]()

	prepareInput := compose.InvokableLambda(
		func(_ context.Context, request LessonRequest) (map[string]any, error) {
			topic := strings.TrimSpace(request.Topic)
			audience := strings.TrimSpace(request.Audience)
			if topic == "" || audience == "" {
				return nil, fmt.Errorf("topic 和 audience 不能为空")
			}
			return map[string]any{
				"topic":    topic,
				"audience": audience,
			}, nil
		},
	)

	draftTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是富有创意的课程策划师，负责生成内容草稿。"),
		schema.UserMessage(
			"课程主题：{topic}\n目标学员：{audience}\n"+
				"请写一段 100 字左右的课程介绍草稿，突出学习收获。",
		),
	)
	polishTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是严谨的课程编辑，负责压缩冗余表达并提高信息密度。"),
		schema.UserMessage(
			"待编辑草稿：\n{draft}\n\n"+
				"请输出 80 字以内的最终课程介绍。",
		),
	)

	preparePolish := compose.InvokableLambda(
		func(_ context.Context, draft *schema.Message) (map[string]any, error) {
			if draft == nil || strings.TrimSpace(draft.Content) == "" {
				return nil, fmt.Errorf("草稿模型返回了空消息")
			}
			return map[string]any{
				"draft": draft.Content,
			}, nil
		},
	)

	if err := graph.AddLambdaNode(prepareInputNode, prepareInput); err != nil {
		return fmt.Errorf("添加输入准备节点: %w", err)
	}
	if err := graph.AddChatTemplateNode(draftPromptNode, draftTemplate); err != nil {
		return fmt.Errorf("添加草稿提示词节点: %w", err)
	}
	if err := graph.AddChatModelNode(
		draftModelNode,
		chatModel,
		compose.WithNodeName("草稿模型"),
	); err != nil {
		return fmt.Errorf("添加草稿模型节点: %w", err)
	}
	if err := graph.AddLambdaNode(preparePolishNode, preparePolish); err != nil {
		return fmt.Errorf("添加润色准备节点: %w", err)
	}
	if err := graph.AddChatTemplateNode(polishPromptNode, polishTemplate); err != nil {
		return fmt.Errorf("添加润色提示词节点: %w", err)
	}
	if err := graph.AddChatModelNode(
		polishModelNode,
		chatModel,
		compose.WithNodeName("润色模型"),
	); err != nil {
		return fmt.Errorf("添加润色模型节点: %w", err)
	}

	edges := [][2]string{
		{compose.START, prepareInputNode},
		{prepareInputNode, draftPromptNode},
		{draftPromptNode, draftModelNode},
		{draftModelNode, preparePolishNode},
		{preparePolishNode, polishPromptNode},
		{polishPromptNode, polishModelNode},
		{polishModelNode, compose.END},
	}
	for _, edge := range edges {
		if err := graph.AddEdge(edge[0], edge[1]); err != nil {
			return fmt.Errorf("连接 %s → %s: %w", edge[0], edge[1], err)
		}
	}

	runnable, err := graph.Compile(ctx, compose.WithGraphName("CallOption 课程示例"))
	if err != nil {
		return fmt.Errorf("编译 CallOption Graph: %w", err)
	}

	request := LessonRequest{
		Topic:    "Eino CallOption",
		Audience: "掌握 Go 基础的大模型应用开发者",
	}
	observer := buildModelOptionObserver()

	// 方式一：未指定节点时，模型 CallOption 会分发给 Graph 内全部 ChatModel 节点。
	globalModelOption := compose.WithChatModelOption(
		model.WithTemperature(0.2),
		model.WithMaxTokens(180),
	)
	if err := invokeCase(
		ctx,
		runnable,
		"全部模型使用统一参数",
		request,
		compose.WithCallbacks(observer),
		globalModelOption,
	); err != nil {
		return err
	}

	// 方式二：DesignateNode 使用节点 key，把不同参数精确分配给两个模型节点。
	draftOption := compose.WithChatModelOption(
		model.WithTemperature(0.9),
		model.WithMaxTokens(220),
	).DesignateNode(draftModelNode)
	polishOption := compose.WithChatModelOption(
		model.WithTemperature(0.1),
		model.WithMaxTokens(160),
	).DesignateNode(polishModelNode)
	if err := invokeCase(
		ctx,
		runnable,
		"按节点使用不同参数",
		request,
		compose.WithCallbacks(observer),
		draftOption,
		polishOption,
	); err != nil {
		return err
	}

	return nil
}

func invokeCase(
	ctx context.Context,
	runnable compose.Runnable[LessonRequest, *schema.Message],
	name string,
	request LessonRequest,
	options ...compose.Option,
) error {
	fmt.Printf("\n=== %s ===\n", name)
	answer, err := runnable.Invoke(ctx, request, options...)
	if err != nil {
		return fmt.Errorf("运行 %s: %w", name, err)
	}
	if answer == nil || strings.TrimSpace(answer.Content) == "" {
		return fmt.Errorf("%s 返回了空消息", name)
	}
	fmt.Printf("最终结果：\n%s\n", answer.Content)
	return nil
}

// Callback 会打印模型实际收到的配置，用于验证 CallOption 的分发结果。
func buildModelOptionObserver() callbacks.Handler {
	return callbackhelper.NewHandlerHelper().
		ChatModel(&callbackhelper.ModelCallbackHandler{
			OnStart: func(
				ctx context.Context,
				info *callbacks.RunInfo,
				input *model.CallbackInput,
			) context.Context {
				name := "unknown"
				if info != nil && info.Name != "" {
					name = info.Name
				}

				temperature := float32(0)
				maxTokens := 0
				if input != nil && input.Config != nil {
					temperature = input.Config.Temperature
					maxTokens = input.Config.MaxTokens
				}
				fmt.Printf(
					"[模型配置] node=%s temperature=%.1f max_tokens=%d\n",
					name,
					temperature,
					maxTokens,
				)
				return ctx
			},
		}).
		Handler()
}
