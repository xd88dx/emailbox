import { useParams } from "react-router-dom";
import { mailScopeKey } from "@/api/mail";
import { useTenantStore } from "@/store/tenantStore";

// 租户作用域页按 mailScopeKey 重挂载：换租户（或管理员从一个租户的
// 邮箱切到另一个）时整页状态清零重建，而不是靠每个页面自己记得
// 在 effect 里逐项重置——漏一项就是上一个租户的数据残留在界面上。
export function TenantKeyed({ children }: { children: React.ReactNode }) {
  const params = useParams();
  const activeTenantID = useTenantStore((s) => s.activeTenant?.id) ?? "";
  const key = params.tenantID
    ? mailScopeKey({ tenantID: params.tenantID, admin: true })
    : mailScopeKey(activeTenantID);
  return (
    <div key={key} className="contents">
      {children}
    </div>
  );
}
