/**
 * The generated-document export flow (add-artifact-save-as design D4,
 * add-remote-file-transfer design D5), shared by the create_document tool
 * card and the transcript's artifact chips: one bound Save As call through
 * the host's native save dialog, with the sentinel-message toasts both
 * surfaces agree on — a user cancellation stays silent, a host without a
 * dialog service gets its own readable toast, anything else is generic, and
 * success surfaces only the chosen destination's base name (the on-disk path
 * never crosses to the UI). On a host whose capability set excludes
 * `save-dialog` but advertises `files-v1` (a remote/route host), Save As
 * degrades to a download through the file route before any binding call —
 * the defined alternative (design D5: capability absence means a defined
 * alternative, never an error), toasted the same readable way. The session
 * id passed through locates the generation's session-scoped artifacts home
 * (sessions/<id>/artifacts) on the backend; the legacy homes sit behind it.
 */
import { hasCapability } from "../../lib/capabilities";
import { client } from "../../lib/client";
import { downloadArtifact } from "../../lib/files";
import { toast } from "../../lib/toasts";

/** The plain-name shape the bound export accepts (no directory components)
 * — mirrored before the call so a malformed name is refused without
 * touching the backend. */
export const PLAIN_DOC_NAME = /^[^/\\]+$/;

/** Exports one generated document by its plain file name: through the
 * host's native save dialog when it advertises `save-dialog`, as a plain
 * device download when it offers only the file route, and through the
 * binding (whose sentinel decides the toast) otherwise. Resolves when the
 * copy is written or the download delivered, having toasted the outcome;
 * never throws (every rejection is a toast). */
export async function exportGeneratedDocument(
  agentID: string,
  sessionID: string,
  name: string
): Promise<void> {
  try {
    // Save-As degradation (design D5): a `save-dialog`-less host with the
    // file route resolves the same intent through the download route —
    // decided BEFORE the binding call, on the module snapshot (the non-
    // React reader). A host with neither capability keeps today's binding
    // path and its sentinel error surface.
    if (!hasCapability("save-dialog") && hasCapability("files-v1")) {
      await downloadArtifact(agentID, sessionID, name);

      toast(`Downloaded ${name}`, "info");

      return;
    }

    const path = await client.chat.saveGeneratedDocumentAs(
      agentID,
      sessionID,
      name
    );

    // The destination is only ever surfaced as its base name (design
    // D4: the on-disk path never crosses to the webview's UI) — the
    // basename after the last "/" or "\" separator, computed locally.
    const base = path.substring(
      Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1
    );

    toast(`Saved to ${base}`, "info");
  } catch (err) {
    // The sentinel error MESSAGES are the contract's match keys (design
    // D4): a user cancellation stays silent, a host without a dialog
    // service gets its own readable toast, anything else is generic.
    const message = err instanceof Error ? err.message : String(err);

    if (message === "save as: cancelled") return;

    if (message === "save as: no native dialog on this host") {
      toast("Save As is not available here", "danger");

      return;
    }

    toast("Could not save the document", "danger");
  }
}
