import { describe, expect, it } from "vitest";
import { isChunkLoadError } from "./chunkReload";

describe("chunk 过期判定", () => {
  it("认出各浏览器的动态导入失败文案", () => {
    expect(
      isChunkLoadError(
        new Error(
          "Failed to fetch dynamically imported module: https://x/assets/GroupManagerDialog-abc.js",
        ),
      ),
    ).toBe(true);
    expect(isChunkLoadError(new Error("Importing a module script failed"))).toBe(true);
    expect(isChunkLoadError(new Error("error loading dynamically imported module"))).toBe(true);
  });

  it("普通错误不误判", () => {
    expect(isChunkLoadError(new Error("网络请求失败"))).toBe(false);
    expect(isChunkLoadError(null)).toBe(false);
  });
});
