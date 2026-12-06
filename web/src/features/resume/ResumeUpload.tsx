import { useEffect, useState, type FormEvent } from "react";
import { ResumeKeywords } from "./ResumeKeywords";
import { ResumeReview } from "./ResumeReview";
import { DraftReview } from "../profile/DraftReview";
import { apiErrorMessage, request } from "../../lib/api";

type ResumeSummary = {
  id: string;
  filename: string;
};

type Resume = ResumeSummary & {
  text: string;
};

const maxUpload = 5 * 1024 * 1024;

type Props = {
  active: boolean;
  targetJobId: string | null;
  onProfileChanged: () => void;
  onUploaded: () => void;
  onOpenMatch: (jobId?: string) => void;
  onOpenTracker: (jobId: string) => void;
  onOpenInterview: (versionId: string) => void;
  versionTarget: { resumeId: string; versionId: string; batchItemId?: string } | null;
  onVersionOpened: () => void;
};

export function ResumeUpload({ active, targetJobId, onProfileChanged, onUploaded, onOpenMatch, onOpenTracker, onOpenInterview, versionTarget, onVersionOpened }: Props) {
  const [items, setItems] = useState<ResumeSummary[]>([]);
  const [selected, setSelected] = useState<Resume | null>(null);
  const [error, setError] = useState("");
  const [listError, setListError] = useState("");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const response = await request("/resumes", { signal: controller.signal });
        const result: { items: ResumeSummary[] } = await response.json();
        if (!controller.signal.aborted) setItems(result.items);
      } catch (error) {
        if (!controller.signal.aborted) setListError(apiErrorMessage(error));
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!versionTarget || versionTarget.resumeId === selected?.id) return;
    const controller = new AbortController();
    setError("");
    request(`/resumes/${encodeURIComponent(versionTarget.resumeId)}`, { signal: controller.signal })
      .then((response) => response.json() as Promise<Resume>)
      .then((resume) => { if (!controller.signal.aborted) setSelected(resume); })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          setError(apiErrorMessage(error));
          onVersionOpened();
        }
      });
    return () => controller.abort();
  }, [versionTarget, selected?.id, onVersionOpened]);

  async function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    const form = event.currentTarget;
    const body = new FormData(form);
    const file = body.get("file");
    if (!(file instanceof File) || file.size === 0) {
      setError("Choose a PDF or DOCX file.");
      return;
    }
    if (file.size > maxUpload) {
      setError("Choose a file no larger than 5 MiB.");
      return;
    }
    setBusy(true);
    try {
      const response = await request("/resumes", { method: "POST", body });
      const resume: Resume = await response.json();
      setSelected(resume);
      setItems((items) => [resume, ...items].slice(0, 20));
      form.reset();
      onUploaded();
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function open(id: string) {
    setError("");
    setBusy(true);
    try {
      const response = await request(`/resumes/${encodeURIComponent(id)}`);
      setSelected(await response.json());
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="grid items-start gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
      <section aria-labelledby="resume-heading" className="card">
        <h2 id="resume-heading" className="text-lg font-semibold tracking-tight">Upload resume</h2>
        <form onSubmit={upload} className="mt-4">
          <fieldset disabled={busy || loading} className="space-y-3">
            <label className="block rounded-xl border border-dashed border-accent-line bg-accent-soft p-3 text-sm font-medium">
              Resume file
              <input
                className="field file:mr-3 file:font-medium"
                name="file"
                type="file"
                accept=".pdf,.docx"
                aria-describedby="resume-file-hint"
                required
              />
            </label>
            <p id="resume-file-hint" className="text-sm text-muted">PDF with selectable text or DOCX, up to 5 MiB.</p>
            <button className="primary" type="submit">Upload resume</button>
          </fieldset>
        </form>
        {loading && <p role="status" className="mt-4 text-sm text-muted">Loading resumes…</p>}
        {busy && <p role="status" className="mt-4 text-sm text-muted">Working…</p>}
        {listError && <p role="alert" className="mt-4 text-sm text-error">{listError}</p>}
        {error && <p role="alert" className="mt-4 text-sm text-error">{error}</p>}
        {items.length > 0 && (
          <div className="mt-7">
            <h3 className="text-sm font-medium">Recent uploads</h3>
            <ul className="mt-2 space-y-2">
              {items.map((item) => (
                <li key={item.id}>
                  <button className="text-action break-all text-left text-sm" type="button" disabled={busy} onClick={() => void open(item.id)}>
                    {item.filename}
                  </button>
                </li>
              ))}
            </ul>
          </div>
        )}
      </section>
      {selected ? (
        <section className="card min-w-0" aria-labelledby="resume-text-heading">
          <h2 id="resume-text-heading" className="text-lg font-semibold tracking-tight">Resume preview</h2>
          <p className="mt-1 break-all text-sm text-muted">{selected.filename}</p>
          <details className="mt-3 text-sm">
            <summary className="cursor-pointer font-medium">View extracted text</summary>
            <pre className="mt-3 max-h-80 overflow-auto whitespace-pre-wrap wrap-anywhere rounded-md border border-line p-4 font-sans text-sm">{selected.text}</pre>
          </details>
          <ResumeKeywords
            key={`keywords-${selected.id}`}
            resumeId={selected.id}
            originalText={selected.text}
            active={active}
            targetJobId={targetJobId}
            onOpenMatch={onOpenMatch}
            onOpenTracker={onOpenTracker}
            onOpenInterview={onOpenInterview}
            targetVersionId={versionTarget?.resumeId === selected.id ? versionTarget.versionId : undefined}
            targetBatchItemId={versionTarget?.batchItemId}
            onVersionOpened={onVersionOpened}
          />
          <ResumeReview key={`text-review-${selected.id}`} resumeId={selected.id} />
          <DraftReview key={`profile-draft-${selected.id}`} resumeId={selected.id} onConfirmed={onProfileChanged} />
        </section>
      ) : (
        <section className="card min-w-0" aria-labelledby="resume-text-heading">
          <h2 id="resume-text-heading" className="text-lg font-semibold tracking-tight">Resume preview</h2>
          <p className="mt-2 text-sm text-muted">Upload a PDF or DOCX, or choose a recent resume. Then use Job keywords to compare or tailor it for a saved job.</p>
        </section>
      )}
    </div>
  );
}
