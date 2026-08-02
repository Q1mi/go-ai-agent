package main

import (
	"context"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

// fixedAgent 用固定数据mock各种专家，让演示聚焦 Agent 协作。
type fixedAgent struct {
	name        string
	description string
	answer      string // mock 回答
}

func (agent *fixedAgent) Name(context.Context) string        { return agent.name }
func (agent *fixedAgent) Description(context.Context) string { return agent.description }

func (agent *fixedAgent) Run(
	_ context.Context,
	_ *adk.AgentInput,
	_ ...adk.AgentRunOption,
) *adk.AsyncIterator[*adk.AgentEvent] {
	iterator, generator := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	go func() {
		defer generator.Close()
		event := adk.EventFromMessage(
			schema.AssistantMessage(agent.answer, nil), nil, schema.Assistant, "",
		)
		event.AgentName = agent.name
		generator.Send(event)
	}()
	return iterator
}

func newPolicyAgent() adk.Agent {
	return &fixedAgent{
		name:        "policy_expert",
		description: "查询物流延期、退款和补偿规则。",
		answer:      "物流延迟一天可以创建延误工单；退款需要人工复核订单状态和履约证据。",
	}
}

func newOrderAgent() adk.Agent {
	return &fixedAgent{
		name:        "order_agent",
		description: "提供订单事实。",
		answer:      "订单 lwz-20260728-1001，商品为Q1mi Pro 降噪耳机，当前状态为运输中。",
	}
}

func newLogisticsAgent() adk.Agent {
	return &fixedAgent{
		name:        "logistics_agent",
		description: "提供物流事实。",
		answer:      "包裹受暴雨影响滞留华北转运中心，预计延迟 1 天。",
	}
}

// qualityAgent 用固定的两轮结果演示 BreakLoop，避免受模型波动影响。
type qualityAgent struct {
	round int
}

func (agent *qualityAgent) Name(context.Context) string {
	return "quality_agent"
}

func (agent *qualityAgent) Description(context.Context) string {
	return "检查售后摘要是否包含事实、处理建议和风险提示。"
}

func (agent *qualityAgent) Run(
	_ context.Context,
	_ *adk.AgentInput,
	_ ...adk.AgentRunOption,
) *adk.AsyncIterator[*adk.AgentEvent] {
	iterator, generator := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	agent.round++

	go func(round int) {
		defer generator.Close()

		answer := "质检未通过：请补充处理建议和风险提示。"
		event := adk.EventFromMessage(
			schema.AssistantMessage(answer, nil), nil, schema.Assistant, "",
		)
		event.AgentName = agent.Name(context.Background())

		if round == 2 {
			event.Output.MessageOutput.Message.Content = "质检通过：事实、处理建议和风险提示完整。"
			event.Action = adk.NewBreakLoopAction(event.AgentName)
		}
		generator.Send(event)
	}(agent.round)

	return iterator
}

func newQualityAgent() adk.Agent {
	return &qualityAgent{}
}
