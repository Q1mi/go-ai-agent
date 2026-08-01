package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	callbackhelper "github.com/cloudwego/eino/utils/callbacks"
)

// eino 框架：callback
/*
Callback 是 Eino 提供的生命周期观察机制。Component、Graph/Chain/Workflow 及其节点会在固定时机调用
用户注册的 Handler，并提供当前执行实体的 `RunInfo`、输入、输出或错误。

它常用于实现以下横切能力：

- 日志与链路追踪。
- 延迟、成功率和 Token 用量统计。
- 调试时观察节点输入输出。
- 把执行进度推送给前端。
- 采集模型、Tool 和 Retriever 的运行信息。

Callback 适合观察和记录执行过程。业务数据转换、路由判断和重试策略应放在节点、分支或相应业务层中。

## 五个执行时机

| 回调时机 | 触发条件 | 可观察内容 |
| --- | --- | --- |
| `OnStart` | 非流式输入准备完成，组件即将执行 | 输入、组件名称、实现类型、开始时间 |
| `OnEnd` | 非流式调用成功完成，即将返回结果 | 输出、耗时、Token 用量 |
| `OnError` | 调用失败，即将返回错误 | 错误、失败节点、失败耗时 |
| `OnStartWithStreamInput` | 组件接收到流式输入 | 输入流分片 |
| `OnEndWithStreamOutput` | 组件返回流式输出 | 输出流分片、流式统计信息 |
*/

type CourseRequest struct {
	Topic      string
	ForceError bool
}

// callbackStartKey 用于在同一个 Handler 的 OnStart 与 OnEnd/OnError 之间传递开始时间。
type callbackStartKey struct{}

type callbackObserver struct {
	sequence atomic.Uint64
}

func main() {
	if err := runCallbackExample(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func runCallbackExample(ctx context.Context) error {
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}

	validateInput := compose.InvokableLambda(
		func(_ context.Context, request CourseRequest) (map[string]any, error) {
			if request.ForceError {
				return nil, fmt.Errorf("课堂演示：校验节点主动返回错误")
			}

			topic := strings.TrimSpace(request.Topic)
			if topic == "" {
				return nil, fmt.Errorf("课程主题不能为空")
			}
			return map[string]any{"topic": topic}, nil
		},
	)

	template := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是一名 Go 语言AI大模型应用课程讲师，回答要准确、简洁。"),
		schema.UserMessage("请用三点介绍课程主题“{topic}”的学习价值。"),
	)

	chain := compose.NewChain[CourseRequest, *schema.Message]()
	chain.
		AppendLambda(validateInput, compose.WithNodeName("校验课程输入")).
		AppendChatTemplate(template, compose.WithNodeName("生成模型消息")).
		AppendChatModel(chatModel, compose.WithNodeName("生成课程介绍"))

	runnable, err := chain.Compile(ctx, compose.WithGraphName("Callback 课程示例"))
	if err != nil {
		return fmt.Errorf("编译 Callback 示例: %w", err)
	}

	observer := &callbackObserver{}
	handler := buildCallbackHandler(observer)
	callbackOption := compose.WithCallbacks(handler)

	fmt.Println("=== 成功调用：观察 OnStart → OnEnd ===")
	answer, err := runnable.Invoke(
		ctx,
		CourseRequest{Topic: "Eino Callback"},
		callbackOption,
	)
	if err != nil {
		return fmt.Errorf("运行成功路径: %w", err)
	}
	fmt.Printf("\n模型回答：\n%s\n", answer.Content)

	// 再运行一次相同的 Runnable，主动触发 Lambda 和 Chain 的 OnError。
	observer.Reset()
	fmt.Println("\n=== 失败调用：观察 OnStart → OnError ===")
	_, expectedErr := runnable.Invoke(
		ctx,
		CourseRequest{Topic: "Eino Callback", ForceError: true},
		callbackOption,
	)
	if expectedErr == nil {
		return fmt.Errorf("错误路径未返回预期错误")
	}
	fmt.Printf("业务层收到错误：%v\n", expectedErr)

	return nil
}

// buildCallbackHandler 组合两种 Handler 构建方式：
//   - HandlerBuilder 处理输入输出类型不固定的 Chain 和 Lambda。
//   - HandlerHelper 为 Prompt、ChatModel 提供类型安全的回调参数。
func buildCallbackHandler(observer *callbackObserver) callbacks.Handler {
	commonHandler := callbacks.NewHandlerBuilder().
		OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
			return observer.OnStart(ctx, info, fmt.Sprintf("input=%T", input))
		}).
		OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
			return observer.OnEnd(ctx, info, fmt.Sprintf("output=%T", output))
		}).
		OnErrorFn(func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			return observer.OnError(ctx, info, err)
		}).
		Build()

	promptHandler := &callbackhelper.PromptCallbackHandler{
		OnStart: func(ctx context.Context, info *callbacks.RunInfo, input *prompt.CallbackInput) context.Context {
			return observer.OnStart(ctx, info, fmt.Sprintf("variables=%d", len(input.Variables)))
		},
		OnEnd: func(ctx context.Context, info *callbacks.RunInfo, output *prompt.CallbackOutput) context.Context {
			return observer.OnEnd(ctx, info, fmt.Sprintf("messages=%d", len(output.Result)))
		},
		OnError: func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			return observer.OnError(ctx, info, err)
		},
	}

	modelHandler := &callbackhelper.ModelCallbackHandler{
		OnStart: func(ctx context.Context, info *callbacks.RunInfo, input *model.CallbackInput) context.Context {
			return observer.OnStart(ctx, info, fmt.Sprintf("messages=%d tools=%d", len(input.Messages), len(input.Tools)))
		},
		OnEnd: func(ctx context.Context, info *callbacks.RunInfo, output *model.CallbackOutput) context.Context {
			detail := "token_usage=unknown"
			if output.TokenUsage != nil {
				detail = fmt.Sprintf(
					"prompt_tokens=%d completion_tokens=%d total_tokens=%d",
					output.TokenUsage.PromptTokens,
					output.TokenUsage.CompletionTokens,
					output.TokenUsage.TotalTokens,
				)
			}
			return observer.OnEnd(ctx, info, detail)
		},
		OnError: func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			return observer.OnError(ctx, info, err)
		},
	}

	return callbackhelper.NewHandlerHelper().
		Chain(commonHandler).
		Lambda(commonHandler).
		Prompt(promptHandler).
		ChatModel(modelHandler).
		Handler()
}

func (o *callbackObserver) Reset() {
	o.sequence.Store(0)
}

func (o *callbackObserver) OnStart(
	ctx context.Context,
	info *callbacks.RunInfo,
	detail string,
) context.Context {
	o.print("OnStart", info, detail)
	return context.WithValue(ctx, callbackStartKey{}, time.Now())
}

func (o *callbackObserver) OnEnd(
	ctx context.Context,
	info *callbacks.RunInfo,
	detail string,
) context.Context {
	o.print("OnEnd", info, joinDetail(elapsedDetail(ctx), detail))
	return ctx
}

func (o *callbackObserver) OnError(
	ctx context.Context,
	info *callbacks.RunInfo,
	err error,
) context.Context {
	o.print("OnError", info, joinDetail(elapsedDetail(ctx), "error="+err.Error()))
	return ctx
}

func (o *callbackObserver) print(timing string, info *callbacks.RunInfo, detail string) {
	sequence := o.sequence.Add(1)
	component, name, implementation := describeRun(info)
	fmt.Printf(
		"%02d [%-7s] component=%-10s name=%q type=%q %s\n",
		sequence,
		timing,
		component,
		name,
		implementation,
		detail,
	)
}

func describeRun(info *callbacks.RunInfo) (component string, name string, implementation string) {
	if info == nil {
		return "unknown", "", ""
	}
	return fmt.Sprint(info.Component), info.Name, info.Type
}

func elapsedDetail(ctx context.Context) string {
	startedAt, ok := ctx.Value(callbackStartKey{}).(time.Time)
	if !ok {
		return "elapsed=unknown"
	}
	return "elapsed=" + time.Since(startedAt).Round(time.Millisecond).String()
}

func joinDetail(parts ...string) string {
	return strings.Join(parts, " ")
}
