import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { mailApi, type Message } from "@/api/mail";
import { MessageBatchActions } from "./MessageBatchActions";

// 「批量操作」是个开合菜单，用户会反复点。守两件事：
//   1) 每一轮都能开、能关——只测一次开合测不出状态残留。
//   2) 同一帧里落下两次点击时，第二次仍然要生效。
//
// 第 2 条是真踩过的坑：Kumo 把 mousedown 引起的开合排到下一帧
// （useClick 里 frame.request，新的 request 会取消上一次待执行的那次），
// 于是「打开 → 关闭 → 打开」之后，下一次点击的切换被合并掉，菜单收不起来。
// 修复是让组件自己同步维护 open，这条用例守住它。

const message = (id: string): Message => ({
  id,
  id_mode: "uid",
  folder: "inbox",
  subject: `主题 ${id}`,
  from: "发件人 <a@example.com>",
  to: "b@example.com",
  cc: "",
  received_at: "2026-11-28T10:00:00Z",
  is_read: false,
  has_attachments: false,
  is_ad: false,
  body_preview: "",
});

// jsdom 没有实现 pointer 事件与布局所需的若干 API，补上最小桩。
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;
Element.prototype.scrollIntoView ??= function () {};

// 用微任务代替 rAF：一定在 act() 的 await 链里跑完，不会漏更新。
const rafIds = new Map<number, FrameRequestCallback>();
let rafId = 1;
globalThis.requestAnimationFrame = ((cb: FrameRequestCallback) => {
  const id = rafId++;
  rafIds.set(id, cb);
  queueMicrotask(() => {
    const fn = rafIds.get(id);
    if (!fn) return;
    rafIds.delete(id);
    fn(performance.now());
  });
  return id;
}) as typeof requestAnimationFrame;
globalThis.cancelAnimationFrame = ((id: number) => {
  rafIds.delete(id);
}) as typeof cancelAnimationFrame;

// 完整的鼠标事件序列。Kumo 的触发器是「mousedown 切换」，只发 click 会走岔路。
function mouseDown(el: Element) {
  const opts = { bubbles: true, cancelable: true, button: 0 };
  fireEvent.pointerDown(el, { ...opts, pointerType: "mouse", isPrimary: true });
  fireEvent.mouseDown(el, opts);
}
function mouseUp(el: Element) {
  const opts = { bubbles: true, cancelable: true, button: 0 };
  fireEvent.pointerUp(el, { ...opts, pointerType: "mouse", isPrimary: true });
  fireEvent.mouseUp(el, opts);
  fireEvent.click(el, opts);
}
function mouseClick(el: Element) {
  mouseDown(el);
  mouseUp(el);
}

const trigger = () => screen.getByRole("button", { name: "批量操作" });
const isOpen = () => trigger().getAttribute("aria-expanded") === "true";

async function mount() {
  await act(async () => {
    render(
      <MessageBatchActions
        tenantID="t1"
        accountID="a1"
        messages={[message("m1")]}
        onRead={() => {}}
        onDelete={() => {}}
      />,
    );
  });
}

describe("批量操作菜单的开合", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(mailApi, "markMessagesRead");
    vi.spyOn(mailApi, "deleteMessages");
  });

  it("连续三轮点击都能开、能关", async () => {
    await mount();
    for (let round = 1; round <= 3; round++) {
      await act(async () => mouseClick(trigger()));
      expect(isOpen(), `第 ${round} 轮点击应打开`).toBe(true);

      await act(async () => mouseClick(trigger()));
      expect(isOpen(), `第 ${round} 轮再点击应收起`).toBe(false);
    }
  });

  it("同一帧内连点两次，仍然按每次点击各切换一次", async () => {
    await mount();

    // 打开 → 关闭 → 打开，进入「用户已经点过几次」的状态。
    for (const expected of [true, false, true]) {
      await act(async () => mouseClick(trigger()));
      expect(isOpen()).toBe(expected);
    }

    // 打开状态下，同一帧内落下两次完整的点击（mousedown 都在同一批更新里）。
    await act(async () => {
      mouseDown(trigger());
      mouseUp(trigger());
      mouseDown(trigger());
      mouseUp(trigger());
    });
    // 两次切换：关 → 开，净效果仍是打开。
    expect(isOpen()).toBe(true);

    // 再点一次必须能收起——这正是原来失效的那一步。
    await act(async () => mouseClick(trigger()));
    expect(isOpen()).toBe(false);
  });
});
