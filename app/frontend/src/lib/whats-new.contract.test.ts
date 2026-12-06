import { expect, it } from "vitest";
import goldenFeed from "../../../backend/internal/announce/testdata/posts.golden.json";
import { parseWhatsNewList, WELCOME_POST_ID } from "./whats-new";

it("accepts every post emitted by the release generator in feed order", () => {
  expect(parseWhatsNewList(goldenFeed)).toEqual(goldenFeed.posts);
});

it("receives the welcome post after every release post", () => {
  expect(goldenFeed.posts.at(-1)?.id).toBe(WELCOME_POST_ID);
});
