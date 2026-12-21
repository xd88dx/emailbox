import { beforeEach, describe, expect, it } from "vitest";
import {
  ACCOUNT_SORT_OPTIONS,
  DEFAULT_FOLDER_OPTIONS,
  DELETE_MODE_OPTIONS,
  displayUnreadCount,
  normalizeAccountSort,
  normalizeDefaultFolder,
  normalizeDeleteMode,
  normalizeShowReadFilter,
  setAccountSort,
  setDefaultFolder,
  setDeleteMode,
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

  it("角标口径跟偏好走：已收信相加，收件箱只看收件箱", () => {
    expect(displayUnreadCount({ inbox: 1, junk: 3 }, "all")).toBe(4);
    expect(displayUnreadCount({ inbox: 1, junk: 3 }, "inbox")).toBe(1);
    expect(displayUnreadCount({ inbox: 0, junk: 3 }, "inbox")).toBe(0);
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

// 排序规则只提供「添加时间」与「邮箱地址」两个键。未读置顶不在这里——
// 它是后端 ORDER BY 的固定前缀，两个分区各自按选中的键排。
describe("邮箱排序规则偏好", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("只提供添加时间与邮箱地址两个选项", () => {
    expect(ACCOUNT_SORT_OPTIONS.map((o) => o.value)).toEqual(["created_at", "email"]);
    expect(ACCOUNT_SORT_OPTIONS.map((o) => o.label)).toEqual(["按添加时间", "按邮箱地址"]);
  });

  it("没存过与损坏的值回落到按添加时间", () => {
    expect(normalizeAccountSort(null)).toBe("created_at");
    expect(normalizeAccountSort("")).toBe("created_at");
    expect(normalizeAccountSort("sort_order")).toBe("created_at");
    expect(normalizeAccountSort("last_refresh_at")).toBe("created_at");
  });

  it("两个合法值原样保留", () => {
    expect(normalizeAccountSort("created_at")).toBe("created_at");
    expect(normalizeAccountSort("email")).toBe("email");
  });

  it("角标口径跟偏好走：已收信相加，收件箱只看收件箱", () => {
    expect(displayUnreadCount({ inbox: 1, junk: 3 }, "all")).toBe(4);
    expect(displayUnreadCount({ inbox: 1, junk: 3 }, "inbox")).toBe(1);
    expect(displayUnreadCount({ inbox: 0, junk: 3 }, "inbox")).toBe(0);
  });

  it("写入会落盘到 localStorage", () => {
    setAccountSort("email");
    expect(localStorage.getItem("emailbox.mail.accountSort")).toBe("email");
  });
});

// 删除偏好：已读转移（默认）与永久删除，两个值对应后端两种处置。
describe("删除偏好", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("只提供已读转移与永久删除两个选项", () => {
    expect(DELETE_MODE_OPTIONS.map((o) => o.value)).toEqual(["move", "purge"]);
    expect(DELETE_MODE_OPTIONS.map((o) => o.label)).toEqual(["已读转移", "永久删除"]);
  });

  it("没存过与损坏的值回落到已读转移", () => {
    expect(normalizeDeleteMode(null)).toBe("move");
    expect(normalizeDeleteMode("")).toBe("move");
    expect(normalizeDeleteMode("expunge")).toBe("move");
  });

  it("purge 原样保留", () => {
    expect(normalizeDeleteMode("purge")).toBe("purge");
  });

  it("角标口径跟偏好走：已收信相加，收件箱只看收件箱", () => {
    expect(displayUnreadCount({ inbox: 1, junk: 3 }, "all")).toBe(4);
    expect(displayUnreadCount({ inbox: 1, junk: 3 }, "inbox")).toBe(1);
    expect(displayUnreadCount({ inbox: 0, junk: 3 }, "inbox")).toBe(0);
  });

  it("写入会落盘到 localStorage", () => {
    setDeleteMode("purge");
    expect(localStorage.getItem("emailbox.mail.deleteMode")).toBe("purge");
  });
});
