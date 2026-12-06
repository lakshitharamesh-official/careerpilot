import { useEffect, useState, type FormEvent } from "react";
import { ApiError, apiErrorMessage, request } from "../../lib/api";

type SavedJob = { id: string; title: string; description: string };
type Skill = { name: string; priority: "required" | "preferred" };
type Plan = { matched: Skill[]; missing: Skill[]; steps: { title: string; task: string }[] };

export function Roadmap({ onOpenMatch }: { onOpenMatch: (id?: string) => void }) {
  const [jobs, setJobs] = useState<SavedJob[] | null>(null);
  const [jobId, setJobId] = useState("");
  const [plan, setPlan] = useState<Plan | null>(null);
  const [error, setError] = useState("");
  const [needsMatch, setNeedsMatch] = useState(false);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request("/jobs", { signal: controller.signal })
      .then((response) => response.json() as Promise<{ items: SavedJob[] }>)
      .then(({ items }) => { if (!controller.signal.aborted) setJobs(items); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, []);

  async function build(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setLoading(true);
    setError("");
    setNeedsMatch(false);
    setPlan(null);
    try {
      const response = await request(`/jobs/${encodeURIComponent(jobId)}/roadmap`);
      setPlan(await response.json() as Plan);
    } catch (error) {
      setError(apiErrorMessage(error));
      setNeedsMatch(error instanceof ApiError && error.code === "job_not_analyzed");
    } finally {
      setLoading(false);
    }
  }

  return (
    <>
      {jobs === null && !error && <p role="status" className="text-sm text-muted">Loading saved jobs…</p>}
      {jobs?.length === 0 && (
        <section className="card">
          <p className="text-sm text-muted">Save and analyze a job to start a roadmap from its requirements.</p>
          <button className="primary mt-3" type="button" onClick={() => onOpenMatch()}>Open job matching</button>
        </section>
      )}
      {jobs && jobs.length > 0 && (
        <section className="card">
          <form className="flex flex-wrap items-end gap-3" onSubmit={build}>
            <label className="min-w-0 flex-1 text-sm font-medium">
              Saved job
              <select className="field" value={jobId} disabled={loading} required onChange={(event) => {
                setJobId(event.target.value);
                setPlan(null);
                setError("");
                setNeedsMatch(false);
              }}>
                <option value="">Choose a job</option>
                {jobs.map((job) => <option key={job.id} value={job.id}>{job.title || job.description.slice(0, 65)}</option>)}
              </select>
            </label>
            <button className="primary min-h-11" type="submit" disabled={loading || !jobId}>
              {loading ? "Building…" : "Build roadmap"}
            </button>
          </form>
        </section>
      )}
      {error && <p role="alert" className="mt-4 text-sm text-error">{error}</p>}
      {needsMatch && <button className="text-action mt-2 text-sm" type="button" onClick={() => onOpenMatch(jobId)}>Analyze this job</button>}
      {plan && (
        <section className="mt-5" aria-labelledby="roadmap-results">
          <h2 id="roadmap-results" className="text-lg font-semibold">Your 4-week roadmap</h2>
          {plan.matched.length > 0 && <p className="mt-2 wrap-anywhere text-sm text-muted">Already confirmed: {plan.matched.map(({ name }) => name).join(", ")}.</p>}
          {plan.missing.length > 0 && <p className="mt-1 wrap-anywhere text-sm text-muted">Gaps to review: {plan.missing.map(({ name }) => name).join(", ")}.</p>}
          {plan.steps.length === 0 && (
            <p className="card mt-4 text-sm text-muted">
              {plan.matched.length > 0 ? "Your profile covers the skills found in this job analysis." : "The job analysis found no explicit skill requirements."}
            </p>
          )}
          <ol className="mt-4 grid gap-3 sm:grid-cols-2">
            {plan.steps.map(({ title, task }, index) => (
              <li className="card min-w-0" key={title}>
                <p className="text-xs font-medium text-accent">Week {index + 1}</p>
                <h3 className="mt-1 font-semibold">{title}</h3>
                <p className="mt-2 wrap-anywhere text-sm text-muted">{task}</p>
              </li>
            ))}
          </ol>
        </section>
      )}
    </>
  );
}
