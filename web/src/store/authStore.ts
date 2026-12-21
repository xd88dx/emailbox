import { create } from "zustand";
import { onUnauthorized } from "@/lib/auth-events";
import {
  userApi,
  type AuthResponse,
  type LoginRequest,
  type RegisterRequest,
  type User,
} from "@/api";
interface AuthState {
  user: User | null;
  isAuthenticated: boolean;
  loading: boolean;
  // 服务端的形态，不是会话的一部分：登出、会话失效都不该把它清掉，
  // 一个进程不会因为没人登录就不再是桌面版了。
  desktop: boolean;
  // 部署能力,和 desktop 一样不随登出清掉:同一进程的配置不会因为没人登录就变。
  translationEnabled: boolean;
  // 部署默认的自动刷新间隔(分钟),0 表示默认关闭。
  autoRefreshDefaultMinutes: number;
  loadSession: () => Promise<AuthResponse | null>;
  login: (data: LoginRequest) => Promise<AuthResponse>;
  register: (data: RegisterRequest) => Promise<AuthResponse>;
  updateAutoRefresh: (enabled: boolean, minutes: number) => Promise<void>;
  logout: () => Promise<void>;
  setUser: (user: User) => void;
  clearAuth: () => void;
}
// 恢复会话的在途请求。并发调用共用同一个 promise，而不是各打一次 /auth/session。
//
// 触发点不止一处：Layout 挂载时恢复会话，将来任何组件也可能自己调一次。
// 最直接的证据是 StrictMode——它在开发模式下故意把 effect 跑两遍，
// 没有这道去重就能看到两次一模一样的会话请求（这正是 StrictMode 想让你发现的东西）。
let sessionInFlight: Promise<AuthResponse | null> | null = null;

// 会话世代：登出/失效/登录/注册都递增。loadSession 发出时记下世代，
// 返回时世代变了就丢弃结果——否则「恢复会话请求在途时用户登出」，
// 慢返回的旧响应会把已登出的会话重新写回已登录状态。
let sessionGeneration = 0;
const bumpGeneration = () => {
  sessionGeneration += 1;
  sessionInFlight = null;
};

export const useAuthStore = create<AuthState>((set) => ({
  user: null,
  isAuthenticated: false,
  loading: true,
  desktop: false,
  translationEnabled: false,
  autoRefreshDefaultMinutes: 0,
  loadSession: async () => {
    if (sessionInFlight) return sessionInFlight;
    const generation = sessionGeneration;
    const request = (async () => {
      try {
        const r = await userApi.session();
        if (generation !== sessionGeneration) return null;
        set({
          user: r.data.user,
          isAuthenticated: true,
          loading: false,
          desktop: r.data.desktop,
          translationEnabled: r.data.translation_enabled,
          autoRefreshDefaultMinutes: r.data.auto_refresh_default_minutes,
        });
        return r.data;
      } catch {
        if (generation !== sessionGeneration) return null;
        set({ user: null, isAuthenticated: false, loading: false });
        return null;
      }
    })();
    sessionInFlight = request;
    try {
      return await request;
    } finally {
      // 用完就清，不做长期缓存：登出后再登录要能重新取一次真实状态。
      // 只清自己这一笔，别把登出后新发的请求误清掉。
      if (sessionInFlight === request) sessionInFlight = null;
    }
  },
  login: async (data) => {
    bumpGeneration();
    const r = await userApi.login(data);
    set({
      user: r.data.user,
      isAuthenticated: true,
      desktop: r.data.desktop,
      translationEnabled: r.data.translation_enabled,
      autoRefreshDefaultMinutes: r.data.auto_refresh_default_minutes,
    });
    return r.data;
  },
  register: async (data) => {
    bumpGeneration();
    const r = await userApi.register(data);
    set({
      user: r.data.user,
      isAuthenticated: true,
      desktop: r.data.desktop,
      translationEnabled: r.data.translation_enabled,
      autoRefreshDefaultMinutes: r.data.auto_refresh_default_minutes,
    });
    return r.data;
  },
  updateAutoRefresh: async (enabled, minutes) => {
    const r = await userApi.updateAutoRefresh({ enabled, minutes });
    set({ user: r.data });
  },
  logout: async () => {
    // 先递增世代并清在途恢复请求，再发登出：期间任何旧响应回来都被丢弃。
    bumpGeneration();
    try {
      await userApi.logout();
    } finally {
      set({ user: null, isAuthenticated: false });
    }
  },
  setUser: (user) => set({ user, isAuthenticated: true }),
  clearAuth: () => {
    bumpGeneration();
    set({ user: null, isAuthenticated: false, loading: false });
  },
}));
onUnauthorized(() => useAuthStore.getState().clearAuth());
