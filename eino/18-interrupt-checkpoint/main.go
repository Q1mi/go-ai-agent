package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	callbackhelper "github.com/cloudwego/eino/utils/callbacks"
)

// eino 框架：interrupt 和 checkpoint
/*
## 主要知识点

- Interrupt 控制 Graph 在特定位置暂停。
- Checkpoint 保存 Graph 的可恢复执行现场。
- `WithCheckPointStore` 在编译阶段绑定存储。
- `WithCheckPointID` 标识一次可恢复任务。
- `StatefulInterrupt` 同时提供用户信息和持久化节点局部状态。
- `ExtractInterruptInfo` 获取 Interrupt ID、地址和展示信息。
- `ResumeWithData` 指定中断点并传入审核结果。
- `GetInterruptState` 读取节点中断时保存的状态。
- `GetResumeContext` 判断当前节点是否为恢复目标并读取恢复数据。

## 实现原理

```text
第一次运行：
input → draft_model → human_review → Interrupt
                                           ↓
                                    CheckpointStore

第二次运行：
ResumeWithData → CheckpointStore → human_review → final_model → END
```

- 第一次运行执行草稿模型。
- 审核节点将草稿作为 `ReviewState` 保存后中断。
- 调用方从 error 中获得 `ReviewRequest` 和 Interrupt ID。
- 审核员提交 `ReviewDecision`。
- 恢复运行跳过已经完成的上游节点。
- 审核节点输出最终 Prompt 变量，第二个模型完成文案修改。
*/

const (
	prepareInputNode = "prepare_input"
	draftPromptNode  = "draft_prompt"
	draftModelNode   = "draft_model"
	humanReviewNode  = "human_review"
	finalPromptNode  = "final_prompt"
	finalModelNode   = "final_model"
)

type PublishRequest struct {
	Topic    string
	Audience string
}

// ReviewRequest 会通过 InterruptInfo 暴露给调用方，用于渲染人工审核界面。
type ReviewRequest struct {
	Title string
	Draft string
}

// ReviewState 是审核节点恢复时仍然需要的局部状态，会写入 Checkpoint。
type ReviewState struct {
	Draft string
}

// ReviewDecision 是调用方恢复 Graph 时传入的审核结果。
type ReviewDecision struct {
	Approved bool
	Feedback string
}

// 自定义类型会进入 Graph 输入、Checkpoint 或恢复数据，使用稳定名称注册序列化类型。
func init() {
	schema.RegisterName[PublishRequest]("course_publish_request_v1")
	schema.RegisterName[*ReviewRequest]("course_review_request_v1")
	schema.RegisterName[*ReviewState]("course_review_state_v1")
	schema.RegisterName[*ReviewDecision]("course_review_decision_v1")
}

func main() {
	if err := runInterruptCheckpointExample(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func runInterruptCheckpointExample(ctx context.Context) error {
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}

	checkpointStore := newMemoryCheckpointStore()
	runnable, err := buildPublishGraph(ctx, chatModel, checkpointStore)
	if err != nil {
		return err
	}

	// Checkpoint ID 标识一次可恢复运行。生产环境通常使用 UUID、任务 ID 或审批单 ID。
	checkpointID := "course-publish-demo-001"
	modelObserver := buildModelObserver()
	callOptions := []compose.Option{
		compose.WithCheckPointID(checkpointID),
		compose.WithCallbacks(modelObserver),
	}

	fmt.Println("=== 第一次运行：生成草稿并等待人工审核 ===")
	_, invokeErr := runnable.Invoke(ctx, PublishRequest{
		Topic:    "Eino Interrupt 与 Checkpoint",
		Audience: "掌握 Go 基础的大模型应用开发者",
	}, callOptions...)

	interruptInfo, interrupted := compose.ExtractInterruptInfo(invokeErr)
	if !interrupted {
		if invokeErr != nil {
			return fmt.Errorf("第一次运行失败: %w", invokeErr)
		}
		return fmt.Errorf("审核节点没有触发预期的 Interrupt")
	}
	if len(interruptInfo.InterruptContexts) != 1 {
		return fmt.Errorf("预期一个中断点，实际得到 %d 个", len(interruptInfo.InterruptContexts))
	}

	interruptContext := interruptInfo.InterruptContexts[0]
	reviewRequest, ok := interruptContext.Info.(*ReviewRequest)
	if !ok || reviewRequest == nil {
		return fmt.Errorf("无法解析审核请求，实际类型为 %T", interruptContext.Info)
	}

	fmt.Printf("中断地址：%s\n", interruptContext.Address.String())
	fmt.Printf("中断 ID：%s\n", interruptContext.ID)
	fmt.Printf("审核标题：%s\n", reviewRequest.Title)
	fmt.Printf("待审核草稿：\n%s\n", reviewRequest.Draft)
	fmt.Printf("Checkpoint 已保存：id=%s bytes=%d\n", checkpointID, checkpointStore.Size(checkpointID))

	// 模拟审核员提交意见。例如：Web 服务可以在另一条 HTTP 请求中执行这段恢复逻辑。
	decision := &ReviewDecision{
		Approved: false,
		Feedback: "减少宣传性措辞，补充人工审核和断点恢复的学习价值。",
	}
	resumeCtx := compose.ResumeWithData(ctx, interruptContext.ID, decision)

	fmt.Println("\n=== 第二次运行：从 Checkpoint 恢复并应用审核意见 ===")
	// 恢复时，Graph 从 Checkpoint 读取原输入和已有节点结果，本次传入的零值不会替换原执行现场。
	answer, err := runnable.Invoke(resumeCtx, PublishRequest{}, callOptions...)
	if err != nil {
		return fmt.Errorf("恢复 Graph: %w", err)
	}
	if answer == nil || strings.TrimSpace(answer.Content) == "" {
		return fmt.Errorf("最终模型返回了空消息")
	}

	fmt.Printf("\n最终发布文案：\n%s\n", answer.Content)
	return nil
}

func buildPublishGraph(
	ctx context.Context,
	chatModel model.BaseChatModel,
	checkpointStore compose.CheckPointStore,
) (compose.Runnable[PublishRequest, *schema.Message], error) {
	graph := compose.NewGraph[PublishRequest, *schema.Message]()

	prepareInput := compose.InvokableLambda(
		func(_ context.Context, request PublishRequest) (map[string]any, error) {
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
		schema.SystemMessage("你是大模型应用课程策划师，负责生成准确、清晰的课程文案草稿。"),
		schema.UserMessage(
			"主题：{topic}\n目标学员：{audience}\n"+
				"请生成 120 字左右的课程介绍，包含核心概念和学习收益。",
		),
	)
	finalTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是课程主编，请严格执行人工审核意见并完成最终校对。"),
		schema.UserMessage(
			"原始草稿：\n{draft}\n\n人工审核要求：\n{review_instruction}\n\n"+
				"请输出 100 字以内、可以直接发布的最终文案。",
		),
	)

	// 审核节点第一次执行时中断；恢复后读取 Checkpoint 中的草稿以及人工提交的决定。
	humanReview := compose.InvokableLambda(
		func(ctx context.Context, draft *schema.Message) (map[string]any, error) {
			wasInterrupted, hasState, savedState := compose.GetInterruptState[*ReviewState](ctx)
			if !wasInterrupted {
				if draft == nil || strings.TrimSpace(draft.Content) == "" {
					return nil, fmt.Errorf("草稿模型返回了空消息")
				}

				reviewRequest := &ReviewRequest{
					Title: "课程文案发布审核",
					Draft: draft.Content,
				}
				return nil, compose.StatefulInterrupt(
					ctx,
					reviewRequest,
					&ReviewState{Draft: draft.Content},
				)
			}

			if !hasState || savedState == nil || strings.TrimSpace(savedState.Draft) == "" {
				return nil, fmt.Errorf("Checkpoint 中缺少待审核草稿")
			}

			isResumeTarget, hasData, decision := compose.GetResumeContext[*ReviewDecision](ctx)
			if !isResumeTarget {
				// 并行场景可能只恢复其他中断点；当前节点继续保持暂停状态。
				return nil, compose.StatefulInterrupt(
					ctx,
					&ReviewRequest{Title: "课程文案发布审核", Draft: savedState.Draft},
					savedState,
				)
			}
			if !hasData || decision == nil {
				return nil, fmt.Errorf("恢复审核节点时缺少 ReviewDecision")
			}

			reviewInstruction := "审核已通过，请保留原意并完成最终校对。"
			if !decision.Approved {
				feedback := strings.TrimSpace(decision.Feedback)
				if feedback == "" {
					return nil, fmt.Errorf("审核未通过时必须提供修改意见")
				}
				reviewInstruction = "审核暂未通过，请根据以下意见修改：" + feedback
			}

			return map[string]any{
				"draft":              savedState.Draft,
				"review_instruction": reviewInstruction,
			}, nil
		},
	)

	if err := graph.AddLambdaNode(prepareInputNode, prepareInput); err != nil {
		return nil, fmt.Errorf("添加输入节点: %w", err)
	}
	if err := graph.AddChatTemplateNode(draftPromptNode, draftTemplate); err != nil {
		return nil, fmt.Errorf("添加草稿提示词节点: %w", err)
	}
	if err := graph.AddChatModelNode(
		draftModelNode,
		chatModel,
		compose.WithNodeName("草稿模型"),
	); err != nil {
		return nil, fmt.Errorf("添加草稿模型节点: %w", err)
	}
	if err := graph.AddLambdaNode(humanReviewNode, humanReview); err != nil {
		return nil, fmt.Errorf("添加人工审核节点: %w", err)
	}
	if err := graph.AddChatTemplateNode(finalPromptNode, finalTemplate); err != nil {
		return nil, fmt.Errorf("添加最终提示词节点: %w", err)
	}
	if err := graph.AddChatModelNode(
		finalModelNode,
		chatModel,
		compose.WithNodeName("最终文案模型"),
	); err != nil {
		return nil, fmt.Errorf("添加最终模型节点: %w", err)
	}

	edges := [][2]string{
		{compose.START, prepareInputNode},
		{prepareInputNode, draftPromptNode},
		{draftPromptNode, draftModelNode},
		{draftModelNode, humanReviewNode},
		{humanReviewNode, finalPromptNode},
		{finalPromptNode, finalModelNode},
		{finalModelNode, compose.END},
	}
	for _, edge := range edges {
		if err := graph.AddEdge(edge[0], edge[1]); err != nil {
			return nil, fmt.Errorf("连接 %s → %s: %w", edge[0], edge[1], err)
		}
	}

	runnable, err := graph.Compile(
		ctx,
		compose.WithGraphName("课程文案人工审核"),
		compose.WithCheckPointStore(checkpointStore),
	)
	if err != nil {
		return nil, fmt.Errorf("编译 Interrupt/Checkpoint Graph: %w", err)
	}
	return runnable, nil
}

func buildModelObserver() callbacks.Handler {
	return callbackhelper.NewHandlerHelper().
		ChatModel(&callbackhelper.ModelCallbackHandler{
			OnStart: func(
				ctx context.Context,
				info *callbacks.RunInfo,
				_ *model.CallbackInput,
			) context.Context {
				name := "unknown"
				if info != nil && info.Name != "" {
					name = info.Name
				}
				fmt.Printf("[模型调用] %s\n", name)
				return ctx
			},
		}).
		Handler()
}

// memoryCheckpointStore 演示 CheckPointStore 所需的 Get/Set KV 接口。
// 它只在当前进程中有效，适合课堂运行和单元测试。
type memoryCheckpointStore struct {
	mu   sync.RWMutex
	data map[string][]byte
}

func newMemoryCheckpointStore() *memoryCheckpointStore {
	return &memoryCheckpointStore{data: make(map[string][]byte)}
}

func (s *memoryCheckpointStore) Get(
	_ context.Context,
	checkpointID string,
) ([]byte, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	value, exists := s.data[checkpointID]
	if !exists {
		return nil, false, nil
	}
	return append([]byte(nil), value...), true, nil
}

func (s *memoryCheckpointStore) Set(
	_ context.Context,
	checkpointID string,
	checkpoint []byte,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data[checkpointID] = append([]byte(nil), checkpoint...)
	return nil
}

func (s *memoryCheckpointStore) Size(checkpointID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data[checkpointID])
}
