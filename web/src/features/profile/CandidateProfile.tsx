import { useEffect, useState } from "react";
import { apiErrorMessage } from "../../lib/api";
import { getProfile, type Fact, type FactKind } from "./api";

const sections: { kind: FactKind; title: string }[] = [
  { kind: "skill", title: "Skills" },
  { kind: "experience", title: "Experience" },
  { kind: "education", title: "Education" },
  { kind: "project", title: "Projects" },
];

export function CandidateProfile({ refresh }: { refresh: number }) {
  const [facts, setFacts] = useState<Fact[] | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    getProfile(controller.signal)
      .then(({ facts }) => { if (!controller.signal.aborted) setFacts(facts); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [refresh]);

  return (
    <section aria-label="Candidate profile">
      {error && <p role="alert" className="mb-4 text-sm text-error">{error}</p>}
      {facts === null && !error && <p role="status" className="text-sm text-muted">Loading your profile…</p>}
      {facts && (
        <>
          {facts.length === 0 && (
            <div className="card mb-4">
              <p className="text-sm text-muted">Confirm facts from a resume to start your profile.</p>
              <a href="#resume" className="primary mt-3 inline-block text-sm">Open Resume</a>
            </div>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            {sections.map(({ kind, title }) => {
              const entries = facts.filter((fact) => fact.kind === kind);
              return (
                <section className="card min-w-0" key={kind}>
                  <h2 className="font-semibold">{title}</h2>
                  {entries.length === 0 ? (
                    <p className="mt-2 text-sm text-muted">No confirmed {title.toLowerCase()} yet.</p>
                  ) : (
                    <ul className="mt-2 divide-y divide-line">
                      {entries.map((fact, index) => (
                        <li key={index} className="wrap-anywhere py-3 text-sm last:pb-0">
                          <p className="font-medium">{fact.name}</p>
                          {fact.detail && <p className="mt-1">{fact.detail}</p>}
                          <q className="mt-1 block text-muted">{fact.evidence}</q>
                        </li>
                      ))}
                    </ul>
                  )}
                </section>
              );
            })}
          </div>
        </>
      )}
    </section>
  );
}
