/**
 * The desktop connect form (add-server-switcher tasks 2.1/2.2, design
 * D7.2/D7.3): collects ONLY the gateway's URL and an optional display
 * name, probes the pairing surface pre-save (an unreachable address is
 * refused inline and nothing is saved), and hands the saved entry to the
 * navigator via the store's addGateway chain.
 *
 * There is deliberately NO pairing-code input here (design D4): codes are
 * typed in-page on the remote origin's own ConnectGate after navigation —
 * a connect link can only ever carry {url, name}, so this form has no
 * credential field to prefill, leak, or log.
 */
import { useState } from "react";
import type { ChangeEvent, FormEvent, ReactElement } from "react";

import { FormField } from "../../components/FormField";
import { Button } from "../../components/ui/Button";
import { Input } from "../../components/ui/Input";
import { PROBE_ERROR_MESSAGE, useServersStore } from "./store";

export interface ConnectFormProps {
  /** Called after the entry was saved (the navigation chain has started);
   * the picker closes its panel on it. */
  onSaved?: () => void;
}

export function ConnectForm({
  onSaved,
}: ConnectFormProps): ReactElement | null {
  const formOpen = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formOpen
  );

  const formUrl = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formUrl
  );

  const formName = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formName
  );

  const formBusy = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formBusy
  );

  const formError = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formError
  );

  const addGateway = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.addGateway
  );

  const closeConnect = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.closeConnect
  );

  // The drafts live locally, seeded from the store's prefill: the store
  // keeps only what crosses its seam (prefill/busy/error), and the picker
  // keys this component by the prefill so a re-prefill remounts with fresh
  // seeds (the deep link's "latest link wins").
  const [url, setUrl] = useState<string>(() => formUrl);
  const [name, setName] = useState<string>(() => formName);

  if (!formOpen) {
    return null;
  }

  const submit = async (): Promise<void> => {
    if (formBusy || url.trim().length === 0) {
      return;
    }

    const saved = await addGateway(name, url);

    if (saved) {
      onSaved?.();
    }
  };

  return (
    <form
      className="mt-1.5 flex flex-col gap-3 border-t border-linesoft pt-2.5"
      data-testid="connect-form"
      onSubmit={(event: FormEvent<HTMLFormElement>): void => {
        event.preventDefault();
        void submit();
      }}
    >
      <FormField
        id="connect-gateway-url"
        label="Gateway URL"
        invalid={formError !== null}
        message={formError ?? undefined}
        messageTestId={
          formError === PROBE_ERROR_MESSAGE
            ? "connect-probe-error"
            : "connect-form-error"
        }
      >
        <Input
          id="connect-gateway-url"
          value={url}
          onChange={(event: ChangeEvent<HTMLInputElement>): void =>
            setUrl(event.target.value)
          }
          placeholder="https://gateway.example.com"
          invalid={formError !== null}
          data-testid="connect-gateway-url"
        />
      </FormField>
      <FormField id="connect-gateway-name" label="Name">
        <Input
          id="connect-gateway-name"
          value={name}
          onChange={(event: ChangeEvent<HTMLInputElement>): void =>
            setName(event.target.value)
          }
          placeholder="Optional"
          data-testid="connect-gateway-name"
        />
      </FormField>
      <div className="flex justify-end gap-2">
        <Button
          variant="ghost"
          size="sm"
          disabled={formBusy}
          onClick={closeConnect}
        >
          Cancel
        </Button>
        <Button
          type="submit"
          size="sm"
          data-testid="connect-gateway-submit"
          loading={formBusy}
          disabled={url.trim().length === 0}
        >
          Add gateway
        </Button>
      </div>
    </form>
  );
}
