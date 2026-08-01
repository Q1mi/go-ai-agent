package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 框架编排：workflow

func main() {
	if err := runWorkflow(context.Background()); err != nil {
		log.Fatalf("runWorkflow failed, err:%v", err)
	}
}

type TripRequest struct {
	Destination string
	Days        int
}

func runWorkflow(ctx context.Context) error {
	// 并行最后汇总的示例
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}

	packingTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是旅行行李顾问。结合目的地特点，给出三条精简的行李建议。"),
		schema.UserMessage("目的地：{destination}"),
	)
	scheduleTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是旅行行程顾问。给出节奏合理、留有机动时间的行程原则。"),
		schema.UserMessage("目的地：{destination}\n旅行天数：{days}"),
	)
	summaryTemplate := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是旅行规划师。整合两位顾问的意见，删除重复内容，输出一份简洁旅行建议。"),
		schema.UserMessage("行李顾问建议：\n{packing_advice}\n\n行程顾问建议：\n{schedule_advice}"),
	)

	// 新建 workflow
	workflow := compose.NewWorkflow[TripRequest, *schema.Message]()
	//
	workflow.
		AddChatTemplateNode("packing_prompt", packingTemplate).
		AddInput(compose.START, compose.MapFields("Destination", "destination"))

	workflow.AddChatTemplateNode("schedule_prompt", scheduleTemplate).
		AddInput(
			compose.START,
			compose.MapFields("Destination", "destination"),
			compose.MapFields("Days", "days"),
		)

	// chat model
	workflow.AddChatModelNode("packing_model", chatModel).
		AddInput("packing_prompt")

	workflow.AddChatModelNode("schedule_model", chatModel).
		AddInput("schedule_prompt")

	// 把上述两个 schema.Message 中提取出 content, 汇总为下一个 summary 节点的输入
	workflow.AddChatTemplateNode("summary_prompt", summaryTemplate).
		AddInput("packing_model", compose.MapFields("Content", "packing_advice")).
		AddInput("schedule_model", compose.MapFields("Content", "schedule_advice"))

	workflow.AddChatModelNode("summary_model", chatModel).
		AddInput("summary_prompt")

	workflow.End().AddInput("summary_model")

	// 编译
	runnable, err := workflow.Compile(ctx)
	if err != nil {
		return fmt.Errorf("Compile failed, err:%w", err)
	}
	// 执行
	req := TripRequest{
		Destination: "北京",
		Days:        5,
	}
	answer, err := runnable.Invoke(ctx, req)
	if err != nil {
		return fmt.Errorf("Invoke failed, err:%w", err)
	}
	fmt.Printf("[%s] %d 天旅行建议：%s", req.Destination, req.Days, answer.Content)
	return nil
}
