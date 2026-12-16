import { describe, expect, it, vi } from "vitest";
import { buildExportFilename, downloadBlobFile } from "./terminal-export";

describe("buildExportFilename", () => {
  it("formats {session}-{window}-{YYMMDD-HHmmss}.{ext} with zero-padded clock fields", () => {
    // 2026-08-20 14:03:05 local time
    const date = new Date(2026, 7, 20, 14, 3, 5);
    expect(buildExportFilename("dev", "agent", date, "md")).toBe("dev-agent-260820-140305.md");
    expect(buildExportFilename("dev", "agent", date, "tar.gz")).toBe(
      "dev-agent-260820-140305.tar.gz",
    );
  });

  it("safe-name sanitizes both tokens and falls back on empty", () => {
    const date = new Date(2026, 0, 2, 3, 4, 5);
    expect(buildExportFilename("my session", "win:name", date, "md")).toBe(
      "my_session-win_name-260102-030405.md",
    );
    expect(buildExportFilename("", "@5", date, "md")).toBe("session-@5-260102-030405.md");
  });
});

describe("downloadBlobFile", () => {
  it("downloads via a Blob + temporary anchor and revokes the object URL", () => {
    const createUrl = vi.fn().mockReturnValue("blob:mock");
    const revokeUrl = vi.fn();
    vi.stubGlobal("URL", { ...URL, createObjectURL: createUrl, revokeObjectURL: revokeUrl });
    const clicks: string[] = [];
    const originalCreate = document.createElement.bind(document);
    vi.spyOn(document, "createElement").mockImplementation(((tag: string) => {
      const el = originalCreate(tag);
      if (tag === "a") {
        el.click = () => clicks.push((el as HTMLAnchorElement).download);
      }
      return el;
    }) as typeof document.createElement);

    downloadBlobFile(
      "dev-agent-260820-140305.tar.gz",
      new Blob([new Uint8Array([0x1f, 0x8b])], { type: "application/gzip" }),
    );
    expect(createUrl).toHaveBeenCalledTimes(1);
    expect(clicks).toEqual(["dev-agent-260820-140305.tar.gz"]);
    expect(revokeUrl).toHaveBeenCalledWith("blob:mock");
    expect(document.body.querySelector("a[download]")).toBeNull();

    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
});
