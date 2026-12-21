import { Button } from "@cloudflare/kumo/components/button";
import { lazyWithReload } from "@/lib/chunkReload";
import { DropdownMenu } from "@cloudflare/kumo/components/dropdown";
import { Input } from "@cloudflare/kumo/components/input";
import { Select } from "@cloudflare/kumo/components/select";
import { CaretUpDown, GearSix, X } from "@phosphor-icons/react";
import { Suspense, useEffect, useState } from "react";
import type { AccountStatus, MailGroupNode, TenantRef } from "@/api/mail";
import { useDebouncedValue } from "@/lib/useDebouncedValue";
import { groupSelectItems } from "./groupOptions";

// 分组管理弹窗只在点「分组管理」时才需要，不进工作台首屏 chunk。
const GroupManagerDialog = lazyWithReload(() =>
  import("./GroupManagerDialog").then((m) => ({ default: m.GroupManagerDialog })),
);

const STATUS_ITEMS = [
  { label: "全部状态", value: "" },
  { label: "正常", value: "active" },
  { label: "已停用", value: "disabled" },
  { label: "已封禁", value: "banned" },
];

interface AccountFilterBarProps {
  tenantID: TenantRef;
  groups: MailGroupNode[];
  groupID: string | null;
  onGroupChange: (groupID: string | null) => void;
  status: AccountStatus | "";
  onStatusChange: (status: AccountStatus | "") => void;
  // 关键字筛选走服务端的 q(匹配邮箱与备注),不是在本地过滤当前这一页:
  // 列表是分页的,本地过滤只会把「第 51 个之后的账号」变成搜不到。
  query: string;
  onQueryChange: (query: string) => void;
  onGroupsChanged: () => void;
}

// 这一栏负责**过滤当前账号列表**;在左侧 MailSidebar 隐藏的断点,分组管理入口也
// 跟着分组筛选放在这里。导入/导出/刷新和批量动作仍在 MailToolbar 里——一个动作只
// 出现在一个地方,用户才不用猜「这两个刷新按钮是不是不一样」。

export function AccountFilterBar({
  tenantID,
  groups,
  groupID,
  onGroupChange,
  status,
  onStatusChange,
  query,
  onQueryChange,
  onGroupsChanged,
}: AccountFilterBarProps) {
  const [managerOpen, setManagerOpen] = useState(false);
  // 输入先落在本地 draft 里，停顿 250ms 后才提交给上层取数。
  // 此前每敲一个字就写一次 URL 并发一次账号列表请求，整棵工作台
  // 组件树也跟着逐字重渲染——输入越快越卡。draft 本地化后，
  // 逐字输入只重渲染这一栏。
  const [draft, setDraft] = useState(query);
  // committed 是「已经提交给上层的值」，prevQuery 用来分辨 query 的变化
  // 是自己提交引起的（query === committed）还是外部的（地址栏 / 后退，
  // query !== committed，此时以外部为准同步 draft）。
  // 全部用渲染期同步而不是 effect 里 setState：后者会晚一帧，
  // 且被 react-hooks/set-state-in-effect 拦。
  const [committed, setCommitted] = useState(query);
  const [prevQuery, setPrevQuery] = useState(query);
  const debouncedDraft = useDebouncedValue(draft);
  if (query !== prevQuery) {
    setPrevQuery(query);
    if (query !== committed) {
      setCommitted(query);
      setDraft(query);
    }
  } else if (debouncedDraft !== committed && debouncedDraft === draft) {
    // 输入停顿够了且 draft 已稳定，把它提升为提交值；
    // 真正通知上层在下面的 effect 里（渲染期不能调父组件回调）。
    setCommitted(debouncedDraft);
  }
  useEffect(() => {
    if (committed !== query) onQueryChange(committed);
  }, [committed, query, onQueryChange]);
  const clearQuery = () => {
    // 清除是明确动作，立即生效，不等防抖。
    setDraft("");
    setCommitted("");
    onQueryChange("");
  };
  const currentStatusLabel =
    STATUS_ITEMS.find((item) => item.value === status)?.label ?? "全部状态";
  return (
    <header className="flex shrink-0 flex-wrap items-center gap-2 border-b border-kumo-line px-4 py-2">
      {/* 分组下拉只在窄屏出现:≥1280 时左侧有完整的分组列表,这里再放一个是重复的。
          768~1280 收起左栏是 06 文档定的响应式方案,但分组切换不能跟着一起消失。 */}
      {/* 两行都是「半行 + 半行」的网格:分组下拉与搜索框因此等宽,管理按钮保持
          自然宽度、与分组下拉隔一个 gap-3(和第二行两框的间距一致),右半格留白。 */}
      <div className="grid w-full min-w-0 grid-cols-2 items-center gap-2 xl:hidden">
        <Select
          className="w-full min-w-0"
          size="sm"
          aria-label="按分组筛选"
          items={groupSelectItems(groups, { allLabel: "全部分组", counts: true })}
          value={groupID ?? ""}
          onValueChange={(value: string | null) => onGroupChange(value || null)}
        />
        <Button
          size="sm"
          variant="secondary"
          className="w-full justify-center"
          icon={GearSix}
          aria-label="分组管理"
          title="分组管理"
          onClick={() => setManagerOpen(true)}
        >
          分组管理
        </Button>
      </div>

      {/* 输入框 + 状态下拉的总宽度与工具栏的「已读/启用/停用/删除」组一致,
          右边缘落在同一条竖线上;
          右侧滑出的邮件面板也以那条线为左边界(--ebx-action-row-w)。
          四按钮同款等宽等距,所以两框各占一半、间距 8px 后,分界线正好落在
          「启用/停用」之间:搜索框左对齐已读、右对齐启用;状态下拉左对齐停用、
          右对齐删除。间距必须和工具栏的 gap-2 一致,否则这条缝对不上。 */}
      {/* 窄屏:与上一行的分组下拉同为两列网格,w-full 让这一行自己占满第二行。 */}
      <div className="grid w-full min-w-0 grid-cols-2 items-center gap-2 xl:w-(--ebx-action-row-w) xl:flex-none">
        {/* 清楚按钮只在有内容时出现——常驻的空按钮占着一个点击位却什么也不做。 */}
        <div className="relative min-w-0">
          <Input
            size="sm"
            className="w-full pr-7"
            placeholder="筛选邮箱或备注"
            aria-label="按关键字筛选"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
          />
          {draft && (
            <button
              type="button"
              aria-label="清除关键字"
              className="absolute inset-y-0 right-0 flex w-7 items-center justify-center text-kumo-subtle hover:text-kumo-strong"
              onClick={clearQuery}
            >
              <X size={12} />
            </button>
          )}
        </div>
        {/* 用 DropdownMenu 而不是 Select:Kumo 的 Select 内置 Positioner 会去对齐
            选中项,选项少、下方空间紧时可能向上翻。这里显式 side="bottom"。
            筛选的取值集合很小,不需要 Select 的搜索/多选能力。 */}
        <DropdownMenu>
          <DropdownMenu.Trigger
            render={
              <Button variant="secondary" size="sm" className="w-full" aria-label="按状态筛选">
                <span className="flex w-full items-center justify-between gap-2">
                  <span className="truncate">{currentStatusLabel}</span>
                  <CaretUpDown size={12} className="shrink-0 text-kumo-subtle" />
                </span>
              </Button>
            }
          />
          <DropdownMenu.Content side="bottom" align="start" sideOffset={4} className="min-w-32">
            {STATUS_ITEMS.map((item) => (
              <DropdownMenu.Item
                key={item.value}
                selected={status === item.value}
                onClick={() => onStatusChange(item.value as AccountStatus | "")}
              >
                {item.label}
              </DropdownMenu.Item>
            ))}
          </DropdownMenu.Content>
        </DropdownMenu>
      </div>

      {managerOpen && (
        <Suspense fallback={null}>
          <GroupManagerDialog
            tenantID={tenantID}
            groups={groups}
            onClose={() => setManagerOpen(false)}
            onGroupsChanged={onGroupsChanged}
          />
        </Suspense>
      )}
    </header>
  );
}
