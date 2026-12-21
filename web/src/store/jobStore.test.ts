import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useJobStore } from "./jobStore";

const item = (accountID: string, unread: number) => ({
  accountID,
  email: `${accountID}@example.com`,
  status: "success" as const,
  errorKind: "",
  error: "",
  unread,
});

describe("jobStore.clearUnread", () => {
  beforeEach(() => {
    useJobStore.setState({
      jobType: "unread_check",
      byAccount: { a: item("a", 4), b: item("b", 1) },
    });
  });

  // 收信检查运行期间徽标优先读快照。本地标已读后快照已过期,
  // 必须丢掉落回库值,但不能把检查结论(绿/红点)一起丢掉。
  it("只清目标账号的未读数,保留检查结论", () => {
    useJobStore.getState().clearUnread("a");
    const account = useJobStore.getState().byAccount.a;
    expect(account.unread).toBeUndefined();
    expect(account.status).toBe("success");
    expect(useJobStore.getState().byAccount.b.unread).toBe(1);
  });

  it("没有快照时保持不变", () => {
    const before = useJobStore.getState().byAccount;
    useJobStore.getState().clearUnread("missing");
    expect(useJobStore.getState().byAccount).toBe(before);
  });
});

// 批量任务的事件流每秒能推几十上百条 item。逐条 set state 会让
// 整页跟着逐条重渲染（byAccount 还要逐条整表拷贝），任务一跑界面就卡。
// 这里钉住批处理：事件先攒着，100ms 合并刷一次；finished 立即刷。
describe("jobStore 事件批处理", () => {
  class FakeEventSource {
    static instances: FakeEventSource[] = [];
    listeners = new Map<string, ((event: MessageEvent) => void)[]>();
    onerror: (() => void) | null = null;
    closed = false;
    url: string;
    constructor(url: string) {
      this.url = url;
      FakeEventSource.instances.push(this);
    }
    addEventListener(type: string, fn: (event: MessageEvent) => void) {
      this.listeners.set(type, [...(this.listeners.get(type) ?? []), fn]);
    }
    emit(type: string, data: unknown, lastEventId: string) {
      const event = { data: JSON.stringify(data), lastEventId } as MessageEvent;
      for (const fn of this.listeners.get(type) ?? []) fn(event);
    }
    close() {
      this.closed = true;
    }
  }

  beforeEach(() => {
    vi.useFakeTimers();
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    useJobStore.getState().reset();
  });

  afterEach(() => {
    useJobStore.getState().reset();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("item 事件合并成一次 state 更新，finished 立即落下", () => {
    let updates = 0;
    const unsubscribe = useJobStore.subscribe(() => {
      updates += 1;
    });
    useJobStore.getState().watch("t1", "job1", "unread_check");
    const source = FakeEventSource.instances[0];
    const afterWatch = updates;

    for (let i = 0; i < 50; i += 1) {
      source.emit(
        "item",
        {
          account_id: `a${i}`,
          email: `a${i}@example.com`,
          status: "success",
          error_kind: "",
          error: "",
          unread: i,
        },
        String(i + 1),
      );
    }
    // 50 条事件一条都还没进 state，也没有触发重渲染。
    expect(updates).toBe(afterWatch);
    expect(Object.keys(useJobStore.getState().byAccount)).toHaveLength(0);

    vi.advanceTimersByTime(100);
    expect(updates).toBe(afterWatch + 1);
    expect(Object.keys(useJobStore.getState().byAccount)).toHaveLength(50);
    expect(useJobStore.getState().lastEventID).toBe(50);
    // recent 最新在前。
    expect(useJobStore.getState().recent[0].accountID).toBe("a49");

    // finished 不等批处理窗口，最后一批 item 与终态同帧落下。
    source.emit(
      "item",
      {
        account_id: "a50",
        email: "a50@example.com",
        status: "failed",
        error_kind: "auth_failed",
        error: "x",
      },
      "51",
    );
    source.emit(
      "finished",
      { status: "partial", error_summary: "", total: 51, success: 50, failed: 1, skipped: 0 },
      "52",
    );
    const state = useJobStore.getState();
    expect(state.status).toBe("partial");
    expect(state.byAccount.a50.status).toBe("failed");
    expect(state.progress.done).toBe(51);
    expect(source.closed).toBe(true);
    unsubscribe();
  });
});
