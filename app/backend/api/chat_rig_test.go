package api

import (
	"context"
	"fmt"
	"testing"

	"github.com/go-chi/chi/v5"

	"hexokit/internal/gigfacts"
	"hexokit/internal/gigfacts/gigfactstest"
)

// The chat rig: the api tests' replacement for the on-disk transcript
// fixtures. The daemon resolves transcript paths through gig's chat locator;
// the rig wires the fixture facts and a locator over an in-memory resolver,
// so a test scripts WHICH chats resolve (and to what path) without a gig
// binary. The locator's real error mapping is covered by the gigfacts tests.

// testTranscriptPath is the conversation file the standard claude test ref
// resolves to through the rig.
const testTranscriptPath = "/transcripts/" + testTranscriptRef + ".jsonl"

// testCodexTranscriptPath is the codex test ref's scripted file.
const testCodexTranscriptPath = "/transcripts/" + testCodexRef + ".jsonl"

// chatRig wires the fixture facts and a chat locator over an in-memory
// resolver onto s. Every ref in found resolves to its mapped path as a file;
// a ref absent from the map answers gig's not-found error; the empty map is
// the every-chat-missing world.
func chatRig(t *testing.T, s *Server, found map[string]string) {
	t.Helper()
	facts, err := gigfacts.Parse(gigfactstest.ClisFullT(t))
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(ctx context.Context, ref string) (gigfacts.ChatLocation, error) {
		if path, ok := found[ref]; ok {
			cli, id, _ := cutChatRef(ref)
			return gigfacts.ChatLocation{Chat: ref, CLI: cli, ID: id, Path: path, Kind: gigfacts.ChatKindFile}, nil
		}
		return gigfacts.ChatLocation{}, fmt.Errorf("%w: chat %s not found", gigfacts.ErrChatNotFound, ref)
	}
	s.SetGigFactsSnapshot(func() gigfacts.Snapshot { return gigfacts.Snapshot{Facts: facts} })
	s.SetChatLocator(gigfacts.NewChatLocatorResolved(func() gigfacts.Facts { return facts }, resolve))
}

// standardChatPaths is the rig's default script: the claude and codex test
// refs both resolve.
func standardChatPaths() map[string]string {
	return map[string]string{
		"claude:" + testTranscriptRef: testTranscriptPath,
		"codex:" + testCodexRef:       testCodexTranscriptPath,
	}
}

// cutChatRef splits "<cli>:<id>" on the first colon ("" halves when absent).
func cutChatRef(ref string) (cli, id string, ok bool) {
	for i := 0; i < len(ref); i++ {
		if ref[i] == ':' {
			return ref[:i], ref[i+1:], true
		}
	}
	return "", "", false
}

// newChatTestRouter is NewTestRouterAndServer plus the chat rig with the
// standard refs scripted — the constructor transcript-backed operator tests
// use, so their Servers resolve conversations exactly as the daemon does.
func newChatTestRouter(t *testing.T, sf SessionFetcher, ops TmuxOps) (chi.Router, *Server) {
	t.Helper()
	return newChatTestRouterPaths(t, sf, ops, standardChatPaths())
}

// newChatTestRouterPaths is newChatTestRouter with an explicit script — a nil
// or empty map is the every-chat-missing world (the pane-fallback posture).
func newChatTestRouterPaths(t *testing.T, sf SessionFetcher, ops TmuxOps, found map[string]string) (chi.Router, *Server) {
	t.Helper()
	router, s := NewTestRouterAndServer(nil, sf, ops, "host")
	chatRig(t, s, found)
	return router, s
}
