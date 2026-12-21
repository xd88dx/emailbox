import { Button, LinkButton } from "@cloudflare/kumo/components/button";
import { lazyWithReload } from "@/lib/chunkReload";
import {
  ArrowsClockwise,
  CircleNotch,
  Download,
  EnvelopeOpen,
  Prohibit,
  Trash,
  Upload,
  CheckCircle,
  GearSix,
  type IconProps,
} from "@phosphor-icons/react";
import { forwardRef, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { isTerminal, jobApi } from "@/api/jobs";
import { mailApi, type TenantRef } from "@/api/mail";
import type { AccountSortRule, DefaultFolder, DeleteMode } from "@/lib/mailPrefs";
import { useAsyncAction } from "@/lib/useAsyncAction";
import { useJobStore } from "@/store/jobStore";
import { useSelectionStore } from "@/store/selectionStore";

// 全局动作条。把原先散在筛选栏（导入/导出/刷新）和 AccountBatchMenu（停用/启用/删除）
// 里的动作收到同一行——那两处一个在列表上方、一个只在有选中时才出现，
// 用户得先知道「选中之后会多出一条」才找得到批量删除。
//
// 这里**只放我们真的做得到的动作**。参照设计里还有「邮件规则 / 新建邮件 / 群发邮件」，
// 那三个后端没有对应能力，摆上去就是三个点了没反应的按钮。
//
// 批量动作常驻但在无选中时禁用，不跟着选中状态出现/消失：
// 让工具条高度恒定，列表不会因为勾了一个复选框就整体往下跳一行。

interface MailToolbarProps {
  tenantID: TenantRef;
  onReload: () => void;
  onExport: () => void;
  // 自动检查在跑时手动「刷新/已读」要禁用:服务端同一租户只允许一个收信任务,
  // 点了也只会收到 409。
  autoRunning: boolean;
  // 手动提交成功后把自动计时器从现在重新计时,避免紧接着又跑一轮。
  onManualCheckStarted: () => void;
  // 用户刚打开自动刷新:让 hook 立即检查一次。
  onAutoRefreshEnabled: () => void;
  // 打开邮箱时默认停在哪个分类。偏好本身存在 lib/mailPrefs（localStorage），
  // 这里只把它转交给设置弹窗。
  defaultFolder: DefaultFolder;
  onDefaultFolderChange: (folder: DefaultFolder) => void;
  // 邮件列表顶部那组已读筛选是否显示。同上，偏好存在 localStorage，
  // 这里只负责把它和设置弹窗连起来。
  showReadFilter: boolean;
  onShowReadFilterChange: (visible: boolean) => void;
  // 账号列表的排序规则。同上，偏好存在 localStorage，这里只转交给设置弹窗。
  accountSort: AccountSortRule;
  onAccountSortChange: (rule: AccountSortRule) => void;
  // 删邮件时的处置方式。同上，偏好存在 localStorage，这里只转交给设置弹窗。
  deleteMode: DeleteMode;
  onDeleteModeChange: (mode: DeleteMode) => void;
}

// 设置弹窗点齿轮才打开，本体（含自动刷新控件）不进工作台首屏 chunk。
const MailSettingsDialog = lazyWithReload(() =>
  import("@/components/mail/MailSettingsDialog").then((m) => ({ default: m.MailSettingsDialog })),
);

// 用 forwardRef 保持与 Phosphor 图标同一个类型,Kumo 的 icon prop 只接受图标组件。
const SpinningCircle = forwardRef<SVGSVGElement, IconProps>((props, ref) => (
  <CircleNotch
    {...props}
    ref={ref}
    className={["animate-spin", props.className].filter(Boolean).join(" ")}
  />
));
SpinningCircle.displayName = "SpinningCircle";

export function MailToolbar({
  tenantID,
  onReload,
  onExport,
  autoRunning,
  onManualCheckStarted,
  onAutoRefreshEnabled,
  defaultFolder,
  onDefaultFolderChange,
  showReadFilter,
  onShowReadFilterChange,
  accountSort,
  onAccountSortChange,
  deleteMode,
  onDeleteModeChange,
}: MailToolbarProps) {
  // 稳定引用：取回 Set 再 useMemo 成数组。直接在选择器里 Array.from
  // 会让 zustand v5 的快照每次都不同，进而无限重渲染（AGENTS.md §6.3）。
  const selected = useSelectionStore((s) => s.selected);
  const ids = useMemo(() => Array.from(selected), [selected]);
  const clear = useSelectionStore((s) => s.clear);
  const { error, pending, run } = useAsyncAction();

  const none = ids.length === 0;

  // 本页提交的任务。jobStore 是全局共享的,只有 jobID 对得上时才把进度
  // 显示在这两个按钮上——否则从 Token 页带回来的刷新任务会串到收信按钮上。
  // 只订阅用到的三个字段。整表订阅的话，每批任务事件（byAccount / recent）
  // 都会让工具栏跟着重渲染，而它根本不显示那些数据。
  const jobID = useJobStore((s) => s.jobID);
  const jobStatus = useJobStore((s) => s.status);
  const jobProgress = useJobStore((s) => s.progress);
  const [ownJob, setOwnJob] = useState<{ id: string; kind: "unread" | "read" } | null>(null);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const reloadedRef = useRef<string | null>(null);
  const active = Boolean(ownJob && jobID === ownJob.id && !(jobStatus && isTerminal(jobStatus)));

  useEffect(() => {
    if (!ownJob || jobID !== ownJob.id) return;
    if (!jobStatus || !isTerminal(jobStatus)) return;
    if (reloadedRef.current === ownJob.id) return;
    reloadedRef.current = ownJob.id;
    onReload();
  }, [jobStatus, jobID, ownJob, onReload]);

  const startJob = (id: string, kind: "unread" | "read") => {
    useJobStore.getState().watch(tenantID, id, kind === "unread" ? "unread_check" : "mark_read");
    setOwnJob({ id, kind });
    onManualCheckStarted();
    onReload();
  };

  const submitUnread = () =>
    void run(async () => {
      const resp = await jobApi.submitUnreadCheck(tenantID, { scope: "all" });
      startJob(resp.data.id, "unread");
    });

  const submitMarkRead = () =>
    void run(async () => {
      const resp = await jobApi.submitMarkRead(tenantID, ids);
      startJob(resp.data.id, "read");
      // 不清空选中:标已读往往只是这批账号处理的第一步,清掉后用户要重新勾一遍
      // 才能接着删除/停用;任务结束后列表会重取,选中项按 id 继续保留。
    });

  const stopJob = () =>
    void run(async () => {
      if (ownJob) await jobApi.stop(tenantID, ownJob.id);
    });

  const runningUnread = active && ownJob?.kind === "unread";
  const runningRead = active && ownJob?.kind === "read";
  const refreshPercent =
    jobProgress.total > 0 ? Math.min(100, (jobProgress.done / jobProgress.total) * 100) : 0;
  const readPercent = refreshPercent;
  const act = (fn: () => Promise<unknown>) =>
    void run(async () => {
      await fn();
      clear();
      onReload();
    });

  return (
    /* 小屏两行四列等宽网格:导入/导出/刷新/设置一行,已读/启用/停用/删除一行,
       左右边缘与下方筛选栏、账号列表落在同一条竖线上,不横滚、不截断。
       桌面端保持单行 flex。 */
    <div className="grid shrink-0 grid-cols-4 items-center gap-2 border-b border-kumo-line px-4 py-2 max-md:[&_a]:px-1 max-md:[&_a]:whitespace-nowrap max-md:[&_button]:px-1 max-md:[&_button]:whitespace-nowrap md:flex md:h-(--ebx-toolbar-h) md:flex-nowrap md:py-0">
      <LinkButton
        href="/mail/import"
        variant="secondary"
        icon={Upload}
        className="max-md:w-full max-md:justify-center"
      >
        导入
      </LinkButton>
      <Button
        variant="secondary"
        icon={Download}
        onClick={onExport}
        className="max-md:w-full max-md:justify-center"
      >
        导出
      </Button>
      {/* 进度直接画在按钮上:再放一个「停止」按钮会让工具栏宽度在任务开始/结束时跳一次。
          标签固定为「刷新」,进度只在底边显示,按钮宽度与「导入/导出」完全一致;
          运行中按钮本身就是停止入口。 */}
      <div className="relative shrink-0 max-md:w-full">
        <Button
          variant="secondary"
          className="max-md:w-full max-md:justify-center"
          icon={runningUnread ? SpinningCircle : ArrowsClockwise}
          disabled={pending || active || autoRunning}
          title={autoRunning ? "自动刷新进行中" : undefined}
          onClick={submitUnread}
        >
          刷新
        </Button>
        {runningUnread && (
          <span className="pointer-events-none absolute inset-x-1.5 bottom-1 h-0.5 overflow-hidden rounded-full bg-kumo-tint">
            <span
              className="block h-full bg-kumo-link transition-[width] duration-300"
              style={{ width: `${refreshPercent}%` }}
            />
          </span>
        )}
      </div>

      <span className="mx-2 hidden h-5 w-px shrink-0 bg-kumo-line md:block" aria-hidden />

      {/* 与「刷新」同一套逻辑:进度画在按钮内部,再点一次就是停止。
          标签固定为「已读」,只换图标,宽度不随进度变化,免得整排按钮跟着挪。 */}
      <div className="relative shrink-0 max-md:order-5 max-md:w-full">
        <Button
          variant="secondary"
          className="max-md:w-full max-md:justify-center"
          icon={runningRead ? SpinningCircle : EnvelopeOpen}
          disabled={pending || autoRunning || (active && !runningRead) || (none && !runningRead)}
          title={autoRunning ? "自动刷新进行中" : undefined}
          onClick={runningRead ? stopJob : submitMarkRead}
        >
          已读
        </Button>
        {runningRead && (
          <span className="pointer-events-none absolute inset-x-1.5 bottom-1 h-0.5 overflow-hidden rounded-full bg-kumo-tint">
            <span
              className="block h-full bg-kumo-link transition-[width] duration-300"
              style={{ width: `${readPercent}%` }}
            />
          </span>
        )}
      </div>
      <Button
        variant="secondary"
        className="max-md:order-6 max-md:w-full max-md:justify-center"
        icon={CheckCircle}
        disabled={none || pending}
        onClick={() => act(() => mailApi.batchStatus(tenantID, ids, "active"))}
      >
        启用
      </Button>
      <Button
        variant="secondary"
        className="max-md:order-7 max-md:w-full max-md:justify-center"
        icon={Prohibit}
        disabled={none || pending}
        onClick={() => act(() => mailApi.batchStatus(tenantID, ids, "disabled"))}
      >
        停用
      </Button>
      <Button
        variant="secondary-destructive"
        className="max-md:order-8 max-md:w-full max-md:justify-center"
        icon={Trash}
        disabled={none || pending}
        onClick={() => {
          // 批量删账号连带清除凭据、不可恢复，必须二次确认并说清条数。
          if (!window.confirm(`删除选中的 ${ids.length} 个邮箱账号？其凭据将被清除，无法恢复。`)) {
            return;
          }
          act(() => mailApi.batchDelete(tenantID, ids));
        }}
      >
        删除
      </Button>

      {!none && (
        <span className="ml-2 flex shrink-0 items-center gap-2 text-sm text-kumo-subtle max-md:order-9 max-md:col-span-4 max-md:ml-0">
          已选中 {ids.length} 个
          <button type="button" className="text-kumo-link hover:underline" onClick={clear}>
            取消
          </button>
        </span>
      )}
      {error && (
        <span className="ml-2 shrink-0 text-sm text-kumo-danger max-md:order-10 max-md:col-span-4 max-md:ml-0">
          {error}
        </span>
      )}
      {/* 设置项（信箱偏好 / 自动刷新）收进齿轮弹窗，工具栏只留操作按钮：
          这些设置是偶尔改一次的偏好，常驻在动作条上既挤位置又要解释。 */}
      <div className="ml-auto flex shrink-0 items-center max-md:order-4 max-md:ml-0 max-md:w-full">
        <Button
          variant="secondary"
          shape="square"
          size="sm"
          className="max-md:h-9 max-md:w-full max-md:justify-center"
          aria-label="信箱设置"
          title="信箱设置"
          onClick={() => setSettingsOpen(true)}
        >
          <GearSix size={16} />
        </Button>
        {settingsOpen && (
          <Suspense fallback={null}>
            <MailSettingsDialog
              open={settingsOpen}
              onOpenChange={setSettingsOpen}
              defaultFolder={defaultFolder}
              onDefaultFolderChange={onDefaultFolderChange}
              showReadFilter={showReadFilter}
              onShowReadFilterChange={onShowReadFilterChange}
              accountSort={accountSort}
              onAccountSortChange={onAccountSortChange}
              deleteMode={deleteMode}
              onDeleteModeChange={onDeleteModeChange}
              autoRunning={autoRunning}
              onAutoRefreshEnabled={onAutoRefreshEnabled}
            />
          </Suspense>
        )}
      </div>
    </div>
  );
}
