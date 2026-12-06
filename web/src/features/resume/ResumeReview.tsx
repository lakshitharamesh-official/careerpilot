import { useState } from "react";
import { apiErrorMessage, request } from "../../lib/api";

type Check = {
  label: string;
  detected: boolean;
  evidence?: string;
  guidance?: string;
};

type Review = { wordCount: number; checks: Check[] };

export function ResumeReview({ resumeId }: { resumeId: string }) {
  const [review, setReview] = useState<Review | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function runReview() {
    setError("");
    setBusy(true);
    try {
      const response = await request(`/resumes/${encodeURIComponent(resumeId)}/review`);
      setReview(await response.json() as Review);
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="mt-6 border-t border-line pt-5" aria-labelledby="resume-review-heading">
      <h3 id="resume-review-heading" className="text-sm font-semibold">Resume review</h3>
      <p className="mt-2 text-sm text-muted">
        Check what the extracted text contains. Page layout and job-specific fit require separate checks.
      </p>
      {!review && (
        <button className="secondary mt-3" type="button" disabled={busy} onClick={() => void runReview()}>
          {busy ? "Checking text…" : "Check resume text"}
        </button>
      )}
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
      {review && (
        <>
          <p role="status" className="mt-3 text-sm text-muted">
            {review.wordCount.toLocaleString()} extracted {review.wordCount === 1 ? "word" : "words"}
          </p>
          <ul className="mt-2 divide-y divide-line">
            {review.checks.map((check) => (
              <li key={check.label} className="py-3 text-sm">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <span className="font-medium">{check.label}</span>
                  <span className={`rounded-full px-2.5 py-1 text-xs font-medium ${check.detected ? "bg-accent-soft text-accent" : "bg-panel text-muted"}`}>
                    {check.detected ? "Detected" : "Review"}
                  </span>
                </div>
                <p className="mt-1 text-muted">{check.evidence ?? check.guidance}</p>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}
