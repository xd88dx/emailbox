import { lazyWithReload } from "@/lib/chunkReload";

// 页面级代码分割的加载器集中在这里，而不是写在 router/index.tsx 里：
// 侧边栏要能在鼠标悬停 / 键盘聚焦时预加载目标页面，而 router/index.tsx
// 本身导入了 Layout（进而导入侧边栏），侧边栏再反过来导入它就成环了。
//
// 此前所有页面都是静态导入，首页、登录页、邮箱工作台、管理后台连同
// DOMPurify 一起打进单个约 1 MB 的 JS：只想登录的人也要先下载并解析
// 整个工作台。拆开后首屏只加载当前页面那一份，其余按需取。
export const pageLoaders = {
  home: () => import("@/pages/HomePage"),
  pricing: () => import("@/pages/PricingPage"),
  login: () => import("@/pages/LoginPage"),
  register: () => import("@/pages/RegisterPage"),
  profile: () => import("@/pages/ProfileSettingsPage"),
  security: () => import("@/pages/SecuritySettingsPage"),
  privacy: () => import("@/pages/PrivacyPage"),
  terms: () => import("@/pages/TermsPage"),
  mail: () => import("@/pages/mail/MailPage"),
  import: () => import("@/pages/mail/ImportPage"),
  tokens: () => import("@/pages/mail/TokensPage"),
  usage: () => import("@/pages/UsagePage"),
  api: () => import("@/pages/ApiPage"),
  adminOverview: () => import("@/pages/admin/AdminOverviewPage"),
  adminUsers: () => import("@/pages/admin/AdminUsersPage"),
  adminPlans: () => import("@/pages/admin/AdminPlansPage"),
  adminTenantMail: () => import("@/pages/admin/AdminTenantMailPage"),
} as const;

export type PageKey = keyof typeof pageLoaders;

// 路径到加载器的映射，只收导航里真实出现的入口。
const preloadByPath: Record<string, PageKey> = {
  "/": "home",
  "/pricing": "pricing",
  "/login": "login",
  "/register": "register",
  "/mail": "mail",
  "/mail/import": "import",
  "/mail/tokens": "tokens",
  "/settings/profile": "profile",
  "/settings/security": "security",
  "/settings/usage": "usage",
  "/settings/api": "api",
  "/admin": "adminOverview",
  "/admin/users": "adminUsers",
  "/admin/plans": "adminPlans",
};

// preloadRoute 在用户真正点击之前把目标页面的代码取回来（悬停 / 聚焦时调用）。
// 懒加载的代价是第一次切页要等一次网络往返，预加载把这段等待挪到点击之前，
// 切页的体感就和静态导入时一样。重复调用无害：模块系统会缓存同一个 promise。
// 预加载失败不处理——真点下去时 React.lazy 会再试一次并走错误边界，
// 在这里吞掉只是不让一次无声的预取失败变成控制台里的未处理拒绝。
export function preloadRoute(path: string): void {
  const key = preloadByPath[path];
  if (key) void pageLoaders[key]().catch(() => {});
}

// 懒加载组件本体也放这里：router/index.tsx 只导出 router，
// 把 lazy 组件定义在那边会触发 react-refresh 的 only-export-components 警告。
export const Pages = {
  Home: lazyWithReload(pageLoaders.home),
  Pricing: lazyWithReload(pageLoaders.pricing),
  Login: lazyWithReload(pageLoaders.login),
  Register: lazyWithReload(pageLoaders.register),
  Profile: lazyWithReload(pageLoaders.profile),
  Security: lazyWithReload(pageLoaders.security),
  Privacy: lazyWithReload(pageLoaders.privacy),
  Terms: lazyWithReload(pageLoaders.terms),
  Mail: lazyWithReload(pageLoaders.mail),
  Import: lazyWithReload(pageLoaders.import),
  Tokens: lazyWithReload(pageLoaders.tokens),
  Usage: lazyWithReload(pageLoaders.usage),
  Api: lazyWithReload(pageLoaders.api),
  AdminOverview: lazyWithReload(pageLoaders.adminOverview),
  AdminUsers: lazyWithReload(pageLoaders.adminUsers),
  AdminPlans: lazyWithReload(pageLoaders.adminPlans),
  AdminTenantMail: lazyWithReload(pageLoaders.adminTenantMail),
};
