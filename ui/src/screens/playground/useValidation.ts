import { useEffect, useState } from "react";
import { ApiError, api } from "../../api/client";
import type { Diagnostic, SendInput, Validation } from "../../api/types";

export interface ValidationState {
  pending: boolean;
  result?: Validation;
  diagnostics: Diagnostic[];
}

// useValidation asks the server to check the input after it has stopped
// changing for delayMs. Older requests are cancelled.
export function useValidation(input: SendInput | undefined, delayMs = 300): ValidationState {
  const [state, setState] = useState<ValidationState>({ pending: false, diagnostics: [] });
  const key = input ? JSON.stringify(input) : "";

  useEffect(() => {
    if (!input) return;
    const ctrl = new AbortController();
    setState((s) => ({ ...s, pending: true }));
    const timer = setTimeout(() => {
      api
        .validate(input, ctrl.signal)
        .then((result) => setState({ pending: false, result, diagnostics: result.diagnostics }))
        .catch((e: unknown) => {
          if (ctrl.signal.aborted) return;
          const diagnostics: Diagnostic[] =
            e instanceof ApiError && e.diagnostics.length > 0
              ? e.diagnostics
              : [{ code: "", severity: "error", message: e instanceof Error ? e.message : String(e) }];
          setState({ pending: false, diagnostics });
        });
    }, delayMs);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
    // key stands for input.
  }, [key, delayMs]);

  return state;
}
