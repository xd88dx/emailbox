import { KumoPortalProvider, LinkProvider } from "@cloudflare/kumo/utils";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router-dom";
import { AppLink } from "./lib/AppLink.tsx";
import { initTheme } from "./lib/theme.ts";
import { router } from "./router/index.tsx";
import "./style.css";

// 主题必须在首次渲染之前挂到根元素上，否则会先闪一帧亮色再切到暗色。
initTheme();

// Kumo 的浮层（Dialog / Dropdown / Select / Tooltip）默认 portal 到 body。
// 但 body 本身不建立层叠上下文，浮层那层 div 又是 z-index: auto，
// 于是它们会被 z-20 的邮件面板压在下面——弹窗只露一半、下拉点开像没反应。
//
// 修法不是给每个弹窗逐个贴 zIndex（项目里已经这么打了七八处补丁，还漏了
// ReauthorizationDialog），而是把所有浮层接到一个我们自己建、带层级的容器上。
// 容器在 index.html 里是个空 div，规则写在 style.css 的 #overlay-root。
// 用 Kumo 公开的 KumoPortalProvider，而不是给它内部属性加 CSS：
// 内部属性不是 API，升级 Kumo 后会静默失效，症状比现在更难查。
const overlayRoot = document.getElementById("overlay-root");

// LinkProvider 放在 RouterProvider 外层没问题：它只提供 context，
// 而路由元素是 RouterProvider 的后代，照样能读到。
createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <LinkProvider component={AppLink}>
      <KumoPortalProvider container={overlayRoot}>
        <RouterProvider router={router} />
      </KumoPortalProvider>
    </LinkProvider>
  </StrictMode>,
);
