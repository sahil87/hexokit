import { describe, it, expect } from "vitest";
import { shortHostLabel } from "./host-label";

describe("shortHostLabel", () => {
  it("strips everything from the first dot on FQDNs and .local hostnames", () => {
    expect(shortHostLabel("dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal")).toBe("dev-ws-sahil-04");
    expect(shortHostLabel("MacBook-Pro.local")).toBe("MacBook-Pro");
    expect(shortHostLabel("  hk-loom2.tail1234.ts.net  ")).toBe("hk-loom2");
  });

  it("returns plain hostnames unchanged", () => {
    expect(shortHostLabel("loom2")).toBe("loom2");
    expect(shortHostLabel("  studio  ")).toBe("studio");
  });

  it("preserves IPv4 literals, leading-dot strings, and empty inputs", () => {
    expect(shortHostLabel("10.0.0.1")).toBe("10.0.0.1");
    expect(shortHostLabel("127.0.0.1")).toBe("127.0.0.1");
    expect(shortHostLabel(".local")).toBe(".local");
    expect(shortHostLabel("")).toBe("");
    expect(shortHostLabel("   ")).toBe("");
  });
});
