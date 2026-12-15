import { describe, it, expect, beforeEach } from "vitest";
import { act, renderHook } from "@testing-library/react";
import {
  STATUS_BAR_EXPANDED_STORAGE_KEY,
  useStatusBarExpanded,
} from "./use-status-bar-expanded";

describe("useStatusBarExpanded", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("defaults to false (snug footer) when unset or invalid", () => {
    const { result } = renderHook(() => useStatusBarExpanded());
    expect(result.current[0]).toBe(false);

    localStorage.setItem(STATUS_BAR_EXPANDED_STORAGE_KEY, "invalid");
    const { result: fallback } = renderHook(() => useStatusBarExpanded());
    expect(fallback.current[0]).toBe(false);
  });

  it("persists changes and syncs across sibling hook subscribers", () => {
    const first = renderHook(() => useStatusBarExpanded());
    const second = renderHook(() => useStatusBarExpanded());
    expect(first.result.current[0]).toBe(false);
    expect(second.result.current[0]).toBe(false);

    act(() => {
      first.result.current[1](true);
    });
    expect(localStorage.getItem(STATUS_BAR_EXPANDED_STORAGE_KEY)).toBe("true");
    expect(first.result.current[0]).toBe(true);
    expect(second.result.current[0]).toBe(true);

    act(() => {
      second.result.current[1](false);
    });
    expect(localStorage.getItem(STATUS_BAR_EXPANDED_STORAGE_KEY)).toBe("false");
    expect(first.result.current[0]).toBe(false);
  });
});
