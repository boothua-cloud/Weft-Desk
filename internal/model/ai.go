package model

// 内置助手的对话与出口记录。
//
// 这里只放界面要用的形状，模型消息本身（role/content/tool_calls）留在
// internal/ai 里：那是协议，改起来跟着服务商走，不该混进领域模型。

// AIRef 是答案后面那枚依据 chip。点一下跳到对应页面并高亮目标。
//
// Page 用前端的页面键（overview / acl / routes / terminal），
// Target 是设备名或 IP，留给页面自己定位。
type AIRef struct {
	Label  string `json:"label"`
	Page   string `json:"page"`
	Target string `json:"target"`
}

// AIStep 是一次工具调用在界面上留下的痕迹。
// 详情折叠在「查了 N 项」里，用户不展开就只看到数量和名字。
type AIStep struct {
	Name    string `json:"name"`
	Arg     string `json:"arg"`
	OK      bool   `json:"ok"`
	Ms      int64  `json:"ms"`
	Summary string `json:"summary"`
	// Detail 是这次工具返回的正文（已过凭据拦截），展开后能看到原文。
	// 审计日志也存它的一部分，用来回答「助手当时到底跑了什么」。
	Detail string `json:"detail"`
	// Blocked 是这次返回里被拦下的 L3 条数，>0 时界面要标一行
	Blocked int `json:"blocked"`
}

// AIMessage 是对话里的一条。助手消息带 Steps 与 Refs，用户消息两者都为空。
type AIMessage struct {
	ID      int64    `json:"id"`
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Steps   []AIStep `json:"steps"`
	Refs    []AIRef  `json:"refs"`
	At      string   `json:"at"`
}

// AISession 是历史列表里的一条。
type AISession struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    string `json:"at"`
	Count int    `json:"count"`
}

// AISendLog 是「我到底发出去过什么」的一条记录。
// 不存模型回复：那不是外发内容，存了反而让这份账变得可疑。
type AISendLog struct {
	ID       int64  `json:"id"`
	At       string `json:"at"`
	Model    string `json:"model"`
	Endpoint string `json:"endpoint"`
	// Tools 是这次用到的工具名，逗号分隔
	Tools string `json:"tools"`
	// Fields 是这次外发的字段类别，例如「设备列表」「策略原文」
	Fields string `json:"fields"`
	// Blocked 是出网前被拦下的凭据条数
	Blocked  int `json:"blocked"`
	Prompt   int `json:"prompt"`
	Complete int `json:"complete"`
}
