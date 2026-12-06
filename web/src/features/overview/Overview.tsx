import { useEffect, useState } from "react";
import { apiErrorMessage, request } from "../../lib/api";

type Summary = {
  sections: { skills: boolean; experience: boolean; education: boolean; projects: boolean };
  resumeCount: number;
  topMatch: {
    title: string;
    company: string;
    score: number;
    missing: { name: string }[];
  } | null;
};

type Props = {
  refresh: number;
  onResume: () => void;
  onJobs: () => void;
  onMatch: () => void;
};

export function Overview({ refresh, onResume, onJobs, onMatch }: Props) {
  const [summary, setSummary] = useState<Summary | null>(null);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    request("/overview", { signal: controller.signal })
      .then((response) => response.json() as Promise<Summary>)
      .then((result) => { if (!controller.signal.aborted) setSummary(result); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [refresh, attempt]);

  const coverage = summary ? Object.values(summary.sections).filter(Boolean).length : 0;
  const match = summary?.topMatch;

  return (
    <>
      <section aria-labelledby="overview-heading" className="rounded-2xl border border-accent-line bg-accent-soft p-6 sm:p-10">
        <h1 id="overview-heading" className="max-w-xl text-3xl leading-tight font-semibold tracking-tight sm:text-4xl">
          Find your next best career move.
        </h1>
        <p className="mt-3 max-w-lg text-sm leading-relaxed text-muted sm:text-base">
          Build your profile, discover relevant roles, and see which skills to work on before you apply.
        </p>
        <div className="mt-6 flex flex-wrap items-center gap-x-5 gap-y-3">
          <button className="primary" type="button" onClick={onResume}>Upload Resume</button>
          <button className="text-action text-sm" type="button" onClick={onMatch}>Analyze Job</button>
        </div>
      </section>

      {error && (
        <p role="alert" className="mt-5 text-sm text-error">
          {error} <button className="text-action ml-2" type="button" onClick={() => setAttempt((value) => value + 1)}>Retry</button>
        </p>
      )}
      {!summary && !error && <p role="status" className="mt-5 text-sm text-muted">Loading your overview…</p>}
      {summary && (
        <div className="mt-5 grid gap-4 sm:grid-cols-2">
          <section className="card">
            <h2 className="text-sm font-medium text-muted">Profile completeness</h2>
            <p className="mt-2 text-2xl font-semibold">{coverage} <span className="text-sm font-normal text-muted">of 4 sections confirmed</span></p>
            <progress className="profile-progress mt-3 block w-full" max={4} value={coverage} aria-label="Profile sections confirmed" />
            <p className="mt-3 text-xs text-muted">Skills, experience, education, and projects</p>
          </section>
          <section className="card card-warm">
            <h2 className="text-sm font-medium text-muted">Resume library</h2>
            <p className="mt-2 text-2xl font-semibold">{summary.resumeCount} <span className="text-sm font-normal text-muted">uploaded</span></p>
            <button className="text-action mt-3 text-sm" type="button" onClick={onResume}>Open resumes</button>
          </section>
          <section className="card">
            <h2 className="text-sm font-medium text-muted">Top matched job</h2>
            {match ? (
              <>
                <p className="mt-2 text-2xl font-semibold">{match.score}% <span className="text-sm font-normal text-muted">skill match</span></p>
                <p className="mt-2 wrap-anywhere text-sm">{[match.title || "Saved job", match.company].filter(Boolean).join(" · ")}</p>
              </>
            ) : (
              <>
                <p className="mt-2 text-sm text-muted">Analyze a job to see your strongest saved match.</p>
                <button className="text-action mt-3 text-sm" type="button" onClick={onJobs}>Discover jobs</button>
              </>
            )}
          </section>
          <section className="card">
            <h2 className="text-sm font-medium text-muted">Skill gaps</h2>
            {match?.missing.length ? (
              <ul className="mt-3 flex flex-wrap gap-1.5" aria-label="Skills missing for your top match">
                {match.missing.slice(0, 6).map(({ name }) => (
                  <li key={name} className="rounded-full bg-accent-soft px-2.5 py-1 text-xs font-medium text-accent">{name}</li>
                ))}
              </ul>
            ) : (
              <p className="mt-2 text-sm text-muted">
                {match ? "All scored skills for your top match are in your profile." : "Skill gaps appear after your first scored match."}
              </p>
            )}
          </section>
        </div>
      )}
    </>
  );
}
