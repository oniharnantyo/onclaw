/**
 * Attachment chip tray store (task 5.4, design D5): the composer's pending
 * uploads as a small dedicated store — the chips must re-render both the
 * composer's tray and the transcript's drop surface, while the chat store's
 * public shape (types.ts) sits outside this wave's file scope.
 *
 * Caps mirror the backend's lane classifier exactly (internal/attachments:
 * at most 4 files per message; images 5 MB, PDFs 20 MB, videos 20 MB
 * (design D6), text 1 MB, office documents 20 MB, and a catch-all file lane
 * at 20 MB). The client-side check runs BEFORE the upload so an over-cap
 * file rejects with the reason without a round trip; the backend stays the
 * authority. Uploads ride the transport-agnostic file transfer (add-remote-
 * file-transfer design D4): the chunked route when the host advertises
 * `files-v1` — its per-chunk progress lands on the chip as a percent — and
 * the base64 binding call otherwise, which exposes no progress, so the chip
 * keeps the honest indeterminate uploading state. Cancel (drop before
 * resolution) and retry (re-attempt after failure) work on both paths.
 */
import { create, type StoreApi } from "zustand";

import { client } from "../../lib/client";
import {
  fileTransport,
  uploadFile,
  type UploadProgress,
} from "../../lib/files";

import { useChatStore } from "./store";

/** One pending upload in the composer's tray. */
export interface AttachmentChip {
  id: string;
  name: string;
  mime: string;
  size: number;
  /** uploading → ready (capability key set) or rejected (reason set). */
  status: "uploading" | "ready" | "rejected";
  /** The backend's rejection or failure reason (rejected only). */
  reason?: string;
  /** Cumulative upload percent (0–100) once the chunked transport reports
   * progress; undefined keeps the indeterminate uploading state (the
   * binding path cannot report chunk progress). */
  progress?: number;
  /** The capability key once stored — the send path's only handle. */
  key?: string;
  /** True when a retry can succeed: an upload failure, not a cap rejection
   * (the same file would reject again). */
  retryable?: boolean;
  /** The original file handle backing retry (never rendered). */
  file: File;
}

export type AttachmentChipState = {
  chips: AttachmentChip[];
  addFiles: (files: File[]) => Promise<void>;
  remove: (id: string) => void;
  retry: (id: string) => Promise<void>;
  /** Clears ready (already sent) and rejected chips; uploading ones stay. */
  clearFinished: () => void;
  /** Drops everything (session switch, sent message teardown). */
  clear: () => void;
};

/** Per-message file-count cap (spec chat-attachments). */
export const MAX_MESSAGE_FILES = 4;

/** Lane caps, byte-identical to internal/attachments. */
export const MAX_IMAGE_BYTES = 5 << 20;

export const MAX_PDF_BYTES = 20 << 20;

export const MAX_VIDEO_BYTES = 20 << 20;

export const MAX_TEXT_BYTES = 1 << 20;

export const MAX_OFFICE_BYTES = 20 << 20;

export const MAX_FILE_BYTES = 20 << 20;

/** The OOXML office-document mimes (internal/attachments): the office
 * lane's members — the modern Word, Excel, and PowerPoint formats. */
function isOfficeMime(mime: string): boolean {
  return (
    mime ===
      "application/vnd.openxmlformats-officedocument.wordprocessingml.document" ||
    mime ===
      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
    mime ===
      "application/vnd.openxmlformats-officedocument.presentationml.presentation"
  );
}

/** The lane's label in the over-cap reason ("PDF", "office document",
 * "image", "video", "text-file", "file") — a helper because six branches
 * outgrew the ternary. */
function laneLabel(mime: string): string {
  if (mime === "application/pdf") return "PDF";

  if (isOfficeMime(mime)) return "office document";

  if (mime.startsWith("image/")) return "image";

  if (mime.startsWith("video/")) return "video";

  if (mime.startsWith("text/")) return "text-file";

  return "file";
}

/** The lane classification the backend applies: application/pdf, the OOXML
 * office documents, image/*, video/*, text/*, and a catch-all file lane for
 * anything else (including the empty mime WebKit reports for some files).
 * Returns the rejection reason or null when the file would pass the size
 * cap. */
export function laneRejection(
  name: string,
  mime: string,
  size: number
): string | null {
  let limit: number;

  if (mime === "application/pdf") {
    limit = MAX_PDF_BYTES;
  } else if (isOfficeMime(mime)) {
    limit = MAX_OFFICE_BYTES;
  } else if (mime.startsWith("image/")) {
    limit = MAX_IMAGE_BYTES;
  } else if (mime.startsWith("video/")) {
    limit = MAX_VIDEO_BYTES;
  } else if (mime.startsWith("text/")) {
    limit = MAX_TEXT_BYTES;
  } else {
    limit = MAX_FILE_BYTES;
  }

  if (size > limit) {
    const mb = limit >> 20;

    return `Exceeds the ${mb} MB ${laneLabel(mime)} limit`;
  }

  return null;
}

type AttachmentSetState = StoreApi<AttachmentChipState>["setState"];

let nextChipID = 0;

/** File → base64 (without the data-URL prefix) for the binding call. */
function fileToBase64(file: File): Promise<string> {
  return new Promise(
    (
      resolve: (value: string) => void,
      reject: (cause: Error) => void
    ): void => {
      const reader = new FileReader();

      reader.onload = (): void => {
        // SAFETY: readAsDataURL always resolves a data: URL string (never an
        // ArrayBuffer); an empty result means the read produced nothing.
        const result = reader.result as string;

        if (result === "") {
          reject(new Error("Could not read the file"));

          return;
        }

        const comma = result.indexOf(",");

        resolve(comma === -1 ? result : result.slice(comma + 1));
      };

      reader.onerror = (): void => reject(new Error("Could not read the file"));
      reader.readAsDataURL(file);
    }
  );
}

/** File → raw bytes for the chunked upload (the same FileReader read the
 * binding path's base64 helper rides). */
function fileToBytes(file: File): Promise<ArrayBuffer> {
  return new Promise(
    (
      resolve: (value: ArrayBuffer) => void,
      reject: (cause: Error) => void
    ): void => {
      const reader = new FileReader();

      reader.onload = (): void => {
        // SAFETY: readAsArrayBuffer always resolves an ArrayBuffer (never a
        // string); anything else means the read produced nothing.
        const result = reader.result;

        if (typeof result !== "object" || result === null) {
          reject(new Error("Could not read the file"));

          return;
        }

        resolve(result);
      };

      reader.onerror = (): void => reject(new Error("Could not read the file"));
      reader.readAsArrayBuffer(file);
    }
  );
}

/** Cumulative upload percent (0–100) for the chip's progress readout. */
function percentOf(p: UploadProgress): number {
  if (p.total <= 0) return 0;

  return Math.min(100, Math.round((p.loaded / p.total) * 100));
}

/** Marks a chip rejected with a read or upload failure (retryable only for
 * upload failures — a re-read of the same File can still succeed, but the
 * cap rejections below never reach this helper). */
function reject(id: string, reason: string, retryable: boolean): void {
  useAttachmentStore.setState((prev: AttachmentChipState) => ({
    chips: prev.chips.map((c: AttachmentChip): AttachmentChip =>
      c.id === id
        ? {
            ...c,
            status: "rejected",
            ...(retryable ? { retryable: true } : {}),
            reason,
          }
        : c
    ),
  }));
}

async function upload(id: string, file: File): Promise<void> {
  // The chunked transport (design D4): the file rides the /v1/files/* route
  // as raw bytes, with per-chunk progress landing on the chip as a percent.
  if (fileTransport() === "chunked") {
    let bytes: ArrayBuffer;

    try {
      bytes = await fileToBytes(file);
    } catch (err: unknown) {
      reject(
        id,
        err instanceof Error ? err.message : "Could not read the file",
        false
      );

      return;
    }

    // A chip cancelled (removed) or re-queued (retry) while reading must
    // not upload its result.
    const current = useAttachmentStore
      .getState()
      .chips.find((c: AttachmentChip): boolean => c.id === id);

    if (!current || current.status !== "uploading") return;

    try {
      // The session open at upload time folders the file on the backend
      // (attachments/<sessionID>/<key>, schema v19); an upload in a fresh
      // chat — the + flow, where the send path creates the session — sends
      // the empty id and keeps the flat layout. Read resolves either from
      // the key alone.
      const sessionID = useChatStore.getState().activeSessionID ?? "";

      const stored = await uploadFile(
        { name: file.name, mime: file.type, size: file.size, sessionID },
        bytes,
        (p: UploadProgress): void => {
          useAttachmentStore.setState((prev: AttachmentChipState) => ({
            chips: prev.chips.map((c: AttachmentChip): AttachmentChip =>
              c.id === id ? { ...c, progress: percentOf(p) } : c
            ),
          }));
        }
      );

      useAttachmentStore.setState((prev: AttachmentChipState) => ({
        chips: prev.chips.map((c: AttachmentChip): AttachmentChip =>
          c.id === id && stored.kind === "attachment"
            ? { ...c, status: "ready", key: stored.key }
            : c
        ),
      }));
    } catch (err: unknown) {
      reject(id, err instanceof Error ? err.message : "Upload failed", true);
    }

    return;
  }

  let base64: string;

  try {
    base64 = await fileToBase64(file);
  } catch (err: unknown) {
    reject(
      id,
      err instanceof Error ? err.message : "Could not read the file",
      false
    );

    return;
  }

  // A chip cancelled (removed) or re-queued (retry) while reading must not
  // write its result back.
  const current = useAttachmentStore
    .getState()
    .chips.find((c: AttachmentChip): boolean => c.id === id);

  if (!current || current.status !== "uploading") return;

  try {
    // The binding fallback, byte-identical to the pre-chunked flow: the
    // session open at upload time folders the file on the backend
    // (attachments/<sessionID>/<key>, schema v19); an upload in a fresh
    // chat — the + flow, where the send path creates the session — sends
    // the empty id and keeps the flat layout. Read resolves either from
    // the key alone.
    const sessionID = useChatStore.getState().activeSessionID ?? "";

    const stored = await client.chat.saveAttachment(
      sessionID,
      file.name,
      file.type,
      base64
    );

    useAttachmentStore.setState((prev: AttachmentChipState) => ({
      chips: prev.chips.map((c: AttachmentChip): AttachmentChip =>
        c.id === id ? { ...c, status: "ready", key: stored.key } : c
      ),
    }));
  } catch (err: unknown) {
    reject(id, err instanceof Error ? err.message : "Upload failed", true);
  }
}

export const useAttachmentStore = create<AttachmentChipState>(
  (
    set: AttachmentSetState,
    get: () => AttachmentChipState
  ): AttachmentChipState => ({
    chips: [],

    addFiles: async (files: File[]): Promise<void> => {
      for (const file of files) {
        const count = get().chips.filter(
          (c: AttachmentChip): boolean => c.status !== "rejected"
        ).length;

        nextChipID += 1;

        const id = `chip-${nextChipID}`;

        const reason =
          count >= MAX_MESSAGE_FILES
            ? `At most ${MAX_MESSAGE_FILES} files per message`
            : laneRejection(file.name, file.type, file.size);

        const chip: AttachmentChip = {
          id,
          name: file.name,
          mime: file.type,
          size: file.size,
          status: reason === null ? "uploading" : "rejected",
          file,
        };

        if (reason !== null) chip.reason = reason;

        set((prev: AttachmentChipState) => ({ chips: [...prev.chips, chip] }));

        if (reason === null) void upload(id, file);
      }
    },

    remove: (id: string): void => {
      set((prev: AttachmentChipState) => ({
        chips: prev.chips.filter((c: AttachmentChip) => c.id !== id),
      }));
    },

    // Retry re-runs the upload for a failed (not cap-rejected) chip; the
    // original File rides the chip for exactly this path.
    retry: async (id: string): Promise<void> => {
      const chip = get().chips.find((c: AttachmentChip) => c.id === id);

      if (!chip || !chip.retryable) return;

      set((prev: AttachmentChipState) => ({
        chips: prev.chips.map((c: AttachmentChip): AttachmentChip =>
          c.id === id
            ? {
                ...c,
                status: "uploading",
                reason: undefined,
                retryable: undefined,
              }
            : c
        ),
      }));
      await upload(id, chip.file);
    },

    clearFinished: (): void => {
      set((prev: AttachmentChipState) => ({
        chips: prev.chips.filter(
          (c: AttachmentChip): boolean => c.status === "uploading"
        ),
      }));
    },

    clear: (): void => {
      set({ chips: [] });
    },
  })
);
