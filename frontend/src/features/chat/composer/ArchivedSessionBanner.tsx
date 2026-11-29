/**
 * ArchivedSessionBanner (refine-roster-session-history tasks 5.1/5.2, design
 * D4; revised by section 7, 2026-11-21): the archived banner that REPLACES
 * the composer area while an archived session is browsed read-only — a
 * structural fence, so no message input element exists to target the
 * archived thread from the surface. It names the read-only posture and
 * offers exactly one action: "Resume here", the unarchive
 * (store.resumeSession) that clears the viewed row's stamp and makes it
 * live again alongside the agent's other live threads, landing the
 * conversation on it. The busy state is component-local (the store keeps no
 * flag of its own — the single-guarded-call posture of newChat/
 * compactSession). A refusal surfaces the store's error slot right in the
 * banner (the composer that normally hosts that slot is absent here); a
 * success lands the conversation on the resumed session, unmounting this
 * banner the moment the resumed session goes live — nothing to toast.
 */
import { useState } from "react";
import type { ReactElement } from "react";
import { Loader2 } from "lucide-react";

import { Alert } from "../../../components";
import { useChatStore, type ExtendedChatStore } from "../store";

export function ArchivedSessionBanner(): ReactElement {
  const activeAgentID = useChatStore(
    (s: ExtendedChatStore) => s.activeAgentID
  );

  const activeSessionID = useChatStore(
    (s: ExtendedChatStore) => s.activeSessionID
  );

  // The refusal surface (task 5.2): the backend's reason lands in the
  // store's error slot verbatim and renders here — the composer that would
  // host an inline notice is replaced by this banner.
  const error = useChatStore((s: ExtendedChatStore) => s.error);

  const resumeSession = useChatStore(
    (s: ExtendedChatStore) => s.resumeSession
  );

  // Component-local busy (no store flag — see the header note): the resume
  // is one guarded call, and the landing unmounts the banner on success.
  const [pending, setPending] = useState(false);

  const resume = (): void => {
    if (activeAgentID === null || activeSessionID === null || pending) return;

    setPending(true);

    void resumeSession(activeAgentID, activeSessionID).finally(
      (): void => {
        setPending(false);
      }
    );
  };

  return (
    <div className="w-full px-3 pb-3" data-testid="chat-archived-banner">
      <div className="mx-auto flex w-full max-w-3xl flex-col gap-1.5">
        {error !== null && (
          <Alert tone="danger" testId="chat-archived-error">
            {error}
          </Alert>
        )}
        <div className="flex items-center justify-between gap-3 rounded-[24px] border border-line bg-surface px-4 py-2">
          <p className="min-w-0 text-[13px] leading-relaxed text-fg2">
            This session is archived — the transcript is read-only. Resume it
            to bring it back as a live thread; the agent's other live threads
            are untouched.
          </p>
          <button
            type="button"
            aria-label="Resume here"
            data-testid="btn-resume-session"
            disabled={pending}
            onClick={resume}
            className="flex shrink-0 items-center gap-1.5 rounded-full bg-accent px-3 py-1.5 text-[12px] font-medium text-accenton transition-opacity hover:opacity-90 disabled:opacity-60"
          >
            {pending && (
              <Loader2
                aria-hidden="true"
                className="size-3.5 animate-spin motion-reduce:animate-none"
                />
            )}
            Resume here
          </button>
        </div>
      </div>
    </div>
  );
}

