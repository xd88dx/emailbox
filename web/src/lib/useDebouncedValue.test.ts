import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useDebouncedValue } from "./useDebouncedValue";

describe("useDebouncedValue", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("逐字输入时只在停顿后提交最后一个值", () => {
    const { result, rerender } = renderHook(({ v }) => useDebouncedValue(v, 250), {
      initialProps: { v: "" },
    });
    rerender({ v: "a" });
    act(() => vi.advanceTimersByTime(100));
    rerender({ v: "ab" });
    act(() => vi.advanceTimersByTime(100));
    rerender({ v: "abc" });
    // 还没停够 250ms，提交值保持原样，期间不会触发取数。
    expect(result.current).toBe("");
    act(() => vi.advanceTimersByTime(250));
    expect(result.current).toBe("abc");
  });

  it("值没有变化时不排定时器", () => {
    const { result, rerender } = renderHook(({ v }) => useDebouncedValue(v, 250), {
      initialProps: { v: "x" },
    });
    rerender({ v: "x" });
    expect(vi.getTimerCount()).toBe(0);
    expect(result.current).toBe("x");
  });
});
