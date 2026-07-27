package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino/components/prompt"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// eino 编排：graph branch

func main() {
	if err := runGraph(context.Background()); err != nil {
		log.Fatalf("runGraph failed, err:%v", err)
	}
}

type Order struct {
	Price   float64 `json:"price"`
	VIP     bool    `json:"vip"`
	OrderID string  `json:"order_id"`
	Info    string  `json:"info"`
	Status  int     `json:"status"`
}

func runGraph(ctx context.Context) error {
	// 准备节点
	chatModel, err := ark.NewChatModel(ctx, &ark.ChatModelConfig{
		APIKey:  os.Getenv("DOUBAO_API_KEY"),
		Model:   os.Getenv("DOUBAO_MODEL"),
		BaseURL: os.Getenv("DOUBAO_BASE_URL"),
	})
	if err != nil {
		return fmt.Errorf("初始化模型失败: %w", err)
	}

	// lambda 节点，准备输入的订单数据
	prepareOrder := func(_ context.Context, order Order) (map[string]any, error) {
		if order.Price <= 0 {
			return nil, fmt.Errorf("无效的订单金额")
		}
		finalPrice := order.Price
		if order.VIP {
			finalPrice *= 0.8
		}
		return map[string]any{
			"original_price": fmt.Sprintf("%.2f", order.Price),
			"final_price":    fmt.Sprintf("%.2f", finalPrice),
			"is_vip":         order.VIP,
		}, nil
	}

	// 提示词：根据订单是否为vip 使用不同的提示词
	// 普通订单提示词
	tpl := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是一个电商订单通知助手，语气温暖、清晰，避免制造购买压力。"),
		schema.UserMessage("尊敬的客户，您好：\n订单金额:{final_price}元\n"+
			"请生成两到三句话的订单通知，并用一句话自然介绍 VIP 八折优惠权益。"),
	)
	// VIP 订单通知
	vipTpl := prompt.FromMessages(
		schema.FString,
		schema.SystemMessage("你是一个电商订单通知助手，语气温暖、克制，突出会员专属权益。"),
		schema.UserMessage("尊敬的VIP客户，您好：\n订单原价：{original_price} 元，VIP 专属价:{final_price}元\n"+
			"请生成两到三句话的订单通知，明确本次享受了 VIP 专属的八折优惠权益。"),
	)

	// 创建 graph
	graph := compose.NewGraph[Order, *schema.Message]()

	const (
		nodeKeyOfPrepareOrder = "prepare"
		nodeKeyOfTPl          = "tpl"
		nodeKeyOfVIPTpl       = "vip_tpl"
		nodeKeyOfChatModel    = "chatModel"
	)

	// 添加节点
	if err := graph.AddLambdaNode(nodeKeyOfPrepareOrder, compose.InvokableLambda(prepareOrder)); err != nil {
		return fmt.Errorf("AddLambdaNode failed, err:%w", err)
	}
	if err := graph.AddChatTemplateNode(nodeKeyOfTPl, tpl); err != nil {
		return fmt.Errorf("AddChatTemplateNode failed, err:%w", err)
	}
	if err := graph.AddChatTemplateNode(nodeKeyOfVIPTpl, vipTpl); err != nil {
		return fmt.Errorf("AddChatTemplateNode failed, err:%w", err)
	}
	if err := graph.AddChatModelNode(nodeKeyOfChatModel, chatModel); err != nil {
		return fmt.Errorf("AddChatModelNode failed, err:%w", err)
	}

	// 加边
	_ = graph.AddEdge(compose.START, nodeKeyOfPrepareOrder)
	// 加 branch 条件分支
	cond := func(_ context.Context, input map[string]any) (string, error) {
		isVIP, ok := input["is_vip"].(bool)
		if !ok {
			return "", fmt.Errorf("invalid input in branch")
		}
		if isVIP {
			return nodeKeyOfVIPTpl, nil
		}
		return nodeKeyOfTPl, nil
	}
	judgeBranch := compose.NewGraphBranch(cond, map[string]bool{
		nodeKeyOfTPl:    true,
		nodeKeyOfVIPTpl: true,
	})
	_ = graph.AddBranch(nodeKeyOfPrepareOrder, judgeBranch)

	graph.AddEdge(nodeKeyOfTPl, nodeKeyOfChatModel)
	graph.AddEdge(nodeKeyOfVIPTpl, nodeKeyOfChatModel)

	graph.AddEdge(nodeKeyOfChatModel, compose.END)
	// 编译
	runnable, err := graph.Compile(ctx)
	if err != nil {
		return fmt.Errorf("Compile failed, err:%w", err)
	}
	// 执行
	orders := []Order{
		{OrderID: "lwz-1234567", Price: 100, VIP: false},
		{OrderID: "lwz-7654321", Price: 100, VIP: true},
	}
	for _, order := range orders {
		output, err := runnable.Stream(ctx, order)
		if err != nil {
			return fmt.Errorf("runnable.Stream failed, err:%w", err)
		}
		defer output.Close()

		fmt.Printf("【订单：%s vip=%t】\n", order.OrderID, order.VIP)
		for {
			chunk, err := output.Recv()
			if err != nil {
				if err == io.EOF {
					break
				}
				return fmt.Errorf("output.Recv failed, err:%w", err)
			}
			fmt.Print(chunk.Content)
		}
		fmt.Println()
	}
	return nil
}
