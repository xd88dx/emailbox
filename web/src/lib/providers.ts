// 系统支持的服务商清单，是后端 Providers 表（pkg/mailer/provider.go）
// 的用户可见版本：编辑账号时下拉选择，选已知服务商自动带出 IMAP 主机。
// 两边改动要同步，code 是存库的值，不要改名。
export interface ProviderOption {
  code: string;
  label: string;
  imapHost: string;
  imapPort: number;
}

export const PROVIDER_OPTIONS: ProviderOption[] = [
  { code: "outlook", label: "Outlook", imapHost: "outlook.live.com", imapPort: 993 },
  { code: "gmail", label: "Gmail", imapHost: "imap.gmail.com", imapPort: 993 },
  { code: "qq", label: "QQ邮箱", imapHost: "imap.qq.com", imapPort: 993 },
  { code: "163", label: "163邮箱", imapHost: "imap.163.com", imapPort: 993 },
  { code: "126", label: "126邮箱", imapHost: "imap.126.com", imapPort: 993 },
  { code: "yahoo", label: "Yahoo", imapHost: "imap.mail.yahoo.com", imapPort: 993 },
  { code: "2925", label: "2925邮箱", imapHost: "imap.2925.com", imapPort: 993 },
  { code: "sina", label: "新浪邮箱", imapHost: "imap.sina.com", imapPort: 993 },
  { code: "custom", label: "自定义 IMAP", imapHost: "", imapPort: 993 },
];

export function providerLabel(code: string): string {
  return PROVIDER_OPTIONS.find((p) => p.code === code)?.label ?? code;
}
