import { useEffect, useState } from "react";
import { apiErrorMessage } from "../../lib/api";
import { confirmDraft, extractDraft, factLabel, getDraft, type Draft } from "./api";

type Props = {
  resumeId: string;
  onConfirmed: () => void;
};

export function DraftReview({ resumeId, onConfirmed }: Props) {
  const [draft, setDraft] = useState<Draft | null | undefined>(undefined);
  const [selected, setSelected] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    getDraft(resumeId, controller.signal)
      .then((result) => { if (!controller.signal.aborted) setDraft(result); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [resumeId]);

  async function generate() {
    setError("");
    setBusy(true);
    try {
      setDraft(await extractDraft(resumeId));
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function confirm(draft: Draft) {
    setError("");
    setBusy(true);
    try {
      await confirmDraft(resumeId, draft.id, selected);
      setDraft({ ...draft, reviewed: true });
      onConfirmed();
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="mt-6" aria-labelledby="review-heading">
      <h3 id="review-heading" className="text-sm font-semibold">Profile facts</h3>
      {draft === undefined && !error && <p role="status" className="mt-2 text-sm text-muted">Checking for a draft…</p>}
      {draft === null && (
        <>
          <p id="extraction-description" className="mt-2 text-sm text-muted">
            Extracting facts sends this resume’s text to Google Gemini for analysis.
          </p>
          <button type="button" className="primary mt-3" aria-describedby="extraction-description" disabled={busy} onClick={() => void generate()}>
            {busy ? "Extracting…" : "Extract profile facts"}
          </button>
        </>
      )}
      {draft?.reviewed && <p role="status" className="mt-2 text-sm text-muted">Draft reviewed. Confirmed facts appear in your candidate profile.</p>}
      {draft && !draft.reviewed && (
        <form onSubmit={(event) => { event.preventDefault(); void confirm(draft); }}>
          <fieldset className="mt-2" disabled={busy}>
            <legend className="text-sm text-muted">Select the facts to add to your profile.</legend>
            <ul className="mt-3 divide-y divide-line">
              {draft.facts.map((fact, index) => (
                <li key={index}>
                  <label className="flex items-start gap-3 py-3 text-sm">
                    <input
                      type="checkbox"
                      className="mt-1"
                      checked={selected.includes(index)}
                      onChange={(event) => {
                        const checked = event.currentTarget.checked;
                        setSelected((previous) => checked ? [...previous, index] : previous.filter((item) => item !== index));
                      }}
                    />
                    <span className="min-w-0 wrap-anywhere">
                      <span className="block text-xs text-muted">{factLabel[fact.kind]}</span>
                      <span className="block font-medium">{fact.name}</span>
                      {fact.detail && <span className="block">{fact.detail}</span>}
                      <q className="mt-1 block text-muted">{fact.evidence}</q>
                    </span>
                  </label>
                </li>
              ))}
            </ul>
            <button type="submit" className="primary mt-3" disabled={selected.length === 0}>
              {busy ? "Saving…" : "Save selected facts"}
            </button>
          </fieldset>
        </form>
      )}
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
    </section>
  );
}
