import { LinkButton } from "@cloudflare/kumo/components/button";
import {
  ArrowRight,
  ArrowsClockwise,
  Code,
  EnvelopeSimple,
  FolderSimple,
  ShieldCheck,
  Tray,
} from "@phosphor-icons/react";
import { useAuthStore } from "@/store/authStore";

// 访客在注册前可以先查看服务范围与当前收费；价格和额度集中在定价页，
// 避免管理员调整套餐后，首页残留另一份过期数字。
//
// 版式上刻意不再是「一行大标题 + 一段话 + 两个按钮」：那版在宽屏上
// 右半边和下半边全是空的，读起来像没做完。左文案右产品示意，
// 下面三张能力卡把「托管之后能干什么」说清，访客不用注册就知道
// 这是不是他要的东西。示意面板里的账号是 example 域名，不冒充真实数据。

const FEATURES = [
  {
    icon: Tray,
    title: "统一收信",
    body: "Outlook、Gmail 与主流 IMAP 账号收进同一个工作台，按分组、状态、未读筛选，点开即读。",
  },
  {
    icon: ArrowsClockwise,
    title: "令牌自动轮换",
    body: "OAuth 令牌定时刷新并加密持久化，授权失效的账号单独标出，批量复核、批量清理。",
  },
  {
    icon: Code,
    title: "只读 API 接入",
    body: "每个工作空间一把只读 Key，脚本和 Agent 直接取信，拿不到凭据明文，也改不了任何东西。",
  },
];

const PREVIEW_ROWS = [
  { email: "alice@outlook.com", group: "默认分组", status: "凭据正常", unread: 3, ok: true },
  { email: "bob@gmail.com", group: "工作", status: "凭据正常", unread: 0, ok: true },
  { email: "carol@example.com", group: "工作", status: "授权失效", unread: 0, ok: false },
  { email: "dave@163.com", group: "备用", status: "凭据正常", unread: 12, ok: true },
];

export default function HomePage() {
  // 已登录的人看到「免费开始」没有意义，他要的是回到工作台。
  const authed = useAuthStore((state) => state.isAuthenticated);

  return (
    <div className="shell flex flex-1 flex-col justify-center py-14 sm:py-20">
      <div className="grid items-center gap-12 lg:grid-cols-[minmax(0,1.05fr)_minmax(0,0.95fr)] lg:gap-16">
        <section>
          <p className="eyebrow inline-flex items-center gap-2 rounded-lg border border-kumo-line bg-kumo-tint px-3 py-1.5 text-kumo-subtle">
            <EnvelopeSimple size={14} aria-hidden />
            Outlook OAuth · Gmail · IMAP
          </p>
          <h1 className="display-xl mt-6 max-w-2xl text-balance text-kumo-strong">
            第三方邮箱集中托管与批量运维
          </h1>
          <p className="mt-6 max-w-xl text-lg leading-relaxed text-kumo-default">
            把散在各处的邮箱账号收进一个工作台：统一收信、定时轮换令牌、独立代理路由，
            凭据加密托管，失效账号一眼可见。
          </p>
          <div className="mt-9 flex flex-wrap gap-3">
            <LinkButton href={authed ? "/mail" : "/register"} variant="secondary" size="lg">
              {authed ? "进入控制台" : "免费注册体验"}
              <ArrowRight size={14} />
            </LinkButton>
            <LinkButton href="/pricing" variant="secondary" size="lg">
              查看价格与额度
            </LinkButton>
          </div>
          <p className="mt-6 flex items-center gap-2 text-sm text-kumo-subtle">
            <ShieldCheck size={16} aria-hidden />
            凭据落库前 AES-256-GCM 加密，列表与 API 永不回显明文。
          </p>
        </section>

        <section
          aria-label="工作台示意"
          className="overflow-hidden rounded-xl border border-kumo-line bg-kumo-base"
        >
          <div className="flex items-center justify-between border-b border-kumo-hairline px-5 py-3.5">
            <span className="flex items-center gap-2 text-sm font-medium text-kumo-strong">
              <FolderSimple size={16} aria-hidden />
              全部账号
            </span>
            <span className="text-xs text-kumo-subtle">示意界面</span>
          </div>
          <ul className="rule-list">
            {PREVIEW_ROWS.map((row) => (
              <li key={row.email} className="flex items-center gap-3 px-5 py-3.5">
                <span
                  aria-hidden
                  className="flex size-8 shrink-0 items-center justify-center rounded-full bg-kumo-tint text-xs font-semibold text-kumo-strong uppercase"
                >
                  {row.email[0]}
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium text-kumo-strong">
                    {row.email}
                  </span>
                  <span className="block text-xs text-kumo-subtle">{row.group}</span>
                </span>
                {row.unread > 0 && (
                  <span className="rounded-md bg-kumo-tint px-2 py-0.5 text-xs font-medium text-kumo-strong tabular-nums">
                    {row.unread} 未读
                  </span>
                )}
                <span
                  className={`flex shrink-0 items-center gap-1.5 text-xs ${
                    row.ok ? "text-kumo-success" : "text-kumo-danger"
                  }`}
                >
                  <span aria-hidden className="size-1.5 rounded-full bg-current" />
                  {row.status}
                </span>
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap gap-x-5 gap-y-1 border-t border-kumo-hairline bg-kumo-canvas px-5 py-3 text-xs text-kumo-subtle">
            <span>批量导入</span>
            <span>分组管理</span>
            <span>失效复核</span>
            <span>导出凭据</span>
          </div>
        </section>
      </div>

      <section className="mt-16 grid gap-4 sm:mt-20 md:grid-cols-3">
        {FEATURES.map(({ icon: Icon, title, body }) => (
          <article key={title} className="rounded-xl border border-kumo-line bg-kumo-base p-6">
            <span className="flex size-10 items-center justify-center rounded-lg bg-kumo-tint text-kumo-strong">
              <Icon size={20} aria-hidden />
            </span>
            <h2 className="mt-4 text-base font-semibold text-kumo-strong">{title}</h2>
            <p className="mt-2 text-sm leading-relaxed text-kumo-subtle">{body}</p>
          </article>
        ))}
      </section>
    </div>
  );
}
