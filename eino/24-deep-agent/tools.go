package main

import (
	"context"
	"embed"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/cloudwego/eino/adk/filesystem"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

//go:embed input/*
var inputFiles embed.FS

func seedInputFiles(ctx context.Context, backend filesystem.Backend) error {
	entries, err := inputFiles.ReadDir("input")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		content, err := inputFiles.ReadFile("input/" + entry.Name())
		if err != nil {
			return err
		}
		if err := backend.Write(ctx, &filesystem.WriteRequest{
			FilePath: "/input/" + entry.Name(),
			Content:  string(content),
		}); err != nil {
			return err
		}
	}
	return nil
}

type fileInput struct {
	FilePath string `json:"file_path" jsonschema:"required" jsonschema_description:"需要分析的 CSV 文件路径"`
}

type delayedOrder struct {
	OrderID   string  `json:"order_id"`
	UserID    string  `json:"user_id"`
	Amount    float64 `json:"amount"`
	DelayDays int     `json:"delay_days"`
}

type orderAnalysis struct {
	TotalOrders   int            `json:"total_orders"`
	DelayedOrders []delayedOrder `json:"delayed_orders"`
	DelayedAmount float64        `json:"delayed_amount"`
}

type policyInput struct {
	Question string `json:"question" jsonschema:"required" jsonschema_description:"需要查询的售后政策问题"`
}

func newDemoTools(backend filesystem.Backend) (tool.BaseTool, tool.BaseTool, error) {
	analyzeOrdersTool, err := utils.InferTool(
		"analyze_orders",
		"读取 /input/orders.csv，返回订单总数以及全部延迟订单的编号、用户、金额和延迟天数。",
		func(ctx context.Context, input fileInput) (orderAnalysis, error) {
			return analyzeOrders(ctx, backend, input)
		},
	)
	if err != nil {
		return nil, nil, err
	}

	policyTool, err := utils.InferTool(
		"query_after_sales_policy",
		"读取售后政策，回答订单延迟后的跟进和补偿规则。",
		func(ctx context.Context, input policyInput) (string, error) {
			return queryPolicy(ctx, backend, input)
		},
	)
	if err != nil {
		return nil, nil, err
	}
	return analyzeOrdersTool, policyTool, nil
}

func analyzeOrders(ctx context.Context, backend filesystem.Backend, input fileInput) (orderAnalysis, error) {
	if input.FilePath != "/input/orders.csv" {
		return orderAnalysis{}, fmt.Errorf("只允许分析 /input/orders.csv")
	}
	file, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: input.FilePath})
	if err != nil {
		return orderAnalysis{}, err
	}

	reader := csv.NewReader(strings.NewReader(file.Content))
	if _, err := reader.Read(); err != nil {
		return orderAnalysis{}, err
	}

	result := orderAnalysis{}
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return orderAnalysis{}, err
		}
		if len(record) != 5 {
			return orderAnalysis{}, fmt.Errorf("订单记录字段数量错误：%v", record)
		}
		result.TotalOrders++
		if record[3] != "delayed" {
			continue
		}
		amount, err := strconv.ParseFloat(record[2], 64)
		if err != nil {
			return orderAnalysis{}, err
		}
		delayDays, err := strconv.Atoi(record[4])
		if err != nil {
			return orderAnalysis{}, err
		}
		result.DelayedOrders = append(result.DelayedOrders, delayedOrder{
			OrderID:   record[0],
			UserID:    record[1],
			Amount:    amount,
			DelayDays: delayDays,
		})
		result.DelayedAmount += amount
	}
	return result, nil
}

func queryPolicy(ctx context.Context, backend filesystem.Backend, input policyInput) (string, error) {
	file, err := backend.Read(ctx, &filesystem.ReadRequest{FilePath: "/input/after-sales-policy.md"})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("政策问题：%s\n\n%s", input.Question, file.Content), nil
}
