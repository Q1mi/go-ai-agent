package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/filesystem"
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
write_todos：拆解和跟踪任务。
FileSystem Tools：发现、搜索、读取和修改文件。
task：把专业子任务委派给子 Agent。
可选 Shell：执行命令。
大结果文件化：减少 Tool Result 对上下文的占用。
它适合：
分析多个文件并生成报告。
代码库分析与修改。
深度研究和资料汇总。
数据分析。
任务开始时无法完整确定执行步骤。
需要根据中间发现动态调用不同专家。
*/

var outputPaths = []string{
	"/output/action-list.csv",
	"/output/summary.md",
}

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

	// 2. 准备 DeepAgent 的文件系统和输入文件
	backend := filesystem.NewInMemoryBackend()
	if err := seedInputFiles(ctx, backend); err != nil {
		return err
	}

	// 3. 创建两个能力不同的专家 Agent
	analyzeOrdersTool, policyTool, err := newDemoTools(backend)
	if err != nil {
		return err
	}
	dataAnalyst, err := newSpecialist(
		ctx, chatModel, "data-analyst",
		"读取订单 CSV，计算延迟订单和金额等客观数据。",
		"必须先调用 analyze_orders，再返回完整、准确的数据分析结果。不要解释售后政策。",
		analyzeOrdersTool,
	)
	if err != nil {
		return err
	}
	policyExpert, err := newSpecialist(
		ctx, chatModel, "policy-expert",
		"查询售后政策，解释不同延迟天数对应的处理规则。",
		"必须先调用 query_after_sales_policy，再根据政策原文回答。不要计算订单数据。",
		policyTool,
	)
	if err != nil {
		return err
	}

	// 4. 创建 DeepAgent：自动获得 write_todos、文件工具和 task 工具
	deepAgent, err := deep.New(ctx, &deep.Config{
		Name:        "order-deep-agent",
		Description: "分析订单文件，委派专家并生成售后处理清单。",
		Instruction: `先查看 /input 中的文件，再用 write_todos 制定计划。
订单数据统计交给 data-analyst，售后规则查询交给 policy-expert。
根据两位专家的结果，把需要售后跟进的订单写入 /output/action-list.csv，表头为 order_id,user_id,delay_days,action。
同时把订单统计、政策依据和处理建议写入 /output/summary.md。
写完后重新读取两个输出文件进行检查。不得编造输入文件中不存在的订单。`,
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

	// 5. 运行任务并观察 TODO、文件和子 Agent 事件
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: deepAgent, EnableStreaming: true})
	events := runner.Query(ctx, "分析订单数据，结合售后政策生成需要跟进的订单清单和总结报告。")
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

	// 6. 从 Backend 读取 DeepAgent 生成的最终文件
	for _, path := range outputPaths {
		file, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: path})
		if err != nil {
			return err
		}
		fmt.Printf("\n<最终文件 %s>\n%s\n", path, file.Content)
	}
	return nil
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
	if event.Output == nil || event.Output.MessageOutput == nil {
		return nil
	}
	message, err := event.Output.MessageOutput.GetMessage()
	if err != nil || message == nil {
		return err
	}
	for _, call := range message.ToolCalls {
		fmt.Printf("<%s 调用工具> %s\n", event.AgentName, call.Function.Name)
	}
	if message.Role == schema.Assistant && len(message.ToolCalls) == 0 && strings.TrimSpace(message.Content) != "" {
		fmt.Printf("<%s> %s\n", event.AgentName, strings.TrimSpace(message.Content))
	}
	return nil
}
