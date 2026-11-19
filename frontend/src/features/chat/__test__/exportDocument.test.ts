/**
 * exportDocument tests (add-artifact-save-as design D4 + add-remote-file-
 * transfer design D5): the Save-As degradation branches BEFORE the binding
 * call — a `save-dialog`-less host advertising `files-v1` resolves the same
 * intent through the download route with its own readable toast, a
 * `save-dialog` host keeps the native dialog binding byte-identical, and a
 * host with neither keeps the binding's sentinel error surface (no new
 * surface invented). The sentinel messages stay the contract's match keys:
 * a user cancellation stays silent, anything else is the generic danger
 * toast, and the function never throws.
 *
 * The download helper is mocked (the module seam — its own wire behavior is
 * lib/files' suite); the capability snapshot is driven directly
 * (capabilities.test's pattern); the real toast store is read through
 * getToasts (the create_document suite's pattern).
 */
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import { setCapabilitySnapshot } from "../../../lib/capabilities";
import { dismissToast, getToasts, type Toast } from "../../../lib/toasts";

vi.mock("../../../lib/files", () => ({
  downloadArtifact: vi.fn(async (): Promise<void> => undefined),
}));

vi.mock("../../../lib/client", () => ({
  client: {
    chat: {
      saveGeneratedDocumentAs: vi.fn(
        async (): Promise<string> => "/Users/x/Client/report.pdf"
      ),
    },
  },
}));

import { downloadArtifact } from "../../../lib/files";
import { client } from "../../../lib/client";
import { exportGeneratedDocument } from "../exportDocument";

// SAFETY: both modules are mocked above with exactly these members.
const mockDownload = vi.mocked(downloadArtifact);

type MockFn = ReturnType<typeof vi.fn>;

interface MockedChat {
  saveGeneratedDocumentAs: MockFn;
}

const mockSaveAs = (client as unknown as { chat: MockedChat }).chat
  .saveGeneratedDocumentAs;

/** The info toast naming the download, when present. */
function downloadToast(): Toast | undefined {
  return getToasts().find(
    (t: Toast): boolean =>
      t.kind === "info" && t.text === "Downloaded report.pdf"
  );
}

beforeEach((): void => {
  vi.clearAllMocks();
  mockDownload.mockImplementation(async (): Promise<void> => undefined);
  mockSaveAs.mockImplementation(
    async (): Promise<string> => "/Users/x/Client/report.pdf"
  );
  // Leftover toasts would leak into the assertions.
  getToasts().forEach((t: Toast): void => dismissToast(t.id));
  setCapabilitySnapshot(null);
});

afterEach((): void => {
  setCapabilitySnapshot(null);
  getToasts().forEach((t: Toast): void => dismissToast(t.id));
});

describe("Save-As degradation (design D5, spec: Artifact delivery without a native dialog)", () => {
  it("downloads through the file route on a save-dialog-less, files-v1 host", async () => {
    setCapabilitySnapshot(["files-v1", "notifications"]);

    await exportGeneratedDocument("a1", "s1", "report.pdf");

    // The route resolved the artifact with the same resolution order the
    // native dialog uses — and the binding was never called.
    expect(mockDownload).toHaveBeenCalledTimes(1);
    expect(mockDownload).toHaveBeenCalledWith("a1", "s1", "report.pdf");
    expect(mockSaveAs).not.toHaveBeenCalled();

    // The readable outcome toast.
    expect(downloadToast()).toBeDefined();
    expect(
      getToasts().some(
        (t: Toast): boolean =>
          t.kind === "danger" && t.text === "Could not save the document"
      )
    ).toBe(false);
  });

  it("keeps the native dialog binding when the host advertises save-dialog", async () => {
    setCapabilitySnapshot(["files-v1", "save-dialog"]);

    await exportGeneratedDocument("a1", "s1", "report.pdf");

    expect(mockSaveAs).toHaveBeenCalledTimes(1);
    expect(mockSaveAs).toHaveBeenCalledWith("a1", "s1", "report.pdf");
    expect(mockDownload).not.toHaveBeenCalled();

    // The destination surfaces only as its base name.
    expect(
      getToasts().some(
        (t: Toast): boolean =>
          t.kind === "info" && t.text === "Saved to report.pdf"
      )
    ).toBe(true);
  });

  it("a host with neither capability keeps the binding sentinel surface", async () => {
    setCapabilitySnapshot(["clipboard"]);
    mockSaveAs.mockRejectedValueOnce(
      new Error("save as: no native dialog on this host")
    );

    await exportGeneratedDocument("a1", "s1", "report.pdf");

    // No capability-gated alternative was invented: the binding ran and its
    // sentinel decided the toast.
    expect(mockSaveAs).toHaveBeenCalledTimes(1);
    expect(mockDownload).not.toHaveBeenCalled();
    expect(
      getToasts().some(
        (t: Toast): boolean =>
          t.kind === "danger" && t.text === "Save As is not available here"
      )
    ).toBe(true);
    expect(downloadToast()).toBeUndefined();
  });

  it("a download refusal surfaces the generic danger toast and never throws", async () => {
    setCapabilitySnapshot(["files-v1"]);
    mockDownload.mockRejectedValueOnce(new Error("no such artifact"));

    await expect(
      exportGeneratedDocument("a1", "s1", "report.pdf")
    ).resolves.toBeUndefined();

    expect(
      getToasts().some(
        (t: Toast): boolean =>
          t.kind === "danger" && t.text === "Could not save the document"
      )
    ).toBe(true);
    expect(downloadToast()).toBeUndefined();
  });

  it("a user cancellation on the dialog host stays silent", async () => {
    setCapabilitySnapshot(["files-v1", "save-dialog"]);
    mockSaveAs.mockRejectedValueOnce(new Error("save as: cancelled"));

    await exportGeneratedDocument("a1", "s1", "report.pdf");

    expect(getToasts().length).toBe(0);
  });

  it("a generic binding failure surfaces the generic danger toast", async () => {
    setCapabilitySnapshot(["files-v1", "save-dialog"]);
    mockSaveAs.mockRejectedValueOnce(new Error("disk full"));

    await exportGeneratedDocument("a1", "s1", "report.pdf");

    expect(
      getToasts().some(
        (t: Toast): boolean =>
          t.kind === "danger" && t.text === "Could not save the document"
      )
    ).toBe(true);
  });
});
