import { create } from "zustand";
import type { AuthResponse, Tenant } from "@/api";
interface TenantState {
  tenants: Tenant[];
  activeTenant: Tenant | null;
  hydrate: (auth: AuthResponse) => void;
  reset: () => void;
}
export const useTenantStore = create<TenantState>((set) => ({
  tenants: [],
  activeTenant: null,
  // 会话响应已包含租户列表，直接用它填充 store，使刷新后直接进入租户页面也有数据。
  hydrate: (auth) =>
    set({
      tenants: auth.tenants,
      activeTenant:
        auth.tenants.find((t) => t.id === auth.active_tenant_id) ?? auth.tenants[0] ?? null,
    }),
  reset: () => set({ tenants: [], activeTenant: null }),
}));
import { useAuthStore } from "./authStore";
import { useJobStore } from "./jobStore";
import { useSelectionStore } from "./selectionStore";

// 认证状态一旦被清除（主动登出或会话失效），租户数据必须立即作废。
// 否则同一标签页换用户登录时，上一个用户的租户列表会残留在内存中。
useAuthStore.subscribe((state, prev) => {
  if (prev.isAuthenticated && !state.isAuthenticated) {
    useTenantStore.getState().reset();
    // 任务事件流与选中集同样属于上一个会话：SSE 不断开会继续收
    // 上一个用户的任务事件，选中集残留会让下一次批量操作作用到
    // 看不见的账号上。登出/会话失效时一并清掉。
    useJobStore.getState().reset();
    useSelectionStore.getState().clear();
  }
});

// 租户切换（含管理员进/出他人工作区）时清空选中集：选中 id 属于
// 上一个租户，留着会让批量操作打到当前界面看不见的账号。
useTenantStore.subscribe((state, prev) => {
  if (prev.activeTenant?.id !== state.activeTenant?.id) {
    useSelectionStore.getState().clear();
  }
});
