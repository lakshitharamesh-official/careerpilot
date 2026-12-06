import { useEffect, useState } from "react";
import { apiErrorMessage, request } from "../../lib/api";

type Requirement = { minimumMonths: number; evidence: string };
type Comparison = {
  overall: Requirement | null;
  scoped: Requirement | null;
  candidateMonths: number | null;
  comparison: "meets_minimum" | "below_minimum" | "profile_total_missing" | "no_overall_minimum";
};

function duration(total: number) {
  const years = Math.floor(total / 12);
  const months = total % 12;
  const parts = [years > 0 ? `${years} ${years === 1 ? "year" : "years"}` : "", months > 0 ? `${months} ${months === 1 ? "month" : "months"}` : ""];
  return parts.filter(Boolean).join(" and ") || "0 months";
}

export function ExperienceComparison({ jobId, refresh, onEdit }: { jobId: string; refresh: number; onEdit: () => void }) {
  const [report, setReport] = useState<Comparison | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    setReport(null);
    request(`/jobs/${encodeURIComponent(jobId)}/experience`, { signal: controller.signal })
      .then((response) => response.json() as Promise<Comparison>)
      .then((result) => { if (!controller.signal.aborted) setReport(result); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [jobId, refresh]);

  return (
    <section className="mt-4 rounded-lg border border-line bg-surface p-3" aria-labelledby="experience-check-heading">
      <h4 id="experience-check-heading" className="text-sm font-semibold">Years of experience</h4>
      {error && <p role="alert" className="mt-2 text-sm text-error">{error}</p>}
      {!report && !error && <p role="status" className="mt-2 text-sm text-muted">Checking the posting…</p>}
      {report && (
        <>
          {report.overall ? (
            <>
              <p className="mt-2 text-sm">
                Job minimum: <strong>{duration(report.overall.minimumMonths)}</strong>
                {report.candidateMonths !== null && <> · Your total: <strong>{duration(report.candidateMonths)}</strong></>}
              </p>
              <q className="mt-1 block text-sm text-muted">{report.overall.evidence}</q>
              {report.comparison === "meets_minimum" && <p className="mt-2 text-sm font-medium text-accent">Meets the stated overall minimum</p>}
              {report.comparison === "below_minimum" && <p className="mt-2 text-sm font-medium">Below the stated overall minimum</p>}
              <button className="text-action mt-2 text-sm" type="button" onClick={onEdit}>
                {report.candidateMonths === null ? "Add your experience in Profile" : "Edit total experience"}
              </button>
            </>
          ) : !report.scoped && <p className="mt-2 text-sm text-muted">No clear overall experience minimum found.</p>}
          {report.scoped && (
            <div className="mt-2 text-sm text-muted">
              <p>Review this role-specific requirement. Your overall total alone cannot verify it.</p>
              <q className="mt-1 block">{report.scoped.evidence}</q>
            </div>
          )}
          {(report.overall || report.scoped) && <p className="mt-3 text-xs text-muted">Experience is checked separately from your skill match.</p>}
        </>
      )}
    </section>
  );
}
