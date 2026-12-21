import { createBrowserRouter } from "react-router-dom";
import { Layout } from "@/components/layout";
import { AdminRoute } from "./AdminRoute";
import { appRoute, shellRoute } from "./handle";
import { Pages } from "./loaders";
import { ProtectedRoute, PublicRoute } from "./RouteGuards";
// ErrorPage 保持静态导入：它是懒加载失败时的兜底，
// 自己再懒加载等于兜底也可能加载不出来。
import ErrorPage from "@/pages/ErrorPage";
import { TenantKeyed } from "./TenantKeyed";

// 每个页面一个 chunk，首屏只下载当前页（见 loaders.ts）。
// Suspense 边界在 Layout 里，加载期间侧边栏 / 顶栏保持不动，
// 只有内容区短暂显示占位，不会整页白屏。

// 工作区（租户）在**前端不露面**：一个用户就是一个工作区，界面上不提这个概念。
// 后端仍保留多租户模型与 API 的 tenantID，用于隔离和未来协作能力。
const protect = (node: React.ReactNode) => <ProtectedRoute>{node}</ProtectedRoute>;

const tenantPage = (node: React.ReactNode) => <TenantKeyed>{node}</TenantKeyed>;
// 管理入口对普通用户隐藏。真正的拦截在服务端，这里只是不把门摆出来。
const admin = (node: React.ReactNode) => <AdminRoute>{node}</AdminRoute>;

export const router = createBrowserRouter([
  {
    path: "/",
    element: <Layout />,
    errorElement: <ErrorPage />,
    children: [
      // 公开页：无 handle，走顶栏 + 文档流那一套。
      { index: true, element: <Pages.Home /> },
      { path: "pricing", element: <Pages.Pricing /> },
      {
        path: "login",
        element: (
          <PublicRoute>
            <Pages.Login />
          </PublicRoute>
        ),
      },
      {
        path: "register",
        element: (
          <PublicRoute>
            <Pages.Register />
          </PublicRoute>
        ),
      },
      { path: "legal/privacy-policy", element: <Pages.Privacy /> },
      { path: "legal/terms", element: <Pages.Terms /> },

      // 应用页：左侧导航栏 + 右侧内容区，没有顶栏。
      // 两个邮箱工作台再带 shell——内容区自身不滚动。
      { path: "mail", element: protect(tenantPage(<Pages.Mail />)), handle: shellRoute },
      { path: "mail/import", element: protect(tenantPage(<Pages.Import />)), handle: appRoute },
      { path: "mail/tokens", element: protect(tenantPage(<Pages.Tokens />)), handle: appRoute },
      { path: "settings/profile", element: protect(<Pages.Profile />), handle: appRoute },
      { path: "settings/security", element: protect(<Pages.Security />), handle: appRoute },
      { path: "settings/usage", element: protect(tenantPage(<Pages.Usage />)), handle: appRoute },
      { path: "settings/api", element: protect(tenantPage(<Pages.Api />)), handle: appRoute },
      { path: "admin", element: admin(<Pages.AdminOverview />), handle: appRoute },
      { path: "admin/users", element: admin(<Pages.AdminUsers />), handle: appRoute },
      {
        path: "admin/tenants/:tenantID/mail",
        element: admin(tenantPage(<Pages.AdminTenantMail />)),
        handle: shellRoute,
      },
      { path: "admin/plans", element: admin(<Pages.AdminPlans />), handle: appRoute },
    ],
  },
]);
