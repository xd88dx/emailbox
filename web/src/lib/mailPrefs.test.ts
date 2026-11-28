import { beforeEach, describe, expect, it } from "vitest";
import {
  DEFAULT_FOLDER_OPTIONS,
  normalizeDefaultFolder,
  normalizeShowReadFilter,
  setDefaultFolder,
  setShowReadFilter,
} from "./mailPrefs";

// 设置弹窗提供的选项就是这两个：垃圾箱与已删除是临时去看的地方，
// 不该成为「每次打开邮箱都先落到这儿」的默认值。
describe("信箱偏好", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("只提供收件箱与已收信两个选项", () => {
    expect(DEFAULT_FOLDER_OPTIONS.map((o) => o.value)).toEqual(["inbox", "all"]);
    expect(DEFAULT_FOLDER_OPTIONS.map((o) => o.label)).toEqual(["收件箱", "已收信"]);
  });

  it("其他分类与损坏的值一律回落到收件箱", () => {
    expect(normalizeDefaultFolder("junkemail")).toBe("inbox");
    expect(normalizeDefaultFolder("deleteditems")).toBe("inbox");
    expect(normalizeDefaultFolder("")).toBe("inbox");
    expect(normalizeDefaultFolder(null)).toBe("inbox");
  });

  it("两个合法值原样保留", () => {
    expect(normalizeDefaultFolder("inbox")).toBe("inbox");
    expect(normalizeDefaultFolder("all")).toBe("all");
  });

  it("写入会落盘到 localStorage", () => {
    setDefaultFolder("all");
    expect(localStorage.getItem("emailbox.mail.defaultFolder")).toBe("all");
  });
});

// 筛选条的默认值是「显示」:它是原本一直在的控件,静默消失会让人以为功能被删了。
// 所以只有明确写了 "false" 才算关闭,其余一律显示——包括从没存过和被改坏的值。
describe("已读筛选显示偏好", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("只有明确的 false 才关闭", () => {
    expect(normalizeShowReadFilter("false")).toBe(false);
    expect(normalizeShowReadFilter("true")).toBe(true);
  });

  it("没存过、空值、被改坏的值都按显示处理", () => {
    expect(normalizeShowReadFilter(null)).toBe(true);
    expect(normalizeShowReadFilter("")).toBe(true);
    expect(normalizeShowReadFilter("0")).toBe(true);
    expect(normalizeShowReadFilter("yes")).toBe(true);
  });

  it("写入与读回一致", () => {
    setShowReadFilter(false);
    expect(localStorage.getItem("emailbox.mail.showReadFilter")).toBe("false");
    setShowReadFilter(true);
    expect(localStorage.getItem("emailbox.mail.showReadFilter")).toBe("true");
  });
});
