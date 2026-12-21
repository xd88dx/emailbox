import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { mailApi } from "@/api/mail";
import { MessageList } from "./MessageList";

// 守一件事：信箱设置里关掉「显示已读状态筛选」后，邮件列表上方那组
// 「全部 / 未读 / 已读」必须真的不渲染；打开时必须在。
//
// 另有一条同样重要：关掉时列表要按「全部」显示。控件不在了还留着筛选条件，
// 用户会看到一部分邮件凭空消失，而且在界面上找不到任何线索说明为什么。

const message = (id: string, isRead: boolean) => ({
  id,
  subject: `主题 ${id}`,
  from_name: "发件人",
  from_address: "a@example.com",
  received_at: "2026-11-28T10:00:00Z",
  is_read: isRead,
  has_attachments: false,
  is_ad: false,
  preview: "",
});

const ITEMS = [message("m1", false), message("m2", true)];

// 记下虚拟列表这一步到底收到几行。筛选条件有没有生效，最终就体现在这个数上。
let lastRowCount = -1;
vi.mock("./VirtualList", () => ({
  VirtualList: ({ items }: { items: unknown[] }) => {
    lastRowCount = items.length;
    return null;
  },
}));
const renderedRows = () => lastRowCount;

function mockMessages() {
  return vi.spyOn(mailApi, "messages").mockResolvedValue({
    code: 0,
    message: "",
    data: {
      items: ITEMS,
      channel: "imap",
      // 少于页大小会被当成「已经到底」，避免测试里去点「加载更多」。
      pagination: { page: 1, limit: 25, total: ITEMS.length, pages: 1 },
    },
  } as never);
}

async function mount(showReadFilter: boolean) {
  let rerender: (ui: React.ReactElement) => void = () => {};
  const ui = (visible: boolean) => (
    <MessageList
      tenantID="t1"
      accountID="a1"
      activeMessageKey={null}
      onOpen={() => {}}
      onRemoved={() => {}}
      onClose={() => {}}
      defaultFolder="inbox"
      showReadFilter={visible}
    />
  );
  await act(async () => {
    ({ rerender } = render(ui(showReadFilter)));
  });
  // 同一棵组件树改 prop，用来模拟「用户先在筛选条上切了未读，
  // 再回信箱设置把它关掉」这个真实顺序。
  return {
    setShowReadFilter: async (visible: boolean) => {
      await act(async () => rerender(ui(visible)));
    },
  };
}

// 文件夹切换（收件箱 / 已收信 …）也是 role=tab，所以只认文案对得上的那三个，
// 否则「筛选条消失了」会被文件夹标签顶替成「还在」。
const FILTER_LABELS = ["全部", "未读", "已读"];
const tabs = () =>
  screen
    .queryAllByRole("tab")
    .filter((t) => FILTER_LABELS.some((label) => t.textContent?.trim().startsWith(label)));

// Kumo 的 Tabs 用 ResizeObserver 做溢出检测，jsdom 没实现它。
// 这里的测试不关心标签会不会被折叠，给个空壳让它别炸即可。
class NoopResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= NoopResizeObserver as unknown as typeof ResizeObserver;
// Kumo 的 tab 点击回调里会调 scrollIntoView，jsdom 同样没有实现。
Element.prototype.scrollIntoView ??= function () {};

describe("邮件列表的已读筛选条", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    localStorage.clear();
    lastRowCount = -1;
    mockMessages();
  });

  it("开启时渲染「全部 / 未读 / 已读」三个标签", async () => {
    await mount(true);
    expect(tabs()).toHaveLength(3);
    expect(tabs().map((t) => t.textContent?.trim().slice(0, 2))).toEqual(["全部", "未读", "已读"]);
  });

  it("关闭时一个标签都不渲染", async () => {
    await mount(false);
    expect(tabs()).toHaveLength(0);
  });

  it("关掉时即使当前停在「未读」，列表也按全部显示", async () => {
    // 关键顺序：先在筛选条上切到「未读」（只剩一封），再把开关关掉。
    // 若关掉时只是不渲染控件、却把「未读」这个条件留在 state 里，
    // 用户会看到一封邮件凭空消失，而且界面上没有任何地方能看出原因。
    const list = await mount(true);
    const unreadTab = tabs().find((t) => t.textContent?.trim().startsWith("未读"));
    await act(async () => {
      fireEvent.click(unreadTab!);
    });
    expect(renderedRows()).toBe(1);

    await list.setShowReadFilter(false);
    expect(renderedRows()).toBe(ITEMS.length);
  });
});
