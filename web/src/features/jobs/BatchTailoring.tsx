import { useEffect, useState, type FormEvent } from "react";
import { apiErrorMessage, request } from "../../lib/api";

export type BatchChoice = { key: string; title: string; jobId?: string; url?: string };
type Item = { id: string; title: string; company?: string; state: "queued" | "running" | "completed" | "failed"; attempts: number; message?: string; versionId?: string };
type Batch = { id: string; resumeId: string; items: Item[] };
type BatchSummary = { id: string; createdAt: string };

const labels = { queued: "Queued", running: "Tailoring", completed: "Ready", failed: "Failed" };

export function BatchTailoring({ choices, active, onClear, onOpenVersion, onOpenResume }: {
  choices: BatchChoice[];
  active: boolean;
  onClear: () => void;
  onOpenVersion: (resumeId: string, versionId: string, batchItemId: string) => void;
  onOpenResume: () => void;
}) {
  const [resumes, setResumes] = useState<{ id: string; filename: string }[]>([]);
  const [resumeId, setResumeId] = useState("");
  const [history, setHistory] = useState<BatchSummary[]>([]);
  const [batchId, setBatchId] = useState("");
  const [batch, setBatch] = useState<Batch | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pollAttempt, setPollAttempt] = useState(0);

  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    Promise.all([
      request("/resumes", { signal: controller.signal }).then((response) => response.json()),
      request("/resume-batches", { signal: controller.signal }).then((response) => response.json()),
    ]).then(([documents, batches]) => {
      if (controller.signal.aborted) return;
      setResumes(documents.items);
      setHistory((items) => [...items, ...batches.filter((batch: BatchSummary) => !items.some(({ id }) => id === batch.id))].slice(0, 10));
      setBatchId((current) => current || batches[0]?.id || "");
    }).catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [active]);

  useEffect(() => {
    if (!active || !batchId) return;
    const controller = new AbortController();
    let timer: number | undefined;
    async function poll() {
      try {
        const response = await request(`/resume-batches/${encodeURIComponent(batchId)}`, { signal: controller.signal });
        const result: Batch = await response.json();
        if (controller.signal.aborted) return;
        setBatch(result);
        if (result.items.some(({ state }) => state === "queued" || state === "running")) timer = window.setTimeout(poll, 2000);
      } catch (error) {
        if (controller.signal.aborted) return;
        setError(apiErrorMessage(error));
        timer = window.setTimeout(poll, 5000);
      }
    }
    void poll();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [active, batchId, pollAttempt]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      const response = await request("/resume-batches", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ resumeId, jobs: choices.map(({ jobId, url }) => jobId ? { jobId } : { url }) }),
      });
      const { id } = await response.json();
      setHistory((items) => [{ id, createdAt: new Date().toISOString() }, ...items.filter((item) => item.id !== id)].slice(0, 10));
      setBatch(null);
      setBatchId(id);
      onClear();
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function download(path: string) {
    setError("");
    try {
      const response = await request(path);
      const filename = response.headers.get("Content-Disposition")?.match(/filename="([^"]+)"/)?.[1] || "careerpilot-resume.pdf";
      const url = URL.createObjectURL(await response.blob());
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = filename;
      anchor.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (error) {
      setError(apiErrorMessage(error));
    }
  }

  const visible = batch?.id === batchId ? batch : null;
  const running = !!visible?.items.some(({ state }) => state === "queued" || state === "running");
  const completed = visible?.items.filter(({ state, versionId }) => state === "completed" && versionId).length ?? 0;

  return (
    <section className="card mt-5" aria-labelledby="batch-heading">
      <h2 id="batch-heading" className="font-semibold">Batch resume tailoring</h2>
      <p className="mt-1 text-sm text-muted">Select up to eight postings. Gemini uses the job descriptions and resume sections to reorder existing material for each job.</p>
      {choices.length > 0 && (
        <form className="mt-3 flex flex-wrap items-end gap-3" onSubmit={submit}>
          <p className="basis-full text-sm" aria-live="polite">{choices.length} {choices.length === 1 ? "job" : "jobs"} selected <button className="text-action ml-2 text-xs" type="button" onClick={onClear}>Clear selection</button></p>
          {resumes.length > 0 ? (
            <label className="min-w-0 flex-1 text-sm">Starting resume
              <select className="field" required value={resumeId} disabled={busy} onChange={(event) => setResumeId(event.target.value)}>
                <option value="">Choose a resume</option>
                {resumes.map((resume) => <option key={resume.id} value={resume.id}>{resume.filename}</option>)}
              </select>
            </label>
          ) : <button type="button" className="text-action text-sm" onClick={onOpenResume}>Upload a resume</button>}
          <button type="submit" className="primary min-h-11" disabled={busy || running || !resumeId}>{busy ? "Queuing…" : "Tailor selected jobs"}</button>
        </form>
      )}
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
      {history.length > 0 && (
        <label className="mt-4 block text-sm">Recent batches
          <select className="field max-w-sm" value={batchId} onChange={(event) => {
            setError(""); setBatch(null); setBatchId(event.target.value); setPollAttempt((n) => n + 1);
          }}>
            {history.map((item) => <option key={item.id} value={item.id}>{new Date(item.createdAt).toLocaleString()}</option>)}
          </select>
        </label>
      )}
      {visible && (
        <div className="mt-4">
          <p role="status" className="text-sm text-muted">{completed} of {visible.items.length} resumes ready</p>
          <ul className="mt-2 divide-y divide-line">
            {visible.items.map((item) => (
              <li key={item.id} className="py-3 text-sm">
                <p className="wrap-anywhere font-medium">{item.title}{item.company ? ` · ${item.company}` : ""}</p>
                <p className="mt-1 text-xs text-muted">{labels[item.state]}{item.attempts > 0 ? ` · Attempt ${item.attempts} of 3` : ""}</p>
                {item.message && <p className="mt-1 text-sm text-muted">{item.message}</p>}
                {item.versionId && (
                  <div className="mt-2 flex flex-wrap gap-3">
                    <button className="text-action" type="button" onClick={() => onOpenVersion(visible.resumeId, item.versionId!, item.id)}>Preview and edit</button>
                    <button className="text-action" type="button" onClick={() => void download(`/resumes/${encodeURIComponent(visible.resumeId)}/versions/${encodeURIComponent(item.versionId!)}/pdf`)}>Download PDF</button>
                  </div>
                )}
              </li>
            ))}
          </ul>
          {completed > 0 && <button className="secondary mt-2" type="button" onClick={() => void download(`/resume-batches/${encodeURIComponent(visible.id)}/pdfs`)}>Download ready PDFs as ZIP</button>}
        </div>
      )}
    </section>
  );
}
