import { create } from "zustand";
import {
  isTerminal,
  jobApi,
  type FinishedPayload,
  type ItemPayload,
  type JobStatus,
  type ProgressPayload,
} from "@/api/jobs";
import type { TenantRef } from "@/api/mail";

// 界面上保留的最近结果条数。
//
// 5000 个账号会推 5000 条 item 事件，全存进 state 会让页面越跑越卡，
// 而用户真正在看的只有最近这几十条——完整结果在任务详情页按需分页取。
const MAX_RECENT = 50;

export interface RecentItem {
  accountID: string;
  email: string;
  status: ItemPayload["status"];
  errorKind: string;
  error: string;
  unread?: number;
  unreadJunk?: number;
}

interface JobProgress {
  total: number;
  success: number;
  failed: number;
  done: number;
  current: string;
}

interface JobState {
  jobID: string | null;
  // 令牌刷新与账号检测共用这一条事件流，界面靠它决定进度条上写「刷新」还是「检测」。
  jobType: string | null;
  status: JobStatus | null;
  progress: JobProgress;
  recent: RecentItem[];
  // 按账号索引的最近结果。recent 只留 50 条给界面列表,
  // 而收信检查要在账号列表上逐个显示绿/红点,不能因为条数上限丢结果。
  byAccount: Record<string, RecentItem>;
  summary: string;
  // lastEventID 是断线重连的续看位置。它必须一直维护着——
  // 浏览器原生 EventSource 会自动带 Last-Event-ID 重连，但我们在
  // 组件卸载/重新挂载时是手工重连的，那时只能靠这个值。
  lastEventID: number;
  error: string;

  watch: (tenant: TenantRef, jobID: string, jobType?: string) => void;
  stopWatching: () => void;
  // 本地已读/删除成功后调用:丢掉该账号的实时未读快照,让界面改用库里的值。
  // 任务运行期间快照可能早于这次操作,不丢的话会把刚减少的未读数盖回去。
  clearUnread: (accountID: string) => void;
  reset: () => void;
}

const emptyProgress: JobProgress = { total: 0, success: 0, failed: 0, done: 0, current: "" };

// source 放在 store 之外：它是浏览器资源而不是渲染状态，
// 放进 state 会让每次事件都触发一次无谓的重渲染。
let source: EventSource | null = null;

const closeSource = () => {
  source?.close();
  source = null;
};

// 事件批处理：批量任务会以每秒几十上百条的速度推 item / progress 事件。
// 此前每条事件都 set 一次 state（remember 还要再 set 一次 lastEventID），
// 且 byAccount 每条都要整表拷贝——5000 个账号就是 5000 次全表拷贝 +
// 10000 次整页重渲染，任务一跑界面就卡。改成先攒进队列，
// 每 100ms 合并刷一次：进度条和绿/红点 100ms 的延迟肉眼无感，
// 重渲染次数却降到原来的百分之一量级。finished 不等，直接刷。
const FLUSH_INTERVAL_MS = 100;

interface PendingEvents {
  items: RecentItem[];
  progress: JobProgress | null;
  status: JobStatus | null;
}

let pending: PendingEvents = { items: [], progress: null, status: null };
let flushTimer: number | null = null;
// lastSeq 是断线重连的续看位置的真源。放在模块变量里而不是只靠 state：
// state 里的 lastEventID 要等下一次 flush 才更新，期间断线重连会
// 从旧位置重放一批事件。state 里保留一份是给界面 / 调试看的镜像。
let lastSeq = 0;

const clearPending = () => {
  pending = { items: [], progress: null, status: null };
  if (flushTimer !== null) {
    window.clearTimeout(flushTimer);
    flushTimer = null;
  }
};

export const useJobStore = create<JobState>((set, get) => {
  // flushPending 把攒下的事件一次性合并进 state。
  // extra 是 finished 这类必须同帧生效的字段，和队列在同一次 set 里落下，
  // 界面不会先看到「已完成」再看到最后一批结果（或反过来）。
  const flushPending = (extra?: Partial<JobState>) => {
    if (flushTimer !== null) {
      window.clearTimeout(flushTimer);
      flushTimer = null;
    }
    const batch = pending;
    pending = { items: [], progress: null, status: null };
    if (batch.items.length === 0 && !batch.progress && !batch.status && !extra) {
      if (lastSeq !== get().lastEventID) set({ lastEventID: lastSeq });
      return;
    }
    set((state) => {
      let { recent, byAccount } = state;
      if (batch.items.length > 0) {
        // 整批只拷贝一次 byAccount，而不是每条事件拷一次。
        byAccount = { ...state.byAccount };
        for (const item of batch.items) byAccount[item.accountID] = item;
        recent = [...batch.items].reverse().concat(state.recent).slice(0, MAX_RECENT);
      }
      return {
        recent,
        byAccount,
        ...(batch.progress ? { progress: batch.progress } : {}),
        ...(batch.status ? { status: batch.status } : {}),
        lastEventID: lastSeq,
        ...extra,
      };
    });
  };

  const scheduleFlush = () => {
    if (flushTimer !== null) return;
    flushTimer = window.setTimeout(() => flushPending(), FLUSH_INTERVAL_MS);
  };

  return {
    jobID: null,
    jobType: null,
    status: null,
    progress: emptyProgress,
    recent: [],
    byAccount: {},
    summary: "",
    lastEventID: 0,
    error: "",

    watch: (tenant, jobID, jobType) => {
      // 切到另一个任务时先把旧连接关掉，否则两个流的事件会混在一起。
      // 旧任务攒下还没刷的事件一并丢弃，不能串到新任务的列表里。
      if (get().jobID !== jobID) {
        closeSource();
        clearPending();
        lastSeq = 0;
        set({
          jobID,
          jobType: jobType ?? null,
          status: null,
          progress: emptyProgress,
          recent: [],
          byAccount: {},
          summary: "",
          lastEventID: 0,
          error: "",
        });
      }
      if (source) return;

      const connect = () => {
        // 连续失败计数：网络抖动时 EventSource 会自己重连，但会话失效
        // （401/403）或任务不存在时它只会一遍遍撞同一堵墙。任何事件
        // 到达都清零；连续失败到上限就关连接并把错误写给界面。
        let consecutiveErrors = 0;
        const fail = (message: string) => {
          closeSource();
          flushPending({ error: message });
        };
        const parse = <T>(data: string): T | null => {
          try {
            return JSON.parse(data) as T;
          } catch {
            // 解析失败说明流内容已经不可信，继续听只会丢事件装没事。
            fail("任务事件解析失败，已停止监听");
            return null;
          }
        };
        const url = jobApi.streamURL(tenant, jobID, lastSeq || undefined);
        // withCredentials 让 EventSource 带上会话 Cookie；
        // 少了它，跨域部署时这个流会直接 401。
        source = new EventSource(url, { withCredentials: true });

        const remember = (event: MessageEvent) => {
          consecutiveErrors = 0;
          const seq = Number(event.lastEventId);
          if (Number.isFinite(seq) && seq > 0) lastSeq = seq;
        };

        source.addEventListener("started", (event) => {
          remember(event as MessageEvent);
          pending.status = "running";
          scheduleFlush();
        });

        source.addEventListener("progress", (event) => {
          const message = event as MessageEvent;
          remember(message);
          const payload = parse<ProgressPayload>(message.data);
          if (!payload) return;
          pending.status = "running";
          // progress 只保留最新一份，中间值没人看。
          pending.progress = {
            total: payload.total,
            success: payload.success,
            failed: payload.failed,
            done: payload.done,
            current: payload.current,
          };
          scheduleFlush();
        });

        source.addEventListener("item", (event) => {
          const message = event as MessageEvent;
          remember(message);
          const payload = parse<ItemPayload>(message.data);
          if (!payload) return;
          pending.items.push({
            accountID: payload.account_id,
            email: payload.email,
            status: payload.status,
            errorKind: payload.error_kind,
            error: payload.error,
            unread: payload.unread,
            unreadJunk: payload.unread_junk,
          });
          scheduleFlush();
        });

        source.addEventListener("finished", (event) => {
          const message = event as MessageEvent;
          remember(message);
          const payload = parse<FinishedPayload>(message.data);
          if (!payload) return;
          // 结束事件立即刷：最后一批 item 和终态同帧落下，
          // 依赖 status 变化重取统计的 effect 也不会多等 100ms。
          flushPending({
            status: payload.status,
            summary: payload.error_summary,
            progress: {
              total: payload.total,
              success: payload.success,
              failed: payload.failed,
              done: payload.success + payload.failed + payload.skipped,
              current: "",
            },
          });
          // 任务结束就断开：留着连接只会让服务端一直发心跳帧。
          closeSource();
        });

        source.onerror = () => {
          const status = get().status;
          if (status && isTerminal(status)) {
            closeSource();
            return;
          }
          // readyState=CLOSED 表示浏览器已放弃（401/403/404 等 HTTP 错误
          // 不会触发自动重连）；CONNECTING 是网络层重连中，给它几次机会，
          // 超限同样关掉并报错，而不是无限重连下去。
          consecutiveErrors += 1;
          if (source?.readyState === EventSource.CLOSED || consecutiveErrors > 5) {
            fail("任务事件连接已断开（会话可能已失效），已停止监听");
          }
        };
      };

      connect();
    },

    stopWatching: () => {
      // 停看之前把攒下的事件刷出去，界面停在最新状态而不是 100ms 前。
      flushPending();
      closeSource();
    },

    clearUnread: (accountID) => {
      // 还没刷出去的 item 里也可能带着这个账号的未读快照，
      // 一并清掉，否则 100ms 后 flush 会把刚清掉的数字盖回来。
      for (const item of pending.items) {
        if (item.accountID === accountID) {
          item.unread = undefined;
          item.unreadJunk = undefined;
        }
      }
      set((state) => {
        const item = state.byAccount[accountID];
        if (!item || item.unread === undefined) return state;
        return {
          byAccount: {
            ...state.byAccount,
            [accountID]: { ...item, unread: undefined, unreadJunk: undefined },
          },
        };
      });
    },

    reset: () => {
      closeSource();
      clearPending();
      lastSeq = 0;
      set({
        jobID: null,
        jobType: null,
        status: null,
        progress: emptyProgress,
        recent: [],
        byAccount: {},
        summary: "",
        lastEventID: 0,
        error: "",
      });
    },
  };
});
