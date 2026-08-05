package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/adk/backend/local"
	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/prebuilt/deep"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino adk 预设 agent 之 deep agent

/*
DeepAgents：适合“开放、复杂、文件密集”的长任务
DeepAgents 基于 ChatModelAgent，预置了复杂任务需要的一组能力：
- write_todos：拆解和跟踪任务。
- FileSystem Tools：发现、搜索、读取和修改文件。
- task：把专业子任务委派给子 Agent。
- 可选 Shell：执行命令。
- 大结果文件化：减少 Tool Result 对上下文的占用。
它适合：
- 分析多个文件并生成报告。
- 代码库分析与修改。
- 深度研究和资料汇总。
- 数据分析。
- 任务开始时无法完整确定执行步骤。
- 需要根据中间发现动态调用不同专家。
DeepAgents 的规划更灵活：简单任务可以直接完成，复杂任务再创建 TODO 或委派子 Agent。
子 Agent 通常只接收任务描述，主 Agent 只获得最终结果，有利于控制上下文规模。
*/

const defaultQuery = "分析 input 目录中的订单 CSV 和售后政策文件，把需要跟进的订单写入 action-list.csv，并把统计、政策依据和处理建议写入 summary.md。"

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

	// 2. 把运行时输入复制到本次任务的 UUID 工作目录
	workspace, err := prepareWorkspace()
	if err != nil {
		return err
	}
	fmt.Printf("任务工作目录：%s\n", workspace.RootDir)
	fmt.Printf("输入目录：%s\n", workspace.InputDir)
	fmt.Printf("输出目录：%s\n", workspace.OutputDir)

	// Local Backend 适合课堂中的可信本地环境，它拥有当前进程的文件访问权限。
	// Instruction 只约束 Agent 行为，无法形成文件系统级隔离。生产环境应自行实现
	// workspaceBackend，在 Backend 的 ls/read/write/edit/glob/grep 方法中统一校验
	// UUID 工作目录、读写权限、文件数量和大小，并把用户上传内容视为不可信数据。
	backend, err := local.NewBackend(ctx, &local.Config{})
	if err != nil {
		return err
	}

	// 3. 创建两个能力不同的专家 Agent
	analyzeOrdersTool, policyTool, err := newDemoTools(backend, workspace.InputDir)
	if err != nil {
		return err
	}
	dataAnalyst, err := newSpecialist(
		ctx, chatModel, "data-analyst",
		"读取订单 CSV，计算延迟订单和金额等客观数据。",
		"必须使用任务描述中的 CSV 文件路径调用 analyze_orders，再返回完整、准确的数据分析结果。不要解释售后政策。",
		analyzeOrdersTool,
	)
	if err != nil {
		return err
	}
	policyExpert, err := newSpecialist(
		ctx, chatModel, "policy-expert",
		"查询售后政策，解释不同延迟天数对应的处理规则。",
		"必须使用任务描述中的政策文件路径调用 query_after_sales_policy，再根据政策原文回答。不要计算订单数据。",
		policyTool,
	)
	if err != nil {
		return err
	}

	// 4. 创建 DeepAgent：自动获得 write_todos、文件工具和 task 工具
	deepAgent, err := deep.New(ctx, &deep.Config{
		Name:        "order-析订单文件，委派专deep-agent",
		Description: "分家并生成售后处理清单。",
		Instruction: fmt.Sprintf(`只允许在任务目录 %q 中读写文件。
输入目录为 %q，只能读取；输出目录为 %q，所有最终产物必须写入这里。
先用 ls 查看实际输入文件，再根据用户任务选择文件并用 write_todos 制定计划。
订单 CSV 统计交给 data-analyst，同时在任务描述中提供选中的文件路径。
售后政策查询交给 policy-expert，同时在任务描述中提供选中的文件路径。
根据用户要求决定输出文件名和内容，写完后重新读取产物进行检查。不得编造输入文件中不存在的数据。`,
			workspace.RootDir,
			workspace.InputDir,
			workspace.OutputDir,
		),
		ChatModel: chatModel,
		SubAgents: []adk.Agent{dataAnalyst, policyExpert},
		Backend:   backend,
		ToolsConfig: adk.ToolsConfig{
			EmitInternalEvents: true,
		},
		MaxIteration:           12,
		WithoutGeneralSubAgent: true,
	})
	if err != nil {
		return err
	}

	// 5. 读取用户任务，再观察 TODO、文件和子 Agent 事件
	query := defaultQuery
	if len(os.Args) > 1 {
		inputQuery := strings.TrimSpace(strings.Join(os.Args[1:], " "))
		if inputQuery != "" {
			query = inputQuery
		}
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: deepAgent, EnableStreaming: true})
	events := runner.Query(ctx, query)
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

	// 6. 动态遍历并展示本次任务生成的全部文件。
	// 本地演示只检查产物是否存在，并让模型回读自检。真实场景还应增加确定性验收：
	// 用 Go 解析 action-list.csv，对照可信 Tool 结果校验订单集合、优先级和补偿金额；
	// 关键统计使用结构化数据生成或校验，全部通过后再持久化产物。
	return printOutputFiles(ctx, backend, workspace.OutputDir)
}

func newSpecialist(
	ctx context.Context,
	chatModel model.ToolCallingChatModel,
	name string,
	description string,
	instruction string,
	demoTool tool.BaseTool,
) (adk.Agent, error) {
	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        name,
		Description: description,
		Instruction: instruction,
		Model:       chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{Tools: []tool.BaseTool{demoTool}},
		},
		MaxIterations: 4,
	})
}

func printEvent(event *adk.AgentEvent) error {
	if event == nil || event.Output == nil || event.Output.MessageOutput == nil {
		return nil
	}

	output := event.Output.MessageOutput
	if !output.IsStreaming {
		return printMessage(event.AgentName, output.ToolName, output.Message)
	}
	if output.MessageStream == nil {
		return fmt.Errorf("agent %s 返回了空的 MessageStream", event.AgentName)
	}

	stream := output.MessageStream
	defer stream.Close()

	var chunks []*schema.Message
	streamingText := false
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if chunk == nil {
			continue
		}
		chunks = append(chunks, chunk)

		// Assistant 文本逐块打印，直观看到模型的流式输出。
		if output.Role == schema.Assistant && chunk.Content != "" {
			if !streamingText {
				fmt.Printf("<%s> ", event.AgentName)
				streamingText = true
			}
			fmt.Print(chunk.Content)
		}
	}
	if streamingText {
		fmt.Println()
	}
	if len(chunks) == 0 {
		return nil
	}

	// ToolCall 的名称和参数可能分散在多个 chunk 中，消费完流后再合并展示。
	message, err := schema.ConcatMessages(chunks)
	if err != nil {
		return err
	}
	return printMessageSummary(event.AgentName, output.ToolName, message, streamingText)
}

func printMessage(agentName string, toolName string, message *schema.Message) error {
	if message == nil {
		return nil
	}
	return printMessageSummary(agentName, toolName, message, false)
}

func printMessageSummary(agentName string, toolName string, message *schema.Message, textAlreadyPrinted bool) error {
	for _, call := range message.ToolCalls {
		fmt.Printf("<%s 调用工具> %s 参数=%s\n",
			agentName,
			call.Function.Name,
			previewJSON(call.Function.Arguments, 400),
		)
	}
	if message.Role == schema.Tool {
		if toolName == "" {
			toolName = message.ToolName
		}
		fmt.Printf("<%s 工具返回> %s 结果摘要=%s\n",
			agentName,
			toolName,
			previewText(message.Content, 500),
		)
	}
	if !textAlreadyPrinted && message.Role == schema.Assistant && len(message.ToolCalls) == 0 && strings.TrimSpace(message.Content) != "" {
		fmt.Printf("<%s> %s\n", agentName, strings.TrimSpace(message.Content))
	}
	return nil
}

func previewJSON(value string, limit int) string {
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(value)); err == nil {
		value = compact.String()
	}
	return previewText(value, limit)
}

func previewText(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}
