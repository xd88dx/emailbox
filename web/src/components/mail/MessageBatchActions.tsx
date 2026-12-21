import { Button } from "@cloudflare/kumo/components/button";
import { DropdownMenu } from "@cloudflare/kumo/components/dropdown";
import { EnvelopeOpen, Trash } from "@phosphor-icons/react";
import { useState } from "react";
import {
  mailApi,
  type Message,
  type MessageBatchResult,
  type MessageRef,
  type TenantRef,
} from "@/api/mail";
import { useAsyncAction } from "@/lib/useAsyncAction";
import { useDeleteMode } from "@/lib/mailPrefs";
import { toRef } from "./messageRef";

interface MessageBatchActionsProps {
  tenantID: TenantRef;
  accountID: string;
  messages: Message[];
  onRead: (done: MessageRef[]) => void;
  onDelete: (done: MessageRef[]) => void;
}

// 选中后出现在筛选行右侧的批量动作。原先它单独占一行, toolbar 与列表之间
// 会多出一条随选中数量出现/消失的空白;并进筛选行后,全选、计数、动作在同一处。
// 菜单里只放后端已有的能力(已读 / 删除),没有星标、归档这些本项目不支持的项。
export function MessageBatchActions({
  tenantID,
  accountID,
  messages,
  onRead,
  onDelete,
}: MessageBatchActionsProps) {
  const { error, pending, run } = useAsyncAction();
  // 删除走哪种处置（移入已删除/真删）由用户的删除偏好决定，请求体里带上。
  const [deleteMode] = useDeleteMode();
  // 开合由自己同步维护,不交给 Kumo 的默认路径。Kumo 把 mousedown 引起的
  // 开合排在下一帧(useClick 里的 frame.request),两帧内连点两次时后一次
  // 会取消前一次待执行的切换,表现为「再打开后点一下就收不起来」。
  // 受控 + 在 mousedown 里同步取反,每次点击都独立生效。
  const [open, setOpen] = useState(false);
  if (messages.length === 0) return null;

  const refs = messages.map((message) => ({ ...toRef(message), was_unread: !message.is_read }));

  // 后端逐封返回成功与否(部分失败是常态:一封信可能已经在别处被删了),
  // 只把 ok 的那些应用到界面上,失败的留在原地并把条数说清楚。
  //
  // 还要带上第一封的失败原因:只说「有 10 封操作失败」,用户既不知道
  // 是授权过期还是邮箱只读,也不知道下一步该做什么。这条文案会一直留到
  // 下一次操作,所以措辞必须读起来是「上一次操作的结果」,
  // 不能让人以为它描述的是当前选中的这几封。
  const act = (
    label: string,
    call: () => Promise<MessageBatchResult>,
    apply: (done: MessageRef[]) => void,
  ) =>
    void run(async () => {
      const result = await call();
      apply(result.items.filter((i) => i.ok).map((i) => i.ref));
      if (result.failed > 0) {
        const reason = result.items.find((i) => !i.ok)?.error?.slice(0, 120);
        throw new Error(
          `${label}有 ${result.failed} 封失败${reason ? `(${reason})` : ""},失败的邮件仍留在列表中`,
        );
      }
    });

  return (
    <>
      <span className="shrink-0 text-xs text-kumo-subtle tabular-nums">
        已选中 {messages.length} 封
      </span>
      <DropdownMenu open={open} onOpenChange={setOpen}>
        <DropdownMenu.Trigger
          // 同步取反并拦下 Base UI 自己那条推迟到下一帧的切换,否则两帧内
          // 连点会把两次切换合并成一次。菜单项点击、Esc、点外面等其余关闭路径
          // 仍走 Kumo 的 onOpenChange。
          onMouseDown={(event) => {
            (event as unknown as { preventBaseUIHandler?: () => void }).preventBaseUIHandler?.();
            if (!pending) setOpen((v) => !v);
          }}
          render={
            <Button variant="secondary" size="sm" disabled={pending}>
              批量操作
            </Button>
          }
        />
        {/* portal 挂在 body 下,而邮件面板自己是 z-20 的层叠上下文;
            不给 positioner 一个更高的层级,菜单会被面板盖住,表现为「点了没反应」。 */}
        <DropdownMenu.Content
          side="bottom"
          align="start"
          sideOffset={4}
          className="min-w-32"
          style={{ zIndex: 60 }}
        >
          <DropdownMenu.Item
            icon={EnvelopeOpen}
            onClick={() =>
              act(
                "已读",
                () => mailApi.markMessagesRead(tenantID, accountID, refs).then((r) => r.data),
                onRead,
              )
            }
          >
            已读
          </DropdownMenu.Item>
          <DropdownMenu.Item
            icon={Trash}
            variant="danger"
            onClick={() => {
              // 删除处置由偏好决定，确认文案必须把实际后果说清：
              // 永久删除不可恢复，已读转移可从已删除找回。
              const text =
                deleteMode === "purge"
                  ? `永久删除选中的 ${messages.length} 封邮件？直接清除，无法恢复。`
                  : `删除选中的 ${messages.length} 封邮件？将标为已读并移入已删除，可从已删除找回。`;
              if (!window.confirm(text)) return;
              act(
                "删除",
                () =>
                  mailApi.deleteMessages(tenantID, accountID, refs, deleteMode).then((r) => r.data),
                onDelete,
              );
            }}
          >
            删除
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu>
      {error && <span className="shrink-0 text-xs text-kumo-danger">{error}</span>}
    </>
  );
}
