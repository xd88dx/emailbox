import { lazy, type ComponentType } from "react";

// 部署新版本后，已经打开的页面还握着旧版的 chunk 文件名（带哈希）。
// 那些懒加载弹窗/页面第一次被点开时去取旧文件，服务端只剩新版，
// 于是 "Failed to fetch dynamically imported module" 整页报错。
// 这不是真故障，是页面过期：自动刷新一次拿新版即可。
// sessionStorage 记最近一次自动刷新时间，30 秒内不重复刷，
// 避免真故障（文件确实缺失）时陷入刷新循环。
const RELOAD_KEY = "emailbox.chunkReloadAt";
const RELOAD_WINDOW_MS = 30_000;

export function isChunkLoadError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error ?? "");
  return (
    message.includes("Failed to fetch dynamically imported module") ||
    message.includes("error loading dynamically imported module") ||
    message.includes("Importing a module script failed") ||
    message.includes("ChunkLoadError")
  );
}

export function reloadOnceForChunk(now = Date.now()): boolean {
  try {
    const last = Number(sessionStorage.getItem(RELOAD_KEY) ?? 0);
    if (now - last < RELOAD_WINDOW_MS) return false;
    sessionStorage.setItem(RELOAD_KEY, String(now));
  } catch {
    // sessionStorage 不可用时照样刷一次：大不了用户手动处理。
  }
  window.location.reload();
  return true;
}

// lazy 的替代：chunk 取不到且判定为版本过期时自动刷新，
// 刷新期间挂起（不抛错进错误边界，免得先闪一页「页面出错了」）。
// eslint-disable-next-line @typescript-eslint/no-explicit-any -- 透传 React.lazy 的组件类型
export function lazyWithReload<T extends ComponentType<any>>(
  factory: () => Promise<{ default: T }>,
) {
  return lazy(() =>
    factory().catch((error: unknown) => {
      if (isChunkLoadError(error) && reloadOnceForChunk()) {
        return new Promise<{ default: T }>(() => {});
      }
      throw error;
    }),
  );
}
