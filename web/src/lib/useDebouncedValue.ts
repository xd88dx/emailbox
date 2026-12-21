import { useEffect, useState } from "react";

// useDebouncedValue 把高频变化的值（搜索框逐字输入）收敛成停顿后的那一个。
//
// 搜索框每敲一个字就发一次列表请求，慢网络下请求还会互相排队，
// 表现为输入卡顿、列表闪烁。输入本身保持即时（本地 state），
// 只有真正触发取数的那个值延迟 250ms 提交——人敲完一个词的停顿
// 通常就超过这个数，体感上仍是「打完就出结果」。
export function useDebouncedValue<T>(value: T, delayMs = 250): T {
  const [debounced, setDebounced] = useState(value);

  useEffect(() => {
    if (Object.is(value, debounced)) return undefined;
    const id = window.setTimeout(() => setDebounced(value), delayMs);
    return () => window.clearTimeout(id);
  }, [value, debounced, delayMs]);

  return debounced;
}
