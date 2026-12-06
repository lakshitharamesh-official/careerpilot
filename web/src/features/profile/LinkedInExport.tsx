import { useState, type FormEvent } from "react";
import { apiErrorMessage, request } from "../../lib/api";
import { factLabel, type Draft } from "./api";

export function LinkedInExport({ onConfirmed }: { onConfirmed: () => void }) {
  const [imported, setImported] = useState<{ sourceId: string; draft: Draft } | null>(null);
  const [selected, setSelected] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const body = new FormData(form);
    setError("");
    setBusy(true);
    try {
      const response = await request("/profile/linkedin/export", { method: "POST", body });
      setImported(await response.json());
      setSelected([]);
      form.reset();
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!imported) return;
    setError("");
    setBusy(true);
    try {
      await request(`/profile/linkedin/export/${encodeURIComponent(imported.sourceId)}/confirm`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ draftId: imported.draft.id, selected }),
      });
      setImported({ ...imported, draft: { ...imported.draft, reviewed: true } });
      onConfirmed();
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="card mb-5 max-w-2xl" aria-labelledby="linkedin-import">
      <h2 id="linkedin-import" className="font-semibold">Import LinkedIn profile data</h2>
      <p className="mt-2 text-sm text-muted">
        Upload your LinkedIn ZIP or Skills, Positions, Education, or Projects CSV. Only facts you select will be saved to your profile.
      </p>
      <form onSubmit={upload} className="mt-3">
        <label className="block text-sm">LinkedIn export
          <input className="field" type="file" name="file" accept=".zip,.csv" required disabled={busy} />
        </label>
        <button className="secondary mt-3" type="submit" disabled={busy}>Review export</button>
      </form>
      {imported?.draft.reviewed && <p role="status" className="mt-3 text-sm text-accent">Selected LinkedIn facts added to your profile.</p>}
      {imported && !imported.draft.reviewed && (
        <form onSubmit={confirm} className="mt-4 border-t border-line pt-3">
          <fieldset disabled={busy}>
            <legend className="text-sm font-medium">Select facts to add</legend>
            <ul className="mt-2 divide-y divide-line">
              {imported.draft.facts.map((fact, index) => (
                <li key={index} className="py-2 text-sm">
                  <label className="flex items-start gap-2">
                    <input type="checkbox" className="mt-1" checked={selected.includes(index)} onChange={(event) => {
                      const checked = event.target.checked;
                      setSelected((previous) => checked ? [...previous, index] : previous.filter((i) => i !== index));
                    }} />
                    <span className="min-w-0 wrap-anywhere"><span className="font-medium">{fact.name}</span> <span className="text-muted">· {factLabel[fact.kind]}{fact.detail ? ` · ${fact.detail}` : ""}</span></span>
                  </label>
                </li>
              ))}
            </ul>
            <button className="primary mt-3" type="submit" disabled={selected.length === 0}>Save selected LinkedIn facts</button>
          </fieldset>
        </form>
      )}
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
    </section>
  );
}
