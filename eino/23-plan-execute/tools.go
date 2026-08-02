package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

type weatherQuery struct {
	City string `json:"city" jsonschema:"required" jsonschema_description:"城市，例如北京"`
	Date string `json:"date" jsonschema:"required" jsonschema_description:"日期，格式为 YYYY-MM-DD"`
}

type weatherResult struct {
	City            string `json:"city"`
	Date            string `json:"date"`
	Weather         string `json:"weather"`
	OutdoorSuitable bool   `json:"outdoor_suitable"`
	Advice          string `json:"advice"`
}

type activityQuery struct {
	City         string `json:"city" jsonschema:"required" jsonschema_description:"活动城市"`
	ActivityType string `json:"activity_type" jsonschema:"required" jsonschema_description:"活动类型：indoor 或 outdoor"`
	People       int    `json:"people" jsonschema:"required" jsonschema_description:"参加人数"`
	Budget       int    `json:"budget" jsonschema:"required" jsonschema_description:"总预算，单位为元"`
}

type activity struct {
	Name      string `json:"name"`
	Duration  string `json:"duration"`
	TotalCost int    `json:"total_cost"`
	Feature   string `json:"feature"`
}

type activityResult struct {
	ActivityType string     `json:"activity_type"`
	Options      []activity `json:"options"`
	Message      string     `json:"message,omitempty"`
}

func newDemoTools() ([]tool.BaseTool, error) {
	weatherTool, err := utils.InferTool(
		"query_weather",
		"查询指定城市和日期的天气，判断是否适合户外活动。",
		queryWeather,
	)
	if err != nil {
		return nil, err
	}

	activityTool, err := utils.InferTool(
		"search_activities",
		"根据城市、室内或户外类型、人数和总预算查询团建活动。天气不适合户外时应查询 indoor。",
		searchActivities,
	)
	if err != nil {
		return nil, err
	}
	return []tool.BaseTool{weatherTool, activityTool}, nil
}

func queryWeather(ctx context.Context, input weatherQuery) (weatherResult, error) {
	if err := ctx.Err(); err != nil {
		return weatherResult{}, err
	}
	if strings.TrimSuffix(input.City, "市") != "北京" || input.Date != "2026-08-08" {
		return weatherResult{}, fmt.Errorf("课堂天气数据只包含北京 2026-08-08")
	}
	return weatherResult{
		City:            input.City,
		Date:            input.Date,
		Weather:         "大雨，最高气温 29°C",
		OutdoorSuitable: false,
		Advice:          "取消户外安排，优先选择交通便利的室内活动。",
	}, nil
}

func searchActivities(ctx context.Context, input activityQuery) (activityResult, error) {
	if err := ctx.Err(); err != nil {
		return activityResult{}, err
	}
	if strings.TrimSuffix(input.City, "市") != "北京" || input.People != 3 {
		return activityResult{}, fmt.Errorf("课堂活动数据只包含北京 3 人团建")
	}

	activityType := strings.ToLower(strings.TrimSpace(input.ActivityType))
	var options []activity
	switch activityType {
	case "indoor", "室内":
		activityType = "indoor"
		options = []activity{
			{Name: "三人协作密室套餐", Duration: "2.5 小时", TotalCost: 480, Feature: "强调沟通和协作，地铁站步行 5 分钟"},
			{Name: "团队陶艺体验", Duration: "3 小时", TotalCost: 540, Feature: "每人完成一件作品，场地提供茶歇"},
		}
	case "outdoor", "户外":
		activityType = "outdoor"
		options = []activity{
			{Name: "奥森公园定向挑战", Duration: "3 小时", TotalCost: 360, Feature: "需要连续户外步行"},
		}
	default:
		return activityResult{}, fmt.Errorf("activity_type 只支持 indoor 或 outdoor")
	}

	result := activityResult{ActivityType: activityType}
	for _, option := range options {
		if option.TotalCost <= input.Budget {
			result.Options = append(result.Options, option)
		}
	}
	if len(result.Options) == 0 {
		result.Message = fmt.Sprintf("没有找到总价不超过 %d 元的活动", input.Budget)
	}
	return result, nil
}
