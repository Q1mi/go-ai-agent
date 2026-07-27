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

// graph with state
/*
## 主要内容

- `WithGenLocalState` 为每次 Graph 调用创建独立 State。
- `WithStatePreHandler` 在节点执行前访问 State。
- `WithStatePostHandler` 在节点执行后保存模型结果。
- `ProcessState` 在 Lambda 或 Branch 内部访问 State。
- State 适合承载中间上下文、次数和路由标记。
- State Handler 位于组件外部，ChatModel 可以保持状态无关。

## 设计哲学

- 主数据流传递节点直接需要的数据，State 保存运行期共享上下文。
- State Handler 让组件保持可复用和状态无关。
- 每次调用创建新 State，避免不同请求相互污染。
- 状态访问集中管理，方便加入校验、观测和并发保护。

## 示例
```text
输入 → draft_prompt → draft_model → prepare_revision
          │               │                │
          └─保存请求到 State└─保存 Draft     └─读取 State
                                              ↓
                          revise_prompt → revise_model → END
                                               │
                                               └─保存 Final
```
*/

func main() {
	if err := runGraphWithState(context.Background()); err != nil {
		log.Fatalf("runGraphWithState failed, err:%v", err)
	}
}

type WritingState struct {
	Topic         string
	Audience      string
	Draft         string
	Final         string
	RevisionCount int
}

func runGraphWithState(ctx context.Context) error {
	// 1. 创建节点
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}
	draftTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是技术写作助手。先生成一版内容完整的课程简介草稿。"),
		schema.UserMessage("主题：{topic}\n目标读者：{audience}\n请写 150 字左右的课程简介。"),
	)
	reviseTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是资深课程编辑。优化草稿的结构和表达，保留准确的技术信息。"),
		schema.UserMessage("主题：{topic}\n目标读者：{audience}\n\n待修改草稿：\n{draft}\n\n请输出修改后的最终版本。"),
	)
	// 2. 编排节点
	const (
		nodeKeyOfDraftTpl      = "draft_prompt"
		nodeKeyOfDraftModel    = "draft_model"
		nodeKeyOfReviseTpl     = "revise_prompt"
		nodeKeyOfReviseModel   = "revise_model"
		nodeKeyOfPrepareRevise = "prepare_revise"
		nodeKeyOfInspecState   = "inspire_state"
	)
	graph := compose.NewGraph[map[string]any, *schema.Message](
		compose.WithGenLocalState(func(ctx context.Context) (state *WritingState) {
			return &WritingState{}
		}),
	)

	// preHandler : 节点执行前访问 state

	// 节点执行前把用户的输入保存起来
	storeRequest := func(ctx context.Context, input map[string]any, state *WritingState) (map[string]any, error) {
		topic, _ := input["topic"].(string)
		audience, _ := input["audience"].(string)
		if strings.TrimSpace(topic) == "" || strings.TrimSpace(audience) == "" {
			return nil, fmt.Errorf("输入的 topic 和 audience 不能为空！")
		}
		// 存到state
		state.Topic = topic
		state.Audience = audience
		return input, nil
	}
	graph.AddChatTemplateNode(
		nodeKeyOfDraftTpl,
		draftTemplate,
		compose.WithStatePreHandler(storeRequest),
	)
	// 写完草稿之后（大模型输出答案）保存草稿到全局的state
	storeDraft := func(ctx context.Context, output *schema.Message, state *WritingState) (*schema.Message, error) {
		if output == nil || strings.TrimSpace(output.Content) == "" {
			return nil, fmt.Errorf("草稿模型返回空消息")
		}
		state.Draft = output.Content
		return output, nil
	}

	graph.AddChatModelNode(
		nodeKeyOfDraftModel,
		chatModel,
		compose.WithStatePostHandler(storeDraft),
	)

	// 节点内部可以通过 ProcessState 读写全局的 State
	prepareRevise := func(ctx context.Context, input *schema.Message) (map[string]any, error) {
		// 从全局的state读取需要的数据
		var vars map[string]any
		err := compose.ProcessState(ctx, func(_ context.Context, state *WritingState) error {
			state.RevisionCount++
			vars = map[string]any{
				"topic":    state.Topic,
				"audience": state.Audience,
				"draft":    state.Draft,
			}
			return nil
		})

		if err != nil {
			return nil, fmt.Errorf("ProcessState failed, err:%w", err)
		}
		return vars, nil
	}
	graph.AddLambdaNode(nodeKeyOfPrepareRevise, compose.InvokableLambda(prepareRevise))

	// 二次编辑的 chatTempalte 和 chatModel
	graph.AddChatTemplateNode(
		nodeKeyOfReviseTpl,
		reviseTemplate,
	)

	// 保存二次编辑的大模型输出结果
	storeFinal := func(ctx context.Context, output *schema.Message, state *WritingState) (*schema.Message, error) {
		if output == nil || strings.TrimSpace(output.Content) == "" {
			return nil, fmt.Errorf("二次编辑模型返回空消息")
		}
		state.Final = output.Content
		return output, nil
	}
	graph.AddChatModelNode(
		nodeKeyOfReviseModel,
		chatModel,
		compose.WithStatePostHandler(storeFinal),
	)

	inspectState := func(ctx context.Context, input *schema.Message) (*schema.Message, error) {
		// 拿到全局的最终的state
		_ = compose.ProcessState(ctx, func(_ context.Context, state *WritingState) error {
			fmt.Printf("state:%#v\n", state)
			return nil
		})
		return input, nil
	}
	graph.AddLambdaNode(nodeKeyOfInspecState, compose.InvokableLambda(inspectState))

	edges := [][2]string{
		{compose.START, nodeKeyOfDraftTpl},
		{nodeKeyOfDraftTpl, nodeKeyOfDraftModel},
		{nodeKeyOfDraftModel, nodeKeyOfPrepareRevise},
		{nodeKeyOfPrepareRevise, nodeKeyOfReviseTpl},
		{nodeKeyOfReviseTpl, nodeKeyOfReviseModel},
		{nodeKeyOfReviseModel, nodeKeyOfInspecState},
		{nodeKeyOfInspecState, compose.END},
	}
	for _, edge := range edges {
		graph.AddEdge(edge[0], edge[1])
	}

	// 3. 编译
	runnable, err := graph.Compile(ctx)
	if err != nil {
		return fmt.Errorf("Compile failed, err:%w", err)
	}
	// 4. 执行
	answer, err := runnable.Invoke(ctx, map[string]any{
		"topic":    "Eino 框架的 Graph State",
		"audience": "掌握 Go 语言基础的大模型应用开发者",
	})
	if err != nil {
		return fmt.Errorf("Invoke failed, err:%w", err)
	}
	fmt.Printf("\n最终版本:%s\n", answer.Content)
	return nil
}
