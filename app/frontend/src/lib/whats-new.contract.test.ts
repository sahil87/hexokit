import { expect, it } from "vitest";
import goldenFeed from "../../../backend/internal/announce/testdata/posts.golden.json";
import { parseWhatsNewList } from "./whats-new";

it("accepts every post emitted by the release generator in feed order", () => {
  expect(parseWhatsNewList(goldenFeed)).toEqual(goldenFeed.posts);
});
