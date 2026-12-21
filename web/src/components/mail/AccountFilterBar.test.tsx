import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AccountFilterBar } from "./AccountFilterBar";

// 搜索框此前逐字触发上层取数：每敲一个字发一次账号列表请求、
// 整棵工作台重渲染一次。这里钉住防抖与清除的即时性。
describe("AccountFilterBar 关键字防抖", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  function setup(query = "") {
    const onQueryChange = vi.fn();
    const view = render(
      <AccountFilterBar
        tenantID="t1"
        groups={[]}
        groupID={null}
        onGroupChange={() => {}}
        status=""
        onStatusChange={() => {}}
        query={query}
        onQueryChange={onQueryChange}
        onGroupsChanged={() => {}}
      />,
    );
    return { onQueryChange, view };
  }

  it("逐字输入只在停顿 250ms 后提交一次", () => {
    const { onQueryChange } = setup();
    const input = screen.getByLabelText("按关键字筛选");
    fireEvent.change(input, { target: { value: "a" } });
    act(() => vi.advanceTimersByTime(100));
    fireEvent.change(input, { target: { value: "ab" } });
    act(() => vi.advanceTimersByTime(100));
    fireEvent.change(input, { target: { value: "abc" } });
    expect(onQueryChange).not.toHaveBeenCalled();
    // 输入框本身即时跟手，不等防抖。
    expect((input as HTMLInputElement).value).toBe("abc");

    act(() => vi.advanceTimersByTime(250));
    expect(onQueryChange).toHaveBeenCalledTimes(1);
    expect(onQueryChange).toHaveBeenCalledWith("abc");
  });

  it("清除立即提交，不等防抖", () => {
    const { onQueryChange } = setup("abc");
    fireEvent.click(screen.getByLabelText("清除关键字"));
    expect(onQueryChange).toHaveBeenCalledWith("");
  });

  it("外部 query 变化同步进输入框", () => {
    const { view } = setup("abc");
    const input = screen.getByLabelText("按关键字筛选") as HTMLInputElement;
    expect(input.value).toBe("abc");
    view.rerender(
      <AccountFilterBar
        tenantID="t1"
        groups={[]}
        groupID={null}
        onGroupChange={() => {}}
        status=""
        onStatusChange={() => {}}
        query="xyz"
        onQueryChange={() => {}}
        onGroupsChanged={() => {}}
      />,
    );
    expect(input.value).toBe("xyz");
  });
});
