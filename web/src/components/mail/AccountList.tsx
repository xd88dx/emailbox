import { Badge } from "@cloudflare/kumo/components/badge";
import { Button, LinkButton } from "@cloudflare/kumo/components/button";
import { Checkbox } from "@cloudflare/kumo/components/checkbox";
import { Pagination } from "@cloudflare/kumo/components/pagination";
import { Select } from "@cloudflare/kumo/components/select";
import { PencilSimple, Tray } from "@phosphor-icons/react";
import { memo, useEffect, useRef } from "react";
import type { AccountStatus, MailAccount } from "@/api/mail";
import type { RecentItem } from "@/store/jobStore";
import { displayUnreadCount, type DefaultFolder } from "@/lib/mailPrefs";
import { providerLabel } from "@/lib/providers";
import { useSelectionStore } from "@/store/selectionStore";
import { EmptyState } from "./EmptyState";
import { StatusDot } from "./StatusDot";
import { VirtualList } from "./VirtualList";

const STATUS_LABEL: Record<AccountStatus, { label: string; variant: string }> = {
  active: { label: "正常", variant: "green" },
  disabled: { label: "已停用", variant: "neutral" },
  // banned 是协议层识别到「账号被封」时置位的，视觉上要和普通停用区分开
  banned: { label: "已封禁", variant: "red" },
};

// 列宽用 grid 而不是 table：虚拟化要给每行绝对定位，table 布局做不到。
//
// 按**容器**宽度而不是视口宽度切换列数（@container）：这一栏夹在左栏和右栏中间，
// 1440 的视口下它自己只有 570px 左右。此前用的是一组固定列宽，加起来 716px，
// 于是最后一列直接溢出、飘到右栏的邮件列表上面去了。
// 视口断点在这里没有意义——决定放不放得下的是这一栏自己有多宽。
//
// 窄：复选框 / 邮箱 / 状态 / 令牌 / 操作
// 宽（@3xl 起）：再加回 服务商
const COLUMNS_NARROW = "grid-cols-[2.5rem_minmax(0,1fr)_5rem_5rem_2.25rem]";
const COLUMNS_WIDE = "@3xl:grid-cols-[2.5rem_minmax(0,1fr)_7rem_5rem_5rem_2.25rem]";
const GRID = `grid items-center gap-2 ${COLUMNS_NARROW} ${COLUMNS_WIDE}`;
// 次要列：窄的时候整格不渲染，列数才和上面的模板对得上。
const SECONDARY_CELL = "hidden @3xl:flex";
const ROW_HEIGHT = 44;
// 上限对齐后端 model.MaxAccountPageSize。
const PAGE_SIZES = [25, 50, 100, 200];

interface AccountListProps {
  accounts: MailAccount[];
  loading: boolean;
  // activeID 是右侧邮件栏正在看的那个账号，列表里高亮出来，
  // 否则用户滚动几屏之后就不知道右边的邮件属于哪个邮箱了。
  activeID: string | null;
  onSelect: (account: MailAccount) => void;
  // 悬停 / 聚焦账号行时预取邮件面板 chunk 与该账号的邮件列表，
  // 点击时不用再等网络。
  onPrefetch?: (account: MailAccount) => void;
  onEdit: (account: MailAccount) => void;
  page: number;
  perPage: number;
  total: number;
  onPageChange: (page: number) => void;
  onPerPageChange: (perPage: number) => void;
  // 收信检查的逐账号结果:成功且无新邮件显示绿点,失败显示红点。
  checkResults?: Record<string, RecentItem>;
  // 未读数是否采信 checkResults 里的实时快照。任务结束后应改回库里的值，
  // 否则「已读/删除后未读数减少」会被旧快照盖住。
  unreadFromCheck?: boolean;
  // 角标口径与本机信箱偏好一致：all = 收件箱+垃圾箱，inbox = 只看收件箱。
  unreadScope: DefaultFolder;
  // 点「授权失效」标签重新检测该账号（与令牌页账号检测同一任务）。
  onCheckAccount?: (account: MailAccount) => void;
  checkingIDs?: ReadonlySet<string>;
}

export function AccountList({
  accounts,
  loading,
  activeID,
  onSelect,
  onPrefetch,
  onEdit,
  page,
  perPage,
  total,
  onPageChange,
  onPerPageChange,
  checkResults,
  unreadFromCheck = false,
  unreadScope,
  onCheckAccount,
  checkingIDs,
}: AccountListProps) {
  const selected = useSelectionStore((s) => s.selected);
  const selectPage = useSelectionStore((s) => s.selectPage);
  const clearPage = useSelectionStore((s) => s.clearPage);

  const pageIDs = accounts.map((a) => a.id);
  const allOnPageSelected = pageIDs.length > 0 && pageIDs.every((id) => selected.has(id));

  if (loading) {
    return <p className="p-6 text-sm text-kumo-subtle">加载中…</p>;
  }

  return (
    // @container 让列数跟着这一栏自己的可见宽度走。横向滚动放在这一层：
    // 紧凑视口下内层撑出最小宽度，表头 / 虚拟列表 / 分页三者一起左右滚，
    // 分页不再单独滚（否则会出现两条横向滚动条）。overflow-y-hidden 把纵向
    // 滚动留给 VirtualList，避免这里再套出一条竖滚动条。
    <div className="@container flex min-h-0 flex-1 flex-col overflow-x-auto overflow-y-hidden">
      <div className="flex min-h-0 min-w-[40rem] flex-1 flex-col md:min-w-0">
        <div
          className={`${GRID} h-(--ebx-subhead-h) shrink-0 border-b border-kumo-line px-4 text-xs text-kumo-subtle`}
        >
          <Checkbox
            checked={allOnPageSelected}
            onCheckedChange={() => (allOnPageSelected ? clearPage(pageIDs) : selectPage(pageIDs))}
            aria-label="全选当前页"
          />
          <span className="font-medium">邮箱</span>
          <span className={`${SECONDARY_CELL} font-medium`}>服务商</span>
          <span className="font-medium">状态</span>
          <span className="font-medium">令牌</span>
          <span className="sr-only">操作</span>
        </div>

        {accounts.length === 0 ? (
          <EmptyState
            icon={Tray}
            title="暂无符合条件的邮箱账号"
            description="批量导入 Outlook、Gmail 或 IMAP 账号凭据后，这里会按未读与状态排好。也可以先调整当前筛选条件。"
            action={
              <LinkButton href="/mail/import" variant="secondary">
                导入邮箱账号
              </LinkButton>
            }
          />
        ) : (
          <VirtualList
            items={accounts}
            rowHeight={ROW_HEIGHT}
            className="min-h-0 flex-1"
            renderRow={(account) => (
              <AccountRow
                account={account}
                active={account.id === activeID}
                onSelect={onSelect}
                onPrefetch={onPrefetch}
                onEdit={onEdit}
                check={checkResults?.[account.id]}
                unreadFromCheck={unreadFromCheck}
                unreadScope={unreadScope}
                onCheckAccount={onCheckAccount}
                checking={checkingIDs?.has(account.id) ?? false}
              />
            )}
          />
        )}

        {/* 分页常驻（只要有账号就显示）。后端每页最多 200 条，
          没有这一条的时候，第 51 个账号往后在界面上根本不存在。

          只借用 Kumo 的 Controls（纯图标翻页按钮），信息和每页条数自己写：
          Pagination.Info / PageSize 的文案是写死的英文（"Showing 1-50 of 50"、"Per page"），
          放进一个全中文的界面里很突兀，而 Kumo 没给它们留文案接口。 */}
        {total > 0 && (
          <div className="flex shrink-0 items-center gap-3 border-t border-kumo-line px-4 py-2">
            <Pagination page={page} setPage={onPageChange} perPage={perPage} totalCount={total}>
              {/* 信息文本按容器宽度分两档。这一栏被左右夹着，四栏都展开时只有 400 多像素，
                完整的「第 1–50 条，共 200 条」会把整条分页挤到换行。
                窄的时候总数比区间重要——用户先想知道一共多少个。 */}
              <span className="shrink-0 whitespace-nowrap text-xs text-kumo-subtle tabular-nums @2xl:hidden">
                共 {total} 条
              </span>
              <span className="hidden shrink-0 whitespace-nowrap text-xs text-kumo-subtle tabular-nums @2xl:inline">
                第 {(page - 1) * perPage + 1}–{Math.min(page * perPage, total)} 条，共 {total} 条
              </span>
              <Pagination.Separator />
              <label className="flex shrink-0 items-center gap-1.5 text-xs text-kumo-subtle">
                <span className="hidden whitespace-nowrap @2xl:inline">每页</span>
                {/* 选项上限跟后端的 MaxAccountPageSize(200) 对齐：给出更大的值也会被后端截断，
                  界面上却写着「每页 500」，看起来像是丢了数据。 */}
                <Select
                  size="sm"
                  className="w-18"
                  aria-label="每页条数"
                  items={PAGE_SIZES.map((n) => ({ label: String(n), value: String(n) }))}
                  value={String(perPage)}
                  onValueChange={(value: string | null) => onPerPageChange(Number(value) || 50)}
                />
              </label>
              <Pagination.Controls />
            </Pagination>
          </div>
        )}
      </div>
    </div>
  );
}

// memo：任务事件 / 选中变化会让父级频繁重渲染，
// 没变的行不该跟着重画（check 按账号引用比较，更新只换被更新的那一行）。
const AccountRow = memo(function AccountRow({
  account,
  active,
  onSelect,
  onPrefetch,
  onEdit,
  check,
  unreadFromCheck,
  unreadScope,
  onCheckAccount,
  checking,
}: {
  account: MailAccount;
  active: boolean;
  onSelect: (account: MailAccount) => void;
  onPrefetch?: (account: MailAccount) => void;
  onEdit: (account: MailAccount) => void;
  check?: RecentItem;
  unreadFromCheck: boolean;
  unreadScope: DefaultFolder;
  onCheckAccount?: (account: MailAccount) => void;
  checking: boolean;
}) {
  // 只订阅这一行的选中状态，避免勾选任何一行都让整张列表重渲染。
  const checked = useSelectionStore((s) => s.selected.has(account.id));
  // 悬停停留一小会儿才预取：鼠标扫过一整列账号时不该每个都打一次上游。
  const hoverTimer = useRef<number | null>(null);
  useEffect(
    () => () => {
      if (hoverTimer.current) window.clearTimeout(hoverTimer.current);
    },
    [],
  );
  const hoverPrefetch = () => {
    if (hoverTimer.current) window.clearTimeout(hoverTimer.current);
    hoverTimer.current = window.setTimeout(() => onPrefetch?.(account), 150);
  };
  const cancelHoverPrefetch = () => {
    if (hoverTimer.current) window.clearTimeout(hoverTimer.current);
    hoverTimer.current = null;
  };
  const toggle = useSelectionStore((s) => s.toggle);
  // 任务运行中采信实时快照（列表还没重取，库里的值反而是旧的）；
  // 任务结束后库里的值才是最新的，继续用快照会把刚减少的未读数盖回去。
  // 快照与库里都是收件箱、垃圾箱两个原始数，显示时按本机偏好取口径。
  const displayUnread =
    unreadFromCheck && check?.unread !== undefined
      ? displayUnreadCount({ inbox: check.unread, junk: check.unreadJunk ?? 0 }, unreadScope)
      : displayUnreadCount(
          { inbox: account.unread_count, junk: account.junk_unread_count },
          unreadScope,
        );
  const checkFailed = check?.status === "failed";
  // 绿点表达「查过,确实没有未读」。不能只看 displayUnread === 0:unread_count
  // 的默认值同样是 0,从没检查过的账号会被误标成「已检查无新邮件」。
  // unread_checked_at 由收信检查与列表刷新写回,是这个 0 来自检查的凭据——
  // 之前只认本轮任务的结果,页面重开后历史检查过的账号就失去了绿点。
  // 判断也按当前口径：选收件箱时垃圾箱有未读不影响绿点，选已收信时影响。
  const checkedNoMail =
    (check?.status === "success" &&
      check.unread !== undefined &&
      displayUnreadCount({ inbox: check.unread, junk: check.unreadJunk ?? 0 }, unreadScope) ===
        0) ||
    (displayUnread === 0 && account.unread_checked_at !== null);

  return (
    <div
      className={`${GRID} border-b border-kumo-hairline px-4 text-sm ${
        active ? "bg-ebx-row-active" : "hover:bg-ebx-row-active"
      }`}
      style={{ height: ROW_HEIGHT }}
    >
      <Checkbox
        checked={checked}
        onCheckedChange={() => toggle(account.id)}
        aria-label={`选择 ${account.email}`}
      />
      <div className="flex min-w-0 items-center gap-2.5">
        {/* 首字母头像给每行一个视觉锚点，长列表扫读时比纯文字快；
            中性底色，不引入第二套品牌色。 */}
        <span
          aria-hidden
          className="flex size-7 shrink-0 items-center justify-center rounded-full bg-kumo-tint text-[11px] font-semibold text-kumo-strong uppercase"
        >
          {account.email.trim().charAt(0)}
        </span>
        {/* 点邮箱名是「看这个邮箱的信」——这是本页最高频的动作，给它最大的点击区。
            改配置走右侧那个铅笔按钮，两者分开，否则想看信的人每次都先撞进编辑抽屉。
            再点一次收起，所以用 aria-expanded 而不是 aria-current 表达状态。 */}
        <button
          type="button"
          className="truncate font-medium text-kumo-strong hover:text-kumo-link hover:underline"
          aria-expanded={active}
          title={active ? "再点一次关闭收件箱" : `查看 ${account.email} 的邮件`}
          onMouseEnter={hoverPrefetch}
          onMouseLeave={cancelHoverPrefetch}
          onFocus={() => onPrefetch?.(account)}
          onClick={() => onSelect(account)}
        >
          {account.email}
        </button>
        {account.aliases.length > 0 && (
          <span className="ml-2 shrink-0 text-xs text-kumo-subtle">
            +{account.aliases.length} 别名
          </span>
        )}
        {checkFailed ? (
          // 检查失败优先级最高:即使库里还留着旧的未读数,也不能假装它是最新结果。
          <span
            className="ml-2 flex shrink-0 items-center"
            title={`检查失败:${check?.error || check?.errorKind || "未知原因"}`}
          >
            <StatusDot tone="error" label="收信检查失败" />
          </span>
        ) : checkedNoMail ? (
          <span className="ml-2 flex shrink-0 items-center">
            <StatusDot tone="online" label="已检查,无新邮件" />
          </span>
        ) : displayUnread > 0 ? (
          // 未读数是收信检查的缓存值,不是实时读:title 里不说「当前」,
          // 免得用户以为它随邮件的到达即时变化。
          <span className="ml-2 flex shrink-0 items-center gap-1 text-xs font-medium text-kumo-link tabular-nums">
            <StatusDot tone="unread" label={`${displayUnread} 封未读`} />
            {displayUnread > 99 ? "99+" : displayUnread}
          </span>
        ) : null}
      </div>
      <span className={`${SECONDARY_CELL} truncate text-kumo-subtle`}>
        {providerLabel(account.provider)}
      </span>
      <span>
        <StatusBadge account={account} onCheck={onCheckAccount} checking={checking} />
      </span>
      <RefreshCell account={account} />
      <Button
        shape="square"
        size="sm"
        variant="ghost"
        icon={PencilSimple}
        aria-label={`编辑 ${account.email}`}
        onClick={() => onEdit(account)}
      />
    </div>
  );
});

// 授权失效的账号在状态列直接标红：检测判定失效（health invalid）或最近
// 刷新失败都算，令牌列可能仍显示有效，那正是这类账号最容易被忽略的原因。
// 标签可点击重新检测（与令牌页「账号检测」同一任务、只查这一个账号），
// 不必跳去令牌页；失败原因挂在 title 上。
function StatusBadge({
  account,
  onCheck,
  checking,
}: {
  account: MailAccount;
  onCheck?: (account: MailAccount) => void;
  checking: boolean;
}) {
  const authFailed =
    account.status === "active" &&
    (account.health_status === "invalid" || account.last_refresh_status === "failed");
  if (authFailed) {
    const reason = account.health_error || account.last_refresh_error;
    return (
      <button
        type="button"
        disabled={checking || !onCheck}
        onClick={() => onCheck?.(account)}
        title={reason ? `${reason}（点击重新检测）` : "点击重新检测"}
        aria-label={`重新检测 ${account.email}`}
        className="cursor-pointer disabled:cursor-wait disabled:opacity-60"
      >
        <Badge variant={"red" as never}>{checking ? "检测中" : "授权失效"}</Badge>
      </button>
    );
  }
  return (
    <Badge variant={STATUS_LABEL[account.status].variant as never}>
      {STATUS_LABEL[account.status].label}
    </Badge>
  );
}

function RefreshCell({ account }: { account: MailAccount }) {
  if (account.last_refresh_status === "never") {
    return <span className="text-xs text-kumo-subtle">未检测</span>;
  }
  if (account.last_refresh_status === "success") {
    return <span className="text-xs text-kumo-success">有效</span>;
  }
  // 失败原因挂在 title 上：用户最需要知道的是「为什么失败」，
  // 而不是再点进详情页找一次。
  return (
    <span className="text-xs text-kumo-danger" title={account.last_refresh_error}>
      失效
    </span>
  );
}
