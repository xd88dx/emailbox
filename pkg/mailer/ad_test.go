package mailer

import "testing"

func TestIsAdMail(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		infer   string
		want    bool
	}{
		{"退订头无 List-Id", map[string]string{"List-Unsubscribe": "<https://x/unsub>"}, "focused", true},
		{"bulk 声明", map[string]string{"Precedence": "bulk"}, "", true},
		{"GitHub 通知不算广告", map[string]string{"List-Unsubscribe": "<https://github.com/unsub>", "List-Id": "<repo.owner.github.com>", "Precedence": "list"}, "other", false},
		{"other 加 List-Id 不算", map[string]string{"List-Id": "<news.x>"}, "other", false},
		{"只有 other 不算", nil, "other", false},
		{"只有 List-Id 不算", map[string]string{"List-Id": "<dev.x>"}, "focused", false},
		{"验证码邮件", map[string]string{"From": "noreply@x"}, "focused", false},
		{"空退订头不算", map[string]string{"List-Unsubscribe": " "}, "", false},
	}
	for _, tc := range cases {
		if got := IsAdMail(tc.headers, tc.infer); got != tc.want {
			t.Errorf("%s: IsAdMail = %v，期望 %v", tc.name, got, tc.want)
		}
	}
}

func TestParseHeaderBlock(t *testing.T) {
	raw := []byte("List-Unsubscribe: <https://x/unsub>,\r\n <mailto:u@x>\r\nPrecedence: bulk\r\n\r\n")
	headers := ParseHeaderBlock(raw)
	if headers["Precedence"] != "bulk" {
		t.Errorf("Precedence = %q", headers["Precedence"])
	}
	if !IsAdMail(headers, "") {
		t.Error("带退订头的头块应判为广告")
	}
}
