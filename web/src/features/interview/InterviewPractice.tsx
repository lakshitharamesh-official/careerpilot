import { useEffect, useState, type FormEvent } from "react";
import { apiErrorMessage, request } from "../../lib/api";

type SetSummary = { id: string; jobTitle: string; createdAt: string };
type Question = { skill: string; question: string };
type Practice = { jobTitle: string; questions: Question[]; answers: Record<string, string> };

export function InterviewPractice({ targetVersionId, onOpenResume }: {
  targetVersionId: string | null;
  onOpenResume: () => void;
}) {
  const [sets, setSets] = useState<SetSummary[] | null>(null);
  const [versionId, setVersionId] = useState(targetVersionId ?? "");
  const [practice, setPractice] = useState<Practice | null>(null);
  const [index, setIndex] = useState(0);
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request("/interview/practice", { signal: controller.signal })
      .then((response) => response.json() as Promise<SetSummary[]>)
      .then((sets) => { if (!controller.signal.aborted) setSets(sets); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!versionId) return;
    const controller = new AbortController();
    setError("");
    setMessage("");
    setPractice(null);
    setIndex(0);
    setDrafts({});
    request(`/interview/practice/${encodeURIComponent(versionId)}`, { signal: controller.signal })
      .then((response) => response.json() as Promise<Practice>)
      .then((practice) => {
        if (!controller.signal.aborted) {
          setPractice(practice);
          setDrafts(practice.answers);
        }
      })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [versionId]);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const answer = drafts[index]?.trim();
    if (!practice || !answer) return;
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const response = await request(`/interview/practice/${encodeURIComponent(versionId)}/answers/${index}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ answer }),
      });
      const saved: { answer: string } = await response.json();
      setPractice({ ...practice, answers: { ...practice.answers, [index]: saved.answer } });
      setDrafts((items) => ({ ...items, [index]: saved.answer }));
      setMessage("Practice answer saved.");
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  const current = practice?.questions[index];
  const answer = drafts[index] ?? "";
  const hypothetical = current?.question.startsWith("How would");

  return (
    <>
      {error && <p role="alert" className="mb-4 text-sm text-error">{error}</p>}
      {sets === null && !error && <p role="status" className="text-sm text-muted">Loading practice questions…</p>}
      {sets?.length === 0 && (
        <section className="card">
          <p className="text-sm text-muted">Save a tailored resume for a job with analyzed requirements to get role-specific practice questions.</p>
          <button className="primary mt-3" type="button" onClick={onOpenResume}>Open Resume Studio</button>
        </section>
      )}
      {sets && sets.length > 0 && (
        <section className="card">
          <label className="block max-w-xl text-sm font-medium">
            Practice for a saved resume version
            <select className="field" value={versionId} disabled={busy} onChange={(event) => {
              if (Object.entries(drafts).some(([index, text]) => text !== (practice?.answers[index] ?? "")) &&
                !window.confirm("Switch to another job and discard unsaved answers?")) return;
              setVersionId(event.target.value);
              setPractice(null);
            }}>
              <option value="">Choose a job</option>
              {sets.map((item) => <option key={item.id} value={item.id}>{item.jobTitle} · {new Date(item.createdAt).toLocaleString()}</option>)}
            </select>
          </label>
        </section>
      )}
      {current && practice && (
        <div className="mt-4 grid items-start gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
          <section className="card min-w-0" aria-labelledby="practice-question">
            <div className="flex flex-wrap gap-2" role="group" aria-label="Practice questions">
              {practice.questions.map(({ skill }, position) => (
                <button className="filter-button" type="button" key={skill} disabled={busy} aria-pressed={position === index}
                  onClick={() => { setIndex(position); setMessage(""); setError(""); }}>
                  {skill}{practice.answers[position] ? " ✓" : ""}
                </button>
              ))}
            </div>
            <h2 id="practice-question" className="mt-4 wrap-anywhere text-lg font-semibold">{current.question}</h2>
            <form className="mt-4" onSubmit={save}>
              <label className="block text-sm font-medium">
                Your answer
                <textarea className="field min-h-40 resize-y" maxLength={4000} disabled={busy} value={answer}
                  onChange={(event) => {
                    setDrafts((drafts) => ({ ...drafts, [index]: event.target.value }));
                    setMessage("");
                  }} />
              </label>
              <button className="primary mt-3" type="submit" disabled={busy || !answer.trim()}>Save answer</button>
              {message && <p className="mt-2 text-sm text-accent" role="status">{message}</p>}
            </form>
          </section>
          <section className="card" aria-label="Answer checklist">
            <h2 className="font-semibold">Answer checklist</h2>
            <ul className="mt-3 list-disc space-y-2 pl-5 text-sm text-muted">
              <li>{hypothetical ? "State your assumptions and what you would do first." : "Set the context and describe your own contribution."}</li>
              <li>{hypothetical ? "Explain how you would use the skill and test the result." : "Explain how you used the skill and verified the outcome."}</li>
              <li>{hypothetical ? "Mention a trade-off or a case you would handle differently." : "Share a real result or a lesson you took away."}</li>
            </ul>
            <p className="mt-4 text-sm text-muted">{Object.keys(practice.answers).length} of {practice.questions.length} answers saved</p>
          </section>
        </div>
      )}
    </>
  );
}
