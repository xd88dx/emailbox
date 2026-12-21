import { useSyncExternalStore } from "react";
import type { MailFolder } from "@/api/mail";

// 文件夹的显示名与顺序只在这里维护一份：邮件列表的文件夹标签从这里取，
// 设置里的「信箱偏好」也从这里取标签，避免两处改名只改了一处。
// all 是服务层合成的（收件箱 + 垃圾箱归并），所以叫「已收信」而不是「全部」，
// 免得和下面已读筛选里的「全部」混成同一个概念。
export const FOLDERS: { value: MailFolder; label: string }[] = [
  { value: "inbox", label: "收件箱" },
  { value: "junkemail", label: "垃圾箱" },
  { value: "deleteditems", label: "已删除" },
  { value: "all", label: "已收信" },
];

// 「点开邮箱时停在哪个分类」只允许这两个：垃圾箱和已删除是临时去看的地方，
// 没人想每次进邮箱都先落到那儿。列表里仍然可以切到这两个分类，只是它们当不了默认。
export type DefaultFolder = "inbox" | "all";

export const DEFAULT_FOLDER_OPTIONS: {
  value: DefaultFolder;
  label: string;
  description: string;
}[] = [
  { value: "inbox", label: "收件箱", description: "只看收件箱里的来信" },
  { value: "all", label: "已收信", description: "收件箱与垃圾箱归并显示" },
];

const STORAGE_KEY = "emailbox.mail.defaultFolder";
const FALLBACK: DefaultFolder = "inbox";

// 存进来的值可能是别的分类（旧版本允许选垃圾箱），也可能被手动改坏。
// 不属于这两个的一律回落到收件箱，而不是让列表停在一个当不了默认的分类上。
export function normalizeDefaultFolder(raw: string | null): DefaultFolder {
  return raw === "inbox" || raw === "all" ? raw : FALLBACK;
}

// 默认打开的分类是个很强的个人偏好，记在 localStorage，换标签页/重开页面都沿用。
let cached: DefaultFolder | null = null;
const listeners = new Set<() => void>();

function read(): DefaultFolder {
  if (cached) return cached;
  try {
    cached = normalizeDefaultFolder(localStorage.getItem(STORAGE_KEY));
  } catch {
    // 隐私模式下 localStorage 读不了。用默认值即可，不能因此让列表打不开。
    cached = FALLBACK;
  }
  return cached;
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function setDefaultFolder(folder: DefaultFolder) {
  cached = folder;
  try {
    localStorage.setItem(STORAGE_KEY, folder);
  } catch {
    // 同上：记不住偏好无所谓。
  }
  for (const listener of listeners) listener();
}

// 只存「打开时停在哪个分类」这一个偏好。邮件栏里点标签翻分类不改它——
// 用户临时看一眼别的分类，不该把下次打开的位置也一起改掉。
// 账号列表角标显示哪个口径的未读数，与默认打开分类共用同一份偏好：
// 选「已收信」就把收件箱+垃圾箱相加，选「收件箱」只显示收件箱。
// 后端分开存两个原始数、偏好只存本机，所以切换偏好后数字立刻跟着变，
// 不用重新刷新；请求账号列表时把偏好作为 unread_scope 带上，
// 后端的「有未读置顶」排序也按同一口径算。
export function displayUnreadCount(
  counts: { inbox: number; junk: number },
  scope: DefaultFolder,
): number {
  return scope === "all" ? counts.inbox + counts.junk : counts.inbox;
}

export function useDefaultFolder(): [DefaultFolder, (folder: DefaultFolder) => void] {
  const folder = useSyncExternalStore(subscribe, read, () => FALLBACK);
  return [folder, setDefaultFolder];
}

// 邮件列表顶部那组「全部 / 未读 / 已读」是否显示。
//
// 它的计数是按「已加载的那几页」算的（见 MessageFilterPills），
// 对只看收件箱、不在意读没读过的人是纯噪音，所以允许关掉。
// 关掉只影响这一组 pills；同一行的「全选 / 选中未读」仍然有用，不动它们。
const READ_FILTER_STORAGE_KEY = "emailbox.mail.showReadFilter";
// 默认显示：这是原本一直在的控件，静默消失会让人以为功能被删了。
const READ_FILTER_FALLBACK = true;

// 只认 "false" 这个明确的关闭值。其余（没存过、被改坏、隐私模式读不到）
// 一律按默认显示处理，避免一个坏值把功能藏起来且用户找不到原因。
export function normalizeShowReadFilter(raw: string | null): boolean {
  return raw === "false" ? false : READ_FILTER_FALLBACK;
}

let readFilterCached: boolean | null = null;

function readShowReadFilter(): boolean {
  if (readFilterCached !== null) return readFilterCached;
  try {
    readFilterCached = normalizeShowReadFilter(localStorage.getItem(READ_FILTER_STORAGE_KEY));
  } catch {
    readFilterCached = READ_FILTER_FALLBACK;
  }
  return readFilterCached;
}

export function setShowReadFilter(visible: boolean) {
  readFilterCached = visible;
  try {
    localStorage.setItem(READ_FILTER_STORAGE_KEY, String(visible));
  } catch {
    // 同上：记不住偏好不影响使用。
  }
  // 与默认分类共用同一批订阅者：两者都在设置弹窗里改，邮件列表都在听。
  for (const listener of listeners) listener();
}

export function useShowReadFilter(): [boolean, (visible: boolean) => void] {
  const visible = useSyncExternalStore(subscribe, readShowReadFilter, () => READ_FILTER_FALLBACK);
  return [visible, setShowReadFilter];
}

// 邮箱列表的排序规则。只提供两个键：后端对这两个键的 asc/desc 查询都是现成的
// （ListMailAccountsPageByCreatedAt* / ListMailAccountsPageByEmail*）。
// 「有未读的邮箱排最前」不是这个偏好的一部分——它在后端 ORDER BY 的未读
// 前缀里（口径由请求时带的 unread_scope 决定，与信箱偏好一致），无论选
// 哪个键，列表都是未读区域 + 默认区域两个分区，各自按这里选的键排。
export type AccountSortRule = "created_at" | "email";

export const ACCOUNT_SORT_OPTIONS: {
  value: AccountSortRule;
  label: string;
  description: string;
}[] = [
  { value: "created_at", label: "按添加时间", description: "最新添加的邮箱在前" },
  { value: "email", label: "按邮箱地址", description: "邮箱地址字母顺序在前" },
];

const ACCOUNT_SORT_STORAGE_KEY = "emailbox.mail.accountSort";
// 默认按添加时间：这是大多数人对「列表顺序」的直觉，也顺带把旧版
// sort_order/id 兜底产生的那种「看似随机」的顺序换掉了。
const ACCOUNT_SORT_FALLBACK: AccountSortRule = "created_at";

export function normalizeAccountSort(raw: string | null): AccountSortRule {
  return raw === "email" ? "email" : ACCOUNT_SORT_FALLBACK;
}

let accountSortCached: AccountSortRule | null = null;

function readAccountSort(): AccountSortRule {
  if (accountSortCached) return accountSortCached;
  try {
    accountSortCached = normalizeAccountSort(localStorage.getItem(ACCOUNT_SORT_STORAGE_KEY));
  } catch {
    accountSortCached = ACCOUNT_SORT_FALLBACK;
  }
  return accountSortCached;
}

export function setAccountSort(rule: AccountSortRule) {
  accountSortCached = rule;
  try {
    localStorage.setItem(ACCOUNT_SORT_STORAGE_KEY, rule);
  } catch {
    // 同上：记不住偏好不影响使用。
  }
  // 与默认分类共用同一批订阅者：两者都在设置弹窗里改，账号列表都在听。
  for (const listener of listeners) listener();
}

export function useAccountSort(): [AccountSortRule, (rule: AccountSortRule) => void] {
  const rule = useSyncExternalStore(subscribe, readAccountSort, () => ACCOUNT_SORT_FALLBACK);
  return [rule, setAccountSort];
}

// 删除偏好：删邮件时的处置方式。两个值对应后端两种完全不同的处置：
// move（默认）先标已读再移入已删除邮件夹；purge 直接清除，不可恢复。
export type DeleteMode = "move" | "purge";

export const DELETE_MODE_OPTIONS: {
  value: DeleteMode;
  label: string;
  description: string;
}[] = [
  { value: "move", label: "已读转移", description: "先标已读，再移入已删除" },
  { value: "purge", label: "永久删除", description: "直接清除，不可恢复" },
];

const DELETE_MODE_STORAGE_KEY = "emailbox.mail.deleteMode";
const DELETE_MODE_FALLBACK: DeleteMode = "move";

export function normalizeDeleteMode(raw: string | null): DeleteMode {
  return raw === "purge" ? "purge" : DELETE_MODE_FALLBACK;
}

let deleteModeCached: DeleteMode | null = null;

function readDeleteMode(): DeleteMode {
  if (deleteModeCached) return deleteModeCached;
  try {
    deleteModeCached = normalizeDeleteMode(localStorage.getItem(DELETE_MODE_STORAGE_KEY));
  } catch {
    deleteModeCached = DELETE_MODE_FALLBACK;
  }
  return deleteModeCached;
}

export function setDeleteMode(mode: DeleteMode) {
  deleteModeCached = mode;
  try {
    localStorage.setItem(DELETE_MODE_STORAGE_KEY, mode);
  } catch {
    // 同上：记不住偏好不影响使用。
  }
  for (const listener of listeners) listener();
}

export function useDeleteMode(): [DeleteMode, (mode: DeleteMode) => void] {
  const mode = useSyncExternalStore(subscribe, readDeleteMode, () => DELETE_MODE_FALLBACK);
  return [mode, setDeleteMode];
}

// 跨标签页同步：另一个标签页改了偏好（尤其删除模式这类影响破坏性
// 操作的设置），本页的缓存必须跟着更新，否则两个标签页对同一动作
// 的处置不一致。storage 事件只在其他标签页触发，不会自激。
if (typeof window !== "undefined") {
  window.addEventListener("storage", (event) => {
    switch (event.key) {
      case STORAGE_KEY:
        cached = normalizeDefaultFolder(event.newValue);
        break;
      case READ_FILTER_STORAGE_KEY:
        readFilterCached = normalizeShowReadFilter(event.newValue);
        break;
      case ACCOUNT_SORT_STORAGE_KEY:
        accountSortCached = normalizeAccountSort(event.newValue);
        break;
      case DELETE_MODE_STORAGE_KEY:
        deleteModeCached = normalizeDeleteMode(event.newValue);
        break;
      default:
        return;
    }
    for (const listener of listeners) listener();
  });
}
