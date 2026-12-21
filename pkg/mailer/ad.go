package mailer

import "strings"

// IsAdMail 判断一封邮件是不是广告/批量营销邮件，供列表打 AD 徽章。
//
// 只认发件方自己声明的信号，不猜内容：
//   - List-Unsubscribe：正规批量邮件必须带退订头，验证码/通知类一般没有，
//     这是最可靠的一条，单独命中即算广告。
//   - Precedence: bulk/list/junk：老式批量发送声明。
//   - Outlook 的 inferenceClassification=other 只说明官方没把它当重点邮件，
//     通知类也常在 other 里，单独命中不算；与 List-Id 同时出现才算。
//
// 宁可漏标不可误标：徽章是给用户扫读用的，误标验证码邮件比漏标广告更糟。
func IsAdMail(headers map[string]string, inferenceClassification string) bool {
	get := func(name string) string {
		for k, v := range headers {
			if strings.EqualFold(k, name) {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	if get("List-Unsubscribe") != "" {
		return true
	}
	switch strings.ToLower(get("Precedence")) {
	case "bulk", "list", "junk":
		return true
	}
	if strings.EqualFold(inferenceClassification, "other") && get("List-Id") != "" {
		return true
	}
	return false
}

// ParseHeaderBlock 把 IMAP FETCH 回来的原始头块（只取了几个字段）
// 解析成 name→value，折行按 RFC 5322 展开。
func ParseHeaderBlock(raw []byte) map[string]string {
	out := map[string]string{}
	var name string
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && name != "" {
			out[name] += " " + strings.TrimSpace(line)
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			name = ""
			continue
		}
		name = strings.TrimSpace(key)
		out[name] = strings.TrimSpace(value)
	}
	return out
}
