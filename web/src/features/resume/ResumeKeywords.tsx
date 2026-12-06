import { useEffect, useState, type FormEvent } from "react";
import { ResumeTailoring } from "./ResumeTailoring";
import { ApiError, apiErrorMessage, request } from "../../lib/api";

type SavedJob = { id: string; title: string; description: string };
type Keyword = {
  name: string;
  priority: "required" | "preferred";
  jobEvidence: string;
  resumeExcerpt?: string;
  inProfile: boolean;
};
type Report = { found: Keyword[]; review: Keyword[] };

function KeywordCard({ title, keywords, found }: { title: string; keywords: Keyword[]; found: boolean }) {
  return (
    <section className="min-w-0 rounded-xl border border-line p-4">
      <h4 className="text-sm font-semibold">{title} <span className="text-muted">({keywords.length})</span></h4>
      {keywords.length === 0 && <p className="mt-2 text-sm text-muted">{found ? "No matching skill terms were found." : "No listed skill terms to review."}</p>}
      <ul className="mt-2 divide-y divide-line">
        {keywords.map((keyword) => (
          <li key={keyword.name} className="wrap-anywhere py-3 text-sm last:pb-0">
            <p className="font-medium">
              {keyword.name} <span className="font-normal text-muted">· {keyword.priority}</span>
            </p>
            {found ? (
              <q className="mt-1 block text-muted">{keyword.resumeExcerpt}</q>
            ) : (
              <>
                <p className="mt-1 text-xs text-muted">
                  {keyword.inProfile ? "Confirmed in your profile" : "No confirmed profile evidence"}
                </p>
                {keyword.jobEvidence && <q className="mt-1 block text-muted">{keyword.jobEvidence}</q>}
              </>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

export function ResumeKeywords({
  resumeId,
  originalText,
  active,
  targetJobId,
  onOpenMatch,
  onOpenTracker,
  onOpenInterview,
  targetVersionId,
  targetBatchItemId,
  onVersionOpened,
}: {
  resumeId: string;
  originalText: string;
  active: boolean;
  targetJobId: string | null;
  onOpenMatch: (jobId?: string) => void;
  onOpenTracker: (jobId: string) => void;
  onOpenInterview: (versionId: string) => void;
  targetVersionId?: string;
  targetBatchItemId?: string;
  onVersionOpened: () => void;
}) {
  const [jobs, setJobs] = useState<SavedJob[] | null>(null);
  const [jobId, setJobId] = useState("");
  const [report, setReport] = useState<Report | null>(null);
  const [error, setError] = useState("");
  const [needsAnalysis, setNeedsAnalysis] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    setError("");
    setNeedsAnalysis(false);
    if (targetJobId) setReport(null);
    request("/jobs", { signal: controller.signal })
      .then((response) => response.json() as Promise<{ items: SavedJob[] }>)
      .then(({ items }) => {
        if (controller.signal.aborted) return;
        setJobs(items);
        setJobId((chosen) => {
          if (targetJobId && items.some(({ id }) => id === targetJobId)) return targetJobId;
          return items.some(({ id }) => id === chosen) ? chosen : "";
        });
      })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [active, targetJobId]);

  async function compare(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setNeedsAnalysis(false);
    setReport(null);
    setBusy(true);
    try {
      const query = new URLSearchParams({ jobId });
      const response = await request(`/resumes/${encodeURIComponent(resumeId)}/keywords?${query}`);
      setReport(await response.json() as Report);
    } catch (error) {
      setError(apiErrorMessage(error));
      setNeedsAnalysis(error instanceof ApiError && error.status === 409);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="mt-6 border-t border-line pt-5" aria-labelledby="resume-keywords-heading">
      <h3 id="resume-keywords-heading" className="text-sm font-semibold">Job keywords</h3>
      <p className="mt-2 text-sm text-muted">Choose an analyzed job. Check the skills in this resume, then tailor a draft for that posting.</p>
      {jobs === null && !error && <p role="status" className="mt-2 text-sm text-muted">Loading saved jobs…</p>}
      {jobs?.length === 0 && (
        <p className="mt-3 text-sm text-muted">
          Save and analyze a job first. <button type="button" className="text-action" onClick={() => onOpenMatch(jobId || undefined)}>Open job matching</button>
        </p>
      )}
      {jobs && jobs.length > 0 && (
        <form onSubmit={compare} className="mt-3 flex flex-wrap items-end gap-3">
          <label className="min-w-0 flex-1 text-sm">
            Saved job
            <select className="field" required value={jobId} disabled={busy} onChange={(event) => {
              setJobId(event.target.value);
              setReport(null);
              setError("");
              setNeedsAnalysis(false);
            }}>
              <option value="">Choose a job</option>
              {jobs.map((job) => (
                <option key={job.id} value={job.id}>{job.title || job.description.slice(0, 65)}</option>
              ))}
            </select>
          </label>
          <button type="submit" className="primary min-h-11" disabled={busy || !jobId}>
            {busy ? "Checking…" : "Check keywords"}
          </button>
        </form>
      )}
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
      {needsAnalysis && <button type="button" className="text-action mt-2 text-sm" onClick={() => onOpenMatch(jobId || undefined)}>Open job matching</button>}
      {report && (
        report.found.length + report.review.length === 0 ? (
          <p role="status" className="mt-4 text-sm text-muted">The job analysis found no explicit skill requirements to check.</p>
        ) : (
          <div className="mt-4 grid gap-3 xl:grid-cols-2" aria-live="polite">
            <KeywordCard title="Skills found in this resume" keywords={report.found} found />
            <KeywordCard title="Skills to review" keywords={report.review} found={false} />
          </div>
        )
      )}
      <ResumeTailoring
        resumeId={resumeId}
        originalText={originalText}
        selectedJobId={jobId}
        onOpenMatch={onOpenMatch}
        onOpenTracker={onOpenTracker}
        onOpenInterview={onOpenInterview}
        targetVersionId={targetVersionId}
        targetBatchItemId={targetBatchItemId}
        onVersionOpened={onVersionOpened}
      />
    </section>
  );
}
