import { useEffect, useState } from "react";
import { ApiError, apiErrorMessage, request } from "../../lib/api";

type Report = {
  keywords: {
    review: { name: string; priority: "required" | "preferred"; inProfile: boolean }[];
  };
  coverage: number | null;
  matchedWeight: number;
  totalWeight: number;
  questions: { skill: string; question: string }[];
};

type VersionSummary = { id: string; jobId: string; jobTitle: string; createdAt: string };
type Version = VersionSummary & { text: string; report: Report; sourceUrl?: string };
type Draft = {
  jobId: string;
  jobTitle: string;
  text: string;
  checkedText: string;
  report: Report;
  reordered?: boolean;
  savedText?: string;
  versionId?: string;
  batchItemId?: string;
  sourceUrl?: string;
};

function downloadText(draft: Draft) {
  const url = URL.createObjectURL(new Blob([draft.text], { type: "text/plain;charset=utf-8" }));
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = `${draft.jobTitle.replace(/[^a-zA-Z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 80) || "tailored"}-resume.txt`;
  anchor.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function ResumeTailoring({
  resumeId,
  originalText,
  selectedJobId,
  onOpenMatch,
  onOpenTracker,
  onOpenInterview,
  targetVersionId,
  targetBatchItemId,
  onVersionOpened,
}: {
  resumeId: string;
  originalText: string;
  selectedJobId: string;
  onOpenMatch: (jobId?: string) => void;
  onOpenTracker: (jobId: string) => void;
  onOpenInterview: (versionId: string) => void;
  targetVersionId?: string;
  targetBatchItemId?: string;
  onVersionOpened: () => void;
}) {
  const [draft, setDraft] = useState<Draft | null>(null);
  const [versions, setVersions] = useState<VersionSummary[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [listError, setListError] = useState("");
  const [message, setMessage] = useState("");
  const [analyzeFirst, setAnalyzeFirst] = useState(false);
  const path = `/resumes/${encodeURIComponent(resumeId)}`;

  useEffect(() => {
    const controller = new AbortController();
    request(`${path}/versions`, { signal: controller.signal })
      .then((response) => response.json() as Promise<{ items: VersionSummary[] }>)
      .then(({ items }) => {
        if (!controller.signal.aborted) {
          setVersions((current) => [
            ...current, ...items.filter((item) => !current.some(({ id }) => id === item.id)),
          ].slice(0, 20));
        }
      })
      .catch((error: unknown) => { if (!controller.signal.aborted) setListError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [path]);

  useEffect(() => {
    if (!targetVersionId) return;
    const controller = new AbortController();
    setError("");
    setMessage("");
    request(`${path}/versions/${encodeURIComponent(targetVersionId)}`, { signal: controller.signal })
      .then((response) => response.json() as Promise<Version>)
      .then((version) => { if (!controller.signal.aborted) showVersion(version, targetBatchItemId); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); })
      .finally(() => { if (!controller.signal.aborted) onVersionOpened(); });
    return () => controller.abort();
  }, [path, targetVersionId, targetBatchItemId, onVersionOpened]);

  async function run(operation: () => Promise<void>) {
    setBusy(true);
    setError("");
    setMessage("");
    setAnalyzeFirst(false);
    try {
      await operation();
    } catch (error) {
      setError(apiErrorMessage(error));
      setAnalyzeFirst(error instanceof ApiError && error.status === 409);
    } finally {
      setBusy(false);
    }
  }

  function post(endpoint: string, jobId: string, text?: string, edit?: { batchItemId: string; previousVersionId: string }) {
    return request(`${path}/${endpoint}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ jobId, text, ...edit }),
    });
  }

  function tailor() {
    if (!selectedJobId) return;
    if (draft && draft.savedText !== draft.text && !window.confirm("Replace the unsaved draft? Save it first if you want to keep it.")) return;
    void run(async () => {
      const response = await post("tailor", selectedJobId);
      const data: { text: string; jobTitle: string; reordered: boolean; report: Report } = await response.json();
      setDraft({ ...data, jobId: selectedJobId, checkedText: data.text });
    });
  }

  function recheck(current: Draft) {
    void run(async () => {
      const response = await post("tailor", current.jobId, current.text);
      const { report }: { report: Report } = await response.json();
      setDraft({ ...current, checkedText: current.text, report });
    });
  }

  function showVersion(version: Version, batchItemId?: string) {
    setDraft({
      jobId: version.jobId, jobTitle: version.jobTitle, text: version.text,
      checkedText: version.text, report: version.report, savedText: version.text,
      versionId: version.id, sourceUrl: version.sourceUrl, batchItemId,
    });
  }

  function save(current: Draft) {
    void run(async () => {
      const edit = current.batchItemId && current.versionId
        ? { batchItemId: current.batchItemId, previousVersionId: current.versionId } : undefined;
      const response = await post("versions", current.jobId, current.text, edit);
      const version: Version = await response.json();
      setVersions((items) => [version, ...items.filter(({ id }) => id !== version.id)].slice(0, 20));
      showVersion(version, current.batchItemId);
      setMessage(current.batchItemId ? "Resume version saved and updated in the batch." : "Resume version saved.");
    });
  }

  function openVersion(id: string) {
    if (!id) return;
    if (draft && draft.savedText !== draft.text && !window.confirm("Replace the unsaved draft? Save it first if you want to keep it.")) return;
    void run(async () => {
      const response = await request(`${path}/versions/${encodeURIComponent(id)}`);
      showVersion(await response.json() as Version);
    });
  }

  function attach(current: Draft) {
    if (!current.versionId) return;
    void run(async () => {
      await request(`/applications/${encodeURIComponent(current.jobId)}/resume-versions/${encodeURIComponent(current.versionId ?? "")}`, { method: "PUT" });
      onOpenTracker(current.jobId);
    });
  }

  const stale = !!draft && draft.text !== draft.checkedText;
  const saved = !!draft && draft.text === draft.savedText;

  return (
    <section className="mt-6 border-t border-line pt-5" aria-labelledby="tailor-heading">
      <h3 id="tailor-heading" className="text-sm font-semibold">Tailor a resume</h3>
      <p className="mt-2 text-sm text-muted">Create an editable draft for the selected job. After editing, recheck keyword coverage and review the interview prompts.</p>
      <button className="secondary mt-3" type="button" disabled={busy || !selectedJobId} onClick={tailor}>Tailor for selected job</button>
      {versions.length > 0 && (
        <label className="mt-4 block text-sm">
          Recent tailored versions
          <select className="field" value="" disabled={busy} onChange={(event) => openVersion(event.target.value)}>
            <option value="">Open a saved version</option>
            {versions.map((version) => (
              <option key={version.id} value={version.id}>{version.jobTitle} · {new Date(version.createdAt).toLocaleString()}</option>
            ))}
          </select>
        </label>
      )}
      {listError && <p role="alert" className="mt-3 text-sm text-error">{listError}</p>}
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
      {analyzeFirst && <button className="text-action mt-2 text-sm" type="button" onClick={() => onOpenMatch(draft?.jobId || selectedJobId || undefined)}>Open job matching</button>}
      {busy && <p role="status" className="mt-3 text-sm text-muted">Working on your draft…</p>}
      {message && <p role="status" className="mt-3 text-sm text-accent">{message}</p>}
      {draft && (
        <div className="mt-4 rounded-xl border border-line bg-panel p-4">
          <h4 className="wrap-anywhere font-semibold">{draft.jobTitle}</h4>
          {draft.reordered !== undefined && (
            <p className="mt-1 text-sm text-muted">
              {draft.reordered ? "Moved sections that mention relevant skills closer to the top." : "Kept the source section order. Edit the draft if you want to bring relevant details forward."}
            </p>
          )}
          <label className="mt-4 block text-sm font-medium">
            Tailored draft
            <textarea className="field min-h-64 resize-y font-mono text-sm" value={draft.text} disabled={busy}
              onChange={(event) => setDraft({ ...draft, text: event.target.value })} />
          </label>
          <details className="mt-3 text-sm">
            <summary className="cursor-pointer font-medium">Compare original and tailored text</summary>
            <div className="mt-3 grid gap-3 lg:grid-cols-2">
              <div className="min-w-0"><p className="font-medium">Original</p><pre className="mt-1 max-h-72 overflow-auto whitespace-pre-wrap wrap-anywhere rounded-lg border border-line bg-surface p-3 text-xs">{originalText}</pre></div>
              <div className="min-w-0"><p className="font-medium">Tailored draft</p><pre className="mt-1 max-h-72 overflow-auto whitespace-pre-wrap wrap-anywhere rounded-lg border border-line bg-surface p-3 text-xs">{draft.text}</pre></div>
            </div>
          </details>
          <div className="mt-3 flex flex-wrap items-center gap-3">
            <button className="primary" type="button" disabled={busy || saved || !draft.text.trim()} onClick={() => save(draft)}>Save version</button>
            {stale && <button className="text-action text-sm" type="button" disabled={busy || !draft.text.trim()} onClick={() => recheck(draft)}>Recheck draft</button>}
            {saved && <button className="text-action text-sm" type="button" onClick={() => downloadText(draft)}>Download text</button>}
          </div>
          {saved && draft.versionId && (
            <section className="mt-4 border-t border-line pt-4" aria-label="Prepare your application">
              <p className="text-sm text-muted">Save a PDF for the application and attach this exact version to your Tracker.</p>
              <div className="mt-3 flex flex-wrap items-center gap-3">
                <a className="secondary inline-block" target="_blank" rel="noreferrer"
                  href={`/api/v1${path}/versions/${encodeURIComponent(draft.versionId)}/print`}>Print / Save PDF</a>
                {draft.sourceUrl?.startsWith("https://") && (
                  <a className="text-action text-sm" target="_blank" rel="noreferrer" href={draft.sourceUrl}>Open application posting</a>
                )}
                <button className="text-action text-sm" type="button" disabled={busy} onClick={() => attach(draft)}>Attach to Tracker</button>
                {draft.report.questions.length > 0 && (
                  <button className="text-action text-sm" type="button" disabled={busy}
                    onClick={() => { if (draft.versionId) onOpenInterview(draft.versionId); }}>Practice interview</button>
                )}
              </div>
            </section>
          )}
          {stale ? (
            <p className="mt-4 text-sm text-muted">Recheck or save your edits to update keyword coverage and prep questions.</p>
          ) : (
            <div className="mt-4 grid gap-3 xl:grid-cols-2">
              <section className="rounded-xl border border-line bg-surface p-4" aria-label="Resume keyword coverage">
                <h5 className="font-semibold">Resume keyword coverage</h5>
                {draft.report.coverage === null ? (
                  <p className="mt-2 text-sm text-muted">The job analysis found no explicit skill requirements to score.</p>
                ) : (
                  <>
                    <p className="mt-2 text-2xl font-semibold text-accent">{draft.report.coverage}%</p>
                    <p className="mt-1 text-sm text-muted">
                      {draft.report.matchedWeight} of {draft.report.totalWeight} weighted points. Required skills count for 2 and preferred skills for 1.
                    </p>
                    <p className="mt-2 text-xs text-muted">Keyword coverage reflects this draft’s text. Employer ATS systems use their own rules.</p>
                    {draft.report.keywords.review.length > 0 && (
                      <p className="mt-2 wrap-anywhere text-sm">
                        Still to review: {draft.report.keywords.review.map(({ name }) => name).join(", ")}.
                      </p>
                    )}
                  </>
                )}
              </section>
              <section className="rounded-xl border border-line bg-surface p-4" aria-label="Interview prep">
                <h5 className="font-semibold">Interview prep</h5>
                {draft.report.questions.length > 0 ? (
                  <ol className="mt-2 list-decimal space-y-2 pl-5 text-sm">
                    {draft.report.questions.map(({ skill, question }) => <li key={skill} className="wrap-anywhere">{question}</li>)}
                  </ol>
                ) : (
                  <p className="mt-2 text-sm text-muted">Prep prompts appear when the job has explicit skill requirements.</p>
                )}
              </section>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
