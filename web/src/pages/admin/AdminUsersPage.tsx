import { Button } from "@cloudflare/kumo/components/button";
import { lazyWithReload } from "@/lib/chunkReload";
import { Input } from "@cloudflare/kumo/components/input";
import { LayerCard } from "@cloudflare/kumo/components/layer-card";
import { Pagination } from "@cloudflare/kumo/components/pagination";
import { Select } from "@cloudflare/kumo/components/select";
import { Suspense, useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { adminApi, type AdminUser } from "@/api/admin";
import { PageShell } from "@/components/layout/PageShell";
import type { AssignTarget } from "@/components/admin/AssignPlanDialog";
import { useAsyncAction } from "@/lib/useAsyncAction";
import { useDebouncedValue } from "@/lib/useDebouncedValue";

// 分配套餐弹窗点开才加载，不进用户列表首屏。
const AssignPlanDialog = lazyWithReload(() =>
  import("@/components/admin/AssignPlanDialog").then((m) => ({ default: m.AssignPlanDialog })),
);
import { useAuthStore } from "@/store/authStore";

// 管理端只有这一份人员清单。
//
// **一个租户空间只属于一个用户**，所以「工作空间列表」和「用户列表」原本是同一批行
// 的两种叫法——两份清单摆在一起，只会让人怀疑「这两个数为什么对不上」。
// 配额调整和「进入其邮箱」因此都并到了这一行的操作里。

const COLUMNS = "grid-cols-[minmax(11rem,2fr)_7rem_5rem_4.5rem_auto]";

export default function AdminUsersPage() {
  const me = useAuthStore((s) => s.user);
  const [query, setQuery] = useState("");
  // 逐字输入不逐字发请求：停顿 250ms 后才取数（见 useDebouncedValue）。
  const debouncedQuery = useDebouncedValue(query);
  const [status, setStatus] = useState("");
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [total, setTotal] = useState(0);
  // 后端分页接口现成（page 参数），此前前端不传也不渲染翻页，
  // 用户超过一页后后面的用户在界面上根本不存在。
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(50);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [reloadToken, setReloadToken] = useState(0);
  const [planTarget, setPlanTarget] = useState<AssignTarget | null>(null);
  // 临时密码只在重置那一次的响应里出现，拿到之后必须一直显示到管理员主动关掉，
  // 否则他一刷新页面就再也拿不到了，只能再重置一次。
  const [tempPassword, setTempPassword] = useState<{ username: string; password: string } | null>(
    null,
  );
  const { error, pending, run } = useAsyncAction();

  const reload = useCallback(() => setReloadToken((v) => v + 1), []);

  useEffect(() => {
    let ignore = false;
    const controller = new AbortController();
    void (async () => {
      try {
        const resp = await adminApi.users(
          { q: debouncedQuery || undefined, status: status || undefined, page },
          controller.signal,
        );
        if (ignore) return;
        setUsers(resp.data.items);
        setTotal(resp.data.pagination.total);
        if (resp.data.pagination.limit > 0) setPerPage(resp.data.pagination.limit);
        setLoadError("");
      } catch (e) {
        if (!ignore) setLoadError(e instanceof Error ? e.message : "加载失败");
      } finally {
        if (!ignore) setLoading(false);
      }
    })();
    return () => {
      ignore = true;
      controller.abort();
    };
  }, [debouncedQuery, status, page, reloadToken]);

  const act = (fn: () => Promise<unknown>) =>
    void run(async () => {
      await fn();
      reload();
    });

  return (
    <PageShell title="用户" description={`共 ${total} 位注册用户。`}>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <Input
          className="w-full sm:w-64"
          aria-label="搜索用户名或邮箱"
          placeholder="搜索用户名或邮箱"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setPage(1);
          }}
        />
        {/* 用 items 而不是 <Select.Option> 子元素：后者在 value="" 时选不中，
            下拉框会显示成一片空白，看起来像坏了。 */}
        <Select
          className="w-full sm:w-48"
          size="sm"
          aria-label="按状态筛选"
          items={[
            { label: "全部状态", value: "" },
            { label: "正常", value: "active" },
            { label: "已停用", value: "disabled" },
          ]}
          value={status}
          onValueChange={(v: string | null) => {
            setStatus(v ?? "");
            setPage(1);
          }}
        />
      </div>

      {tempPassword && (
        <LayerCard className="mb-4 flex flex-wrap items-center gap-3 border-kumo-line p-4">
          <span className="text-sm">
            已为 <strong>{tempPassword.username}</strong> 生成临时密码：
            <code className="ml-2 rounded bg-kumo-tint px-2 py-1 font-mono">
              {tempPassword.password}
            </code>
          </span>
          <span className="text-xs text-kumo-subtle">
            关闭后无法再次查看，请立即转交给用户并提示其尽快修改。
          </span>
          <Button size="sm" variant="secondary" onClick={() => setTempPassword(null)}>
            我已记录
          </Button>
        </LayerCard>
      )}

      {(error || loadError) && (
        <p className="mb-4 text-sm text-kumo-danger">{error || loadError}</p>
      )}

      <LayerCard>
        {/* 表格比容器宽时靠这一层横向滚动。内层 w-max min-w-full 让表头和
            行的盒子撑到表格的真实宽度：不撑的话 grid 轨道溢出盒子，
            bg-kumo-fill 只刷盒子那截，横向滚过去后半截表头就没有底色。 */}
        <div className="overflow-x-auto">
          <div className="w-max min-w-full">
            <div
              className={`grid ${COLUMNS} gap-3 border-b border-kumo-line bg-kumo-fill px-4 py-3 text-xs font-medium text-kumo-strong`}
            >
              <span>用户</span>
              <span>邮箱 / 上限</span>
              <span>套餐</span>
              <span>状态</span>
              <span className="text-right">操作</span>
            </div>
            <div className="rule-list">
              {loading && <p className="px-4 py-4 text-sm text-kumo-subtle">加载中…</p>}
              {!loading && users.length === 0 && (
                <p className="px-4 py-4 text-sm text-kumo-subtle">没有匹配的用户。</p>
              )}
              {users.map((user) => (
                <div
                  key={user.id}
                  className={`grid ${COLUMNS} items-center gap-3 px-4 py-3 text-sm`}
                >
                  <div className="min-w-0">
                    <p className="truncate font-medium text-kumo-strong">
                      {user.username}
                      {user.platform_role === "admin" && (
                        <span className="ml-2 rounded bg-kumo-tint px-1.5 py-0.5 text-xs text-kumo-subtle">
                          管理员
                        </span>
                      )}
                    </p>
                    {/* 邮箱是可选的，没填就不留一行空白 */}
                    {user.email && (
                      <p className="truncate text-xs text-kumo-subtle">{user.email}</p>
                    )}
                  </div>

                  <span className={user.over_quota ? "text-kumo-danger" : ""}>
                    {user.account_count} / {user.max_accounts < 0 ? "不限" : user.max_accounts}
                    {/* 超额是调低配额之后的合法状态（不追溯删除已有数据），标出来但不当成错误 */}
                    {user.over_quota && <span className="ml-1 text-xs">超额</span>}
                  </span>
                  <span className="truncate text-xs text-kumo-subtle">{user.plan_code || "-"}</span>
                  <span className={user.status === "active" ? "" : "text-kumo-danger"}>
                    {user.status === "active" ? "正常" : "已停用"}
                  </span>

                  <div className="flex justify-end gap-2">
                    {/* 没有租户空间的老账号（000002_saas 之前建的）没有邮箱可看，
                    也没有配额可调，这两个入口对它们直接不渲染。 */}
                    {user.tenant_id && (
                      <>
                        <Link
                          to={`/admin/tenants/${user.tenant_id}/mail`}
                          className="inline-flex items-center text-sm text-kumo-link hover:underline"
                        >
                          {/* 不叫「邮箱」：左侧导航栏里已经有一个「邮箱」，
                          同名两处指向完全不同的地方，很容易点错。 */}
                          进入邮箱
                        </Link>
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() =>
                            setPlanTarget({
                              tenantID: user.tenant_id,
                              title: user.username,
                              subtitle: user.email || "未设置邮箱",
                            })
                          }
                        >
                          套餐
                        </Button>
                      </>
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={pending || user.id === me?.id}
                      onClick={() =>
                        act(() =>
                          adminApi.updateUser(user.id, {
                            status: user.status === "active" ? "disabled" : "active",
                          }),
                        )
                      }
                    >
                      {user.status === "active" ? "停用" : "启用"}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={pending}
                      onClick={() =>
                        act(() =>
                          adminApi.updateUser(user.id, {
                            platform_role: user.platform_role === "admin" ? "user" : "admin",
                          }),
                        )
                      }
                    >
                      {user.platform_role === "admin" ? "撤销管理员" : "设为管理员"}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={pending}
                      onClick={() =>
                        void run(async () => {
                          const resp = await adminApi.resetPassword(user.id);
                          setTempPassword({
                            username: user.username,
                            password: resp.data.password,
                          });
                          reload();
                        })
                      }
                    >
                      重置密码
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary-destructive"
                      disabled={pending || user.id === me?.id}
                      onClick={() => {
                        // 删除会连带清掉这个人所有邮箱的凭据，且不可撤销，必须二次确认。
                        if (
                          !window.confirm(
                            `删除 ${user.username}？其 ${user.account_count} 个邮箱账号会一并删除，凭据将被物理清除，无法恢复。`,
                          )
                        ) {
                          return;
                        }
                        act(() => adminApi.deleteUser(user.id));
                      }}
                    >
                      删除
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </div>
        {total > perPage && (
          <div className="flex items-center gap-3 border-t border-kumo-line px-4 py-2">
            <Pagination page={page} setPage={setPage} perPage={perPage} totalCount={total}>
              <span className="whitespace-nowrap text-xs text-kumo-subtle tabular-nums">
                第 {(page - 1) * perPage + 1}–{Math.min(page * perPage, total)} 条，共 {total} 条
              </span>
              <Pagination.Separator />
              <Pagination.Controls />
            </Pagination>
          </div>
        )}
      </LayerCard>

      {planTarget && (
        <Suspense fallback={null}>
          <AssignPlanDialog
            target={planTarget}
            onClose={() => setPlanTarget(null)}
            onAssigned={() => {
              setPlanTarget(null);
              reload();
            }}
          />
        </Suspense>
      )}
    </PageShell>
  );
}
