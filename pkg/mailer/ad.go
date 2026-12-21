package mailer

import "strings"

// IsAdMail 判断一封邮件是不是广告/批量营销邮件，供列表打 AD 徽章。
//
// 只认发件方自己声明的信号，不猜内容：
//   - Precedence: bulk/junk：批量营销声明，单独命中即算广告。
//   - List-Unsubscribe 且没有 List-Id：营销邮件带退订头但不是邮件列表；
//     GitHub 这类通知邮件退订头与 List-Id 同时带（订阅的是某个仓库/话题），
//     那是通知不是广告，不能只看退订头。
//   - Outlook 的 inferenceClassification=other 只说明官方没把它当重点邮件，
//     通知类也常在 other 里，不单独作为判定依据。
//
// 宁可漏标不可误标：徽章是给用户扫读用的，误标通知/验证码邮件比漏标广告更糟。
// 第二个参数是 Outlook 官方分类，目前不参与判定，保留给以后放宽规则用。
func IsAdMail(headers map[string]string, _ string) bool {
	get := func(name string) string {
		for k, v := range headers {
			if strings.EqualFold(k, name) {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	switch strings.ToLower(get("Precedence")) {
	case "bulk", "junk":
		return true
	}
	if get("List-Unsubscribe") != "" && get("List-Id") == "" {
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
