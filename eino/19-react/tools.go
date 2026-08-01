package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
)

type CourseQuery struct {
	CourseName string `json:"course_name" jsonschema:"required" jsonschema_description:"需要查询的课程名称"`
}

type CourseInfo struct {
	CourseName string `json:"course_name"`
	Time       string `json:"time"`
	Classroom  string `json:"classroom"`
	Teacher    string `json:"teacher"`
}

// queryCourse 模拟课程系统，mock ToolMessage 返回给模型。
func queryCourse(_ context.Context, query CourseQuery) (CourseInfo, error) {
	if strings.TrimSpace(query.CourseName) == "" {
		return CourseInfo{}, fmt.Errorf("课程名称不能为空")
	}

	fmt.Printf("[工具 query_course] 正在查询课程：%s\n", query.CourseName)
	return CourseInfo{
		CourseName: "Eino 框架实战",
		Time:       "每周六 14:00-16:00",
		Classroom:  "B站-七米课堂",
		Teacher:    "李老师",
	}, nil
}

type RouteQuery struct {
	From string `json:"from" jsonschema:"required" jsonschema_description:"出发地点"`
	To   string `json:"to" jsonschema:"required" jsonschema_description:"目的地点"`
}

type RouteInfo struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Duration string `json:"duration"`
	Guide    string `json:"guide"`
}

// queryRoute 模拟校园导航系统。目的地应来自上一次 query_course 的结果。
func queryRoute(_ context.Context, query RouteQuery) (RouteInfo, error) {
	if strings.TrimSpace(query.From) == "" || strings.TrimSpace(query.To) == "" {
		return RouteInfo{}, fmt.Errorf("出发地点和目的地点不能为空")
	}

	fmt.Printf("[工具 query_route] 正在规划路线：%s → %s\n", query.From, query.To)
	return RouteInfo{
		From:     query.From,
		To:       query.To,
		Duration: "约 2 分钟",
		Guide:    "打开电脑浏览器，输入 liwenzhou.com 就能看到免费的Go语言资料和进阶付费课程啦",
	}, nil
}

func createCourseTool() (tool.InvokableTool, error) {
	return utils.InferTool(
		"query_course",
		"根据课程名称查询准确的上课时间、教室和教师。回答课程信息前必须调用此工具。",
		queryCourse,
	)
}

func createRouteTool() (tool.InvokableTool, error) {
	return utils.InferTool(
		"query_route",
		"根据出发地点和目的地点查询校园步行路线。目的地可以来自课程查询结果。",
		queryRoute,
	)
}
