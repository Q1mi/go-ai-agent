package main

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

const demoOrderID = "lwz-20260728-1001"

type orderQuery struct {
	OrderID string `json:"order_id" jsonschema:"required" jsonschema_description:"订单号，例如 lwz-20260728-1001"`
}

type orderResult struct {
	Found      bool   `json:"found"`
	OrderID    string `json:"order_id,omitempty"`
	Product    string `json:"product,omitempty"`
	Status     string `json:"status,omitempty"`
	PromisedAt string `json:"promised_at,omitempty"`
	Message    string `json:"message,omitempty"`
}

type logisticsResult struct {
	Found         bool   `json:"found"`
	OrderID       string `json:"order_id,omitempty"`
	Status        string `json:"status,omitempty"`
	LatestEvent   string `json:"latest_event,omitempty"`
	LatestEventAt string `json:"latest_event_at,omitempty"`
	Message       string `json:"message,omitempty"`
}

func newDemoTools() ([]tool.BaseTool, error) {
	queryOrderTool, err := utils.InferTool(
		"query_order",
		"根据订单号查询商品、订单状态和承诺送达时间。",
		queryOrder,
	)
	if err != nil {
		return nil, err
	}

	queryLogisticsTool, err := utils.InferTool(
		"query_logistics",
		"根据订单号查询最新物流状态和轨迹。",
		queryLogistics,
	)
	if err != nil {
		return nil, err
	}
	return []tool.BaseTool{queryOrderTool, queryLogisticsTool}, nil
}

func queryOrder(ctx context.Context, input orderQuery) (orderResult, error) {
	if err := ctx.Err(); err != nil {
		return orderResult{}, err
	}
	if input.OrderID != demoOrderID {
		return orderResult{Found: false, Message: fmt.Sprintf("没有找到订单 %s", input.OrderID)}, nil
	}
	return orderResult{
		Found:      true,
		OrderID:    demoOrderID,
		Product:    "Q1mi牌 Pro 降噪耳机",
		Status:     "运输中",
		PromisedAt: "2026-07-27 20:00",
	}, nil
}

func queryLogistics(ctx context.Context, input orderQuery) (logisticsResult, error) {
	if err := ctx.Err(); err != nil {
		return logisticsResult{}, err
	}
	if input.OrderID != demoOrderID {
		return logisticsResult{Found: false, Message: fmt.Sprintf("没有找到订单 %s 的物流信息", input.OrderID)}, nil
	}
	return logisticsResult{
		Found:         true,
		OrderID:       demoOrderID,
		Status:        "运输延误",
		LatestEvent:   "受暴雨影响，包裹滞留华北转运中心，预计延迟 1 天",
		LatestEventAt: "2026-07-28 08:40",
	}, nil
}
