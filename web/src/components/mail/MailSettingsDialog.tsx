import { Button } from "@cloudflare/kumo/components/button";
import {
  Dialog,
  DialogClose,
  DialogDescription,
  DialogRoot,
  DialogTitle,
} from "@cloudflare/kumo/components/dialog";
import { Select } from "@cloudflare/kumo/components/select";
import { Switch } from "@cloudflare/kumo/components/switch";
import { GearSix, X } from "@phosphor-icons/react";
import { useState } from "react";
import { AutoRefreshControl } from "@/components/mail/AutoRefreshControl";
import {
  ACCOUNT_SORT_OPTIONS,
  DEFAULT_FOLDER_OPTIONS,
  DELETE_MODE_OPTIONS,
  type AccountSortRule,
  type DefaultFolder,
  type DeleteMode,
} from "@/lib/mailPrefs";

interface MailSettingsDialogProps {
  defaultFolder: DefaultFolder;
  onDefaultFolderChange: (folder: DefaultFolder) => void;
  // 邮件列表顶部那组「全部 / 未读 / 已读」是否显示。
  showReadFilter: boolean;
  onShowReadFilterChange: (visible: boolean) => void;
  // 账号列表的排序规则。未读置顶不在选项里——它是后端 ORDER BY 的固定前缀，
  // 这里只决定两个分区（未读区域/默认区域）内部按什么键排。
  accountSort: AccountSortRule;
  onAccountSortChange: (rule: AccountSortRule) => void;
  // 删邮件时的处置方式：已读转移（移入已删除）或永久删除。
  deleteMode: DeleteMode;
  onDeleteModeChange: (mode: DeleteMode) => void;
  autoRunning: boolean;
  onAutoRefreshEnabled: () => void;
}

// 工具栏右侧原本并排摆着「默认打开分类」下拉和自动刷新开关,窄屏下这一整组
// 会被挤出可视区。改成一个齿轮入口,把这些设置收进弹窗,工具栏就只剩操作按钮。
export function MailSettingsDialog({
  defaultFolder,
  onDefaultFolderChange,
  showReadFilter,
  onShowReadFilterChange,
  accountSort,
  onAccountSortChange,
  deleteMode,
  onDeleteModeChange,
  autoRunning,
  onAutoRefreshEnabled,
}: MailSettingsDialogProps) {
  const [open, setOpen] = useState(false);

  return (
    <>
      <Button
        variant="secondary"
        shape="square"
        size="sm"
        aria-label="信箱设置"
        title="信箱设置"
        onClick={() => setOpen(true)}
      >
        <GearSix size={16} />
      </Button>

      <DialogRoot open={open} onOpenChange={setOpen}>
        <Dialog size="base" className="p-0">
          <div className="flex items-center justify-between border-b border-kumo-line px-6 py-4">
            <DialogTitle className="text-lg font-semibold">信箱设置</DialogTitle>
            <DialogClose
              render={(props) => (
                <Button {...props} variant="secondary" shape="square" size="sm" aria-label="关闭">
                  <X size={18} />
                </Button>
              )}
            />
          </div>

          <div className="flex flex-col gap-6 p-6">
            <section className="flex flex-col gap-2">
              <div className="flex flex-col gap-1">
                <h3 className="text-sm font-medium text-kumo-default">邮箱排序</h3>
                <DialogDescription className="text-xs text-kumo-subtle">
                  未读邮箱始终置顶，其余按所选规则排列。
                </DialogDescription>
              </div>
              {/* 偏好都是二选一的小集合，用与筛选栏同款的 Select：占位小、样式统一，
                  不需要 Radio 卡片那种说明逐项铺开的版式。 */}
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs text-kumo-default">排序规则</span>
                <Select
                  className="w-44"
                  size="sm"
                  aria-label="邮箱排序规则"
                  items={ACCOUNT_SORT_OPTIONS.map((option) => ({
                    label: option.label,
                    value: option.value,
                  }))}
                  value={accountSort}
                  onValueChange={(value: string | null) =>
                    onAccountSortChange((value ?? "created_at") as AccountSortRule)
                  }
                />
              </div>
            </section>

            <section className="flex flex-col gap-2 border-t border-kumo-line pt-5">
              <div className="flex flex-col gap-1">
                <h3 className="text-sm font-medium text-kumo-default">删除偏好</h3>
                <DialogDescription className="text-xs text-kumo-subtle">
                  已读转移可从已删除找回，永久删除不可恢复。
                </DialogDescription>
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs text-kumo-default">删除方式</span>
                <Select
                  className="w-44"
                  size="sm"
                  aria-label="删除方式"
                  items={DELETE_MODE_OPTIONS.map((option) => ({
                    label: option.label,
                    value: option.value,
                  }))}
                  value={deleteMode}
                  onValueChange={(value: string | null) =>
                    onDeleteModeChange((value ?? "move") as DeleteMode)
                  }
                />
              </div>
            </section>

            <section className="flex flex-col gap-2 border-t border-kumo-line pt-5">
              <div className="flex flex-col gap-1">
                <h3 className="text-sm font-medium text-kumo-default">信箱偏好</h3>
                <DialogDescription className="text-xs text-kumo-subtle">
                  下次打开邮箱时默认停在这里。
                </DialogDescription>
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs text-kumo-default">默认打开分类</span>
                <Select
                  className="w-44"
                  size="sm"
                  aria-label="默认打开分类"
                  items={DEFAULT_FOLDER_OPTIONS.map((option) => ({
                    label: option.label,
                    value: option.value,
                  }))}
                  value={defaultFolder}
                  onValueChange={(value: string | null) =>
                    onDefaultFolderChange((value ?? "inbox") as DefaultFolder)
                  }
                />
              </div>
            </section>

            <section className="flex flex-col gap-2 border-t border-kumo-line pt-5">
              <h3 className="text-sm font-medium text-kumo-default">邮件列表</h3>
              {/* 单行：说明文字只保留「显示什么」，开关固定在同一行的右端。
                  之前是标题 + 两行说明 + 开关纵向排开，开关没有基线可对齐，
                  看起来就"错位"了。 */}
              <div className="flex items-center justify-between gap-3">
                <span className="text-xs text-kumo-default">显示已读未读状态筛选</span>
                <Switch
                  aria-label="显示已读未读状态筛选"
                  checked={showReadFilter}
                  onCheckedChange={onShowReadFilterChange}
                />
              </div>
            </section>

            <section className="flex flex-col gap-2 border-t border-kumo-line pt-5">
              <h3 className="text-sm font-medium text-kumo-default">自动刷新</h3>
              <AutoRefreshControl running={autoRunning} onEnabled={onAutoRefreshEnabled} />
            </section>
          </div>
        </Dialog>
      </DialogRoot>
    </>
  );
}
