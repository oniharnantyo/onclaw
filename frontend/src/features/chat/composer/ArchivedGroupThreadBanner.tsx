/**
 * ArchivedGroupThreadBanner (add-group-threads task 4.2, design D8): the
 * archived banner that REPLACES the composer area while an archived group
 * chapter is browsed read-only — a structural fence, so no message input
 * element exists to target the archived thread from the surface. It names
 * the read-only posture and offers exactly ONE action: "Start new thread"
 * (store.startGroupThread) — the same start the composer's /new and the
 * rail's flow share; there is deliberately no resume button (design D8: a
 * chapter is context, not an agent). The busy state is component-local (the
 * store keeps no flag of its own — the single-guarded-call posture of
 * resumeSession/startGroupThread). A refusal (a member turn or group task in
 * flight) surfaces the store's error slot right in the banner — VERBATIM,
 * the resumeSession precedent — since the composer that normally hosts an
 * inline notice is absent here; a success lands the live view through the
 * store's own open path, which unmounts this banner the moment the fresh
 * live thread is up.
 */
import { useState } from "react";
import type { ReactElement } from "react";
import { Loader2 } from "lucide-react";

import { Alert } from "../../../components";
import { useChatStore, type ExtendedChatStore } from "../store";

export function ArchivedGroupThreadBanner(): ReactElement {
  const activeGroupID = useChatStore(
    (s: ExtendedChatStore) => s.activeGroupID
  );

  // The refusal surface (task 4.2): the backend's reason lands in the
  // store's error slot verbatim and renders here — the composer that would
  // host an inline notice is replaced by this banner.
  const error = useChatStore((s: ExtendedChatStore) => s.error);

  const startGroupThread = useChatStore(
    (s: ExtendedChatStore) => s.startGroupThread
  );

  // Component-local busy (no store flag — see the header note): the start is
  // one guarded call, and the landing unmounts the banner on success.
  const [pending, setPending] = useState(false);

  const start = (): void => {
    if (activeGroupID === null || pending) return;

    setPending(true);

    void startGroupThread(activeGroupID).finally((): void => {
      setPending(false);
    });
  };

  return (
    <div className="w-full px-3 pb-3" data-testid="chat-archived-group-banner">
      <div className="mx-auto flex w-full max-w-3xl flex-col gap-1.5">
        {error !== null && (
          <Alert tone="danger" testId="chat-archived-group-error">
            {error}
          </Alert>
        )}
        <div className="flex items-center justify-between gap-3 rounded-[24px] border border-line bg-surface px-4 py-2">
          <p className="min-w-0 text-[13px] leading-relaxed text-fg2">
            This thread is archived — the transcript is read-only. Start a new
            thread to keep the conversation going.
          </p>
          <button
            type="button"
            aria-label="Start new thread"
            data-testid="btn-start-group-thread"
            disabled={pending}
            onClick={start}
            className="flex shrink-0 items-center gap-1.5 rounded-full bg-accent px-3 py-1.5 text-[12px] font-medium text-accenton transition-opacity hover:opacity-90 disabled:opacity-60"
          >
            {pending && (
              <Loader2
                aria-hidden="true"
                className="size-3.5 animate-spin motion-reduce:animate-none"
              />
            )}
            Start new thread
          </button>
        </div>
      </div>
    </div>
  );
}
