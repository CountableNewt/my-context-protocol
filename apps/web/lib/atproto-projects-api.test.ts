import { afterEach, expect, it, vi } from "vitest";
import { apiFetch } from "./api";
import { publishProjectReview } from "./atproto-projects-api";

vi.mock("./api", () => ({ apiFetch: vi.fn() }));
afterEach(() => vi.resetAllMocks());

it("binds private migration consent to the reviewed digest and Space without public consent", async () => {
  const space = "at:space/did:plc:owner/dev.mycontextprotocol.space.project/project";
  const signal = new AbortController().signal;
  vi.mocked(apiFetch).mockResolvedValue({ status: "pending", digest: "review-digest" });
  await publishProjectReview("project", "review-digest", false, space, signal);
  expect(apiFetch).toHaveBeenCalledExactlyOnceWith("/projects/project/atproto/publication", {
    method: "POST",
    body: JSON.stringify({ review_digest: "review-digest", public: false, private: true, space_uri: space, telemetry: false }),
    signal,
  });
});
