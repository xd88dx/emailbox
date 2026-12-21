interface StatTileProps {
  label: string;
  value: number;
  tone?: "success" | "danger";
}

// 令牌刷新页的统计格子。刷新与检测两组数字并排出现，长相必须一致。
export function StatTile({ label, value, tone }: StatTileProps) {
  const color =
    tone === "success"
      ? "text-kumo-success"
      : tone === "danger"
        ? "text-kumo-danger"
        : "text-kumo-strong";
  return (
    <div className="rounded-xl border border-kumo-line bg-kumo-base p-4">
      <p className="flex items-center gap-1.5 text-xs tracking-wide text-kumo-subtle uppercase">
        <span aria-hidden className={`size-1.5 rounded-full bg-current ${color}`} />
        {label}
      </p>
      <p className={`mt-2 text-[28px] leading-none font-semibold tabular-nums ${color}`}>
        {value.toLocaleString("zh-CN")}
      </p>
    </div>
  );
}
