package models

// Models 注册所有模型
var Models = []interface{}{
	&User{},
	&AdminAccount{},
	&UserLLM{},
	&Bot{},
	&BotMessage{},
	&BotAttachment{},
	&BotRun{},
	&BotToolEvent{},
	&BotToolUsage{},
	&BotMemory{},
	&BotRoutine{},
	&DeletedBotUsage{},
	&GroupChat{},
	&GroupRoutine{},
	&GroupMember{},
	&GroupMessage{},
	&GroupAttachment{},
	&GroupRun{},
	&GroupTurn{},
	&LLMSettings{},
	&MCPServer{},
	&ChatShare{},
	&Subscription{},
	&SubscriptionTransaction{},
}
